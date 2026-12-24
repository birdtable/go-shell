package bash_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// What it costs when this fails: a command of a script that the shell runs is not given.
func TestCommandsReadsALongOptionOfOneDash(t *testing.T) {
	t.Parallel()
	var lines []string
	for _, name := range []string{
		"debug", "debugger", "dump-po-strings", "dump-strings", "help", "login", "noediting", "noprofile", "norc",
		"posix", "pretty-print", "protected", "restricted", "rpm-requires", "verbose", "version", "wordexp",
	} {
		lines = append(lines, "bash -"+name+" -c 'git push'", "rbash -"+name+" -c 'git push'")
	}
	// For sh, behind two dashes these are read as by Bash.
	for _, name := range []string{
		"debug", "debugger", "login", "noediting", "noprofile", "norc", "posix", "protected", "restricted", "verbose",
	} {
		lines = append(lines, "sh -"+name+" -c 'git push'", "sh --"+name+" -c 'git push'")
	}
	for _, name := range []string{"rcfile", "init-file"} {
		for _, sh := range []string{"bash", "rbash"} {
			lines = append(lines, sh+" -"+name+" f -c 'git push'", sh+" -"+name+" f <<<'git push'")
		}
	}
	lines = append(lines,
		"rbash -posix -c 'git push'",
		"sh -posix -c 'git push'",
		"/bin/sh -posix -norc -c 'git push'",
		"env bash -posix -c 'git push'",
		"sudo bash -rcfile f -c 'git push'",
		"env sh -posix -c 'git push'",
		"sudo sh -posix -c 'git push'",
		"bash -posix -norc -c 'git push'",
		"bash -noprofile -rcfile f -c 'git push'",
		"bash --norc -posix -c 'git push'",
		"bash -posix --norc -c 'git push'",
		"bash -posix -eo pipefail -c 'git push'",
		// After a short option the word is letters, and its o takes errexit.
		"bash -x -posix errexit -c 'git push'",
		"sh -eo pipefail -c 'git push'",
		"sh -eoc pipefail 'git push'",
		// A lone + is a word with no letters for these.
		"bash + -c 'git push'",
		"bash -x + -c 'git push'",
		"bash + -x -c 'git push'",
		"bash -norc + -c 'git push'",
		"bash -c + 'git push'",
		"dash + -c 'git push'",
		"sh + -c 'git push'",
		"bash + <<<'git push'",
		// It ends the options of these.
		"zsh + <<<'git push'",
		"ksh + <<<'git push'",
		// O is a letter like any other in zsh.
		"zsh -O -c 'git push'",
		"zsh +O -c 'git push'",
		"zsh -xO -c 'git push'",
		"zsh -O +x -c 'git push'",
		"zsh -cO 'git push'",
		"bash -norc <<<'git push'",
		"bash -restricted <<<'git push'",
		"bash -protected <<<'git push'",
		"bash -posix <<<'git push'",
		"bash --protected -c 'git push'",
		"bash --wordexp -c 'git push'",
		"bash --rpm-requires -c 'git push'",
		"bash +c 'git push'",
		"bash +xc 'git push'",
		"bash +s a <<<'git push'",
		"bash -xec 'git push'",
		"bash -eo pipefail -c 'git push'",
		"zsh -o errexit -c 'git push'",
		"ksh -xo errexit -c 'git push'",
		"zsh -o extendedglob -c 'git push'",
		"sh -o pipefail -c 'git push'",
		"sh -b -c 'git push'",
		"sh -T -c 'git push'",
		"sh -q -c 'git push'",
		"dash -q -c 'git push'",
		"zsh --emulate sh -c 'git push'",
	)
	for _, line := range lines {
		if got := read(t, line, bash.Limits{Depth: 1}); !slices.Equal(got, []string{push}) {
			t.Errorf("%q: %q", line, got)
		}
	}
}

