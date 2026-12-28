// Package bash reads a Bash line and says which simple commands it runs.
//
// It reads syntax and runs nothing: it expands no variable, starts no program and looks at no file. So
// it cannot see what a variable, an alias or a script file holds, or what a program does with the text
// it is given: a quoted string and a heredoc's body are data, unless a shell reads them as its script.
// The file that . or source names is not read: such a file may run anything.
//
// A shell whose script comes from anywhere else, a pipe, a file, another descriptor or the terminal,
// is given as its own words. A caller that guards a command treats such a bare shell as one that may
// run anything, and so a shell with an operand or an option word that is not literal.
//
// It is built on mvdan.cc/sh/v3, its parser and its quote removal. It adds a walk over every statement
// and substitution, takes wrappers such as sudo, env and timeout off with their options, and reads the
// scripts that eval, trap and a shell are given. The caller sets Limits: how deep and how long a line
// may be.
package bash

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ErrUnparsed is a line Commands could not read: a syntax error, a line longer than Limits.Bytes, scripts
// nested past Limits.Depth, scripts that together are too long to read (the words env -S makes it copy and
// the Prefixes a script's commands carry count too), an option of sudo, doas or env that it does not know,
// an option of a shell, or a name of one, that is not on its list, or a long option of time, nice or timeout
// that it does not know. The error says which. A caller that guards a command treats such a line as one that
// may run it.
var ErrUnparsed = errors.New("bash: line not parsed")

const (
	defaultDepth = 8
	defaultBytes = 256 << 10
	// deepest keeps the arithmetic on Depth from overflowing.
	deepest = 1 << 20
)

// Command is one simple command of a line.
type Command struct {
	// Words are the command's words with their quotes removed, the program first, as written: a path
	// stays a path. A part the shell would expand stays as its source text.
	Words []string
	// Literal is false when a word of Words holds something the shell expands, so the program may
	// be given other words: a variable, a substitution, a glob, a brace list or a leading tilde. It
	// speaks of Words only: each of Prefixes has its own Literal, and a guard reads both.
	Literal bool
	// Prefixes are the assignments and wrappers that stood before the command and are not in Words,
	// in the order written, outermost first; nil when there are none. A command of a script that a
	// shell, eval or trap reads has those that stood around the script first, then its own. What
	// another command of the line sets (export GIT_DIR=x; git push, or cd x && git push) is not
	// carried: that is a command of its own.
	Prefixes []Prefix
}

// Limits bound what Commands reads. The zero value is the default of each.
type Limits struct {
	// Depth is how many times a script may hold a further script, for sh -c or eval or in a shell's
	// heredoc; 0 or less means 8.
	Depth int
	// Bytes is the longest line read; 0 or less means 256 KiB. All the scripts read for one line,
	// the line among them, are held to Bytes times one more than Depth.
	Bytes int
}

// word is one word of a command, quotes removed.
type word struct {
	text    string
	literal bool
	// expanded are the parts of text that stand for what a shell expands, in order.
	expanded []span
	// evaluated is evaluatedAt of the word as it is written.
	evaluated int
	// written is the word as the line has it; "" for one that is made of another.
	written string
	// one says that the word stays one word, whatever stands in it.
	one bool
	// dollar is 1 more than where the first $ or backquote of text stands that the shell does not expand
	// where the word is written; 0 where there is none.
	dollar int
	// braced says that the word holds a brace list that the shell expands.
	braced bool
}

// span is the bytes of a text from start up to end.
type span struct{ start, end int }

// script is a text a shell reads. Its expanded parts are what the shell around it expands before
// this one reads it, so a word read from one of them is not literal.
type script struct {
	text     string
	expanded []span
	// notBash is true for one that a shell other than Bash may read, which need not know $'…'.
	notBash bool
	// other is true for one of zsh, ksh or mksh.
	other bool
	// same is true for a script of eval or trap, and for a script in one.
	same bool
	// readAgain holds the later ends, as open and at, that a reading further out reads again.
	readAgain map[span]bool
}

// holds says whether n, read from s, holds any of what the shell around s expands.
func (s script) holds(n syntax.Node) bool {
	start, end := int(n.Pos().Offset()), int(n.End().Offset())
	i, _ := slices.BinarySearchFunc(s.expanded, start, func(e span, at int) int {
		if e.end <= at {
			return -1
		}
		return 1
	})
	return i < len(s.expanded) && s.expanded[i].start < end
}

// whole is w with all of its text taken as expanded, if any of it is.
func (w word) whole() word {
	if len(w.expanded) > 0 {
		w.expanded = []span{{0, len(w.text)}}
	}
	return w
}

// reader holds what one call of Commands has left to spend and has found.
type reader struct {
	// lastDocs is how many here-documents of the readings so far end at the last line of their text.
	lastDocs int
	// reread is how many further readings of a script have been made.
	reread int
	depth  int
	budget int
	// ints are the names that are integers: Bash's own, and those of each script read so far.
	ints map[string]bool
	out  []Command
	// found is what Read gives beside out. changed and refs are the names that attributed looks up, and
	// other is true while what is read is for a shell whose assignments and options are not Bash's.
	found         Line
	changed, refs map[string]bool
	other         bool
	// outer are the entries that stood around the script being read.
	outer []Prefix
	later later
}

