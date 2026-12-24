package shell_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// What it costs when this fails: a shell is run with other words than the ones that keep argv as it is.
func TestStartupArgvIsTheShellsArgumentList(t *testing.T) {
	t.Parallel()
	for program, name := range map[string]string{"bash": "bash", "/bin/zsh": "zsh", "/opt/x/Bash": "bash"} {
		got, err := shell.StartupArgv(program, "/a:/b", []string{"npm", "", "$x"})
		want := []string{program, "-i", "+m", "-c", `export PATH="$1"; shift; "$@"`, name, "/a:/b", "npm", "", "$x"}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("StartupArgv(%q): %q, %v, want %q", program, got, err, want)
		}
	}
}

// What it costs when this fails: a shell that reads the script another way is handed it.
func TestStartupArgvRefuses(t *testing.T) {
	t.Parallel()
	one := []string{"x"}
	for _, program := range []string{"fish", "/bin/csh", "tcsh", "xonsh", "nu", "elvish"} {
		if got, err := shell.StartupArgv(program, "/bin", one); got != nil || !errors.Is(err, shell.ErrNoDialect) {
			t.Errorf("StartupArgv(%q): %q, %v, want ErrNoDialect", program, got, err)
		}
	}
	for _, program := range []string{"rbash", "sh", "dash", "ash", "ksh", "ksh93", "mksh", "busybox", "pwsh", "cmd", "python", "-bash", ""} {
		if got, err := shell.StartupArgv(program, "/bin", one); got != nil || err == nil || errors.Is(err, shell.ErrNoDialect) {
			t.Errorf("StartupArgv(%q): %q, %v, want a refusal that is not ErrNoDialect", program, got, err)
		}
	}
	if got, err := shell.StartupArgv("bash", "/bin", nil); got != nil || err == nil {
		t.Errorf("an empty argv: %q, %v", got, err)
	}
	for _, c := range []struct {
		path string
		argv []string
	}{{"/bin\x00", one}, {"/bin", []string{"a\x00"}}, {"/bin", []string{"a", "b\x00c"}}} {
		if got, err := shell.StartupArgv("zsh", c.path, c.argv); got != nil || !errors.Is(err, shell.ErrNUL) {
			t.Errorf("StartupArgv with path %q and argv %q: %q, %v, want ErrNUL", c.path, c.argv, got, err)
		}
	}
}
