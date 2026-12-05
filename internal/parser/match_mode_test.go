package parser

import "testing"

// FP-258: `exact "..."` and `regex "..."` before a quoted text say how it is compared. In a ProbeScript string a backslash is written twice, so the
// regular expression \d+ is "\\d+".
func TestTextMatchModes(t *testing.T) {
	cases := []struct {
		src  string
		want Selector
	}{
		{`tap exact "Item 1"`, Selector{Kind: SelectorText, Text: "Item 1", Match: MatchExact}},
		{`tap regex "Item \\d+"`, Selector{Kind: SelectorText, Text: `Item \d+`, Match: MatchRegex}},
		{`tap on regex "Order #\\d+"`, Selector{Kind: SelectorText, Text: `Order #\d+`, Match: MatchRegex}},
		{`tap Regex "Item.*"`, Selector{Kind: SelectorText, Text: "Item.*", Match: MatchRegex}},
		{`tap 2nd regex "Item \\d+"`, Selector{Kind: SelectorOrdinal, Text: `Item \d+`, Ordinal: 2, Match: MatchRegex}},
		{`tap exact "Buy" in "Alpha"`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "Alpha", Match: MatchExact}},
		{`tap exact "Buy" in #card`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "card", RefID: true, Match: MatchExact}},
		{`tap regex "Item \\d+" below "Header"`, Selector{Kind: SelectorRelational, Text: `Item \d+`, Relation: "below", Anchor: "Header", Match: MatchRegex}},
		{`tap regex "Row.*" containing #badge`, Selector{Kind: SelectorContaining, Text: "Row.*", Anchor: "badge", RefID: true, Match: MatchRegex}},
		// What parsed before keeps its reading: no mode, a substring.
		{`tap "Item 1"`, Selector{Kind: SelectorText, Text: "Item 1"}},
		{`tap "regex"`, Selector{Kind: SelectorText, Text: "regex"}},
		{`tap #exact`, Selector{Kind: SelectorID, Text: "#exact"}},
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

// The mode is read wherever a selector is: every action verb and the assertions, with their other parts intact.
func TestTextMatchModesInEveryStep(t *testing.T) {
	actions := []string{
		`long press regex "Item \\d+"`, `double tap exact "Item 1"`, `clear regex "Name.*"`, `toggle exact "Dark"`,
		`type "x" into regex "Field \\d"`, `scroll down regex "Item \\d+"`, `swipe left on exact "Card"`,
		`tap regex "Item \\d+" if visible optional`,
	}
	for _, src := range actions {
		t.Run(src, func(t *testing.T) {
			prog, err := ParseFile("test \"t\"\n  " + src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			a, ok := prog.Tests[0].Body[0].(ActionStep)
			if !ok || a.Sel == nil || a.Sel.Match == "" {
				t.Fatalf("no match mode on the selector of %q: %#v", src, prog.Tests[0].Body[0])
			}
		})
	}
	asserts := []struct {
		src     string
		negated bool
		count   int
		match   string
		pattern string
	}{
		{`see regex "Item \\d+"`, false, 0, MatchRegex, ""},
		{`see exact "Item 1"`, false, 0, MatchExact, ""},
		{`don't see exact "Item 1"`, true, 0, MatchExact, ""},
		{`see exactly 3 regex "Item \\d+"`, false, 3, MatchRegex, ""},
		{`see regex "Total.*" matching "[0-9]+"`, false, 0, MatchRegex, "[0-9]+"},
		{`see exact "Save" is enabled`, false, 0, MatchExact, ""},
	}
	for _, c := range asserts {
		t.Run(c.src, func(t *testing.T) {
			prog, err := ParseFile("test \"t\"\n  " + c.src + "\n")
			if err != nil {
				t.Fatal(err)
			}
			a, ok := prog.Tests[0].Body[0].(AssertStep)
			if !ok {
				t.Fatalf("want an assertion, got %#v", prog.Tests[0].Body[0])
			}
			if a.Sel.Match != c.match || a.Negated != c.negated || a.Count != c.count || a.Pattern != c.pattern {
				t.Errorf("got match %q negated %v count %d pattern %q; want %q %v %d %q", a.Sel.Match, a.Negated, a.Count, a.Pattern, c.match, c.negated, c.count, c.pattern)
			}
		})
	}
}
