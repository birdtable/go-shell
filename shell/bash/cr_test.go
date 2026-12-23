package bash_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// shown is each command of line as its entries and then its words joined by |.
func shown(t *testing.T, line string) []string {
	t.Helper()
	cmds, err := bash.Commands(line, bash.Limits{})
	if err != nil {
		t.Fatalf("Commands(%q): %v", line, err)
	}
	var out []string
	for _, c := range cmds {
		out = append(out, strings.Join(append(entries(c.Prefixes), strings.Join(c.Words, "|")), " "))
	}
	return out
}

// What it costs when this fails: a word or a command of the line is not the one Bash reads.
func TestCommandsGivesACarriageReturnAsBashHasIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"a word that holds a carriage return and #", "echo a\r#; git push", []string{"echo|a\r#", push, "echo|a#"}},
		{
			"a heredoc whose delimiter ends in a carriage return", "cat <<E\r\nx\nE\necho '\nE\r\ngit push\n#'",
			[]string{"cat", push, "echo|\nE\ngit push\n#"},
		},
		{"a backslash before CR LF", "echo x \\\r\ngit push", []string{"echo|x|\r", push, "echo|x|git|push"}},
		{"one word across a carriage return", "git\rpush", []string{"git\rpush", "gitpush"}},
		{
			"quoted and bare words", "a 'b\r\nc' \"d\r\ne\" $'f\r\ng' h\r",
			[]string{"a|b\r\nc|d\r\ne|f\r\ng|h\r", "a|b\nc|d\ne|f\ng|h"},
		},
		{"lines that end in CR LF", "git pull\r\ngit push\r\n", []string{"git|pull\r", "git|push\r", "git|pull", push}},
		{"lines that end in CR LF and a last one alone", "git pull\r\ngit push\r", []string{"git|pull\r", "git|push\r", "git|pull", push}},
		{"a command that both readings give, once for each", "git push; git push; :\r", []string{push, push, ":\r", ":"}},
		{
			"assignments and a wrapper", "A=1\r sudo -u 'r\r' B=\"2\r\" git a\r",
			[]string{"A:A=1\r W:sudo|-u|r\r A:B=2\r git|a\r", "A:A=1 W:sudo|-u|r A:B=2 git|a"},
		},
		{"a declaration", "export C=3\r D\r", []string{"export|C=3\r|D\r", "export|C=3|D"}},
		{"a quoted end word before CR LF", "cat <<'E'\r\nx\r\nE\r\ngit push\r\n", []string{"cat", "git|push\r", push}},
		{"a double-quoted end word before CR LF", "cat <<\"E\"\r\nx\r\nE\r\n", []string{"cat"}},
		{"a quoted end word before CR LF under <<-", "cat <<-'E'\r\n\tx\r\n\tE\r\n", []string{"cat"}},
		{"a quoted end word before CR LF that a shell reads", "sh <<'E'\r\nd\r\nE\r\n", []string{"d\r", "d"}},
		{"in a substitution, and a last one alone", "x=$(cat <<'E'\r\nm\r\nE\r\n)\r", []string{"cat"}},
		{"a last one alone after a here-document", "cat <<'E'\r\nx\r\nE\r\n:\r", []string{"cat", ":\r", ":"}},
		{"a last one alone, no CR LF, after a here-document", "cat <<E\nx\nE\n:\r", []string{"cat", ":\r", ":"}},
		{"a here-string a shell reads", "sh <<<'c\r'", []string{"c\r", "c"}},
		{"a heredoc a shell reads", "sh <<E\r\nd\r\nE\r\n", []string{"d\r", "d"}},
		{"the script of eval", "eval 'f\r'", []string{"f\r", "f"}},
		{"an expansion and a redirect", "echo $(e\r) >o\r", []string{"echo|$(e\r)", "e\r", "echo|$(e)", "e"}},
		{"a control byte in a line with no carriage return", "a \x01b", []string{"a|\x01b"}},
		{"a control byte beside a carriage return", "a \x01b\r", []string{"a|\x01b\r", "a|\x01b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shown(t, c.line); !slices.Equal(got, c.want) {
				t.Errorf("%q: %q, want %q", c.line, got, c.want)
			}
		})
	}
}

