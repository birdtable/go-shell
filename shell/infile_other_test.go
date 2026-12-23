//go:build !windows

package shell_test

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// readInFile writes line into a script file, runs it with sh and gives what printf was handed.
func readInFile(t *testing.T, args []string) []string {
	t.Helper()
	line, err := shell.QuoteInFile(shell.POSIX, append([]string{"printf", `%s\0`}, args...))
	if err != nil {
		t.Fatal(err)
	}
	file := t.TempDir() + "/s.sh"
	if err := os.WriteFile(file, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "sh", file).Output()
	if err != nil {
		t.Fatalf("sh ran %q: %v", line, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// What it costs when this fails: a script file runs a program with another argv, or a second command.
func TestQuoteInFileIsReadBackBySh(t *testing.T) {
	t.Parallel()
	want := inFileArgs()
	if got := readInFile(t, want); !slices.Equal(got, want) {
		t.Errorf("sh gave %q, want %q", got, want)
	}
}

func FuzzQuoteInFileIsReadBackBySh(f *testing.F) {
	for _, a := range inFileArgs() {
		f.Add(a)
	}
	f.Fuzz(func(t *testing.T, a string) {
		if _, err := shell.QuoteInFile(shell.POSIX, []string{a}); err != nil {
			return
		}
		want := []string{a, "z"}
		if got := readInFile(t, want); !slices.Equal(got, want) {
			t.Errorf("sh gave %q, want %q", got, want)
		}
	})
}
