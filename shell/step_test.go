package shell_test

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// stepRows asks StepPath each case of testdata/steps.txt that is under one of rules, and fails for a rule
// with no case.
func stepRows(t *testing.T, rules ...string) {
	t.Helper()
	table, err := os.ReadFile("testdata/steps.txt")
	if err != nil {
		t.Fatal(err)
	}
	systems := map[string]shell.System{"none": 0, "unix": shell.SystemUnix, "windows": shell.SystemWindows}
	steps := map[string]shell.Step{"none": 0, "cd": shell.StepCD, "cd-P": shell.StepCDPhysical, "git-C": shell.StepGitC, "past": shell.StepGitC + 1}
	text := func(field string) string {
		s, err := strconv.Unquote(field)
		if err != nil {
			t.Fatalf("%s: %v", field, err)
		}
		return s
	}
	seen := map[string]bool{}
	for line := range strings.Lines(string(table)) {
		f := strings.Split(line, "|")
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		if f[0] == "" || strings.HasPrefix(f[0], "#") {
			continue
		}
		if !slices.Contains(strings.Fields("A1 A2 A3 A4 A5 R1 R2 R3 R4 R5 R6 R7"), f[0]) {
			t.Fatalf("a row under no rule: %q", line)
		}
		if !slices.Contains(rules, f[0]) {
			continue
		}
		if len(f) != 6 {
			t.Fatalf("a row of %d fields: %q", len(f), line)
		}
		s, known := systems[f[1]]
		if !known {
			t.Fatalf("an unknown system: %q", line)
		}
		want := no
		if f[5] != "unplaced" {
			want = text(f[5])
		}
		for name := range strings.FieldsSeq(f[2]) {
			step, known := steps[name]
			if !known {
				t.Fatalf("an unknown step: %q", line)
			}
			seen[f[0]] = true
			got, err := shell.StepPath(s, step, text(f[3]), text(f[4]))
			answers(t, f[1]+" "+name+" from "+f[3]+" of "+f[4], got, err, want)
		}
	}
	for _, rule := range rules {
		if !seen[rule] {
			t.Errorf("no case for rule %s", rule)
		}
	}
}

// What it costs when this fails: a guard looks at another folder than the one a step comes to.
func TestStepPathPlacesAStepAsSystemPathDoes(t *testing.T) {
	t.Parallel()
	stepRows(t, "A1", "A5")
}

// What it costs when this fails: a guard looks behind a link the step does not follow, or the other way round.
func TestStepPathReadsDotDotAsTheStepDoes(t *testing.T) {
	t.Parallel()
	stepRows(t, "A2", "A3", "A4")
}

// What it costs when this fails: a guard takes a folder built on one it does not know.
func TestStepPathRefusesAFolderThatIsNotAFullPath(t *testing.T) {
	t.Parallel()
	stepRows(t, "R1")
}

// What it costs when this fails: a guard passes a folder it only guessed.
func TestStepPathRefusesWhatTheTextDoesNotPlace(t *testing.T) {
	t.Parallel()
	stepRows(t, "R2", "R3", "R4", "R5", "R6", "R7")
}
