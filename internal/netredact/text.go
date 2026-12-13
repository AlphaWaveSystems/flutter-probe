package netredact

import (
	"strings"
	"unicode"
)

// TailRun and TailCut are what BoundRunes drops at a cut: the longest token-like run at the bound, and the characters after it.
const (
	TailRun = 1000
	TailCut = 200
)

// HiddenRune says whether a character is one that hides text or scrambles it. It is a rule, not a list of what was found: a
// character is hidden unless it is a graphic character (a letter, mark, number, punctuation, symbol or a space separator), so every
// control, format (Cf), private-use, surrogate, line or paragraph separator and unassigned code point is hidden; it is also hidden
// when Unicode marks it default-ignorable or a variation selector (the Mongolian free variation selectors, the Hangul fillers,
// the combining grapheme joiner, the Khmer inherent vowels); noncharacters are unassigned, so they are hidden as well; and the blank-looking or glyphless graphic
// characters found so far are named (braille blank, the object replacement character, the soft hyphen, the Tifinagh, Brahmi, Zanabazar and Soyombo joiners, the Tulu-Tigalari conjoiner, the Khitan filler, the ideographic half fill space). It is the one rule for every text
// Studio sends to a provider or shows from one: a model id in the label, a failure Explain sends, and the advice it shows.
// Dropped before the redaction gate reads a text, such a character cannot split a token past it. A combining mark, a space
// separator and a lookalike of an ASCII letter or hyphen are graphic, so they are not hidden, and another glyphless joiner or
// filler that Unicode keeps graphic and that is not named above can still split a token: that is a limit of the rule. The sweep test
// is pinned to the Unicode version of the Go release and to the number of kept characters, so a new version fails it and is read.
func HiddenRune(r rune) bool {
	switch {
	case !unicode.IsGraphic(r):
		return true
	case unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r), unicode.Is(unicode.Variation_Selector, r):
		return true
	case r == 0x2800, r == 0xFFFC, r == 0x00AD, r == 0x034F, r == 0x180E: // blank-looking graphic characters, named
		return true
	case r == 0x2D7F, r == 0x16FE4, r == 0x1107F, r == 0x11A47, r == 0x11A99, r == 0x303F, r == 0x113D0: // glyphless joiners and fillers that Unicode keeps graphic, named
		return true
	}
	return false
}

// WithoutInvisible drops hidden characters (HiddenRune, the one list shared with the chat label), so a token split by one is
// whole again before the gate reads it. A line break is kept when keepLines is set and is a space otherwise, and a tab is a space.
//
// A zero-width non-joiner or joiner (U+200C, U+200D) is kept when it sits between two characters that are not ASCII and are letters,
// marks or symbols: it is part of Persian and Indic words and of emoji sequences. A token, a key or an address is ASCII, so a joiner
// inside one (or between runs of joiners) is dropped as every other hidden character is.
func WithoutInvisible(s string, keepLines bool) string {
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range rs {
		switch {
		case r == '\n' && keepLines:
			b.WriteRune(r)
		case r == '\n' || r == '\t' || r == '\r':
			b.WriteByte(' ')
		case (r == 0x200c || r == 0x200d) && i > 0 && i+1 < len(rs) && joinerNeighbour(rs[i-1]) && joinerNeighbour(rs[i+1]):
			b.WriteRune(r)
		case HiddenRune(r):
		case r != ' ' && unicode.Is(unicode.Zs, r): // a no-break or wide space is a plain space
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// joinerNeighbour says whether r may sit next to a kept joiner: a non-ASCII letter, mark or symbol.
func joinerNeighbour(r rune) bool {
	return r > 0x7f && (unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsSymbol(r))
}

// CapRunes cuts s to max characters, marking the cut with an ellipsis that counts within max.
func CapRunes(s string, max int) string {
	r := []rune(strings.ToValidUTF8(s, "?"))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max-1]) + "…"
}

// BoundRunes bounds a text to limit characters before a pattern reads it, so a very long text does not hand the pattern a megabyte.
// A text that is cut here ends in the middle of whatever was there, and a redactor can shrink the text (a private key block becomes
// one marker), which would move the cut end up into the part that is shown. So when it cuts, it also drops the run of characters at
// the cut that has no space in it (at most TailRun), which is a token cut in two, and then TailCut more characters, then the token that those characters may have cut in two:
// nothing that was cut in two survives. A text that fits is returned as it is (with invalid UTF-8 replaced).
func BoundRunes(s string, limit int) string {
	if len(s) <= limit { // fewer bytes than characters allowed: nothing to cut
		return strings.ToValidUTF8(s, "?")
	}
	r := []rune(strings.ToValidUTF8(s, "?"))
	if len(r) <= limit {
		return string(r)
	}
	r = r[:limit]
	i := len(r)
	for i > 0 && len(r)-i < TailRun && !unicode.IsSpace(r[i-1]) {
		i--
	}
	r = r[:i]
	if len(r) <= TailCut {
		return ""
	}
	r = r[:len(r)-TailCut]
	// The extra TailCut characters can end inside a token that began before them (a spaced text with a token in it), and a redactor
	// does not see the first part of a token whose rest is gone. So the text ends where no token character is left at its end: the last
	// token that began before the cut is dropped whole. A token longer than TailCut is cut anyway, and its first part is then long
	// enough for the long-token rules.
	for n := 0; len(r) > 0 && n < TailCut && tokenRune(r[len(r)-1]); n++ {
		r = r[:len(r)-1]
	}
	return string(r)
}

// tokenRune says whether r can be part of a key, token, hash or identifier: an ASCII letter or digit, or one of `_ - . + / ~ %`.
func tokenRune(r rune) bool {
	return r < 128 && (r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || strings.ContainsRune("_-.+/~%", r))
}
