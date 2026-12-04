package parser

import (
	"fmt"
	"strings"
)

// assertValueLine reports whether the line at `assert` is the value form, which is when a quoted text follows the word. Consumes nothing.
func (p *Parser) assertValueLine() bool {
	saved := p.pos
	defer func() { p.pos = saved }()
	p.advance()
	p.skipFillers()
	return p.peek().Type == TOKEN_STRING
}

// parseAssertValue parses `assert "<a>" <comparison>` (the word assert is the current token).
func (p *Parser) parseAssertValue() (Step, error) {
	line := p.peek().Line
	p.advance() // assert
	p.skipFillers()
	left := p.advance().Literal
	p.skipFillers() // "is" is a filler
	step := AssertValueStep{Left: left, Line: line}

	word := func(w string) bool {
		if strings.EqualFold(p.peek().Literal, w) && p.peek().Type != TOKEN_STRING {
			p.advance()
			p.skipFillers()
			return true
		}
		return false
	}
	switch {
	case word("does"):
		if !word("not") {
			return nil, fmt.Errorf(`line %d: after "does" expected "not equal" or "not contain"`, line)
		}
		switch {
		case word("equal"):
			step.Op = ValueNotEquals
		case p.peek().Type == TOKEN_CONTAINS || word("contain"):
			if p.peek().Type == TOKEN_CONTAINS {
				p.advance()
				p.skipFillers()
			}
			step.Op = ValueNotContains
		default:
			return nil, fmt.Errorf(`line %d: after "does not" expected "equal" or "contain"`, line)
		}
	case word("not"):
		switch {
		case word("empty"):
			step.Op = ValueNotEmpty
		case word("equals") || word("equal"):
			step.Op = ValueNotEquals
		case p.peek().Type == TOKEN_CONTAINS:
			p.advance()
			p.skipFillers()
			step.Op = ValueNotContains
		default:
			return nil, fmt.Errorf(`line %d: after "not" expected "empty", "equals" or "contains"`, line)
		}
	case word("empty"):
		step.Op = ValueEmpty
	case word("equals") || word("equal"):
		step.Op = ValueEquals
	case p.peek().Type == TOKEN_CONTAINS:
		p.advance()
		p.skipFillers()
		step.Op = ValueContains
	default:
		return nil, fmt.Errorf(`line %d: after assert "..." expected equals, contains, does not equal, does not contain, is empty or is not empty (to check the screen use see)`, line)
	}
	if step.Op == ValueEmpty || step.Op == ValueNotEmpty {
		if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_EOF {
			return nil, fmt.Errorf("line %d: nothing may follow \"empty\" on an assert line", line)
		}
		p.consumeNewline()
		return step, nil
	}
	if p.peek().Type != TOKEN_STRING {
		return nil, fmt.Errorf("line %d: expected a quoted text to compare with", line)
	}
	step.Right = p.advance().Literal
	if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: nothing may follow the compared text on an assert line", line)
	}
	p.consumeNewline()
	return step, nil
}

// failLine reports whether the line is `fail "message"` (a word fail, one quoted text, the end of the line). Anything else starting with fail is a recipe call
// as it always was. Consumes nothing.
func (p *Parser) failLine() bool {
	t := p.peek()
	if t.Type != TOKEN_IDENT || !strings.EqualFold(t.Literal, "fail") || p.peekAt(1).Type != TOKEN_STRING {
		return false
	}
	n := p.peekAt(2).Type
	return n == TOKEN_NEWLINE || n == TOKEN_EOF
}

func (p *Parser) parseFail() (Step, error) {
	line := p.peek().Line
	p.advance()
	msg := p.advance().Literal
	p.consumeNewline()
	return FailStep{Message: msg, Line: line}, nil
}
