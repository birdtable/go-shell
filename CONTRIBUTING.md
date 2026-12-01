# Contributing

Thanks for helping. Issues and pull requests are both welcome.

## Issues

- **A bug:** say the go-shell version, the Go version, the system and the shell, and give the
  shortest program that shows it.
- **A feature:** say what you're trying to do, not only the API you'd like. A need can often be
  met another way.
- **A security problem:** please don't open an issue. See [SECURITY.md](SECURITY.md).

## Running the tests

You need Go (the version in `go.mod`). Every other tool is pinned in `tools/<tool>.mod` and built
by `go tool` on first use, so nothing is installed on your machine.

```sh
git clone https://github.com/birdtable/go-shell && cd go-shell
go tool -modfile=tools/task.mod task hooks      # installs the git hooks
go tool -modfile=tools/task.mod task release    # every test and every check, as CI runs them
```

`go tool -modfile=tools/task.mod task` lists every task. The three tiers:

- `pre-commit` is the one to run before a commit: formatting, vet, lint, the workflows, the
  Taskfile and a scan of the staged files for secrets. It runs no tests.
- `pre-push` runs on each push and tests nothing: it is `hatch leak`, which checks what the push
  would publish (a change to `hooks/`, private names and paths, secrets) and builds and vets the
  changed packages.
- `release` runs every test and every check, the module audit and licences among them.

CI runs the tests with the race detector, `govulncheck`, lint, `task api` (which holds the exported
names to `api/`), the size ceiling, the layers, `task notice-check` (which holds `NOTICE` to the
modules of the build, so a change to `go.mod` names its module in `NOTICE` too) and the release
tier's other checks, for Linux, macOS and Windows, for every pull request (`.github/workflows/test.yml`;
`task ci` is its checks job). The tests run on each of the three; govulncheck and the checks run on
Linux with `GOOS` set for each system, and the checks on Windows too.

The checks run git, so you need it on your `PATH`. The tests that start cmd, PowerShell and the
MSYS shells run on Windows alone.

## Pull requests

- Keep a pull request to one change, and say in its description what it changes and why.
- The hook runs `task pre-push`'s check on each push once `task hooks` is set up. A pull request
  lands when CI is green on Linux, macOS and Windows.
- `task hooks` makes git run the hooks in `hooks/` as the checked-out tree has them, so check out
  someone else's pull request only in a clone where `task hooks` hasn't run, or read it on GitHub.
- A change a user would notice gets a changelog entry: `go tool -modfile=tools/changie.mod changie new`.
- A new exported name needs a doc comment and a test, and a refusal needs a test that it refuses.
- Every exported default must be safe, documented and overridable: a value only a caller can know
  comes from the caller.
- Write commit messages as a short summary line, then a blank line and the why.

By contributing, you agree that your contribution is licensed under the
[Apache License 2.0](LICENSE).
