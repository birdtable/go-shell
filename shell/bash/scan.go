package bash

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// scanned is what a text holds that counts where Bash evaluates it, which it does with the quoting off.
type scanned struct {
	// reads is set where it has a name or an expansion, and inside where an expansion stands in a […].
	reads, inside bool
	// pair is set where a <( or >( may be made of it: in a […], a < or > right before a ( or an
	// expansion, and an expansion right before a (; outside one, a <( or >( with something quoted.
	pair bool
}

// numbers are the expansions that give a number.
var numbers = regexp.MustCompile(`^(\$[#?$!]|\$\{#[A-Za-z_]\w*(\[[@*]\])?\})$`)

var names = regexp.MustCompile(`(^|[^0-9A-Za-z_#])[A-Za-z_]|\x00`)

// scanText reads text, which stands in depth brackets, with expanded the spans of its expansions. quoted
// says that quoting was taken from it already.
func scanText(text string, expanded []span, quoted bool, depth int) scanned {
	var b strings.Builder
	at := 0
	for _, e := range expanded {
		if e.start < at || e.end > len(text) {
			return scanned{true, true, true}
		}
		b.WriteString(text[at:e.start])
		if numbers.MatchString(text[e.start:e.end]) {
			b.WriteByte('0')
		} else {
			b.WriteByte(0)
		}
		at = e.end
	}
	b.WriteString(text[at:])
	// A line break is taken out too, and is no quoting.
	lines := strings.ReplaceAll(b.String(), "\n", "")
	bare := strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(lines)
	// Where the brackets do not pair, all of it counts as inside one.
	if !paired(bare) {
		depth = len(bare) + 1
	}
	found := scanned{reads: names.MatchString(bare)}
	found.brackets(bare, quoted || bare != lines, depth)
	return found
}

// paired says whether each ] of bare closes a [ before it, and each [ is closed.
func paired(bare string) bool {
	open := 0
	for i := 0; i < len(bare) && open >= 0; i++ {
		switch bare[i] {
		case '[':
			open++
		case ']':
			open--
		}
	}
	return open == 0
}

// brackets sets inside and pair by the bytes of bare, a text with its quoting off.
func (found *scanned) brackets(bare string, quoted bool, depth int) {
	for i := range len(bare) {
		next := byte(' ')
		if i+1 < len(bare) {
			next = bare[i+1]
		}
		angle := bare[i] == '<' || bare[i] == '>'
		switch {
		case bare[i] == '[':
			depth++
		case bare[i] == ']':
			depth--
		case depth > 0:
			found.inside = found.inside || bare[i] == 0
			found.pair = found.pair || angle && (next == '(' || next == 0) || bare[i] == 0 && next == '('
		default:
			found.pair = found.pair || angle && next == '(' && quoted
		}
	}
}

// scanPart is scanText for x, arithmetic of s as it is written, with the expansions that the parser gives.
func (s script) scanPart(x syntax.Node, depth int) scanned {
	return scanText(source(s, x), s.expansions(x), false, depth)
}

// expansions are the spans in x, arithmetic of s, of the expansions that the parser gives.
func (s script) expansions(x syntax.Node) []span {
	var expanded []span
	start := x.Pos().Offset()
	syntax.Walk(x, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
			// A name in arithmetic is a parameter to the parser too, with no $.
			if c := s.text[n.Pos().Offset()]; c == '$' || c == '`' {
				expanded = append(expanded, span{int(n.Pos().Offset() - start), int(n.End().Offset() - start)})
				return false
			}
		}
		return true
	})
	return expanded
}

// scanWord is scanText for x, a word of s that a builtin evaluates. One that cannot be read holds all.
func (s script) scanWord(x *syntax.Word) scanned {
	w, err := unquote(s, x)
	if err != nil {
		return scanned{true, true, true}
	}
	return scanText(w.text, w.expanded, strings.ContainsAny(source(s, x), `'"\`), 0)
}

// pairs says whether x, arithmetic of n, may make a <( or >(. A subscript stands in the brackets that
// are not part of its text.
func (s script) pairs(n syntax.Node, x syntax.ArithmExpr) bool {
	depth := 0
	if _, element := n.(*syntax.ArrayElem); element || subscript(n, x) {
		depth = 1
	}
	return s.scanPart(x, depth).pair
}
