package shell

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNoDialect is a shell go-shell writes no dialect for. Quoting for POSIX there is not safe.
var ErrNoDialect = errors.New("shell: no dialect")

// errSystem is a System that is neither of the two.
var errSystem = errors.New("shell: unknown system")

// ProgramDialect is the Dialect the program named program reads on s, from its name alone, in any case and with
// or without .exe. The name is the last part of a path: cutting the path is the caller's.
//
//   - bash, sh, zsh, dash, ash, ksh, ksh93, mksh and any busybox* are POSIX on SystemUnix and MSYS on SystemWindows.
//   - pwsh, pwsh-preview and pwsh-lts are PowerShell on both.
//   - cmd is Cmd and powershell is PowerShell on SystemWindows.
//   - fish, csh, tcsh, xonsh, nu and elvish, and on SystemWindows wsl and wslhost, which can run any shell, are
//     shells with no dialect here: 0 and an error that wraps ErrNoDialect.
//   - Any other name is no shell known here: 0 and nil. On SystemUnix that includes cmd, powershell, wsl and wslhost.
//
// A System that is neither of the two is an error. The answer is by name, and any program can take any name, so a
// guard must not rest on it alone.
func ProgramDialect(s System, program string) (Dialect, error) {
	if s != SystemWindows && s != SystemUnix {
		return 0, fmt.Errorf("%w %d", errSystem, int(s))
	}
	posixShell := POSIX
	if s == SystemWindows {
		// A shell here may sit on a runtime that rewrites a word that looks like a path, and its name does not
		// say: the MSYS line is harmless where nothing is rewritten.
		posixShell = MSYS
	}
	name := strings.TrimSuffix(strings.ToLower(program), ".exe")
	switch name {
	case "bash", "sh", "zsh", "dash", "ash", "ksh", "ksh93", "mksh":
		return posixShell, nil
	case "pwsh", "pwsh-preview", "pwsh-lts": // Linux names a preview or LTS process for the link that started it.
		return PowerShell, nil
	case "cmd", "powershell", "wsl", "wslhost":
		if s != SystemWindows {
			return 0, nil
		}
		switch name {
		case "cmd":
			return Cmd, nil
		case "powershell":
			return PowerShell, nil
		}
	case "fish", "csh", "tcsh", "xonsh", "nu", "elvish":
	default:
		if strings.HasPrefix(name, "busybox") {
			return posixShell, nil
		}
		return 0, nil
	}
	return 0, fmt.Errorf("%w for %q", ErrNoDialect, program)
}
