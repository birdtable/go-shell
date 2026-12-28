package bash

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// unsure is the error of these forms in file, the parse of s: a comment that ends in a backslash, after
// which the parser reads on in the same command, and a here-document that ends refuses. Bash reads on
// after such a comment's line. last is as ends gives it.
func (s script) unsure(file *syntax.File) (last int, later []overrun, err error) {
	docs, commented, err := s.hereDocs(file)
	if err != nil {
		return 0, nil, err
	}
	return s.ends(docs, commented)
}

// parsedDoc is a here-document of a script, as the parser has it.
type parsedDoc struct {
	r *syntax.Redirect
	// inside is set for one in a substitution, and backquoted for one in backquotes at any depth.
	inside, backquoted bool
	// around are the substitutions it is in.
	around []substitution
	// elsewhere is set where a node around it is not one that reads allows.
	elsewhere bool
	// nested is set for one in a substitution in the body of another here-document.
	nested bool
}

// hereDocs is the here-documents of file in the order of their words and the substitutions to count
// for a comment in them, or the error of a comment in it that ends in a backslash.
func (s script) hereDocs(file *syntax.File) ([]parsedDoc, []substitution, error) {
	var docs []parsedDoc
	var commented []substitution
	var err error
	// around are the nodes that hold the one visited, and it.
	var around []syntax.Node
	// read are the patterns whose quoted text arithmetic leaves as text.
	read := map[*syntax.Word]bool{}
	// ends are where the parts of words end, and hashes where comments start.
	ends, hashes := map[uint]bool{}, []uint{}
	syntax.Walk(file, func(n syntax.Node) bool {
		if n == nil {
			around = around[:len(around)-1]
			return true
		}
		around = append(around, n)
		if _, part := n.(syntax.WordPart); part {
			ends[n.End().Offset()] = true
		}
		passes := passesPatterns(around)
		for _, x := range arithmetic(n) {
			if quotesExpansion(x, passes, subscript(n, x), read) || s.pairs(n, x) {
				err = errArithmetic
			}
		}
		switch n := n.(type) {
		case *syntax.Comment:
			hashes = append(hashes, n.Hash.Offset())
			commented = append(commented, s.countedAround(around, int(n.Hash.Offset()))...)
			line, _, _ := strings.Cut(s.text[n.Hash.Offset():], "\n")
			if strings.HasSuffix(strings.TrimRight(line, "\r"), `\`) {
				err = fmt.Errorf("%w: a comment ends in a backslash", ErrUnparsed)
			}
		case *syntax.SglQuoted:
			err = cmp.Or(singleRuns(n, around, read), err)
		case *syntax.ParamExp:
			err = cmp.Or(replaceRuns(n), err)
		case *syntax.Redirect:
			if n.Op == syntax.Hdoc || n.Op == syntax.DashHdoc {
				docs = append(docs, inSubstitutions(n, around))
			}
		}
		return true
	})
	if e := s.hashAfterPart(hashes, ends); e != nil {
		err = e
	}
	// Bash reads them in the order of their words, which the walk does not keep.
	slices.SortFunc(docs, func(a, b parsedDoc) int { return cmp.Compare(a.r.Word.End().Offset(), b.r.Word.End().Offset()) })
	return docs, commented, err
}

// countedAround is the substitutions among around that are counted for the comment whose # is at at, each
// marked as such: those in "…", each <( and >(, and, where an operator stands right before the #, each $(.
func (s script) countedAround(around []syntax.Node, at int) []substitution {
	before := joinedBefore(s.text, at)
	glued := before != "" && strings.IndexByte(";&|()<>", before[len(before)-1]) >= 0
	var counted []substitution
	for _, in := range inSubstitutions(nil, around).around {
		if in.quoted || in.process || glued && strings.HasSuffix(s.text[:in.open], "$(") {
			in.comment = true
			counted = append(counted, in)
		}
	}
	return counted
}

// singleRuns is the error of n, a '…' or a $'…' inside around, where what it holds may run. read are
// the patterns whose quoted text arithmetic leaves as text.
func singleRuns(n *syntax.SglQuoted, around []syntax.Node, read map[*syntax.Word]bool) error {
	if runsInSubstitution(n, around) {
		return fmt.Errorf("%w: a $'…' with a $(, ${, $[ or backquote, or an escape that may stand for one, in a substitution in a quoted ${…} or in a here-document; set it in a variable in a line before", ErrUnparsed)
	}
	inPattern := slices.ContainsFunc(around, func(a syntax.Node) bool {
		w, ok := a.(*syntax.Word)
		return ok && read[w]
	})
	if !inPattern && runsInQuotes(n, around) {
		return fmt.Errorf("%w: a '…' with a $(, ${, $[ or backquote in a quoted ${…}, or a $'…' with an escape that may stand for one; write the default without the single quotes, or set it in a line before", ErrUnparsed)
	}
	return nil
}

// hashAfterPart is the error of a comment of s, its # at one of hashes, that starts where one of ends
// is, the ends of the parts of words.
func (s script) hashAfterPart(hashes []uint, ends map[uint]bool) error {
	for _, at := range hashes {
		// = is no metacharacter, so a # right after it is more of the word: the parser reads a comment there
		// after the = of an element of a=(…).
		if strings.HasSuffix(joinedBefore(s.text, int(at)), "=") {
			return errGluedHash
		}
		if strings.HasSuffix(joinedBefore(s.text, int(at)), "$(") {
			return errOpeningHash
		}
		// Bash takes a # that follows a word with no blank as more of the word.
		// The parser may put the end of a part among the joined lines that follow it.
		for end := len(joinedBefore(s.text, int(at))); end <= int(at); end++ {
			if ends[uint(end)] {
				return errGluedHash
			}
		}
	}
	return nil
}

// joinedBefore is text up to at, without the backslashes and newlines that join its last line to
// what stands at at. A backslash that another one escapes joins nothing.
func joinedBefore(text string, at int) string {
	before := text[:at]
	for strings.HasSuffix(before, "\\\n") {
		line := before[:len(before)-1]
		if (len(line)-len(strings.TrimRight(line, `\`)))%2 == 0 {
			break
		}
		before = before[:len(before)-len("\\\n")]
	}
	return before
}

// arithmetic are the parts of n that Bash evaluates as arithmetic, a subscript among them.
func arithmetic(n syntax.Node) []syntax.ArithmExpr {
	var parts []syntax.ArithmExpr
	switch n := n.(type) {
	case *syntax.ArithmExp:
		parts = []syntax.ArithmExpr{n.X}
	case *syntax.ArithmCmd:
		parts = []syntax.ArithmExpr{n.X}
	case *syntax.CStyleLoop:
		parts = []syntax.ArithmExpr{n.Init, n.Cond, n.Post}
	case *syntax.ParamExp:
		parts = []syntax.ArithmExpr{n.Index}
		if n.Slice != nil {
			parts = append(parts, n.Slice.Offset, n.Slice.Length)
		}
	case *syntax.ArrayElem:
		parts = []syntax.ArithmExpr{n.Index}
	case *syntax.Assign:
		parts = []syntax.ArithmExpr{n.Index}
	}
	return slices.DeleteFunc(parts, func(x syntax.ArithmExpr) bool { return x == nil })
}

var errOpeningHash = fmt.Errorf("%w: a $( with a # right after it; put a blank or a line end after the $(", ErrUnparsed)

var errGluedHash = fmt.Errorf("%w: a # right after a quoted part, a substitution or the = of an array element is read as a comment; write a blank before the #, or quote it", ErrUnparsed)

var errArithmetic = fmt.Errorf("%w: arithmetic or a subscript has a quoted or escaped $ or backquote, or a <( or >( that is quoted or in a […]; set it in a variable in a line before, a key too: then m[\"$k\"], and write a comparison with blanks, as in i < (n+1)", ErrUnparsed)

var errQuotedSlash = fmt.Errorf("%w: a ${…/…} has a quoted or escaped $ or backquote after a / in quotes in its pattern; set that text in a variable in a line before", ErrUnparsed)

var errReplaceEscape = fmt.Errorf("%w: a ${…/…} has a $'…' with an escape that is not read; write the character itself", ErrUnparsed)

// replaceRuns is the error of p, a ${…}, where what its / or // holds may run.
func replaceRuns(p *syntax.ParamExp) error {
	if p.Repl == nil {
		return nil
	}
	switch found, unread := expansionAfterSlash(p.Repl); {
	case unread:
		return errReplaceEscape
	case found:
		return errQuotedSlash
	}
	return nil
}

// expansionAfterSlash says whether r holds a $ or a backquote as text, quoted or escaped, anywhere after
// a / that is in quotes in its pattern, and whether it holds a $'…' with an escape that is not read.
func expansionAfterSlash(r *syntax.Replace) (found, unread bool) {
	slash, depth := false, 0
	// name is the name of the parameter last met, which is $ in $$.
	var name *syntax.Lit
	text := func(t string) {
		if i := strings.IndexByte(t, '/'); !slash && i >= 0 {
			slash, t = true, t[i+1:]
		}
		found = found || slash && strings.ContainsAny(t, "$`")
	}
	var visit func(n syntax.Node) bool
	visit = func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return false
		case *syntax.ParamExp:
			name = n.Param
		case *syntax.DblQuoted:
			depth++
			for _, part := range n.Parts {
				syntax.Walk(part, visit)
			}
			depth--
			return false
		case *syntax.SglQuoted:
			t, err := quoted(n)
			unread = unread || err != nil
			text(t)
		case *syntax.Lit:
			switch {
			case n == name:
			case depth > 0:
				text(n.Value)
			default:
				found = found || slash && (strings.Contains(n.Value, `\$`) || strings.Contains(n.Value, "\\`"))
			}
		}
		return true
	}
	if r.Orig != nil {
		syntax.Walk(r.Orig, visit)
	}
	// The replacement counts from its start once the pattern has such a /.
	if slash && r.With != nil {
		syntax.Walk(r.With, visit)
	}
	return found, unread
}

// quotesExpansion says whether x holds a $ or a backquote as text, quoted or escaped, or a
// $'…' with an escape: Bash may take the quoting off and then run what x holds. Where passes is set, the
// textPattern of a ${…} of x that is in no other one is passed over, and added to read; subscript says
// that x is one.
func quotesExpansion(x syntax.ArithmExpr, passes, subscript bool, read map[*syntax.Word]bool) bool {
	found := false
	// name is the name of the parameter last met, which is $ in $$.
	var name *syntax.Lit
	// outer is where the last ${…} that is in no other one ends.
	var outer uint
	syntax.Walk(x, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return false
		case *syntax.ArithmExp:
			// No pattern inside a $[…] is passed over, whatever holds it.
			if n.Bracket {
				outer = max(outer, n.End().Offset())
			}
		case *syntax.ParamExp:
			name = n.Param
			if passes && n.Pos().Offset() >= outer {
				outer = n.End().Offset()
				if w := textPattern(n, subscript); w != nil {
					read[w] = true
				}
			}
		case *syntax.Word:
			return !found && !read[n]
		case *syntax.Lit:
			found = found || n != name && strings.ContainsAny(n.Value, "$`")
		case *syntax.SglQuoted:
			found = found || strings.ContainsAny(n.Value, "$`") || n.Dollar && strings.Contains(n.Value, `\`)
		}
		return !found
	})
	return found
}

// passesPatterns says whether the last of around holds arithmetic in which the quoted text of a pattern
// stays text: a $((…)), a subscript of a parameter or of an assignment, or the offset or length of a ${…},
// in no other ${…}.
func passesPatterns(around []syntax.Node) bool {
	switch n := around[len(around)-1].(type) {
	case *syntax.ArithmExp:
		if n.Bracket {
			return false
		}
	case *syntax.ParamExp, *syntax.Assign:
	default:
		return false
	}
	return !slices.ContainsFunc(around[:len(around)-1], func(a syntax.Node) bool {
		_, ok := a.(*syntax.ParamExp)
		return ok
	})
}

// subscript says whether x, a part of n, is the subscript of an assignment or of a parameter.
func subscript(n syntax.Node, x syntax.ArithmExpr) bool {
	switch n := n.(type) {
	case *syntax.Assign:
		return x == n.Index
	case *syntax.ParamExp:
		return x == n.Index
	default:
		return false
	}
}

// textPattern is the pattern of p's #, ##, %, %%, / or // where it is made of plain text, '…' and "…"
// alone, none of them with a }, and each $ and backquote outside '…' has a backslash before it; else nil.
// It is nil too for a / or // pattern with a / in a quoted part, and in a subscript for a pattern with a
// , anywhere in it.
func textPattern(p *syntax.ParamExp, subscript bool) *syntax.Word {
	var w *syntax.Word
	switch {
	case p.Repl != nil:
		w = p.Repl.Orig
	case p.Exp != nil:
		switch p.Exp.Op {
		case syntax.RemSmallPrefix, syntax.RemLargePrefix, syntax.RemSmallSuffix, syntax.RemLargeSuffix:
			w = p.Exp.Word
		default:
		}
	}
	if w == nil {
		return nil
	}
	anywhere := "}"
	if subscript {
		anywhere += ","
	}
	quoted := anywhere
	if p.Repl != nil {
		quoted += "/"
	}
	for _, part := range w.Parts {
		if !textPart(part, anywhere, quoted) {
			return nil
		}
	}
	return w
}

// textPart says whether part of a pattern is plain text with no byte of anywhere, or '…' or "…" with
// none of quoted, and holds no $ or backquote that runs.
func textPart(part syntax.WordPart, anywhere, quoted string) bool {
	text := func(part syntax.WordPart, not string) bool {
		l, ok := part.(*syntax.Lit)
		return ok && !strings.ContainsAny(l.Value, not) && !unescapedExpansion(l.Value)
	}
	switch q := part.(type) {
	case *syntax.SglQuoted:
		return !q.Dollar && !strings.ContainsAny(q.Value, quoted)
	case *syntax.DblQuoted:
		return !q.Dollar && !slices.ContainsFunc(q.Parts, func(p syntax.WordPart) bool { return !text(p, quoted) })
	default:
		return text(part, anywhere)
	}
}

// unescapedExpansion says whether t holds a $ or a backquote that no backslash takes.
func unescapedExpansion(t string) bool {
	for i := 0; i < len(t); i++ {
		switch t[i] {
		case '\\':
			i++
		case '$', '`':
			return true
		}
	}
	return false
}

// runsInQuotes says whether q, the last of around, may be no quoting to Bash, so that it runs what q
// holds: q is in a ${…} that is in "…", in the lines of a here-document or in arithmetic, or is in the
// offset or length of one.
func runsInQuotes(q *syntax.SglQuoted, around []syntax.Node) bool {
	if !startsCommand(q) {
		return false
	}
	// quoted is set where '…' in a ${…} does not quote, and runs where q is in such a one.
	quoted, runs := false, false
	for i, a := range around[:len(around)-1] {
		switch a := a.(type) {
		case *syntax.DblQuoted, *syntax.ArithmExp:
			quoted = true
		case *syntax.Redirect:
			quoted = quoted || a.Hdoc != nil && around[i+1] == syntax.Node(a.Hdoc)
		case *syntax.ParamExp:
			runs = runs || quoted || a.Slice != nil && slices.Contains([]syntax.Node{a.Slice.Offset, a.Slice.Length}, around[i+1])
		case *syntax.CmdSubst, *syntax.ProcSubst:
			quoted, runs = false, false
		}
	}
	return runs
}

// runsInSubstitution says whether q, the last of around, is a $'…' that Bash may end elsewhere and so run
// what it holds: it is in a substitution that is in a ${…} in "…" or in the lines of a here-document.
func runsInSubstitution(q *syntax.SglQuoted, around []syntax.Node) bool {
	if !q.Dollar || !startsCommand(q) {
		return false
	}
	// quoted is set in "…" and body in the lines of a here-document, param in a ${…} in either.
	quoted, body, param := false, false, false
	for i, a := range around[:len(around)-1] {
		switch a := a.(type) {
		case *syntax.DblQuoted:
			quoted = true
		case *syntax.Redirect:
			body = body || a.Hdoc != nil && around[i+1] == syntax.Node(a.Hdoc)
		case *syntax.ParamExp:
			param = param || quoted
		case *syntax.CmdSubst, *syntax.ProcSubst:
			if param || body {
				return true
			}
			quoted = false
		}
	}
	return false
}

// startsCommand says whether q holds what can run a command where q is not quoting: a $(, ${, $[ or
// backquote, with each backslash and newline taken out, or in $'…' an escape that may stand for one.
func startsCommand(q *syntax.SglQuoted) bool {
	text := strings.ReplaceAll(q.Value, "\\\n", "")
	if strings.Contains(text, "`") || strings.Contains(text, "$(") || strings.Contains(text, "${") || strings.Contains(text, "$[") {
		return true
	}
	for i := 0; q.Dollar && i+1 < len(text); i++ {
		if text[i] == '\\' && strings.IndexByte("xuU01234567c", text[i+1]) >= 0 {
			return true
		}
	}
	return false
}

// inSubstitutions is r with what the nodes around it say of it.
func inSubstitutions(r *syntax.Redirect, around []syntax.Node) parsedDoc {
	d := parsedDoc{r: r}
	// quoted is set from a "…" to the next substitution in it.
	quoted := false
	for i, a := range around {
		d.elsewhere = d.elsewhere || (i+1 < len(around) && !reads(a, around[i+1]))
		switch a := a.(type) {
		case *syntax.DblQuoted:
			quoted = true
		case *syntax.Redirect:
			if i+1 < len(around) && a.Hdoc != nil && around[i+1] == syntax.Node(a.Hdoc) {
				d.nested = true
			}
		case *syntax.CmdSubst:
			d.inside, d.backquoted = true, d.backquoted || a.Backquotes
			in := substitution{open: int(a.Left.Offset()) + len("$("), shut: int(a.Right.Offset()), quoted: quoted && !a.Backquotes}
			d.around = append(d.around, in)
			quoted = false
		case *syntax.ProcSubst:
			d.inside = true
			d.around = append(d.around, substitution{open: int(a.OpPos.Offset()) + len("<("), shut: int(a.Rparen.Offset()), quoted: quoted, process: true})
			quoted = false
		}
	}
	return d
}

// reads says whether a here-document is read in a substitution that n is around, under being the next
// node towards it. A node that is not named here is one in which none is.
func reads(n, under syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.File, *syntax.Stmt, *syntax.CallExpr, *syntax.DeclClause, *syntax.BinaryCmd,
		*syntax.Subshell, *syntax.Block, *syntax.IfClause, *syntax.WhileClause, *syntax.ForClause,
		*syntax.FuncDecl, *syntax.CaseClause, *syntax.CaseItem, *syntax.TestClause, *syntax.BinaryTest,
		*syntax.UnaryTest, *syntax.ParenTest, *syntax.ArrayExpr, *syntax.Redirect, *syntax.Word,
		*syntax.DblQuoted, *syntax.CmdSubst, *syntax.ProcSubst, *syntax.BinaryArithm,
		*syntax.UnaryArithm, *syntax.ParenArithm, *syntax.TimeClause, *syntax.WordIter:
		return true
	case *syntax.ArithmExp:
		return !n.Bracket
	case *syntax.Assign:
		return under != syntax.Node(n.Index)
	case *syntax.ArrayElem:
		return under != syntax.Node(n.Index)
	}
	return false
}

