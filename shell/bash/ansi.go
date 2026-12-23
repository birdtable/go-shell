package bash

import (
	"fmt"
	"strings"
)

// ansiLetters are the letters after a backslash that stand for one byte, and ansiBytes the byte of each.
const (
	ansiLetters = `abeEfnrtv\'"?`
	ansiBytes   = "\a\b\x1b\x1b\f\n\r\t\v\\'\"?"
)

// ansi is the text $'…' stands for, from what stands between its quotes, as Bash's ansicstr gives it
// (lib/sh/strtrans.c): an escape that gives a NUL ends the string, and one it does not know is left as
// written. Where the releases of Bash from 3.2 to 5.3 do not agree, or the locale decides, it is
// ErrUnparsed: \u and \U with a digit, \c?, \c\\, \c at the end, and \c before a byte 0x01 or one of
// 0x80 or above.
func ansi(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		var c byte
		switch e := s[i]; {
		case strings.IndexByte(ansiLetters, e) >= 0:
			c = ansiBytes[strings.IndexByte(ansiLetters, e)]
		case isDigit(e, 8):
			v, n := digits(s[i:], 8, 3)
			c, i = v, i+n-1
		case e == 'x':
			v, n := hex(s[i+1:])
			if n == 0 {
				b.WriteString(`\x`)
				continue
			}
			c, i = v, i+n
		case e == 'c':
			v, n, ok := control(s[i+1:])
			if !ok {
				return "", unsure(`\c`)
			}
			c, i = v, i+n
		case (e == 'u' || e == 'U') && i+1 < len(s) && isDigit(s[i+1], 16):
			return "", unsure(`\` + string(e))
		default:
			b.WriteByte('\\')
			b.WriteByte(e)
			continue
		}
		if c == 0 {
			break
		}
		b.WriteByte(c)
	}
	return b.String(), nil
}

func unsure(escape string) error {
	return fmt.Errorf("%w: versions of Bash, or locales, differ on this %s in $'…'", ErrUnparsed, escape)
}

// hex is the byte of what follows \x, and how many bytes of s it took, 0 when \x stands for no byte:
// one or two digits, or any number of them in braces, of which the low eight bits are kept and the
// closing brace may be missing.
func hex(s string) (byte, int) {
	if !strings.HasPrefix(s, "{") {
		return digits(s, 16, 2)
	}
	v, n := digits(s[1:], 16, len(s))
	n++
	if n < len(s) && s[n] == '}' {
		n++
	}
	return v, n
}

// control is the byte of what follows \c, and how many bytes of s it took. It is false where the
// releases of Bash do not agree.
func control(s string) (byte, int, bool) {
	if s == "" || s[0] == '?' || s[0] == 0x01 || s[0] >= 0x80 || strings.HasPrefix(s, `\\`) {
		return 0, 0, false
	}
	c := s[0]
	if c >= 'a' && c <= 'z' {
		c -= 'a' - 'A'
	}
	return c & 0x1f, 1, true
}

// digits is the low eight bits of the number that at most limit digits of base 8 or 16 at the start
// of s make, and how many there are.
func digits(s string, base byte, limit int) (byte, int) {
	var v byte
	n := 0
	for ; n < limit && n < len(s) && isDigit(s[n], base); n++ {
		d := s[n] - '0'
		if s[n] > '9' {
			d = (s[n] | 0x20) - 'a' + 10
		}
		v = v*base + d
	}
	return v, n
}

func isDigit(c, base byte) bool {
	if base == 8 {
		return c >= '0' && c <= '7'
	}
	return c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'f'
}
