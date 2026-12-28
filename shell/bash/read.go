package bash

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Line is what a line writes, each list in the order the reading meets it; what only a later reading of a
// script finds comes last among that script's, not last in the list. An entry says that the line writes it, not that it runs, nor that it takes effect.
//
// The scripts of eval, trap and a shell are read as Commands reads them. In one of zsh, ksh or mksh every
// name, value and text is not known.
//
// An empty list is no proof that the line sets nothing: what an expansion, a file or a program does is not
// seen, nor what a builtin sets of its own, as cd does PWD and OLDPWD, and [[ =~ ]] BASH_REMATCH. A line
// with a carriage return gives the entries of both its readings. Left out too are a name that stands without a value (export a, unset a); assignments inside
// arithmetic; the elements of an array and the single words of a loop, which give one entry with its value
// not known; a[i], [[ a -eq b ]] and the value of a name under -i as arithmetic; a shell's long options; an
// option that an expansion gives wait; and what a script file holds.
type Line struct {
	// Commands are what Commands gives.
	Commands []Command
	// Assignments are the names the line gives a value: with =, +=, a declaration, read, printf -v,
	// getopts, mapfile, readarray, coproc, {name}>file, wait -p, for, select and ${name:=word}.
	Assignments []Assign
	// Arithmetic is the text of each $((…)), $[…], ((…)), part of a for ((…)), word of let and offset or
	// length of a ${…}, as written. Nothing is evaluated: x+1 is a known text, not a known number. A text
	// with a $, a backquote, a quote or a backslash is not known, nor is a word of let with a {, ~, *, ? or [.
	Arithmetic []Text
	// Options are the options the line switches with set and shopt, or starts a shell with.
	Options []Option
}

// Text is a piece of a line: as written, and what it stands for where the line alone gives that.
type Text struct {
	// Written is the piece as the line has it, quotes among it. It is "" for a name that a builtin sets
	// unwritten, as REPLY, and for a value that the line does not write.
	Written string
	value   string
	known   bool
}

// Value is what the text stands for, and false where that is not known. Not known is not an empty value.
// Where quotes hold a name and its value together, as "e=$x", the value's Written is the whole word.
func (t Text) Value() (string, bool) { return t.value, t.known }

// textOf is the Text of written, which stands for value where known is true.
func textOf(written, value string, known bool) Text {
	if !known {
		value = ""
	}
	return Text{Written: written, value: value, known: known}
}

// hide makes t not known.
func (t *Text) hide() { *t = Text{Written: t.Written} }

// Assign is one name the line gives a value.
type Assign struct {
	// Name is not known where it is not written out, and under -n, which makes it stand for another. For an
	// element of an array, as a[1]=x, Name.Written is the element, a[1], and Name.Value gives the array's
	// name, a, which is the name that gets something; the value is not known. A declaration with an option or a
	// name that is not written out may make any name stand for another.
	Name Text
	// Value is not known where the shell expands it or Bash changes it: under -i, -l, -u or -c, given to the
	// name anywhere in the line, for any name once a declaration has an option or a name that is not written
	// out, and for a variable of Bash's own such as RANDOM.
	Value Text
	// Append is true for +=: Value is what is added.
	Append bool
	// Before is true for an assignment that stands before a command.
	Before bool
}

// State says which way an Option is switched.
type State int

const (
	// StateUnknown is an option that may go either way.
	StateUnknown State = iota
	// StateOn switches an option on.
	StateOn
	// StateOff switches an option off.
	StateOff
)

// Option is one option the line switches.
type Option struct {
	// Name is a letter or a long name, as written: x and xtrace are not made one.
	Name  Text
	State State
	// Shopt is true for one of shopt's names, not set's. Behind a word that the line does not show, the name
	// may be one of set's.
	Shopt bool
	// Start is true for an option given to a shell that the line starts.
	Start bool
}

// Read is what one reading of line gives. It refuses what Commands refuses, with the same error. It has
// no answer for zsh, PowerShell or Cmd.
func Read(line string, l Limits) (Line, error) {
	r, err := readLine(line, l)
	if err != nil {
		return Line{}, err
	}
	r.attributed()
	r.found.Commands = r.out
	return r.found, nil
}

