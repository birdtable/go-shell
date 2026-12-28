package bash

import (
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Some builtins take a word, after its quotes are removed, as a name or as arithmetic, and expand a
// […] in it once more: a $ or a backquote that was quoted or escaped there runs after all.

var errEvaluated = fmt.Errorf("%w: a quoted or escaped $ or backquote, or a <( or >(, inside the […] of a word that Bash evaluates again; set it in a variable in a line before, a key too: then m[\"$k\"], and write a comparison with blanks, as in i < (n+1)", ErrUnparsed)

// evaluatedAt is 1 more than where the first $ or backquote of text stands that is inside a […] and in
// none of expanded, the parts that the shell expands where they are written; 0 where there is none.
func evaluatedAt(text string, expanded []span) int {
	open, last := strings.IndexByte(text, '['), strings.LastIndexByte(text, ']')
	for i := range len(text) {
		if !runsAt(text, expanded, i) {
			continue
		}
		// An expansion before it may give the [, and one after it the ].
		before := open >= 0 && open < i || slices.ContainsFunc(expanded, func(e span) bool { return e.end <= i })
		after := last > i || slices.ContainsFunc(expanded, func(e span) bool { return e.start > i })
		if before && after {
			return i + 1
		}
	}
	return 0
}

// runsAt says whether what stands at byte i of text, in a […], may run: a $ or a backquote that the shell
// does not expand where it is written; a <( or >( however it is written; a < or > right before an
// expansion, and a ( right after one.
func runsAt(text string, expanded []span, i int) bool {
	inside := func(at int) bool {
		return slices.ContainsFunc(expanded, func(e span) bool { return e.start <= at && at < e.end })
	}
	switch text[i] {
	case '$', '`':
		return !inside(i)
	case '<', '>':
		return !inside(i) && (strings.HasPrefix(text[i+1:], "(") || slices.ContainsFunc(expanded, func(e span) bool { return e.start == i+1 }))
	case '(':
		return !inside(i) && slices.ContainsFunc(expanded, func(e span) bool { return e.end == i })
	}
	return false
}

var errCompound = fmt.Errorf("%w: a quoted or escaped $, backquote, <( or >( in a quoted (…) value that Bash evaluates again; set it in a variable in a line before, or write the array without the quotes", ErrUnparsed)

// dollarAt is 1 more than where the first $, backquote, <( or >( of text stands that is in none of
// expanded; 0 where there is none.
func dollarAt(text string, expanded []span) int {
	for i := range len(text) {
		if (text[i] == '$' || text[i] == '`' || strings.HasPrefix(text[i:], "<(") || strings.HasPrefix(text[i:], ">(")) && !slices.ContainsFunc(expanded, func(e span) bool { return e.start <= i && i < e.end }) {
			return i + 1
		}
	}
	return 0
}

// compound says whether w is a name with a (…) for its value, one that holds such a $ or backquote.
func compound(w word) bool {
	return strings.HasSuffix(w.text, ")") && slices.ContainsFunc(w.valueStarts(), func(at int) bool {
		return at > 1 && strings.HasPrefix(w.text[at:], "(") && w.dollar > at
	})
}

// takesCompound says whether words, a declaration, takes a quoted (…) value for the elements of an
// array. declare, typeset and local do where the name is an array already, which the line need not show.
func takesCompound(words []word) bool {
	switch words[0].text {
	case "declare", "typeset", "local":
		return true
	case "export", "readonly":
		return hasOption(words[1:], "aA")
	}
	return false
}

// evaluatesCompound says whether words takes so a value that holds such a $ or backquote.
func evaluatesCompound(words []word) bool {
	return takesCompound(words) && slices.ContainsFunc(words[1:], compound)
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

// hidden says whether w may be an option that the line does not show: a word that starts with -, + or {
// and is not literal, or one that starts with an expansion.
func hidden(w word) bool {
	return !w.literal && (w.text != "" && strings.IndexByte("-+{", w.text[0]) >= 0 || len(w.expanded) > 0 && w.expanded[0].start == 0)
}

// evaluates is the error of words, a command as its wrappers leave it, where a builtin evaluates one
// of them again.
func evaluates(words []word) error {
	if evaluatesCompound(words) {
		return errCompound
	}
	args := words[1:]
	// Past an option word that the line does not show, no option is read: any word may be evaluated.
	switch words[0].text {
	case "declare", "typeset", "local", "export", "readonly", "read", "printf", "wait":
		if hidesOption(args, valuedOptions(words[0].text)) {
			if slices.ContainsFunc(args, compound) {
				return errCompound
			}
			if slices.ContainsFunc(args, anywhere) {
				return errEvaluated
			}
		}
	}
	var found bool
	switch words[0].text {
	case "let":
		// One that is no LetClause.
		if slices.ContainsFunc(args, mayPair) {
			return errArithmetic
		}
		found = slices.ContainsFunc(args, anywhere)
	case "declare", "typeset", "local", "export":
		found = slices.ContainsFunc(args, word.inName) || valuesEvaluated(words) && slices.ContainsFunc(args, anywhere)
	default:
		found = slices.ContainsFunc(nameWords(words), anywhere)
	}
	if found {
		return errEvaluated
	}
	return nil
}

// mayPair says whether w, a word of let, may make a <( or >(.
func mayPair(w word) bool {
	return scanText(w.text, w.expanded, strings.ContainsAny(w.written, `'"\`), 0).pair
}

// nameWords are the words that words, a builtin with its arguments, takes as names. The name that read's
// -a takes is not one of them.
func nameWords(words []word) []word {
	args := words[1:]
	switch words[0].text {
	case "unset":
		return args
	case "read":
		return operands(args, "adinNptu")
	case "getopts":
		return args[min(1, len(args)):min(2, len(args))]
	case "printf":
		return optionValues(args, 'v', "")
	case "wait":
		return optionValues(args, 'p', "")
	case "test", "[":
		var names []word
		for i := 1; i < len(args); i++ {
			if args[i-1].text == "-v" || hidden(args[i-1]) {
				names = append(names, args[i])
			}
		}
		return names
	}
	return nil
}

// valuedOptions are the options of the builtin name that take a value.
func valuedOptions(name string) string {
	switch name {
	case "read":
		return "adinNptu"
	case "printf":
		return "v"
	case "wait":
		return "p"
	case "mapfile", "readarray":
		return "dnOsuCc"
	}
	return ""
}

// hidesOption says whether one of args that stands where an option can may be one that the line does not
// show. That ends at the first word that is shown to be neither an option nor the value of one, or at --.
// The value of one of valued is no option, if it stays one word.
func hidesOption(args []word, valued string) bool {
	// takes says whether the next word is the value of one of valued.
	takes := false
	for i, w := range args {
		// A value written on to its option is in the same word, unless all of it may be empty.
		joined := holdsValue(w, valued)
		if hidden(w) && (!w.one || !takes && !joined) {
			return true
		}
		value := i > 0 && isOption(args[i-1])
		if w.text == "--" || !isOption(w) && !value {
			return false
		}
		takes = !takes && valueAt(w.text, valued) == len(w.text)
	}
	return false
}

// holdsValue says whether w is one of valued with a value written on to it that stays in it: one with
// text which the shell does not expand, or one of -t, -n, -N or -u of read.
func holdsValue(w word, valued string) bool {
	if len(w.expanded) == 0 {
		return false
	}
	at := valueAt(w.text[:w.expanded[0].start], valued)
	rest := len(w.text) - at
	for _, e := range w.expanded {
		rest -= e.end - e.start
	}
	return at > 0 && (rest > 0 || strings.IndexByte("tnNu", w.text[at-1]) >= 0)
}

// valueAt is where in w, options written together, the value of the first of valued starts; 0 where w has
// none of them.
func valueAt(w, valued string) int {
	if !strings.HasPrefix(w, "-") {
		return 0
	}
	if at := strings.IndexAny(w[1:], valued); at >= 0 {
		return at + 2
	}
	return 0
}

// isOption says whether w is written as an option.
func isOption(w word) bool { return strings.HasPrefix(w.text, "-") || strings.HasPrefix(w.text, "+") }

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
// word, or the rest of its own. An option of valued before it takes the rest instead.
func optionValues(args []word, name byte, valued string) []word {
	var values []word
	for i := 0; i < len(args); i++ {
		a := args[i].text
		if a == "--" || len(a) < 2 || a[0] != '-' {
			break
		}
		switch at := valueAt(a, valued+string(name)); {
		case at == 0:
		case a[at-1] != name:
			if at == len(a) {
				i++
			}
		case at < len(a):
			values = append(values, args[i].from(at))
		case i+1 < len(args):
			i++
			values = append(values, args[i])
		}
	}
	return values
}

// from is w without the bytes before at.
func (w word) from(at int) word {
	var expanded []span
	for _, e := range w.expanded {
		if e.end > at {
			expanded = append(expanded, span{max(e.start-at, 0), e.end - at})
		}
	}
	w.text, w.expanded = w.text[at:], expanded
	return w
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
		words = append(words, wordsOf(p)...)
	}
	return words
}

// wordsOf are the words under n that are in no other word.
func wordsOf(n syntax.Node) []*syntax.Word {
	var words []*syntax.Word
	syntax.Walk(n, func(n syntax.Node) bool {
		w, ok := n.(*syntax.Word)
		if ok {
			words = append(words, w)
		}
		return !ok
	})
	return words
}

// evaluatesWords is the error of one of evaluatedWords(n) in s.
func (s script) evaluatesWords(n syntax.Node) error {
	// A =~ takes its pattern here, where refuses is not asked.
	if keepsPair(n) {
		return errPair
	}
	words := evaluatedWords(n)
	for _, w := range words {
		if s.scanWord(w).pair {
			return errArithmetic
		}
	}
	return s.evaluatesAll(words)
}

// evaluatesAll is the error of one of words, of s, that is evaluated again.
func (s script) evaluatesAll(words []*syntax.Word) error {
	for _, x := range words {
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
