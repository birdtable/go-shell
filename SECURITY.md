# Security

go-shell writes lines a person pastes into a shell: the shell reads a line `Quote` writes as the
arguments that were quoted, or `Quote` refuses them. A way for an argument to become another word,
a second command or an expansion, or for a line to hold what the person reading it cannot see, is a
security problem, and we want to hear about it.

## Reporting a vulnerability

Please report it privately, through GitHub's private vulnerability reporting: open the
repository's **Security** tab and choose **Report a vulnerability**, or go straight to
<https://github.com/birdtable/go-shell/security/advisories/new>.

Please don't open a public issue or pull request for a vulnerability.

A helpful report says:

- the go-shell version (`go list -m github.com/birdtable/go-shell`), the Go version, the system,
  and the shell with its version;
- the dialect, the arguments, the line `Quote` wrote and what the shell or the program read;
- what must be true of the system or the caller for it to happen.

We'll answer in the advisory, work on a fix there with you, and credit you when it's published,
if you'd like.

## Supported versions

go-shell is at v0, and fixes go into the latest minor version only.

| Version | Supported |
|---|---|
| latest minor (v0.x) | yes |
| older | no |

## What is not a vulnerability

The package's docs say what it does not hold. These are documented, and not a vulnerability on
their own:

- a batch file started with a quoted line: `Quote` does not make a line safe for one;
- an MSYS line handed to `bash -c` by a Windows program, rather than read by the shell;
- a POSIX line pasted into a shell on Windows that starts a program reading its command line as ANSI.

If you find a way around a bound the docs say *is* held, that is one.
