package parser

import "testing"

// FP-173: the scoped selector forms with an #id operand and `containing`.
func TestScopedSelectors(t *testing.T) {
	cases := []struct {
		src  string
		want Selector
	}{
		{`tap "Buy" in "Alpha"`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "Alpha"}},
		{`tap "Buy" in #card_a`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "card_a", RefID: true}},
		{`tap #buy_b in #card_b`, Selector{Kind: SelectorPositional, Text: "buy_b", Container: "card_b", TargetID: true, RefID: true}},
		{`tap #buy_b in "Beta"`, Selector{Kind: SelectorPositional, Text: "buy_b", Container: "Beta", TargetID: true}},
		{`tap "Buy" below #header`, Selector{Kind: SelectorRelational, Text: "Buy", Relation: "below", Anchor: "header", RefID: true}},
		{`tap #buy above "Footer"`, Selector{Kind: SelectorRelational, Text: "buy", Relation: "above", Anchor: "Footer", TargetID: true}},
		{`tap #back left of #next`, Selector{Kind: SelectorRelational, Text: "back", Relation: "left_of", Anchor: "next", TargetID: true, RefID: true}},
		{`tap "Next" right of #back`, Selector{Kind: SelectorRelational, Text: "Next", Relation: "right_of", Anchor: "back", RefID: true}},
		{`tap #card_a containing "Alpha"`, Selector{Kind: SelectorContaining, Text: "card_a", Anchor: "Alpha", TargetID: true}},
		{`tap "Row" containing #badge`, Selector{Kind: SelectorContaining, Text: "Row", Anchor: "badge", RefID: true}},
		{`tap #a containing #b`, Selector{Kind: SelectorContaining, Text: "a", Anchor: "b", TargetID: true, RefID: true}},
		// What parsed before keeps its reading.
		{`tap #buy`, Selector{Kind: SelectorID, Text: "#buy"}},
		{`tap "Buy"`, Selector{Kind: SelectorText, Text: "Buy"}},
		{`tap "Buy" below "Header"`, Selector{Kind: SelectorRelational, Text: "Buy", Relation: "below", Anchor: "Header"}},
		{`tap "Buy" below`, Selector{Kind: SelectorRelational, Text: "Buy", Relation: "below"}},
	}
	for _, c := range cases {
		t.Run(c.src, func(t *testing.T) {
			prog, err := ParseFile("test \"t\"\n  " + c.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			body := prog.Tests[0].Body
			if len(body) != 1 {
				t.Fatalf("want one step, got %d", len(body))
			}
			a, ok := body[0].(ActionStep)
			if !ok || a.Sel == nil {
				t.Fatalf("want an action with a selector, got %#v", body[0])
			}
			if *a.Sel != c.want {
				t.Errorf("selector = %+v; want %+v", *a.Sel, c.want)
			}
		})
	}
}

// An #id followed by a word that starts a suffix but has no operand keeps the reading it always had.
func TestScopedSelectorsNeedAnOperand(t *testing.T) {
	for _, src := range []string{`see #x in webview`, `wait until #x appears`, `see #x below 5 ms`, `tap #x`} {
		t.Run(src, func(t *testing.T) {
			prog, err := ParseFile("test \"t\"\n  " + src + "\n")
			if err != nil {
				return // other readings are free to be errors; what matters is no scoped selector
			}
			for _, st := range prog.Tests[0].Body {
				if a, ok := st.(ActionStep); ok && a.Sel != nil && (a.Sel.Kind == SelectorPositional || a.Sel.Kind == SelectorContaining) {
					t.Errorf("%q read as a scoped selector: %+v", src, *a.Sel)
				}
				if as, ok := st.(AssertStep); ok && as.Sel.Kind != SelectorID && as.Sel.Kind != SelectorText {
					t.Errorf("%q read as a scoped selector: %+v", src, as.Sel)
				}
			}
		})
	}
}
