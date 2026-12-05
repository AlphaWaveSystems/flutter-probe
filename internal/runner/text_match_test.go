package runner

import (
	"context"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// matchClient records what the agent would be asked.
type matchClient struct {
	*scriptedClient
	taps []probelink.SelectorParam
	sees []probelink.SeeParams
}

func (m *matchClient) Tap(ctx context.Context, sel probelink.SelectorParam) error {
	m.taps = append(m.taps, sel)
	return nil
}

func (m *matchClient) See(ctx context.Context, p probelink.SeeParams) error {
	m.sees = append(m.sees, p)
	return nil
}

func runMatchScript(t *testing.T, body string) *matchClient {
	t.Helper()
	prog, err := parser.ParseFile("test \"t\"\n" + body)
	if err != nil {
		t.Fatal(err)
	}
	mc := &matchClient{scriptedClient: &scriptedClient{fakeAIClient: &fakeAIClient{}, tapAlwaysOK: true, seeAlwaysOK: true}}
	e := NewExecutor(mc, nil, nil, 5*time.Second, false)
	for _, st := range prog.Tests[0].Body {
		if err := e.dispatchStep(context.Background(), context.Background(), st); err != nil {
			t.Fatal(err)
		}
	}
	return mc
}

// FP-258: the mode a script writes reaches the agent on the selector of a tap and of a see, with the text as written ("Item 1" is not "Item 10").
func TestTextMatchReachesTheAgent(t *testing.T) {
	mc := runMatchScript(t, `  tap "Item 1"
  tap exact "Item 1"
  tap regex "Item \\d+"
  tap 2nd regex "Item \\d+"
  see exact "Item 1"
  see exactly 3 regex "Item \\d+"
  don't see regex "Order #\\d+"
`)
	wantTaps := []probelink.SelectorParam{
		{Kind: "text", Text: "Item 1"},
		{Kind: "text", Text: "Item 1", Match: "exact"},
		{Kind: "text", Text: `Item \d+`, Match: "regex"},
		{Kind: "ordinal", Text: `Item \d+`, Ordinal: 2, Match: "regex"},
	}
	if len(mc.taps) != len(wantTaps) {
		t.Fatalf("taps = %d; want %d", len(mc.taps), len(wantTaps))
	}
	for i, w := range wantTaps {
		if mc.taps[i] != w {
			t.Errorf("tap %d = %+v; want %+v", i, mc.taps[i], w)
		}
	}
	wantSees := []probelink.SelectorParam{
		{Kind: "text", Text: "Item 1", Match: "exact"},
		{Kind: "text", Text: `Item \d+`, Match: "regex"},
		{Kind: "text", Text: `Order #\d+`, Match: "regex"},
	}
	if len(mc.sees) != len(wantSees) {
		t.Fatalf("sees = %d; want %d", len(mc.sees), len(wantSees))
	}
	for i, w := range wantSees {
		if mc.sees[i].Selector != w {
			t.Errorf("see %d = %+v; want %+v", i, mc.sees[i].Selector, w)
		}
	}
	if mc.sees[1].Count != 3 || !mc.sees[2].Negated {
		t.Errorf("count/negation lost: %+v %+v", mc.sees[1], mc.sees[2])
	}
}

// --match-whole makes a selector without a mode of its own whole-text; its own mode wins, and ids and widget types are not text.
func TestWholeMatchingOption(t *testing.T) {
	SetWholeMatching(true)
	t.Cleanup(func() { SetWholeMatching(false) })
	cases := []struct {
		name string
		sel  parser.Selector
		want string
	}{
		{"plain text", parser.Selector{Kind: parser.SelectorText, Text: "Item 1"}, "exact"},
		{"ordinal", parser.Selector{Kind: parser.SelectorOrdinal, Text: "Item 1", Ordinal: 2}, "exact"},
		{"own regex wins", parser.Selector{Kind: parser.SelectorText, Text: "Item.*", Match: parser.MatchRegex}, "regex"},
		{"id", parser.Selector{Kind: parser.SelectorID, Text: "#buy"}, ""},
		{"type", parser.Selector{Kind: parser.SelectorType, Text: "ElevatedButton"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := toSelectorParam(c.sel).Match; got != c.want {
				t.Errorf("match = %q; want %q", got, c.want)
			}
		})
	}
	SetWholeMatching(false)
	if got := toSelectorParam(parser.Selector{Kind: parser.SelectorText, Text: "Item 1"}).Match; got != "" {
		t.Errorf("match with the option off = %q; want none (a substring)", got)
	}
}

func TestTextMatchInTheTimeline(t *testing.T) {
	cases := []struct {
		sel  parser.Selector
		want string
	}{
		{parser.Selector{Kind: parser.SelectorText, Text: "Item 1", Match: parser.MatchExact}, `exact "Item 1"`},
		{parser.Selector{Kind: parser.SelectorText, Text: `Item \d+`, Match: parser.MatchRegex}, `regex "Item \\d+"`},
		{parser.Selector{Kind: parser.SelectorPositional, Text: "Buy", Container: "Alpha", Match: parser.MatchExact}, `exact "Buy" in "Alpha"`},
	}
	for _, c := range cases {
		if got := selectorText(c.sel); got != c.want {
			t.Errorf("selectorText = %s; want %s", got, c.want)
		}
	}
}

// A selector that says how it matches is not warned about as a possible substring count check.
func TestExactCountCheckIsNotWarned(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  see \"0 items\"\n  see exact \"0 items\"\n  see regex \"0 items\"\n")
	if err != nil {
		t.Fatal(err)
	}
	warns := substringCountWarnings("test \"t\"", prog.Tests[0].Body)
	if len(warns) != 1 || warns[0].Line != 2 {
		t.Errorf("warnings = %+v; want one, on line 2 (the plain `see \"0 items\"`)", warns)
	}
}
