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
	literal := true
	var found scan
	var b strings.Builder
	for i, part := range w.Parts {
		var text string
		var err error
		switch p := part.(type) {
		case *syntax.Lit:
			literal = literal && (i != 0 || !strings.HasPrefix(p.Value, "~"))
			text = found.bare(p.Value)
		case *syntax.SglQuoted:
			text, err = quoted(p)
			found.before = 0
		case *syntax.DblQuoted:
			var plain bool
			text, plain, err = double(script, p)
			literal = literal && plain
			found.before = 0
		default:
			text = source(script, p)
			literal = false
		}
		if err != nil {
			return word{}, err
		}
		b.WriteString(text)
	}
	return word{text: b.String(), literal: literal && !found.expands}, nil
}

// scan follows the unquoted characters of one word, across its parts, for what the shell expands: a
// glob, a brace list, or a tilde after = or a colon. It takes more for a brace list than Bash does,
// and never less.
type scan struct {
	// before is the unquoted character just before, or 0.
	before               byte
	bracket, brace, list bool
	expands              bool
}

// bare is unquoted text with its backslashes removed.
func (s *scan) bare(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\\' && i+1 < len(text) {
			i++
			if text[i] != '\n' {
				b.WriteByte(text[i])
				s.before = 0
			}
			continue
		}
		s.take(c)
		b.WriteByte(c)
	}
	return b.String()
}

// take reads one unquoted character.
func (s *scan) take(c byte) {
	switch c {
	case '*', '?':
		s.expands = true
	case '[':
		s.bracket = true
	case ']':
		s.expands = s.expands || s.bracket
	case '{':
		s.brace = true
	case ',':
		s.list = s.list || s.brace
	case '.':
		s.list = s.list || s.brace && s.before == '.'
	case '}':
		s.expands = s.expands || s.list
	case '~':
		s.expands = s.expands || s.before == '=' || s.before == ':'
	}
	s.before = c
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
