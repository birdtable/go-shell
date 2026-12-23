package bash_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/go-shell/shell/bash"
)

// What it costs when this fails: Commands reads the script of a shell that ProgramDialect calls no
// shell, or does not read that of one ProgramDialect calls a POSIX shell.
func TestEveryShellCommandsReadsIsAShellToProgramDialect(t *testing.T) {
	t.Parallel()
	// The names ProgramDialect's doc gives as POSIX shells, with busybox under several, and those of them
	// whose script Commands does not read, each with why.
	posixNames := []string{
		"sh", "bash", "rbash", "zsh", "dash", "ash", "ksh", "ksh93", "mksh",
		"busybox", "busybox.exe", "busybox32", "busybox64u.exe",
	}
	notRead := map[string]string{}
	for _, name := range posixNames {
		run := name
		if strings.HasPrefix(name, "busybox") {
			run += " sh"
		}
		line := run + " -c 'git push'"
		cmds, err := bash.Commands(line, bash.Limits{})
		read := err == nil && len(cmds) > 0 && strings.Join(cmds[len(cmds)-1].Words, "|") == push
		if _, listed := notRead[name]; read == listed {
			t.Errorf("%q: %v, %v, want the script's %s read, or the name listed in notRead", line, cmds, err, push)
		}
		for s, want := range map[shell.System]shell.Dialect{shell.SystemUnix: shell.POSIX, shell.SystemWindows: shell.MSYS} {
			if d, err := shell.ProgramDialect(s, name); d != want || err != nil {
				t.Errorf("ProgramDialect(%d, %q) = %d, %v, want %d", s, name, d, err, want)
			}
		}
	}
	for name := range notRead {
		if !slices.Contains(posixNames, name) {
			t.Errorf("notRead lists %q, which is no name of posixNames", name)
		}
	}
}
