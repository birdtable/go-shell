package bash

import (
	"slices"

	"mvdan.cc/sh/v3/syntax"
)

// later keeps what the walk meets that counts only against the whole line: the input of each statement,
// what a getopts may take, and which names are integers. It is checked once the whole line is read.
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
}

// error is errEvaluated where what was met counts, with ints the integer names of the whole line.
func (l *later) error(ints map[string]bool) error {
	if l.every {
		if l.value {
			return errEvaluated
		}
		ints["*"] = true
	}
	reads := slices.ContainsFunc(l.reads, func(words []word) bool { return namesInteger(words, ints) })
	if l.input && reads || l.positional && (l.args || l.value) && isInteger(ints, "OPTARG") {
		return errEvaluated
	}
	return nil
}

// gathers keeps what n, a node of s, holds for later.
func (r *reader) gathers(s script, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.ForClause:
		// A select counts as a read with no name does.
		if n.Select {
			r.later.reads = append(r.later.reads, []word{{text: "read", literal: true}})
		}
	case *syntax.Stmt:
		r.later.input = r.later.input || s.evaluatedInput(n.Redirs)
	}
	// A value that cannot be read counts as one that is evaluated again, in the check that stands where
	// every name is an integer.
	r.later.value = r.later.value || s.evaluatesIntegers(n, map[string]bool{"*": true}) != nil
}

// takesWords keeps what words, a command as its wrappers leave it, holds for later. written is the command
// before its wrappers were taken off: its first word may be a function's name, and all the words behind it
// count.
func (r *reader) takesWords(written, words []word) {
	l := &r.later
	l.args = l.args || slices.ContainsFunc(written[1:], anywhere) || slices.ContainsFunc(words[1:], anywhere)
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

// evaluatedInput says whether a here-document or here-string of redirects, of s, holds a word that is
// evaluated again, or one that cannot be read.
func (s script) evaluatedInput(redirects []*syntax.Redirect) bool {
	var words []*syntax.Word
	for _, d := range redirects {
		if d.Op == syntax.WordHdoc {
			words = append(words, d.Word)
		} else if (d.Op == syntax.Hdoc || d.Op == syntax.DashHdoc) && d.Hdoc != nil {
			words = append(words, d.Hdoc)
		}
	}
	return s.evaluatesAll(words) != nil
}
