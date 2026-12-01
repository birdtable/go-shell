package bash

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// source is the text of script that n was read from.
func source(script string, n syntax.Node) string {
	return script[n.Pos().Offset():n.End().Offset()]
}

// unquote is w, a word of script, with its quotes removed and each expansion left as written.
func unquote(script string, w *syntax.Word) (word, error) {
	// SplitBraces replaces the parts of the word it is given, so it is given a copy.
	braces := *w
	out := word{literal: !syntax.SplitBraces(&braces)}
	var b strings.Builder
	for i, part := range w.Parts {
		var text string
		var literal bool
		var err error
		switch p := part.(type) {
		case *syntax.Lit:
			text, literal = bare(p.Value, i == 0)
		case *syntax.SglQuoted:
			text, err = quoted(p)
			literal = true
		case *syntax.DblQuoted:
			text, literal, err = double(script, p)
		default:
			text = source(script, p)
		}
		if err != nil {
			return word{}, err
		}
		b.WriteString(text)
		out.literal = out.literal && literal
	}
	out.text = b.String()
	return out, nil
}

// bare is unquoted text with its backslashes removed, and whether the shell takes it as it is: it
// holds no glob and, at the start of a word, no tilde.
func bare(s string, first bool) (string, bool) {
	literal := !first || !strings.HasPrefix(s, "~")
	bracket := false
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			if i+1 < len(s) {
				i++
				if s[i] != '\n' {
					b.WriteByte(s[i])
				}
				continue
			}
		case '*', '?':
			literal = false
		case '[':
			bracket = true
		case ']':
			literal = literal && !bracket
		}
		b.WriteByte(c)
	}
	return b.String(), literal
}

// quoted is the text a quoted part stands for, one that holds no expansion.
func quoted(p syntax.WordPart) (string, error) {
	// A new Config each time: Literal writes to the one it is given.
	text, err := expand.Literal(&expand.Config{}, &syntax.Word{Parts: []syntax.WordPart{p}})
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnparsed, err)
	}
	return text, nil
}

// double is a double-quoted part of script with its quotes removed, and whether it holds no
// expansion.
func double(script string, d *syntax.DblQuoted) (string, bool, error) {
	var b strings.Builder
	literal := true
	for _, part := range d.Parts {
		if _, ok := part.(*syntax.Lit); !ok {
			b.WriteString(source(script, part))
			literal = false
			continue
		}
		text, err := quoted(&syntax.DblQuoted{Parts: []syntax.WordPart{part}})
		if err != nil {
			return "", false, err
		}
		b.WriteString(text)
	}
	return b.String(), literal, nil
}

// declaration adds a declare, export, local, readonly, typeset or nameref command of script.
func (r *reader) declaration(script string, d *syntax.DeclClause) error {
	words := []word{{text: d.Variant.Value, literal: true}}
	for _, a := range d.Args {
		w, err := assignment(script, a)
		if err != nil {
			return err
		}
		words = append(words, w)
	}
	r.add(words)
	return nil
}

// assignment is one argument of a declaration: an option or a name, or a name with its value.
func assignment(script string, a *syntax.Assign) (word, error) {
	switch {
	case a.Array != nil || a.Index != nil:
		return word{text: source(script, a)}, nil
	case a.Name == nil:
		return unquote(script, a.Value)
	case a.Naked:
		return word{text: a.Name.Value, literal: true}, nil
	}
	op := "="
	if a.Append {
		op = "+="
	}
	value := word{literal: true}
	if a.Value != nil {
		var err error
		if value, err = unquote(script, a.Value); err != nil {
			return word{}, err
		}
	}
	return word{text: a.Name.Value + op + value.text, literal: value.literal}, nil
}