// gain adds to r.found what later, found by another reading of the same text, has and r.found has not.
// short makes a piece of the text as that reading has it, and long gives a piece of that reading as the line
// writes it.
func (r *reader) gain(later Line, short, long func(string) string) {
	with := func(as func(string) string) func(Text) Text {
		return func(t Text) Text {
			t.Written = as(t.Written)
			return t
		}
	}
	cut, line := with(short), with(long)
	assign := func(text func(Text) Text) func(Assign) Assign {
		return func(a Assign) Assign {
			a.Name, a.Value = text(a.Name), text(a.Value)
			return a
		}
	}
	option := func(text func(Text) Text) func(Option) Option {
		return func(o Option) Option {
			o.Name = text(o.Name)
			return o
		}
	}
	r.found.Assignments = missing(r.found.Assignments, later.Assignments, assign(cut), assign(line))
	r.found.Arithmetic = missing(r.found.Arithmetic, later.Arithmetic, cut, line)
	r.found.Options = missing(r.found.Options, later.Options, option(cut), option(line))
}

// missing is had with each entry of later that is equal to none of had, neither as cut gives that one nor as
// it is, added as line gives it.
func missing[T comparable](had, later []T, cut, line func(T) T) []T {
	seen := map[T]bool{}
	for _, x := range had {
		seen[x], seen[cut(x)] = true, true
	}
	for _, x := range later {
		if seen[x] {
			continue
		}
		if full := line(x); !seen[full] {
			had = append(had, full)
		}
	}
	return had
}

// ownName says whether name is a variable whose value Bash makes itself, or changes.
func ownName(name string) bool {
	switch name {
	case "_", "BASHPID", "BASH_ARGC", "BASH_ARGV", "BASH_COMMAND", "BASH_LINENO", "BASH_MONOSECONDS",
		"BASH_SOURCE", "BASH_SUBSHELL", "DIRSTACK", "EPOCHREALTIME", "EPOCHSECONDS", "FUNCNAME", "GROUPS",
		"HISTCMD", "LINENO", "OPTIND", "RANDOM", "SECONDS", "SRANDOM":
		return true
	}
	return false
}

// attributed takes from each assignment what an attribute, given anywhere in the line, leaves not known.
func (r *reader) attributed() {
	for i := range r.found.Assignments {
		a := &r.found.Assignments[i]
		name, known := a.Name.Value()
		if known && r.refs[name] {
			a.Name.hide()
			known = false
		}
		if !known || r.changed["*"] || r.changed[name] || ownName(name) {
			a.Value.hide()
		}
	}
}

func (r *reader) assign(a Assign) {
	if r.other {
		a.Name.hide()
		a.Value.hide()
	}
	r.found.Assignments = append(r.found.Assignments, a)
}

// arithmeticText adds written, which the shell evaluates; let is true for a word of let. The shell expands
// that one as any other word, so a brace list, a tilde or a glob may change it.
func (r *reader) arithmeticText(written string, held, let bool) {
	known := !held && !r.other && !strings.ContainsAny(written, "$`'\"\\") && (!let || !strings.ContainsAny(written, "{~*?["))
	r.found.Arithmetic = append(r.found.Arithmetic, textOf(written, written, known))
}

func (r *reader) option(o Option) {
	if r.other {
		o.Name.hide()
		o.State = StateUnknown
	}
	r.found.Options = append(r.found.Options, o)
}

