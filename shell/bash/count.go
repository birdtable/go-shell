package bash

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// substitution is a $(…), <(…) or >(…) of a script: the byte after its opening, and its ).
type substitution struct {
	open, shut int
	// quoted is set for one that stands in "…".
	quoted bool
	// process is set for a <( or >(, whose comments Bash may or may not read.
	process bool
	// comment is set for one counted for a comment in it.
	comment bool
}

// refused is the error of s where a count and the parser do not agree on its end.
func (s substitution) refused() error {
	if s.comment {
		return fmt.Errorf("%w: a substitution with a comment may not end where it is read to; take the comment out of it, or balance the comment's parentheses", ErrUnparsed)
	}
	return fmt.Errorf("%w: a substitution with a here-document may not end where it is read to"+passAFile, ErrUnparsed)
}

// counts bound what the searches of one script's substitutions read, as a multiple of its length.
const counts = 16

// rereads bound how many further readings one line may take.
const rereads = 16

// overrun is a substitution that the count closes at at, after its own ).
type overrun struct {
	substitution
	at int
}

// counter finds the ) of a substitution by counting parentheses over text, the lines of its
// here-documents taken as shell text too.
type counter struct {
	text string
	// left is how many bytes the counts may still read.
	left int
	// done holds the substitutions counted, by where they open.
	done map[int]bool
	// later holds each end of a substitution that a count finds after the parser's.
	later []overrun
}

// passAFile ends the refusals of a here-document in a substitution with what to write instead.
const passAFile = "; write the text to a file and pass the file, as git commit -F does"

func newCounter(text string) *counter {
	return &counter{text: text, left: counts * len(text), done: map[int]bool{}}
}

// document is the error of what is around doc, whose lines are body, and, where expands, of the
// substitutions in them.
func (c *counter) document(doc parsedDoc, from int, body string, expands bool) error {
	// Bash reads a substitution in a body without knowing $'…'.
	if doc.nested && strings.Contains(body, "$'") {
		return fmt.Errorf("%w: a here-document in a substitution in a body has a $'"+passAFile, ErrUnparsed)
	}
	if len(doc.around) > 0 && doc.elsewhere {
		return fmt.Errorf("%w: a here-document is in a substitution where none is read"+passAFile, ErrUnparsed)
	}
	for _, s := range doc.around {
		if err := c.check(s, from); err != nil {
			return err
		}
	}
	if !expands || doc.r.Hdoc == nil {
		return nil
	}
	return joinedOrTabbed(c.text, doc.r.Hdoc, doc.r.Op == syntax.DashHdoc)
}

// comments is the error of a # in s, which holds a here-document: one that s opens with, or, where s is
// in "…", one on a line that ends in a backslash.
func (c *counter) comments(s substitution) error {
	rest := c.text[s.open:]
	for strings.HasPrefix(rest, "\\\n") {
		rest = rest[len("\\\n"):]
	}
	if strings.HasPrefix(rest, "#") {
		return fmt.Errorf("%w: a substitution with a here-document opens with a #"+passAFile, ErrUnparsed)
	}
	if !s.quoted {
		return nil
	}
	for line := range strings.SplitSeq(c.text[s.open:s.shut], "\n") {
		if strings.Contains(line, "#") && joinsNext(line) {
			return fmt.Errorf("%w: a quoted substitution with a here-document has a line with a # that a backslash ends"+passAFile, ErrUnparsed)
		}
	}
	return nil
}

