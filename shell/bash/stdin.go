package bash

import (
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// input is the heredoc or here-string that a command with these redirects reads as its standard
// input, or nil: the last redirect of file descriptor 0 wins, and what a file or another descriptor
// holds cannot be seen.
func input(redirects []*syntax.Redirect) *syntax.Redirect {
	var last *syntax.Redirect
	for _, r := range redirects {
		if r.N != nil {
			if n, err := strconv.Atoi(r.N.Value); err != nil || n != 0 {
				continue
			}
		}
		switch r.Op {
		case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc, syntax.RdrIn, syntax.RdrInOut:
		case syntax.DplIn:
			// <&0 leaves standard input as it was.
			if r.Word.Lit() == "0" {
				continue
			}
		default:
			// An output operator is one of standard input only when 0 is written before it.
			if r.N == nil {
				continue
			}
		}
		last = r
	}
	if last == nil || (last.Op != syntax.Hdoc && last.Op != syntax.DashHdoc && last.Op != syntax.WordHdoc) {
		return nil
	}
	return last
}

// feed is the text that r, a heredoc or a here-string of s, gives a command to read.
func feed(s script, r *syntax.Redirect) (script, error) {
	if r.Op == syntax.WordHdoc {
		w, err := unquote(s, r.Word)
		return w.script(), err
	}
	if r.Hdoc == nil {
		return script{}, nil
	}
	// A delimiter with any quoting leaves the body as written.
	asWritten := r.Word.Lit() == "" || strings.Contains(r.Word.Lit(), `\`)
	b := body{tabs: r.Op == syntax.DashHdoc, start: true}
	for _, part := range r.Hdoc.Parts {
		if lit, ok := part.(*syntax.Lit); ok {
			b.text(lit.Value, !asWritten)
			continue
		}
		b.expansion(source(s, part))
	}
	out := script{text: b.b.String(), expanded: b.expanded}
	if s.holds(r.Hdoc) {
		out.expanded = []span{{0, len(out.text)}}
	}
	return out, nil
}

// body builds the text of a heredoc.
type body struct {
	b        strings.Builder
	expanded []span
	// tabs is true for <<-, which drops the tabs that start a line, and start is true at one.
	tabs, start bool
}

// text adds literal text. In a body the shell expands, a backslash escapes a dollar, a backquote, a
// backslash and a newline, and nothing else.
func (b *body) text(text string, escapes bool) {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if b.tabs && b.start && c == '\t' {
			continue
		}
		b.start = c == '\n'
		if escapes && c == '\\' && i+1 < len(text) {
			switch text[i+1] {
			case '\n':
				i++
				continue
			case '$', '`', '\\':
				i++
				c = text[i]
			}
		}
		b.b.WriteByte(c)
	}
}

// expansion adds the source text of what the shell expands.
func (b *body) expansion(text string) {
	b.expanded = append(b.expanded, span{b.b.Len(), b.b.Len() + len(text)})
	b.b.WriteString(text)
	b.start = false
}
