// Package bash reads a Bash line and says which simple commands it runs.
//
// It reads syntax and runs nothing: it expands no variable, starts no program and looks at no file. So
// it cannot see what a variable, an alias or a script file holds, or what a program does with the text
// it is given: a quoted string and a heredoc's body are data, unless a shell reads them as its script.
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
	"errors"
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ErrUnparsed is a line Commands could not read: a syntax error, a line longer than Limits.Bytes,
// scripts nested past Limits.Depth, scripts that together are too long to read (the words env -S
// makes it copy and the Prefixes a script's commands carry count too), an option of sudo, doas or env that it does not know, or a long option of
// time, nice or timeout that it does not know. The error says which. A caller that guards a command
// treats such a line as one that may run it.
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
	// one says that the word stays one word, whatever stands in it.
	one bool
	// dollar is 1 more than where the first $ or backquote of text stands that the shell does not expand
	// where the word is written; 0 where there is none.
	dollar int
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
	// outer are the entries that stood around the script being read.
	outer []Prefix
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
// among them, and a long option it does not know may take the next word. Such a shell is given as its
// own words and no -c script of it is read; its heredoc is read as behind such an operand.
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
// So is a quoted or escaped $ or backquote inside a […]:
//
//   - In a value given to BASHPID, HISTCMD, LINENO, OPTIND, RANDOM or SRANDOM.
//   - In a value given to a name that has -i, -n or an option that is not written out. The line, or a
//     script in it that is read, gives the name that option.
//   - In a value given to any name, once -i or -n stands with a name that is not written out, or an
//     option and a name of one declaration both come from expansions, or may come from one expansion
//     that can give several words.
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
	if l.Depth <= 0 {
		l.Depth = defaultDepth
	}
	if l.Bytes <= 0 {
		l.Bytes = defaultBytes
	}
	if len(line) > l.Bytes {
		return nil, fmt.Errorf("%w: it is longer than %d bytes", ErrUnparsed, l.Bytes)
	}
	r := &reader{depth: min(l.Depth, deepest), budget: math.MaxInt}
	if l.Bytes <= math.MaxInt/(r.depth+1) {
		r.budget = l.Bytes * (r.depth + 1)
	}
	if err := r.read(script{text: line}, 0); err != nil {
		return nil, err
	}
	return r.out, nil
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
	if err := r.walk(s, strings.ReplaceAll(s.text, "\r", string([]byte{in})), in, depth); err != nil {
		return err
	}
	mid := len(r.out)
	removed := withoutCR(s)
	if err := r.walk(removed, removed.text, 0, depth); err != nil {
		return err
	}
	if r.lastDocs > lastDocs && mixedCR(s.text) {
		return errMixedCR
	}
	r.out = once(r.out, from, mid)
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
		case *syntax.DblQuoted, *syntax.SglQuoted:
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

// refuses is the error of a part of s whose text the line does not give: a $"…" anywhere, and a $'…'
// where its shell may not be Bash.
func (s script) refuses(n syntax.Node) error {
	switch q := n.(type) {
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
	words := slices.Clone(timed)
	for _, a := range c.Args {
		w, err := unquote(s, a)
		if err != nil {
			return err
		}
		words = append(words, w)
	}
	words, own, err := r.unwrap(words)
	if err != nil {
		return err
	}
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
		inner.notBash = notBash(words, s.notBash)
		return r.run(words, inner, !named(words), depth)
	}
	inner, err = feed(s, fed)
	if err != nil {
		return err
	}
	inner.notBash = notBash(words, s.notBash)
	return r.run(words, inner, may || !named(words), depth)
}

// notBash says whether what words hands a script to may be a shell other than Bash: any shell but
// bash and rbash, and for eval and trap the one they are in, around.
func notBash(words []word, around bool) bool {
	if _, ok := shellArgs(words); !ok {
		return around
	}
	name := knownAs(words[0].text)
	return name != "bash" && name != "rbash"
}

// run adds what the shell words reads from inner. When it only may read it, or a word that names what
// reads it is not literal, the shell is added too and no command of inner is literal.
func (r *reader) run(words []word, inner script, may bool, depth int) error {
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
	if args, ok := shellArgs(words); ok {
		return dashC(args)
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

// shellArgs are the arguments of the shell words runs, if it runs one.
func shellArgs(words []word) ([]word, bool) {
	switch name := knownAs(words[0].text); name {
	case "sh", "bash", "zsh", "dash", "ksh", "ksh93", "rbash", "ash", "mksh":
		return words[1:], true
	default:
		if busybox(name) && len(words) > 1 {
			switch knownAs(words[1].text) {
			case "sh", "ash", "bash":
				return words[2:], true
			}
		}
	}
	return nil, false
}

// readsInput says whether words is a shell that reads its standard input as its script, or only may:
// one with no -c reads it that has -s, no operand or one that names standard input, and may read it
// when its options or its first operand are not literal.
func readsInput(words []word) (reads, may bool) {
	args, ok := shellArgs(words)
	if !ok {
		return false, false
	}
	o := options(args)
	i := o.operand
	switch {
	// After -- or - an operand is no option, so with -s it changes nothing.
	case !o.sure || (i < len(args) && !args[i].literal && (!o.stdin || !o.ended)):
		return false, true
	case o.command:
		return false, false
	case o.stdin || i >= len(args):
		return true, false
	}
	switch args[i].text {
	case "/dev/stdin", "/dev/fd/0", "/proc/self/fd/0", "/proc/thread-self/fd/0":
		return true, false
	}
	return false, false
}

// dashC is the script among a shell's arguments: the first word after its option words, when one of
// those is a cluster of short options that holds c and all of them are literal.
func dashC(args []word) (script, bool) {
	o := options(args)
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
	// sure is false when an option word, or a word an option takes, is not literal, and for a long
	// option that is not known.
	sure bool
	// operand is the index of the first operand, len(args) or more when there is none.
	operand int
}

// options reads a shell's option words.
func options(args []word) shellOptions {
	o := shellOptions{sure: true}
	i := 0
	for i < len(args) {
		a := args[i].text
		if a == "--" || a == "-" {
			o.ended = true
			i++
			break
		}
		if len(a) < 2 || (a[0] != '-' && a[0] != '+') {
			break
		}
		next := i + 1 + o.option(a)
		for ; i < next && i < len(args); i++ {
			o.sure = o.sure && args[i].literal
		}
		i = next
	}
	o.operand = i
	return o
}

// option reads the option word a into o, and says how many of the words after it a takes.
func (o *shellOptions) option(a string) int {
	if strings.HasPrefix(a, "--") {
		switch a {
		// bash's two that take a word, and zsh's.
		case "--rcfile", "--init-file", "--emulate":
			return 1
		case "--debug", "--debugger", "--dump-po-strings", "--dump-strings", "--help", "--login",
			"--noediting", "--noprofile", "--norc", "--posix", "--pretty-print", "--restricted",
			"--verbose", "--version":
		default:
			o.sure = false
		}
		return 0
	}
	o.command = o.command || (a[0] == '-' && strings.Contains(a, "c"))
	o.stdin = o.stdin || (a[0] == '-' && strings.Contains(a, "s"))
	// Each o and O takes a word of its own: the option's name.
	return strings.Count(a, "o") + strings.Count(a, "O")
}
