package bash

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// wrapper is how a program that runs the command after it reads its own options.
type wrapper struct {
	// flags are the short options that take no value, valued those that take one.
	flags, valued string
	// long are the long options, each true when it takes a value.
	long map[string]bool
	// strict refuses an option that is not listed: it may take the next word as its value.
	strict bool
	// closed refuses a long option that is not listed, a shortened one among them, which GNU
	// programs take for the whole name.
	closed bool
	// skip is how many words stand between the options and the command.
	skip int
}

// longOptions maps each name of flags to false and each of valued to true.
func longOptions(flags, valued string) map[string]bool {
	m := map[string]bool{}
	for f := range strings.FieldsSeq(flags) {
		m[f] = false
	}
	for v := range strings.FieldsSeq(valued) {
		m[v] = true
	}
	return m
}

// wrapperNamed is the wrapper whose program name is name.
func wrapperNamed(name string) (wrapper, bool) {
	switch name {
	case "command", "builtin", "nohup":
		return wrapper{}, true
	case "exec":
		return wrapper{valued: "a"}, true
	case "time":
		return wrapper{
			valued: "of", closed: true,
			long: longOptions("append portability verbose quiet help version", "output format"),
		}, true
	case "nice":
		return wrapper{valued: "n", closed: true, long: longOptions("help version", "adjustment")}, true
	case "timeout":
		return wrapper{
			valued: "sk", closed: true, skip: 1,
			long: longOptions("foreground preserve-status verbose help version", "signal kill-after"),
		}, true
	case "env":
		return wrapper{
			flags: "i0v", valued: "uCS", strict: true,
			long: longOptions("ignore-environment null debug block-signal default-signal ignore-signal "+
				"list-signal-handling help version", "unset chdir split-string"),
		}, true
	case "sudo":
		return wrapper{
			flags: "ABbEeHiKklNnPSsVv", valued: "ughpCDRrtTU", strict: true,
			long: longOptions("askpass background bell preserve-env edit set-home help login remove-timestamp "+
				"reset-timestamp list no-update non-interactive preserve-groups stdin shell version validate",
				"user group host prompt close-from chdir chroot role type command-timeout other-user"),
		}, true
	case "doas":
		return wrapper{flags: "Lns", valued: "uaC", strict: true}, true
	}
	return wrapper{}, false
}

// knownAs is the name a program is known by, from the text of the word that names it: what follows the
// last /, \ or :, without the dots and spaces it ends in, which Windows drops, then without one .exe,
// in any case. It is "" for eval, trap, exec and builtin written in any other way than the shell's
// own: those are the shell's, and no file has their part.
func knownAs(text string) string {
	name := strings.TrimRight(text[strings.LastIndexAny(text, `/\:`)+1:], ". ")
	// ToLower takes the Kelvin sign to k but leaves ſ, which macOS's file system reads as s.
	name = strings.TrimSuffix(strings.ReplaceAll(strings.ToLower(name), "ſ", "s"), ".exe")
	switch name {
	case "eval", "trap", "exec", "builtin":
		if path.Base(text) != name {
			return ""
		}
	}
	return name
}

// unwrap takes the wrappers off words, each with its options and the assignments after it, and
// leaves the command they run, with an entry for each thing it took off, in order. words is not
// empty, and neither is the command: a wrapper with no command after it stays, with no entry.
func (r *reader) unwrap(words []word) ([]word, []Prefix, error) {
	var taken []Prefix
	// named is true once command only asks what a name stands for.
	named := false
	for {
		name := knownAs(words[0].text)
		w, ok := wrapperNamed(name)
		if !ok {
			if err := hides(words); err != nil && !named {
				return words, taken, err
			}
			return words, taken, evaluates(words)
		}
		off, rest, err := r.after(name, w, words)
		if err != nil {
			return nil, nil, err
		}
		named = named || asksName(name, off)
		entries := []Prefix{prefix(Wrapper, off...)}
		// env takes any word with = as a variable; sudo and the rest take a shell's names.
		var given []word
		for len(rest) > 0 && (isAssignment(rest[0].text) || (name == "env" && strings.Contains(rest[0].text, "="))) {
			entries = append(entries, prefix(Assignment, rest[0]))
			given = append(given, rest[0])
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return words, taken, nil
		}
		for _, w := range given {
			r.assigned(w, true, name == "env")
			r.later.found = r.later.found.or(held(w))
		}
		taken = append(taken, entries...)
		words = rest
	}
}

