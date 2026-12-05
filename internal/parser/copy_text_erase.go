package parser

import (
	"fmt"
	"strconv"
	"strings"
)

// FP-250: two steps that came with the Maestro parity work. `copy text of <selector> to clipboard` (also `copy #id to clipboard`) puts the text a
// widget shows on the device clipboard and into <clipboard>; `erase N characters` backspaces the focused field N times, as Maestro's eraseText does.

// DefaultEraseCount is how many characters `erase characters` removes: Maestro's eraseText default.
const DefaultEraseCount = 50

// MaxEraseCount is the most one erase step removes: the cap Maestro documents for eraseText.
const MaxEraseCount = 100

// tryCopyText reads the widget forms of `copy` after the word copy. It consumes nothing and returns nil for every other copy line, so
// `copy "text" to clipboard` and the lines that always parsed as a copy keep their reading. Once `text of` or an #id is read, a line that goes wrong
// is an error: before this form, such a line copied the empty string without a word.
func (p *Parser) tryCopyText(line int) (Step, error) {
	saved := p.pos
	first := p.peek()
	switch {
	case first.Type == TOKEN_ID:
	case first.Type == TOKEN_IDENT && strings.EqualFold(first.Literal, "text") && p.peekAt(1).Type == TOKEN_OF:
		p.advance() // text
		p.advance() // of
		p.skipFillers()
		if t := p.peek().Type; t == TOKEN_NEWLINE || t == TOKEN_EOF {
			p.pos = saved
			return nil, fmt.Errorf("line %d: copy text of ... needs a selector, e.g. copy text of #orderId to clipboard", line)
		}
	default:
		return nil, nil
	}
	sel := p.parseSelector()
	p.skipFillers() // to
	if t := p.peek(); t.Type == TOKEN_IDENT && strings.EqualFold(t.Literal, "clipboard") {
		p.advance()
	}
	if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: after the selector a copy step takes only \"to clipboard\" (copy text of #orderId to clipboard)", line)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbCopyText, Sel: &sel, Line: line}, nil
}

func isCharacterWord(t Token) bool {
	if t.Type == TOKEN_STRING {
		return false
	}
	switch strings.ToLower(t.Literal) {
	case "character", "characters", "char", "chars":
		return true
	}
	return false
}

// eraseLine reports whether the line at the cursor is `erase N characters` or `erase characters`. Any other line that starts with erase stays a recipe
// call, so only a recipe named exactly like the step loses to it. It consumes nothing.
func (p *Parser) eraseLine() bool {
	first := p.peek()
	if first.Type == TOKEN_STRING || !strings.EqualFold(first.Literal, "erase") {
		return false
	}
	i := 1
	if p.peekAt(1).Type == TOKEN_INT {
		i = 2
	}
	if !isCharacterWord(p.peekAt(i)) {
		return false
	}
	end := p.peekAt(i + 1).Type
	return end == TOKEN_NEWLINE || end == TOKEN_DEDENT || end == TOKEN_EOF
}

func (p *Parser) parseErase() (Step, error) {
	line := p.peek().Line
	p.advance() // erase
	count := DefaultEraseCount
	if t := p.peek(); t.Type == TOKEN_INT {
		n, err := strconv.Atoi(t.Literal)
		if err != nil || n < 1 || n > MaxEraseCount {
			return nil, fmt.Errorf("line %d: erase takes 1 to %d characters, not %s", line, MaxEraseCount, t.Literal)
		}
		count = n
		p.advance()
	}
	p.advance() // characters
	p.consumeNewline()
	return ActionStep{Verb: VerbErase, Count: count, Line: line}, nil
}