// ends is the error of a here-document of docs that is in backquotes, has an end word that is not one
// plain or quoted string, or that the parser does not start and end where a search of the text does;
// of a substitution around one that a count of its parentheses does not end where the parser does; and
// of a substitution in the body of one that joined lines or tabs change. last is how many of docs end
// at the last line of the text.
func (s script) ends(docs []parsedDoc, commented []substitution) (last int, later []overrun, err error) {
	// after is, for the start of the line after an opening one, where the next of its documents starts.
	after := map[int]int{}
	count := newCounter(s.text)
	for _, doc := range docs {
		// Bash takes a backslash off some pairs in backquotes before it reads what is in them.
		if doc.backquoted {
			return 0, nil, fmt.Errorf("%w: a here-document is in backquotes", ErrUnparsed)
		}
		r := doc.r
		end, quoted, plain := endWord(r.Word)
		if !plain {
			return 0, nil, fmt.Errorf("%w: a here-document's end word is not one plain or quoted string", ErrUnparsed)
		}
		word := int(r.Word.End().Offset())
		line := nextLine(s.text, word)
		start, ok := after[line]
		if !ok {
			start = line
		}
		d := hereDoc{text: s.text, end: end, joins: !quoted, tabs: r.Op == syntax.DashHdoc, inside: doc.inside}
		from, to, found := d.find(start)
		if !found || !d.parsedAt(r, word, start, from, to) {
			return 0, nil, fmt.Errorf("%w: a here-document may not end where it is read to", ErrUnparsed)
		}
		if to == len(s.text) {
			last++
		}
		after[line] = min(to+1, len(s.text))
		if err := count.document(doc, from, s.text[start:from], !quoted); err != nil {
			return 0, nil, err
		}
	}
	for _, in := range commented {
		if err := count.check(in, 0); err != nil {
			return 0, nil, err
		}
	}
	return last, count.later, nil
}