// asksName says whether off, what was taken off for the wrapper name, has command only ask for a name.
func asksName(name string, off []word) bool {
	return name == "command" && slices.ContainsFunc(off[1:], func(o word) bool {
		return o.literal && isOption(o) && strings.ContainsAny(o.text, "vV")
	})
}

// option is one option word as a wrapper reads it.
type option struct {
	// split is true for env's -S, whose value is more words.
	split bool
	value word
	// next is the index of the word after the option and its value.
	next int
}

// after splits words, the wrapper name's own command: off is the name, its options and what it
// skips, and rest the words that follow them.
func (r *reader) after(name string, w wrapper, words []word) (off, rest []word, err error) {
	// kept are the options that stood before an -S, whose words take their place.
	var kept []word
	i, ran := 1, false
	for i < len(words) {
		a := words[i].text
		if a == "--" {
			i++
			break
		}
		var passed bool
		if passed, ran = passes(name, words[i], ran); passed {
			i++
			continue
		}
		if len(a) < 2 || a[0] != '-' {
			break
		}
		o, err := w.option(name, words, i)
		if err != nil {
			return nil, nil, err
		}
		at := i
		i = o.next
		if !o.split {
			continue
		}
		// The words after the option are copied below, so they are paid for too: a line of many -S
		// would otherwise cost the square of its length.
		if err := r.spend(len(o.value.text) + len(words) - i); err != nil {
			return nil, nil, err
		}
		more, err := splitString(o.value)
		if err != nil {
			return nil, nil, err
		}
		kept = append(kept, words[1:at]...)
		// The short options before S in its own word, as -i in -iS, stay options.
		if a := words[at].text; !strings.HasPrefix(a, "--") && strings.IndexByte(a, 'S') > 1 {
			kept = append(kept, word{text: a[:strings.IndexByte(a, 'S')], literal: words[at].literal})
		}
		// The words of -S stand where the option stood, and env reads on from the first.
		words = slices.Concat(words[:1], more, words[min(i, len(words)):])
		i = 1
	}
	end := min(i+w.skip, len(words))
	return slices.Concat(words[:1], kept, words[1:end]), words[end:], nil
}

// passes says whether name passes over w, env's - or once sudo's run, and whether run was passed.
// Windows' sudo has run. It is taken off on every system: we do not know where the line runs.
func passes(name string, w word, ran bool) (bool, bool) {
	if name == "sudo" && w.text == "run" && w.literal && !ran {
		return true, true
	}
	return name == "env" && w.text == "-", ran
}

// option reads the option word words[i] of the wrapper name.
func (w wrapper) option(name string, words []word, i int) (option, error) {
	a := words[i].text
	if long, ok := strings.CutPrefix(a, "--"); ok {
		key, value, joined := strings.Cut(long, "=")
		valued, known := w.long[key]
		if !known && (w.strict || w.closed) {
			return option{}, unknown(name, "--"+key)
		}
		o := option{split: key == "split-string" && name == "env", next: i + 1}
		switch {
		case joined:
			o.value = word{text: value, literal: words[i].literal, expanded: words[i].expanded}.whole()
		case valued && i+1 < len(words):
			o.value, o.next = words[i+1], i+2
		}
		return o, nil
	}
	for j := 1; j < len(a); j++ {
		c := a[j]
		if strings.IndexByte(w.valued, c) >= 0 {
			o := option{split: c == 'S' && name == "env", next: i + 1}
			switch {
			case j+1 < len(a):
				o.value = word{text: a[j+1:], literal: words[i].literal, expanded: words[i].expanded}.whole()
			case i+1 < len(words):
				o.value, o.next = words[i+1], i+2
			}
			return o, nil
		}
		if w.strict && strings.IndexByte(w.flags, c) < 0 {
			return option{}, unknown(name, "-"+string(rune(c)))
		}
	}
	return option{next: i + 1}, nil
}

func unknown(name, opt string) error {
	return fmt.Errorf("%w: %s has no known option %s", ErrUnparsed, name, opt)
}

// isAssignment says whether s is a shell's name, an equals sign and a value.
func isAssignment(s string) bool {
	name, _, ok := strings.Cut(s, "=")
	if !ok || name == "" {
		return false
	}
	for i, c := range name {
		letter := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}
