package parser_test

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestParser_PointForms(t *testing.T) {
	type want struct {
		verb     parser.ActionVerb
		sel      bool
		at, end  *parser.Point
		duration int
	}
	pt := func(x, y float64, pct bool) *parser.Point { return &parser.Point{X: x, Y: y, Percent: pct} }
	for _, tc := range []struct {
		src string
		w   want
	}{
		{`tap at 50%,50%`, want{verb: parser.VerbTap, at: pt(50, 50, true)}},
		{`tap at 50% , 20.5%`, want{verb: parser.VerbTap, at: pt(50, 20.5, true)}},
		{`tap at 120,300`, want{verb: parser.VerbTap, at: pt(120, 300, false)}},
		{`double tap at 10%,90%`, want{verb: parser.VerbDoubleTap, at: pt(10, 90, true)}},
		{`long press at 0,0`, want{verb: parser.VerbLongPress, at: pt(0, 0, false)}},
		{`tap "Item" at 90%,50%`, want{verb: parser.VerbTap, sel: true, at: pt(90, 50, true)}},
		{`long press "Item" at 90%,50%`, want{verb: parser.VerbLongPress, sel: true, at: pt(90, 50, true)}},
		{`double tap #row at 5%,5%`, want{verb: parser.VerbDoubleTap, sel: true, at: pt(5, 5, true)}},
		{`tap "Item"`, want{verb: parser.VerbTap, sel: true}},
		{`swipe from 50%,80% to 50%,20%`, want{verb: parser.VerbSwipe, at: pt(50, 80, true), end: pt(50, 20, true)}},
		{`swipe from 50%,80% to 50%,20% over 500 ms`, want{verb: parser.VerbSwipe, at: pt(50, 80, true), end: pt(50, 20, true), duration: 500}},
		{`swipe from 10,500 to 300,500`, want{verb: parser.VerbSwipe, at: pt(10, 500, false), end: pt(300, 500, false)}},
	} {
		a := firstAction(t, mustParse(t, testBody(tc.src)).Tests[0].Body)
		if a.Verb != tc.w.verb || (a.Sel != nil) != tc.w.sel || a.DurationMs != tc.w.duration {
			t.Errorf("%q: verb %q sel %v duration %d; want %+v", tc.src, a.Verb, a.Sel != nil, a.DurationMs, tc.w)
		}
		if !samePoint(a.At, tc.w.at) || !samePoint(a.EndAt, tc.w.end) {
			t.Errorf("%q: at %+v end %+v; want at %+v end %+v", tc.src, a.At, a.EndAt, tc.w.at, tc.w.end)
		}
	}
}

func samePoint(a, b *parser.Point) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestParser_PointFormsRejected(t *testing.T) {
	for _, src := range []string{
		`tap at 50%`,                              // one number
		`tap at 50%,50`,                           // mixed units
		`tap at 101%,50%`,                         // out of range
		`tap at`,                                  // nothing
		`tap at 50% 50%`,                          // no comma
		`tap at 50%,50% extra`,                    // trailing text
		`tap "Item" at 90,50`,                     // pixels inside an element
		`long press at "x"`,                       // not a number
		`swipe from 50%,80%`,                      // no end
		`swipe from 50%,80% to 50,20`,             // mixed units between ends
		`swipe from 50%,80% to 50%,20% over 0 ms`, // duration out of range
		`swipe from 50%,80% to 50%,20% over 500`,  // no unit
		`swipe from 50%,80% to 50%,20% now`,       // trailing text
	} {
		if _, err := parser.ParseFile(testBody(src)); err == nil {
			t.Errorf("%q parsed without an error", src)
		}
	}
}

func TestParser_TapRepeat(t *testing.T) {
	for _, tc := range []struct {
		src          string
		times, every int
		sel, at      bool
	}{
		{`tap "Item" 3 times`, 3, 0, true, false},
		{`tap "Item" 3 times every 200 ms`, 3, 200, true, false},
		{`tap "Item" 2 times every 5 milliseconds`, 2, 5, true, false},
		{`tap "Map" at 80%,20% 3 times every 100 ms`, 3, 100, true, true},
		{`tap at 120,300 2 times`, 2, 0, false, true},
		{`tap #buy 50 times every 10000 ms if visible`, 50, 10000, true, false},
		{`tap "Item"`, 0, 0, true, false},
		{`tap 2nd "Item"`, 0, 0, true, false},
	} {
		a := firstAction(t, mustParse(t, testBody(tc.src)).Tests[0].Body)
		if a.Repeat != tc.times || a.EveryMs != tc.every || (a.Sel != nil) != tc.sel || (a.At != nil) != tc.at {
			t.Errorf("%q: repeat %d every %d sel %v at %v; want %+v", tc.src, a.Repeat, a.EveryMs, a.Sel != nil, a.At != nil, tc)
		}
	}
}

func TestParser_TapRepeatRejected(t *testing.T) {
	for _, src := range []string{
		`tap "Item" 1 times`, // one tap needs no count
		`tap "Item" 0 times`,
		`tap "Item" 51 times`,           // above the cap
		`tap "Item" 3 times every`,      // no wait
		`tap "Item" 3 times every 200`,  // no unit
		`tap "Item" 3 times every 0 ms`, // wait out of range
		`tap "Item" 3 times every 10001 ms`,
		`double tap "Item" 3 times`, // only tap repeats
		`long press at 5%,5% 2 times`,
		`tap at 50%,50% every 200 ms`, // a wait with no count
	} {
		if _, err := parser.ParseFile(testBody(src)); err == nil {
			t.Errorf("%q parsed without an error", src)
		}
	}
}
