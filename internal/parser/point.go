package parser

import (
	"fmt"
	"strconv"
)

// Point is a place on the screen, or inside an element, that a step touches (FP-169).
// Percent false: X and Y are logical pixels from the top-left of the screen.
// Percent true: X and Y are 0 to 100, a share of the screen (or of the element named before the point).
type Point struct {
	X, Y    float64
	Percent bool
}

// parsePoint reads `N%,M%` or `N,M`. Both numbers carry the same unit. verb names the step in messages.
func (p *Parser) parsePoint(line int, verb string) (*Point, error) {
	x, xPct, err := p.parsePointNumber(line, verb)
	if err != nil {
		return nil, err
	}
	if !p.peekLiteral(",") {
		return nil, fmt.Errorf("line %d: %s point needs a comma between the two numbers, for example: %s at 50%%,50%%", line, verb, verb)
	}
	p.advance() // ,
	y, yPct, err := p.parsePointNumber(line, verb)
	if err != nil {
		return nil, err
	}
	if xPct != yPct {
		return nil, fmt.Errorf("line %d: %s point mixes percent and pixels: write both numbers with %% or neither", line, verb)
	}
	if xPct && (x > 100 || y > 100) {
		return nil, fmt.Errorf("line %d: %s point is out of range: a percent goes from 0 to 100", line, verb)
	}
	return &Point{X: x, Y: y, Percent: xPct}, nil
}

func (p *Parser) parsePointNumber(line int, verb string) (float64, bool, error) {
	t := p.peek()
	if t.Type != TOKEN_INT && t.Type != TOKEN_FLOAT {
		return 0, false, fmt.Errorf("line %d: %s point needs a number, for example: %s at 50%%,50%% or %s at 120,300", line, verb, verb, verb)
	}
	p.advance()
	n, err := strconv.ParseFloat(t.Literal, 64)
	if err != nil {
		return 0, false, fmt.Errorf("line %d: %s point: %q is not a number", line, verb, t.Literal)
	}
	pct := false
	if p.peekLiteral("%") {
		p.advance()
		pct = true
	}
	return n, pct, nil
}

// parseAtPoint handles the point forms of tap, double tap and long press after the verb. It returns a step when the
// line is `<verb> at P` (a point on the screen) and nil when the next token is not `at`.
func (p *Parser) parseScreenPoint(verb ActionVerb, word string, line int) (Step, error) {
	if p.peek().Type != TOKEN_AT {
		return nil, nil
	}
	p.advance() // at
	pt, err := p.parsePoint(line, word)
	if err != nil {
		return nil, err
	}
	times, every := 0, 0
	if verb == VerbTap {
		if times, every, err = p.parseRepeat(line, word); err != nil {
			return nil, err
		}
	} else if err := p.refuseRepeat(line, word); err != nil {
		return nil, err
	}
	if p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_DEDENT && p.peek().Type != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: %s at a point must end the line; %q is not part of it", line, word, p.peek().Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: verb, At: pt, Repeat: times, EveryMs: every, Line: line}, nil
}

// parseElementPoint reads an optional `at N%,M%` after a target: a point inside the element. Only percent is allowed
// there, since pixels have no fixed meaning inside an element that changes size.
func (p *Parser) parseElementPoint(line int, word string) (*Point, error) {
	if p.peek().Type != TOKEN_AT {
		return nil, nil
	}
	p.advance() // at
	pt, err := p.parsePoint(line, word)
	if err != nil {
		return nil, err
	}
	if !pt.Percent {
		return nil, fmt.Errorf("line %d: a point inside an element is written in percent, for example: %s \"Item\" at 90%%,50%%", line, word)
	}
	return pt, nil
}

