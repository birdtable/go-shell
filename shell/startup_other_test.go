//go:build !windows

package shell_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/go-shell/shell"
)

// startupFile is read by both shells: a function, an alias of its name, an alias alone and a PATH of its own.
//
// It also takes away the handler of a command nobody has, by its name in bash and in zsh. Ubuntu's
// /etc/bash.bashrc defines one that may print on stdout where a package holds the name, and a test wants
// nothing printed there. zsh complains on stderr of a function it does not have.
const startupFile = `unset -f command_not_found_handle command_not_found_handler 2>/dev/null
f() { printf '%s\0' function "$@"; }
alias f='echo alias'
alias only='echo alias'
PATH=/nowhere
`

// startupShells is bash and zsh by the paths macOS and Ubuntu give them; on macOS that bash is 3.2. A system
// without one of them fails the test: none is skipped.
func startupShells() []string { return []string{"/bin/bash", "/bin/zsh"} }

// throughStartup runs argv through program with rc as its startup file and no terminal, and gives what was printed
// and the exit code. env is the caller's environment beside HOME.
func throughStartup(t *testing.T, program, rc, path string, env, argv []string) (string, int) {
	t.Helper()
	home := t.TempDir()
	// .hushlogin keeps Ubuntu's /etc/bash.bashrc from printing its hint about sudo.
	for name, text := range map[string]string{".bashrc": rc, ".zshrc": rc, ".hushlogin": ""} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args, err := shell.StartupArgv(program, path, argv)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append([]string{"HOME=" + home, "TERM=dumb"}, env...)
	// A session of its own has no controlling terminal.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() != nil || err != nil && !errors.As(err, &exit) {
		t.Fatalf("%q: %v, %v, stderr %q", args, err, ctx.Err(), stderr.String())
	}
	return stdout.String(), cmd.ProcessState.ExitCode()
}

// What it costs when this fails: a program is run with another argv than the caller's.
func TestStartupArgvGivesAProgramItsArguments(t *testing.T) {
	t.Parallel()
	want := []string{"", "a b", `'"`, "$x", "$(echo y)", "l1\nl2", "é€", "-n", "~", "*", `a\`, "a\tb"}
	for _, program := range startupShells() {
		out, code := throughStartup(t, program, startupFile, "/usr/bin:/bin", nil, append([]string{"/usr/bin/printf", `%s\0`}, want...))
		got := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
		if code != 0 || !slices.Equal(got, want) {
			t.Errorf("through %s: %q, exit %d, want %q", program, got, code, want)
		}
	}
}

// What it costs when this fails: a program runs under the startup file's PATH, or under none.
func TestStartupArgvSetsPathAfterTheStartupFiles(t *testing.T) {
	t.Parallel()
	const path = "/a b:/usr/bin:/bin"
	for _, program := range startupShells() {
		for _, env := range [][]string{{"PATH=/usr/bin:/bin"}, nil} {
			out, code := throughStartup(t, program, startupFile, path, env, []string{"/usr/bin/printenv", "PATH"})
			if code != 0 || out != path+"\n" {
				t.Errorf("through %s with %q: PATH %q, exit %d, want %q", program, env, out, code, path)
			}
		}
	}
}

// What it costs when this fails: the person's function is not what runs, or its exit code is lost.
func TestStartupArgvRunsAFunctionAndNoAlias(t *testing.T) {
	t.Parallel()
	for _, program := range startupShells() {
		for _, c := range []struct {
			argv []string
			out  string
			code int
		}{
			{[]string{"f", "a b"}, "function\x00a b\x00", 0},
			{[]string{"only"}, "", 127},
			{[]string{"exit", "7"}, "", 7},
			{[]string{"/bin/sh", "-c", "exit 3"}, "", 3},
		} {
			out, code := throughStartup(t, program, startupFile, "/usr/bin:/bin", nil, c.argv)
			if out != c.out || code != c.code {
				t.Errorf("%q through %s: %q, exit %d, want %q, exit %d", c.argv, program, out, code, c.out, c.code)
			}
		}
	}
}

// What it costs when this fails: the doc's sentence on "set --" is wrong.
func TestStartupArgvUnderAStartupFileThatSetsItsArguments(t *testing.T) {
	t.Parallel()
	for _, program := range startupShells() {
		// zsh replaces them. bash does by its version: macOS's 3.2 gives "given", Ubuntu's gives "replaced".
		wants := []string{"given\n", "replaced\n"}
		if filepath.Base(program) == "zsh" {
			wants = []string{"replaced\n"}
		}
		// The words stand for path, then argv.
		rc := "set -- /usr/bin:/bin /bin/echo replaced\n"
		out, code := throughStartup(t, program, rc, "/usr/bin:/bin", nil, []string{"/bin/echo", "given"})
		if code != 0 || !slices.Contains(wants, out) {
			t.Errorf("through %s: %q, exit %d, want one of %q", program, out, code, wants)
		}
	}
}
