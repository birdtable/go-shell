package bash

import (
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// later keeps what the walk meets that counts only against the whole line: the places where Bash
// evaluates a name or an expansion, the texts that may reach one, what a getopts may take, and which
// names are integers. It is checked once the whole line is read.
type later struct {
	// reads are the words of each read, mapfile and readarray the line runs; a select is kept as a read.
	reads [][]word
	// positional is true once a getopts may take arguments from around it.
	positional bool
	// every is true once a script of eval or trap gives a name -i or -n: then every name is an integer.
	every bool
	// input, args and value are true once a word that is evaluated again stands: in a here-document or
	// here-string of any statement, in a word of a command, and in a value given to any name.
	input, args, value bool
	// evaluating is true once a place evaluates a name or an expansion, inside once one does with an
	// expansion in its […], listed once a declaration takes a value that starts with an expansion, pieced once
	// it takes one that any text may get into, and optarg once OPTARG is expanded into a value.
	evaluating, inside, listed, pieced, optarg bool
	// found is what the texts of the line hold. calls is the same for the words of each command, by the
	// name it is called by, and funcs are the functions the line defines.
	found texts
	calls map[string]texts
	funcs []string
}

// texts says what the texts that the line gives hold as quoted or escaped text: a $, backquote, <( or >(
// in a […], one anywhere, and one in a text that starts with (.
type texts struct{ bracketed, dollar, list bool }

func (t texts) or(u texts) texts {
	return texts{t.bracketed || u.bracketed, t.dollar || u.dollar, t.list || u.list}
}

// held is what w, a text that the line gives, holds: the one place that says whether a text counts.
func held(w word) texts {
	list := w.dollar > 0 && strings.HasPrefix(w.text, "(")
	// A word that is expanded from end to end has no = outside its expansions, so both starts are judged.
	for _, at := range w.valueStarts() {
		// The name may be an element's, as m[i=1].
		name, _, _ := strings.Cut(w.text[:at-1], "[")
		list = list || isAssignment(strings.TrimSuffix(name, "+")+"=") && w.dollar > at && strings.HasPrefix(w.text[at:], "(")
	}
	return texts{w.evaluated > 0, w.dollar > 0, list}
}

// place keeps that Bash evaluates a name or an expansion somewhere on the line, inside its […] or not.
func (l *later) place(reads, inside bool) {
	l.evaluating = l.evaluating || reads || inside
	l.inside = l.inside || inside
}

var errElsewhere = fmt.Errorf("%w: a text on the line has a quoted or escaped $, backquote, <( or >(, and the line evaluates a name or an expansion that may get it; set the text in a variable in a line before", ErrUnparsed)

// error is errEvaluated or errElsewhere where what was met counts, with ints the integer names of the
// whole line.
func (l *later) error(ints map[string]bool) error {
	if l.every {
		if l.value {
			return errEvaluated
		}
		ints["*"] = true
	}
	reads := slices.ContainsFunc(l.reads, func(words []word) bool { return namesInteger(words, ints) })
	taken := l.positional && (l.args || l.value) && (isInteger(ints, "OPTARG") || l.evaluating && l.optarg)
	if l.input && reads || taken {
		return errEvaluated
	}
	found := l.found
	for _, name := range l.funcs {
		found = found.or(l.calls[name])
	}
	if l.evaluating && found.bracketed || l.inside && found.dollar || l.listed && found.list || l.pieced && found.dollar {
		return errElsewhere
	}
	return nil
}

// gathers keeps what n, a node of s, holds for later.
func (r *reader) gathers(s script, n syntax.Node) {
	l := &r.later
	l.places(s, n)
	switch n := n.(type) {
	case *syntax.ForClause:
		// A select counts as a read with no name does.
		if n.Select {
			l.reads = append(l.reads, []word{{text: "read", literal: true}})
		}
	case *syntax.FuncDecl:
		if n.Name != nil {
			l.funcs = append(l.funcs, n.Name.Value)
		}
	case *syntax.Stmt:
		l.input = l.input || s.evaluatedInput(n.Redirs)
		for _, w := range inputWords(n.Redirs) {
			l.found = l.found.or(s.held(w))
		}
	}
	// A value that cannot be read counts as one that is evaluated again, in the check that stands where
	// every name is an integer.
	l.value = l.value || s.evaluatesIntegers(n, map[string]bool{"*": true}) != nil
	// Values that cannot be told are none here: l.value is set for them.
	given, err := s.givesInteger(n, map[string]bool{"*": true})
	if err != nil {
		given = nil
	}
	for _, g := range given {
		// A statement is a read, a mapfile or a printf -v: what it takes is its input, or words that are
		// counted as a command's.
		_, whole := g.(*syntax.Stmt)
		for _, w := range wordsOf(g) {
			if !whole {
				l.found = l.found.or(s.held(w))
			}
			written := source(s, w)
			l.optarg = l.optarg || strings.Contains(written, "$OPTARG") || strings.Contains(written, "${OPTARG")
		}
	}
	l.integers(s, n, r.ints)
}

// integers keeps the places that the values are which n, of s, gives to an integer of ints.
func (l *later) integers(s script, n syntax.Node, ints map[string]bool) {
	given, err := s.givesInteger(n, ints)
	if err != nil {
		// l.value is set for what cannot be told.
		given = nil
	}
	for _, g := range given {
		switch g.(type) {
		case *syntax.Stmt:
			// The value comes when the line runs.
			l.place(true, false)
			continue
		case *syntax.CallExpr:
			// A getopts is checked by what it may take.
			continue
		}
		for _, x := range wordsOf(g) {
			if w, err := unquote(s, x); err == nil {
				found := scanText(w.text, w.expanded, false, 0)
				l.place(found.reads || len(w.expanded) > 0, found.inside)
			}
		}
	}
}

// places keeps the places that n, a node of s, is or holds, but for those of a builtin's words, which
// takesNames keeps: the one place that says whether a node evaluates.
func (l *later) places(s script, n syntax.Node) {
	for _, x := range arithmetic(n) {
		// An element's subscript stands in its brackets whatever it is.
		depth := 0
		if _, element := n.(*syntax.ArrayElem); element {
			depth = 1
		}
		found := s.scanPart(x, depth)
		l.place(found.reads, found.inside)
	}
	if let, ok := n.(*syntax.LetClause); ok {
		// scanWord takes an expression with no quotes as one expansion, its […] and all.
		for _, x := range let.Exprs {
			found := s.scanPart(x, 0)
			l.place(found.reads, found.inside)
		}
	}
	switch n := n.(type) {
	case *syntax.ParamExp:
		// ${!x} reads the name that x holds, and ${!x[0]} the one that the element holds.
		l.place(n.Excl && n.Names == 0 && !listsKeys(n), false)
	case *syntax.LetClause, *syntax.BinaryTest:
		for _, w := range evaluatedWords(n) {
			found := s.scanWord(w)
			l.place(found.reads, found.inside)
		}
	case *syntax.UnaryTest:
		for _, x := range evaluatedWords(n) {
			// A word that cannot be read makes the line ErrUnparsed where the walk reads it.
			if w, err := unquote(s, x); err == nil {
				l.name(w)
			}
		}
	}
}

// listsKeys says whether p is ${!x[@]} or ${!x[*]}, which list the keys of x. With an operator behind
// the ] it reads a name as ${!x} does.
func listsKeys(p *syntax.ParamExp) bool {
	index, ok := p.Index.(*syntax.Word)
	return ok && (index.Lit() == "@" || index.Lit() == "*") && p.Exp == nil && p.Repl == nil && p.Slice == nil
}

// held is what x, a text of s that the line gives, holds. One that cannot be read holds all.
func (s script) held(x *syntax.Word) texts {
	w, err := unquote(s, x)
	if err != nil {
		return texts{true, true, true}
	}
	return held(w)
}

// name keeps the place that w is, where a builtin takes it as a name: with a subscript, or from an
// expansion, it is evaluated.
func (l *later) name(w word) {
	if w.literal && isOption(w) {
		return
	}
	name, shown := nameOf(w)
	named := w.asName()
	l.place(!shown || strings.HasPrefix(w.text[len(name):], "["), scanText(named.text, named.expanded, false, 0).inside)
}

// asName is what of w, a word that a builtin takes as a name, is scanned as one: what stands before the =
// that gives it a value. It is all of w where there is none, and where the value starts with ( or with an
// expansion, which may give one.
func (w word) asName() word {
	i := w.equals()
	if i < 0 || strings.HasPrefix(w.text[i+1:], "(") || slices.ContainsFunc(w.expanded, func(e span) bool { return e.start == i+1 }) {
		return w
	}
	w.text, w.expanded = w.text[:i], slices.DeleteFunc(slices.Clone(w.expanded), func(e span) bool { return e.start >= i })
	return w
}

// equals is where the = stands that gives w a value, the first outside brackets and expansions; -1 where
// there is none.
func (w word) equals() int {
	depth := 0
	for i := 0; i < len(w.text); i++ {
		if at := slices.IndexFunc(w.expanded, func(e span) bool { return e.start <= i && i < e.end }); at >= 0 {
			i = w.expanded[at].end - 1
			continue
		}
		switch w.text[i] {
		case '[':
			depth++
		case ']':
			depth--
		case '=':
			if depth <= 0 {
				return i
			}
		}
	}
	return -1
}

// valueStarts are where a value of w may start: behind that =, and behind the first = of w, which may stand
// in an expansion.
func (w word) valueStarts() []int {
	return slices.DeleteFunc([]int{w.equals() + 1, strings.IndexByte(w.text, '=') + 1}, func(at int) bool { return at == 0 })
}

// takesNames keeps the places among words, a builtin or a declaration with its arguments.
func (l *later) takesNames(words []word) {
	args := words[1:]
	var names []word
	switch words[0].text {
	case "declare", "typeset", "local", "export", "readonly":
		// export and readonly evaluate a subscript only where they take an array.
		if words[0].text != "export" && words[0].text != "readonly" || takesCompound(words) {
			names = args
		}
		if takesCompound(words) {
			l.listed = l.listed || slices.ContainsFunc(args, listExpanded)
			l.pieced = l.pieced || slices.ContainsFunc(args, listPieced)
		}
	case "let":
		// Reached behind command or builtin, or as \let, it is no LetClause.
		for _, w := range args {
			found := scanText(w.text, w.expanded, false, 0)
			l.place(found.reads || len(w.expanded) > 0, found.inside)
		}
	case "read":
		names = slices.Concat(nameWords(words), optionValues(args, 'a', "dinNptu"))
	default:
		names = nameWords(words)
	}
	for _, w := range names {
		l.name(w)
	}
}

// listExpanded says whether a value of w starts with an expansion, which may give a (…).
func listExpanded(w word) bool {
	return slices.ContainsFunc(w.valueStarts(), func(at int) bool {
		return slices.ContainsFunc(w.expanded, func(e span) bool { return e.start == at })
	})
}

// listPieced says whether w, a word with an expansion, may give a (…) value from a text that does not start
// with (: a value of w starts with (, or no = is written before the expansion.
func listPieced(w word) bool {
	if len(w.expanded) == 0 {
		return false
	}
	at := w.equals()
	return at < 0 || at > w.expanded[0].start ||
		slices.ContainsFunc(w.valueStarts(), func(at int) bool { return strings.HasPrefix(w.text[at:], "(") })
}

// takesWords keeps what words, a command as its wrappers leave it, holds for later. written is the command
// before its wrappers were taken off: its first word may be a function's name, and all the words behind it
// count.
func (r *reader) takesWords(written, words []word) {
	l := &r.later
	l.args = l.args || slices.ContainsFunc(written[1:], anywhere) || slices.ContainsFunc(words[1:], anywhere)
	if l.calls == nil {
		l.calls = map[string]texts{}
	}
	for _, w := range written[1:] {
		l.calls[written[0].text] = l.calls[written[0].text].or(held(w))
	}
	// The words of set may come back as $1, and those of echo and printf through a pipe or a substitution.
	if name := knownAs(words[0].text); words[0].text == "set" || name == "echo" || name == "printf" {
		for _, w := range words[1:] {
			l.found = l.found.or(held(w))
		}
	}
	l.takesNames(words)
	switch words[0].text {
	case "read", "mapfile", "readarray":
		l.reads = append(l.reads, words)
	case "getopts":
		l.positional = l.positional || takesAround(operands(words[1:], ""))
	}
}

// takesAround says whether ops, the operands of a getopts, may give it arguments from around it. With none
// after the option letters and the name, the positional ones count, as does any that is an expansion.
func takesAround(ops []word) bool {
	return len(ops) <= 2 || !ops[0].one || !ops[1].one || slices.ContainsFunc(ops[2:], func(w word) bool { return !w.literal })
}

// inputWords are the words of the here-documents and here-strings of redirects.
func inputWords(redirects []*syntax.Redirect) []*syntax.Word {
	var words []*syntax.Word
	for _, d := range redirects {
		if d.Op == syntax.WordHdoc {
			words = append(words, d.Word)
		} else if (d.Op == syntax.Hdoc || d.Op == syntax.DashHdoc) && d.Hdoc != nil {
			words = append(words, d.Hdoc)
		}
	}
	return words
}

// evaluatedInput says whether a here-document or here-string of redirects, of s, holds a word that is
// evaluated again, or one that cannot be read.
func (s script) evaluatedInput(redirects []*syntax.Redirect) bool {
	return s.evaluatesAll(inputWords(redirects)) != nil
}
