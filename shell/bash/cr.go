package bash

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Bash on Linux and macOS keeps a carriage return as an ordinary byte of its word. The parser does
// not: it drops one before a line end, and takes a lone one as a blank. So it is given another byte
// in the place of each, one for one, and what it reads is given the carriage returns back.

// standIns are the bytes that may take that place: the control bytes that neither the parser nor this
// package gives a meaning. Left out are NUL, which the parser drops, tab and newline, which end a
// word, \v and \f, which env -S splits at, and the carriage return itself. The one used is never a
// byte of the text, so each it holds afterwards was a carriage return.
const standIns = "\x01\x02\x03\x04\x05\x06\x07\x08\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f"

// standIn is a byte of standIns that text does not hold.
func standIn(text string) (byte, error) {
	for i := range len(standIns) {
		if strings.IndexByte(text, standIns[i]) < 0 {
			return standIns[i], nil
		}
	}
	return 0, fmt.Errorf("%w: it holds a carriage return and every control byte that could stand for one", ErrUnparsed)
}

// restore gives every literal and single-quoted part of file its carriage returns back.
func restore(file *syntax.File, in byte) {
	old := string([]byte{in})
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Lit:
			n.Value = strings.ReplaceAll(n.Value, old, "\r")
		case *syntax.SglQuoted:
			n.Value = strings.ReplaceAll(n.Value, old, "\r")
		}
		return true
	})
}

// restoreError is err, the parser's, with no stand-in in the text it quotes, raw or escaped.
func restoreError(err error, in byte) error {
	var parse syntax.ParseError
	if !errors.As(err, &parse) {
		return err
	}
	raw := string([]byte{in})
	escaped := strings.Trim(strconv.Quote(raw), `"`)
	parse.Text = strings.NewReplacer(raw, `\r`, escaped, `\r`).Replace(parse.Text)
	return parse
}

// withoutCR is s as a Bash that drops every carriage return of its input reads it, as Git for
// Windows' does.
func withoutCR(s script) script {
	// at[i] is how many bytes of s.text[:i] stay.
	at := make([]int, len(s.text)+1)
	for i := range len(s.text) {
		at[i+1] = at[i]
		if s.text[i] != '\r' {
			at[i+1]++
		}
	}
	out := script{text: strings.ReplaceAll(s.text, "\r", ""), notBash: s.notBash, other: s.other, same: s.same}
	for _, e := range s.expanded {
		out.expanded = append(out.expanded, span{at[e.start], at[e.end]})
	}
	return out
}

// whole is a Command as once compares it, every field of it.
func whole(c Command) string { return fmt.Sprintf("%#v", c) }

// itself is v as once compares it, where v can be compared.
func itself[T comparable](v T) T { return v }

// once drops each entry of out from mid on whose key is that of one of out[from:mid], each of those
// answering for one.
func once[T any, K comparable](out []T, from, mid int, key func(T) K) []T {
	had := map[K]int{}
	for _, c := range out[from:mid] {
		had[key(c)]++
	}
	n := mid
	for _, c := range out[mid:] {
		if k := key(c); had[k] > 0 {
			had[k]--
			continue
		}
		out[n] = c
		n++
	}
	return slices.Delete(out, n, len(out))
}
