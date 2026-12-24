# shell

Quotes an argument list as one line a person can paste into a shell, and reads it back.

    go get github.com/birdtable/go-shell

- **Built on:** the standard library alone.
- **Adds:** the dialect-correct quoting the standard library leaves out, for POSIX, PowerShell, cmd, one line that cmd and PowerShell both read, and MSYS: the POSIX line for a POSIX shell on Windows (Git Bash, MSYS2), behind two assignments that stop the runtime from rewriting a word that looks like a path. The MSYS promise is for a line the shell reads, pasted or from a script, not one handed to `bash -c`.
- **Places paths:** `SystemPath` turns a path as Git Bash reads it (`/c/repo`) into Windows' (`C:/repo`), and `ShellPath` turns it back. From text alone, so a path only the shell's mounts know (`/tmp/x`) is `ErrUnplaced`, never a guess. Elsewhere a path is as it is.
- **Follows a change of folder:** `StepPath` is the folder that `cd`, `cd -P` or `git -C` comes to from the folder a line stands in, built on `SystemPath`, or `ErrUnplaced`.
- **Names a shell's dialect:** `ProgramDialect` answers from a program's name: the `Dialect`, `ErrNoDialect` for a shell there is none for (with `ErrOtherSystem` too for `wsl` and `wslhost` on Windows), or 0 for a name that is no shell known here. The name may be a path. By name alone, so a guard does not rest on it.
- **Writes a script line:** `QuoteInFile` writes an argv as one line of a batch file or an sh script.
- **Runs through a person's shell:** `StartupArgv` is the argument list that runs an argv through bash or zsh with its interactive startup files read first, so a function there is what runs: `program -i +m -c 'export PATH="$1"; shift; "$@"' <name> <path> <argv...>`. A startup file can change what runs, its PATH and the exit code. It is for POSIX systems, and no guard uses it.
- **The program configures:** the dialect and the argument list, and for a path the system and the folder it is read from.

The API is on [pkg.go.dev](https://pkg.go.dev/github.com/birdtable/go-shell/shell). The [root README](../README.md) says what the module is for, and v0 means the API may change between minor versions.
