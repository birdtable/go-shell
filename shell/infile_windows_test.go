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

	"github.com/birdtable/go-shell/shell"
)

// What it costs when this fails: a batch file runs a program with another argv than QuoteInFile promised.
func TestQuoteInFileIsReadBackByABatchFile(t *testing.T) {
	t.Parallel()
	exe, _ := argvInAFolderCmdNeedsQuotesFor(t)
	for _, a := range inFileArgs() {
		want := []string{a, "z"}
		if got := runInBatch(t, exe, "65001", want); !slices.Equal(got, want) {
			t.Errorf("code page 65001: the program got %q, want %q", got, want)
		}
	}
}

// What it costs when this fails: the doc's condition on the code page is wrong.
func TestQuoteInFileNeedsItsCodePageInABatchFile(t *testing.T) {
	t.Parallel()
	exe, _ := argvInAFolderCmdNeedsQuotesFor(t)
	// The doc's sentence on a second command, measured: a double-byte page takes the caret as half of a character.
	// The active page is read back from the same file, since a switch that failed would leave the old one.
	for _, c := range []struct{ page, arg string }{{"932", "ッ&echo x"}, {"936", "中&echo x"}} {
		line, err := shell.QuoteInFile(shell.Cmd, []string{exe, c.arg})
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "s.bat")
		if err := os.WriteFile(file, []byte("@echo off\r\nchcp "+c.page+" >nul\r\nchcp\r\n"+line+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", file)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		out, err := cmd.Output()
		said := strings.ReplaceAll(string(out), "\r", "")
		if !strings.Contains(said, ": "+c.page+"\n") {
			t.Errorf("code page %s was not the active one: %v: %q", c.page, err, said)
		}
		if !slices.Contains(strings.Split(said, "\n"), `x"`) {
			t.Errorf("code page %s: %q ran no second command, so the doc's sentence is wrong: %q", c.page, line, said)
		}
	}
	// The doc's condition, measured: under another code page the same line gives other characters.
	if got := runInBatch(t, exe, "437", []string{"é"}); slices.Equal(got, []string{"é"}) {
		t.Errorf("code page 437: the program got %q as written, so the doc's condition is wrong", got)
	}
}

// What it costs when this fails: a batch file does not start the program, or starts another one.
func TestQuoteInFileStartsTheProgramFromABatchFile(t *testing.T) {
	t.Parallel()
	_, program := argvInAFolderCmdNeedsQuotesFor(t)
	// cmd cuts a program's name at =, a comma, a semicolon, U+00A0 and U+202F too, so each takes the plain quotes with no space beside it.
	for _, name := range []string{"a=b", "a,b", "a;b", "a\u00a0b", "a\u202fb"} {
		other := filepath.Join(t.TempDir(), name, "argv.exe")
		putProgram(t, other, program)
		line, err := shell.QuoteInFile(shell.Cmd, []string{other, "z"})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := readFromBatch(t, "", "65001", line); err != nil || !slices.Equal(got, []string{"z"}) {
			t.Errorf("a program in a folder %q: %q, %v from %q, want [\"z\"]", name, got, err, line)
		}
	}
	// cmd cuts a relative path at a /, so a first word with one takes the plain quotes, absolute or not.
	base := t.TempDir()
	slashed := filepath.Join(base, "a", "argv.exe")
	putProgram(t, slashed, program)
	for _, name := range []string{"a/argv.exe", filepath.ToSlash(slashed)} {
		line, err := shell.QuoteInFile(shell.Cmd, []string{name, "z"})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := readFromBatch(t, base, "65001", line); err != nil || !slices.Equal(got, []string{"z"}) {
			t.Errorf("a program named %q: %q, %v from %q, want [\"z\"]", name, got, err, line)
		}
	}
}

// What it costs when this fails: a line Quote writes for Cmd does not start the program, or gives it another argv.
func TestQuoteCmdStartsAProgramCmdWouldCut(t *testing.T) {
	t.Parallel()
	_, program := argvInAFolderCmdNeedsQuotesFor(t)
	// Quote refuses a %, so each program sits in a folder of its own. A program path with a space and each of these,
	// or one of these alone: a later word with a space beside it.
	for _, name := range []string{"a b", "a=b", "a&b", "a^b", "(a)", "a & (b^c)"} {
		other := filepath.Join(t.TempDir(), name, "argv.exe")
		putProgram(t, other, program)
		line, err := shell.Quote(shell.Cmd, []string{other, "c d"})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := readFromBatch(t, "", "65001", line); err != nil || !slices.Equal(got, []string{"c d"}) {
			t.Errorf("Quote(Cmd) of a program in a folder %q in a batch file: %q, %v from %q", name, got, err, line)
		}
		cmd := exec.CommandContext(t.Context(), "cmd.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + line + `"`}
		if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != hex.EncodeToString([]byte("c d")) {
			t.Errorf("Quote(Cmd) of a program in a folder %q under /d /s /c: %q, %v from %q", name, out, err, line)
		}
	}
}

// argvInAFolderCmdNeedsQuotesFor builds the program that prints its argv, under a name with a % in it, and gives its
// path and its bytes.
func argvInAFolderCmdNeedsQuotesFor(t *testing.T) (string, []byte) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "a b=100%")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	src, exe := filepath.Join(dir, "argv.go"), filepath.Join(dir, "argv.exe")
	if err := os.WriteFile(src, []byte(argvProgram), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", exe, src).CombinedOutput(); err != nil {
		t.Fatalf("go build argv: %v: %s", err, out)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	return exe, program
}

// putProgram writes program at path, in a folder it makes.
func putProgram(t *testing.T, path string, program []byte) {
	t.Helper()
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, program, 0o700); err != nil {
		t.Fatal(err)
	}
}

// readFromBatch runs line from a batch file in the folder wd, under the code page, and gives what the program was handed.
func readFromBatch(t *testing.T, wd, page, line string) ([]string, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s.bat")
	if err := os.WriteFile(file, []byte("@echo off\r\nchcp "+page+" >nul\r\n"+line+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", file)
	// CREATE_NO_WINDOW: a console of its own, so chcp changes no other test's code page.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	cmd.Dir = wd
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cmd ran %q: %w: %s", line, err, out)
	}
	var got []string
	for l := range strings.SplitSeq(strings.TrimSuffix(strings.ReplaceAll(string(out), "\r", ""), "\n"), "\n") {
		b, err := hex.DecodeString(l)
		if err != nil {
			t.Fatalf("output line %q is not hex", l)
		}
		got = append(got, string(b))
	}
	return got, nil
}

// runInBatch is readFromBatch of the line QuoteInFile writes for exe and args.
func runInBatch(t *testing.T, exe, page string, args []string) []string {
	t.Helper()
	line, err := shell.QuoteInFile(shell.Cmd, append([]string{exe}, args...))
	if err != nil {
		t.Fatal(err)
	}
	got, err := readFromBatch(t, "", page, line)
	if err != nil {
		t.Error(err)
	}
	return got
}
