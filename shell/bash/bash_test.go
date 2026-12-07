package bash_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// push is the command most rows look for, its words joined by |.
const push = "git|push"

// read is each command Commands answers for line, its words joined by |.
func read(t *testing.T, line string, l bash.Limits) []string {
	t.Helper()
	cmds, err := bash.Commands(line, l)
	if err != nil {
		t.Fatalf("Commands(%q): %v", line, err)
	}
	var out []string
	for _, c := range cmds {
		out = append(out, strings.Join(c.Words, "|"))
	}
	return out
}

// quoted is s in POSIX single quotes.
func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// What it costs when this fails: a command inside a compound statement or a substitution runs and the
// caller's guard never sees it.
func TestCommandsReadsEveryStatement(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line string
		want []string
	}{
		{"{ git push; }", []string{push}},
		{"( git push )", []string{push}},
		{"if git push; then :; fi", []string{push, ":"}},
		{"if a; then b; elif c; then d; else e; fi", []string{"a", "b", "c", "d", "e"}},
		{"! git push", []string{push}},
		{"f() { git push; }; f", []string{push, "f"}},
		{"function f { git push; }", []string{push}},
		{"while true; do git push; break; done", []string{"true", push, "break"}},
		{"until a; do b; done", []string{"a", "b"}},
		{"for x in 1 2; do git push; done", []string{push}},
		{"case $x in a) git push ;; esac", []string{push}},
		{"a && b || c; d | e & f", []string{"a", "b", "c", "d", "e", "f"}},
		{"echo $(git push)", []string{"echo|$(git push)", push}},
		{"echo `git push`", []string{"echo|`git push`", push}},
		{`echo "$(git push)"`, []string{"echo|$(git push)", push}},
		{"diff <(a) >(b)", []string{"diff|<(a)|>(b)", "a", "b"}},
		{"X=$(git push)", []string{push}},
		{"cat <<EOF\n$(git push)\nEOF", []string{"cat", push}},
		{"[[ -n $(git push) ]]", []string{push}},
		{"coproc git push", []string{push}},
		{"time git push", []string{push}},
		{"time -p git push", []string{push}},
		{"time sudo git push", []string{push}},
		{"X=1 Y=2 git push", []string{push}},
		{"X=1", nil},
		{"", nil},
	} {
		if got := read(t, c.line, bash.Limits{}); !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.line, got, c.want)
		}
	}
}

