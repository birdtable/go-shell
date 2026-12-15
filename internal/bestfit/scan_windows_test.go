package bestfit

import "testing"

// TestBestFitGivesTheFullwidthQuoteAndBackslashOneByteOn1252 asks Windows's own conversion, through the package's
// helpers, for the two runes the rule was written for on the Western European page: U+FF02 becomes the one byte of a
// double quote, U+FF3C that of a backslash, and U+00E9, which 1252 holds as itself, its own byte 0xE9. It asks three
// conversions, where the whole scan, which shell's Windows test runs, asks some fifteen million.
func TestBestFitGivesTheFullwidthQuoteAndBackslashOneByteOn1252(t *testing.T) {
	t.Parallel()
	convert, err := converter()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		r rune
		b byte
	}{{0xFF02, '"'}, {0xFF3C, '\\'}, {0x00E9, 0xE9}} {
		b, one, err := bestFit(convert, 1252, c.r)
		if err != nil {
			t.Fatalf("U+%04X: %v", c.r, err)
		}
		if !one || b != c.b {
			t.Errorf("U+%04X on 1252 = byte 0x%02X, one byte %t; want 0x%02X, one byte", c.r, b, one, c.b)
		}
	}
}
