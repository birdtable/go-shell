package bash_test

import (
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// held is how a guard with the rules "git push *" and "make deploy *" answers line: it holds a line
// that runs one of them, and a line it cannot read that spells one. Matching is the guard's own: it
// takes the program git by its base name and drops git's options before the subcommand.
func held(line string) bool {
	rules := [][]string{{"git", "push"}, {"make", "deploy"}}
	cmds, err := bash.Commands(line, bash.Limits{})
	for _, r := range rules {
		if err != nil && strings.Contains(line, strings.Join(r, " ")) {
			return true
		}
		for _, c := range cmds {
			w := c.Words
			if path.Base(w[0]) == "git" {
				w = append([]string{"git"}, subcommand(w[1:])...)
			}
			if len(w) >= len(r) && slices.Equal(w[:len(r)], r) {
				return true
			}
		}
	}
	return false
}

// subcommand is git's arguments from its subcommand on.
func subcommand(args []string) []string {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if (args[0] == "-C" || args[0] == "-c") && len(args) > 1 {
			args = args[1:]
		}
		args = args[1:]
	}
	return args
}

// What it costs when this fails: either a push goes out through `cd x && git push`, or every line
// that only mentions a push is refused.
func TestAGuardHoldsAPushAndLetsAMentionThrough(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"git push origin ticket-7",
		"git push",
		"cd ../shop && git push -u origin HEAD",
		"npm test; git push",
		"FOO=1 git -C ../shop push",
		"env -i git push --force",
		"sudo -E make deploy prod",
		`bash -c "git push origin main"`,
		`sh -lc 'cd x; git push'`,
		"echo $(git push)",
		"echo `git push`",
		`echo "$(git push)"`,
		"eval git push",
		"trap 'git push' EXIT",
		"trap -- 'make deploy prod' INT TERM",
		"trap -- '-x; git push' EXIT",
		"trap '-x; git push' EXIT",
		`rbash -c 'git push'`,
		`mksh -c 'git push'`,
		`ash -c 'git push'`,
		`busybox sh -c 'git push'`,
		"/usr/bin/git push",
		"git push 2>&1 | tee log",
		"true &&\n  git push",
		"git push 'unterminated",
		"bash <<'EOF'\ngit push\nEOF",
		"sh -s prod <<EOF\nmake deploy prod\nEOF",
		"zsh <<<'git push'",
	} {
		if !held(line) {
			t.Errorf("%q went through", line)
		}
	}
	for _, line := range []string{
		`gh issue comment 7 --body "pushed with git push at 3f2a9c1"`,
		`gh issue comment 7 --body 'make deploy prod is next'`,
		"ls # then git push",
		"git commit -m 'git push later'",
		"cat <<EOF > note.md\ngit push origin main\nEOF\nls",
		"cat <<-'END'\n\tmake deploy prod\n\tEND",
		"git status",
		"git pushx",
		"trap -p",
		"trap - EXIT",
		"trap -- - EXIT",
		"trap -x 'git push' EXIT",
		"busybox ls",
		"echo git push",
		"bash release.sh <<EOF\ngit push\nEOF",
		"grep -r 'git push' docs",
		"printf '%s' \"\\\"git push\\\"\"",
	} {
		if held(line) {
			t.Errorf("%q was held", line)
		}
	}
}
