//go:build !windows

package main

import (
	"errors"
	"testing"

	"github.com/birdtable/go-shell/internal/bestfit"
)

// TestOffWindowsRunRefusesBeforeItWritesATable holds the tool to its word on any other system: run answers the scan's
// ErrNotWindows and never reaches the write.
func TestOffWindowsRunRefusesBeforeItWritesATable(t *testing.T) {
	t.Parallel()
	if err := run(); !errors.Is(err, bestfit.ErrNotWindows) {
		t.Errorf("run() = %v, want an error wrapping ErrNotWindows", err)
	}
}
