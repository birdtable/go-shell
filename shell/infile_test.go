package shell_test

import (
	"errors"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// inFileArgs are the arguments a real shell is asked to give back from a script file, both dialects.
func inFileArgs() []string {
	return []string{"%", "%PATH%", "%1", "%%", "!", "!PATH!", "^", "&", "|", "<>()", `a"b`, `a\`, `a b\`, "", "a b", "#x", "=x", "é 日本", "a\u200bb", "ッ&echo x", "中&echo x"}
}

// What it costs when this fails: a script file runs a program with another argv, or a second command.
func TestQuoteInFileWritesOneLineOfAScript(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		d    shell.Dialect
		argv []string
		want string
	}{
		{shell.Cmd, []string{`C:\x.exe`, "%PATH%", "!"}, `C:\x.exe %%PATH%% !`},
		{shell.Cmd, []string{`C:\a b\100%.exe`, "a b", "&"}, `"C:\a b\100%%.exe" ^"a b^" ^&`},
		// Each of these takes the plain quotes with no space beside it: cmd would cut the name there, or read a label or @.
		{shell.Cmd, []string{`a/argv.exe`, "z"}, `"a/argv.exe" z`},
		{shell.Cmd, []string{`C:\a=b\x.exe`, "z"}, `"C:\a=b\x.exe" z`},
		{shell.Cmd, []string{`C:\a,b\x.exe`, "z"}, `"C:\a,b\x.exe" z`},
		{shell.Cmd, []string{`C:\a;b\x.exe`, "z"}, `"C:\a;b\x.exe" z`},
		{shell.Cmd, []string{"C:\\a\u00a0b\\x.exe", "z"}, "\"C:\\a\u00a0b\\x.exe\" z"},
		{shell.Cmd, []string{":x", "z"}, `":x" z`},
		{shell.Cmd, []string{"@x", "z"}, `"@x" z`},
		{shell.POSIX, []string{"printf", "%s", "a b", "a\u200bb"}, "printf %s 'a b' 'a\u200bb'"},
		{shell.POSIX, nil, ""},
	} {
		if got, err := shell.QuoteInFile(c.d, c.argv); err != nil || got != c.want {
			t.Errorf("QuoteInFile(%v, %q) = %q, %v, want %q", c.d, c.argv, got, err, c.want)
		}
	}
}

// What it costs when this fails: a line end or a control gets into a script file.
func TestQuoteInFileRefuses(t *testing.T) {
	t.Parallel()
	for _, d := range []shell.Dialect{shell.Cmd, shell.POSIX} {
		for a, want := range map[string]error{
			"a\x00": shell.ErrNUL, "a\nb": shell.ErrNewline, "a\rb": shell.ErrNewline, "a\tb": shell.ErrControl,
			"\u200b\x1b": shell.ErrControl, "a\u0085": shell.ErrControl, "a\xff": shell.ErrNotUTF8,
		} {
			if got, err := shell.QuoteInFile(d, []string{"x", a}); got != "" || !errors.Is(err, want) {
				t.Errorf("QuoteInFile(%v, %q) = %q, %v, want %v", d, a, got, err, want)
			}
		}
	}
	if _, err := shell.QuoteInFile(shell.Cmd, []string{"x", "\uff02"}); !errors.Is(err, shell.ErrBestFit) {
		t.Errorf("Cmd with a best-fit rune: %v", err)
	}
	if _, err := shell.QuoteInFile(shell.POSIX, []string{"x", "\uff02"}); err != nil {
		t.Errorf("POSIX with a best-fit rune: %v", err)
	}
	if _, err := shell.QuoteInFile(shell.Cmd, []string{`a"b`, "x"}); !errors.Is(err, shell.ErrCmdChar) {
		t.Errorf("Cmd with a double quote in the first word: %v, want ErrCmdChar", err)
	}
	if _, err := shell.QuoteInFile(shell.POSIX, []string{`a"b`, "x"}); err != nil {
		t.Errorf("POSIX with a double quote in the first word: %v", err)
	}
	for _, d := range []shell.Dialect{0, shell.PowerShell, shell.Windows, shell.MSYS} {
		if _, err := shell.QuoteInFile(d, []string{"x"}); !errors.Is(err, shell.ErrDialect) {
			t.Errorf("QuoteInFile(%v): %v, want ErrDialect", d, err)
		}
	}
}
