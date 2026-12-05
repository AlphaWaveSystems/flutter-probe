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
	op, right, err := p.parseValueCheck(line, `after assert "..." expected equals, contains, does not equal, does not contain, is empty or is not empty (to check the screen use see)`)
	if err != nil {
		return nil, err
	}
	if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_EOF {
		if op == ValueEmpty || op == ValueNotEmpty {
			return nil, fmt.Errorf("line %d: nothing may follow \"empty\" on an assert line", line)
		}
		return nil, fmt.Errorf("line %d: nothing may follow the compared text on an assert line", line)
	}
	p.consumeNewline()
	return AssertValueStep{Left: left, Op: op, Right: right, Line: line}, nil
}

// valueCheckAhead reports whether the next token starts a value comparison (equals, contains, does not ..., not ..., empty), which is
// what tells `if "<n>" equals "3"` from `if "Text" appears`. Consumes nothing.
func (p *Parser) valueCheckAhead() bool {
	t := p.peek()
	if t.Type == TOKEN_CONTAINS {
		return true
	}
	if t.Type == TOKEN_STRING {
		return false
	}
	switch strings.ToLower(t.Literal) {
	case "equals", "equal", "does", "not", "empty":
		return true
	}
	return false
}

// parseValueCondition parses the comparison of `if "<a>" equals "<b>"` and `repeat while "<a>" equals "<b>"` after the left text, which is
// already read. The caller has seen valueCheckAhead.
func (p *Parser) parseValueCondition(left string, line int) (*ValueCond, error) {
	op, right, err := p.parseValueCheck(line, "expected equals, contains, does not equal, does not contain, is empty or is not empty after the text")
	if err != nil {
		return nil, err
	}
	return &ValueCond{Left: left, Op: op, Right: right}, nil
}

// parseValueCheck parses the comparison of a value check: equals "b", does not equal "b", contains "b", does not contain "b", is empty, is not empty.
// The text on its left is already read; what follows the compared text is left for the caller. what is the message when no comparison follows.
func (p *Parser) parseValueCheck(line int, what string) (ValueOp, string, error) {
	word := func(w string) bool {
		if strings.EqualFold(p.peek().Literal, w) && p.peek().Type != TOKEN_STRING {
			p.advance()
			p.skipFillers()
			return true
		}
		return false
	}
	var op ValueOp
	switch {
	case word("does"):
		if !word("not") {
			return "", "", fmt.Errorf(`line %d: after "does" expected "not equal" or "not contain"`, line)
		}
		switch {
		case word("equal"):
			op = ValueNotEquals
		case p.peek().Type == TOKEN_CONTAINS || word("contain"):
			if p.peek().Type == TOKEN_CONTAINS {
				p.advance()
				p.skipFillers()
			}
			op = ValueNotContains
		default:
			return "", "", fmt.Errorf(`line %d: after "does not" expected "equal" or "contain"`, line)
		}
	case word("not"):
		switch {
		case word("empty"):
			op = ValueNotEmpty
		case word("equals") || word("equal"):
			op = ValueNotEquals
		case p.peek().Type == TOKEN_CONTAINS:
			p.advance()
			p.skipFillers()
			op = ValueNotContains
		default:
			return "", "", fmt.Errorf(`line %d: after "not" expected "empty", "equals" or "contains"`, line)
		}
	case word("empty"):
		op = ValueEmpty
	case word("equals") || word("equal"):
		op = ValueEquals
	case p.peek().Type == TOKEN_CONTAINS:
		p.advance()
		p.skipFillers()
		op = ValueContains
	default:
		return "", "", fmt.Errorf("line %d: %s", line, what)
	}
	if op == ValueEmpty || op == ValueNotEmpty {
		return op, "", nil
	}
	if p.peek().Type != TOKEN_STRING {
		return "", "", fmt.Errorf("line %d: expected a quoted text to compare with", line)
	}
	return op, p.advance().Literal, nil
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
