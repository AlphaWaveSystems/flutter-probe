package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-263: `take screenshot ... of <selector>`, `compare screenshot ... against "path" within N percent`.
func TestParser_ScreenshotSteps(t *testing.T) {
	cases := []struct {
		src      string
		verb     parser.ActionVerb
		name     string
		selText  string // "" = no selector
		baseline string
		match    float64
	}{
		{`take screenshot "a"`, parser.VerbTakeShot, "a", "", "", 0},
		{`take screenshot "a" of "Card"`, parser.VerbTakeShot, "a", "Card", "", 0},
		{`take screenshot called "a" of #card`, parser.VerbTakeShot, "a", "#card", "", 0},
		{`take screenshot of "Card"`, parser.VerbTakeShot, "", "Card", "", 0},
		{`compare screenshot "a"`, parser.VerbCompareShot, "a", "", "", 0},
		{`compare screenshot "a" within 95 percent`, parser.VerbCompareShot, "a", "", "", 95},
		{`compare screenshot "a" within 99.5 percent`, parser.VerbCompareShot, "a", "", "", 99.5},
		{`compare screenshot "a" within 100 percent`, parser.VerbCompareShot, "a", "", "", 100},
		{`compare screenshot "a" against "base/a.png"`, parser.VerbCompareShot, "a", "", "base/a.png", 0},
		{`compare screenshot "a" of "Card" against "a.png" within 90 percent`, parser.VerbCompareShot, "a", "Card", "a.png", 90},
		{`compare screenshot called "a" of #card within 80 percent`, parser.VerbCompareShot, "a", "#card", "", 80},
	}
	for _, tc := range cases {
		prog, err := parser.ParseFile(testBody(tc.src))
		if err != nil {
			t.Errorf("%q: %v", tc.src, err)
			continue
		}
		if len(prog.Tests[0].Body) != 1 {
			t.Errorf("%q: %d steps, want 1: %+v", tc.src, len(prog.Tests[0].Body), prog.Tests[0].Body)
			continue
		}
		a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
		if !ok || a.Verb != tc.verb || a.Name != tc.name || a.BaselinePath != tc.baseline || a.MatchPercent != tc.match {
			t.Errorf("%q parsed as %+v", tc.src, prog.Tests[0].Body[0])
			continue
		}
		if (tc.selText == "") != (a.Sel == nil) || (a.Sel != nil && a.Sel.Text != tc.selText) {
			t.Errorf("%q: selector = %+v, want %q", tc.src, a.Sel, tc.selText)
		}
	}
}

func TestParser_ScreenshotStepErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{`compare screenshot "a" within 0 percent`, "out of range"},
		{`compare screenshot "a" within 101 percent`, "out of range"},
		{`compare screenshot "a" within 95`, "needs the word percent"},
		{`compare screenshot "a" within percent`, "needs a percentage"},
		{`compare screenshot "a" against`, "baseline image path in quotes"},
		{`compare screenshot "a" against ""`, "needs a baseline path"},
		{`compare screenshot "a" within 95 percent against "a.png"`, "is not part of the step"},
		{`compare screenshot "a" against "a.png" of "Card"`, "is not part of the step"},
		{`compare screenshot "a" within 95 percent extra`, "is not part of the step"},
	}
	for _, tc := range cases {
		_, err := parser.ParseFile(testBody(tc.src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v, want it to contain %q", tc.src, err, tc.want)
		}
	}
}

// `within N seconds` stays a timeout on every other step, and a screenshot step keeps it too.
func TestParser_ScreenshotWithinSecondsStaysATimeout(t *testing.T) {
	prog, err := parser.ParseFile(testBody(`compare screenshot "a" within 5 seconds`))
	if err != nil {
		t.Fatal(err)
	}
	ts, ok := prog.Tests[0].Body[0].(parser.TimedStep)
	if !ok {
		t.Fatalf("parsed as %+v", prog.Tests[0].Body[0])
	}
	if a, ok := ts.Inner.(parser.ActionStep); !ok || a.MatchPercent != 0 {
		t.Errorf("inner = %+v", ts.Inner)
	}
}
