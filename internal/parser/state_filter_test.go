package parser

import "testing"

// FP-259: a state word after the selector of an action keeps only the widgets in that state (`tap "Save" enabled`). The word is part of the selector, so it
// composes with an ordinal and with the scoped forms, and it is written after the selector, before the point, the repeat and the modifiers.
func TestStateFilterOnSelectors(t *testing.T) {
	cases := []struct {
		src  string
		want Selector
	}{
		{`tap "Save" enabled`, Selector{Kind: SelectorText, Text: "Save", State: "enabled"}},
		{`tap "Save" disabled`, Selector{Kind: SelectorText, Text: "Save", State: "disabled"}},
		{`tap #agree checked`, Selector{Kind: SelectorID, Text: "#agree", State: "checked"}},
		{`tap "Home" selected`, Selector{Kind: SelectorText, Text: "Home", State: "selected"}},
		{`tap "Email" focused`, Selector{Kind: SelectorText, Text: "Email", State: "focused"}},
		{`tap #name filled`, Selector{Kind: SelectorID, Text: "#name", State: "filled"}},
		{`tap #name empty`, Selector{Kind: SelectorID, Text: "#name", State: "empty"}},
		{`tap Selected`, Selector{Kind: SelectorType, Text: "Selected"}},
		{`tap 2nd "Item" enabled`, Selector{Kind: SelectorOrdinal, Text: "Item", Ordinal: 2, State: "enabled"}},
		{`tap exact "Save" enabled`, Selector{Kind: SelectorText, Text: "Save", Match: MatchExact, State: "enabled"}},
		{`tap "Buy" in #card checked`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "card", RefID: true, State: "checked"}},
		{`tap "Buy" below "Header" enabled`, Selector{Kind: SelectorRelational, Text: "Buy", Relation: "below", Anchor: "Header", State: "enabled"}},
		{`tap #card containing "Alpha" selected`, Selector{Kind: SelectorContaining, Text: "card", TargetID: true, Anchor: "Alpha", State: "selected"}},
		{`tap "Save" enabled at 50%,50%`, Selector{Kind: SelectorText, Text: "Save", State: "enabled"}},
		{`tap "Save" enabled 3 times`, Selector{Kind: SelectorText, Text: "Save", State: "enabled"}},
		{`tap "Save" enabled if visible optional`, Selector{Kind: SelectorText, Text: "Save", State: "enabled"}},
		{`long press "Row" selected`, Selector{Kind: SelectorText, Text: "Row", State: "selected"}},
		{`double tap #x enabled`, Selector{Kind: SelectorID, Text: "#x", State: "enabled"}},
		{`clear #name filled`, Selector{Kind: SelectorID, Text: "#name", State: "filled"}},
		{`toggle "Dark" checked`, Selector{Kind: SelectorText, Text: "Dark", State: "checked"}},
		{`type "x" into "Email" focused`, Selector{Kind: SelectorText, Text: "Email", State: "focused"}},
		{`type "x" into #email field enabled`, Selector{Kind: SelectorID, Text: "#email", State: "enabled"}},
		// What parsed before keeps its reading: no state.
		{`tap "Save"`, Selector{Kind: SelectorText, Text: "Save"}},
		{`tap "Save" in #save`, Selector{Kind: SelectorPositional, Text: "Save", Container: "save", RefID: true}},
		{`tap "enabled"`, Selector{Kind: SelectorText, Text: "enabled"}},
	}
	for _, c := range cases {
		t.Run(c.src, func(t *testing.T) {
			prog, err := ParseFile("test \"t\"\n  " + c.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			body := prog.Tests[0].Body
			if len(body) != 1 {
				t.Fatalf("want one step, got %d: %#v", len(body), body)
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

// `see` keeps its own `is <state>` check, which asserts: the word after its selector is the check, not a filter on the selector.
func TestStateWordAfterSeeIsTheCheck(t *testing.T) {
	prog, err := ParseFile("test \"t\"\n  see \"Save\" enabled\n  don't see \"Save\" is enabled\n")
	if err != nil {
		t.Fatal(err)
	}
	for i, st := range prog.Tests[0].Body {
		a, ok := st.(AssertStep)
		if !ok {
			t.Fatalf("step %d: want an assertion, got %#v", i, st)
		}
		if a.Sel.State != "" || a.Check != StateEnabled {
			t.Errorf("step %d: selector state %q, check %v; want no filter and StateEnabled", i, a.Sel.State, a.Check)
		}
	}
}

// The state of a filter is also what the step's other parts read around it.
func TestStateFilterKeepsTheStepsOtherParts(t *testing.T) {
	prog, err := ParseFile("test \"t\"\n  tap \"Save\" enabled 3 times every 200 ms if visible optional\n  tap #card enabled at 10%,20%\n")
	if err != nil {
		t.Fatal(err)
	}
	a := prog.Tests[0].Body[0].(ActionStep)
	if a.Repeat != 3 || a.EveryMs != 200 || !a.IfVisible || !a.Optional {
		t.Errorf("repeat %d every %d ifVisible %v optional %v; want 3 200 true true", a.Repeat, a.EveryMs, a.IfVisible, a.Optional)
	}
	b := prog.Tests[0].Body[1].(ActionStep)
	if b.At == nil {
		t.Errorf("the at-point after a state was lost: %#v", b)
	}
}