// hereDoc is what the search for the end of one here-document of text goes by.
type hereDoc struct {
	text, end string
	// joins is set for an end word with no quoting, under which a backslash and a newline join two lines.
	joins bool
	// tabs is set for <<-, which drops the tabs a line starts with.
	tabs bool
	// inside is set in a substitution, where Bash may end the document at a line that goes on after the
	// end word to a ).
	inside bool
}

// find is the first line from start on that is the end word, whole, as the bytes from its first to the
// newline or the end of the text after it. None is found past a line at which Bash may end a document in
// a substitution.
func (d hereDoc) find(start int) (from, to int, found bool) {
	var line strings.Builder
	from = start
	for at := start; at <= len(d.text); at = to + 1 {
		to = len(d.text)
		if i := strings.IndexByte(d.text[at:], '\n'); i >= 0 {
			to = at + i
		}
		l := d.text[at:to]
		if d.joins && to < len(d.text) && joinsNext(l) {
			line.WriteString(l[:len(l)-1])
			continue
		}
		line.WriteString(l)
		joined := line.String()
		if d.tabs {
			joined = strings.TrimLeft(joined, "\t")
		}
		if joined == d.end {
			return from, to, true
		}
		if rest, ok := strings.CutPrefix(joined, d.end); d.inside && ok && strings.Contains(rest, ")") {
			break
		}
		line.Reset()
		from = to + 1
	}
	return 0, 0, false
}

