package bash_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// What it costs when this fails: a word or a command of the line is not the one Bash reads.
func TestCommandsDecodesADollarQuotedWordAsBashDoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line, want string }{
		{"the letters", `x $'\a\b\e\E\f\n\t\v\\\'\"\?'`, "x|\a\b\x1b\x1b\f\n\t\v\\'\"?"},
		{"octal", `x $'\1|\12|\123|\1234|\0123'`, "x|\x01|\n|S|S4|\n3"},
		{"octal above a byte", `x $'\501\777'`, "x|A\xff"},
		{"hex", `x $'\x4|\x41|\x413'`, "x|\x04|A|A3"},
		{"hex in braces", `x $'\x{41}|\x{141}|\x{000041}|\x{42'`, "x|A|A|A|B"},
		{"control letters", `x $'\cA\ca\cJ\cM\cm'`, "x|\x01\x01\n\r\r"},
		{"other control characters", `x $'\c[\c_\c1\c{'`, "x|\x1b\x1f\x11\x1b"},
		{"control backslash before a quote", `x $'\c\''`, "x|\x1c'"},
		{"escapes that stand for nothing", `x $'\8\z\x\xg\u\U\ug'`, `x|\8\z\x\xg\u\U\ug`},
		{"a percent sign", `x $'100%s%%'`, "x|100%s%%"},
		{"a NUL in octal", `x $'a\0b'c`, "x|ac"},
		{"a NUL above a byte", `x $'a\400b'c`, "x|ac"},
		{"a NUL in hex", `x $'a\x00b'c`, "x|ac"},
		{"a NUL in empty braces", `x $'a\x{}b'c`, "x|ac"},
		{"a NUL as control at", `x $'a\c@b'c`, "x|ac"},
		{"a NUL as control space", `x $'a\c b'c`, "x|ac"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shown(t, c.line); !slices.Equal(got, []string{c.want}) {
				t.Errorf("%q: %q, want %q", c.line, got, c.want)
			}
		})
	}
}

// What it costs when this fails: an escape that one Bash reads differently from another is taken as
// read.
func TestCommandsRefusesADollarQuotedEscapeThatVersionsOfBashDifferOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line string }{
		{"control question mark", `x $'\c?'`},
		{"control backslash twice", `x $'\c\\'`},
		{"control at the end", `x $'a\c'`},
		{"control before a byte above ASCII", `x $'\cé'`},
		{"control before the byte one", "x $'\\c\x01'"},
		{"u", `x $'\u41'`},
		{"U", `x $'\U0001F600'`},
		{"in a script", `bash -c $'x $\'\\u41\''`},
		{"as a program name", `$'\u67it' push`},
		{"in a redirect's script", `sh <<<$'\c?'`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmds, err := bash.Commands(c.line, bash.Limits{})
			if cmds != nil || !errors.Is(err, bash.ErrUnparsed) {
				t.Errorf("%q: %+v, %v, want ErrUnparsed", c.line, cmds, err)
			}
		})
	}
}

// What it costs when this fails: a command that a script holds after an escaped line end or carriage
// return is not given.
func TestCommandsReadsAScriptWhoseLineEndIsAControlEscape(t *testing.T) {
	t.Parallel()
	two := []string{"echo|a", push}
	both := []string{"echo|a\r#", push, "echo|a#"}
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"cJ to bash -c", `bash -c $'echo a\cJgit push'`, two},
		{"cJ to eval", `eval $'echo a\cJgit push'`, two},
		{"cJ two deep", "bash -c " + ansi("bash -c $'echo a\\cJgit push'"), two},
		{"cM to bash -c", `bash -c $'echo a\cM#; git push'`, both},
		{"cM to eval", `eval $'echo a\cM#; git push'`, both},
		{"cM two deep", "eval " + ansi("bash -c $'echo a\\cM#; git push'"), both},
		{"cJ to ksh93 -c", `ksh93 -c $'echo a\cJgit push'`, two},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shown(t, c.line); !slices.Equal(got, c.want) {
				t.Errorf("%q: %q, want %q", c.line, got, c.want)
			}
		})
	}
}

