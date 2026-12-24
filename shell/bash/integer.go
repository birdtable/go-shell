package bash

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Bash reads a value given to an integer variable as arithmetic, wherever the line gives it one.

// integers adds to r.ints Bash's own, and each name that file gives -i, -n, under which it stands for
// another, or an option that the line does not show.
func (r *reader) integers(file *syntax.File) {
	if r.ints == nil {
		r.ints = map[string]bool{"HISTCMD": true, "OPTIND": true, "RANDOM": true, "SRANDOM": true}
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		args := commandText(n)
		at := slices.IndexFunc(args, func(a string) bool { return a == "declare" || a == "typeset" || a == "local" })
		if at >= 0 && slices.ContainsFunc(args[at+1:], func(a string) bool {
			return strings.HasPrefix(a, "$") || strings.HasPrefix(a, "-") && strings.ContainsAny(a, "in$")
		}) {
			for _, a := range args[at+1:] {
				name, _, _ := strings.Cut(a, "=")
				r.ints[strings.TrimSuffix(name, "+")] = true
			}
		}
		return true
	})
}

// commandText are the words of n, a command or a declaration, as optionText has them.
func commandText(n syntax.Node) []string {
	var args []string
	switch n := n.(type) {
	case *syntax.DeclClause:
		args = []string{n.Variant.Value}
		for _, a := range n.Args {
			switch {
			case a.Name != nil:
				args = append(args, a.Name.Value)
			case a.Value != nil:
				args = append(args, optionText(a.Value))
			}
		}
	case *syntax.CallExpr:
		for _, a := range n.Args {
			args = append(args, optionText(a))
		}
	}
	return args
}

// optionText is w as far as it tells an option: its text without quotes, with $ for what is expanded.
func optionText(w *syntax.Word) string {
	var b strings.Builder
	syntax.Walk(w, func(n syntax.Node) bool {
		switch p := n.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
			b.WriteByte('$')
			return false
		}
		return true
	})
	return b.String()
}

// expandsName says whether words, a read or a printf, takes a name from an expansion, which may give an
// integer's.
func expandsName(words []word) bool {
	var names []word
	switch args := words[1:]; words[0].text {
	case "read":
		names = append(operands(args, "adinNptu"), optionValues(args, 'a', "dinNptu")...)
	case "printf":
		names = optionValues(args, 'v', "")
	}
	return slices.ContainsFunc(names, func(w word) bool {
		name, _, _ := strings.Cut(w.text, "[")
		return strings.Contains(name, "$")
	})
}

// namesInteger says whether c is a read, a printf -v or a declaration that may name one of names. read and
// printf take the name as a word, and read its value from a redirection; a declaration behind builtin or
// command is a command too.
func namesInteger(c syntax.Command, names map[string]bool) bool {
	call, ok := c.(*syntax.CallExpr)
	if !ok {
		return false
	}
	var args []word
	for _, a := range commandText(call) {
		args = append(args, word{text: a})
	}
	at := slices.IndexFunc(args, func(a word) bool {
		return slices.Contains([]string{"read", "printf", "export", "readonly", "declare", "typeset", "local"}, a.text)
	})
	return at >= 0 && (expandsName(args[at:]) || slices.ContainsFunc(args[at+1:], func(a word) bool {
		name, _, _ := strings.Cut(strings.TrimPrefix(a.text, "-v"), "=")
		return names[strings.TrimSuffix(name, "+")]
	}))
}

// givesInteger is the words that n gives to one of names as its value.
func givesInteger(n syntax.Node, names map[string]bool) []syntax.Node {
	var given []syntax.Node
	switch n := n.(type) {
	case *syntax.Assign:
		if n.Name != nil && names[n.Name.Value] {
			if n.Value != nil {
				given = append(given, n.Value)
			}
			if n.Array != nil {
				given = append(given, n.Array)
			}
		}
	case *syntax.WordIter:
		if names[n.Name.Value] {
			for _, w := range n.Items {
				given = append(given, w)
			}
		}
	case *syntax.ParamExp:
		if n.Exp != nil && n.Exp.Word != nil && slices.Contains([]syntax.ParExpOperator{syntax.AssignUnset, syntax.AssignUnsetOrNull}, n.Exp.Op) && n.Param != nil && names[n.Param.Value] {
			given = append(given, n.Exp.Word)
		}
	case *syntax.Stmt:
		if namesInteger(n.Cmd, names) {
			given = append(given, n)
		}
	}
	return given
}

// evaluatesIntegers is the error of a word that n gives to one of names and that is evaluated again.
func (s script) evaluatesIntegers(n syntax.Node, names map[string]bool) error {
	var words []*syntax.Word
	for _, g := range givesInteger(n, names) {
		words = append(words, wordsOf(g)...)
	}
	return s.evaluatesAll(words)
}
