package shell_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// no is the want of a row that is not placed. No path holds a NUL once placed.
const no = "\x00"

func answers(t *testing.T, call, got string, err error, want string) {
	t.Helper()
	if want == no {
		if !errors.Is(err, shell.ErrUnplaced) || got != "" {
			t.Errorf("%s = %q, %v, want not placed", call, got, err)
		}
		return
	}
	if err != nil || got != want {
		t.Errorf("%s = %q, %v, want %q", call, got, err, want)
	}
}

// What it costs when this fails: a guard looks at another folder than the one a command acts in.
func TestSystemPathPlacesWhatTextPlaces(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ dir, path, want string }{
		{"", "/c/repo", "C:/repo"},
		{"", "/c", "C:/"},
		{"", "/c/", "C:/"},
		{"", "/C/x", "C:/x"},
		{"", "//host/share", "//host/share"},
		{"", "//host/share/d", "//host/share/d"},
		{"", "C:/x", "C:/x"},
		{"", `c:\x`, "C:/x"},
		{"", "/c/a/../b", "C:/a/../b"},
		{"/nowhere", "/c/x", "C:/x"},
		{`C:\a\b`, "..", "C:/a/b/.."},
		{"/c/a", "sub/./d", "C:/a/sub/./d"},
		{"/c", "x", "C:/x"},
		{"//host/share", "d", "//host/share/d"},
		{"C:/a", "../b", "C:/a/../b"},
	} {
		got, err := shell.SystemPath(shell.SystemWindows, c.dir, c.path)
		answers(t, "SystemPath from "+c.dir+" of "+c.path, got, err, c.want)
	}
}

// What it costs when this fails: a guard passes a folder it only guessed.
func TestSystemPathRefusesWhatTextDoesNotPlace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ dir, path string }{
		{"", "//host"}, {"", "///c/x"}, {"", "//../share/x"}, {"", "//host/../x"}, {"", "//?/C:/x"}, {"", "//./pipe/x"},
		{"", "/cygdrive/c/x"}, {"", "/tmp/x"}, {"", "/usr/bin"}, {"", "/"}, {"/c", ""},
		{"", "sub"}, {"/tmp", "sub"}, {"sub", "d"}, {"/c", "C:x"}, {"/c", "a:b"}, {"", "/c/a:b"},
		{"", `/c/a\b`}, {"/c", `a\b`}, {"", `\x`}, {"", `\\?\C:\x`}, {"", `\\.\C:`}, {"", `\\host\share`},
		{"", "/c/../tmp/x"}, {"", "C:/../b"}, {"", "/c/../c/repo"}, {"C:/a", "../../d/b"},
		{"C:/a", "../../../tmp/x"}, {"C:/a", "../../../d/repo"}, {"/c/..", "x"}, {"", "//host/share/.."},
		{"", "C:/repo."}, {"", "C:/a/.. /b"}, {"", "/c/a /b"}, {"/c", "..."}, {"/c/a.", "x"},
		{"", "/c/a\x00"}, {"/c", "a\x00"}, {"/c\x00", "a"},
		{"/c", "*.go"}, {"", "/c/a?"}, {"", "C:/<a"}, {"", `C:\a>`}, {"", "//host/share/a|b"}, {"/c", `a"b`},
		{"", "/c/a\x01"}, {"/c", "a\x1f"}, {"/c/a\n", "x"}, {"", "//ho*st/share"},
		{"/c", "é:/x"}, {"", "é:/x"}, {"", "/é/x"},
	} {
		got, err := shell.SystemPath(shell.SystemWindows, c.dir, c.path)
		answers(t, "SystemPath from "+c.dir+" of "+c.path, got, err, no)
	}
	for _, s := range []shell.System{0, 3} {
		got, err := shell.SystemPath(s, "/c", "x")
		answers(t, "SystemPath of no system", got, err, no)
		got, err = shell.ShellPath(s, `C:\x`)
		answers(t, "ShellPath of no system", got, err, no)
	}
}

// What it costs when this fails: a later cd makes a folder that was not known look known.
func TestSystemPathStaysUnplacedOverSteps(t *testing.T) {
	t.Parallel()
	dir := `C:\s`
	for _, c := range []struct{ path, want string }{
		{"/tmp/x", no}, {"sub", no}, {"..", no}, {"/c/repo", "C:/repo"}, {"sub", "C:/repo/sub"},
		{"../../../x", no}, {"sub", no},
	} {
		got, err := shell.SystemPath(shell.SystemWindows, dir, c.path)
		answers(t, "cd "+c.path, got, err, c.want)
		dir = got
	}
}