// What it costs when this fails: a word the shell does not run as a script is given as one.
func TestCommandsReadsAWordOfLettersAsLetters(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		// Bash runs the file errexit.
		"bash -posix errexit -c 'git push'":    "bash|-posix|errexit|-c|git push",
		"zsh + -c 'git push'":                  "zsh|+|-c|git push",
		"zsh -O extglob -c 'git push'":         "zsh|-O|extglob|-c|git push",
		"sh -posix errexit -c 'git push'":      "sh|-posix|errexit|-c|git push",
		"sh -norc deploy.sh -c 'git push'":     "sh|-norc|deploy.sh|-c|git push",
		"bash -c -norc 'git push'":             "bash|-c|-norc|git push",
		"bash -- -posix -c 'git push'":         "bash|--|-posix|-c|git push",
		"bash $x -posix -c 'git push'":         "bash|$x|-posix|-c|git push",
		"bash -rcfile $x -c 'git push'":        "bash|-rcfile|$x|-c|git push",
		"bash -rcfile $x -posix -c 'git push'": "bash|-rcfile|$x|-posix|-c|git push",
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What it costs when this fails: a word is taken as the name of an option on a guess.
func TestCommandsRefusesAnOWithLettersAfterIt(t *testing.T) {
	t.Parallel()
	var lines []string
	for _, sh := range []string{"zsh", "ksh", "ksh93", "mksh"} {
		for _, word := range []string{"-oerrexit", "-norc", "-posix", "-login", "-noprofile"} {
			lines = append(lines, sh+" "+word+" -c 'git push'")
		}
	}
	lines = append(lines, "env zsh -oerrexit -c 'git push'", "zsh +oerrexit -c 'git push'", "zsh -norc <<<'git push'")
	for _, sh := range []string{"ksh", "ksh93", "mksh"} {
		for _, words := range []string{"-T 4 -c", "-xT 1 -c", "+T 1 -c", "-cT 1", "-T4 -c"} {
			lines = append(lines, sh+" "+words+" 'git push'")
		}
	}
	lines = append(lines, "sh -oerrexit -c 'git push'", "sh +oerrexit -c 'git push'",
		// No p is on ash's list.
		"ash -posix -c 'git push'", "busybox sh -posix -c 'git push'", "dash -posix -c 'git push'")
	// A word that begins as an option does may not be the one an o or an O takes.
	lines = append(lines, "bash -x -posix -c 'git push'", "bash +posix -c 'git push'", "bash + -posix -c 'git push'",
		"bash -oerrexit -c 'git push'", "bash -$x -posix -c 'git push'", "bash -O -c 'git push'", "dash -o -c 'git push'")
	for _, words := range []string{"ksh -o", "ksh +o", "ksh93 -o", "mksh -o"} {
		lines = append(lines, words+" -c 'git push'")
	}
	for _, line := range lines {
		cmds, err := bash.Commands(line, bash.Limits{})
		if !errors.Is(err, bash.ErrUnparsed) || len(cmds) > 0 || !strings.Contains(err.Error(), "options") {
			t.Errorf("%q: %v, %v", line, cmds, err)
		}
	}
}

// What it costs when this fails: a shell runs a file, or reads its input, and only one of the two is given.
func TestCommandsGivesBothWhereAPlusSMayNotReadTheInput(t *testing.T) {
	t.Parallel()
	for _, sh := range []string{"dash", "zsh", "ksh", "sh"} {
		line := sh + " +s a <<<'git push'"
		want := []string{sh + "|+s|a", push}
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
		if cmds, err := bash.Commands(line, bash.Limits{}); err != nil || len(cmds) != 2 || cmds[1].Literal {
			t.Errorf("%q: %+v, %v, want a second command that is not literal", line, cmds, err)
		}
	}
	line := "bash +s a <<<'git push'"
	if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{push}) {
		t.Errorf("%q: %q", line, got)
	}
}

// What it costs when this fails: an o takes a name that makes the shell read its input, or not read it, and
// what it runs is missed.
func TestCommandsRefusesANameThatIsNotOnTheShellsList(t *testing.T) {
	t.Parallel()
	var lines []string
	for _, words := range []string{
		"dash -o stdin", "zsh -o stdin", "zsh -o shinstdin", "zsh -o SH_IN_STDIN", "zsh +o noshinstdin",
		"dash -s +o stdin", "zsh -s +o shinstdin", "zsh -s +o stdin", "zsh -s -o noshinstdin",
	} {
		lines = append(lines, words+" file <<<'git push'")
	}
	for _, words := range []string{
		"sh -o unknown", "dash +o unknown", "ksh -xo unknown", "ksh93 -o unknown", "mksh -o unknown",
		"ash -o unknown", "busybox sh -o unknown", "sh -o extendedglob", "sh -Oo extglob unknown", "ksh -o ''",
	} {
		lines = append(lines, words+" -c 'git push'")
	}
	for _, line := range lines {
		cmds, err := bash.Commands(line, bash.Limits{})
		if !errors.Is(err, bash.ErrUnparsed) || len(cmds) > 0 || !strings.Contains(err.Error(), "list") {
			t.Errorf("%q: %v, %v", line, cmds, err)
		}
	}
}