// parsePointSwipe parses `swipe from P to P [over N ms]` after `swipe from`'s `from` has been seen but not consumed.
func (p *Parser) parsePointSwipe(line int) (Step, error) {
	p.advance() // from
	from, err := p.parsePoint(line, "swipe")
	if err != nil {
		return nil, err
	}
	if p.peekLiteral("to") {
		p.advance()
	} else {
		return nil, fmt.Errorf("line %d: swipe from a point needs to and the end point, for example: swipe from 50%%,80%% to 50%%,20%%", line)
	}
	to, err := p.parsePoint(line, "swipe")
	if err != nil {
		return nil, err
	}
	if from.Percent != to.Percent {
		return nil, fmt.Errorf("line %d: swipe from and to must use the same unit: both percent or both pixels", line)
	}
	dur := 0
	if p.peek().Type == TOKEN_OVER {
		p.advance()
		if p.peek().Type != TOKEN_INT {
			return nil, fmt.Errorf("line %d: swipe over needs a duration in milliseconds, for example: swipe from 50%%,80%% to 50%%,20%% over 500 ms", line)
		}
		n, _ := strconv.Atoi(p.advance().Literal)
		if !(p.peekLiteral("ms") || p.peekLiteral("milliseconds")) {
			return nil, fmt.Errorf("line %d: swipe over %d needs the unit ms", line, n)
		}
		p.advance()
		if n < 1 || n > 10000 {
			return nil, fmt.Errorf("line %d: swipe duration %d ms is out of range: use 1 to 10000", line, n)
		}
		dur = n
	}
	if p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_DEDENT && p.peek().Type != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: swipe from a point must end the line; %q is not part of it", line, p.peek().Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbSwipe, At: from, EndAt: to, DurationMs: dur, Line: line}, nil
}

// Limits of a repeated tap (FP-249). A tap repeated more than MaxTapRepeat times is a loop that `repeat` says better.
const (
	MaxTapRepeat      = 50
	MaxTapEveryMs     = 10000
	DefaultTapEveryMs = 100
)

// parseRepeat reads an optional `N times [every M ms]` after a tap's target or point. It returns 0, 0 when there is none. A word that
// is not `times` after the number is left for the caller (an ordinal or a count is not ours to take).
func (p *Parser) parseRepeat(line int, word string) (times, everyMs int, err error) {
	if p.peek().Type != TOKEN_INT || p.peekAt(1).Type != TOKEN_TIMES {
		return 0, 0, nil
	}
	n, _ := strconv.Atoi(p.advance().Literal)
	p.advance() // times
	if n < 2 || n > MaxTapRepeat {
		return 0, 0, fmt.Errorf("line %d: %s %d times is out of range: use 2 to %d (one tap needs no count)", line, word, n, MaxTapRepeat)
	}
	if !p.peekLiteral("every") {
		return n, 0, nil
	}
	p.advance() // every
	if p.peek().Type != TOKEN_INT {
		return 0, 0, fmt.Errorf("line %d: %s ... every needs a wait in milliseconds, for example: %s \"Item\" 3 times every 200 ms", line, word, word)
	}
	ms, _ := strconv.Atoi(p.advance().Literal)
	if !(p.peekLiteral("ms") || p.peekLiteral("milliseconds")) {
		return 0, 0, fmt.Errorf("line %d: %s ... every %d needs the unit ms", line, word, ms)
	}
	p.advance()
	if ms < 1 || ms > MaxTapEveryMs {
		return 0, 0, fmt.Errorf("line %d: %s ... every %d ms is out of range: use 1 to %d", line, word, ms, MaxTapEveryMs)
	}
	return n, ms, nil
}

// refuseRepeat is the error for `N times` after a step that does not repeat: ignoring it would run one gesture where the script says several.
func (p *Parser) refuseRepeat(line int, word string) error {
	if p.peek().Type == TOKEN_INT && p.peekAt(1).Type == TOKEN_TIMES {
		return fmt.Errorf("line %d: %s does not take a repeat count; only tap does (use `repeat N times` around it)", line, word)
	}
	return nil
}
