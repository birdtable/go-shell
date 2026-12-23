package bash

import (
	"fmt"
	"strings"
)

// splitter reads the string of env -S.
type splitter struct {
	s     string
	i     int
	quote byte
	out   []word
	b     strings.Builder
	open  bool
	// expands is true when the word being read holds a variable.
	expands bool
	// literal is the string's own: false when it already held an expansion.
	literal bool
}

// splitString is the words env -S makes of value: split at blanks, with env's quotes, backslash
// escapes and comments. ${NAME} is left as written and its word is not literal. What env refuses is
// ErrUnparsed.
func splitString(value word) ([]word, error) {
	if err := cutDollar(value.text); err != nil {
		return nil, err
	}
	p := &splitter{s: value.text, literal: value.literal}
	for p.i < len(p.s) {
		c := p.s[p.i]
		p.i++
		var err error
		switch {
		case p.quote != 0 && c == p.quote:
			p.quote = 0
		case c == '\\':
			err = p.escape()
		case p.quote == '\'':
			p.put(c)
		case c == '$':
			err = p.variable()
		case p.quote == '"':
			p.put(c)
		case c == '\'' || c == '"':
			p.quote, p.open = c, true
		case strings.IndexByte(" \t\n\v\f\r", c) >= 0:
			p.end()
		case c == '#' && !p.open:
			p.i = len(p.s)
		default:
			p.put(c)
		}
		if err != nil {
			return nil, err
		}
	}
	if p.quote != 0 {
		return nil, fmt.Errorf("%w: env -S has a quote that is not closed", ErrUnparsed)
	}
	p.end()
	// Which word an expansion of value ends up in is not followed: each is taken as expanded.
	if len(value.expanded) > 0 {
		for i := range p.out {
			p.out[i].expanded = []span{{0, len(p.out[i].text)}}
		}
	}
	return p.out, nil
}

func (p *splitter) put(c byte) {
	p.b.WriteByte(c)
	p.open = true
}

// end closes the word being read, if one is open.
func (p *splitter) end() {
	if !p.open {
		return
	}
	w := word{text: p.b.String(), literal: p.literal && !p.expands}
	// Where in the word a variable's value goes is not followed: all of it is taken as expanded.
	if p.expands {
		w.expanded = []span{{0, len(w.text)}}
	}
	p.out = append(p.out, w)
	p.b.Reset()
	p.open, p.expands = false, false
}

// escape reads what follows a backslash.
func (p *splitter) escape() error {
	if p.i >= len(p.s) {
		return fmt.Errorf("%w: env -S ends in a backslash", ErrUnparsed)
	}
	c := p.s[p.i]
	p.i++
	if p.quote == '\'' {
		// In single quotes only a quote and a backslash are escaped.
		if c != '\'' && c != '\\' {
			p.put('\\')
		}
		p.put(c)
		return nil
	}
	switch c {
	case '"', '\'', '\\', '#', '$':
		p.put(c)
	case 'f':
		p.put('\f')
	case 'n':
		p.put('\n')
	case 'r':
		p.put('\r')
	case 't':
		p.put('\t')
	case 'v':
		p.put('\v')
	case '_':
		if p.quote == '"' {
			p.put(' ')
		} else {
			p.end()
		}
	case 'c':
		if p.quote == '"' {
			return fmt.Errorf("%w: env -S refuses \\c in double quotes", ErrUnparsed)
		}
		p.i = len(p.s)
	default:
		return fmt.Errorf("%w: env -S has no escape \\%c", ErrUnparsed, c)
	}
	return nil
}

// variable reads the ${NAME} that a dollar starts: env -S takes no other form.
func (p *splitter) variable() error {
	end := strings.IndexByte(p.s[p.i:], '}')
	if !strings.HasPrefix(p.s[p.i:], "{") || end < 0 || !isAssignment(p.s[p.i+1:p.i+end]+"=") {
		return fmt.Errorf("%w: env -S takes a variable as ${NAME} alone", ErrUnparsed)
	}
	p.b.WriteString(p.s[p.i-1 : p.i+end+1])
	p.open, p.expands = true, true
	p.i += end + 1
	return nil
}
