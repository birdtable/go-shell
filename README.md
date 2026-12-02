<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/mark/go-shell-banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/mark/go-shell-banner-light.svg">
    <img src="docs/mark/go-shell-banner-light.svg" width="298" alt="go-shell: a shell prompt, a dollar sign and a coral cursor, then a coral bird in flight and the name">
  </picture>
</p>

# go-shell

Quote an argument list as one line a person can paste into a shell, and read it back.

[![Latest Release](https://img.shields.io/github/v/release/birdtable/go-shell)](https://github.com/birdtable/go-shell/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/birdtable/go-shell.svg)](https://pkg.go.dev/github.com/birdtable/go-shell)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

A program that tells a person "run this" has to write a line their shell reads back as the same
arguments. go-shell writes that line for POSIX shells, PowerShell, cmd, one line that cmd and
PowerShell both read, and MSYS (Git Bash, MSYS2), and refuses what no quoting can carry.

## Install

```sh
go get github.com/birdtable/go-shell
```

go-shell needs Go 1.27 or later.

## Quick start

```go
line, err := shell.Quote(shell.POSIX, []string{"git", "commit", "-m", "fix the parser"})
if err != nil {
	return err
}
fmt.Println(line) // git commit -m 'fix the parser'

argv, err := shell.Split(shell.POSIX, line)
if err != nil {
	return err
}
fmt.Println(argv) // [git commit -m fix the parser]
```

The caller chooses the dialect. An error wraps one of the package's named errors and says which
argument it refuses.

## What's inside

- [`shell`](https://pkg.go.dev/github.com/birdtable/go-shell/shell): `Quote`, `Split`, the
  dialects, and `Shown` and `Invisible`, which say whether a text holds a character a terminal
  hides. [Its README](shell/README.md) has a short tour.
- [`shell/bash`](https://pkg.go.dev/github.com/birdtable/go-shell/shell/bash): `Commands`, the
  simple commands a Bash line runs. [Its README](shell/bash/README.md) says what it reads.

### Built on

`shell` is built on the standard library alone. `shell/bash` parses with
[`mvdan.cc/sh/v3`](https://pkg.go.dev/mvdan.cc/sh/v3).

## Systems

| System | In CI |
|---|---|
| linux/amd64 | tested (ubuntu-latest) |
| darwin/arm64 | tested (macos-latest) |
| windows/amd64 | tested (windows-latest) |
| linux/arm64 | built and vetted, not tested |
| darwin/amd64 | built and vetted, not tested |
| windows/arm64 | built and vetted, not tested |

These files are the only ones limited to some systems:

| file | builds on |
|---|---|
| `internal/bestfit/scan_windows.go` | Windows |
| `internal/bestfit/scan_other.go` | every system but Windows |
| `shell/bestfit_windows_test.go` | Windows |
| `shell/cmd_windows_test.go` | Windows |
| `shell/msys_windows_test.go` | Windows |
| `shell/powershell_windows_test.go` | Windows |
| `shell/windows_windows_test.go` | Windows |

The code files read the table Windows uses to fit a character into a code page. The test files
start cmd, PowerShell and the MSYS shells to read back the lines `Quote` writes.

## Stability

v0: the API may change between minor versions. [`api/contract.txt`](api/contract.txt) lists what a
program may rely on, one promise a line, each held by a test.

## Contributing

Bug reports, feature requests and pull requests are welcome, through the
[issue forms](https://github.com/birdtable/go-shell/issues/new/choose) and pull requests. They are
read as time allows, and no answer time is promised. [CONTRIBUTING.md](CONTRIBUTING.md) says how to
run the tests.

## Security

Please don't report a vulnerability in a public issue. [SECURITY.md](SECURITY.md) says how to
report one privately, through GitHub's private vulnerability reporting.

## License

[Apache-2.0](LICENSE). See also [NOTICE](NOTICE).