// What it costs when this fails: a line is refused for the spelling of a word that the shell expands.
func TestCommandsGivesItsOwnWordsForAnOptionThatIsNotLiteral(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"zsh -o$x -c 'git push'":    "zsh|-o$x|-c|git push",
		"ksh -o$x -c 'git push'":    "ksh|-o$x|-c|git push",
		"dash -o$x -c 'git push'":   "dash|-o$x|-c|git push",
		"dash -o -$x -c 'git push'": "dash|-o|-$x|-c|git push",
		"dash -o $x -c 'git push'":  "dash|-o|$x|-c|git push",
	} {
		if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What it costs when this fails: a shell runs a file and then a script, and only the script is given.
func TestCommandsGivesBothWhereAnInteractiveBashRunsAnRcfile(t *testing.T) {
	t.Parallel()
	for line, shell := range map[string]string{
		"bash --rcfile f -ic 'git push'":      "bash|--rcfile|f|-ic|git push",
		"bash -rcfile f -i -c 'git push'":     "bash|-rcfile|f|-i|-c|git push",
		"bash --init-file f -i <<<'git push'": "bash|--init-file|f|-i",
		"rbash -init-file f -ic 'git push'":   "rbash|-init-file|f|-ic|git push",
	} {
		if got, want := read(t, line, bash.Limits{}), []string{shell, push}; !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What it costs when this fails: for sh, the script it runs behind the option is missed.
func TestCommandsRefusesTheseLongOptionsForSh(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"dump-po-strings", "dump-strings", "help", "init-file", "pretty-print", "rcfile", "rpm-requires", "version",
		"wordexp",
	} {
		for _, dashes := range []string{"-", "--"} {
			for _, line := range []string{
				"sh " + dashes + name + " -c 'git push'",
				"sh " + dashes + name + " f -ic 'git push'",
				"sh " + dashes + name + " f -c 'git push'",
			} {
				cmds, err := bash.Commands(line, bash.Limits{})
				if !errors.Is(err, bash.ErrUnparsed) || len(cmds) > 0 || !strings.Contains(err.Error(), "list") {
					t.Errorf("%q: %v, %v", line, cmds, err)
				}
			}
		}
	}
}

// What it costs when this fails: a form that is written every day is refused.
func TestCommandsReadsTheEverydayOptionsOfAShell(t *testing.T) {
	t.Parallel()
	for _, sh := range []string{"bash", "sh", "dash", "zsh", "ksh"} {
		for _, words := range []string{"-c", "-lc", "-ec", "-euo pipefail -c", "-ic", "--login -c"} {
			line := sh + " " + words + " 'git push'"
			if got := read(t, line, bash.Limits{}); !slices.Equal(got, []string{push}) {
				t.Errorf("%q: %q", line, got)
			}
		}
		line := sh + " -x file"
		if got, want := read(t, line, bash.Limits{}), []string{sh + "|-x|file"}; !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What it costs when this fails: an option that may take the next word is read as one that takes none, and
// the script is missed.
func TestCommandsRefusesAnOptionThatIsNotOnTheShellsList(t *testing.T) {
	t.Parallel()
	for _, words := range []string{
		"bash -q", "rbash -q", "dash -h", "ash -p", "busybox sh -p", "zsh -j", "ksh -T 4", "ksh93 -q",
		"mksh -T -", "dash -O extglob", "bash --unknown", "zsh --no-rcs", "bash -ec -q",
		"zsh -b", "zsh -eb", "zsh +b", "ksh +c", "ksh93 +xc", "mksh +c", "ksh -R f", "bash -e-", "zsh -c-", "dash -p",
		"sh +c", "ash +c", "busybox sh +c", "ash -V", "busybox sh -V",
		// A long option that takes a word, under a shell that does not have it.
		"ash --rcfile", "ash --init-file", "ash --emulate", "busybox sh --rcfile", "busybox sh --init-file",
		"busybox sh --emulate", "dash --rcfile", "zsh --init-file", "ksh --rcfile", "sh --emulate", "bash --emulate",
	} {
		line := words + " -c 'git push'"
		cmds, err := bash.Commands(line, bash.Limits{})
		if !errors.Is(err, bash.ErrUnparsed) || len(cmds) > 0 || !strings.Contains(err.Error(), "list") {
			t.Errorf("%q: %v, %v", line, cmds, err)
		}
	}
}
