package bash_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// entries is each of prefixes as its kind, A or W, then ? when it is not literal, then its words
// joined by |.
func entries(prefixes []bash.Prefix) []string {
	var out []string
	for _, p := range prefixes {
		kind := "none"
		switch p.Kind {
		case bash.Assignment:
			kind = "A"
		case bash.Wrapper:
			kind = "W"
		}
		if !p.Literal {
			kind += "?"
		}
		out = append(out, kind+":"+strings.Join(p.Words, "|"))
	}
	return out
}

// What it costs when this fails: a guard does not see that a command acts on another repo or folder,
// and passes it.
func TestCommandsGivesTheAssignmentsAndWrappers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line, words string
		want        []string
	}{
		{"GIT_DIR=../x/.git git push", push, []string{"A:GIT_DIR=../x/.git"}},
		{"GIT_WORK_TREE=../x git push", push, []string{"A:GIT_WORK_TREE=../x"}},
		{"env -C ../x git push", push, []string{"W:env|-C|../x"}},
		{"A=1 B+='2 3' git push", push, []string{"A:A=1", "A:B+=2 3"}},
		{"git push", push, nil},
		{"env A=b git push", push, []string{"W:env", "A:A=b"}},
		{"sudo -u root A=b git push", push, []string{"W:sudo|-u|root", "A:A=b"}},
		{"A=1 nohup nice -n 1 timeout 5 git push", push, []string{"A:A=1", "W:nohup", "W:nice|-n|1", "W:timeout|5"}},
		{"time -p A=1 env git push", push, []string{"W:time|-p", "A:A=1", "W:env"}},
		{"env -S 'A=b git push'", push, []string{"W:env", "A:A=b"}},
		{"env -S '-C /x git push'", push, []string{"W:env|-C|/x"}},
		{"env -C /x -S 'git push'", push, []string{"W:env|-C|/x"}},
		{"env -iS 'git push'", push, []string{"W:env|-i"}},
		{"GIT_DIR=x bash -c 'git push'", push, []string{"A:GIT_DIR=x"}},
		{"env GIT_DIR=x bash -c 'git push'", push, []string{"W:env", "A:GIT_DIR=x"}},
		{"sudo bash -c 'git push'", push, []string{"W:sudo"}},
		{"GIT_DIR=x eval 'git push'", push, []string{"A:GIT_DIR=x"}},
		{"GIT_DIR=x trap 'git push' EXIT", push, []string{"A:GIT_DIR=x"}},
		{"GIT_DIR=x bash <<EOF\ngit push\nEOF", push, []string{"A:GIT_DIR=x"}},
		{"X=1 bash $f <<EOF\ngit push\nEOF", push, []string{"A:X=1"}},
		{"A=1 bash -c 'env B=2 sh -c \"C=3 git push\"'", push, []string{"A:A=1", "W:env", "A:B=2", "A:C=3"}},
		{"GIT_DIR=$d git push", push, []string{"A?:GIT_DIR=$d"}},
		{"env -C $d git push", push, []string{"W?:env|-C|$d"}},
		{"export GIT_DIR=x; git push", push, nil},
		{"cd x && git push", push, nil},
		{"GIT_DIR=x bash -c 'a'; git push", push, nil},
		{"GIT_DIR=x f", "f", []string{"A:GIT_DIR=x"}},
		{"GIT_DIR=x; git push", push, nil},
		{"env A=b", "env|A=b", nil},
		{"sudo env A=b", "env|A=b", []string{"W:sudo"}},
	} {
		cmds, err := bash.Commands(c.line, bash.Limits{})
		if err != nil || len(cmds) == 0 {
			t.Errorf("%q: %d commands, %v", c.line, len(cmds), err)
			continue
		}
		last := cmds[len(cmds)-1]
		if got := strings.Join(last.Words, "|"); got != c.words {
			t.Errorf("%q: words %q, want %q", c.line, got, c.words)
		}
		if got := entries(last.Prefixes); !slices.Equal(got, c.want) {
			t.Errorf("%q: entries %q, want %q", c.line, got, c.want)
		}
	}
}

// What it costs when this fails: a guard does not see what a shell that may run its input was given.
func TestCommandsGivesAShellThatMayReadItsInputItsOwnEntries(t *testing.T) {
	t.Parallel()
	cmds, err := bash.Commands("X=1 bash $f <<EOF\ngit push\nEOF", bash.Limits{})
	if err != nil || len(cmds) != 2 {
		t.Fatalf("%d commands, %v, want the shell and the push", len(cmds), err)
	}
	if got, want := entries(cmds[0].Prefixes), []string{"A:X=1"}; !slices.Equal(got, want) {
		t.Errorf("the shell: entries %q, want %q", got, want)
	}
}

// What it costs when this fails: a guard that trusts Command.Literal reads a value the shell expands
// as the one the program is given.
func TestCommandsSaysLiteralOfWordsAndOfEachPrefixApart(t *testing.T) {
	t.Parallel()
	cmds, err := bash.Commands("GIT_DIR=$d git push", bash.Limits{})
	if err != nil || len(cmds) != 1 || len(cmds[0].Prefixes) != 1 {
		t.Fatalf("%+v, %v, want one command with one entry", cmds, err)
	}
	if !cmds[0].Literal || cmds[0].Prefixes[0].Literal {
		t.Errorf("Literal of the command %v and of the entry %v, want true and false", cmds[0].Literal, cmds[0].Prefixes[0].Literal)
	}
}

// What it costs when this fails: a short line of nested scripts makes the caller hold far more than
// its Limits allow.
func TestCommandsCountsCarriedEntriesAgainstTheLimits(t *testing.T) {
	t.Parallel()
	long, script := strings.Repeat("x", 200), " bash -c '"+strings.Repeat("a;", 50)+"'"
	l := bash.Limits{Depth: 1, Bytes: 400}
	// The same bytes with nothing to carry are read.
	if _, err := bash.Commands(": "+long+";"+script, l); err != nil {
		t.Errorf("nothing carried: %v", err)
	}
	if cmds, err := bash.Commands("A="+long+script, l); !errors.Is(err, bash.ErrUnparsed) || cmds != nil {
		t.Errorf("carried to each command: %d commands, %v, want ErrUnparsed", len(cmds), err)
	}
}
