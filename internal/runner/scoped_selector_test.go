package runner

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-173: scoped selectors reach the agent with their id flags, read in the timeline and are checked by the lint.
func TestScopedSelectorParam(t *testing.T) {
	cases := []struct {
		name string
		sel  parser.Selector
		want probelink.SelectorParam
		text string
	}{
		{"id in an id container", parser.Selector{Kind: parser.SelectorPositional, Text: "buy", Container: "card", TargetID: true, RefID: true},
			probelink.SelectorParam{Kind: "positional", Text: "buy", Container: "card", TextIsID: true, RefIsID: true}, `#buy in #card`},
		{"text in an id container", parser.Selector{Kind: parser.SelectorPositional, Text: "Buy", Container: "card", RefID: true},
			probelink.SelectorParam{Kind: "positional", Text: "Buy", Container: "card", RefIsID: true}, `"Buy" in #card`},
		{"text below an id", parser.Selector{Kind: parser.SelectorRelational, Text: "Buy", Relation: "below", Anchor: "head", RefID: true},
			probelink.SelectorParam{Kind: "relational", Text: "Buy", Relation: "below", Anchor: "head", RefIsID: true}, `"Buy" below #head`},
		{"id containing text", parser.Selector{Kind: parser.SelectorContaining, Text: "card", Anchor: "Alpha", TargetID: true},
			probelink.SelectorParam{Kind: "containing", Text: "card", Anchor: "Alpha", TextIsID: true}, `#card containing "Alpha"`},
		{"plain positional", parser.Selector{Kind: parser.SelectorPositional, Text: "Buy", Container: "Alpha"},
			probelink.SelectorParam{Kind: "positional", Text: "Buy", Container: "Alpha"}, `"Buy" in "Alpha"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := toSelectorParam(c.sel)
			if got != c.want {
				t.Errorf("toSelectorParam = %+v; want %+v", got, c.want)
			}
			if text := selectorText(c.sel); text != c.text {
				t.Errorf("selectorText = %s; want %s", text, c.text)
			}
		})
	}
}

func TestScopedSelectorProblem(t *testing.T) {
	if got := selectorProblem(parser.Selector{Kind: parser.SelectorContaining, Text: "card"}); got == "" {
		t.Error("a containing selector with no operand must be reported")
	}
	if got := selectorProblem(parser.Selector{Kind: parser.SelectorContaining, Text: "card", Anchor: "Alpha"}); got != "" {
		t.Errorf("a complete containing selector reported: %s", got)
	}
}