// What it costs when this fails: a script is read as Bash reads it where its shell may not, and a
// command after a quote is taken for text.
func TestCommandsRefusesADollarQuoteThatItsShellMayReadOtherwise(t *testing.T) {
	t.Parallel()
	const quote = `x $'\'; git push; #'`
	for _, c := range []struct{ name, line string }{
		{"sh -c", "sh -c " + ansi(quote)},
		{"dash -c", "dash -c " + ansi(quote)},
		{"busybox sh -c", "busybox sh -c " + ansi(quote)},
		{"with no backslash", "sh -c " + ansi("$'git' push")},
		{"through eval in sh", "sh -c " + ansi("eval "+ansi("$'git' push"))},
		{"a heredoc's delimiter", "sh -c " + ansi("cat <<$'E'\nE")},
		{"a heredoc that sh reads", "sh <<'E'\n$'git' push\nE"},
		{"with a carriage return", "sh -c " + ansi("$'git' push\r")},
		{"a translated string", `x $"a"`},
		{"a translated string in a script", `bash -c 'x $"a"'`},
		{"a translated string as the script", `bash -c $"git push"`},
		{"a translated string in a redirect", `x >$"a"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmds, err := bash.Commands(c.line, bash.Limits{})
			if cmds != nil || !errors.Is(err, bash.ErrUnparsed) {
				t.Errorf("%q: %+v, %v, want ErrUnparsed", c.line, cmds, err)
			}
		})
	}
}

// What it costs when this fails: a line that Bash reads as it stands is refused.
func TestCommandsDecodesADollarQuoteThatBashReads(t *testing.T) {
	t.Parallel()
	const quote = `x $'\'; git push; #'`
	decoded := []string{"x|'; git push; #"}
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"bash -c", "bash -c " + ansi(quote), decoded},
		{"rbash -c", "rbash -c " + ansi(quote), decoded},
		{"bash -c inside sh -c", "sh -c " + ansi(`bash -c "$0" 'x'; bash -c 'x'`), []string{"$0", "x"}},
		{"the argument of sh -c itself", `sh -c $'x a'`, []string{"x|a"}},
		{"a dollar before a closing quote", `sh -c 'x "a$"'`, []string{"x|a$"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shown(t, c.line); !slices.Equal(got, c.want) {
				t.Errorf("%q: %q, want %q", c.line, got, c.want)
			}
		})
	}
}

// What it costs when this fails: Bash joins a $ to what follows it across a backslash and a newline,
// and Commands reads them apart.
func TestCommandsRefusesADollarCutByALineContinuation(t *testing.T) {
	t.Parallel()
	const cut = "x $\\\n'a'"
	for _, c := range []struct{ name, line string }{
		{"the line itself", cut},
		{"in single quotes", "x '$\\\n'"},
		{"in a comment", "x # $\\\n"},
		{"a bash -c script", "bash -c " + ansi(cut)},
		{"an eval", "eval " + ansi(cut)},
		{"the string of env -S", "env -S " + ansi(cut)},
		{"with a carriage return", "x $\\\r\n'a'"},
		{"with a carriage return in a script", "bash -c " + ansi("x $\\\r\n'a'")},
		{"with two backslashes, of which backquotes take one off", "y=`echo $\\\\\n'a\\'' ; echo RAN >&2 #'`"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmds, err := bash.Commands(c.line, bash.Limits{})
			if cmds != nil || !errors.Is(err, bash.ErrUnparsed) {
				t.Errorf("%q: %+v, %v, want ErrUnparsed", c.line, cmds, err)
			}
		})
	}
	if got := shown(t, "git \\\npush"); !slices.Equal(got, []string{"git|push"}) {
		t.Errorf("a line continuation after a plain word: %q, want git|push", got)
	}
}
