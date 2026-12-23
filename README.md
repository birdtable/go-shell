<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/mark/go-shell-banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/mark/go-shell-banner-light.svg">
    <img src="docs/mark/go-shell-banner-light.svg" width="298" alt="go-shell">
  </picture>
</p>

# go-shell

Quote commands for any shell, and see what a Bash line will really run.

[![Latest Release](https://img.shields.io/github/v/release/birdtable/go-shell)](https://github.com/birdtable/go-shell/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/birdtable/go-shell.svg)](https://pkg.go.dev/github.com/birdtable/go-shell)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

## Features

- Check what a Bash line will run before you allow it: `shell/bash` sees through `sudo`, `env`, `sh -c`, `eval`, heredocs and pipelines.
- One line that both cmd and PowerShell read the same way, for when you don't know which your user has.
- Quoting for POSIX shells, PowerShell 5.1 and 7, cmd, and Git Bash or MSYS2.
- Git Bash's paths to Windows paths and back, from text alone, with "not placed" as an answer.
- Which dialect a shell reads, from its program's name, with a shell there is no dialect for told apart from a name that is no shell known here.
- You get an error, not a broken line, when no quoting can carry an argument.
- Hidden characters are rejected, so people see everything they paste.
- `Split` reads a quoted POSIX or PowerShell line back into its arguments.

## Install

```sh
go get github.com/birdtable/go-shell
```

You need Go 1.27.4 or later.

## Quick start

Quote a command for the shell your user has:

```go
argv := []string{"git", "commit", "-m", "don't panic"}
// shell.Windows is one line for cmd and PowerShell alike.
for _, d := range []shell.Dialect{shell.POSIX, shell.PowerShell, shell.Windows} {
	line, err := shell.Quote(d, argv)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%-10s %s\n", d, line)
}

words, _ := shell.Split(shell.POSIX, `git commit -m 'don'\''t panic'`)
fmt.Printf("%q\n", words)

_, err := shell.Quote(shell.Cmd, []string{"echo", "100%"})
fmt.Println(err)
```

It prints:

```text
posix      git commit -m 'don'\''t panic'
powershell git commit -m 'don''t panic'
windows    git commit -m "don't panic"
["git" "commit" "-m" "don't panic"]
shell: argument 1 holds a character cmd expands inside any quoting
```

See what a Bash line runs:

```go
cmds, err := bash.Commands(`sudo -u ci sh -c 'go test ./... && rm -rf /tmp/x'`, bash.Limits{})
if err != nil {
	fmt.Println(err) // treat a line it can't read as unsafe
	return
}
for _, c := range cmds {
	fmt.Println(c.Words)
}
```

It prints:

```text
[go test ./...]
[rm -rf /tmp/x]
```

## Packages

| Package | What it does |
|---|---|
| [`shell`](https://pkg.go.dev/github.com/birdtable/go-shell/shell) | Quotes arguments for a shell and splits the line back. Standard library only. |
| [`shell/bash`](https://pkg.go.dev/github.com/birdtable/go-shell/shell/bash) | Says which commands a Bash line runs. Built on [`mvdan.cc/sh`](https://pkg.go.dev/mvdan.cc/sh/v3). |

`shell/bash` only reads the line. It runs nothing, so it isn't a sandbox: it can't see inside
variables, aliases or script files. If you're guarding a command, treat a shell it couldn't look
inside, like the `sh` in `curl ... | sh` or in `sh $FLAGS`, as able to run anything.

## Platforms

go-shell is tested on Linux (amd64), macOS (arm64) and Windows (amd64). It's built and vetted, but
not tested, on Linux and Windows arm64 and on macOS amd64. You choose the dialect, so you can write a
Windows line from Linux and get the same result. On Windows, keep in mind:

- The lines are for ordinary programs, not for `.cmd` or `.bat` files.
- In Windows PowerShell, `curl` and `sort` are aliases. Write `curl.exe` to get the program.
- The MSYS dialect is for lines pasted or run from a script, not passed to `bash -c`.

## Compared with

- **`os/exec`**: if your program runs the command itself, use it. You don't need a shell or quoting.
- [**`alessio/shellescape`**](https://github.com/alessio/shellescape): small and simple, if you only need POSIX shells.
- [**`kballard/go-shellquote`**](https://github.com/kballard/go-shellquote): join and split by `/bin/sh` rules, including lines people typed by hand. Our `Split` only reads lines `Quote` writes.
- [**`mvdan.cc/sh`**](https://github.com/mvdan/sh): a full shell parser, formatter and interpreter. Pick it to work with whole scripts.

## Status

go-shell is v0, so the API may still change between minor versions. Every change is listed in the
[CHANGELOG](CHANGELOG.md) and on the [releases page](https://github.com/birdtable/go-shell/releases).

## Docs

- [API reference](https://pkg.go.dev/github.com/birdtable/go-shell)
- [Contributing](CONTRIBUTING.md)
- [Reporting a security problem](SECURITY.md): please don't open a public issue.

## License

[Apache-2.0](LICENSE). See also [NOTICE](NOTICE).
