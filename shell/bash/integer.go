package bash

import (
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Bash reads a value given to an integer variable as arithmetic, wherever the line gives it one.

// integers adds to r.ints Bash's own, and each name that s, parsed as file, gives -i, -n, under which it
// stands for another, or an option that the line does not show. After -i or -n with a name that the line
// does not show, every name is one: "*" stands for them.
func (r *reader) integers(s script, file *syntax.File) error {
	if r.ints == nil {
		r.ints = map[string]bool{"BASHPID": true, "HISTCMD": true, "LINENO": true, "OPTIND": true, "RANDOM": true, "SECONDS": true, "SRANDOM": true}
	}
	var err error
	syntax.Walk(file, func(n syntax.Node) bool {
		var words []word
		if err == nil {
			words, err = s.commandWords(n)
		}
		if len(words) > 0 && slices.Contains([]string{"declare", "typeset", "local"}, words[0].text) {
			r.declared(words[1:], s.same)
		}
		return err == nil
	})
	return err
}

// declared adds to r.ints the names of args, those of a declaration that may make them integers.
func (r *reader) declared(args []word, same bool) {
	given := slices.ContainsFunc(args, func(w word) bool {
		return strings.HasPrefix(w.text, "-") && strings.ContainsAny(w.text, "in")
	})
	if !given && !slices.ContainsFunc(args, func(w word) bool { return hidden(w) && !w.assigns() }) {
		return
	}
	split := splitsOption(args)
	// An option that an eval or trap script gives counts for the whole line.
	r.later.every = r.later.every || same && (given || split)
	if split {
		r.ints["*"] = true
	}
	r.declaredNames(args, given, same)
}

// declaredNames adds to r.ints the names that args, those of a declaration, has. given says that one of
// args is -i or -n as written.
func (r *reader) declaredNames(args []word, given, same bool) {
	// optional says whether a word before may be an option that the line does not show.
	optional, ended := false, false
	for _, a := range args {
		if a.literal && isOption(a) {
			ended = ended || a.text == "--"
			continue
		}
		name, shown := nameOf(a)
		r.ints[name] = true
		if optional && !shown {
			r.ints["*"] = true
		}
		// A brace list may hold the option and the name in one word.
		braced := !a.literal && strings.HasPrefix(a.text, "{")
		r.later.every = r.later.every || same && (optional || braced)
		optional = optional || !ended && hidden(a) && !a.assigns()
		if given && !shown && !strings.HasPrefix(a.text, "-") || braced {
			r.ints["*"] = true
		}
	}
}

// assigns says whether w stays one word and has a = outside what a shell expands.
func (w word) assigns() bool {
	at := 0
	for _, e := range w.expanded {
		if strings.Contains(w.text[at:e.start], "=") {
			return w.one
		}
		at = e.end
	}
	return w.one && strings.Contains(w.text[at:], "=")
}

// splitsOption says whether one of args, where an option can stand, may split into an option and a
// name. No option stands past a name or --.
func splitsOption(args []word) bool {
	for _, a := range args {
		switch {
		case hidden(a):
			if !a.one {
				return true
			}
		case a.text == "--" || !isOption(a):
			return false
		}
	}
	return false
}

// commandWords are the words of n, a command or a declaration, behind builtin and command; none for any
// other node.
func (s script) commandWords(n syntax.Node) ([]word, error) {
	var words []word
	switch n := n.(type) {
	case *syntax.DeclClause:
		words = []word{{text: n.Variant.Value, literal: true}}
		for _, a := range n.Args {
			w, err := assignment(s, a)
			if err != nil {
				return nil, err
			}
			words = append(words, w)
		}
	case *syntax.CallExpr:
		for _, a := range n.Args {
			w, err := unquote(s, a)
			if err != nil {
				return nil, err
			}
			words = append(words, w)
		}
	}
	words, err := braced(words)
	for err == nil && len(words) > 0 && (words[0].text == "builtin" || words[0].text == "command") {
		words = words[1:]
		for len(words) > 0 && strings.HasPrefix(words[0].text, "-") {
			words = words[1:]
		}
		words, err = braced(words)
	}
	return words, err
}

// errBraced is the error of a program word with more than one brace list, or with a sequence.
var errBraced = fmt.Errorf("%w: a program word with more than one brace list, or with a sequence; write the program out", ErrUnparsed)

// braced is words with the first, the program word, written out where it holds one flat brace list
// with a comma.
func braced(words []word) ([]word, error) {
	if len(words) == 0 || words[0].literal || len(words[0].expanded) > 0 {
		return words, nil
	}
	before, rest, opened := strings.Cut(words[0].text, "{")
	list, after, closed := strings.Cut(rest, "}")
	if !opened || !closed {
		return words, nil
	}
	comma := strings.Contains(list, ",")
	if strings.Contains(list, "{") || hasList(after) || !comma && strings.Contains(list, "..") {
		return nil, errBraced
	}
	if !comma {
		return words, nil
	}
	var out []word
	for item := range strings.SplitSeq(list, ",") {
		if w := before + item + after; w != "" {
			out = append(out, word{text: w, literal: true})
		}
	}
	return append(out, words[1:]...), nil
}

// hasList says whether text holds a brace list or a sequence.
func hasList(text string) bool {
	_, rest, opened := strings.Cut(text, "{")
	return opened && strings.Contains(rest, "}") && (strings.Contains(rest, ",") || strings.Contains(rest, ".."))
}

// nameOf is the name at the start of w, and whether the line shows it.
func nameOf(w word) (string, bool) {
	name := w.text
	if at := strings.IndexAny(name, "[="); at >= 0 {
		name = name[:at]
	}
	shown := (len(w.expanded) == 0 || w.expanded[0].start >= len(name)) && (w.literal || !strings.ContainsAny(name, "{*?"))
	return strings.TrimSuffix(name, "+"), shown
}

// isInteger says whether name is one of names.
func isInteger(names map[string]bool, name string) bool { return names[name] || names["*"] }

// namesInteger says whether words, a read, a printf -v or a declaration, may name one of names. read and
// printf take the name as a word, and read its value from a redirection.
func namesInteger(words []word, names map[string]bool) bool {
	if len(words) == 0 {
		return false
	}
	name, args := words[0].text, words[1:]
	// An option that the line does not show may give the name.
	if (name == "read" || name == "printf" || name == "mapfile" || name == "readarray") && hidesOption(args, valuedOptions(name)) {
		return true
	}
	var given []word
	switch name {
	case "read":
		given = append(operands(args, "adinNptu"), optionValues(args, 'a', "dinNptu")...)
		// With no name, read gives its line to REPLY.
		if len(given) == 0 && isInteger(names, "REPLY") {
			return true
		}
	case "mapfile", "readarray":
		given = operands(args, valuedOptions(name))
		// With no name, an integer MAPFILE counts.
		if len(given) == 0 && isInteger(names, "MAPFILE") {
			return true
		}
	case "printf":
		given = optionValues(args, 'v', "")
	case "declare", "typeset", "local", "export", "readonly":
		given = args
	}
	return slices.ContainsFunc(given, func(w word) bool { return mayName(w, names) })
}

// mayName says whether w, where a builtin takes a name, may name one of names. An option word is no name.
func mayName(w word, names map[string]bool) bool {
	if w.literal && isOption(w) {
		return false
	}
	name, shown := nameOf(w)
	return !shown || isInteger(names, name)
}

// givesInteger is the words that n, of s, gives to one of names as its value.
func (s script) givesInteger(n syntax.Node, names map[string]bool) ([]syntax.Node, error) {
	var given []syntax.Node
	switch n := n.(type) {
	case *syntax.Assign:
		if n.Name != nil && isInteger(names, n.Name.Value) {
			if n.Value != nil {
				given = append(given, n.Value)
			}
			if n.Array != nil {
				given = append(given, n.Array)
			}
		}
	case *syntax.WordIter:
		if isInteger(names, n.Name.Value) {
			for _, w := range n.Items {
				given = append(given, w)
			}
		}
	case *syntax.ParamExp:
		if n.Exp != nil && n.Exp.Word != nil && slices.Contains([]syntax.ParExpOperator{syntax.AssignUnset, syntax.AssignUnsetOrNull}, n.Exp.Op) && n.Param != nil && isInteger(names, n.Param.Value) {
			given = append(given, n.Exp.Word)
		}
	case *syntax.Stmt:
		return s.statementValues(n, names)
	}
	return given, nil
}

// statementValues is what n, a statement of s, gives to one of names with a builtin.
func (s script) statementValues(n *syntax.Stmt, names map[string]bool) ([]syntax.Node, error) {
	words, err := s.commandWords(n.Cmd)
	if err != nil {
		return nil, err
	}
	// With OPTARG an integer, a getopts counts.
	if len(words) > 0 && words[0].text == "getopts" && isInteger(names, "OPTARG") {
		return []syntax.Node{n.Cmd}, nil
	}
	if !namesInteger(words, names) {
		return nil, nil
	}
	// read, mapfile and printf take the value from the whole statement, a declaration from the word itself.
	if slices.Contains([]string{"read", "mapfile", "readarray", "printf"}, words[0].text) {
		return []syntax.Node{n}, nil
	}
	return s.declaredValues(n.Cmd, names)
}

// declaredValues are the words of n, a declaration, that may give one of names a value.
func (s script) declaredValues(n syntax.Command, names map[string]bool) ([]syntax.Node, error) {
	var given []syntax.Node
	add := func(a syntax.Node, w word, err error) error {
		if err == nil && mayName(w, names) {
			given = append(given, a)
		}
		return err
	}
	var err error
	switch n := n.(type) {
	case *syntax.DeclClause:
		for _, a := range n.Args {
			w, failed := assignment(s, a)
			if err = add(a, w, failed); err != nil {
				break
			}
		}
	case *syntax.CallExpr:
		for _, a := range n.Args {
			w, failed := unquote(s, a)
			if err = add(a, w, failed); err != nil {
				break
			}
		}
	}
	return given, err
}

// evaluatesIntegers is the error of a word that n gives to one of names and that is evaluated again.
func (s script) evaluatesIntegers(n syntax.Node, names map[string]bool) error {
	given, err := s.givesInteger(n, names)
	if err != nil {
		return err
	}
	var words []*syntax.Word
	for _, g := range given {
		words = append(words, wordsOf(g)...)
	}
	return s.evaluatesAll(words)
}
