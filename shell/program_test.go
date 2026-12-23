package shell_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// What it costs when this fails: a line is quoted for a shell that reads it another way, or a guard takes a shell
// for a program that runs nothing.
func TestProgramDialectIsTheDialectOfAShellsName(t *testing.T) {
	t.Parallel()
	type answer struct {
		d    shell.Dialect
		none bool
	}
	var (
		notShell  = answer{}
		noDialect = answer{none: true}
		posix     = answer{d: shell.POSIX}
		msys      = answer{d: shell.MSYS}
		ps        = answer{d: shell.PowerShell}
		cmd       = answer{d: shell.Cmd}
	)
	rows := map[string]struct{ unix, windows answer }{
		"cmd":          {notShell, cmd},
		"powershell":   {notShell, ps},
		"wsl":          {notShell, noDialect},
		"wslhost":      {notShell, noDialect},
		"pwsh":         {ps, ps},
		"pwsh-preview": {ps, ps},
		"pwsh-lts":     {ps, ps},
	}
	for _, name := range []string{"bash", "rbash", "sh", "zsh", "dash", "ash", "ksh", "ksh93", "mksh", "busybox", "busybox64u"} {
		rows[name] = struct{ unix, windows answer }{posix, msys}
	}
	for _, name := range []string{"fish", "csh", "tcsh", "xonsh", "nu", "elvish"} {
		rows[name] = struct{ unix, windows answer }{noDialect, noDialect}
	}
	for _, name := range []string{
		"", ".exe", "git", "conhost", "openconsole", "bash.cmd", "bash.exe.exe", "-bash", " sh", "bash .exe", "bash/", "ssh", "fishd", "pwsh-daily", "xbusybox",
	} {
		rows[name] = struct{ unix, windows answer }{notShell, notShell}
	}
	for name, row := range rows {
		for _, program := range []string{name, name + ".exe", strings.ToUpper(name), strings.ToUpper(name) + ".EXE"} {
			for s, want := range map[shell.System]answer{shell.SystemUnix: row.unix, shell.SystemWindows: row.windows} {
				d, err := shell.ProgramDialect(s, program)
				if d != want.d || errors.Is(err, shell.ErrNoDialect) != want.none || (err != nil) != want.none {
					t.Errorf("ProgramDialect(%d, %q) = %v, %v, want %v, no dialect %t", s, program, d, err, want.d, want.none)
				}
			}
		}
	}
	// A path, and the spellings Windows and macOS take for the same file.
	for program, want := range map[string]answer{
		"bash ": msys, "bash.": msys, "bash.exe.": msys, "bash.exe ": msys, "ſh": msys, "baſh": msys,
		"/usr/bin/bash": msys, `C:\Program Files\Git\bin\bash.exe`: msys, "C:cmd.exe": cmd, "cmd.exe ": cmd,
		`C:\Windows\System32\CMD.EXE`: cmd, "/usr/local/bin/fish": noDialect,
	} {
		d, err := shell.ProgramDialect(shell.SystemWindows, program)
		if d != want.d || errors.Is(err, shell.ErrNoDialect) != want.none {
			t.Errorf("ProgramDialect(SystemWindows, %q) = %v, %v, want %v, no dialect %t", program, d, err, want.d, want.none)
		}
	}
	for _, s := range []shell.System{0, 3} {
		for _, program := range []string{"bash", "fish", "git"} {
			d, err := shell.ProgramDialect(s, program)
			if d != 0 || err == nil || errors.Is(err, shell.ErrNoDialect) {
				t.Errorf("ProgramDialect(%d, %q) = %v, %v, want an error that is not ErrNoDialect", s, program, d, err)
			}
		}
	}
}

// What it costs when this fails: a guard takes a way into another system's shell for a shell it merely writes no
// dialect for.
func TestProgramDialectTellsAnotherSystemsShell(t *testing.T) {
	t.Parallel()
	for _, program := range []string{"wsl", "wsl.exe", "WSL.EXE", "wslhost", "wslhost.exe", `C:\Windows\System32\wsl.exe`} {
		d, err := shell.ProgramDialect(shell.SystemWindows, program)
		if d != 0 || !errors.Is(err, shell.ErrOtherSystem) || !errors.Is(err, shell.ErrNoDialect) {
			t.Errorf("ProgramDialect(SystemWindows, %q) = %v, %v, want 0, ErrOtherSystem and ErrNoDialect", program, d, err)
		}
	}
	for _, program := range []string{"fish", "nu", "bash", "pwsh", "cmd", "ssh", "git"} {
		if _, err := shell.ProgramDialect(shell.SystemWindows, program); errors.Is(err, shell.ErrOtherSystem) {
			t.Errorf("ProgramDialect(SystemWindows, %q) = %v, want no ErrOtherSystem", program, err)
		}
	}
	for _, program := range []string{"wsl", "wslhost", "fish"} {
		if _, err := shell.ProgramDialect(shell.SystemUnix, program); errors.Is(err, shell.ErrOtherSystem) {
			t.Errorf("ProgramDialect(SystemUnix, %q) = %v, want no ErrOtherSystem", program, err)
		}
	}
}

// What it costs when this fails: a program asks for the paths of another system than the one it runs on.
func TestLocalSystemIsTheSystemOfTheProcess(t *testing.T) {
	t.Parallel()
	want := shell.SystemUnix
	if filepath.Separator == '\\' {
		want = shell.SystemWindows
	}
	if got := shell.LocalSystem(); got != want {
		t.Errorf("LocalSystem() = %d, want %d", got, want)
	}
}
