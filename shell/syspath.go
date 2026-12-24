package shell

import (
	"errors"
	"strings"
)

// System says whose paths SystemPath and ShellPath answer for. Its zero value is no system.
type System int

const (
	// SystemWindows is Windows, where the shell is the bash of Git for Windows.
	SystemWindows System = iota + 1
	// SystemUnix is every other system, where the shell's paths are the system's.
	SystemUnix
)

// ErrUnplaced is a path that text alone does not surely place, or a System that is neither of the two.
// A caller that guards a command treats such a path as one it does not know.
var ErrUnplaced = errors.New("shell: path not placed")

// SystemPath is the system's path for path, as the shell reads it from the folder dir. path is the word
// after the shell's own expansion (~, variables, quotes, globs). Nothing is looked up: no disk, no process.
//
// On SystemUnix there is no error: a relative path is dir + "/" + path when dir is not "", and any other
// is as it is.
//
// On SystemWindows an absolute path is /c/x, C:/x, C:\x or //host/share/x, dir is not read, and the
// answer is C:/x or //host/share/x. A relative path is that form of dir, which must be placed itself,
// with the path behind it. ".." is kept as written. Everything else is ErrUnplaced with the answer "",
// among it: a path only Git Bash's mounts place (/, /tmp, /cygdrive/c), a ".." that goes above the drive
// or the share at any step, a backslash outside a C:\ path, a colon past the drive's, a name that ends
// in a dot or a space, which Windows drops, and a character no Windows name holds: *, ?, <, >, |, " and
// the controls, NUL to 31.
//
// A Windows device name, such as nul in /c/a/nul, is placed as written. A program that opens it may get the
// device, an error or a folder of that name. A guard that cannot read the folder it was given holds the command
// and does not pass it. Two placed answers that differ may name one folder: letter case, 8.3 short names, links,
// and a ".." that is kept as written. A guard compares folders by the disk, not by this text.
//
// A ".." after a link is read two ways. On SystemUnix the system follows the link first, so link/.. is the folder
// that holds what link names. On SystemWindows a native program that opens the answer reads it from the text, so
// link/.. is the folder that holds link. Git Bash and its own programs do not always: behind a junction, its cat and
// its cd -P read C:/x/link/.. from the text, and /c/x/link/.. and a relative link/.. behind the junction. So a guard
// of a Git Bash line holds it for either folder.
//
// Without -P and set -P, the cd of bash takes link/.. from the text on both, with one exception on Linux and
// macOS: where no folder is where the text says, bash outside POSIX mode takes the word as written, behind the
// link. With either, on Linux and macOS, it follows the link. Behind a junction, Git Bash's cd to a folder that is
// not where the text says failed.
//
// The answer holds for Git for Windows as it installs: the drive prefix is a mount setting (/cygdrive in
// Cygwin), and a mount can be put over /c. A caller that needs more asks cygpath.
func SystemPath(s System, dir, path string) (string, error) {
	switch {
	case s == SystemUnix && (dir == "" || !Relative(s, path)):
		return path, nil
	case s == SystemUnix:
		return dir + "/" + path, nil
	case s != SystemWindows:
		return "", ErrUnplaced
	}
	relative := Relative(s, path)
	from := path
	if relative {
		if strings.Contains(path, `\`) {
			return "", ErrUnplaced
		}
		from = dir
	}
	drive, rest, depth, ok := place(from)
	if !ok {
		return "", ErrUnplaced
	}
	if drive != "" {
		rest = strings.ToUpper(drive) + ":/" + rest
	}
	if !relative {
		return rest, nil
	}
	if _, ok := walk(depth, path); !ok {
		return "", ErrUnplaced
	}
	return strings.TrimSuffix(rest, "/") + "/" + path, nil
}

// Relative is whether the shell on s reads path from the folder it is in: the test SystemPath makes, from the
// text alone. On SystemUnix it is a path that does not start with /. On SystemWindows it is a path that starts
// with neither / nor \ nor a drive letter and a colon; C:x is not one, and SystemPath does not place it. The
// empty path is not relative, and nothing is for a System that is neither of the two.
func Relative(s System, path string) bool {
	switch {
	case path == "":
		return false
	case s == SystemUnix:
		return !strings.HasPrefix(path, "/")
	}
	return s == SystemWindows && path[0] != '/' && path[0] != '\\' && !driveLetter(path)
}

// ShellPath is the shell's path for path, a path of the system. On SystemUnix it is path as it is. On
// SystemWindows path is absolute, C:\x or \\host\share\x with either slash, and the answer is /c/x or
// //host/share/x. A relative path, a \\?\ or \\.\ form, and what SystemPath refuses in a name or a ".."
// are ErrUnplaced with the answer "".
func ShellPath(s System, path string) (string, error) { //nolint:revive // stands beside SystemPath: the name says which way
	if s == SystemUnix {
		return path, nil
	}
	if !driveLetter(path) {
		path = strings.ReplaceAll(path, `\`, "/")
		if !strings.HasPrefix(path, "//") {
			return "", ErrUnplaced
		}
	}
	drive, rest, _, ok := place(path)
	if s != SystemWindows || !ok {
		return "", ErrUnplaced
	}
	if drive != "" {
		rest = "/" + strings.ToLower(drive) + "/" + rest
	}
	return rest, nil
}

// driveLetter says whether path starts with a letter and a colon.
func driveLetter(path string) bool { return len(path) >= 2 && letter(path[0]) && path[1] == ':' }

func letter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// place splits an absolute path, C:\x, /c/x or //host/share/x, into its drive letter and what is below
// it, with / alone; a share has no letter and rest is all of it. depth is how many folders it is below
// its drive or share.
func place(path string) (drive, rest string, depth int, ok bool) {
	below := ""
	switch {
	case driveLetter(path) && len(path) > 2 && (path[2] == '/' || path[2] == '\\'):
		drive, rest = path[:1], strings.ReplaceAll(path[3:], `\`, "/")
		below = rest
	case strings.Contains(path, `\`):
		return "", "", 0, false
	case strings.HasPrefix(path, "//"):
		host, after, _ := strings.Cut(path[2:], "/")
		share, under, _ := strings.Cut(after, "/")
		if host == "" || share == "" || !name(host) || !name(share) {
			return "", "", 0, false
		}
		rest, below = path, under
	case len(path) >= 2 && path[0] == '/' && letter(path[1]) && (len(path) == 2 || path[2] == '/'):
		drive, rest = path[1:2], path[min(3, len(path)):]
		below = rest
	default:
		return "", "", 0, false
	}
	depth, ok = walk(0, below)
	return drive, rest, depth, ok
}

// walk goes down and up the folders of rest from depth, step by step, and is where it ends. It is false
// for a ".." above the drive or the share and for a name Windows does not read as written.
func walk(depth int, rest string) (int, bool) {
	for s := range strings.SplitSeq(rest, "/") {
		switch {
		case s == "" || s == ".":
		case s == ".." && depth > 0:
			depth--
		case !name(s):
			return 0, false
		default:
			depth++
		}
	}
	return depth, true
}

// name says whether Windows reads s as the name it looks like. "." and ".." are not names.
func name(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < ' ' || strings.ContainsRune(`:*?<>|"`, r) }) < 0 &&
		!strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ")
}