// Commands are the simple commands line runs, in the order the reading meets them: those of every
// list, pipeline, group, subshell, condition, loop, case, function body and command or process
// substitution, whether or not the shell would reach it. declare, export, local, readonly, typeset
// and nameref are commands too.
//
// Leading assignments are left out of Words, and so are the wrappers env, command, builtin, exec,
// nohup, time, nice, timeout, sudo and doas, with their options; all of these are the command's
// Prefixes. The word run after sudo's options is taken off with sudo, as Windows' sudo reads it, and
// sudo's options are read again after it; after -- it is the command.
//
// A wrapper, a shell and a busybox applet are known by the name of the program: what follows the last
// /, \ or :, without the dots and spaces it ends in and then without one .exe, in any case, so
// "C:\...\env.exe" and ENV are env on every system. A guard that looks for a program, git for one,
// matches Words[0] the same way: git.exe, GIT and "C:\...\git.exe" are git. A .cmd or .bat file is not
// known by the name before its dot. eval, trap, exec and builtin are the shell's own, and known only as
// written, with or without a / path before them.
//
// A wrapper with no command after it is given as written. An
// assignment that is a whole command (GIT_DIR=x; git push) is not returned and is in no Prefixes,
// though it reaches a program where the name is exported already or set -a is on: a caller that
// guards a command holds on export NAME, declare -x and set -a, which it is given. What stands before a
// function's call is on the call alone, not on the commands of the function's body
// (f() { git push; }; GIT_DIR=x f), so a guard reads the Prefixes of every command of the line.
//
// The script of sh, bash, zsh, dash, ksh, ksh93, rbash, ash or mksh
// (or sh of busybox, under any name that starts so, as busybox64u) with -c, the words of eval, and the action of trap, are read as Bash in turn, and
// their commands take the place of that command. Where a word that names what reads the script is not
// literal, the shell's or eval's or trap's, or busybox's or its applet's, as in $x/bash -c ls, the
// command is given as its own words too, and no command of the script is literal.
//
// So are the heredoc or here-string that such a shell reads as its script: one with no -c that has
// no operand, has -s, or has as its first operand /dev/stdin, /dev/fd/0, /proc/self/fd/0 or
// /proc/thread-self/fd/0. A - or -- ends the options, so a - after one is a file of that name. Any
// other literal operand is a script file, and the standard input is data. A first operand that is not literal may
// be empty, an option or the name of standard input: the shell is given as its own words, and the
// body is read too, its commands not literal.
//
// An option word, or a word an option takes, that is not literal may expand to other options, -c
// among them. Such a shell is given as its own words and no -c script of it is read; its heredoc is read
// as behind such an operand. The options of each shell are on a list, its letters and its long names, and
// for a shell other than bash and rbash the names after o too: what is literal and not on it is ErrUnparsed.
//
// +c is read as -c for bash, rbash, dash and zsh, and is ErrUnparsed for the others. +s is read as -s for
// bash and rbash. Another shell may run its first operand behind +s, so it is given as its own words too.
// bash, rbash and sh take a long option of Bash behind one dash too, before the first short option: bash
// -posix -c ls runs ls, and in bash -x -posix the -posix is letters. For sh, one that takes a word or behind
// which Bash runs no script, as --rcfile and --help, is ErrUnparsed. A lone + ends the options of zsh, ksh,
// ksh93 and mksh, and is a word with no letters for the others. O takes a word for bash, rbash and sh. It
// is ErrUnparsed where zsh or a ksh has an o with letters after it, and where a letter that takes a word is
// followed by a word that begins with - or +. sh is read as Bash or dash, not as zsh or ksh under that
// name. bash and rbash with -i and --rcfile or --init-file run that file before the script, so they are
// given as their own words too, and no command of the script is literal.
//
// The heredoc is the last redirect of the command's standard input, and a redirect on a group or a
// loop around the command is not followed. When its delimiter is not quoted the shell expands the
// body first, and a word that holds an expansion is not literal. Any other shell is given as its own
// words.
//
// A carriage return is an ordinary byte of its word, as Bash on Linux and macOS has it: a line end
// does not take it, and it is no blank. Git for Windows' Bash drops each one it reads, at a line's end,
// inside a line, in quotes and in a here-document's delimiter (measured with 2.56.1). So a line, or a
// script in it, that holds one gives the commands of both readings, those that keep it first, and a
// guard reads them all: one equal in every field is given once, so a caller must not count the commands
// or take the last as the line's last. It is ErrUnparsed when either reading is, so a script file whose
// lines end in CR LF can be, one with an if and then for instance.
//
// A script's carriage return counts where the line writes it as an escape too, as in bash -c $'a\r' or
// env -S's \r, at every depth. Scripts read both ways inside one another can double the work at each
// depth, and Limits holds it: the line is ErrUnparsed. A carriage return that only a program would make,
// as printf's \r does, is not read.
//
// $'…' is decoded as Bash decodes it, \cX among its escapes, and an escape that gives a NUL ends it.
// A line is ErrUnparsed on these escapes, which Bash's release or the locale decides: \u or \U with a
// digit, \c?, \c\\, \c at the end, and \c before a byte 0x01 or one of 0x80 or above. $"…" is
// ErrUnparsed: it may be translated, and the line does not show to what. $'…' is ErrUnparsed too in a
// script for any shell but bash and rbash, which may not know it, and in what eval or trap reads there.
//
// So is a text, the line or a script in it, that holds a $, one or more backslashes and a newline in a
// row, or a comment that ends in a backslash, or a carriage return both at a line end and elsewhere.
// A carriage return that ends the text counts as one elsewhere only where a reading holds a
// here-document whose end line is the last line of its text. A text with a here-document and carriage
// returns can be ErrUnparsed; written with plain line ends it has none of that.
// So is a here-document whose end word is not one plain or quoted string. Commands looks in the text
// for the lines of each, from the line after the one that opens it to the first line that is the end
// word, and is ErrUnparsed where the parser starts or ends the document elsewhere, or where it is in
// backquotes. So is one in a substitution with a line that starts with its end word and goes on to a ).
//
// A here-document in $(…), <(…) or >(…) is read where the substitution is closed after the document's
// lines, and by the ) that a count of parentheses finds too, or where the count finds none. Where the
// count closes it before that ) the line is ErrUnparsed. Where a count closes it later, the line is read
// again for each such end, with all from the substitution's start to that ) taken for $(:), <(:) or
// >(:), and is ErrUnparsed where one of those readings fails or gives a command, but the :, that the
// first does not.
// The count goes from the substitution's start towards the end of the text and takes the lines of
// here-documents as shell text. It passes over '…', $'…', "…", a backquote pair, a byte after a
// backslash, and a comment, which for a substitution in "…" or a <( or >( it does both ways, passing
// over it and not, and for any other passes over: here a # after a blank or a
// newline, with each backslash and newline taken out, up to the end of the first line that does not
// end in a backslash. A "…" that holds a $(, ${ or $[ with a quote, a backslash or a comment in it, or
// one not closed before the string's end, is not counted over, and the line is ErrUnparsed, as is one
// whose counts or further readings would be too many.
//
// A substitution with a here-document that starts with a # is ErrUnparsed, whatever the count finds, and
// so is one in "…" with a line that has a # and ends in a backslash.
//
// A here-document in a substitution is
// read only where all around it is of these: a command's word, bare or in "…", an assignment's value, a
// redirection's target or unquoted body, another $(…), <(…) or >(…), $((…)), the elements of a=(…),
// [[…]], a case word or pattern, and the commands that hold commands. Anywhere else, as in ${…},
// $[…], ((…)), a for ((…)) or an assignment's subscript, the line is ErrUnparsed, as is one with a $' in
// a here-document of a substitution in the body of another.
//
// A ${…} with / or // is ErrUnparsed, wherever it stands, where a $ or a backquote stands as quoted or
// escaped text after a / that is in quotes in its pattern. So is one whose pattern has a $'…' with \u or \U
// and a hex digit, \c?, \c\\, \c at the end, or \c before a byte 0x01 or 0x80 or above: write the character itself.
//
// A '…' with a $(, ${, $[ or backquote, or a $'…' with an escape that may stand for one, is ErrUnparsed
// where it is in a ${…} that is in "…", in the body of an unquoted here-document or in $((…)) or $[…], and
// where it is in the offset or length of a ${…}. So is arithmetic that holds a $ or a backquote as quoted or
// escaped text, or a $'…' with an escape: in $((…)), $[…], ((…)) or a for ((…)), in the offset or length of
// a ${…}, or in a subscript of an element of a=(…), of an assignment or of a parameter. Such text in the
// pattern of a #, ##, %, %%, / or // is read, as in $(( ${price//\$/} * 100 )), where the arithmetic is a
// $((…)), a subscript of an assignment or of a parameter, or the offset or length of a ${…}, and is in no
// $[…] and no other ${…}, and where the pattern is made of plain text, '…' and "…" alone, none of them with a }, each
// $ and backquote outside '…' after a backslash. For / and // none of the quoted parts has a /, and in a
// subscript of an assignment or of a parameter the pattern has no , in it. A # that stands right after
// a quoted part, a substitution, an expansion or the = of an element of a=(…), and that the parser takes to
// start a comment, is ErrUnparsed. So is a $'…' with one of those in a substitution that is in a ${…} in
// "…" or in the lines of a here-document. A substitution in "…" that holds a comment,
// a <( or >( that holds one, and a $( with one right after an operator, with no blank, have the two counts of
// one with a here-document, so that a parenthesis in a comment does not move the end: take the comment out of
// the substitution, or balance its parentheses. So is a $( with a #
// right after it: put a blank or a line end after the $(. So is a quoted or escaped $ or backquote inside
// the […] of a word that Bash evaluates again: of let, of a comparison or -v in [[ ]], of test -v, printf -v,
// read, declare, typeset, local, export, getopts, unset and wait -p, and in a value under declare -i or -n, also
// behind builtin and command; set it in a variable in a line before.
//
// So is a <( or >( in arithmetic, or in a word that Bash takes as arithmetic, judged with the quoting
// taken off: in a […], and outside one where something of it is quoted. In a […] it is ErrUnparsed too
// where a < or > stands right before an expansion, and where an expansion stands right before a (.
// Write a blank, as in a[i < (b+1)].
//
// So is a line that evaluates a name or an expansion and has a text with a quoted or escaped $, backquote, <(
// or >( in a […]. It evaluates one in arithmetic that holds a name or an expansion, in ${!x} and ${!x[0]} (but
// not ${!x[@]} alone, which lists keys), and in a name, a value or a word that is taken as arithmetic and
// holds one. The texts are: a value given to a name, behind a wrapper too; the words of set, of a call to a
// function that the line defines, and of echo and printf; and a here-string or here-document. Where an
// expansion stands in a […] of what is evaluated, as in ((a[$i]++)), a text counts with no […] around its $:
// write ((a[i]++)). A here-string or here-document is such a text whatever command it feeds, one that writes a
// file too: write that file in a line of its own.
//
// So is a ${…@P}, whatever the line holds: Bash 4.4 and later expand the value as a prompt, which runs a
// $(…) in it.
//
// So is a quote, a backslash, a backquote, <(, >(, $(, ${ or $[ in an extended pattern outside ${…}, as
// in [[ x == @($(a)) ]], and a command that starts with an extended pattern, as !(a). So is a <( or >(
// written as text, with no backslash that escapes it, in the word or pattern of a ${…}, in double quotes
// around it too, or in a =~ pattern.
//
// So is a line that gives declare, typeset or local, or export or readonly with -a or -A, a value that
// starts with an expansion, and has a text, or the value in a text as name=(…), that starts with ( and
// holds a quoted or escaped $, backquote, <( or >(. Where such a declaration takes a word with an
// expansion, and the word has a value that starts with (, or no = written before the expansion, as
// "m=($x)" and "$k=$v", any such text counts, whatever it starts with.
//
// So are these, which may run what the line does not list: compgen with -W, -C or -F, mapfile or
// readarray with -C, jobs -x and hash -p, and these where an option that is not written out may be one of
// those, as in compgen -c "$x" (write compgen -c -- "$x"); fc, but to list with -l and words written out;
// alias with a = or an expansion; BASH_ALIASES or BASH_CMDS given a value; and ! expansion: set -H and
// set -o histexpand, behind a word that is not shown too, as in set $o -H, shopt -s histexpand with -o or
// without, a shell started with ! expansion switched on, and a value of SHELLOPTS that holds histexpand.
// A switch that the line does not show, as in set $o, set -o "$x" or shopt -so "$x", is not refused: such
// an option is in the options that Read gives, with a name that is not known, for a caller to hold.
// bash -i with its script on the input has ! expansion on by itself. Refused too is . or source of /dev/stdin,
// /dev/stdout, /dev/stderr, /dev/fd/N, /proc/self/fd/N or /proc/thread-self/fd/N. set -o history alone is
// read, as are complete and bind -x, whose commands run when a person types a key, and command -v fc, which
// only asks whether fc is there.
//
// And where a getopts may take its arguments from around it, OPTARG is expanded into a value and the
// line evaluates a name or an expansion, a quoted or escaped $ in a […] counts in any word of a command
// and any value.
//
// Commands does not follow a text that is not on the line, as one of a file, of the environment or of the
// output of a command other than echo and printf, or a value put together from pieces, as in
// declare -a "m=$a$b". So a declaration that takes its word from there is not refused: after
// read -r x <file, declare -a "$x" may run what the file holds. PS0, PS1, PS4, PROMPT_COMMAND, BASH_ENV,
// ENV, SHELLOPTS and BASH_FUNC_name%%, which Bash may act on by itself, are in the assignments that Read
// gives, for a caller to hold.
//
// So is a quoted or escaped $ or backquote inside a […]:
//
//   - In a value given to BASHPID, HISTCMD, LINENO, OPTIND, RANDOM, SECONDS or SRANDOM.
//   - In a value given to a name that has -i, -n or an option that is not written out. The line, or a
//     script in it that is read, gives the name that option.
//   - In a value given to any name, once -i or -n stands with a name that is not written out, or an
//     option and a name of one declaration both come from expansions, or may come from one expansion
//     that can give several words, or a script of eval or trap gives a name -i or -n.
//   - In a word of any command, or in a value given to any name, where a getopts may take its
//     arguments from around it and OPTARG is an integer.
//   - In a here-document or here-string of any statement, where the line has a read, mapfile or readarray
//     of an integer, or a select where REPLY is one. A mapfile or readarray with an option that is not
//     written out counts as one of an integer.
//   - Where read, printf -v or a declaration takes its name from an expansion.
//   - After an option that is not written out of declare, typeset, local, export, readonly, read,
//     printf or wait.
//   - In the word of test or [ after a word that is not written out.
//   - Where an expansion gives the [ or the ].
//
// For read and printf -v, a value is what they get in their own statement. Set the text in a variable
// in a line before.
//
// So is a program word with more than one brace list, or with a sequence: write the program out.
//
// So is a quoted or escaped $ or backquote in a quoted (…) value of declare, typeset or local, and of
// export or readonly with -a or -A: Bash may take it for the elements of an array. Set it in a variable in
// a line before, or write the array without the quotes.
// No shell's own rules but Bash's are promised for a script that is read as Bash.
//
// In the body of a here-document with an unquoted end word, a $(, backquote or ${ that holds a
// backslash before a line end or, under <<-, a line that starts with a tab, is ErrUnparsed.
//
// A line it cannot read is ErrUnparsed, and no command is returned with it.
func Commands(line string, l Limits) ([]Command, error) {
	got, err := Read(line, l)
	return got.Commands, err
}

