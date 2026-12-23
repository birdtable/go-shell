package bash_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// What it costs when this fails: Git for Windows' Bash no longer reads a carriage return as the doc
// of Commands says, or Commands does not give what it runs.
func TestCommandsGivesWhatGitBashRunsAroundACarriageReturn(t *testing.T) {
	t.Parallel()
	bashExe := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
	// git stands in for the program: it prints each word it is given.
	const stand = "git() { printf '[%s]' git \"$@\"; }\n"
	for _, c := range []struct{ name, line, prints, gives string }{
		{"a carriage return in a word", "git pu\rsh", "[git][push]", push},
		{"a carriage return in single quotes", "git 'a\rb'", "[git][ab]", "git|ab"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out, err := exec.CommandContext(t.Context(), bashExe, "-c", stand+c.line).CombinedOutput()
			if err != nil || string(out) != c.prints {
				t.Errorf("Git Bash on %q: %q, %v, want %q", c.line, out, err, c.prints)
			}
			if got := shown(t, c.line); !slices.Contains(got, c.gives) {
				t.Errorf("%q: %q, want %q among them", c.line, got, c.gives)
			}
		})
	}
}
