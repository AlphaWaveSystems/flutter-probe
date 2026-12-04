package runner

import (
	"context"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

type pointerRecorder struct {
	fakeAIClient
	got   []probelink.PointerParams
	other int // calls to the selector-based methods; a point step must not make any
}

func (r *pointerRecorder) PointerAt(_ context.Context, p probelink.PointerParams) error {
	r.got = append(r.got, p)
	return nil
}
func (r *pointerRecorder) Tap(context.Context, probelink.SelectorParam) error { r.other++; return nil }
func (r *pointerRecorder) LongPress(context.Context, probelink.SelectorParam) error {
	r.other++
	return nil
}
func (r *pointerRecorder) DoubleTap(context.Context, probelink.SelectorParam) error {
	r.other++
	return nil
}
func (r *pointerRecorder) Swipe(context.Context, string, *probelink.SelectorParam, int, int) error {
	r.other++
	return nil
}

// TestPointStepsReachTheAgent runs each point form from its ProbeScript source and checks what the agent is asked to do.
func TestPointStepsReachTheAgent(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want probelink.PointerParams
	}{
		{`tap at 50%,50%`, probelink.PointerParams{Kind: probelink.PointTap, X: 50, Y: 50, Percent: true}},
		{`tap at 120,300`, probelink.PointerParams{Kind: probelink.PointTap, X: 120, Y: 300}},
		{`double tap at 10%,20%`, probelink.PointerParams{Kind: probelink.PointDoubleTap, X: 10, Y: 20, Percent: true}},
		{`long press at 5%,5%`, probelink.PointerParams{Kind: probelink.PointLongPress, X: 5, Y: 5, Percent: true}},
		{`swipe from 50%,80% to 50%,20% over 400 ms`, probelink.PointerParams{Kind: probelink.PointSwipe, X: 50, Y: 80, X2: 50, Y2: 20, Percent: true, DurationMs: 400}},
		{`long press "Item" at 90%,50%`, probelink.PointerParams{Kind: probelink.PointLongPress, X: 90, Y: 50, Percent: true,
			Selector: &probelink.SelectorParam{Kind: "text", Text: "Item"}}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + tc.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			a := prog.Tests[0].Body[0].(parser.ActionStep)
			rec := &pointerRecorder{}
			e := &Executor{client: rec, vars: map[string]string{}}
			if err := e.runAction(context.Background(), a); err != nil {
				t.Fatal(err)
			}
			if len(rec.got) != 1 || rec.other != 0 {
				t.Fatalf("PointerAt calls %d, selector calls %d; want 1 and 0", len(rec.got), rec.other)
			}
			g := rec.got[0]
			if g.Kind != tc.want.Kind || g.X != tc.want.X || g.Y != tc.want.Y || g.X2 != tc.want.X2 || g.Y2 != tc.want.Y2 ||
				g.Percent != tc.want.Percent || g.DurationMs != tc.want.DurationMs || (g.Selector == nil) != (tc.want.Selector == nil) {
				t.Errorf("got %+v; want %+v", g, tc.want)
			}
			if g.Selector != nil && g.Selector.Text != tc.want.Selector.Text {
				t.Errorf("selector %+v; want %+v", g.Selector, tc.want.Selector)
			}
		})
	}
}

func TestPointDescription(t *testing.T) {
	prog, _ := parser.ParseFile("test \"t\"\n  tap at 50%,50%\n  swipe from 1,2 to 3,4\n  long press \"X\" at 9%,9%\n  tap \"X\"\n")
	e := &Executor{vars: map[string]string{}}
	want := []string{"tap at 50%,50%", "swipe from 1,2 to 3,4", `long press "X" at 9%,9%`, `tap "X"`}
	for i, st := range prog.Tests[0].Body {
		if got := e.stepDescription(st); got != want[i] {
			t.Errorf("step %d described %q; want %q", i, got, want[i])
		}
	}
}
