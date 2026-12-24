package bash

import (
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
		r.ints = map[string]bool{"BASHPID": true, "HISTCMD": true, "LINENO": true, "OPTIND": true, "RANDOM": true, "SRANDOM": true}
	}
	var err error
	syntax.Walk(file, func(n syntax.Node) bool {
		var words []word
		if err == nil {
			words, err = s.commandWords(n)
		}
		if len(words) > 0 && slices.Contains([]string{"declare", "typeset", "local"}, words[0].text) {
			r.declared(words[1:])
		}
		return err == nil
	})
	return err
}

// declared adds to r.ints the names of args, those of a declaration that may make them integers.
func (r *reader) declared(args []word) {
	given := slices.ContainsFunc(args, func(w word) bool {
		return strings.HasPrefix(w.text, "-") && strings.ContainsAny(w.text, "in")
	})
	if !given && !slices.ContainsFunc(args, hidden) {
		return
	}
	for _, a := range args {
		name, shown := nameOf(a)
		r.ints[name] = true
		// A brace list may hold the option and the name in one word.
		if given && !shown && !strings.HasPrefix(a.text, "-") || !a.literal && strings.HasPrefix(a.text, "{") {
			r.ints["*"] = true
		}
	}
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
	words = braced(words)
	for len(words) > 0 && (words[0].text == "builtin" || words[0].text == "command") {
		words = words[1:]
		for len(words) > 0 && strings.HasPrefix(words[0].text, "-") {
			words = words[1:]
		}
		words = braced(words)
	}
	return words, nil
}

// braced is words with the brace list of the first, the program word, written out.
func braced(words []word) []word {
	if len(words) == 0 || words[0].literal || len(words[0].expanded) > 0 {
		return words
	}
	before, rest, opened := strings.Cut(words[0].text, "{")
	list, after, closed := strings.Cut(rest, "}")
	if !opened || !closed {
		return words
	}
	var out []word
	for item := range strings.SplitSeq(list, ",") {
		if w := before + item + after; w != "" {
			out = append(out, word{text: w, literal: true})
		}
	}
	return append(out, words[1:]...)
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
	var given []word
	switch args := words[1:]; words[0].text {
	case "read":
		given = append(operands(args, "adinNptu"), optionValues(args, 'a', "dinNptu")...)
	case "printf":
		given = optionValues(args, 'v', "")
	case "declare", "typeset", "local", "export", "readonly":
		given = args
	}
	return slices.ContainsFunc(given, func(w word) bool {
		name, shown := nameOf(w)
		return !shown || isInteger(names, strings.TrimPrefix(name, "-v"))
	})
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
		words, err := s.commandWords(n.Cmd)
		if namesInteger(words, names) {
			given = append(given, n)
		}
		return given, err
	}
	return given, nil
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