// note adds what the node n of s writes, but what its words say once wrappers are off: see builtin.
func (r *reader) note(s script, n syntax.Node) {
	r.other = s.other
	switch n := n.(type) {
	case *syntax.CallExpr:
		for _, a := range n.Assigns {
			r.assignment(s, a, len(n.Args) > 0, false)
		}
	case *syntax.DeclClause:
		r.noteDeclaration(s, n)
	case *syntax.ForClause:
		if it, ok := n.Loop.(*syntax.WordIter); ok {
			r.loop(s, it)
			// select sets REPLY too.
			if n.Select {
				r.assign(Assign{Name: textOf("", "REPLY", true)})
			}
		}
	case *syntax.CoprocClause:
		r.coproc(s, n)
	case *syntax.Redirect:
		if n.N != nil && strings.HasPrefix(n.N.Value, "{") && !closes(s, n) {
			element := strings.Trim(n.N.Value, "{}")
			name, _, _ := strings.Cut(element, "[")
			r.assign(Assign{Name: textOf(element, name, !s.holds(n.N))})
		}
	case *syntax.ParamExp:
		r.defaulted(s, n)
	}
	_, let := n.(*syntax.LetClause)
	for _, x := range evaluatedAsArithmetic(n) {
		r.arithmeticText(s.text[x.Pos().Offset():x.End().Offset()], s.holds(x), let)
	}
}

// closes says whether d, a redirection of s, only closes the file whose number its {name} holds.
func closes(s script, d *syntax.Redirect) bool {
	if d.Op != syntax.DplIn && d.Op != syntax.DplOut || d.Word == nil {
		return false
	}
	w, err := unquote(s, d.Word)
	return err == nil && w.literal && w.text == "-"
}

// noteDeclaration adds what d assigns, and keeps the attributes it gives.
func (r *reader) noteDeclaration(s script, d *syntax.DeclClause) {
	from := len(r.found.Assignments)
	for _, a := range d.Args {
		r.argument(s, a)
	}
	// An error here is one that the walk gives for this node too.
	if words, err := s.commandWords(d); err == nil && len(words) > 0 {
		r.takeDeclaration(words, from)
	}
}

// takeDeclaration takes in what words, a declaration, does to its own assignments, which start at from, and
// the attributes it gives. A quoted (…) value that Bash may read as the elements of an array is not known.
func (r *reader) takeDeclaration(words []word, from int) {
	if takesCompound(words) {
		for i := from; i < len(r.found.Assignments); i++ {
			a := &r.found.Assignments[i]
			if v, known := a.Value.Value(); known && strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")") {
				a.Value.hide()
			}
		}
	}
	r.attributes(words)
}

// loop adds the one assignment of the name of a for or select, whose words are not taken one by one.
func (r *reader) loop(s script, it *syntax.WordIter) {
	var items string
	if len(it.Items) > 0 {
		items = s.text[it.Items[0].Pos().Offset():it.Items[len(it.Items)-1].End().Offset()]
	}
	r.assign(Assign{Name: textOf(it.Name.Value, it.Name.Value, !s.holds(it.Name)), Value: Text{Written: items}})
}

// coproc adds the two names that c sets: its own, or COPROC, and that name with _PID.
func (r *reader) coproc(s script, c *syntax.CoprocClause) {
	if c.Name == nil {
		r.assign(Assign{Name: textOf("", "COPROC", true)})
		r.assign(Assign{Name: textOf("", "COPROC_PID", true)})
		return
	}
	w, err := unquote(s, c.Name)
	if err != nil {
		return
	}
	r.sets(w)
	// A name that is not known has given its one entry.
	if name, shown := nameOf(w); shown {
		r.assign(Assign{Name: textOf("", name+"_PID", true)})
	}
}

// evaluatedAsArithmetic are the parts of n that Line gives as arithmetic.
func evaluatedAsArithmetic(n syntax.Node) []syntax.ArithmExpr {
	switch n := n.(type) {
	case *syntax.LetClause:
		return n.Exprs
	case *syntax.ParamExp:
		var parts []syntax.ArithmExpr
		if n.Slice != nil {
			parts = []syntax.ArithmExpr{n.Slice.Offset, n.Slice.Length}
		}
		return slices.DeleteFunc(parts, func(x syntax.ArithmExpr) bool { return x == nil })
	case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop:
		return arithmetic(n)
	}
	return nil
}

