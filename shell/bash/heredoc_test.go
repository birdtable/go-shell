package bash_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// What it costs when this fails: a command after the line Bash ends a here-document at is taken for its
// text.
func TestCommandsRefusesAHereDocumentThatBashMayEndSooner(t *testing.T) {
	t.Parallel()
	const cut = "cat <<E\nb\nE\\\n\ngit push\nE\n"
	for _, c := range []struct{ name, line string }{
		{"an end word in $'…'", "cat <<$'\\x45'\nx\nE\ngit push\n\\x45\n"},
		{"a backslash in a double-quoted end word", "cat <<\"E\\\"F\"\nx\nE\"F\ngit push\nE\\\"F\n"},
		{"an end word of two parts", "cat <<'E'F\nx\\\nEF\ngit push\nEF\n"},
		{"the end word cut before an empty line", cut},
		{"the end word after a backslash and a newline", "cat <<E\nb\n\\\nE\ngit push\nE\n"},
		{"an escaped backslash before the cut word", "cat <<E\na\\\\\nE\\\n\ngit push\nE\n"},
		{"a tab before the cut word", "cat <<-E\n\tb\n\tE\\\n\ngit push\nE\n"},
		{"in a bash -c script", "bash -c " + ansi(cut)},
		{"in a command substitution", "x $(cat <<E\nE\\\n\ngit push\nE\n)"},
		{"with a carriage return elsewhere", "x '\r'\n" + cut},
		{"an end word after a braced parameter", "cat <<E\n${x}E\necho '\nE\ngit push\n#'\n"},
		{"an end word after a command substitution", "cat <<E\n$(a)E\necho '\nE\ngit push\n#'\n"},
		{"a quoted newline on the opening line", "cat <<E 'a\nb'\nx\nE\ngit push\n"},
		{"a quoted newline on the opening line of an empty body", "cat <<E 'a\nE\n'\nE\ngit push\n"},
		{"a substitution with a newline on the opening line", "cat <<E $(a\n)\nx\nE\ngit push\n"},
		{"a document with no end", "cat <<E\nb\ngit push\n"},
		{"in backquotes", "x=`true <<E\nE\\\\\n\necho RAN\nE\n`"},
		{"in backquotes, with nothing to join", "x `cat <<E\nb\nE\n`"},
		{"after a comment that ends in a backslash", "true <<E # note \\\nE\necho RAN\nE\n"},
		{"after such a comment in a bash -c script", "bash -c " + ansi("true <<E # note \\\nE\necho RAN\nE\n")},
		{"an end word and ) in a substitution", "x=$(cat <<E\nE)\necho RAN\nE\n)"},
		{"a quoted end word and ) in a substitution", "x=$(cat <<'E'\nE)\necho RAN\nE\n)"},
		{"an end word and ) in a process substitution", "a <(cat <<E\nE)\necho RAN\nE\n)"},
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

// What it costs when this fails: a here-document that is read as Bash reads it is refused.
func TestCommandsReadsAHereDocumentThatEndsWhereBashEndsIt(t *testing.T) {
	t.Parallel()
	push := []string{"cat", "git|push"}
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"a bare end word", "cat <<EOF\nb\nEOF\ngit push\n", push},
		{"an escaped end word", "cat <<\\EOF\nb\nEOF\ngit push\n", push},
		{"a single-quoted end word", "cat <<'EOF'\nEOF\\\n\nEOF\ngit push\n", push},
		{"a double-quoted end word", "cat <<\"EOF\"\nb\nEOF\ngit push\n", push},
		{"a continued line", "cat <<E\na \\\nb\nE\ngit push\n", push},
		{"two backslashes join nothing", "cat <<E\nE\\\\\n\nE\ngit push\n", push},
		{"tabs", "cat <<-EOF\n\tb\n\tEOF\ngit push\n", push},
		{"two documents on one line", "cat <<A <<B\n1\nA\n2\nB\ngit push\n", push},
		{"two commands' documents on one line", "cat <<A; cat <<B\n1\nA\n2\nB\ngit push\n", []string{"cat", "cat", "git|push"}},
		{"in a function", "f() {\ncat <<EOF\nb\nEOF\n}\ngit push\n", push},
		{"in a substitution", "x=$(cat <<EOF\nb\nEOF\n)\ngit push\n", push},
		{"after time", "time : $(cat <<EOF\nb\nEOF\n)\ngit push\n", []string{"W:time :|$(cat <<EOF\nb\nEOF\n)", "cat", "git|push"}},
		{"in the words of a for loop", "for f in $(cat <<EOF\nb\nEOF\n); do git push; done\n", []string{"cat", "git|push"}},
		{"in a loop and an if", "while a; do if b; then cat <<EOF\nc\nEOF\nfi; done\n", []string{"a", "b", "cat"}},
		{"a pipe after the end word", "cat <<EOF | grep b\nb\nEOF\n", []string{"cat", "grep|b"}},
		{"a redirect after the end word", "cat <<EOF >f\nb\nEOF\ngit push\n", push},
		{"&& after the end word", "cat <<EOF && git push\nb\nEOF\n", push},
		{"quotes and expansions in the body", "cat <<EOF\n' \" ` ` it's $x ${x} $(a)\nEOF\ngit push\n", []string{"cat", "a", "git|push"}},
		{"lines that hold the end word", "cat <<EOF\nEOF2\n EOF\nEOF \ngit push\nEOF\n", []string{"cat"}},
		{"an end word with a blank after it", "cat <<E\nE \ngit push\nE\n", []string{"cat"}},
		{"an empty body", "cat <<EOF\nEOF\ngit push\n", push},
		{"no newline at the end", "cat <<EOF\nb\nEOF", []string{"cat"}},
		// Bash joins the b to the first E, which so ends nothing, and the parser does the same.
		{"a line joined to the end word", "cat <<E\nb\\\nE\ngit push\nE\n", []string{"cat"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shown(t, c.line); !slices.Equal(got, c.want) {
				t.Errorf("%q: %q, want %q", c.line, got, c.want)
			}
		})
	}
	// git's message is its document, as git commit is given it.
	const commit = "git commit -m \"$(cat <<'EOF'\nit's a (b) \"c\"\nEOF\n)\"\ngit push\n"
	got := shown(t, commit)
	if len(got) != 3 || !strings.HasPrefix(got[0], "git|commit|-m|") || got[1] != "cat" || got[2] != "git|push" {
		t.Errorf("%q: %q, want git commit, cat and git push", commit, got)
	}
}

