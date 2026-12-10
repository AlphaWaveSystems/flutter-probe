package netredact

import (
	"testing"
	"unicode"
)

// keptByRule is the rule written a second way, from the category tables and not from unicode.IsGraphic: a character is kept when it is
// a letter, mark, number, punctuation or symbol, or an ASCII space, and is not default-ignorable, a variation selector, a
// noncharacter or one of the named blank-looking characters.
func keptByRule(r rune) bool {
	if !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S) && r != ' ' {
		return false
	}
	switch {
	case unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r), unicode.Is(unicode.Variation_Selector, r):
		return false
	case r >= 0xFDD0 && r <= 0xFDEF, r&0xFFFE == 0xFFFE:
		return false
	case r == 0x2800, r == 0xFFFC, r == 0x00AD, r == 0x034F, r == 0x180E:
		return false
	case r == 0x2D7F, r == 0x16FE4, r == 0x1107F, r == 0x11A47, r == 0x11A99, r == 0x303F, r == 0x113D0: // glyphless joiners and fillers
		return false
	}
	return true
}

func isWideSpace(r rune) bool { return r != ' ' && unicode.Is(unicode.Zs, r) }

// Every code point, one at a time: what is not kept is dropped, a space separator other than the ASCII space becomes one, and
// the rest are kept as they are. A line break and a tab are handled by the field (kept or a space), so they are checked there.
func TestHiddenRuleOverEveryCodePoint(t *testing.T) {
	var kept, dropped, spaces int
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue // surrogates are not characters of a valid string
		}
		in := "a" + string(r) + "b"
		got := WithoutInvisible(in, false)
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			if got != "a b" {
				t.Fatalf("U+%04X: %q", r, got)
			}
		case isWideSpace(r):
			spaces++
			if got != "a b" {
				t.Fatalf("U+%04X is a space separator and became %q", r, got)
			}
		case keptByRule(r):
			kept++
			if got != in {
				t.Fatalf("U+%04X should be kept, got %q", r, got)
			}
			if HiddenRune(r) {
				t.Fatalf("U+%04X is kept but HiddenRune says hidden", r)
			}
		default:
			dropped++
			if got != "ab" {
				t.Fatalf("U+%04X should be dropped, got %q", r, got)
			}
			if !HiddenRune(r) && !isWideSpace(r) {
				t.Fatalf("U+%04X is dropped but HiddenRune says visible", r)
			}
		}
	}
	t.Logf("kept %d, dropped %d, space separators converted %d", kept, dropped, spaces)
	// The numbers are those of the Unicode tables of this Go release. A new release can add a glyphless joiner or filler that
	// Unicode keeps graphic and the rule does not name: this fails then, so the new characters are read and named or accepted.
	// Go 1.27 has Unicode 17.0.0: against 15.0.0 it keeps 10614 more code points (the assignments of Unicode 15.1, 16 and 17) and
	// drops none that was kept. Read by name, only one could be glyphless: U+113D0 TULU-TIGALARI CONJOINER, a nonspacing mark
	// (Mn). It is dropped, as the other named joiners are, as the cautious choice: a kept joiner can split a token, and a rendering
	// check here (no font) does not show whether it is visible.
	if unicode.Version != "17.0.0" || kept != 159337 || dropped != 952708 || spaces != 16 {
		t.Fatalf("Unicode %s: kept %d, dropped %d, spaces %d; want 17.0.0, 159337, 952708, 16: read what changed and name any glyphless character", unicode.Version, kept, dropped, spaces)
	}
}

// The named glyphless joiners and fillers are dropped inside a token, so a token split by one is whole again. U+113D0 is one of them.
func TestNamedGlyphlessJoinersRejoinAToken(t *testing.T) {
	for _, r := range []rune{0x2D7F, 0x16FE4, 0x1107F, 0x11A47, 0x11A99, 0x303F, 0x113D0} {
		in := "sk_live_ab" + string(r) + "cd1234"
		if got := WithoutInvisible(in, false); got != "sk_live_abcd1234" {
			t.Fatalf("U+%04X splits the token: got %q", r, got)
		}
	}
}

// droppedRanges lists the contiguous ranges of code points that the rule drops, by the second written form.
func droppedRanges() [][2]rune {
	var out [][2]rune
	in := false
	var lo rune
	for r := rune(0); r <= unicode.MaxRune+1; r++ {
		d := r <= unicode.MaxRune && !(r >= 0xD800 && r <= 0xDFFF) && !keptByRule(r) && !isWideSpace(r) && r != '\n' && r != '\t' && r != '\r'
		switch {
		case d && !in:
			in, lo = true, r
		case !d && in:
			in = false
			out = append(out, [2]rune{lo, r - 1})
		}
	}
	return out
}

// Each class of dropped code point, at the first, the last and the middle of each contiguous range, in the middle of a token, the
// exact key, an email address and a home folder, in a field and in the advice, plus the ones the review named: nothing identifying
