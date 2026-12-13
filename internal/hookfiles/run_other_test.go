//go:build !windows

package hookfiles

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// logged is the start of each stand-in hatch: it adds its arguments, one call a line, to calls beside it.
const logged = "#!/bin/sh\necho \"$*\" >>\"$(dirname \"$0\")/calls\"\n"

// program writes body to path as a program. It holds syscall.ForkLock, so no program another test
// starts meanwhile inherits the open file, which would fail this one's start as a busy text file.
func program(t *testing.T, path, body string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// runCopy copies the module's hooks file name into a folder of its own, with hatch beside it unless
// hatch is empty, runs it by sh with args and a git that names the working folder as the top of the
// tree, and returns its exit code, its output and the calls the stand-in hatch logged.
func runCopy(t *testing.T, name, hatch string, args ...string) (int, string, []string) {
	t.Helper()
	dir, bin := t.TempDir(), t.TempDir()
	body, err := os.ReadFile(filepath.Join(root, "hooks", name))
	if err != nil {
		t.Fatal(err)
	}
	program(t, filepath.Join(dir, name), string(body))
	if hatch != "" {
		program(t, filepath.Join(dir, "hatch"), hatch)
	}
	program(t, filepath.Join(bin, "git"), "#!/bin/sh\npwd\n")
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{filepath.Join(dir, name)}, args...)...)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	code := 0
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var calls []string
	if len(log) != 0 {
		calls = strings.Split(strings.TrimSuffix(string(log), "\n"), "\n")
	}
	return code, string(out), calls
}

// TestPrePushTierRunsLeakThenFmt runs the tier by itself and wants hatch leak, then hatch fmt.
func TestPrePushTierRunsLeakThenFmt(t *testing.T) {
	t.Parallel()
	code, out, calls := runCopy(t, tier, logged)
	if code != 0 || len(calls) != 2 || calls[0] != "leak --names-list-env GRAGAS_NAMES_FILE" || calls[1] != "fmt" {
		t.Errorf("exit %d, calls %q, want 0, leak then fmt:\n%s", code, calls, out)
	}
}

// TestPrePushTierStopsWhereLeakRefuses wants the tier to end with leak's exit code and run no fmt.
func TestPrePushTierStopsWhereLeakRefuses(t *testing.T) {
	t.Parallel()
	code, out, calls := runCopy(t, tier, logged+"exit 1\n")
	if code != 1 || len(calls) != 1 {
		t.Errorf("exit %d, calls %q, want 1 and leak alone:\n%s", code, calls, out)
	}
}
