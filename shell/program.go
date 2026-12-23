package shell

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNoDialect is a shell go-shell writes no dialect for. Quoting for POSIX there is not safe.
var ErrNoDialect = errors.New("shell: no dialect")

// ErrOtherSystem is a program that leads into a shell of another system. What returns it wraps ErrNoDialect too.
var ErrOtherSystem = errors.New("shell: another system's shell")

// errSystem is a System that is neither of the two.
var errSystem = errors.New("shell: unknown system")

// ProgramDialect is the Dialect the program named program reads on s, from its name alone. program may be a path:
// the name is what follows the last /, \ or :, without the dots and spaces it ends in, which Windows drops, then
// without one .exe, in any case, and ſ is read as s, as macOS's file system reads it.
//
//   - bash, rbash, sh, zsh, dash, ash, ksh, ksh93, mksh and any busybox* are POSIX on SystemUnix and MSYS on SystemWindows.
//   - pwsh, pwsh-preview and pwsh-lts are PowerShell on both.
//   - cmd is Cmd and powershell is PowerShell on SystemWindows.
//   - fish, csh, tcsh, xonsh, nu and elvish are shells with no dialect here: 0 and an error that wraps ErrNoDialect.
//   - wsl and wslhost on SystemWindows lead into a shell of another system: 0 and an error that wraps ErrOtherSystem
//     and ErrNoDialect.
//   - Any other name is no shell known here: 0 and nil. On SystemUnix that includes cmd, powershell, wsl and wslhost.
//
// ErrOtherSystem is no list of all ways out. ssh, docker and the launcher of a WSL distribution (ubuntu.exe) are not
// known here, so a guard that finds no ErrOtherSystem knows nothing yet. The name bash can't tell: the bash.exe in
// Windows's System32 starts WSL, and is MSYS here by its name.
//
// Under WSL the System is SystemUnix and cmd, powershell and wsl still start the Windows shells, though each is no
// shell known here. The first word of busybox is an applet, so its -c is not always the -c of sh.
//
// A login shell's name with a dash before it, as a process list shows it, as -bash, is no shell known here.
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
	name := programName(program)
	switch name {
	case "bash", "rbash", "sh", "zsh", "dash", "ash", "ksh", "ksh93", "mksh":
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
		return 0, fmt.Errorf("%w for %q: %w", ErrNoDialect, program, ErrOtherSystem)
	case "fish", "csh", "tcsh", "xonsh", "nu", "elvish":
	default:
		if strings.HasPrefix(name, "busybox") {
			return posixShell, nil
		}
		return 0, nil
	}
	return 0, fmt.Errorf("%w for %q", ErrNoDialect, program)
}

// programName is the name ProgramDialect reads in program.
func programName(program string) string {
	name := strings.TrimRight(program[strings.LastIndexAny(program, `/\:`)+1:], ". ")
	// ToLower leaves ſ.
	return strings.TrimSuffix(strings.ReplaceAll(strings.ToLower(name), "ſ", "s"), ".exe")
}