// defaulted adds the assignment of ${name:=word} and ${name=word}.
func (r *reader) defaulted(s script, p *syntax.ParamExp) {
	if p.Exp == nil || p.Param == nil || p.Exp.Op != syntax.AssignUnset && p.Exp.Op != syntax.AssignUnsetOrNull {
		return
	}
	a := Assign{Name: textOf(p.Param.Value, p.Param.Value, !p.Excl && !s.holds(p))}
	if p.Index != nil {
		end := p.Index.End().Offset()
		end += uint(strings.IndexByte(s.text[end:], ']') + 1)
		a.Name.Written = s.text[p.Param.Pos().Offset():end]
	}
	if p.Exp.Word != nil {
		a.Value.Written = source(s, p.Exp.Word)
	}
	r.assign(a)
}

// assignment adds a, a NAME=value as the parser has it, an argument of a declaration where declared
// is true.
func (r *reader) assignment(s script, a *syntax.Assign, before, declared bool) {
	if a.Name == nil {
		return
	}
	out := Assign{Name: textOf(a.Name.Value, a.Name.Value, !s.holds(a.Name)), Append: a.Append, Before: before}
	if a.Index != nil {
		end := a.End()
		if a.Value != nil {
			end = a.Value.Pos()
		}
		out.Name.Written = strings.TrimRight(s.text[a.Pos().Offset():end.Offset()], "+=")
	}
	switch {
	case a.Array != nil:
		out.Value.Written = source(s, a.Array)
	case a.Value == nil:
		out.Value = textOf("", "", a.Index == nil)
	default:
		w, err := unquote(s, a.Value)
		known := err == nil && a.Index == nil && len(w.expanded) == 0 && !s.holds(a.Value) && !tilde(a.Value) &&
			// A declaration expands a brace list in its arguments; a plain assignment does not.
			(!declared || !w.braced)
		out.Value = textOf(source(s, a.Value), w.text, known)
	}
	r.assign(out)
}

// tilde says whether the value v holds a ~ that the shell expands.
func tilde(v *syntax.Word) bool {
	for i, part := range v.Parts {
		if lit, ok := part.(*syntax.Lit); ok {
			text := strings.ReplaceAll(lit.Value, "\\\n", "")
			if i == 0 && strings.HasPrefix(text, "~") || strings.Contains(text, ":~") {
				return true
			}
		}
	}
	return false
}

// argument adds what a, an argument of a declaration, assigns.
func (r *reader) argument(s script, a *syntax.Assign) {
	switch {
	// A name that stands alone assigns nothing.
	case a.Naked && a.Name != nil:
	case a.Name != nil:
		r.assignment(s, a, false, true)
	default:
		w, err := unquote(s, a.Value)
		if err != nil {
			w = word{written: source(s, a.Value)}
		}
		r.assigned(w, false, false)
	}
}

// asWritten is w as the line has it, or its text where no one word of the line is w.
func (w word) asWritten() string {
	if w.written != "" {
		return w.written
	}
	return w.text
}

// assigned adds what w assigns, a word that a declaration or a wrapper takes as name=value. For env,
// which byEnv is true for, the name is all that stands before the first =.
func (r *reader) assigned(w word, before, byEnv bool) {
	if w.literal && isOption(w) {
		return
	}
	written := w.asWritten()
	name, shown := nameOf(w)
	left, value, has := strings.Cut(w.text, "=")
	// A declaration's = is the first outside brackets, as in a[i=1]=x.
	if at := w.equals(); !byEnv {
		if has = at >= 0; has {
			left, value = w.text[:at], w.text[at+1:]
		}
	}
	// A bare name assigns nothing, but an expansion may give a name and a value.
	if !has && (w.literal || len(w.expanded) == 0) {
		return
	}
	if byEnv {
		shown = (len(w.expanded) == 0 || w.expanded[0].start >= len(left)) && (w.literal || !strings.ContainsAny(left, "{*?[~"))
	}
	if !has || !shown {
		r.assign(Assign{Name: Text{Written: written}, Value: Text{Written: written}, Before: before})
		return
	}
	appends := !byEnv && strings.HasSuffix(left, "+")
	after := written
	if rest, ok := strings.CutPrefix(written, left+"="); ok {
		after = rest
	}
	given := textOf(after, value, w.literal && (byEnv || !strings.Contains(left, "[")))
	written = strings.TrimSuffix(left, "+")
	if byEnv {
		written, name = left, left
	}
	r.assign(Assign{Name: textOf(written, name, true), Value: given, Append: appends, Before: before})
}

