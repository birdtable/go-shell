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
	// The program sits where cmd needs quotes to find it, under a name with a % in it.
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
	// read runs line from a batch file under the code page and gives what the program was handed.
	read := func(page, line string) ([]string, error) {
		file := filepath.Join(t.TempDir(), "s.bat")
		if err := os.WriteFile(file, []byte("@echo off\r\nchcp "+page+" >nul\r\n"+line+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", file)
		// CREATE_NO_WINDOW: a console of its own, so chcp changes no other test's code page.
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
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
	run := func(page string, args []string) []string {
		line, err := shell.QuoteInFile(shell.Cmd, append([]string{exe}, args...))
		if err != nil {
			t.Fatal(err)
		}
		got, err := read(page, line)
		if err != nil {
			t.Error(err)
		}
		return got
	}
	// Quote refuses a %, so its program with a space in the path sits in a folder of its own.
	spaced := filepath.Join(t.TempDir(), "a b", "argv.exe")
	program, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(spaced), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spaced, program, 0o700); err != nil {
		t.Fatal(err)
	}
	line, err := shell.Quote(shell.Cmd, []string{spaced, "z"})
	if err != nil {
		t.Fatal(err)
	}
	// Measured: cmd does not start it. A mend of Quote turns this row round.
	if got, err := read("65001", line); err == nil {
		t.Errorf("Quote(Cmd) of a program path with a space started it, %q from %q", got, line)
	}
	for _, a := range inFileArgs() {
		want := []string{a, "z"}
		if got := run("65001", want); !slices.Equal(got, want) {
			t.Errorf("code page 65001: the program got %q, want %q", got, want)
		}
	}
	// cmd cuts a program's name at =, a comma and a semicolon too, so each takes the plain quotes with no space beside it.
	for _, name := range []string{"a=b", "a,b", "a;b"} {
		other := filepath.Join(t.TempDir(), name, "argv.exe")
		if err := os.Mkdir(filepath.Dir(other), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(other, program, 0o700); err != nil {
			t.Fatal(err)
		}
		line, err := shell.QuoteInFile(shell.Cmd, []string{other, "z"})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := read("65001", line); err != nil || !slices.Equal(got, []string{"z"}) {
			t.Errorf("a program in a folder %q: %q, %v from %q, want [\"z\"]", name, got, err, line)
		}
	}
	// The doc's condition, measured: under another code page the same line gives other characters.
	if got := run("437", []string{"é"}); slices.Equal(got, []string{"é"}) {
		t.Errorf("code page 437: the program got %q as written, so the doc's condition is wrong", got)
	}
}