// What it costs when this fails: the line after a comment is read as more of the command before it, and
// what Bash runs there is not seen as a command.
func TestCommandsRefusesACommentThatEndsInABackslash(t *testing.T) {
	t.Parallel()
	const comment = "true # note \\\necho RAN\n"
	for _, c := range []struct{ name, line string }{
		{"on a line of its own", comment},
		{"in a bash -c script", "bash -c " + ansi(comment)},
		{"in a substitution", "x $(a # c \\\nb\n)"},
		{"with two backslashes", "true # note \\\\\necho RAN\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
}

// What it costs when this fails: an ordinary line with a # or a backslash is refused.
func TestCommandsReadsABackslashThatEndsNoComment(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"a comment with no backslash", "true # note\necho RAN\n", []string{"true", "echo|RAN"}},
		{"a # inside a word", "echo a#b \\\nc\n", []string{"echo|a#b|c"}},
		{"a # in quotes", "echo \"# x \\\ny\"\n", []string{"echo|# x y"}},
		{"a body line of a here-document", "cat <<E\n# a \\\nb\nE\ngit push\n", []string{"cat", "git|push"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shown(t, c.line); !slices.Equal(got, c.want) {
				t.Errorf("%q: %q, want %q", c.line, got, c.want)
			}
		})
	}
}

// What it costs when this fails: a shell that drops a carriage return at a line end and keeps any other
// one runs a command that no reading gives.
func TestCommandsRefusesACarriageReturnAtALineEndAndElsewhere(t *testing.T) {
	t.Parallel()
	const both = "cat <<EOF\nEOF\r\n: \r# ; git push\nEOF\n"
	for _, c := range []struct{ name, line string }{
		{"the line itself", both},
		{"written as escapes", "bash -c " + ansi(both)},
		{"the last one deciding where a here-document ends", "sh <<git\\ push\\ \\#\r\ngit push #\r"},
		{"the last one after a quoted end word's line", "cat <<'E'\r\nx\r\nE\r"},
		{"the last one where the here-document is in a nested script", "bash -c " + ansi("cat <<E\r\nx\r\nE\r")},
		{"the last one where only the reading without them holds the here-document", "x\\\r\n#<<E\r\nE\r"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
}

// refused fails t unless Commands gives ErrUnparsed for line, and no command.
func refused(t *testing.T, line string) {
	t.Helper()
	cmds, err := bash.Commands(line, bash.Limits{})
	if cmds != nil || !errors.Is(err, bash.ErrUnparsed) {
		t.Errorf("%q: %+v, %v, want ErrUnparsed", line, cmds, err)
	}
}

// What it costs when this fails: Bash joins the lines of a body before it reads them, so it runs a command
// that the caller's guard never sees.
func TestCommandsRefusesASubstitutionOpenedOverAJoinedLineInABody(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line string }{
		{"a $( cut after the $", "cat <<E\n$\\\n(echo RAN >&2)\nE\n"},
		{"a ${ cut after the $", "cat <<E\n$\\\n{y-$(echo RAN >&2)}\nE\n"},
		{"under <<-, a tab before the (", "cat <<-E\n\t$\\\n\t(echo RAN >&2)\nE\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
}
