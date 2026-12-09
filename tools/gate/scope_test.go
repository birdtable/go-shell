package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// diffStep is the run: script of the diff step of test.yml's scope job, as the file has it.
func diffStep(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var script []string
	in, body := false, false
	for line := range strings.Lines(string(b)) {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case !in:
			in = strings.TrimSpace(line) == "- id: diff"
		case !body:
			body = strings.TrimSpace(line) == "run: |"
		case strings.TrimSpace(line) == "" || strings.HasPrefix(line, "          "):
			script = append(script, strings.TrimPrefix(line, "          "))
		default:
			return strings.Join(script, "\n")
		}
	}
	if len(script) == 0 {
		t.Fatal("test.yml has no diff step with a run: script")
	}
	return strings.Join(script, "\n")
}

// paths is n paths of one folder, in order, each of ordinary length.
func paths(folder string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s/corpus-file-%05d-with-an-ordinary-name.txt", folder, i)
	}
	return out
}

// What it costs when this fails: the scope job reads a long list of changed paths that holds code as
// a changelog-only one, code comes out false, and every job but verdict is skipped on a pull request
// that changes code. It runs the step's own script as the job does, bash with -e and pipefail, and a
// git that prints the list and nothing else.
func TestScopeRunsEveryJobOnALongListThatHoldsCodeAndSkipsOnlyTheChangelog(t *testing.T) {
	t.Parallel()
	script := diffStep(t)
	for _, c := range []struct {
		name  string
		event string
		files []string
		want  string
	}{
		{"one code path and 3000 more, the code first", "pull_request", append([]string{"shell/bash/bash.go"}, paths("fuzz", 3000)...), "code=true"},
		{"one code path after 3000 more", "pull_request", append(paths("fuzz", 3000), "shell/bash/bash.go"), "code=true"},
		{"a few paths with code", "pull_request", []string{"CHANGELOG.md", "shell/shell.go"}, "code=true"},
		{"only the changelog", "pull_request", []string{"CHANGELOG.md", ".changes/unreleased/Added-20261209-120000.yaml"}, "code=false"},
		{"only the changelog's paths, 3000 of them", "pull_request", append([]string{"CHANGELOG.md"}, paths(".changes/unreleased", 3000)...), "code=false"},
		{"no pull request", "workflow_dispatch", nil, "code=true"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bash, err := exec.LookPath("bash")
			if err != nil {
				t.Fatal(err)
			}
			// git is a function over the script's own stdin, so no file path or PATH decides what it prints.
			stub := "git() { cat; }\n" + script
			cmd := command(context.Background(), []string{"EVENT=" + c.event, "GITHUB_OUTPUT=/dev/stdout"}, bash, "--noprofile", "--norc", "-e", "-o", "pipefail", "-c", stub)
			cmd.Stdin = strings.NewReader(strings.Join(c.files, "\n") + "\n")
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("the step failed: %v", err)
			}
			var got []string
			for line := range strings.Lines(string(out)) {
				if line = strings.TrimRight(line, "\r\n"); strings.HasPrefix(line, "code=") {
					got = append(got, line)
				}
			}
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("the step wrote %q for %d paths, and want exactly %q", got, len(c.files), c.want)
			}
		})
	}
}
