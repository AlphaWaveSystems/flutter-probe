package runner

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-259: the state a script writes after a selector reaches the agent as the selector's state_filter, on tap and toggle (a tap), and nowhere else.
func TestSelectorStateReachesTheAgent(t *testing.T) {
	mc := runMatchScript(t, `  tap "Save"
  tap "Save" enabled
  tap #agree checked
  tap 2nd "Item" disabled
  tap exact "Home" selected
  tap "Buy" in #card focused
  toggle "Dark" checked
`)
	want := []probelink.SelectorParam{
		{Kind: "text", Text: "Save"},
		{Kind: "text", Text: "Save", State: "enabled"},
		{Kind: "id", Text: "#agree", State: "checked"},
		{Kind: "ordinal", Text: "Item", Ordinal: 2, State: "disabled"},
		{Kind: "text", Text: "Home", Match: "exact", State: "selected"},
		{Kind: "positional", Text: "Buy", Container: "card", RefIsID: true, State: "focused"},
		{Kind: "text", Text: "Dark", State: "checked"},
	}
	if len(mc.taps) != len(want) {
		t.Fatalf("taps = %d; want %d: %+v", len(mc.taps), len(want), mc.taps)
	}
	for i, w := range want {
		if mc.taps[i] != w {
			t.Errorf("tap %d = %+v; want %+v", i, mc.taps[i], w)
		}
	}
}

// `see` is not a filter: the state word after its selector is the check, so the selector it sends carries none.
func TestSeeStateIsACheckNotAFilter(t *testing.T) {
	mc := runMatchScript(t, "  see \"Save\" enabled\n  see \"Save\" is selected\n")
	for i, s := range mc.sees {
		if s.Selector.State != "" {
			t.Errorf("see %d sent a state filter %q; want the check only", i, s.Selector.State)
		}
	}
	if len(mc.sees) != 2 || mc.sees[0].Check != "enabled" || mc.sees[1].Check != "selected" {
		t.Errorf("checks = %+v", mc.sees)
	}
}

func TestSelectorStateInTheTimeline(t *testing.T) {
	cases := []struct {
		sel  parser.Selector
		want string
	}{
		{parser.Selector{Kind: parser.SelectorText, Text: "Save", State: "enabled"}, `"Save" enabled`},
		{parser.Selector{Kind: parser.SelectorID, Text: "agree", State: "checked"}, `#agree checked`},
		{parser.Selector{Kind: parser.SelectorText, Text: "Item", Match: parser.MatchExact, State: "selected"}, `exact "Item" selected`},
		{parser.Selector{Kind: parser.SelectorPositional, Text: "Buy", Container: "Alpha", State: "focused"}, `"Buy" in "Alpha" focused`},
	}
	for _, c := range cases {
		if got := selectorText(c.sel); got != c.want {
			t.Errorf("selectorText = %s; want %s", got, c.want)
		}
	}
}
