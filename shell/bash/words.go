package bash

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// source is the text of s that n was read from.
func source(s script, n syntax.Node) string {
	return s.text[n.Pos().Offset():n.End().Offset()]
}

// unquote is w, a word of s, with its quotes removed and each expansion left as written.
func unquote(s script, w *syntax.Word) (word, error) {
	literal, one := true, true
	var expanded []span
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
			var inside []span
			text, inside, err = double(s, p)
			literal = literal && len(inside) == 0
			one = one && !several(p)
			for _, e := range inside {
				expanded = append(expanded, span{b.Len() + e.start, b.Len() + e.end})
			}
			found.before = 0
		default:
			text = source(s, p)
			literal, one = false, false
			expanded = append(expanded, span{b.Len(), b.Len() + len(text)})
		}
		if err != nil {
			return word{}, err
		}
		b.WriteString(text)
	}
	out := word{text: b.String(), literal: literal && !found.expands, expanded: expanded, evaluated: evaluatedAt(b.String(), expanded), written: source(s, w), dollar: dollarAt(b.String(), expanded), one: one && !found.expands, braced: found.braced}
	// Quote removal moves the bytes, so a word that holds any of what the shell around s expands is
	// taken as expanded from end to end.
	if s.holds(w) {
		out.literal, out.one, out.expanded = false, false, []span{{0, len(out.text)}}
	}
	return out, nil
}

// several says whether q may give more than one word, as "$@", "${a[@]}" and "${!x}" do.
func several(q *syntax.DblQuoted) bool {
	found := false
	syntax.Walk(q, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CmdSubst:
			return false
		case *syntax.ParamExp:
			index, ok := n.Index.(*syntax.Word)
			all := ok && index.Lit() == "@" || n.Param != nil && n.Param.Value == "@"
			found = found || !n.Length && (all || n.Excl)
		}
		return !found
	})
	return found
}

// scan follows the unquoted characters of one word, across its parts, for what the shell expands: a
// glob, a brace list, or a tilde after = or a colon. It takes more for a brace list than Bash does,
// and never less.
type scan struct {
	// before is the unquoted character just before, or 0.
	before               byte
	bracket, brace, list bool
	// expands is true for any of them, braced for a brace list.
	expands, braced bool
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
		s.braced = s.braced || s.list
	case '~':
		s.expands = s.expands || s.before == '=' || s.before == ':'
	}
	s.before = c
}

// quoted is the text a quoted part stands for, one that holds no expansion.
func quoted(p syntax.WordPart) (string, error) {
	if q, ok := p.(*syntax.SglQuoted); ok {
		if !q.Dollar {
			return q.Value, nil
		}
		return ansi(q.Value)
	}
	// A new Config each time: Literal writes to the one it is given.
	text, err := expand.Literal(&expand.Config{}, &syntax.Word{Parts: []syntax.WordPart{p}})
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnparsed, err)
	}
	return text, nil
}

// double is a double-quoted part of s with its quotes removed, and where its expansions stand in
// that text.
func double(s script, d *syntax.DblQuoted) (string, []span, error) {
	var b strings.Builder
	var expanded []span
	for _, part := range d.Parts {
		if _, ok := part.(*syntax.Lit); !ok {
			text := source(s, part)
			expanded = append(expanded, span{b.Len(), b.Len() + len(text)})
			b.WriteString(text)
			continue
		}
		text, err := quoted(&syntax.DblQuoted{Parts: []syntax.WordPart{part}})
		if err != nil {
			return "", nil, err
		}
		b.WriteString(text)
	}
	return b.String(), expanded, nil
}

// declaration adds a declare, export, local, readonly, typeset or nameref command of s.
func (r *reader) declaration(s script, d *syntax.DeclClause) error {
	words, err := s.commandWords(d)
	if err != nil {
		return err
	}
	if err := evaluates(words); err != nil {
		return err
	}
	r.later.takesNames(words)
	if valuesEvaluated(words) {
		if err := s.evaluatesElements(d); err != nil {
			return err
		}
	}
	return r.add(words, nil)
}

// assignment is one argument of a declaration: an option or a name, or a name with its value.
func assignment(s script, a *syntax.Assign) (word, error) {
	switch {
	case a.Index != nil:
		var out word
		if a.Array == nil && a.Value != nil {
			value, err := unquote(s, a.Value)
			if err != nil {
				return word{}, err
			}
			out = behind(s.text[a.Pos().Offset():a.Value.Pos().Offset()], value)
		} else {
			out.text = source(s, a)
		}
		at := int(a.Index.Pos().Offset() - a.Pos().Offset())
		var subscript []span
		for _, e := range s.expansions(a.Index) {
			subscript = append(subscript, span{at + e.start, at + e.end})
		}
		out.expanded = append(subscript, out.expanded...)
		return out, nil
	case a.Array != nil:
		return word{text: source(s, a)}, nil
	case a.Name == nil:
		return unquote(s, a.Value)
	case a.Naked:
		return word{text: a.Name.Value, literal: !s.holds(a)}, nil
	}
	op := "="
	if a.Append {
		op = "+="
	}
	value := word{literal: true}
	if a.Value != nil {
		var err error
		if value, err = unquote(s, a.Value); err != nil {
			return word{}, err
		}
	}
	out := behind(a.Name.Value+op, value)
	out.literal = value.literal && !s.holds(a)
	return out, nil
}

// behind is value with head, a name and its = as the line has them, in front of it.
func behind(head string, value word) word {
	out := word{text: head + value.text}
	for _, e := range value.expanded {
		out.expanded = append(out.expanded, span{len(head) + e.start, len(head) + e.end})
	}
	if value.evaluated > 0 {
		out.evaluated = len(head) + value.evaluated
	}
	if value.dollar > 0 {
		out.dollar = len(head) + value.dollar
	}
	return out
}