// readLine reads line for Read.
func readLine(line string, l Limits) (*reader, error) {
	if l.Depth <= 0 {
		l.Depth = defaultDepth
	}
	if l.Bytes <= 0 {
		l.Bytes = defaultBytes
	}
	if len(line) > l.Bytes {
		return nil, fmt.Errorf("%w: it is longer than %d bytes", ErrUnparsed, l.Bytes)
	}
	r := &reader{depth: min(l.Depth, deepest), budget: math.MaxInt, changed: map[string]bool{}, refs: map[string]bool{}}
	if l.Bytes <= math.MaxInt/(r.depth+1) {
		r.budget = l.Bytes * (r.depth + 1)
	}
	if err := r.read(script{text: line}, 0); err != nil {
		return nil, err
	}
	if err := r.later.error(r.ints); err != nil {
		return nil, err
	}
	if err := runsLater(r.found); err != nil {
		return nil, err
	}
	return r, nil
}

// spend takes n bytes of script from the budget.
func (r *reader) spend(n int) error {
	if n > r.budget {
		return fmt.Errorf("%w: its scripts are together too long", ErrUnparsed)
	}
	r.budget -= n
	return nil
}

// cutDollarText is a $ that a backslash and a newline cut from what follows it, with the backslashes
// that backquotes take one off.
var cutDollarText = regexp.MustCompile(`\$\\+\n`)