// sets adds the name that w gives a builtin, whose value the line does not write.
func (r *reader) sets(w word) {
	name, shown := nameOf(w)
	r.assign(Assign{Name: textOf(w.asWritten(), name, shown)})
}

// attributes keeps the names that words, a declaration, gives an attribute under which Bash changes a
// value or takes the name for another.
func (r *reader) attributes(words []word) {
	// export and readonly give neither.
	gives := words[0].text != "export" && words[0].text != "readonly"
	changes, refers := false, words[0].text == "nameref"
	var names []string
	for _, a := range words[1:] {
		if a.literal && isOption(a) {
			if gives && a.text[0] == '-' {
				changes = changes || strings.ContainsAny(a.text, "iluc")
				refers = refers || strings.Contains(a.text, "n")
			}
			continue
		}
		name, shown := nameOf(a)
		if !shown || hidden(a) && !a.assigns() {
			r.changed["*"] = true
		}
		names = append(names, name)
	}
	for _, name := range names {
		r.changed[name] = r.changed[name] || changes
		r.refs[name] = r.refs[name] || refers
	}
}

// builtin adds what words, a command of s as its wrappers leave it, assigns, evaluates or switches.
func (r *reader) builtin(s script, words []word) {
	r.other = s.other
	args := words[1:]
	switch words[0].text {
	case "declare", "typeset", "local", "export", "readonly", "nameref":
		from := len(r.found.Assignments)
		for _, a := range args {
			r.assigned(a, false, false)
		}
		r.takeDeclaration(words, from)
	case "read":
		r.reads(args)
	case "printf":
		// One word alone is a format, unless it may split into -v and a name.
		if (len(args) > 1 || len(args) == 1 && !args[0].one) && hidesOption(args, valuedOptions("printf")) {
			r.assign(Assign{})
		}
		for _, w := range optionValues(args, 'v', "") {
			r.sets(w)
		}
	case "getopts":
		r.getopts(args)
	case "mapfile", "readarray":
		if given := operands(args, "dnOsuCc"); len(given) > 0 {
			r.sets(given[0])
		} else {
			r.assign(Assign{Name: textOf("", "MAPFILE", true)})
		}
	case "wait":
		for _, w := range optionValues(args, 'p', "") {
			r.sets(w)
		}
	case "let":
		for _, w := range args {
			r.arithmeticText(w.asWritten(), len(w.expanded) > 0, true)
		}
	case "set":
		r.set(args)
	case "shopt":
		r.shopt(args)
	default:
		r.starts(words)
	}
}

// reads adds the names that read sets with args.
func (r *reader) reads(args []word) {
	given := append(operands(args, "adinNptu"), optionValues(args, 'a', "dinNptu")...)
	if hidesOption(args, valuedOptions("read")) {
		r.assign(Assign{})
	}
	if len(given) == 0 {
		r.assign(Assign{Name: textOf("", "REPLY", true)})
	}
	for _, w := range given {
		r.sets(w)
	}
}

// getopts adds the names that getopts sets with args.
func (r *reader) getopts(args []word) {
	given := operands(args, "")
	// A first word that may split may hold the name.
	if len(given) > 0 && !given[0].one {
		r.assign(Assign{})
	}
	if len(given) > 1 {
		// Where the first word may split, any of those behind it may be the name.
		if given[0].one {
			r.sets(given[1])
		} else {
			r.assign(Assign{Name: Text{Written: given[1].asWritten()}})
		}
		r.assign(Assign{Name: textOf("", "OPTARG", true)})
		r.assign(Assign{Name: textOf("", "OPTIND", true)})
	}
}

// optionText is the Text of w where it names an option.
func optionText(w word) Text { return textOf(w.asWritten(), w.text, w.literal) }

// switched is the State that the option word w gives by its first byte.
func switched(w word) State {
	if strings.HasPrefix(w.text, "+") {
		return StateOff
	}
	return StateOn
}

