package runner

import (
	"fmt"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// describeAssertValue is the line shown for the step. It prints the script's own text, with <name> placeholders as written, never a resolved value.
func describeAssertValue(s parser.AssertValueStep) string {
	left := capShown(s.Left)
	switch s.Op {
	case parser.ValueEmpty:
		return fmt.Sprintf("assert %q is empty", left)
	case parser.ValueNotEmpty:
		return fmt.Sprintf("assert %q is not empty", left)
	case parser.ValueEquals:
		return fmt.Sprintf("assert %q equals %q", left, capShown(s.Right))
	case parser.ValueNotEquals:
		return fmt.Sprintf("assert %q does not equal %q", left, capShown(s.Right))
	case parser.ValueContains:
		return fmt.Sprintf("assert %q contains %q", left, capShown(s.Right))
	case parser.ValueNotContains:
		return fmt.Sprintf("assert %q does not contain %q", left, capShown(s.Right))
	}
	return "assert"
}

// shownValue is a resolved value as an error may show it: masked like every printed line (an environment value), and cut.
func shownValue(v string) string { return capShown(sysdialog.ScrubKnown(v)) }

// compareValues reports whether `left <op> right` holds, and the words an error uses for it ("to equal", "not to contain"). The empty forms ignore right.
func compareValues(op parser.ValueOp, left, right string) (ok bool, want string, known bool) {
	switch op {
	case parser.ValueEquals:
		return left == right, "to equal", true
	case parser.ValueNotEquals:
		return left != right, "not to equal", true
	case parser.ValueContains:
		return strings.Contains(left, right), "to contain", true
	case parser.ValueNotContains:
		return !strings.Contains(left, right), "not to contain", true
	case parser.ValueEmpty:
		return left == "", "", true
	case parser.ValueNotEmpty:
		return left != "", "", true
	}
	return false, "", false
}

// runAssertValue is `assert "<a>" equals "<b>"` and the other value checks (FP-171). Both sides expand placeholders; the error shows the values masked and cut.
func (e *Executor) runAssertValue(s parser.AssertValueStep) error {
	left := e.resolve(s.Left)
	right := e.resolve(s.Right)
	ok, want, known := compareValues(s.Op, left, right)
	if !known {
		return fmt.Errorf("assert at line %d: unknown comparison %q", s.Line, s.Op)
	}
	if ok {
		return nil
	}
	if s.Op == parser.ValueEmpty {
		return fmt.Errorf("assert failed at line %d: expected %q to be empty, it holds %d characters", s.Line, shownValue(s.Left), len([]rune(left)))
	}
	if s.Op == parser.ValueNotEmpty {
		return fmt.Errorf("assert failed at line %d: expected %q not to be empty, it is empty", s.Line, shownValue(s.Left))
	}
	return fmt.Errorf("assert failed at line %d: expected %q %s %q", s.Line, shownValue(left), want, shownValue(right))
}

// valueCondHolds evaluates the condition of `if "<a>" equals "<b>"` and `repeat while|until "<a>" equals "<b>"`: both sides expand placeholders now, so a
// loop sees the value its body stored in the last iteration.
func (e *Executor) valueCondHolds(v *parser.ValueCond, line int) (bool, error) {
	ok, _, known := compareValues(v.Op, e.resolve(v.Left), e.resolve(v.Right))
	if !known {
		return false, fmt.Errorf("line %d: unknown comparison %q", line, v.Op)
	}
	return ok, nil
}

// describeValueCond is the condition as the script wrote it, with <name> placeholders unresolved, cut like every printed line.
func describeValueCond(v *parser.ValueCond) string {
	left := capShown(v.Left)
	switch v.Op {
	case parser.ValueEmpty:
		return fmt.Sprintf("%q is empty", left)
	case parser.ValueNotEmpty:
		return fmt.Sprintf("%q is not empty", left)
	case parser.ValueEquals:
		return fmt.Sprintf("%q equals %q", left, capShown(v.Right))
	case parser.ValueNotEquals:
		return fmt.Sprintf("%q does not equal %q", left, capShown(v.Right))
	case parser.ValueContains:
		return fmt.Sprintf("%q contains %q", left, capShown(v.Right))
	case parser.ValueNotContains:
		return fmt.Sprintf("%q does not contain %q", left, capShown(v.Right))
	}
	return fmt.Sprintf("%q", left)
}

// runFail is `fail "message"`: the test fails with the message, which expands placeholders and is masked like every printed line.
func (e *Executor) runFail(s parser.FailStep) error {
	return fmt.Errorf("%s", shownValue(e.resolve(s.Message)))
}