// cutDollar is the error of a text in which a backslash and a newline follow a $. Bash takes the two
// out before it reads on, so what the $ begins is not what stands there. It is read by the text
// alone, with carriage returns out, so that both readings of a text that holds them are covered.
func cutDollar(text string) error {
	if cutDollarText.MatchString(strings.ReplaceAll(text, "\r", "")) {
		return fmt.Errorf("%w: a backslash and a newline cut what follows a $", ErrUnparsed)
	}
	return nil
}

var errMixedCR = fmt.Errorf("%w: a carriage return stands both at a line end and elsewhere", ErrUnparsed)

// mixedCR says whether text holds a carriage return before a line end and another one elsewhere.
func mixedCR(text string) bool {
	return strings.Contains(text, "\r\n") && strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\r")
}

// read adds the commands of s, which is depth scripts inside the line: for one that holds a carriage
// return, those with each kept and then those with each removed.
func (r *reader) read(s script, depth int) error {
	if err := cutDollar(s.text); err != nil {
		return err
	}
	if !strings.Contains(s.text, "\r") {
		return r.walk(s, s.text, 0, depth)
	}
	// A shell that drops a carriage return before a line end and keeps any other one runs what neither
	// reading gives, so a text that holds one of each is not read. One that ends the text is left out of
	// the count, as it changes only the last word, which the two readings give both ways, but not where a
	// reading holds a here-document that ends at the last line: there it can decide which line ends it.
	if mixedCR(strings.TrimSuffix(s.text, "\r")) {
		return errMixedCR
	}
	in, err := standIn(s.text)
	if err != nil {
		return err
	}
	from, lastDocs := len(r.out), r.lastDocs
	assigns, sums, options := len(r.found.Assignments), len(r.found.Arithmetic), len(r.found.Options)
	if err := r.walk(s, strings.ReplaceAll(s.text, "\r", string([]byte{in})), in, depth); err != nil {
		return err
	}
	mid := len(r.out)
	midAssigns, midSums, midOptions := len(r.found.Assignments), len(r.found.Arithmetic), len(r.found.Options)
	removed := withoutCR(s)
	if err := r.walk(removed, removed.text, 0, depth); err != nil {
		return err
	}
	if r.lastDocs > lastDocs && mixedCR(s.text) {
		return errMixedCR
	}
	r.out = once(r.out, from, mid, whole)
	r.found.Assignments = once(r.found.Assignments, assigns, midAssigns, itself[Assign])
	r.found.Arithmetic = once(r.found.Arithmetic, sums, midSums, itself[Text])
	r.found.Options = once(r.found.Options, options, midOptions, itself[Option])
	return nil
}

