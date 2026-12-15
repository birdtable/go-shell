package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/internal/bestfit"
)

// TestTableRefusesAScanWithoutTheFullwidthQuoteOrBackslash holds the generator's refusal: a scan that lacks U+FF02 or
// U+FF3C writes no table, and the error names the rune it lacks.
func TestTableRefusesAScanWithoutTheFullwidthQuoteOrBackslash(t *testing.T) {
	t.Parallel()
	quote := bestfit.Hit{Rune: 0xFF02, Byte: '"', Pages: []int{1252}}
	backslash := bestfit.Hit{Rune: 0xFF3C, Byte: '\\', Pages: []int{1252}}
	for _, c := range []struct {
		hits    []bestfit.Hit
		lacking string
	}{
		{nil, "U+FF02"},
		{[]bestfit.Hit{backslash}, "U+FF02"},
		{[]bestfit.Hit{quote}, "U+FF3C"},
	} {
		src, n, err := table(c.hits)
		if err == nil || !strings.Contains(err.Error(), c.lacking) || src != nil || n != 0 {
			t.Errorf("table(%v) = %d bytes, %d runes, %v; want no table and an error naming %s", c.hits, len(src), n, err, c.lacking)
		}
	}
}

// TestTableWritesTheCheckedInFileFromTheHitsItNames reads shell's table back into the hits its comments name and
// writes it again: the generator must give the checked-in file byte for byte, so the table and the tool that writes it
// cannot drift apart on any system, though only Windows can run the scan itself.
func TestTableWritesTheCheckedInFileFromTheHitsItNames(t *testing.T) {
	t.Parallel()
	want, err := os.ReadFile("../../shell/bestfit_table.go")
	if err != nil {
		t.Fatal(err)
	}
	hits := hitsOf(t, want)
	got, n, err := table(hits)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("table() does not write shell/bestfit_table.go again from the hits it names:\n%s", got)
	}
	if lines := bytes.Count(want, []byte("\n\t0x")); n != lines {
		t.Errorf("table() counts %d runes; the file holds %d", n, lines)
	}
}

// TestNameSaysTheTabAndTheSpaceInWords holds the comment's names for the four bytes: the two that draw as nothing are
// words, the quote and the backslash are themselves.
func TestNameSaysTheTabAndTheSpaceInWords(t *testing.T) {
	t.Parallel()
	for b, want := range map[byte]string{'\t': "tab", ' ': "space", '"': `"`, '\\': `\`} {
		if got := name(b); got != want {
			t.Errorf("name(0x%02X) = %q, want %q", b, got, want)
		}
	}
}

// hitsOf is the hits a table's lines name, in the file's order: one hit for each "<byte> on <pages>" of a rune's
// comment.
func hitsOf(t *testing.T, src []byte) []bestfit.Hit {
	t.Helper()
	bytesOf := map[string]byte{"tab": '\t', "space": ' ', `"`: '"', `\`: '\\'}
	var hits []bestfit.Hit
	for line := range strings.Lines(string(src)) {
		code, notes, ok := strings.Cut(strings.TrimSpace(line), ", // ")
		if !ok || !strings.HasPrefix(code, "0x") {
			continue
		}
		r, err := strconv.ParseInt(code[2:], 16, 32)
		if err != nil {
			t.Fatalf("the line %q names no rune: %v", line, err)
		}
		for note := range strings.SplitSeq(notes, "; ") {
			word, list, ok := strings.Cut(note, " on ")
			b, known := bytesOf[word]
			if !ok || !known {
				t.Fatalf("the line %q names no byte and pages in %q", line, note)
			}
			var pages []int
			for p := range strings.FieldsSeq(list) {
				page, err := strconv.Atoi(p)
				if err != nil {
					t.Fatalf("the line %q names a page %q that is no number", line, p)
				}
				pages = append(pages, page)
			}
			hits = append(hits, bestfit.Hit{Rune: rune(r), Byte: b, Pages: pages})
		}
	}
	if len(hits) == 0 {
		t.Fatal("the table names no hits")
	}
	return hits
}
