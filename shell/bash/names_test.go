package bash_test

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/birdtable/go-shell/shell/bash"
)

// ways are the ways a line writes the program name, each one word of the line and the word it is.
func ways(name string) (out [][2]string) {
	for _, w := range []string{name + ".exe", name + ".EXE", strings.ToUpper(name), "/usr/bin/" + name + ".exe", "C:/bin/" + name + ".exe"} {
		out = append(out, [2]string{w, w})
	}
	for _, w := range []string{`C:\bin\` + name + ".exe", "C:" + name + ".exe"} {
		out = append(out, [2]string{"'" + w + "'", w})
	}
	return out
}

// reads fails unless the last command of line has the words want, joined by |, and the entries given.
func reads(t *testing.T, line, want string, wantEntries ...string) {
	t.Helper()
	cmds, err := bash.Commands(line, bash.Limits{})
	if err != nil || len(cmds) == 0 {
		t.Errorf("%q: %d commands, %v", line, len(cmds), err)
		return
	}
	last := cmds[len(cmds)-1]
	if got := strings.Join(last.Words, "|"); got != want {
		t.Errorf("%q: words %q, want %q", line, got, want)
	}
	if got := entries(last.Prefixes); !slices.Equal(got, wantEntries) {
		t.Errorf("%q: entries %q, want %q", line, got, wantEntries)
	}
}

// What it costs when this fails: a wrapper is read as a plain command.
func TestCommandsKnowsAWrapperByItsProgramName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"command", "nohup", "time", "nice", "timeout", "env", "sudo", "doas"} {
		skip, skipped := "", ""
		if name == "timeout" {
			skip, skipped = " 5", "|5"
		}
		for _, w := range ways(name) {
			reads(t, w[0]+skip+" Git.exe push", "Git.exe|push", "W:"+w[1]+skipped)
		}
	}
	reads(t, "env.exe -S 'git push'", push, "W:env.exe")
	reads(t, "ENV - git push", push, "W:ENV|-")
	reads(t, "env.exe A-B=c git push", push, "W:env.exe", "A:A-B=c")
	reads(t, "ſudo git push", push, "W:ſudo")
	reads(t, "'sudo.exe. ' git push", push, "W:sudo.exe. ")
	if cmds, err := bash.Commands("sudo.exe --nope git push", bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) || cmds != nil {
		t.Errorf("sudo.exe with an unknown option: %d commands, %v, want ErrUnparsed", len(cmds), err)
	}
}

// What it costs when this fails: a shell is read as a plain command.
func TestCommandsKnowsAShellByItsProgramName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"sh", "bash", "zsh", "dash", "ksh", "ksh93", "rbash", "ash", "mksh"} {
		for _, w := range ways(name) {
			reads(t, w[0]+" -c 'git push'", push)
		}
	}
	for _, w := range ways("busybox") {
		reads(t, w[0]+" sh -c 'git push'", push)
	}
	reads(t, "bash.exe <<EOF\ngit push\nEOF", push)
	reads(t, "baſh -c 'git push'", push)
	reads(t, "\u212ash -c 'git push'", push)
}

// What it costs when this fails: a busybox applet is read as a plain command.
func TestCommandsKnowsABusyboxAppletByItsProgramName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"sh", "ash", "bash"} {
		for _, w := range ways(name) {
			reads(t, "busybox "+w[0]+" -c 'git push'", push)
		}
	}
	reads(t, "busybox.exe SH -c 'git push'", push)
}

// What it costs when this fails: a plain command is read as a wrapper.
func TestCommandsLeavesANameItDoesNotKnow(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"sudoer", "env.exe.txt", "sudo.cmd", ".exe", "", "EVAL", "TRAP", "EXEC", "BUILTIN", "exec.exe", "eval.exe"} {
		reads(t, "'"+name+"' git push", name+"|git|push")
	}
	// The shell takes each \ away.
	reads(t, `C:\bin\sudo.exe git push`, "C:binsudo.exe|git|push")
	reads(t, "/usr/bin/exec git push", push, "W:/usr/bin/exec")
	reads(t, "builtin eval 'git push'", push, "W:builtin")
}

// What it costs when this fails: a wrapper behind a quoted path with a CR LF in it is given another
// path than Bash runs. The line is the input c05b4179b802cdd3 of the fuzz target below.
func TestCommandsKeepsCRLFInAWrappersQuotedPath(t *testing.T) {
	t.Parallel()
	readsBoth(t, "\r\n", "/")
}

// What it costs when this fails: the fuzz target below calls a refusal of Commands a failure, or takes
// an answer where the line must be refused.
func TestCommandsRefusesSomeWrappersQuotedPaths(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, dir string }{
		{"a carriage return at a line end and another elsewhere", "a\r\nb\rc"},
		{"a dollar, backslashes and a newline", "a$\\\nb"},
		{"the same with a carriage return between them", "a$\r\\\nb"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, sep := range []string{"/", `\`} {
				readsBoth(t, c.dir, sep)
			}
		})
	}
}

// readsBoth reads git push behind a quoted Sudo.EXE in dir: once, or for a dir with a carriage
// return once with each kept and then once with each removed. A refused dir gets ErrUnparsed and no
// answer.
func readsBoth(t *testing.T, dir, sep string) {
	t.Helper()
	line := "'" + dir + sep + "Sudo.EXE' git push"
	if refusedDir(dir) {
		if cmds, err := bash.Commands(line, bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) || cmds != nil {
			t.Errorf("%q: %d commands, %v, want ErrUnparsed", line, len(cmds), err)
		}
		return
	}
	want := []string{"W:" + dir + sep + "Sudo.EXE " + push}
	if strings.Contains(dir, "\r") {
		want = append(want, "W:"+strings.ReplaceAll(dir, "\r", "")+sep+"Sudo.EXE "+push)
	}
	if got := shown(t, line); !slices.Equal(got, want) {
		t.Errorf("%q: %q, want %q", line, got, want)
	}
	cmds, err := bash.Commands(line, bash.Limits{})
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	// No answer holds a control byte that the line does not.
	for _, c := range cmds {
		answer := strings.Join(c.Words, "") + strings.Join(entries(c.Prefixes), "")
		for b := range byte(' ') {
			if strings.IndexByte(answer, b) >= 0 && strings.IndexByte(line, b) < 0 {
				t.Errorf("%q: the answer %q holds the byte %#x", line, answer, b)
			}
		}
	}
}

// cutAfterDollar is a dollar, one or more backslashes and a newline in a row.
var cutAfterDollar = regexp.MustCompile(`\$\\+\n`)

// refusedDir says whether dir makes a line that Commands documents it refuses: one with a carriage return
// both at a line end and elsewhere, or, with the carriage returns taken out, a dollar, one or more
// backslashes and a newline in a row. It is said here again, so that a wrong change of Commands fails.
func refusedDir(dir string) bool {
	mixed := strings.Contains(dir, "\r\n") && strings.Contains(strings.ReplaceAll(dir, "\r\n", ""), "\r")
	return mixed || cutAfterDollar.MatchString(strings.ReplaceAll(dir, "\r", ""))
}

// What it costs when this fails: a wrapper behind some path is read as a plain command.
func FuzzCommandsKnowsAWrapperBehindAnyPath(f *testing.F) {
	f.Add(`C:\Program Files\Git\usr\bin`)
	f.Add("//host/share")
	f.Add("")
	f.Add("\r\n")
	f.Fuzz(func(t *testing.T, dir string) {
		// A NUL and a ' would end the quoted word, and a line that is not UTF-8 is not parsed.
		if strings.ContainsAny(dir, "'\x00") || !utf8.ValidString(dir) || len(dir) > 1000 {
			return
		}
		for _, sep := range []string{"/", `\`} {
			readsBoth(t, dir, sep)
		}
	})
}