// parse is the syntax of s, for walk, which has parsed and in from its caller. It is ErrUnparsed where the
// parser may read otherwise than Bash does. last is how many of its here-documents end at its last line.
func (s script) parse(parsed string, in byte) (file *syntax.File, last int, later []overrun, err error) {
	file, err = syntax.NewParser(syntax.Variant(syntax.LangBash), syntax.KeepComments(true)).Parse(strings.NewReader(parsed), "")
	if err != nil {
		if in != 0 {
			err = restoreError(err, in)
		}
		return nil, 0, nil, fmt.Errorf("%w: %w", ErrUnparsed, err)
	}
	if in != 0 {
		restore(file, in)
	}
	last, later, err = s.unsure(file)
	return file, last, later, err
}

// walk adds the commands of s. parsed is what the parser is given, byte for byte as long as s.text,
// and in, unless it is 0, the byte that stands there for a carriage return.
func (r *reader) walk(s script, parsed string, in byte, depth int) error {
	if depth > r.depth {
		return fmt.Errorf("%w: its scripts are nested more than %d deep", ErrUnparsed, r.depth)
	}
	if err := r.spend(len(s.text)); err != nil {
		return err
	}
	file, last, later, err := s.parse(parsed, in)
	if err != nil {
		return err
	}
	r.lastDocs += last
	from := len(r.out)
	// timed are the calls that follow the shell's own time word, each with that word and its -p.
	timed := map[syntax.Command][]word{}
	// fed are the heredocs and here-strings that commands read.
	fed := map[syntax.Command]*syntax.Redirect{}
	err = r.integers(s, file)
	syntax.Walk(file, func(n syntax.Node) bool {
		if err != nil {
			return false
		}
		if err = s.evaluatesIntegers(n, r.ints); err != nil {
			return false
		}
		r.gathers(s, n)
		r.note(s, n)
		switch n := n.(type) {
		case *syntax.Stmt:
			if h := input(n.Redirs); h != nil {
				fed[n.Cmd] = h
			}
		case *syntax.TimeClause:
			if n.Stmt != nil {
				w := []word{{text: "time", literal: true}}
				if n.PosixFormat {
					w = append(w, word{text: "-p", literal: true})
				}
				timed[n.Stmt.Cmd] = w
			}
		case *syntax.DblQuoted, *syntax.SglQuoted, *syntax.ParamExp, *syntax.ExtGlob:
			err = s.refuses(n)
		case *syntax.CallExpr:
			err = r.call(s, n, timed[n], fed[n], depth)
		case *syntax.DeclClause:
			err = r.declaration(s, n)
		case *syntax.LetClause, *syntax.BinaryTest, *syntax.UnaryTest:
			err = s.evaluatesWords(n)
		}
		return err == nil
	})
	if err != nil {
		return err
	}
	return r.readLater(reading{s: s, parsed: parsed, in: in, depth: depth, later: later, from: from})
}

// reading is one walk of a script: what walk was given, the later ends found in s, and from, where
// the commands of s start in r.out.
type reading struct {
	s      script
	parsed string
	in     byte
	depth  int
	later  []overrun
	from   int
}

// readLater reads w.s again with each later end that no reading before this one has taken.
func (r *reader) readLater(w reading) error {
	for _, l := range w.later {
		if !w.s.readAgain[span{l.open, l.at}] {
			if err := r.again(w, l); err != nil {
				return err
			}
		}
	}
	return nil
}

var errPrompt = fmt.Errorf("%w: ${…@P} expands a value as a prompt, which runs what it holds; set or print the value without @P", ErrUnparsed)

var errPattern = fmt.Errorf("%w: an extended pattern that holds a quote, a backslash, a substitution or a ${…}, as @($(…)), is not read; set its value in a variable in a line before", ErrUnparsed)

// substitutes matches what may start a substitution in the text of a pattern.
var substitutes = regexp.MustCompile("`|[<>]\\(|\\$[({\\[]")

