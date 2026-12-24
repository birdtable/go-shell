package bash

import (
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Some builtins take a word, after its quotes are removed, as a name or as arithmetic, and expand a
// […] in it once more: a $ or a backquote that was quoted or escaped there runs after all.

var errEvaluated = fmt.Errorf("%w: a quoted or escaped $ or backquote inside the […] of a word that Bash evaluates again; set it in a variable in a line before, a key too: then m[\"$k\"]", ErrUnparsed)

// evaluatedAt is 1 more than where the first $ or backquote of text stands that is inside a […] and in
// none of expanded, the parts that the shell expands where they are written; 0 where there is none.
func evaluatedAt(text string, expanded []span) int {
	open, last := strings.IndexByte(text, '['), strings.LastIndexByte(text, ']')
	if open < 0 {
		return 0
	}
	for i := open + 1; i < last; i++ {
		if (text[i] == '$' || text[i] == '`') && !slices.ContainsFunc(expanded, func(e span) bool { return e.start <= i && i < e.end }) {
			return i + 1
		}
	}
	return 0
}

var errCompound = fmt.Errorf("%w: a quoted or escaped $ or backquote in a quoted (…) value that Bash evaluates again; set it in a variable in a line before, or write the array without the quotes", ErrUnparsed)

// dollarAt is 1 more than where the first $ or backquote of text stands that is in none of expanded; 0
// where there is none.
func dollarAt(text string, expanded []span) int {
	for i := range len(text) {
		if (text[i] == '$' || text[i] == '`') && !slices.ContainsFunc(expanded, func(e span) bool { return e.start <= i && i < e.end }) {
			return i + 1
		}
	}
	return 0
}

// compound says whether w is a name with a (…) for its value, one that holds such a $ or backquote.
func compound(w word) bool {
	at := strings.IndexByte(w.text, '=')
	return at > 0 && strings.HasPrefix(w.text[at+1:], "(") && strings.HasSuffix(w.text, ")") && w.dollar > at+1
}

// evaluatesCompound says whether words, a declaration, takes a quoted (…) value for the elements of an
// array. declare, typeset and local do where the name is an array already, which the line need not show.
func evaluatesCompound(words []word) bool {
	switch words[0].text {
	case "declare", "typeset", "local":
	case "export", "readonly":
		if !hasOption(words[1:], "aA") {
			return false
		}
	default:
		return false
	}
	return slices.ContainsFunc(words[1:], compound)
}

// hasOption says whether one of args is a - option word with one of letters.
func hasOption(args []word, letters string) bool {
	return slices.ContainsFunc(args, func(w word) bool {
		return strings.HasPrefix(w.text, "-") && strings.ContainsAny(w.text, letters)
	})
}

// inName says whether w has such a […] in its name, what stands before the = that gives it a value.
func (w word) inName() bool {
	if w.evaluated == 0 {
		return false
	}
	depth := 0
	for _, c := range []byte(w.text[:w.evaluated]) {
		switch c {
		case '[':
			depth++
		case ']':
			depth--
		case '=':
			if depth <= 0 {
				return false
			}
		}
	}
	return true
}

func anywhere(w word) bool { return w.evaluated > 0 }

// evaluates is the error of words, a command as its wrappers leave it, where a builtin evaluates one
// of them again.
func evaluates(words []word) error {
	if evaluatesCompound(words) {
		return errCompound
	}
	args := words[1:]
	var found bool
	switch words[0].text {
	case "let":
		found = slices.ContainsFunc(args, anywhere)
	case "declare", "typeset", "local", "export":
		found = slices.ContainsFunc(args, word.inName) || valuesEvaluated(words) && slices.ContainsFunc(args, anywhere)
	case "unset":
		// Under -f and -n a word names a function or a reference, and nothing in it is expanded.
		names := operands(args, "")
		written := slices.DeleteFunc(slices.Clone(args[:len(args)-len(names)]), func(w word) bool { return !w.literal })
		found = !hasOption(written, "fn") && slices.ContainsFunc(names, anywhere)
	case "read":
		found = slices.ContainsFunc(operands(args, "adinNptu"), anywhere)
	case "getopts":
		found = len(args) > 1 && anywhere(args[1])
	case "printf":
		found = slices.ContainsFunc(optionValues(args, 'v', ""), anywhere)
	case "wait":
		found = slices.ContainsFunc(optionValues(args, 'p', ""), anywhere)
	case "test", "[":
		for i := 1; i < len(args); i++ {
			found = found || args[i-1].text == "-v" && anywhere(args[i])
		}
	}
	if found {
		return errEvaluated
	}
	return nil
}

// valuesEvaluated says whether words, a declaration, has -i or -n, under which its values are evaluated
// too.
func valuesEvaluated(words []word) bool {
	return words[0].text != "export" && hasOption(words[1:], "in")
}

// operands are the words of args that are neither options nor their values; valued are the options
// that take a value.
func operands(args []word, valued string) []word {
	for i := 0; i < len(args); i++ {
		a := args[i].text
		if a == "--" {
			return args[i+1:]
		}
		if len(a) < 2 || a[0] != '-' {
			return args[i:]
		}
		if at := strings.IndexAny(a[1:], valued); at == len(a)-2 {
			i++
		}
	}
	return nil
}

// optionValues are the values that the option name has among the options args start with: the next
// word, or the rest of its own.
func optionValues(args []word, name byte, valued string) []word {
	var values []word
	for i := 0; i < len(args); i++ {
		a := args[i].text
		if a == "--" || len(a) < 2 || a[0] != '-' {
			break
		}
		switch at := strings.IndexByte(a, name); {
		case at < 0:
			if strings.IndexAny(a[1:], valued) == len(a)-2 {
				i++
			}
		case at < len(a)-1:
			values = append(values, args[i])
		case i+1 < len(args):
			i++
			values = append(values, args[i])
		}
	}
	return values
}

// evaluatedWords are the words under n that a let, or a comparison or -v of a [[ ]], evaluates again.
func evaluatedWords(n syntax.Node) []*syntax.Word {
	var parts []syntax.Node
	switch n := n.(type) {
	case *syntax.LetClause:
		for _, x := range n.Exprs {
			parts = append(parts, x)
		}
	case *syntax.BinaryTest:
		if slices.Contains([]syntax.BinTestOperator{syntax.TsEql, syntax.TsNeq, syntax.TsLeq, syntax.TsGeq, syntax.TsLss, syntax.TsGtr}, n.Op) {
			parts = []syntax.Node{n.X, n.Y}
		}
	case *syntax.UnaryTest:
		if n.Op == syntax.TsVarSet {
			parts = []syntax.Node{n.X}
		}
	}
	var words []*syntax.Word
	for _, p := range parts {
		syntax.Walk(p, func(n syntax.Node) bool {
			w, ok := n.(*syntax.Word)
			if ok {
				words = append(words, w)
			}
			return !ok
		})
	}
	return words
}

// evaluatesWords is the error of one of evaluatedWords(n) in s.
func (s script) evaluatesWords(n syntax.Node) error {
	for _, x := range evaluatedWords(n) {
		w, err := unquote(s, x)
		if err != nil {
			return err
		}
		if anywhere(w) {
			return errEvaluated
		}
	}
	return nil
}

// evaluatesElements is the error of an element of an array that d gives a value and that is evaluated
// again.
func (s script) evaluatesElements(d *syntax.DeclClause) error {
	for _, a := range d.Args {
		if a.Array == nil {
			continue
		}
		for _, e := range a.Array.Elems {
			if e.Value == nil {
				continue
			}
			w, err := unquote(s, e.Value)
			if err != nil {
				return err
			}
			if anywhere(w) {
				return errEvaluated
			}
		}
	}
	return nil
}
