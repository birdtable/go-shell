package bash

import "slices"

// PrefixKind says what a Prefix is. Its zero value is no kind.
type PrefixKind int

const (
	// Assignment is one NAME=value, or NAME+=value, that stood before a command.
	Assignment PrefixKind = iota + 1
	// Wrapper is one program that runs the command after it, with its options.
	Wrapper
)

// Prefix is one assignment or one wrapper that stood before a command and is not in its Words.
type Prefix struct {
	Kind PrefixKind
	// Words are an assignment's one word, NAME=value, or a wrapper's name, its options, their values,
	// the word run after sudo's options and timeout's duration, with their quotes removed, as
	// Command.Words are. The words env -S makes stand in place of the option and its string: its
	// options are among env's words, and its assignments are entries of their own.
	Words []string
	// Literal is false when a word holds something the shell expands, as Command.Literal is.
	Literal bool
}

// prefix is the Prefix of kind that words make.
func prefix(kind PrefixKind, words ...word) Prefix {
	p := Prefix{Kind: kind, Words: make([]string, len(words)), Literal: true}
	for i, w := range words {
		p.Words[i] = w.text
		p.Literal = p.Literal && w.literal
	}
	return p
}

// inherit is a copy of the entries that stood around the script being read, paid for from the
// budget: each command of the script gets one, so nested scripts would otherwise grow past Limits.
func (r *reader) inherit() ([]Prefix, error) {
	if len(r.outer) == 0 {
		return nil, nil
	}
	n := 0
	for _, p := range r.outer {
		n++
		for _, w := range p.Words {
			n += len(w) + 1
		}
	}
	if err := r.spend(n); err != nil {
		return nil, err
	}
	out := slices.Clone(r.outer)
	for i := range out {
		out[i].Words = slices.Clone(out[i].Words)
	}
	return out, nil
}