// What it costs when this fails: a guard refuses a line that only mentions a command.
func TestCommandsTakesQuotedTextAndHeredocsAsData(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		`echo "git push"`:                 "echo|git push",
		`echo 'git push'`:                 "echo|git push",
		"cat <<EOF\ngit push\nEOF":        "cat",
		"cat <<-'END'\n\tgit push\n\tEND": "cat",
		"ls # then git push":              "ls",
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What it costs when this fails: a quoted or escaped program name passes a guard, or a word the shell
// will change is taken for the word the program gets.
func TestCommandsRemovesQuotesAndMarksExpansions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line    string
		want    []string
		literal bool
	}{
		{`g\it "pu"'sh'`, []string{"git", "push"}, true},
		{`$'git' $"push"`, []string{"git", "push"}, true},
		{`a $'b\tc'`, []string{"a", "b\tc"}, true},
		{`a "b\"c\\d\e" f\ g`, []string{"a", `b"c\d\e`, "f g"}, true},
		{`/usr/bin/git push`, []string{"/usr/bin/git", "push"}, true},
		{`[ -f x ]`, []string{"[", "-f", "x", "]"}, true},
		{`a \*.go '?' "~" \~ x~ {}`, []string{"a", "*.go", "?", "~", "~", "x~", "{}"}, true},
		{`a $b`, []string{"a", "$b"}, false},
		{`a "x${b}y"`, []string{"a", "x${b}y"}, false},
		{`a $((1+1))`, []string{"a", "$((1+1))"}, false},
		{`$cmd push`, []string{"$cmd", "push"}, false},
		{`a *.go`, []string{"a", "*.go"}, false},
		{`a b?`, []string{"a", "b?"}, false},
		{`a [bc]`, []string{"a", "[bc]"}, false},
		{`a ~/x`, []string{"a", "~/x"}, false},
		{`a x{b,c}`, []string{"a", "x{b,c}"}, false},
		{`a x{1..3}`, []string{"a", "x{1..3}"}, false},
		{`a {b,"c"}`, []string{"a", "{b,c}"}, false},
		{`a x{},b}`, []string{"a", "x{},b}"}, false},
		{`a ["b"]`, []string{"a", "[b]"}, false},
		{`a x=~/y`, []string{"a", "x=~/y"}, false},
		{`a {b} x{.}y \{c,d}`, []string{"a", "{b}", "x{.}y", "{c,d}"}, true},
		{`export A=1 B`, []string{"export", "A=1", "B"}, true},
		{`declare -x A+="b c"`, []string{"declare", "-x", "A+=b c"}, true},
		{`local A="$b"`, []string{"local", "A=$b"}, false},
		{`readonly A=(1 2)`, []string{"readonly", "A=(1 2)"}, false},
		{`env -S 'a ${B} c'`, []string{"a", "${B}", "c"}, false},
		{`sh -c "echo '$x'"`, []string{"echo", "$x"}, false},
		{`eval echo "'$x'"`, []string{"echo", "$x"}, false},
		{`trap "echo '$x'" EXIT`, []string{"echo", "$x"}, false},
		{`sh -c "sh -c \"echo '$x'\""`, []string{"echo", "$x"}, false},
		{`env sh -c "export A='$x'"`, []string{"export", "A=$x"}, false},
		{`env -S "eval 'echo \\'$x\\''"`, []string{"echo", "$x"}, false},
		{`env -S"eval 'echo \\'$x\\''"`, []string{"echo", "$x"}, false},
		{`env --split-string="eval 'echo \\'$x\\''"`, []string{"echo", "$x"}, false},
		{`env -S "sh -c \"echo '\${x}'\""`, []string{"echo", "${x}"}, false},
	} {
		cmds, err := bash.Commands(c.line, bash.Limits{})
		if err != nil || len(cmds) != 1 || !slices.Equal(cmds[0].Words, c.want) || cmds[0].Literal != c.literal {
			t.Errorf("%q: %+v, %v, want %q literal %t", c.line, cmds, err, c.want, c.literal)
		}
	}
}

