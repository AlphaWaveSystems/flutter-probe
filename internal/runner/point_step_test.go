package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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

// repeatRecorder counts taps and records when each one arrived.
type repeatRecorder struct {
	pointerRecorder
	taps   []time.Time
	failAt int // the tap number (from 1) that fails; 0 = none
}

func (r *repeatRecorder) Tap(context.Context, probelink.SelectorParam) error {
	r.taps = append(r.taps, time.Now())
	if r.failAt != 0 && len(r.taps) == r.failAt {
		return errors.New("no such widget")
	}
	return nil
}

func (r *repeatRecorder) PointerAt(ctx context.Context, p probelink.PointerParams) error {
	r.taps = append(r.taps, time.Now())
	return r.pointerRecorder.PointerAt(ctx, p)
}

// TestRepeatedTap checks the number of taps, the wait between them and the default wait of 100 ms (FP-249).
func TestRepeatedTap(t *testing.T) {
	for _, tc := range []struct {
		src     string
		taps    int
		minGap  time.Duration
		pointer bool
	}{
		{`tap "Item"`, 1, 0, false},
		{`tap "Item" 3 times every 40 ms`, 3, 40 * time.Millisecond, false},
		{`tap "Item" 2 times`, 2, 100 * time.Millisecond, false}, // Maestro's default delay
		{`tap at 50%,50% 3 times every 30 ms`, 3, 30 * time.Millisecond, true},
		{`tap "Map" at 80%,20% 2 times every 30 ms`, 2, 30 * time.Millisecond, true},
	} {
		t.Run(tc.src, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + tc.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			rec := &repeatRecorder{}
			e := &Executor{client: rec, vars: map[string]string{}}
			if err := e.runAction(context.Background(), prog.Tests[0].Body[0].(parser.ActionStep)); err != nil {
				t.Fatal(err)
			}
			if len(rec.taps) != tc.taps {
				t.Fatalf("%d taps; want %d", len(rec.taps), tc.taps)
			}
			if tc.pointer != (len(rec.got) > 0) {
				t.Errorf("point calls %d; want a point call: %v", len(rec.got), tc.pointer)
			}
			for i := 1; i < len(rec.taps); i++ {
				if gap := rec.taps[i].Sub(rec.taps[i-1]); gap < tc.minGap {
					t.Errorf("gap %d is %v; want at least %v", i, gap, tc.minGap)
				}
			}
		})
	}
}

func TestRepeatedTapStopsAtTheFirstFailure(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  tap \"Item\" 4 times every 1 ms\n")
	if err != nil {
		t.Fatal(err)
	}
	rec := &repeatRecorder{failAt: 2}
	e := &Executor{client: rec, vars: map[string]string{}}
	err = e.runAction(context.Background(), prog.Tests[0].Body[0].(parser.ActionStep))
	if err == nil || !strings.Contains(err.Error(), "tap 2 of 4") || len(rec.taps) != 2 {
		t.Fatalf("err %v after %d taps; want tap 2 of 4 and a stop", err, len(rec.taps))
	}
}

func TestRepeatedTapStopsWhenCancelled(t *testing.T) {
	prog, _ := parser.ParseFile("test \"t\"\n  tap \"Item\" 5 times every 10000 ms\n")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	rec := &repeatRecorder{}
	e := &Executor{client: rec, vars: map[string]string{}}
	start := time.Now()
	if err := e.runAction(ctx, prog.Tests[0].Body[0].(parser.ActionStep)); err == nil || time.Since(start) > 2*time.Second || len(rec.taps) != 1 {
		t.Fatalf("err %v after %v and %d taps; want a stop at the first wait", err, time.Since(start), len(rec.taps))
	}
}

func TestRepeatedTapDescription(t *testing.T) {
	e := &Executor{vars: map[string]string{}}
	for src, want := range map[string]string{
		`tap "Item" 3 times every 200 ms`:    `tap "Item" 3 times every 200 ms`,
		`tap "Item" 2 times`:                 `tap "Item" 2 times every 100 ms`,
		`tap at 50%,50% 2 times every 30 ms`: `tap at 50%,50% 2 times every 30 ms`,
		`tap "Map" at 80%,20% 2 times`:       `tap "Map" at 80%,20% 2 times every 100 ms`,
		`tap "Item"`:                         `tap "Item"`,
	} {
		prog, err := parser.ParseFile("test \"t\"\n  " + src + "\n")
		if err != nil {
			t.Fatal(err)
		}
		if got := e.stepDescription(prog.Tests[0].Body[0]); got != want {
			t.Errorf("%q described as %q; want %q", src, got, want)
		}
	}
}