// refuses is the error of a part of s that runs or gives what the line does not: a $"…" and a ${…@P}
// anywhere, a <( or >( kept as text in a ${…} or a =~ pattern, an extended pattern outside ${…} that
// holds a quote, a backslash, a substitution or a ${…}, and a $'…' where its shell may not be Bash.
func (s script) refuses(n syntax.Node) error {
	if keepsPair(n) {
		return errPair
	}
	switch q := n.(type) {
	case *syntax.ParamExp:
		// The operator starts the word, whatever stands behind it.
		if q.Exp != nil && q.Exp.Op == syntax.OtherParamOps && q.Exp.Word != nil && len(q.Exp.Word.Parts) > 0 {
			if op, ok := q.Exp.Word.Parts[0].(*syntax.Lit); ok && strings.HasPrefix(op.Value, "P") {
				return errPrompt
			}
		}
	case *syntax.ExtGlob:
		// A quote or a backslash may end the pattern elsewhere than Bash ends it.
		if strings.ContainsAny(q.Pattern.Value, `'"\`) || substitutes.MatchString(q.Pattern.Value) {
			return errPattern
		}
	case *syntax.DblQuoted:
		if q.Dollar {
			return fmt.Errorf("%w: the line does not show what $\"…\" is translated to", ErrUnparsed)
		}
	case *syntax.SglQuoted:
		if q.Dollar && s.notBash {
			return fmt.Errorf("%w: a shell that is not Bash may not read $'…' as Bash does", ErrUnparsed)
		}
	}
	return nil
}

// call adds what one simple command of s runs.
func (r *reader) call(s script, c *syntax.CallExpr, timed []word, fed *syntax.Redirect, depth int) error {
	if len(c.Args) == 0 {
		return nil
	}
	words, err := s.callWords(timed, c)
	if err != nil {
		return err
	}
	written := words[len(timed):]
	words, own, err := r.readable(words)
	if err != nil {
		return err
	}
	r.builtin(s, words)
	var assigned []Prefix
	for _, a := range c.Assigns {
		w, err := assignment(s, a)
		if err != nil {
			return err
		}
		assigned = append(assigned, prefix(Assignment, w))
	}
	// The shell's time stands before the assignments, every other wrapper after them.
	at := 0
	if len(timed) > 0 && len(own) > 0 {
		at = 1
	}
	own = slices.Insert(own, at, assigned...)
	inner, scripted := scriptOf(words)
	r.takesWords(written, words)
	reads, may := false, false
	if !scripted && fed != nil {
		reads, may = readsInput(words)
	}
	if !scripted && !reads && !may {
		return r.add(words, own)
	}
	around := r.outer
	defer func() { r.outer = around }()
	if len(own) > 0 {
		outer, err := r.inherit()
		if err != nil {
			return err
		}
		r.outer = append(outer, own...)
	}
	if scripted {
		return r.run(words, s.hands(inner, words), !named(words), depth)
	}
	inner, err = feed(s, fed)
	if err != nil {
		return err
	}
	return r.run(words, s.hands(inner, words), may || !named(words), depth)
}

// hands is inner, the script that words, a command of s, hands on, with what it takes from both.
func (s script) hands(inner script, words []word) script {
	inner.notBash, inner.other = notBash(words, s.notBash), s.other || otherShell(words)
	_, _, shell := shellArgs(words)
	inner.same = s.same || !shell
	return inner
}

// readable takes the wrappers off words, and is ErrUnparsed where what is left is a shell whose options
// the line does not show how to read.
func (r *reader) readable(words []word) ([]word, []Prefix, error) {
	words, own, err := r.unwrap(words)
	if err == nil {
		err = unread(words)
	}
	return words, own, err
}

// notBash says whether what words hands a script to may be a shell other than Bash: any shell but
// bash and rbash, and for eval and trap the one they are in, around.
func notBash(words []word, around bool) bool {
	if _, _, ok := shellArgs(words); !ok {
		return around
	}
	name := knownAs(words[0].text)
	return name != "bash" && name != "rbash"
}

// run adds what the shell words reads from inner. When it only may read it, when a word that names what
// reads it is not literal, or when it may run an rcfile first, the shell is added too and no command of
// inner is literal.
func (r *reader) run(words []word, inner script, may bool, depth int) error {
	may = may || runsRcfile(words)
	if may {
		// r.outer already ends with the shell's own entries.
		if err := r.add(words, nil); err != nil {
			return err
		}
	}
	first := len(r.out)
	if err := r.read(inner, depth+1); err != nil {
		return err
	}
	for i := first; may && i < len(r.out); i++ {
		r.out[i].Literal = false
	}
	return nil
}

// runsRcfile says whether words is bash or rbash that may run the file of --rcfile or --init-file before
// its script: it has one of them, and -i.
func runsRcfile(words []word) bool {
	name, args, ok := shellArgs(words)
	if !ok || (name != "bash" && name != "rbash") {
		return false
	}
	o := options(name, args)
	return o.rcfile && o.interactive
}

// named says whether the words that name what reads a script are literal: the first, and behind
// busybox the applet.
func named(words []word) bool {
	return words[0].literal && (!busybox(knownAs(words[0].text)) || words[1].literal)
}

// add adds the command words, whose own entries are own, behind those of the script it is in.
func (r *reader) add(words []word, own []Prefix) error {
	around, err := r.inherit()
	if err != nil {
		return err
	}
	c := Command{Words: make([]string, len(words)), Literal: true, Prefixes: append(around, own...)}
	for i, w := range words {
		c.Words[i] = w.text
		c.Literal = c.Literal && w.literal
	}
	r.out = append(r.out, c)
	return nil
}

// scriptOf is the script the command words hands to a shell to read: that of sh -c and its like
// (busybox sh -c too), the words of eval joined by one space, or the action of trap.
func scriptOf(words []word) (script, bool) {
	if name, args, ok := shellArgs(words); ok {
		return dashC(name, args)
	}
	switch path.Base(words[0].text) {
	case "trap":
		// trap [--] action sigspec...: a lone word runs nothing, nor does a lone -. Any other first word is
		// the action, one that starts with a dash too: zsh's trap has no options, so -x; git push runs there.
		rest := words[1:]
		if len(rest) > 0 && rest[0].text == "--" {
			rest = rest[1:]
		}
		if len(rest) < 2 || rest[0].text == "-" {
			return script{}, false
		}
		return rest[0].script(), true
	case "eval":
		rest := words[1:]
		if len(rest) > 0 && rest[0].text == "--" {
			rest = rest[1:]
		}
		return joined(rest), len(rest) > 0
	}
	return script{}, false
}

// script is w as the text a shell reads.
func (w word) script() script { return script{text: w.text, expanded: w.expanded} }

// joined is the script eval makes of words: their texts with one space between them.
func joined(words []word) script {
	var b strings.Builder
	var expanded []span
	for i, w := range words {
		if i > 0 {
			b.WriteByte(' ')
		}
		for _, e := range w.expanded {
			expanded = append(expanded, span{b.Len() + e.start, b.Len() + e.end})
		}
		b.WriteString(w.text)
	}
	return script{text: b.String(), expanded: expanded}
}

func busybox(name string) bool { return strings.HasPrefix(name, "busybox") }

// shellArgs are the name and the arguments of the shell words runs, if it runs one. busybox's applets go by
// no name: each reads its options as letters.
func shellArgs(words []word) (string, []word, bool) {
	switch name := knownAs(words[0].text); name {
	case "sh", "bash", "zsh", "dash", "ksh", "ksh93", "rbash", "ash", "mksh":
		return name, words[1:], true
	default:
		if busybox(name) && len(words) > 1 {
			switch knownAs(words[1].text) {
			case "sh", "ash", "bash":
				return "", words[2:], true
			}
		}
	}
	return "", nil, false
}

// unread is ErrUnparsed for the words of a shell where the line does not show how it reads an option.
func unread(words []word) error {
	name, args, ok := shellArgs(words)
	if !ok {
		return nil
	}
	switch o := options(name, args); {
	case o.attached:
		return fmt.Errorf("%w: %s may take the rest of a word of options as a name, or the next word", ErrUnparsed, name)
	case o.unknown:
		return fmt.Errorf("%w: %s has a word of options that is not on its list", ErrUnparsed, cmp.Or(name, "busybox's shell"))
	}
	return nil
}

// readsInput says whether words is a shell that reads its standard input as its script, or only may:
// one with no -c reads it that has -s, no operand or one that names standard input, and may read it
// when its options or its first operand are not literal.
func readsInput(words []word) (reads, may bool) {
	name, args, ok := shellArgs(words)
	if !ok {
		return false, false
	}
	o := options(name, args)
	i := o.operand
	switch {
	// After -- or - an operand is no option, so with -s it changes nothing.
	case !o.sure || (i < len(args) && !args[i].literal && (!o.stdin || !o.ended)):
		return false, true
	case o.command:
		return false, false
	case i >= len(args) || (o.stdin && (!o.plusStdin || name == "bash" || name == "rbash")):
		return true, false
	}
	switch args[i].text {
	case "/dev/stdin", "/dev/fd/0", "/proc/self/fd/0", "/proc/thread-self/fd/0":
		return true, false
	}
	// Only +s under another shell is left with stdin set.
	return false, o.stdin
}

// dashC is the script among a shell's arguments: the first word after its option words, when one of
// those is a cluster of short options that holds c and all of them are literal.
func dashC(name string, args []word) (script, bool) {
	o := options(name, args)
	if !o.sure || !o.command || o.operand >= len(args) {
		return script{}, false
	}
	return args[o.operand].script(), true
}

// shellOptions is what a shell's option words say.
type shellOptions struct {
	// command and stdin are true when a cluster of short options holds c or s, and ended when -- or -
	// closed the options.
	command, stdin, ended bool
	// plusStdin is true when a word that begins with + holds s.
	plusStdin bool
	// attached is true when the shell may take the rest of a word of short options as the name of an o.
	attached bool
	// rcfile is true when --rcfile or --init-file stands, with one dash or two, and interactive when a word of
	// letters behind - holds i.
	rcfile, interactive bool
	// unknown is true when an option word holds a letter or a long name, or an o takes a name, that is not on
	// the shell's list.
	unknown bool
	// sure is false when an option word, or a word an option takes, is not literal.
	sure bool
	// operand is the index of the first operand, len(args) or more when there is none.
	operand int
}

// bashLongOptions says whether long, a name without its dashes, is one of Bash's long options, and how many
// words it takes. Bash reads one behind one dash as behind two, as long as no short option stands before it.
func bashLongOptions(long string) (words int, known bool) {
	switch long {
	case "init-file", "rcfile":
		return 1, true
	case "debug", "debugger", "dump-po-strings", "dump-strings", "help", "login", "noediting", "noprofile",
		"norc", "posix", "pretty-print", "protected", "restricted", "rpm-requires", "verbose", "version", "wordexp":
		return 0, true
	}
	return 0, false
}

// oneDashLong says whether the shell name reads a as a long option of one dash, where no short option stands
// before it, and how many words it takes.
func oneDashLong(name, a string) (int, bool) {
	n, ok := bashLongOptions(a[1:])
	if !ok || a[0] != '-' || (name != "bash" && name != "rbash" && name != "sh") {
		return 0, false
	}
	return n, true
}

// shellLetters are the letters the shell name takes as options, and those of them that take a word. An option
// with any other letter is ErrUnparsed. sh may be Bash or dash, and has the letters of both. The name of
// busybox's applets is empty, and they are ash.
func shellLetters(name string) (flags, takeWord string) {
	switch name {
	case "bash", "rbash":
		return "abcefhiklmnprstuvxBCDEHIPT", "oO"
	case "sh":
		return "abcefhiklmnpqrstuvxBCDEHIPTV", "oO"
	case "dash":
		return "abcefilmnqsuvxCEIV", "o"
	case "zsh":
		return "0123456789acdefghiklmnprstuvwxyBCDEFGHIJKLMNOPQRSTUVWXYZ", "o"
	case "ksh", "ksh93":
		return "abcefhiklmnprstuvxBCDEGH", "o"
	case "mksh":
		return "abcefhiklmnprsuvxCUX", "o"
	}
	return "abcefilmnsuvxCEI", "o"
}

// attachedOption says whether the shell name may take what follows an o in a word of short options as that
// option's name, and a is such a word. Bash takes the next word.
func attachedOption(name, a string) bool {
	switch name {
	case "zsh", "ksh", "ksh93", "mksh":
		o := strings.IndexByte(a, 'o')
		return !strings.HasPrefix(a, "--") && o > 0 && o < len(a)-1
	}
	return false
}

// optionAsName says whether a letter of the word a that takes a word would take, of the words after it, one
// that begins as an option does. The shell name may read the rest of a as that word instead.
func optionAsName(name, a string, after []word) bool {
	if strings.HasPrefix(a, "--") {
		return false
	}
	_, takeWord := shellLetters(name)
	n := 0
	for _, c := range a[1:] {
		if !strings.ContainsRune(takeWord, c) {
			continue
		}
		if n < len(after) && after[n].literal && (strings.HasPrefix(after[n].text, "-") || strings.HasPrefix(after[n].text, "+")) {
			return true
		}
		n++
	}
	return false
}

// options reads the option words of the shell name.
func options(name string, args []word) shellOptions {
	o := shellOptions{sure: true}
	i := 0
	// leading is true until the first short option: Bash reads long ones of one dash only there.
	leading := true
	for i < len(args) {
		a := args[i].text
		if endsOptions(name, a) {
			o.ended = true
			i++
			break
		}
		if !optionWord(a) {
			break
		}
		n, long := o.word(name, args[i], args[i+1:], leading)
		leading = leading && (long || strings.HasPrefix(a, "--"))
		next := i + 1 + n
		for ; i < next && i < len(args); i++ {
			o.sure = o.sure && args[i].literal
		}
		i = next
	}
	o.operand = i
	return o
}

// word reads the option word w of the shell name, with the words after it, into o, and says how many of
// those it takes, and whether it was read as a long option of one dash, which only a leading one is.
func (o *shellOptions) word(name string, w word, after []word, leading bool) (int, bool) {
	a := w.text
	n, long := 0, false
	if leading {
		n, long = oneDashLong(name, a)
	}
	if !long {
		var known bool
		n, known = o.option(name, a)
		// A word that is not literal is not refused for how it is spelled.
		if w.literal {
			o.attached = o.attached || attachedOption(name, a) || optionAsName(name, a, after)
			o.unknown = o.unknown || !known || unknownName(name, a, after)
		}
	}
	// Behind two dashes, longOption says it.
	o.unknown = o.unknown || (long && name == "sh" && w.literal && readApart(a[1:]))
	if long || strings.HasPrefix(a, "--") {
		l := strings.TrimLeft(a, "-")
		o.rcfile = o.rcfile || l == "rcfile" || l == "init-file"
	}
	return n, long
}

// optionWord says whether a is read as an option word, where it does not end the options. A lone - does.
func optionWord(a string) bool {
	return a == "+" || (len(a) >= 2 && (a[0] == '-' || a[0] == '+'))
}

// endsOptions says whether a ends the options of the shell name. A lone + ends those of zsh and the kshs, and
// is a word with no letters for the others.
func endsOptions(name, a string) bool {
	switch name {
	case "zsh", "ksh", "ksh93", "mksh":
		if a == "+" {
			return true
		}
	}
	return a == "--" || a == "-"
}

// unknownName says whether a word an o of a takes, of the words after it, is literal and no name on the
// shell name's list. Bash and rbash refuse such a name themselves.
func unknownName(name, a string, after []word) bool {
	if name == "bash" || name == "rbash" || strings.HasPrefix(a, "--") {
		return false
	}
	_, takeWord := shellLetters(name)
	n := 0
	for _, c := range a[1:] {
		if !strings.ContainsRune(takeWord, c) {
			continue
		}
		if c == 'o' && n < len(after) && after[n].literal && !optionName(name, after[n].text) {
			return true
		}
		n++
	}
	return false
}

// optionName says whether option is on the list of names the shell name takes after o: those of Bash's
// set -o, and for zsh some of its own.
func optionName(name, option string) bool {
	switch option {
	case "allexport", "braceexpand", "emacs", "errexit", "errtrace", "functrace", "hashall", "histexpand",
		"history", "ignoreeof", "interactive-comments", "keyword", "monitor", "noclobber", "noexec", "noglob",
		"nolog", "notify", "nounset", "onecmd", "physical", "pipefail", "posix", "privileged", "verbose", "vi",
		"xtrace":
		return true
	case "extendedglob", "nullglob", "shwordsplit", "nomatch", "nonomatch":
		return name == "zsh"
	}
	return false
}

// longOption says whether long, the name behind the two dashes of an option of the shell name, is on the
// shell's list, and how many words it takes. One that takes a word is known only for a shell that has it:
// BusyBox's ash skips a long option it does not have, and reads the next word as its own.
func longOption(name, long string) (words int, known bool) {
	// zsh's, which takes a word.
	if long == "emulate" {
		if name == "zsh" {
			return 1, true
		}
		return 0, false
	}
	words, known = bashLongOptions(long)
	if (words > 0 && name != "bash" && name != "rbash") || (name == "sh" && readApart(long)) {
		return 0, false
	}
	return words, known
}

// readApart says whether sh reads Bash's long option long in two ways: Bash takes a word with it or runs no
// script behind it, and BusyBox's ash skips it.
func readApart(long string) bool {
	switch long {
	case "dump-po-strings", "dump-strings", "help", "init-file", "pretty-print", "rcfile", "rpm-requires",
		"version", "wordexp":
		return true
	}
	return false
}

// option reads the option word a of the shell name into o, and says how many of the words after it a takes,
// and whether the shell's list holds all of a.
func (o *shellOptions) option(name, a string) (int, bool) {
	if long, ok := strings.CutPrefix(a, "--"); ok {
		return longOption(name, long)
	}
	o.plusStdin = o.plusStdin || (a[0] == '+' && strings.Contains(a, "s"))
	o.command = o.command || strings.Contains(a, "c")
	o.interactive = o.interactive || (a[0] == '-' && strings.Contains(a, "i"))
	o.stdin = o.stdin || strings.Contains(a, "s")
	flags, takeWord := shellLetters(name)
	// ksh runs the file behind +c: only these are known to read it as -c.
	if a[0] == '+' && !slices.Contains([]string{"bash", "rbash", "dash", "zsh"}, name) {
		flags = strings.ReplaceAll(flags, "c", "")
	}
	n, known := 0, true
	for _, c := range a[1:] {
		switch {
		// Each letter that takes a word takes one of its own.
		case strings.ContainsRune(takeWord, c):
			n++
		case !strings.ContainsRune(flags, c):
			known = false
		}
	}
	return n, known
}
