package bash_test

import (
	"errors"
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
	for _, name := range []string{"sh", "bash", "zsh", "dash", "ksh", "rbash", "ash", "mksh"} {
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

// What it costs when this fails: a wrapper behind some path is read as a plain command.
func FuzzCommandsKnowsAWrapperBehindAnyPath(f *testing.F) {
	f.Add(`C:\Program Files\Git\usr\bin`)
	f.Add("//host/share")
	f.Add("")
	f.Fuzz(func(t *testing.T, dir string) {
		// A NUL and a ' would end the quoted word, and a line that is not UTF-8 is not parsed.
		if strings.ContainsAny(dir, "'\x00") || !utf8.ValidString(dir) || len(dir) > 1000 {
			return
		}
		for _, sep := range []string{"/", `\`} {
			reads(t, "'"+dir+sep+"Sudo.EXE' git push", push, "W:"+dir+sep+"Sudo.EXE")
		}
	})
}
