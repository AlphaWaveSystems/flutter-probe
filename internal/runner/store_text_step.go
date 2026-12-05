package runner

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// runStoreText is `store text of <selector> as name` (FP-170): the text the widget shows goes into the variable. It is the text of the app under test, not of a
// page, so the variable is not tainted. The value is not printed (it may be private); the log says only how long it is.
func (e *Executor) runStoreText(ctx context.Context, a parser.ActionStep) error {
	if a.Sel == nil {
		return fmt.Errorf("store text of: missing selector at line %d", a.Line)
	}
	text, err := e.client.ReadText(ctx, toSelectorParam(e.resolveSelector(*a.Sel)))
	if err != nil {
		return err
	}
	e.setVar(a.Name, text, false)
	fmt.Printf("    stored %q: %d characters\n", a.Name, utf8.RuneCountInString(text))
	return nil
}

// readTextToCopy reads the text of the widget of `copy text of <selector> to clipboard` (FP-250). The copy itself, the clipboard flag and <clipboard> are
// written in runAction, where the taint rules allow them (see taint_structure_test.go). The text is the text of the app under test, so neither the clipboard
// nor the variable is tainted, and the value is not printed, only its length.
func (e *Executor) readTextToCopy(ctx context.Context, a parser.ActionStep) (string, error) {
	if a.Sel == nil {
		return "", fmt.Errorf("copy text of: missing selector at line %d", a.Line)
	}
	return e.client.ReadText(ctx, toSelectorParam(e.resolveSelector(*a.Sel)))
}

// runErase is `erase N characters` (FP-250): the focused field is backspaced N times, one press of the key the agent already presses for `press backspace`,
// so an agent that cannot press keys refuses the step with the usual message. A field that is shorter than N is emptied; the extra presses do nothing.
func (e *Executor) runErase(ctx context.Context, a parser.ActionStep) error {
	n := a.Count
	if n < 1 {
		n = parser.DefaultEraseCount
	}
	if n > parser.MaxEraseCount {
		return fmt.Errorf("erase: %d characters is more than the %d one step erases (line %d)", n, parser.MaxEraseCount, a.Line)
	}
	for i := 0; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := e.client.DeviceAction(ctx, "press_key", "backspace"); err != nil {
			return fmt.Errorf("erase: character %d of %d: %w", i+1, n, err)
		}
	}
	return nil
}
