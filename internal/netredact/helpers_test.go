package netredact

import (
	"encoding/json"
	"strings"
	"unicode"
)

// pemOf is a private key block of exactly n characters.
func pemOf(n int) string {
	const head, tail = "-----BEGIN PRIVATE KEY-----\n", "\n-----END PRIVATE KEY-----"
	body := strings.Repeat("abcdefgh\n", n/9+1)[:n-len(head)-len(tail)]
	return head + body + tail
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// split puts r in the middle of s.
func split(s string, r rune) string {
	h := len(s) / 2
	return s[:h] + string(r) + s[h:]
}

// The hidden characters that the review found and that the Cf category does not hold or that the label list added one at a time, so
// each class is named: soft hyphen, invisible math operator, Mongolian vowel separator, combining grapheme joiner, variation
// selectors, Hangul fillers, braille blank, tag characters, Khmer inherent vowels, object replacement, zero-width, bidi, C0 and C1
// controls, line and paragraph separators.
var namedHidden = []rune{
	0x00AD, 0x2061, 0x180E, 0x034F, 0xFE0F, 0xFE00, 0xE0100, 0xE01EF, 0x3164, 0x115F, 0x1160, 0xFFA0, 0x2800, 0xE0020, 0xE0000, 0xE007F,
	0x17B4, 0x17B5, 0xFFFC, 0x2D7F, 0x16FE4, 0x1107F, 0x11A47, 0x11A99, 0x303F, 0x113D0, 0x200B, 0x200D, 0x2060, 0xFEFF, 0x202E, 0x2066, 0x061C, 0x0000, 0x0001, 0x001B, 0x007F, 0x0085, 0x2028, 0x2029,
}

// everyCf lists every rune of the Unicode format category.
func everyCf() []rune {
	var out []rune
	for _, rg := range unicode.Cf.R16 {
		for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
			out = append(out, r)
		}
	}
	for _, rg := range unicode.Cf.R32 {
		for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
			out = append(out, r)
		}
	}
	return out
}
