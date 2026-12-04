package runner

import (
	"context"
	"fmt"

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
