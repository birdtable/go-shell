# shell

Quotes an argument list as one line a person can paste into a shell, and reads it back.

    go get github.com/birdtable/go-shell

- **Built on:** the standard library alone.
- **Adds:** the dialect-correct quoting the standard library leaves out, for POSIX, PowerShell, cmd, one line that cmd and PowerShell both read, and MSYS: the POSIX line for a POSIX shell on Windows (Git Bash, MSYS2), behind two assignments that stop the runtime from rewriting a word that looks like a path. The MSYS promise is for a line the shell reads, pasted or from a script, not one handed to `bash -c`.
- **The program configures:** the dialect and the argument list.

The API is on [pkg.go.dev](https://pkg.go.dev/github.com/birdtable/go-shell/shell). The [root README](../README.md) says what the module is for, and v0 means the API may change between minor versions.