// set adds the options that set switches with args.
func (r *reader) set(args []word) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case hidden(a):
			r.option(Option{Name: Text{Written: a.asWritten()}})
			return
		case a.text == "-":
			r.option(Option{Name: textOf("-", "x", true), State: StateOff})
			r.option(Option{Name: textOf("-", "v", true), State: StateOff})
			return
		// A lone + is an option word with no letters.
		case a.text == "+":
			continue
		case a.text == "--" || len(a.text) < 2 || !isOption(a):
			return
		}
		for _, c := range a.text[1:] {
			if c != 'o' {
				r.option(Option{Name: textOf(a.asWritten(), string(c), true), State: switched(a)})
			} else if i+1 < len(args) && !isOption(args[i+1]) {
				i++
				state := switched(a)
				// A word that the line does not show may be an option of its own, of either sign.
				if hidden(args[i]) {
					state = StateUnknown
				}
				r.option(Option{Name: optionText(args[i]), State: state})
			}
		}
	}
}

// shopt adds the options that shopt switches with args.
func (r *reader) shopt(args []word) {
	on, off, names, unsure := false, false, false, false
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		// A word that the line does not show, with more behind it, may be -s or -u.
		if hidden(a) && !on && !off && i+1 < len(args) {
			unsure = true
			continue
		}
		if !a.literal || len(a.text) < 2 || a.text[0] != '-' {
			break
		}
		if a.text == "--" {
			i++
			break
		}
		on = on || strings.Contains(a.text, "s")
		off = off || strings.Contains(a.text, "u")
		names = names || strings.Contains(a.text, "o")
	}
	if !on && !off && !unsure {
		// Without -s or -u shopt switches nothing.
		if j := slices.IndexFunc(args, hidden); j >= 0 {
			r.option(Option{Name: Text{Written: args[j].asWritten()}, Shopt: !names})
		}
		return
	}
	// With both -s and -u, as with neither behind a word that is not shown, the state is not known.
	state := StateUnknown
	switch {
	case on && !off:
		state = StateOn
	case off && !on:
		state = StateOff
	}
	for _, a := range args[i:] {
		r.option(Option{Name: optionText(a), State: state, Shopt: !names})
	}
}

// starts adds the options that words gives a shell it starts, its option words read as options reads them,
// so that a long option is left out with the word it takes.
func (r *reader) starts(words []word) {
	name, args, ok := shellArgs(words)
	if !ok {
		return
	}
	r.other = r.other || otherShell(words)
	leading := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		if hidden(a) {
			r.option(Option{Name: Text{Written: a.asWritten()}, Start: true})
			return
		}
		if endsOptions(name, a.text) || !optionWord(a.text) {
			return
		}
		var o shellOptions
		n, long := o.word(name, a, args[i+1:], leading)
		dashes := strings.HasPrefix(a.text, "--")
		leading = leading && (long || dashes)
		if long || dashes {
			i += n
			// A word it takes that may split can bring options behind it.
			if n > 0 && i < len(args) && hidden(args[i]) && !args[i].one {
				r.option(Option{Name: Text{Written: args[i].asWritten()}, Start: true})
			}
			continue
		}
		i = r.cluster(name, args, i)
	}
}

// cluster adds the options of args[i], letters of the shell name that the line starts, and gives the index of
// the last word it takes.
func (r *reader) cluster(name string, args []word, i int) int {
	a := args[i]
	_, takeWord := shellLetters(name)
	for _, c := range a.text[1:] {
		switch {
		case strings.ContainsRune(takeWord, c):
			if i+1 >= len(args) {
				continue
			}
			i++
			state := switched(a)
			// A word that may split can bring options of either sign behind it.
			if hidden(args[i]) && !args[i].one {
				state = StateUnknown
			}
			r.option(Option{Name: optionText(args[i]), State: state, Shopt: c == 'O', Start: true})
		case c != 'c' && c != 's':
			r.option(Option{Name: textOf(a.asWritten(), string(c), true), State: switched(a), Start: true})
		}
	}
	return i
}

// otherShell says whether words starts a shell whose assignments and options are not Bash's.
func otherShell(words []word) bool {
	switch knownAs(words[0].text) {
	case "zsh", "ksh", "ksh93", "mksh":
		return true
	}
	return false
}
