package shell_test

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// msysBashes is the two MSYS runtimes the measurement names, and where each installs its bash.
// GOCONSOLE_GIT_BASH and GOCONSOLE_MSYS2_BASH name another place.
func msysBashes() []struct{ name, bash string } {
	git, msys2 := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe"), filepath.Join(os.Getenv("SystemDrive")+`\`, "msys64", "usr", "bin", "bash.exe")
	if p := os.Getenv("GOCONSOLE_GIT_BASH"); p != "" {
		git = p
	}
	if p := os.Getenv("GOCONSOLE_MSYS2_BASH"); p != "" {
		msys2 = p
	}
	return []struct{ name, bash string }{{"Git for Windows", git}, {"MSYS2", msys2}}
}

// msysEnv is the tests' environment with dir first on PATH and without the three names that steer an MSYS runtime's
// rewriting, so only the line under test sets them.
func msysEnv(dir string) []string {
	env := []string{"PATH=" + dir + ";" + os.Getenv("PATH")}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		switch name {
		case "PATH", "MSYS_NO_PATHCONV", "MSYS2_ARG_CONV_EXCL", "MSYS2_ENV_CONV_EXCL":
			continue
		}
		env = append(env, kv)
	}
	return env
}

// buildArgv builds the argv printer into a new folder and answers the folder.
func buildArgv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "argv.go")
	if err := os.WriteFile(src, []byte(argvProgram), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(dir, "argv.exe"), src).CombinedOutput(); err != nil {
		t.Fatalf("go build argv: %v: %s", err, out)
	}
	return dir
}

// bashRuns is what the argv printer was given when bash ran line: the words, or the failure as one word in brackets.
// The line goes to bash on its standard input, as a paste does, or with -c when dashC is set. With -c the line first
// crosses the Windows command line of bash itself, which the runtime reads by its own rule, so a word may change there
// before the shell has it; on standard input only the shell and what it starts are between the line and the program.
func bashRuns(t *testing.T, bash, dir, line string, dashC bool) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc")
	cmd.Stdin = strings.NewReader(line + "\n")
	if dashC {
		cmd = exec.CommandContext(t.Context(), bash, "-c", line)
	}
	cmd.Dir, cmd.Env = dir, msysEnv(dir)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return []string{fmt.Sprintf("[%v: %s]", err, strings.TrimSpace(errOut.String()))}
	}
	if strings.TrimSpace(out.String()) == "" {
		return []string{fmt.Sprintf("[printed nothing: %s]", strings.TrimSpace(errOut.String()))}
	}
	var got []string
	for l := range strings.SplitSeq(strings.TrimSuffix(strings.ReplaceAll(out.String(), "\r", ""), "\n"), "\n") {
		b, err := hex.DecodeString(l)
		if err != nil {
			return []string{fmt.Sprintf("[not hex: %q]", l)}
		}
		got = append(got, string(b))
	}
	return got
}

// msysProbeWords answers the words of the measurement: switches, paths, assignments, lists and URLs that may look like a path.
func msysProbeWords() []string {
	return []string{
		"/x", "/L", "/setowner", "/inheritance:d", "/remove:g", "//x", "/", "/c/Users/x", "--o=/x", "k=/x", "-I/x", "/a:/b", "a:/b", "/a;/b", "a,/b", "@/x",
		"a/b", "./a/b", "../a", "C:/x/y", `C:\x\y`, `\\srv\share`, "https://h/p?q=/x", "*S-1-5-32-544", "/x y",
	}
}

// TestMSYSProbe prints, with -v, what a native program is given for each word of the measurement, from each MSYS bash,
// four ways: the POSIX line bare, behind each assignment alone, and behind both, each line given to bash on its standard
// input, and under the table every word that bash -c gives the program differently behind both. It asserts nothing: it is the
// measurement behind the MSYS dialect, run by hand with GOCONSOLE_MSYS_PROBE=1 set as go test ./shell -run TestMSYSProbe -v (the tier runs go test -json, which is verbose too, so -v alone would start it there), and a bash that is not installed is named and passed.
func TestMSYSProbe(t *testing.T) {
	t.Parallel()
	if os.Getenv("GOCONSOLE_MSYS_PROBE") == "" {
		return // the measurement prints a table and asserts nothing: it runs only when asked by name, never in a tier
	}
	dir := buildArgv(t)
	prefixes := []string{"", "MSYS_NO_PATHCONV=1 ", "MSYS2_ARG_CONV_EXCL='*' ", "MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' "}
	for _, rt := range msysBashes() {
		if _, err := os.Stat(rt.bash); err != nil {
			t.Logf("%s: no bash at %s: %v", rt.name, rt.bash, err)
			continue
		}
		version, err := exec.CommandContext(t.Context(), rt.bash, "-c", `echo "bash $BASH_VERSION, runtime $(/usr/bin/uname -r), $(/usr/bin/uname -s)"`).CombinedOutput()
		var table strings.Builder
		fmt.Fprintf(&table, "\n%s, %s: %s (%v)\n\n| word | bare | MSYS_NO_PATHCONV=1 | MSYS2_ARG_CONV_EXCL='*' | both |\n|---|---|---|---|---|\n", rt.name, rt.bash, strings.TrimSpace(string(version)), err)
		var dashC strings.Builder
		for _, w := range msysProbeWords() {
			line, err := shell.Quote(shell.POSIX, []string{"argv", w, "z"})
			if err != nil {
				t.Fatalf("Quote(%q): %v", w, err)
			}
			fmt.Fprintf(&table, "| `%s` |", w)
			for _, p := range prefixes {
				got := bashRuns(t, rt.bash, dir, p+line, false)
				cell := "kept"
				if len(got) != 2 || got[0] != w || got[1] != "z" {
					cell = "`" + strings.Join(got, "` `") + "`"
				}
				fmt.Fprintf(&table, " %s |", cell)
			}
			table.WriteString("\n")
			both := prefixes[len(prefixes)-1] + line
			if in, c := bashRuns(t, rt.bash, dir, both, false), bashRuns(t, rt.bash, dir, both, true); strings.Join(in, "\x00") != strings.Join(c, "\x00") {
				fmt.Fprintf(&dashC, "- `%s`: on standard input `%s`, with -c `%s`\n", w, strings.Join(in, "` `"), strings.Join(c, "` `"))
			}
		}
		if dashC.Len() == 0 {
			dashC.WriteString("none\n")
		}
		t.Log(table.String() + "\nBehind both assignments, bash -c differs from standard input for:\n\n" + dashC.String())
	}
}

