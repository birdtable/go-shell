package bash

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

var errRuns = fmt.Errorf("%w: compgen -W, -C and -F, mapfile and readarray -C, jobs -x, fc but to list, hash -p, alias with a = or an expansion, BASH_ALIASES, BASH_CMDS and ! expansion may run what the line does not list; write the command out, a function for an alias, and -- before a word from a variable", ErrUnparsed)

var errSource = fmt.Errorf("%w: . and source of a descriptor run a text as a script that is not read; give the text to bash, or write the commands out", ErrUnparsed)

var errProgram = fmt.Errorf("%w: a command that starts with an extended pattern, as !(cmd), is not read; put a blank behind the ! to negate a subshell", ErrUnparsed)

var errPair = fmt.Errorf("%w: a <( or >( stands unquoted in a ${…} or a =~ pattern, where Bash may run it; quote it if it is text, or run the command in a line before", ErrUnparsed)

// hides is errRuns or errSource where words, a command as its wrappers leave it, is a builtin that may
// run what the line does not list.
func hides(words []word) error {
	args, found := words[1:], false
	switch words[0].text {
	case "compgen":
		const valued = "oAGWFCXPSV"
		found = hidesOption(args, valued) || slices.ContainsFunc([]byte("WCF"), func(c byte) bool { return len(optionValues(args, c, valued)) > 0 })
	case "mapfile", "readarray":
		found = hidesOption(args, valuedOptions(words[0].text)) || len(optionValues(args, 'C', "dnOsuc")) > 0
	case "jobs":
		found = hasOption(args, "x") || actsHidden(args)
	case "fc":
		options := args[:len(args)-len(operands(args, "e"))]
		found = !hasOption(options, "l") || hasOption(options, "es") || slices.ContainsFunc(args, hidden)
	case "hash":
		found = hasOption(args, "p") || actsHidden(args)
	case "set":
		found = expandsBehind(args)
	case "alias":
		found = slices.ContainsFunc(args, func(w word) bool { return !w.literal || strings.Contains(w.text, "=") })
	case ".", "source":
		if descriptor(args) {
			return errSource
		}
	}
	if found {
		return errRuns
	}
	return nil
}

// actsHidden says whether args, up to the first operand, hold a word that may be an option that the line
// does not show, with a word to act on.
func actsHidden(args []word) bool {
	for i, w := range args {
		if hidden(w) {
			return !w.one || i+1 < len(args)
		}
		if w.text == "--" || !isOption(w) {
			break
		}
	}
	return false
}

// expandsBehind says whether args, those of set, write -H or -o histexpand in or behind a word that the
// line does not show, where set reads no further.
func expandsBehind(args []word) bool {
	i := slices.IndexFunc(args, hidden)
	if i < 0 || slices.ContainsFunc(args[:i], func(w word) bool { return w.text == "--" }) {
		return false
	}
	for ; i < len(args); i++ {
		if !hidden(args[i]) {
			continue
		}
		shown := args[i].text
		if len(args[i].expanded) > 0 {
			shown = shown[:args[i].expanded[0].start]
		}
		// The hidden word may be the -o that takes the next, and set reads on behind that.
		var behind reader
		behind.set(args[i+1:])
		if i+1 < len(args) && !isOption(args[i+1]) {
			behind.set(args[i+2:])
		}
		if strings.HasPrefix(shown, "-") && strings.Contains(shown, "H") || i+1 < len(args) && args[i+1].text == "histexpand" || runsLater(behind.found) != nil {
			return true
		}
	}
	return false
}

// descriptor says whether args, those of . or source, name a descriptor of the shell as the file.
func descriptor(args []word) bool {
	if len(args) > 1 && args[0].text == "-p" {
		args = args[2:]
	}
	if len(args) > 0 && args[0].text == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return false
	}
	file := path.Clean(args[0].text)
	return slices.Contains([]string{"/dev/stdin", "/dev/stdout", "/dev/stderr"}, file) || slices.ContainsFunc([]string{"/dev/fd/", "/proc/self/fd/", "/proc/thread-self/fd/"}, func(d string) bool { return strings.HasPrefix(file, d) })
}

// runsLater is errRuns for ! expansion switched on, and for BASH_ALIASES, BASH_CMDS and SHELLOPTS.
func runsLater(found Line) error {
	for _, o := range found.Options {
		if name, known := o.Name.Value(); known && o.State != StateOff && (name == "histexpand" || name == "H" && !o.Shopt) {
			return errRuns
		}
	}
	for _, a := range found.Assignments {
		name, _ := a.Name.Value()
		value, _ := a.Value.Value()
		if name == "BASH_ALIASES" || name == "BASH_CMDS" || name == "SHELLOPTS" && strings.Contains(value+" "+a.Value.Written, "histexpand") {
			return errRuns
		}
	}
	return nil
}

// escape matches a backslash with the byte it stands before.
var escape = regexp.MustCompile(`(?s)\\.`)

// holdsPair says whether w, a word of a ${…} or a =~ pattern, holds a <( or >( that the parser keeps as
// plain text and no backslash escapes, joined lines closed.
func holdsPair(w *syntax.Word) bool {
	if w == nil {
		return false
	}
	var b strings.Builder
	for _, p := range w.Parts {
		if lit, ok := p.(*syntax.Lit); ok {
			b.WriteString(lit.Value)
		} else {
			b.WriteByte(0)
		}
	}
	text := escape.ReplaceAllStringFunc(b.String(), func(e string) string {
		if e == "\\\n" {
			return ""
		}
		return "\x00"
	})
	return strings.Contains(text, "<(") || strings.Contains(text, ">(")
}

// keepsPair says whether n is a ${…} or a =~ with a <( or >( that the parser keeps as plain text.
func keepsPair(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.ParamExp:
		return n.Exp != nil && holdsPair(n.Exp.Word) || n.Repl != nil && (holdsPair(n.Repl.Orig) || holdsPair(n.Repl.With))
	case *syntax.BinaryTest:
		y, ok := n.Y.(*syntax.Word)
		return ok && n.Op == syntax.TsReMatch && holdsPair(y)
	}
	return false
}

// callWords are the words of c, unquoted, behind timed. A program word that starts with an extended
// pattern is errProgram: Bash may read !(cmd) as a subshell that it negates.
func (s script) callWords(timed []word, c *syntax.CallExpr) ([]word, error) {
	if _, ok := c.Args[0].Parts[0].(*syntax.ExtGlob); ok {
		return nil, errProgram
	}
	words := slices.Clone(timed)
	for _, a := range c.Args {
		w, err := unquote(s, a)
		if err != nil {
			return nil, err
		}
		words = append(words, w)
	}
	return words, nil
}
