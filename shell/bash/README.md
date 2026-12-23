# shell/bash

Says which simple commands a Bash line runs, each as its words.

    go get github.com/birdtable/go-shell

```go
cmds, err := bash.Commands(`if true; then sudo -u root git push; fi`, bash.Limits{})
// cmds[0].Words is [true], cmds[1].Words is [git push]
```

- **Built on:** [`mvdan.cc/sh/v3`](https://pkg.go.dev/mvdan.cc/sh/v3), its parser and its quote removal.
- **Adds:** a walk over every statement and substitution, wrappers such as `sudo`, `env` and `timeout` taken off with their options, and the scripts of `eval`, `trap`, and `sh -c` (`bash`, `zsh`, `dash`, `ksh`, `ksh93`, `rbash`, `ash`, `mksh` and `busybox sh`) read in turn, as is the heredoc or here-string that a shell reads as its script (`bash <<EOF`, `sh -s <<<'...'`, `bash /dev/stdin <<EOF`, where `/dev/fd/0`, `/proc/self/fd/0` and `/proc/thread-self/fd/0` stand for it too; behind an operand that is not literal, as in `bash $f <<EOF`, it is read too, its commands not literal). Any other shell is one command with its own words.
- **Knows a program by its name:** a wrapper, a shell and a busybox applet with either separator, `.exe` and any case, so `C:\...\env.exe` and `ENV` are `env`. `eval`, `trap`, `exec` and `builtin` are the shell's own, and known only as written.
- **Keeps:** what it takes off, as each command's `Prefixes`: the assignments and wrappers that stood before it and around the script it is in.
- **The program configures:** how deep and how long a line may be. The defaults are 8 scripts and 256 KiB.

It reads syntax and runs nothing, so it is no sandbox. It cannot see what a variable, an alias, a
function from another file or a script file holds, what another program does with its arguments
(`xargs`, `find -exec`, `ssh`), or what a shell reads from a pipe, a file or a redirect on a group
around it, so treat a bare shell as one that may run anything, and so a shell with an operand or an
option word that is not literal or a long option it does not know. A command whose
words the shell would change has `Literal` false. A caller that guards a command treats
`ErrUnparsed` as a line that may run it.

A carriage return is part of its word, as Bash on Linux and macOS has it. Git for Windows' Bash
drops it, so a line that holds one gives the commands of both readings: do not count them.

The API is on [pkg.go.dev](https://pkg.go.dev/github.com/birdtable/go-shell/shell/bash). The [root README](../../README.md) says what the module is for, and v0 means the API may change between minor versions.