// The issue's own line, quoted for MSYS and given to the bash of Git for Windows on its standard input, as a paste is, and
// with -c, gives a native program the argv that was quoted, and so does each word of the measurement on standard input: the switches that start with a slash, the SID behind its star and the path arrive as they were written.
// A Windows without Git for Windows fails the test, never skips it; an MSYS2 beside it runs the same row, and one that is
// not installed is logged by name.
//
// What it costs when this fails: a fix line pasted into Git Bash after a trust refusal runs icacls with /setowner
// rewritten into a path under the MSYS root, so the step does something other than the fix, or nothing.
func TestQuoteMSYSLineGivesAProgramTheArgvInGitBash(t *testing.T) {
	t.Parallel()
	dir := buildArgv(t)
	argvs := [][]string{{`C:\w\x`, "/setowner", "*S-1-5-32-544", "/L"}}
	for _, w := range msysProbeWords() {
		argvs = append(argvs, []string{w, "z"})
	}
	for i, rt := range msysBashes() {
		if _, err := os.Stat(rt.bash); err != nil {
			if i == 0 {
				t.Errorf("%s has no bash at %s, and this test needs it (GOCONSOLE_GIT_BASH names another place): %v", rt.name, rt.bash, err)
			} else {
				t.Logf("%s has no bash at %s: its row did not run, and a live run there is owed: %v", rt.name, rt.bash, err)
			}
			continue
		}
		for n, want := range argvs {
			line, err := shell.Quote(shell.MSYS, append([]string{"argv"}, want...))
			if err != nil {
				t.Errorf("Quote(MSYS, %q): %v", want, err)
				continue
			}
			if got := bashRuns(t, rt.bash, dir, line, false); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("pasted into the bash of %s the line %q gave the program %q, want %q", rt.name, line, got, want)
			}
			if n > 0 {
				continue
			}
			if got := bashRuns(t, rt.bash, dir, line, true); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("bash -c of %s with the line %q gave the program %q, want %q", rt.name, line, got, want)
			}
		}
	}
}

// What it costs when this fails: Git for Windows' Bash no longer drops a carriage return it reads, as
// shell/bash's Commands says it does and reads for.
func TestGitBashDropsTheCarriageReturnsItReads(t *testing.T) {
	t.Parallel()
	git := msysBashes()[0].bash
	// git stands in for the program: it prints each word it is given.
	const stand = "git() { printf '[%s]' git \"$@\"; }\n"
	for _, c := range []struct{ name, line, prints string }{
		{"in a word", "git pu\rsh", "[git][push]"},
		{"between words", "git a \r b", "[git][a][b]"},
		{"at each line end", "git a\r\ngit b\r\n", "[git][a][git][b]"},
		{"after a backslash at a line end", "git a \\\r\nb", "[git][a][b]"},
		{"in single quotes", "git 'a\rb'", "[git][ab]"},
		{"in other quotes", "git \"a\r\nb\" $'c\rd'", "[git][a\nb][cd]"},
		{
			"in a here-document's delimiter and not at its end",
			"while read -r w; do git \"$w\"; done <<E\r\nx\nE\ngit after\n", "[git][x][git][after]",
		},
		{
			"at a here-document's end and not in its delimiter",
			"while read -r w; do git \"$w\"; done <<E\nx\nE\r\ngit after\n", "[git][x][git][after]",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			script := filepath.Join(dir, "line.sh")
			if err := os.WriteFile(script, []byte(stand+c.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			// The three ways a line reaches Bash: as an argument, on standard input and as a file.
			for way, args := range map[string][]string{"-c": {"-c", stand + c.line}, "standard input": nil, "a file": {"line.sh"}} {
				cmd := exec.CommandContext(t.Context(), git, append([]string{"--noprofile", "--norc"}, args...)...)
				cmd.Dir = dir
				if args == nil {
					cmd.Stdin = strings.NewReader(stand + c.line + "\n")
				}
				var out, errOut bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &errOut
				if err := cmd.Run(); err != nil || out.String() != c.prints {
					t.Errorf("Git Bash by %s on %q: %q, %v, %s, want %q", way, c.line, out.String(), err, errOut.String(), c.prints)
				}
			}
		})
	}
}