// check is the error of s, which holds a here-document whose lines start at from: s is closed before
// them, or the count closes it before the parser does, or does not read it. Each later end it finds is kept
// for reader.again.
func (c *counter) check(s substitution, from int) error {
	if s.shut < from {
		return fmt.Errorf("%w: a substitution is closed before the lines of its here-document"+passAFile, ErrUnparsed)
	}
	if c.done[s.open] {
		return nil
	}
	c.done[s.open] = true
	if !s.comment {
		if err := c.comments(s); err != nil {
			return err
		}
	}
	// The count of a <( or >(, and of one in "…", is made with its comments and without them.
	readings := []bool{s.quoted}
	if s.process || s.quoted {
		readings = []bool{false, true}
	}
	end := -1
	for _, deaf := range readings {
		at, ok := closing(c.text, s.open, deaf)
		read := len(c.text) - s.open
		if ok && at >= 0 {
			read = at - s.open
		}
		if c.left -= read; c.left < 0 {
			return fmt.Errorf("%w: its substitutions take too long to check"+passAFile, ErrUnparsed)
		}
		if !ok || (at >= 0 && at < s.shut) {
			return s.refused()
		}
		if at > s.shut && at != end {
			end = at
			c.later = append(c.later, overrun{s, at})
		}
	}
	return nil
}

// again is the error of the reading of w.s with l, from its opening to where the count closes it,
// replaced by a substitution that runs ":". That reading must give no other command than those of
// w.s, which start at w.from in r.out, save the ":". w.later are the later ends found in w.s: that reading
// passes over those of a substitution that opens before l, which the caller reads again itself.
func (r *reader) again(w reading, l overrun) error {
	s := w.s
	refused := l.refused()
	if r.reread++; r.reread > rereads || slices.ContainsFunc(s.expanded, func(e span) bool { return e.end > l.open }) {
		return refused
	}
	cut := func(text string) string { return text[:l.open] + ":" + text[l.at:] }
	second := *r
	second.out, second.found = nil, Line{}
	shorter := s
	shorter.text = cut(s.text)
	shorter.readAgain = map[span]bool{}
	for _, p := range w.later {
		switch {
		case p.open >= l.open:
		case p.at <= l.open:
			shorter.readAgain[span{p.open, p.at}] = true
		case p.at >= l.at:
			shorter.readAgain[span{p.open, p.at - (l.at - l.open - 1)}] = true
		}
	}
	if err := second.walk(shorter, cut(w.parsed), w.in, w.depth); err != nil {
		return err
	}
	r.reread, r.budget, r.later, r.lastDocs = second.reread, second.budget, second.later, second.lastDocs
	// A word of the first reading holds the substitution as it is written.
	opening := s.text[l.open-len("$(") : l.open]
	short := strings.NewReplacer(s.text[l.open-len("$("):l.shut+1], opening+":)")
	replaced := func(words []string) []string {
		out := slices.Clone(words)
		for i := range out {
			out[i] = short.Replace(out[i])
		}
		return out
	}
	var first []Command
	for _, c := range r.out[w.from:] {
		c.Words, c.Prefixes = replaced(c.Words), slices.Clone(c.Prefixes)
		for i := range c.Prefixes {
			c.Prefixes[i].Words = replaced(c.Prefixes[i].Words)
		}
		first = append(first, c)
	}
	for _, c := range second.out {
		same := func(d Command) bool { return reflect.DeepEqual(c, d) }
		if !slices.Equal(c.Words, []string{":"}) && !slices.ContainsFunc(first, same) {
			return refused
		}
	}
	// A piece of the second reading that spans the cut holds ":)" for all from the substitution's opening to
	// l.at: what the line has there is put back.
	start := l.open - len("$(")
	before, whole, after := s.text[:start], s.text[start:l.at+1], s.text[l.at+1:]
	r.gain(second.found, short.Replace, func(piece string) string {
		return putBack(piece, opening+":)", whole, before, after)
	})
	return nil
}

// putBack is piece with whole for the stub in it that stands where the text was cut: what piece has before
// that stub ends before, and what it has behind it starts after. Without such a stub it is piece.
func putBack(piece, stub, whole, before, after string) string {
	for i := 0; ; i++ {
		n := strings.Index(piece[i:], stub)
		if n < 0 {
			return piece
		}
		i += n
		if rest := piece[i+len(stub):]; strings.HasSuffix(before, piece[:i]) && strings.HasPrefix(after, rest) {
			return piece[:i] + whole + rest
		}
	}
}

