package bestfit_test

import (
	"slices"
	"testing"

	"github.com/birdtable/go-shell/internal/bestfit"
)

// TestPagesAreTheFourteenAscendingAndEachCallIsNew holds Pages to the code pages the package names, ascending, and to a
// new slice on each call: a caller that writes into one never changes what the scan asks.
func TestPagesAreTheFourteenAscendingAndEachCallIsNew(t *testing.T) {
	t.Parallel()
	want := []int{874, 932, 936, 949, 950, 1250, 1251, 1252, 1253, 1254, 1255, 1256, 1257, 1258}
	got := bestfit.Pages()
	if !slices.Equal(got, want) {
		t.Fatalf("Pages() = %v, want %v", got, want)
	}
	if !slices.IsSorted(got) {
		t.Errorf("Pages() is not ascending: %v", got)
	}
	got[0] = 0
	if again := bestfit.Pages(); !slices.Equal(again, want) {
		t.Errorf("a write into one answer of Pages changed the next: %v", again)
	}
}

// TestBytesAreTheFourOfTheArgvRuleAndEachCallIsNew holds Bytes to the tab, the space, the double quote and the
// backslash, ascending, and to a new slice on each call.
func TestBytesAreTheFourOfTheArgvRuleAndEachCallIsNew(t *testing.T) {
	t.Parallel()
	want := []byte{'\t', ' ', '"', '\\'}
	got := bestfit.Bytes()
	if !slices.Equal(got, want) {
		t.Fatalf("Bytes() = %q, want %q", got, want)
	}
	if !slices.IsSorted(got) {
		t.Errorf("Bytes() is not ascending: %q", got)
	}
	got[0] = 'x'
	if again := bestfit.Bytes(); !slices.Equal(again, want) {
		t.Errorf("a write into one answer of Bytes changed the next: %q", again)
	}
}
