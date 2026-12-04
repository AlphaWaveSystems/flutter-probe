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
