package shell_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// msysPrefix is what every MSYS line begins with: the assignment Git for Windows reads, then the one MSYS2 reads.
const msysPrefix = "MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' "

// The line Quote writes for MSYS is the two assignments and then the POSIX line, word for word, for the issue's own
// argv, for every argument the POSIX dialect has to carry, and for a first word that holds an =; an empty argv is the empty line, with no prefix.
//
// What it costs when this fails: a fix line pasted into Git Bash reaches a native program with /setowner rewritten
// into a path under the MSYS root, so the step does something other than the fix, or the line is no longer what sh reads as the argv.
func TestQuoteMSYSIsThePOSIXLineBehindTheTwoAssignments(t *testing.T) {
	t.Parallel()
	got, err := shell.Quote(shell.MSYS, []string{"icacls", `C:\w\x`, "/setowner", "*S-1-5-32-544", "/L"})
	if want := `MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' icacls 'C:\w\x' /setowner '*S-1-5-32-544' /L`; err != nil || got != want {
		t.Errorf("Quote(MSYS) = %q, %v; want %q", got, err, want)
	}
	argvs := [][]string{{"a=b", "c=d"}, {"=x"}, {"MSYS_NO_PATHCONV=0", "x"}, {"x"}, {""}}
	for _, a := range nasty() {
		argvs = append(argvs, []string{"prog", a, "z"}, []string{a})
	}
	for _, argv := range argvs {
		posix, err := shell.Quote(shell.POSIX, argv)
		if err != nil {
			t.Fatalf("Quote(POSIX, %q): %v", argv, err)
		}
		if got, err := shell.Quote(shell.MSYS, argv); err != nil || got != msysPrefix+posix {
			t.Errorf("Quote(MSYS, %q) = %q, %v; want the prefix and %q", argv, got, err, posix)
		}
	}
	for _, argv := range [][]string{nil, {}} {
		if got, err := shell.Quote(shell.MSYS, argv); err != nil || got != "" {
			t.Errorf("Quote(MSYS, %q) = %q, %v; want the empty line and no prefix", argv, got, err)
		}
	}
}

// Every refusal of POSIX holds in MSYS, with the same error and the same words, wherever the argument sits, and what POSIX
// passes MSYS passes, a % and a ! among them, which Cmd refuses; a rune of the best-fit table is the one exception (TestQuoteMSYSRefusesEveryRuneOfTheBestFitTable).
//
// What it costs when this fails: a line for Git Bash carries a NUL, a raw newline, a byte that is no UTF-8 or a rune the person
// cannot see, which the POSIX line would have refused, or it refuses a word a POSIX shell carries.
func TestQuoteMSYSRefusesWhatPOSIXRefuses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		arg  string
		want error
	}{
		{"a\x00b", shell.ErrNUL}, {"a\nb", shell.ErrNewline}, {"a\rb", shell.ErrNewline}, {"a\xffb", shell.ErrNotUTF8},
		{"a\tb", shell.ErrControl}, {"a\x1bb", shell.ErrControl}, {"a\u202eb", shell.ErrControl}, {"a\u00a0b", shell.ErrControl}, {"\u0301a", shell.ErrControl}, {"a \u0301", shell.ErrControl},
	} {
		for i, argv := range [][]string{{c.arg, "z"}, {"prog", c.arg}, {"prog", "/x", c.arg}} {
			_, posixErr := shell.Quote(shell.POSIX, argv)
			line, err := shell.Quote(shell.MSYS, argv)
			if line != "" || !errors.Is(err, c.want) || posixErr == nil || err.Error() != posixErr.Error() {
				t.Errorf("Quote(MSYS, %q) = %q, %v; want no line and POSIX's refusal %v", argv, line, err, posixErr)
			}
			if err != nil && !strings.Contains(err.Error(), "argument "+string(rune('0'+i))) {
				t.Errorf("Quote(MSYS, %q) error %q does not name argument %d", argv, err, i)
			}
		}
	}
	for _, a := range []string{"a\uff01b", "a\uff08b", "50%", "hi!", "$x", "`x`", `a b\`, "--%", ""} {
		if line, err := shell.Quote(shell.MSYS, []string{"prog", a}); err != nil || !strings.HasPrefix(line, msysPrefix) {
			t.Errorf("Quote(MSYS, %q) = %q, %v; want a line, as POSIX gives", a, line, err)
		}
	}
}
