package bash

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// hereEnd is the error of a here-document of s whose end Bash may find before the parser does, as the
// parser does not read every end word as Bash reads it, nor join the lines of a body before it looks
// for the end word.
func (s script) hereEnd(r *syntax.Redirect) error {
	if r.Op != syntax.Hdoc && r.Op != syntax.DashHdoc {
		return nil
	}
	end, quoted, plain := endWord(r.Word)
	if !plain {
		return fmt.Errorf("%w: a here-document's end word is not one plain or quoted string", ErrUnparsed)
	}
	// A quoted end word joins no lines, and an empty body holds none.
	if quoted || r.Hdoc == nil {
		return nil
	}
	lines := strings.Split(s.text[bodyStart(s.text, int(r.Hdoc.Pos().Offset())):int(r.Hdoc.End().Offset())], "\n")
	var line strings.Builder
	// The last of lines is the one the parser ends the body at.
	for _, l := range lines[:len(lines)-1] {
		// A backslash joins the next line to its own where the backslashes that end it are odd in number.
		if (len(l)-len(strings.TrimRight(l, `\`)))%2 == 1 {
			line.WriteString(l[:len(l)-1])
			continue
		}
		line.WriteString(l)
		joined := line.String()
		if r.Op == syntax.DashHdoc {
			joined = strings.TrimLeft(joined, "\t")
		}
		if joined == end {
			return fmt.Errorf("%w: Bash ends a here-document at lines it joins", ErrUnparsed)
		}
		line.Reset()
	}
	return nil
}

// endWord is the text of a here-document's end word w and whether it is quoted. plain is false unless w
// is one bare word, one '…', or one "…" with no backslash in it.
func endWord(w *syntax.Word) (end string, quoted, plain bool) {
	if len(w.Parts) != 1 {
		return "", false, false
	}
	switch p := w.Parts[0].(type) {
	case *syntax.Lit:
		end = strings.ReplaceAll(p.Value, "\\\n", "")
		return end, strings.Contains(end, `\`), true
	case *syntax.SglQuoted:
		return p.Value, true, !p.Dollar
	case *syntax.DblQuoted:
		if p.Dollar || len(p.Parts) > 1 {
			return "", false, false
		}
		if len(p.Parts) == 0 {
			return "", true, true
		}
		l, ok := p.Parts[0].(*syntax.Lit)
		if !ok || strings.Contains(l.Value, `\`) {
			return "", false, false
		}
		return l.Value, true, true
	}
	return "", false, false
}

// bodyStart is where the lines of a here-document begin, for one whose first part the parser puts at
// from: the parser may pass over lines that hold nothing but a backslash, after any tabs.
func bodyStart(text string, from int) int {
	at := strings.LastIndexByte(text[:from], '\n') + 1
	for at > 0 {
		prev := strings.LastIndexByte(text[:at-1], '\n') + 1
		if strings.TrimLeft(text[prev:at-1], "\t") != `\` {
			break
		}
		at = prev
	}
	return at
}
