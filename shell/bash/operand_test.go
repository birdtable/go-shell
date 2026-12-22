package bash_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// both fails unless line gives the commands own, joined by |, and ls, neither of them literal.
func both(t *testing.T, line, own string) {
	t.Helper()
	given(t, line, own, "ls")
}

// given is both with the script's command inner in the place of ls.
func given(t *testing.T, line, own, inner string) {
	t.Helper()
	cmds, err := bash.Commands(line, bash.Limits{})
	if err != nil {
		t.Errorf("%q: %v", line, err)
		return
	}
	var got []string
	for _, c := range cmds {
		got = append(got, strings.Join(c.Words, "|"))
		if c.Literal {
			t.Errorf("%q: %q is literal", line, c.Words)
		}
	}
	if want := []string{own, inner}; !slices.Equal(got, want) {
		t.Errorf("%q: commands %q, want %q", line, got, want)
	}
}

// What it costs when this fails: the shell's own words are missing.
func TestCommandsGivesAShellWithAnExpandedNameItsOwnWords(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ line, own string }{
		{"$x/bash -c ls", "$x/bash|-c|ls"},
		{`"$x/bash" -c ls`, "$x/bash|-c|ls"},
		{"$x/BASH -c ls", "$x/BASH|-c|ls"},
		{"$x/bash.exe -c ls", "$x/bash.exe|-c|ls"},
		{"$x:bash -c ls", "$x:bash|-c|ls"},
		{"$x/busybox sh -c ls", "$x/busybox|sh|-c|ls"},
		{`sh -c "$x/bash -c ls"`, "$x/bash|-c|ls"},
	} {
		both(t, c.line, c.own)
	}
}

// What it costs when this fails: the shell's own words are missing.
func TestCommandsGivesAShellWithAnExpandedNameAndAHeredocItsOwnWords(t *testing.T) {
	t.Parallel()
	for _, own := range []string{"$x/bash", "$x/BASH", "$x/bash.exe", "$x:bash", "$x/busybox sh", "busybox $x/sh"} {
		both(t, own+" <<EOF\nls\nEOF", strings.ReplaceAll(own, " ", "|"))
	}
	both(t, "\"$x/bash\" <<<ls", "$x/bash")
}

// What it costs when this fails: the shell's own words are missing.
func TestCommandsGivesABusyboxAppletWithAnExpandedNameItsOwnWords(t *testing.T) {
	t.Parallel()
	both(t, "busybox $x/sh -c ls", "busybox|$x/sh|-c|ls")
}

// What it costs when this fails: the shell's own words are missing.
func TestCommandsGivesEvalAndTrapWithAnExpandedNameTheirOwnWords(t *testing.T) {
	t.Parallel()
	both(t, "$x/eval ls", "$x/eval|ls")
	both(t, "$x/trap ls EXIT", "$x/trap|ls|EXIT")
	// A string of env -S that holds an expansion leaves none of its words literal, eval among them.
	for _, line := range []string{
		`env -S "eval 'echo \\'$x\\''"`,
		`env -S"eval 'echo \\'$x\\''"`,
		`env --split-string="eval 'echo \\'$x\\''"`,
	} {
		given(t, line, "eval|echo|'$x'", "echo|$x")
	}
}
