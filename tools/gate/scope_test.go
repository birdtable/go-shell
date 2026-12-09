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
		{"only a mark", "pull_request", []string{"docs/mark/x.svg"}, "code=false"},
		{"a go file under docs/mark", "pull_request", []string{"docs/mark/x.go"}, "code=true"},
		{"only a png at the root", "pull_request", []string{"x.png"}, "code=false"},
		{"an image in testdata", "pull_request", []string{"ui/testdata/x.svg"}, "code=true"},
		{"an image and a go file", "pull_request", []string{"docs/mark/x.svg", "shell/shell.go"}, "code=true"},
		{"a markdown file under docs", "pull_request", []string{"docs/guide.md"}, "code=true"},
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

// What it costs when this fails: an awk that errors (exit 2) reads as "no code", code comes out false,
// and every job but verdict is skipped on a pull request that may change code. It runs the step's own
// script with an awk stand-in that fails with each exit but 0 and 1 and expects code=true, and with one
// that exits 1 on a changelog-only list to show the stand-in is what moves the result.
func TestScopeRunsEveryJobWhenAwkErrors(t *testing.T) {
	t.Parallel()
	script := diffStep(t)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		awk  string
		want string
	}{
		{"awk exits 2", "return 2", "code=true"},
		{"awk exits 127", "return 127", "code=true"},
		{"awk exits 1, no code", "cat >/dev/null; return 1", "code=false"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			stub := "git() { cat; }\nawk() { " + c.awk + "; }\n" + script
			cmd := command(context.Background(), []string{"EVENT=pull_request", "GITHUB_OUTPUT=/dev/stdout"}, bash, "--noprofile", "--norc", "-e", "-o", "pipefail", "-c", stub)
			cmd.Stdin = strings.NewReader("CHANGELOG.md\n")
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("the step failed: %v", err)
			}
			if !strings.Contains(string(out), "\n"+c.want+"\n") {
				t.Errorf("the step wrote %q, and want %q", out, c.want)
			}
		})
	}
}

// gitIn runs git in dir with an identity and no signing, and fails the test on any error.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	cmd := command(context.Background(), nil, "git", full...)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, b)
	}
}

// What it costs when this fails: git diff --name-only names only the new path of a rename, so a code
// file moved under .changes/ reads as a changelog change, and the pull request's run has no test, no
// lint and a green verdict. It runs the step's own script on a scratch repository's merge commit.
func TestScopeRunsEveryJobForACodeFileMovedUnderChanges(t *testing.T) {
	t.Parallel()
	script := diffStep(t)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	for name, text := range map[string]string{"a.go": "package a\n", "CHANGELOG.md": "first\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "main")
	if err := os.MkdirAll(filepath.Join(dir, ".changes"), 0o750); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "mv", "a.go", ".changes/a.go")
	gitIn(t, dir, "commit", "-q", "-m", "pull request")
	cmd := command(context.Background(), []string{"EVENT=pull_request", "GITHUB_OUTPUT=/dev/stdout"}, bash, "--noprofile", "--norc", "-e", "-o", "pipefail", "-c", script)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the step failed: %v", err)
	}
	if !strings.Contains(string(out), "\ncode=true\n") {
		t.Errorf("the step did not write code=true for a code file renamed under .changes/: %s", out)
	}
}