// What it costs when this fails: a line written for Git Bash names another folder than the program's.
func TestShellPathPlacesAnAbsolutePath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ path, want string }{
		{`C:\Users\x`, "/c/Users/x"},
		{"c:/x", "/c/x"},
		{`C:\`, "/c/"},
		{`\\host\share\d`, "//host/share/d"},
		{"//host/share", "//host/share"},
		{`C:\a\..\b`, "/c/a/../b"},
		{"", no}, {"x", no}, {`a\b`, no}, {"C:x", no}, {"C:", no}, {`\x`, no}, {"/c/x", no}, {`\\host`, no},
		{`\\?\C:\x`, no}, {`\\.\pipe\x`, no}, {`\\\host\share`, no}, {`C:\..\x`, no}, {`C:\a.`, no},
		{`C:\a:b`, no}, {"C:\\a\x00", no},
	} {
		got, err := shell.ShellPath(shell.SystemWindows, c.path)
		answers(t, "ShellPath of "+c.path, got, err, c.want)
	}
}

// What it costs when this fails: a path is changed, or refused, on a system whose shell has its paths.
func TestSystemAndShellPathLeaveAUnixPathAsItIs(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"/c/repo", "//host", "/tmp/x", "/", "", "C:x", `C:\x`, "/c/../..", `\\?\x`, "a\x00"} {
		got, err := shell.SystemPath(shell.SystemUnix, "", p)
		answers(t, "SystemPath of "+p, got, err, p)
		got, err = shell.ShellPath(shell.SystemUnix, p)
		answers(t, "ShellPath of "+p, got, err, p)
	}
	for _, c := range []struct{ path, want string }{{"sub", "/a/sub"}, {"../..", "/a/../.."}, {"/b", "/b"}, {"", ""}} {
		got, err := shell.SystemPath(shell.SystemUnix, "/a", c.path)
		answers(t, "SystemPath from /a of "+c.path, got, err, c.want)
	}
}

// climbs says whether a placed path goes above its drive or share at any step.
func climbs(placed string) bool {
	rest := placed
	if after, ok := strings.CutPrefix(placed, "//"); ok {
		parts := strings.SplitN(after, "/", 3)
		rest = ""
		if len(parts) == 3 {
			rest = parts[2]
		}
	} else if len(placed) >= 3 {
		rest = placed[3:]
	}
	depth := 0
	for s := range strings.SplitSeq(rest, "/") {
		switch s {
		case "", ".":
		case "..":
			depth--
		default:
			depth++
		}
		if depth < 0 {
			return true
		}
	}
	return false
}

// What it costs when this fails: an input no row thought of is placed outside its drive or share, or
// brings a folder that was not known back.
func FuzzSystemPath(f *testing.F) {
	f.Add("/c/a", "../b", "..")
	f.Add("", "//host/share/x", "../..")
	f.Add(`C:\a`, "/tmp/x", "sub")
	f.Fuzz(func(t *testing.T, dir, first, second string) {
		for _, path := range []string{first, second} {
			got, err := shell.SystemPath(shell.SystemWindows, dir, path)
			if err != nil {
				if got != "" {
					t.Fatalf("from %q of %q: %q with %v", dir, path, got, err)
				}
			} else {
				if climbs(got) {
					t.Fatalf("from %q of %q: %q is above its drive or share", dir, path, got)
				}
				if dir == "" && !strings.HasPrefix(path, "/") && !strings.Contains(path, ":") {
					t.Fatalf("a relative %q from no folder is placed: %q", path, got)
				}
				back, err := shell.ShellPath(shell.SystemWindows, got)
				if err != nil {
					t.Fatalf("%q is placed and has no shell path: %v", got, err)
				}
				again, err := shell.SystemPath(shell.SystemWindows, "", back)
				if err != nil || again != got {
					t.Fatalf("%q there and back is %q, %v", got, again, err)
				}
			}
			dir = got
		}
	})
}

// What it costs when this fails: a guard joins an absolute path to a folder, or reads a relative one as absolute.
func TestRelativeIsWhetherThePathIsReadFromTheFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		path          string
		unix, windows bool
	}{
		{"", false, false},
		{"x", true, true}, {"sub/d", true, true}, {".", true, true}, {"..", true, true}, {`a\b`, true, true},
		{"/", false, false}, {"/c/x", false, false}, {"//host/share", false, false},
		{`\x`, true, false}, {`\\host\share`, true, false},
		{`C:\x`, true, false}, {"C:/x", true, false}, {"c:x", true, false}, {"C:", true, false},
		{"é:/x", true, true}, {"1:x", true, true},
	} {
		if got := shell.Relative(shell.SystemUnix, c.path); got != c.unix {
			t.Errorf("Relative on SystemUnix of %q = %t", c.path, got)
		}
		if got := shell.Relative(shell.SystemWindows, c.path); got != c.windows {
			t.Errorf("Relative on SystemWindows of %q = %t", c.path, got)
		}
		for _, s := range []shell.System{0, 3} {
			if shell.Relative(s, c.path) {
				t.Errorf("Relative of no system of %q", c.path)
			}
		}
	}
}
