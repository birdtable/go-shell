package bash

import "testing"

// A here-document of a reading that is made again counts as one of the first.
func TestAgainKeepsTheCountOfLastDocuments(t *testing.T) {
	t.Parallel()
	const text = "x=$(a)\n: <<E\nb\nE"
	r := &reader{depth: defaultDepth, budget: defaultBytes, ints: map[string]bool{}}
	// The substitution that runs a opens before byte 4, and both its ends are byte 5.
	over := overrun{open: 4, shut: 5, at: 5}
	if err := r.again(reading{s: script{text: text}, parsed: text}, over); err != nil {
		t.Fatal(err)
	}
	if r.lastDocs != 1 {
		t.Errorf("lastDocs = %d, want 1", r.lastDocs)
	}
}