// closing is where the ) stands that closes a substitution opened just before byte i of t, by a count
// of parentheses that passes over quoted text, a byte after a backslash and comments; -1 where there
// is none. ok is false where the count meets a "…" it does not read.
func closing(t string, i int, deaf bool) (at int, ok bool) {
	depth := 0
	// prev is the byte before, with each backslash and newline taken out: a # starts a comment only
	// after a blank or a newline.
	prev := byte(' ')
	for ; i < len(t); i++ {
		c := t[i]
		switch {
		case c == '\\':
			i++
			if i < len(t) && t[i] != '\n' {
				prev = t[i]
			}
			continue
		case c == '$' && i+1 < len(t) && t[i+1] == '\'':
			i = unescaped(t, i+2, '\'')
		case c == '\'':
			if n := strings.IndexByte(t[i+1:], '\''); n >= 0 {
				i += n + 1
			} else {
				i = len(t)
			}
		case c == '`':
			i = unescaped(t, i+1, '`')
		case c == '"':
			if i, ok = quotedEnd(t, i+1); !ok {
				return 0, false
			}
		case c == '#' && !deaf && blank(prev):
			i = commentEnd(t, i) - 1
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				return i, true
			}
			depth--
		}
		prev = c
	}
	return -1, true
}

func blank(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }

// unescaped is where the first q from i on stands that no backslash takes, or len(t) or more.
func unescaped(t string, i int, q byte) int {
	for ; i < len(t) && t[i] != q; i++ {
		if t[i] == '\\' {
			i++
		}
	}
	return i
}

// commentEnd is the newline that ends the comment at i, the first with no backslash before it, or
// len(t).
func commentEnd(t string, i int) int {
	for at := i; ; at++ {
		n := strings.IndexByte(t[at:], '\n')
		if n < 0 {
			return len(t)
		}
		at += n
		if !strings.HasSuffix(t[i:at], "\\") {
			return at
		}
	}
}

// quotedEnd is where the " stands that ends a "…" read from i on, or len(t) or more; a backquote pair
// in it is passed over whole. ok is false for one that holds a $( or ${ with a quote, a backslash or a
// comment in it, or one not closed before that ".
func quotedEnd(t string, i int) (end int, ok bool) {
	// open are the closers of the $( and ${ the reading is in.
	var open []byte
	plain := true
	for ; i < len(t) && t[i] != '"'; i++ {
		switch c := t[i]; {
		case c == '\\':
			i++
			plain = plain && (len(open) == 0 || i >= len(t) || t[i] == '\n')
		case c == '`':
			i = unescaped(t, i+1, '`')
		case c == '$' && i+1 < len(t) && (t[i+1] == '(' || t[i+1] == '{' || t[i+1] == '['):
			i++
			open = append(open, map[byte]byte{'(': ')', '{': '}', '[': ']'}[t[i]])
		case len(open) == 0:
		case c == '\'' || (c == '#' && blank(t[i-1])):
			plain = false
		case c == '(':
			open = append(open, ')')
		case c == '[' && open[len(open)-1] == ']':
			open = append(open, ']')
		case c == open[len(open)-1]:
			open = open[:len(open)-1]
		}
	}
	return i, i >= len(t) || (plain && len(open) == 0)
}

// joinedOrTabbed is the error of a $(, backquote or ${ in the body of a here-document with an unquoted
// end word whose text is not the body's once its lines are joined and, for tabs, their leading tabs
// are gone.
func joinedOrTabbed(text string, body *syntax.Word, tabs bool) error {
	var err error
	syntax.Walk(body, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst, *syntax.ArithmExp:
		case *syntax.ParamExp:
			if x.Short {
				return true
			}
		default:
			return err == nil
		}
		in := text[n.Pos().Offset():n.End().Offset()]
		if strings.Contains(in, "\\\n") || (tabs && strings.Contains(in, "\n\t")) {
			err = fmt.Errorf("%w: a substitution in a here-document holds a joined line or a leading tab"+passAFile, ErrUnparsed)
		}
		return err == nil
	})
	return err
}
