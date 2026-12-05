package runner

import (
	"context"
	"fmt"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// pointerStep runs a tap, double tap, long press or swipe that names a point (FP-169).
func (e *Executor) pointerStep(ctx context.Context, a parser.ActionStep) error {
	p := probelink.PointerParams{X: a.At.X, Y: a.At.Y, Percent: a.At.Percent, DurationMs: a.DurationMs}
	switch a.Verb {
	case parser.VerbTap:
		p.Kind = probelink.PointTap
	case parser.VerbDoubleTap:
		p.Kind = probelink.PointDoubleTap
	case parser.VerbLongPress:
		p.Kind = probelink.PointLongPress
	case parser.VerbSwipe:
		p.Kind = probelink.PointSwipe
		if a.EndAt == nil {
			return fmt.Errorf("swipe from a point: missing the end point at line %d", a.Line)
		}
		p.X2, p.Y2 = a.EndAt.X, a.EndAt.Y
	default:
		return fmt.Errorf("step at line %d cannot take a point", a.Line)
	}
	if a.Sel != nil {
		sp := toSelectorParam(e.resolveSelector(*a.Sel))
		p.Selector = &sp
	}
	return e.client.PointerAt(ctx, p)
}

func pointText(p *parser.Point) string {
	if p.Percent {
		return fmt.Sprintf("%g%%,%g%%", p.X, p.Y)
	}
	return fmt.Sprintf("%g,%g", p.X, p.Y)
}

// pointDescription is the log line of a step with a point, or "" when the step has none.
func pointDescription(a parser.ActionStep) string {
	if a.At == nil {
		return ""
	}
	if a.Verb == parser.VerbSwipe && a.EndAt != nil {
		return fmt.Sprintf("swipe from %s to %s", pointText(a.At), pointText(a.EndAt))
	}
	word := map[parser.ActionVerb]string{parser.VerbTap: "tap", parser.VerbDoubleTap: "double tap", parser.VerbLongPress: "long press"}[a.Verb]
	if a.Sel != nil {
		return fmt.Sprintf("%s %q at %s", word, a.Sel.Text, pointText(a.At))
	}
	return fmt.Sprintf("%s at %s", word, pointText(a.At))
}

// repeatSuffix is the log text of a repeated tap: " 3 times every 200 ms", or "" for a single tap (FP-249).
func repeatSuffix(a parser.ActionStep) string {
	if a.Repeat < 2 {
		return ""
	}
	return fmt.Sprintf(" %d times every %d ms", a.Repeat, tapEvery(a))
}

// tapEvery is the wait between two taps of a repeated tap: the step's own, or Maestro's default of 100 ms.
func tapEvery(a parser.ActionStep) int {
	if a.EveryMs > 0 {
		return a.EveryMs
	}
	return parser.DefaultTapEveryMs
}

// repeatTap runs tap once, or Repeat times with the wait between two taps (FP-249). It stops at the first tap that fails and says which one
// of the series it was. The wait honours the context, so a cancelled run does not keep tapping.
func (e *Executor) repeatTap(ctx context.Context, a parser.ActionStep, tap func() error) error {
	if a.Repeat < 2 {
		return tap()
	}
	wait := time.Duration(tapEvery(a)) * time.Millisecond
	for i := 1; i <= a.Repeat; i++ {
		if i > 1 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		if err := tap(); err != nil {
			return fmt.Errorf("tap %d of %d: %w", i, a.Repeat, err)
		}
	}
	return nil
}
