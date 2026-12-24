package shell

import (
	"fmt"
	"strings"
)

// startupLine is the script of StartupArgv. Its first argument is the PATH, and the rest is the argv, which the
// shell runs as words it does not read again. The export gives the program a PATH where the caller's environment
// had none.
const startupLine = `export PATH="$1"; shift; "$@"`

// StartupArgv is the argument list that runs argv through the shell at program, with that shell's interactive
// startup files read first and PATH set to path after them:
//
//	program -i +m -c 'export PATH="$1"; shift; "$@"' <name> <path> <argv...>
//
// The first element is program as it was given, and <name> is bash or zsh. argv goes as the script's arguments, so
// nothing in it is read as shell text. The exit code is that of what ran.
//
// The shell is bash or zsh, by the name ProgramDialect reads in program. For fish, csh, tcsh, xonsh, nu and elvish
// the error wraps ErrNoDialect. Any other name is refused too, rbash, which cannot set PATH, sh, dash, ksh, mksh and
// busybox among them. An empty argv is refused, and so is a NUL in path or in an argument (ErrNUL). go-shell reads no
// system: which shell is the person's is the caller's to say.
//
// It is for POSIX systems alone: a bash on Windows may rewrite paths and PATH on their way.
//
// What a caller can trip on:
//
//   - An alias is not expanded in argv. A function is what runs, and a builtin such as cd or exit runs as one.
//   - The startup files are those of an interactive shell that is no login shell, such as .zshrc and .bashrc, and
//     not .bash_profile, .zprofile or .profile.
//   - Startup files run any code: they can print to stdout, ask a question, take seconds or end the shell. A caller
//     that reads stdout reads what they print too. A guard must never use this call.
//   - A startup file can change what runs, its PATH and the exit code, so what is said of them above holds only as
//     far as the file lets it. For example: a function with the program's name runs in its place; an alias or a
//     function named export or shift can stand in for the script's own; "readonly PATH" leaves the file's PATH in
//     bash and runs nothing in zsh; a file that runs "set --" or "shift" changes path and argv in zsh, and may in
//     bash too, by its version; and an EXIT trap can change the exit code.
//   - A SIGTERM to the shell may be ignored, by bash and by a zsh that runs a function, and under macOS's bash 3.2
//     one to the shell's process group does not reach the program either.
//   - With no terminal, bash may say on stderr that it has no job control.
func StartupArgv(program, path string, argv []string) ([]string, error) {
	name := programName(program)
	if name != "bash" && name != "zsh" {
		if _, err := ProgramDialect(SystemUnix, program); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("shell: StartupArgv runs bash and zsh alone, not %q", program)
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("shell: StartupArgv has no argv to run through %q", program)
	}
	if strings.ContainsRune(path, 0) {
		return nil, fmt.Errorf("shell: the path %w", ErrNUL)
	}
	for i, a := range argv {
		if strings.ContainsRune(a, 0) {
			return nil, fmt.Errorf("shell: argument %d %w", i, ErrNUL)
		}
	}
	return append([]string{program, "-i", "+m", "-c", startupLine, name, path}, argv...), nil
}
