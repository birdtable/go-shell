package bash_test

import (
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/go-shell/shell/bash"
)

// What it costs when this fails: Commands reads the script of a shell that ProgramDialect calls no shell.
func TestEveryShellCommandsReadsIsAShellToProgramDialect(t *testing.T) {
	t.Parallel()
	for _, run := range []string{"sh", "bash", "zsh", "dash", "ksh", "rbash", "ash", "mksh", "busybox sh"} {
		line := run + " -c 'git push'"
		cmds, err := bash.Commands(line, bash.Limits{})
		if err != nil || len(cmds) == 0 || strings.Join(cmds[len(cmds)-1].Words, "|") != push {
			t.Errorf("%q: %v, %v, want the script's %s read", line, cmds, err, push)
		}
		name, _, _ := strings.Cut(run, " ")
		for _, s := range []shell.System{shell.SystemUnix, shell.SystemWindows} {
			if d, err := shell.ProgramDialect(s, name); d == 0 && err == nil {
				t.Errorf("ProgramDialect(%d, %q) says no shell, and Commands reads its script", s, name)
			}
		}
	}
}
