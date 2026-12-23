package shell_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// What it costs when this fails: SystemPath's doc sends a guard to the wrong folder behind a link.
func TestDotDotAfterALinkIsReadAsSystemPathSays(t *testing.T) {
	t.Parallel()
	root := filepath.ToSlash(t.TempDir())
	for _, d := range []string{"here", "there/deep"} {
		if err := os.MkdirAll(root+"/"+d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"here", "there"} {
		if err := os.WriteFile(root+"/"+d+"/marker", []byte(d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A junction on Windows: a symbolic link needs a right an account may not have.
	windows := filepath.Separator == '\\'
	bash, want := "bash", "there"
	if windows {
		bash, want = filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe"), "here"
		out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", filepath.FromSlash(root+"/here/link"), filepath.FromSlash(root+"/there/deep")).CombinedOutput()
		if err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	} else if err := os.Symlink(root+"/there/deep", root+"/here/link"); err != nil {
		t.Fatal(err)
	}
	// Joined by hand: filepath.Join takes the ".." out itself.
	path := root + "/here/link/../marker"
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("a program that opens %s reads %q, %v, want %q", path, got, err, want)
	}
	line, err := shell.Quote(shell.POSIX, []string{root + "/here/link/.."})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ cd, want string }{{"cd ", "here"}, {"cd -P ", want}} {
		if c.cd == "cd -P " && windows {
			continue
		}
		out, err := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-c", c.cd+line+" && cat marker").CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != c.want {
			t.Errorf("bash after %s: %q, %v, want %q", c.cd+line, out, err, c.want)
		}
	}
}
