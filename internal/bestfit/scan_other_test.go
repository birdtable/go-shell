//go:build !windows

package bestfit_test

import (
	"errors"
	"testing"

	"github.com/birdtable/go-shell/internal/bestfit"
)

// TestOffWindowsScanAndHitsAnswerErrNotWindowsAndNoRunes holds the package's word for every other system: no system
// but Windows has the conversion, so both calls answer ErrNotWindows and nothing that could pass for a set.
func TestOffWindowsScanAndHitsAnswerErrNotWindowsAndNoRunes(t *testing.T) {
	t.Parallel()
	hits, err := bestfit.Hits()
	if !errors.Is(err, bestfit.ErrNotWindows) || hits != nil {
		t.Errorf("Hits() = %v, %v; want nil, ErrNotWindows", hits, err)
	}
	runes, err := bestfit.Scan()
	if !errors.Is(err, bestfit.ErrNotWindows) || runes != nil {
		t.Errorf("Scan() = %v, %v; want nil, ErrNotWindows", runes, err)
	}
}
