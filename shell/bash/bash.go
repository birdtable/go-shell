// Package bash reads a Bash line and says which simple commands it runs.
//
// It reads syntax and runs nothing: it expands no variable, starts no program and looks at no file. So
// it cannot see what a variable, an alias or a script file holds, or what a program does with the text
// it is given: a heredoc's body, a quoted string and a line piped into a shell are data.
package bash

import (
	"errors"
	"fmt"
	"math"
	"path"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ErrUnparsed is a line Commands could not read: a syntax error, a line longer than Limits.Bytes,
// scripts nested past Limits.Depth, scripts that together are too long to read (the words env -S
// makes it copy count too), an option of sudo, doas or env that it does not know, or a long option of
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
	// Literal is false when a word holds something the shell expands, so the program may be given
	// other words: a variable, a substitution, a glob, a brace list or a leading tilde.
	Literal bool
}

// Limits bound what Commands reads. The zero value is the default of each.
type Limits struct {
	// Depth is how many times a script may hold a further script for sh -c or eval; 0 or less means 8.
	Depth int
	// Bytes is the longest line read; 0 or less means 256 KiB. All the scripts read for one line,
	// the line among them, are held to Bytes times one more than Depth.
	Bytes int
}

// word is one word of a command, quotes removed.
type word struct {
	text    string
	literal bool
}

// reader holds what one call of Commands has left to spend and has found.
type reader struct {
	depth  int
	budget int
	out    []Command
}

// Commands are the simple commands line runs, in the order the reading meets them: those of every
// list, pipeline, group, subshell, condition, loop, case, function body and command or process
// substitution, whether or not the shell would reach it. declare, export, local, readonly, typeset
// and nameref are commands too.
//
// Leading assignments are left out, and so are the wrappers env, command, builtin, exec, nohup, time,
// nice, timeout, sudo and doas, each known by its base name, with their options. A wrapper with no
// command after it is given as written. The script of sh, bash, zsh, dash, ksh, rbash, ash or mksh
// (or busybox sh) with -c, the words of eval, and the action of trap, are read as Bash in turn, and
// their commands take the place of that command. Any other shell is given as its own words.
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
	if err := r.read(line, 0); err != nil {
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

// read adds the commands of script, which is depth scripts inside the line.
func (r *reader) read(script string, depth int) error {
	if depth > r.depth {
		return fmt.Errorf("%w: its scripts are nested more than %d deep", ErrUnparsed, r.depth)
	}
	if err := r.spend(len(script)); err != nil {
		return err
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(script), "")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnparsed, err)
	}
	// timed are the calls that follow the shell's own time word.
	timed := map[syntax.Command]bool{}
	syntax.Walk(file, func(n syntax.Node) bool {
		if err != nil {
			return false
		}
		switch n := n.(type) {
		case *syntax.TimeClause:
			if n.Stmt != nil {
				timed[n.Stmt.Cmd] = true
			}
		case *syntax.CallExpr:
			err = r.call(script, n, timed[n], depth)
		case *syntax.DeclClause:
			err = r.declaration(script, n)
		}
		return err == nil
	})
	return err
}

// call adds what one simple command of script runs.
func (r *reader) call(script string, c *syntax.CallExpr, timed bool, depth int) error {
	if len(c.Args) == 0 {
		return nil
	}
	var words []word
	if timed {
		words = append(words, word{text: "time", literal: true})
	}
	for _, a := range c.Args {
		w, err := unquote(script, a)
		if err != nil {
			return err
		}
		words = append(words, w)
	}
	words, err := r.unwrap(words)
	if err != nil {
		return err
	}
	if inner, ok := scriptOf(words); ok {
		return r.read(inner, depth+1)
	}
	r.add(words)
	return nil
}

func (r *reader) add(words []word) {
	c := Command{Words: make([]string, len(words)), Literal: true}
	for i, w := range words {
		c.Words[i] = w.text
		c.Literal = c.Literal && w.literal
	}
	r.out = append(r.out, c)
}

// scriptOf is the script the command words hands to a shell to read: that of sh -c and its like
// (busybox sh -c too), the words of eval joined by one space, or the action of trap.
func scriptOf(words []word) (string, bool) {
	switch path.Base(words[0].text) {
	case "sh", "bash", "zsh", "dash", "ksh", "rbash", "ash", "mksh":
		return dashC(words[1:])
	case "busybox":
		if len(words) > 1 {
			switch path.Base(words[1].text) {
			case "sh", "ash", "bash":
				return dashC(words[2:])
			}
		}
	case "trap":
		// trap [--] action sigspec...: a lone word runs nothing. Without -- a word that starts with a
		// dash is an option such as -p or -l; after -- any action but a lone - is one, -x; git push too.
		rest := words[1:]
		ended := len(rest) > 0 && rest[0].text == "--"
		if ended {
			rest = rest[1:]
		}
		if len(rest) < 2 || rest[0].text == "-" || (!ended && strings.HasPrefix(rest[0].text, "-")) {
			return "", false
		}
		return rest[0].text, true
	case "eval":
		rest := words[1:]
		if len(rest) > 0 && rest[0].text == "--" {
			rest = rest[1:]
		}
		texts := make([]string, len(rest))
		for i, w := range rest {
			texts[i] = w.text
		}
		return strings.Join(texts, " "), len(rest) > 0
	}
	return "", false
}

// dashC is the script among a shell's arguments: the first word after its option words, when one of
// those is a cluster of short options that holds c.
func dashC(args []word) (string, bool) {
	command := false
	i := 0
	for i < len(args) {
		a := args[i].text
		if a == "--" || a == "-" {
			i++
			break
		}
		if len(a) < 2 || (a[0] != '-' && a[0] != '+') {
			break
		}
		i++
		if strings.HasPrefix(a, "--") {
			if a == "--rcfile" || a == "--init-file" {
				i++
			}
			continue
		}
		command = command || (a[0] == '-' && strings.Contains(a, "c"))
		// Each o and O takes a word of its own: the option's name.
		i += strings.Count(a, "o") + strings.Count(a, "O")
	}
	if !command || i >= len(args) {
		return "", false
	}
	return args[i].text, true
}
