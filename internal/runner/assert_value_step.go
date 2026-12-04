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

// runAssertValue is `assert "<a>" equals "<b>"` and the other value checks (FP-171). Both sides expand placeholders; the error shows the values masked and cut.
func (e *Executor) runAssertValue(s parser.AssertValueStep) error {
	left := e.resolve(s.Left)
	right := e.resolve(s.Right)
	var ok bool
	var want string
	switch s.Op {
	case parser.ValueEquals:
		ok, want = left == right, "to equal"
	case parser.ValueNotEquals:
		ok, want = left != right, "not to equal"
	case parser.ValueContains:
		ok, want = strings.Contains(left, right), "to contain"
	case parser.ValueNotContains:
		ok, want = !strings.Contains(left, right), "not to contain"
	case parser.ValueEmpty:
		ok = left == ""
	case parser.ValueNotEmpty:
		ok = left != ""
	default:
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

// runFail is `fail "message"`: the test fails with the message, which expands placeholders and is masked like every printed line.
func (e *Executor) runFail(s parser.FailStep) error {
	return fmt.Errorf("%s", shownValue(e.resolve(s.Message)))
}
