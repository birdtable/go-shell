//go:build windows

package shell_test

import (
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unicode"

	"github.com/birdtable/go-shell/shell"
)

// What it costs when this fails: a line written for Cmd runs a built-in command, or nothing, in the program's place.
func TestQuoteCmdStartsAProgramUnderEveryCharacter(t *testing.T) {
	t.Parallel()
	_, program := argvInAFolderCmdNeedsQuotesFor(t)
	// A first word that starts with (, without a folder and with one, then each character a file name may hold and
	// Quote does not refuse, letters and digits left out, alone and behind each of some built-in commands, which cmd
	// does not all read alike; and each built-in's name alone. None of them does harm here or waits for a key. Each is
	// named with its .exe and, but for a built-in's name alone, which runs the built-in, without it, for PATHEXT to find.
	builtins := []string{"ver", "echo", "cd", "dir", "rem", "set", "type", "title", "md", "rd", "if", "for", "call"}
	names := []string{`(a).exe`, `(a)\argv.exe`}
	for _, b := range builtins {
		names = append(names, b+".exe")
	}
	for c := ' '; c <= '~'; c++ {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune(`\/:*?"<>|%!`, c) {
			continue
		}
		names = append(names, string(c)+"x.exe")
		for _, b := range builtins {
			names = append(names, b+string(c)+"x.exe")
		}
	}
	for _, name := range names {
		if bare := strings.TrimSuffix(name, ".exe"); !slices.Contains(builtins, bare) {
			names = append(names, bare)
		}
	}
	for _, name := range names {
		t.Run(fmt.Sprintf("%x", name), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, strings.TrimSuffix(name, ".exe")+".exe")
			if parent := filepath.Dir(path); parent != dir {
				if err := os.Mkdir(parent, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, program, 0o700); err != nil {
				t.Fatal(err)
			}
			startsEveryWay(t, dir, name)
		})
	}
}

// What it costs when this fails: a line written for Cmd runs a built-in command in the place of a program whose
// name begins with the built-in's. It is not parallel: it sets PATH.
func TestQuoteCmdStartsAProgramNamedBehindABuiltIn(t *testing.T) {
	_, program := argvInAFolderCmdNeedsQuotesFor(t)
	here, onPath := t.TempDir(), t.TempDir()
	put := func(path string) {
		if err := os.WriteFile(path, program, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range []string{"ver", "echo"} {
		// In the current folder: named without the extension, and, the control, with it.
		put(filepath.Join(here, b+".x.exe"))
		putProgram(t, filepath.Join(here, b, "argv.exe"), program)
		for _, name := range []string{b + ".x", b + `\argv`, b + `\argv.exe`} {
			startsEveryWay(t, here, name)
		}
	}
	// On PATH and not in the current folder.
	t.Setenv("PATH", onPath+string(os.PathListSeparator)+os.Getenv("PATH"))
	empty := t.TempDir()
	for _, b := range []string{"ver", "echo"} {
		for _, name := range []string{b + ".exe", b + ".x.exe", b + "+x.exe"} {
			put(filepath.Join(onPath, name))
			startsEveryWay(t, empty, name)
		}
	}
	// Quote refuses a % and a ! in a first word, and QuoteInFile takes them.
	for _, name := range []string{"ver%x.exe", "ver!x.exe"} {
		put(filepath.Join(here, name))
		line, err := shell.QuoteInFile(shell.Cmd, []string{name, "c d"})
		if err != nil {
			t.Fatal(err)
		}
		if out, err := inABatchFile(t, here, line); !slices.Equal(handed(out), []string{"c d"}) {
			t.Errorf("QuoteInFile of %q in a batch file: %q, %v from %q", name, out, err, line)
		}
	}
}

// startsEveryWay runs the lines of Quote and QuoteInFile for name in dir, from a batch file, at a prompt and under
// /d /s /c.
func startsEveryWay(t *testing.T, dir, name string) {
	t.Helper()
	want := []string{"c d"}
	ways := map[string]cmdRun{"in a batch file": inABatchFile, "at a prompt": atAPrompt, "under /d /s /c": underSlashS}
	for by, quote := range map[string]func(shell.Dialect, []string) (string, error){"Quote": shell.Quote, "QuoteInFile": shell.QuoteInFile} {
		line, err := quote(shell.Cmd, append([]string{name}, want...))
		if err != nil {
			t.Fatal(err)
		}
		for way, run := range ways {
			if out, err := run(t, dir, line); !slices.Equal(handed(out), want) {
				t.Errorf("%s of %q %s: %q, %v from %q", by, name, way, out, err, line)
			}
		}
	}
}

// What it costs when this fails: the doc's sentence on plain cmd /c is wrong.
func TestQuoteCmdLineUnderPlainSlashC(t *testing.T) {
	t.Parallel()
	_, program := argvInAFolderCmdNeedsQuotesFor(t)
	for _, c := range []struct {
		folder, arg string
		starts      bool
	}{{"a b", "c d", false}, {"a b", "z", true}, {"a &echo x", "z", false}} {
		path := filepath.Join(t.TempDir(), c.folder, "argv.exe")
		putProgram(t, path, program)
		line, err := shell.Quote(shell.Cmd, []string{path, c.arg})
		if err != nil {
			t.Fatal(err)
		}
		out, err := runCmd(t, "", "cmd.exe /d /c "+line, "")
		if got := slices.Equal(handed(out), []string{c.arg}); got != c.starts {
			t.Errorf("under /d /c %q started the program: %v, want %v: %q, %v", line, got, c.starts, out, err)
		}
		// Without its quotes the & is bare, and what stands behind it runs as a command of its own.
		if strings.Contains(c.folder, "&") && !strings.Contains(out, `x\argv.exe`) {
			t.Errorf("under /d /c %q ran no second command: %q, %v", line, out, err)
		}
	}
}

// cmdRun runs line by cmd in the folder wd and gives what was printed.
type cmdRun func(t *testing.T, wd, line string) (string, error)

func inABatchFile(t *testing.T, wd, line string) (string, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s.bat")
	if err := os.WriteFile(file, []byte("@echo off\r\n"+line+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return runCmd(t, wd, `cmd.exe /d /c "`+file+`"`, "")
}

// atAPrompt types line: cmd reads it from its input.
func atAPrompt(t *testing.T, wd, line string) (string, error) {
	t.Helper()
	return runCmd(t, wd, "cmd.exe /d", line+"\r\n")
}

func underSlashS(t *testing.T, wd, line string) (string, error) {
	t.Helper()
	return runCmd(t, wd, `cmd.exe /d /s /c "`+line+`"`, "")
}

func runCmd(t *testing.T, wd, commandLine, input string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: commandLine}
	cmd.Dir, cmd.Stdin = wd, strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// handed is what the program printed: the lines of out that are hex, decoded. A banner, a prompt and an error are not.
func handed(out string) []string {
	var got []string
	for l := range strings.SplitSeq(strings.ReplaceAll(out, "\r", ""), "\n") {
		if b, err := hex.DecodeString(l); err == nil && len(b) > 0 {
			got = append(got, string(b))
		}
	}
	return got
}
