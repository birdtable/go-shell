package bash_test

import (
	"errors"
	"slices"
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
	for _, c := range []struct{ name, line string }{
		{"a bare end word", "cat <<EOF\nb\nEOF\ngit push\n"},
		{"an escaped end word", "cat <<\\EOF\nb\nEOF\ngit push\n"},
		{"a single-quoted end word", "cat <<'EOF'\nEOF\\\n\nEOF\ngit push\n"},
		{"a double-quoted end word", "cat <<\"EOF\"\nb\nEOF\ngit push\n"},
		{"a continued line", "cat <<E\na \\\nb\nE\ngit push\n"},
		{"two backslashes join nothing", "cat <<E\nE\\\\\n\nE\ngit push\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shown(t, c.line); !slices.Equal(got, []string{"cat", "git|push"}) {
				t.Errorf("%q: %q, want cat and git|push", c.line, got)
			}
		})
	}
	// Bash joins the b to the first E, which so ends nothing, and the parser does the same.
	const joined = "cat <<E\nb\\\nE\ngit push\nE\n"
	if got := shown(t, joined); !slices.Equal(got, []string{"cat"}) {
		t.Errorf("%q: %q, want cat alone", joined, got)
	}
}
