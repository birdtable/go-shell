package shell

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// QuoteInFile is argv as one line of a script file that the shell of d reads: Cmd or POSIX. Any other Dialect is
// ErrDialect. No person reads such a line, so a rune that does not show as itself passes, where Quote refuses it.
// Every argument is refused with a NUL (ErrNUL), a raw newline or carriage return (ErrNewline), a control
// (unicode.IsControl, ErrControl) or bytes that are not valid UTF-8 (ErrNotUTF8), and in Cmd with a rune Windows
// best-fit turns into a quote, a backslash or a space (ErrBestFit). An empty argv is "".
//
// In POSIX the line is a line of an sh script.
//
// In Cmd it is a line of a batch file, read with delayed expansion off, that starts a native program: % is written
// %% and ! stands as it is. Three lines are not covered: one behind call, which cmd expands twice; the body of a for;
// and one whose program is a .cmd or .bat file. cmd reads a batch file in the console's code page. An argument with a
// character outside ASCII is given back only where cmd reads the file in code page 65001 (under 437, é arrived as two
// other characters); in any other, the line may also end a word elsewhere, so the caller sets 65001 before the line or
// passes ASCII alone.
func QuoteInFile(d Dialect, argv []string) (string, error) {
	if d != Cmd && d != POSIX {
		return "", fmt.Errorf("%w: QuoteInFile has two, cmd and posix", ErrDialect)
	}
	words := make([]string, len(argv))
	for i, a := range argv {
		if err := refuseInFile(d, a); err != nil {
			return "", fmt.Errorf("shell: argument %d %w", i, err)
		}
		words[i] = wordInFile(d, a, i == 0)
	}
	return strings.Join(words, " "), nil
}

func refuseInFile(d Dialect, a string) error {
	control := strings.IndexFunc(a, unicode.IsControl)
	switch {
	case strings.IndexByte(a, 0) >= 0:
		return ErrNUL
	case !utf8.ValidString(a):
		return notUTF8(a)
	case strings.ContainsAny(a, "\n\r"):
		return ErrNewline
	case control >= 0:
		r, _ := utf8.DecodeRuneInString(a[control:])
		return fmt.Errorf("%w (U+%04X)", ErrControl, r)
	case d == Cmd && bestFit(a) != 0:
		return bestFitError(a)
	}
	return nil
}

// wordInFile is word, as a script file needs it. In a batch file % is doubled. A first word that cmd would cut at a
// space, =, a comma or a semicolon, or read as a label or @, is in plain quotes: the carets of an argument's quotes
// keep cmd from seeing a quoted region, and it has to see one to find the program.
func wordInFile(d Dialect, a string, first bool) string {
	if d == POSIX {
		return word(d, a, first)
	}
	if first && !strings.Contains(a, `"`) && (strings.ContainsAny(a, " =,;") || strings.HasPrefix(a, ":") || strings.HasPrefix(a, "@")) {
		return `"` + strings.ReplaceAll(a, "%", "%%") + `"`
	}
	return strings.ReplaceAll(word(d, a, first), "%", "%%")
}