// What it costs when this fails: a command behind a wrapper, or behind an option that takes a value,
// is read as another program and passes a guard.
func TestCommandsStripsWrappersAndTheirOptions(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"sudo git push",
		"sudo -E git push",
		"sudo -u root git push",
		"sudo -uroot git push",
		"sudo -Eu root git push",
		"sudo --user=root git push",
		"sudo --user root git push",
		"sudo -E -u root -- git push",
		"/usr/bin/sudo -n git push",
		"sudo -g g -h h -p p -C 3 -D d -R r -r r -t t -T 1 -U u git push",
		"sudo --group g --host h --prompt p --close-from 3 --chdir d --chroot r --role r --type t --command-timeout 1 --other-user u git push",
		"sudo --preserve-env=HOME A=1 git push",
		"doas git push",
		"doas -u root git push",
		"doas -n git push",
		"doas -a style -C /etc/doas.conf git push",
		"/usr/bin/doas -u root -- git push",
		"env git push",
		"env - git push",
		"env -i -0 -v git push",
		"env -u HOME git push",
		"env -uHOME -C /tmp git push",
		"env --unset=HOME --chdir /tmp --ignore-environment git push",
		"env A=1 a.b=2 git push",
		"env -- A=1 git push",
		"env -S 'git push'",
		"env -S'git push'",
		"env --split-string='git push'",
		"env -S '-i A=1 git' push",
		`env -S 'git\_push # a comment'`,
		`env -S '"git" '\''push'\'' \c dropped'`,
		"command git push",
		"command -p git push",
		"builtin command git push",
		"exec -cl -a name git push",
		"nohup git push",
		"/usr/bin/time -o out -f %e git push",
		"nice git push",
		"nice -n 5 git push",
		"nice -n5 --adjustment 5 git push",
		"nice -5 git push",
		"timeout 30s git push",
		"timeout -s KILL 30s git push",
		"timeout -k 5 --signal=KILL --preserve-status 30s git push",
		"timeout --foreground --verbose --kill-after 5 30s git push",
		"/usr/bin/time --append --portability --output out git push",
		"sudo env nice timeout 5 nohup git push",
		"FOO=1 /usr/bin/env git push",
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{push}) {
			t.Errorf("%q: %q", line, got)
		}
	}
	for line, want := range map[string]string{
		"sudo -E make deploy prod": "make|deploy|prod",
		"sudo -v":                  "sudo|-v",
		"env":                      "env",
		"env A=1":                  "env|A=1",
		"timeout 5":                "timeout|5",
		"sudo -u":                  "sudo|-u",
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What it costs when this fails: a command handed to a shell as a script passes a guard.
func TestCommandsReadsTheScriptOfAShellAndOfEval(t *testing.T) {
	t.Parallel()
	var lines []string
	for _, sh := range []string{"sh", "bash", "zsh", "dash", "ksh"} {
		for _, flag := range []string{"-c", "-lc", "-ic", "-ec", "-ce"} {
			lines = append(lines, sh+" "+flag+" 'git push'")
		}
	}
	lines = append(lines,
		"bash -xc 'git push'",
		"bash -o pipefail -c 'git push'",
		"bash +o posix -c 'git push'",
		"bash -eo pipefail -c 'git push'",
		"bash -c -o pipefail 'git push'",
		"bash --login -c 'git push'",
		"bash --rcfile rc -c 'git push'",
		"bash -c -- 'git push'",
		"/bin/sh -c 'git push'",
		"bash -c 'sudo -u root git push'",
		"sudo bash -c 'git push'",
		"eval git push",
		"eval -- 'git push'",
		"builtin eval 'git' 'push'",
	)
	for _, line := range lines {
		if got := read(t, line, bash.Limits{Depth: 1}); !slices.Equal(got, []string{push}) {
			t.Errorf("%q: %q", line, got)
		}
	}
	if got, want := read(t, "sh -lc 'cd x; git push'", bash.Limits{}), []string{"cd|x", push}; !slices.Equal(got, want) {
		t.Errorf("a script of two commands: %q, want %q", got, want)
	}
	// None of these hands a script over.
	for line, want := range map[string]string{
		"bash -o $x -c 'echo hi'":       "bash|-o|$x|-c|echo hi",
		"zsh --emulate -c 'echo ok'":    "zsh|--emulate|-c|echo ok",
		"bash --unknown -c 'echo ok'":   "bash|--unknown|-c|echo ok",
		"bash --rcfile $x -c 'echo hi'": "bash|--rcfile|$x|-c|echo hi",
		"bash script.sh -c":             "bash|script.sh|-c",
		"bash -c":                       "bash|-c",
		"sh -e 'git push'":              "sh|-e|git push",
		"bash +c 'git push'":            "bash|+c|git push",
		"bash -- -c":                    "bash|--|-c",
		"eval":                          "eval",
		"echo bash -c git":              "echo|bash|-c|git",
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What it costs when this fails: a command a shell reads from a heredoc or a here-string passes a
// guard, or a guard refuses text that no shell runs.
func TestCommandsReadsTheHeredocAShellRuns(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"bash <<'EOF'\ngit push\nEOF",
		"bash <<EOF\ngit push\nEOF",
		"bash <<\\EOF\ngit push\nEOF",
		"sh -s arg <<EOF\ngit push\nEOF",
		"bash -es -- -c <<EOF\ngit push\nEOF",
		"bash - <<EOF\ngit push\nEOF",
		"bash -o pipefail <<EOF\ngit push\nEOF",
		"zsh <<<'git push'",
		"sh /proc/thread-self/fd/0 <<EOF\ngit push\nEOF",
		"dash 0<<<'git push'",
		"busybox sh <<EOF\ngit push\nEOF",
		"time sudo -E bash <<EOF\ngit push\nEOF",
		"bash <<-EOF\n\tgit push\n\tEOF",
		"bash <<-'A'\n\tsh <<B\n\tgit push\n\tB\n\tA",
		"bash <<EOF\ngit \\\npush\nEOF",
		"bash < in <<EOF\ngit push\nEOF",
		"bash <<<ls <<EOF\ngit push\nEOF",
		"bash <<<'git push' <&0",
		"bash <<<'git push' >out 2<&1",
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{push}) {
			t.Errorf("%q: %q", line, got)
		}
	}
	// The body is data, or the shell reads what cannot be seen.
	for line, want := range map[string][]string{
		"echo x | bash <<<'git push'":                {"echo|x", push},
		"bash -c x <<EOF\ngit push\nEOF":             {"x"},
		"bash -sc x <<EOF\ngit push\nEOF":            {"x"},
		"bash x.sh <<EOF\ngit push\nEOF":             {"bash|x.sh"},
		"bash -- - <<EOF\ngit push\nEOF":             {"bash|--|-"},
		"sh - - <<EOF\ngit push\nEOF":                {"sh|-|-"},
		"bash /dev/stdin <<'EOF'\ngo test\nEOF":      {"go|test"},
		"sh /dev/fd/0 x <<'EOF'\ngo test\nEOF":       {"go|test"},
		"bash /proc/self/fd/0 <<'EOF'\ngo test\nEOF": {"go|test"},
		"bash -c x $EMPTY <<'EOF'\ngo test\nEOF":     {"x"},
		"bash 3<<EOF\ngit push\nEOF":                 {"bash"},
		"cat <<EOF | bash\ngit push\nEOF":            {"cat", "bash"},
		"bash <<EOF < in\ngit push\nEOF":             {"bash"},
		"bash <<<'git push' <&3":                     {"bash"},
		"bash <<<'git push' 0>out":                   {"bash"},
		"python3 <<EOF\ngit push\nEOF":               {"python3"},
		"bash <<'EOF'\necho 'git push'\nEOF":         {"echo|git push"},
		"bash <<EOF\nEOF":                            nil,
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
	// What the outer shell expands is not literal, in the quotes of the inner script too. A
	// substitution is read twice: where the outer shell runs it, and in the script.
	for _, c := range []struct {
		line string
		want []bash.Command
	}{
		{"bash <<EOF\n$(git push)\nEOF", []bash.Command{
			{Words: []string{"$(git push)"}},
			{Words: []string{"git", "push"}},
			{Words: []string{"git", "push"}, Literal: true},
		}},
		{"bash <<EOF\necho '$x'\nls\nEOF", []bash.Command{
			{Words: []string{"echo", "$x"}},
			{Words: []string{"ls"}, Literal: true},
		}},
		{`bash <<<"echo '$x'"`, []bash.Command{{Words: []string{"echo", "$x"}}}},
		{"bash $EMPTY <<'EOF'\ngo test\nEOF", []bash.Command{
			{Words: []string{"bash", "$EMPTY"}},
			{Words: []string{"go", "test"}},
		}},
		{`sh "$f" <<<'go test'`, []bash.Command{
			{Words: []string{"sh", "$f"}},
			{Words: []string{"go", "test"}},
		}},
		{"bash -s $x 'git push' <<EOF\necho ok\nEOF", []bash.Command{
			{Words: []string{"bash", "-s", "$x", "git push"}},
			{Words: []string{"echo", "ok"}},
		}},
		{"bash -o $x <<'EOF'\ngo test\nEOF", []bash.Command{
			{Words: []string{"bash", "-o", "$x"}},
			{Words: []string{"go", "test"}},
		}},
		{"bash -s -- \"$v\" <<'EOF'\ngo test\nEOF", []bash.Command{{Words: []string{"go", "test"}, Literal: true}}},
		{"bash <<EOF\necho \\$x\nEOF", []bash.Command{{Words: []string{"echo", "$x"}}}},
		{"bash <<'EOF'\necho '$x'\nEOF", []bash.Command{{Words: []string{"echo", "$x"}, Literal: true}}},
	} {
		got, err := bash.Commands(c.line, bash.Limits{})
		same := func(a, b bash.Command) bool { return a.Literal == b.Literal && slices.Equal(a.Words, b.Words) }
		if err != nil || !slices.EqualFunc(got, c.want, same) {
			t.Errorf("%q: %+v, %v, want %+v", c.line, got, err, c.want)
		}
	}
}

// What it costs when this fails: a line the package cannot read is answered as one that runs nothing.
func TestCommandsRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	nested := func(n int) string {
		line := "git push"
		for range n {
			line = "sh -c " + quoted(line)
		}
		return line
	}
	if got := read(t, nested(8), bash.Limits{}); !slices.Equal(got, []string{push}) {
		t.Errorf("eight scripts deep: %q", got)
	}
	// Each script here is read once where it stands and again inside the script that holds it.
	doubling := "git push"
	for range 8 {
		doubling = `eval "$(` + doubling + `)"`
	}
	heredocs := "git push\n"
	for i := range 9 {
		end := "E" + strconv.Itoa(i)
		heredocs = "sh <<'" + end + "'\n" + heredocs + end + "\n"
	}
	splits := "env -S" + strings.Repeat("-S", 100) + " x"
	long := strings.Repeat("a", 256<<10)
	if got := read(t, long, bash.Limits{}); len(got) != 1 {
		t.Errorf("a line of 256 KiB: %d commands", len(got))
	}
	for _, c := range []struct {
		line string
		l    bash.Limits
		why  string
	}{
		{"git push 'unterminated", bash.Limits{}, "without closing quote"},
		{`sh -c "echo 'open"`, bash.Limits{}, "without closing quote"},
		{long + "a", bash.Limits{}, "longer than 262144 bytes"},
		{"git push", bash.Limits{Bytes: 7}, "longer than 7 bytes"},
		{nested(9), bash.Limits{}, "nested more than 8 deep"},
		{heredocs, bash.Limits{}, "nested more than 8 deep"},
		{nested(2), bash.Limits{Depth: 1}, "nested more than 1 deep"},
		{"eval eval eval git push", bash.Limits{Depth: 2}, "nested more than 2 deep"},
		{doubling, bash.Limits{Bytes: len(doubling)}, "together too long"},
		{splits, bash.Limits{Bytes: len(splits)}, "together too long"},
		{"sudo -Z git push", bash.Limits{}, "sudo has no known option -Z"},
		{"sudo -EZ git push", bash.Limits{}, "sudo has no known option -Z"},
		{"sudo --nothing git push", bash.Limits{}, "sudo has no known option --nothing"},
		{"doas -Z git push", bash.Limits{}, "doas has no known option -Z"},
		{"doas --user root git push", bash.Limits{}, "doas has no known option --user"},
		{"env -Z git push", bash.Limits{}, "env has no known option -Z"},
		{"env --nothing git push", bash.Limits{}, "env has no known option --nothing"},
		{"timeout --kill 3 5 git push", bash.Limits{}, "timeout has no known option --kill"},
		{"timeout --sig KILL 5 git push", bash.Limits{}, "timeout has no known option --sig"},
		{"nice --adj 5 git push", bash.Limits{}, "nice has no known option --adj"},
		{"/usr/bin/time --out f git push", bash.Limits{}, "time has no known option --out"},
		{"env " + strings.Repeat("-S# ", 60000) + "x", bash.Limits{}, "together too long"},
		{`env -S '"git push'`, bash.Limits{}, "quote that is not closed"},
		{`env -S 'git push\'`, bash.Limits{}, "ends in a backslash"},
		{`env -S 'git\qpush'`, bash.Limits{}, `no escape \q`},
		{`env -S '"git\c"'`, bash.Limits{}, `refuses \c in double quotes`},
		{`env -S 'git $B'`, bash.Limits{}, "${NAME} alone"},
		{`env -S 'git ${B'`, bash.Limits{}, "${NAME} alone"},
		{"echo ok; sudo -Z git push", bash.Limits{}, "sudo has no known option -Z"},
	} {
		got, err := bash.Commands(c.line, c.l)
		if !errors.Is(err, bash.ErrUnparsed) || got != nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%.60q: %d commands, %v, want ErrUnparsed holding %q", c.line, len(got), err, c.why)
		}
	}
}