// parsedAt says whether the parser has r, whose end word ends at word, start at start and end at the
// line from from to to.
func (d hereDoc) parsedAt(r *syntax.Redirect, word, start, from, to int) bool {
	// A line that was joined is not the line the parser ends at.
	if strings.Contains(d.text[from:to], "\n") {
		return false
	}
	if r.Hdoc != nil && len(r.Hdoc.Parts) > 0 {
		return bodyStart(d.text, int(r.Hdoc.Pos().Offset())) == start && int(r.Hdoc.End().Offset()) == to
	}
	// The parser gives no place for a document with no body. It has none here either, and its opening
	// line holds nothing that could put its start further on.
	return from == start && !strings.ContainsAny(d.text[word:max(word, start)], "'\"`({")
}

// nextLine is the start of the line after the first newline from at on that no backslash joins, or the
// end of text.
func nextLine(text string, at int) int {
	for {
		i := strings.IndexByte(text[at:], '\n')
		if i < 0 {
			return len(text)
		}
		nl := at + i
		at = nl + 1
		if !joinsNext(text[strings.LastIndexByte(text[:nl], '\n')+1 : nl]) {
			return at
		}
	}
}

// joinsNext says whether the backslashes that end line are odd in number, so that the last joins the
// next line to it.
func joinsNext(line string) bool {
	return (len(line)-len(strings.TrimRight(line, `\`)))%2 == 1
}

// endWord is the text of a here-document's end word w and whether it is quoted. plain is false unless w
// is one bare word, one '…', or one "…" with no backslash in it, the quoted ones with any carriage
// returns behind them, as a line that ends in CR LF leaves them.
func endWord(w *syntax.Word) (end string, quoted, plain bool) {
	if crs := behindQuotes(w); crs != "" {
		end, quoted, plain = endWord(&syntax.Word{Parts: w.Parts[:1]})
		return end + crs, quoted, plain
	}
	if len(w.Parts) != 1 {
		return "", false, false
	}
	switch p := w.Parts[0].(type) {
	case *syntax.Lit:
		end = strings.ReplaceAll(p.Value, "\\\n", "")
		// A backslash quotes the byte after it and is no part of the word.
		var b strings.Builder
		for i := 0; i < len(end); i++ {
			if end[i] == '\\' && i+1 < len(end) {
				i++
			}
			b.WriteByte(end[i])
		}
		return b.String(), strings.Contains(end, `\`), true
	case *syntax.SglQuoted:
		return p.Value, true, !p.Dollar
	case *syntax.DblQuoted:
		if p.Dollar || len(p.Parts) > 1 {
			return "", false, false
		}
		if len(p.Parts) == 0 {
			return "", true, true
		}
		l, ok := p.Parts[0].(*syntax.Lit)
		if !ok || strings.Contains(l.Value, `\`) {
			return "", false, false
		}
		return l.Value, true, true
	}
	return "", false, false
}

// behindQuotes is the carriage returns that w holds behind one '…' or "…", where it holds nothing else.
func behindQuotes(w *syntax.Word) string {
	if len(w.Parts) != 2 {
		return ""
	}
	switch w.Parts[0].(type) {
	case *syntax.SglQuoted, *syntax.DblQuoted:
		if l, ok := w.Parts[1].(*syntax.Lit); ok && strings.Trim(l.Value, "\r") == "" {
			return l.Value
		}
	}
	return ""
}

// bodyStart is where the lines of a here-document begin, for one whose first part the parser puts at
// from: the parser may pass over lines that hold nothing but a backslash, after any tabs.
func bodyStart(text string, from int) int {
	at := strings.LastIndexByte(text[:from], '\n') + 1
	for at > 0 {
		prev := strings.LastIndexByte(text[:at-1], '\n') + 1
		if strings.TrimLeft(text[prev:at-1], "\t") != `\` {
			break
		}
		at = prev
	}
	return at
}
