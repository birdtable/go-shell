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
	for _, d := range []string{"here", "there/deep", "there/only"} {
		if err := os.MkdirAll(root+"/"+d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for file, text := range map[string]string{"here/marker": "here", "there/marker": "there", "there/only/marker": "only"} {
		if err := os.WriteFile(root+"/"+file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A junction on Windows: a symbolic link needs a right an account may not have.
	windows := filepath.Separator == '\\'
	// native is what a program reads that opens the path, and drive what Git Bash's cat reads for C:/...
	bash, native, drive, physical, asWritten := "bash", "there", "there", "there", "only"
	if windows {
		bash = filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
		native, drive, physical, asWritten = "here", "here", "here", "none"
		out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", filepath.FromSlash(root+"/here/link"), filepath.FromSlash(root+"/there/deep")).CombinedOutput()
		if err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	} else if err := os.Symlink(root+"/there/deep", root+"/here/link"); err != nil {
		t.Fatal(err)
	}
	// Joined by hand: filepath.Join takes the ".." out itself.
	path := root + "/here/link/../marker"
	if got, err := os.ReadFile(path); err != nil || string(got) != native {
		t.Errorf("a program that opens %s reads %q, %v, want %q", path, got, err, native)
	}
	quoted := func(word string) string {
		line, err := shell.Quote(shell.POSIX, []string{word})
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	rows := []struct{ line, want string }{
		{"cd " + quoted(root+"/here/link/..") + " && cat marker", "here"},
		{"cd -P " + quoted(root+"/here/link/..") + " && cat marker", physical},
		{"cd " + quoted(root+"/here") + " && cd -P link/.. && cat marker", "there"},
		{"cat " + quoted(path), drive},
		{"cd " + quoted(root+"/here") + " && cat link/../marker", "there"},
		// No folder is where the text says: bash takes the word as written, and Git Bash's fails.
		{"cd " + quoted(root+"/here/link/../only") + " 2>/dev/null && cat marker || echo none", asWritten},
	}
	if windows {
		// The same paths as Git Bash writes them itself, /c/...
		own := func(p string) string { return quoted("/" + strings.ToLower(p[:1]) + p[2:]) }
		rows = append(rows,
			struct{ line, want string }{"cat " + own(path), "there"},
			struct{ line, want string }{"cd -P " + own(root+"/here/link/..") + " && cat marker", "there"})
	}
	for _, c := range rows {
		out, err := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-c", c.line).CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != c.want {
			t.Errorf("bash %s: %q, %v, want %q", c.line, out, err, c.want)
		}
	}
}
