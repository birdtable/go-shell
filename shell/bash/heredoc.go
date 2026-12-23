package bash

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// hereDocs is the error of a here-document of file, the parse of s, whose start or end the parser does
// not have where Bash has it. Both are found here from the text, by Bash's rules, and the parser is
// trusted for neither.
func (s script) hereDocs(file *syntax.File) error {
	var docs []*syntax.Redirect
	syntax.Walk(file, func(n syntax.Node) bool {
		if r, ok := n.(*syntax.Redirect); ok && (r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc) {
			docs = append(docs, r)
		}
		return true
	})
	// Bash reads them in the order of their words, which the walk does not keep.
	slices.SortFunc(docs, func(a, b *syntax.Redirect) int { return cmp.Compare(a.Word.End().Offset(), b.Word.End().Offset()) })
	// after is, for the start of the line after an opening one, where the next of its documents starts.
	after := map[int]int{}
	for _, r := range docs {
		end, quoted, plain := endWord(r.Word)
		if !plain {
			return fmt.Errorf("%w: a here-document's end word is not one plain or quoted string", ErrUnparsed)
		}
		word := int(r.Word.End().Offset())
		line := nextLine(s.text, word)
		start, ok := after[line]
		if !ok {
			start = line
		}
		d := hereDoc{text: s.text, end: end, joins: !quoted, tabs: r.Op == syntax.DashHdoc}
		from, to, found := d.find(start)
		if !found || !d.parsedAt(r, word, start, from, to) {
			return fmt.Errorf("%w: a here-document may not end where it is read to", ErrUnparsed)
		}
		after[line] = min(to+1, len(s.text))
	}
	return nil
}

// hereDoc is what the search for the end of one here-document of text goes by.
type hereDoc struct {
	text, end string
	// joins is set for an end word with no quoting, under which a backslash and a newline join two lines.
	joins bool
	// tabs is set for <<-, which drops the tabs a line starts with.
	tabs bool
}

// find is the first line from start on that is the end word, whole, as the bytes from its first to the
// newline or the end of the text after it.
func (d hereDoc) find(start int) (from, to int, found bool) {
	var line strings.Builder
	from = start
	for at := start; at <= len(d.text); at = to + 1 {
		to = len(d.text)
		if i := strings.IndexByte(d.text[at:], '\n'); i >= 0 {
			to = at + i
		}
		l := d.text[at:to]
		if d.joins && to < len(d.text) && joinsNext(l) {
			line.WriteString(l[:len(l)-1])
			continue
		}
		line.WriteString(l)
		joined := line.String()
		if d.tabs {
			joined = strings.TrimLeft(joined, "\t")
		}
		if joined == d.end {
			return from, to, true
		}
		line.Reset()
		from = to + 1
	}
	return 0, 0, false
}

// parsedAt says whether the parser has r, whose end word ends at word, start at start and end at the
// line from from to to.
func (d hereDoc) parsedAt(r *syntax.Redirect, word, start, from, to int) bool {
	// A line that was joined is not the line the parser ends at.
	if strings.Contains(d.text[from:to], "\n") {
		return false
	}
	if r.Hdoc != nil && len(r.Hdoc.Parts) > 0 {
		return bodyStart(d.text, int(r.Hdoc.Pos().Offset())) == start && int(r.Hdoc.End().Offset()) == to
	}
	// The parser gives no place for a document with no body. It has none here either, and its opening
	// line holds nothing that could put its start further on.
	return from == start && !strings.ContainsAny(d.text[word:max(word, start)], "'\"`({")
}

// nextLine is the start of the line after the first newline from at on that no backslash joins, or the
// end of text.
func nextLine(text string, at int) int {
	for {
		i := strings.IndexByte(text[at:], '\n')
		if i < 0 {
			return len(text)
		}
		nl := at + i
		at = nl + 1
		if !joinsNext(text[strings.LastIndexByte(text[:nl], '\n')+1 : nl]) {
			return at
		}
	}
}

// joinsNext says whether the backslashes that end line are odd in number, so that the last joins the
// next line to it.
func joinsNext(line string) bool {
	return (len(line)-len(strings.TrimRight(line, `\`)))%2 == 1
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