// What it costs when this fails: a line that a reading cannot parse is taken as read, or its error
// quotes a byte the line does not hold.
func TestCommandsRefusesALineWithACarriageReturnItCannotRead(t *testing.T) {
	t.Parallel()
	every := "\r"
	for b := range byte(' ') {
		every += string([]byte{b})
	}
	for _, c := range []struct{ name, line, why string }{
		{"an unclosed heredoc", "cat <<E\r\nx", `unclosed here-document "E\r"`},
		{"an unclosed heredoc with a quoted delimiter", "cat <<'E\r'\nx", `unclosed here-document "E\r"`},
		{"if and then on lines that end in CR LF", "if true; then\r\n:\nfi", "`fi` can only be used"},
		{"no control byte left to read it with", every, "every control byte"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmds, err := bash.Commands(c.line, bash.Limits{})
			if cmds != nil || !errors.Is(err, bash.ErrUnparsed) || !strings.Contains(err.Error(), c.why) {
				t.Errorf("%q: %+v, %v, want ErrUnparsed: %s", c.line, cmds, err, c.why)
			}
		})
	}
}

// ansi is s as one $'…' word.
func ansi(s string) string {
	return "$'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\r", `\r`, "\n", `\n`).Replace(s) + "'"
}

// What it costs when this fails: a script whose carriage return is written as an escape, so that the
// line itself holds none, is read one way only.
func TestCommandsReadsACarriageReturnAScriptHoldsAsAnEscape(t *testing.T) {
	t.Parallel()
	both := []string{"echo|a\r#", push, "echo|a#"}
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"bash -c", `bash -c $'echo a\r#; git push'`, both},
		{"eval", `eval $'echo a\r#; git push'`, both},
		{"trap", `trap $'echo a\r#; git push' EXIT`, both},
		{"env -S", `env -S 'bash -c "echo a\r#; git push"'`, []string{"W:env echo|a\r#", "W:env " + push, "W:env echo|a#"}},
		{"bash -c two deep", "bash -c " + ansi("bash -c "+ansi("echo a\r#; git push")), both},
		{"eval two deep", "eval " + ansi("eval "+ansi("echo a\r#; git push")), both},
		{"at a line's end", `bash -c $'git pull\r\ngit push\r\n'`, []string{"git|pull\r", "git|push\r", "git|pull", push}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if strings.Contains(c.line, "\r") {
				t.Fatalf("%q holds a carriage return itself", c.line)
			}
			if got := shown(t, c.line); !slices.Equal(got, c.want) {
				t.Errorf("%q: %q, want %q", c.line, got, c.want)
			}
		})
	}
}

// What it costs when this fails: a script that one of its readings cannot parse is taken as read.
func TestCommandsRefusesAnEscapedScriptEitherReadingCannotParse(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line, why string }{
		{"with the carriage returns kept", `bash -c $'cat <<E\r\nx\nE'`, `unclosed here-document "E\r"`},
		{"with them removed", `bash -c $'echo >\r'`, "must be followed by a word"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmds, err := bash.Commands(c.line, bash.Limits{})
			if cmds != nil || !errors.Is(err, bash.ErrUnparsed) || !strings.Contains(err.Error(), c.why) {
				t.Errorf("%q: %+v, %v, want ErrUnparsed: %s", c.line, cmds, err, c.why)
			}
		})
	}
}

// What it costs when this fails: scripts that are each read twice, one inside the other, take work
// that doubles with each depth and that Limits does not hold.
func TestCommandsHoldsBothReadingsOfNestedScriptsToTheLimits(t *testing.T) {
	t.Parallel()
	const depth = 5
	nested := func(first string) string {
		s := "git push #" + strings.Repeat("x", 2000)
		for range depth {
			s = first + "bash -c " + ansi(s)
		}
		return s
	}
	once := nested(":; ")
	if cmds, err := bash.Commands(once, bash.Limits{Depth: depth, Bytes: len(once)}); err != nil || len(cmds) != depth+1 {
		t.Errorf("read once at each depth: %d commands, %v, want %d", len(cmds), err, depth+1)
	}
	twice := nested(":\r; ")
	cmds, err := bash.Commands(twice, bash.Limits{Depth: depth, Bytes: len(twice)})
	if cmds != nil || !errors.Is(err, bash.ErrUnparsed) || !strings.Contains(err.Error(), "together too long") {
		t.Errorf("read twice at each depth: %d commands, %v, want the Limits to stop it", len(cmds), err)
	}
}
