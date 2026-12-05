package parser

import "testing"

// FP-241: a positional selector may name more than one container (`"Buy" in #row in #list`) and a containing selector several operands
// (`#card containing "A" and "B"`); an #id may carry ${NAME}.
func TestSelectorChains(t *testing.T) {
	refs := func(r ...ScopeRef) ScopeRefs { return NewScopeRefs(r) }
	cases := []struct {
		src  string
		want Selector
	}{
		{`tap "Buy" in #row in #list`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "row", RefID: true, Ancestors: refs(ScopeRef{Text: "list", ID: true})}},
		{`tap "Buy" in #row in "List" in #page`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "row", RefID: true, Ancestors: refs(ScopeRef{Text: "List"}, ScopeRef{Text: "page", ID: true})}},
		{`tap #buy in #row in #list`, Selector{Kind: SelectorPositional, Text: "buy", TargetID: true, Container: "row", RefID: true, Ancestors: refs(ScopeRef{Text: "list", ID: true})}},
		{`tap exact "Buy" in "Row" in "List"`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "Row", Match: MatchExact, Ancestors: refs(ScopeRef{Text: "List"})}},
		{`tap "Buy" in "Row" in "List" enabled`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "Row", State: "enabled", Ancestors: refs(ScopeRef{Text: "List"})}},
		{`tap #card containing "A" and "B"`, Selector{Kind: SelectorContaining, Text: "card", TargetID: true, Anchor: "A", Also: refs(ScopeRef{Text: "B"})}},
		{`tap #card containing "A" and #star and "C"`, Selector{Kind: SelectorContaining, Text: "card", TargetID: true, Anchor: "A", Also: refs(ScopeRef{Text: "star", ID: true}, ScopeRef{Text: "C"})}},
		{`tap "Row" containing #badge and "New"`, Selector{Kind: SelectorContaining, Text: "Row", Anchor: "badge", RefID: true, Also: refs(ScopeRef{Text: "New"})}},
		{`tap #card_${N}`, Selector{Kind: SelectorID, Text: "#card_${N}"}},
		{`tap #${ROW_ID}`, Selector{Kind: SelectorID, Text: "#${ROW_ID}"}},
		{`tap "Buy" in #${ROW_ID}`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "${ROW_ID}", RefID: true}},
		{`tap #${ROW_ID} containing "A"`, Selector{Kind: SelectorContaining, Text: "${ROW_ID}", TargetID: true, Anchor: "A"}},
		// What parsed before keeps its reading.
		{`tap "Buy" in "Row"`, Selector{Kind: SelectorPositional, Text: "Buy", Container: "Row"}},
		{`tap #card containing "A"`, Selector{Kind: SelectorContaining, Text: "card", TargetID: true, Anchor: "A"}},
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

// The extra `in` and `and` count only when a quoted text or an #id follows, so a line that read another way before still does.
func TestSelectorChainsLeaveOtherLinesAlone(t *testing.T) {
	cases := []struct{ name, src, wantContainer string }{
		{"in webview after a container", `see "x" in "Page" in webview`, "Page"},
		{"in webview with a name", `see "x" in "Page" in webview "Checkout"`, "Page"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prog, err := ParseFile("test \"t\"\n  " + c.src + "\n")
			if err != nil {
				return // a form that never parsed stays an error: nothing to keep
			}
			for _, st := range prog.Tests[0].Body {
				if a, ok := st.(AssertStep); ok && a.Sel.Kind == SelectorPositional && len(a.Sel.Ancestors.List()) != 0 {
					t.Errorf("%q read `in webview` as a container: %+v", c.src, a.Sel)
				}
			}
		})
	}
}

// A selector with scopes and one without compare unequal, and the JSON keeps the list as an array (the form the agent reads).
func TestScopeRefsAreComparableAndEncodeAsAnArray(t *testing.T) {
	a := Selector{Kind: SelectorPositional, Text: "Buy", Container: "Row", Ancestors: NewScopeRefs([]ScopeRef{{Text: "list", ID: true}})}
	b := Selector{Kind: SelectorPositional, Text: "Buy", Container: "Row"}
	if a == b {
		t.Error("a selector with an outer container equals one without")
	}
	if got := string(a.Ancestors); got != `[{"text":"list","is_id":true}]` {
		t.Errorf("ancestors text = %s", got)
	}
	if list := a.Ancestors.List(); len(list) != 1 || list[0] != (ScopeRef{Text: "list", ID: true}) {
		t.Errorf("List() = %+v", list)
	}
	if NewScopeRefs(nil) != "" || len(ScopeRefs("").List()) != 0 {
		t.Error("no refs must be the empty value")
	}
	if got := ScopeRefs("").With(ScopeRef{Text: "x"}); got != `[{"text":"x"}]` {
		t.Errorf("With on empty = %s", got)
	}
}

// An unset ${NAME} id is lexed as one #id token, so a lint or a run sees the variable.
func TestIDWithAVariableLexesAsOneToken(t *testing.T) {
	toks, err := NewLexer("tap #card_${N}x \"y\"\n").Tokenize()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, tk := range toks {
		if tk.Type == TOKEN_ID {
			ids = append(ids, tk.Literal)
		}
	}
	if len(ids) != 1 || ids[0] != "#card_${N}x" {
		t.Errorf("id tokens = %v; want [#card_${N}x]", ids)
	}
	// a hash that starts a comment stays a comment
	toks, err = NewLexer("tap \"y\" # ${N} is the row\n").Tokenize()
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range toks {
		if tk.Type == TOKEN_ID {
			t.Errorf("a comment lexed as an id: %v", tk)
		}
	}
}

// Edge cases of an #id that holds ${...}: several references, an unset-looking name, and the forms that stay what they were (a comment, a name with a
// space or a quote inside the braces, an empty or an unclosed reference).
func TestIDWithAVariableEdgeCases(t *testing.T) {
	cases := []struct {
		name, line string
		wantIDs    []string
	}{
		{"two references", `tap #${A}_${B}`, []string{"#${A}_${B}"}},
		{"a default", `tap #row_${N:-1}`, []string{"#row_${N:-1}"}},
		{"after a dash", `tap #row-${N}`, []string{"#row-${N}"}},
		{"empty reference is a comment", `tap "x" #${}`, nil},
		{"unclosed reference is a comment", `tap "x" #${N`, nil},
		{"a space inside is a comment", `tap "x" #${N M}`, nil},
		{"a quote inside is a comment", `tap "x" #${N"}`, nil},
		{"a plain id is as before", `tap #plain_id`, []string{"#plain_id"}},
		{"a dollar without a brace is not a reference", `tap #a$b`, []string{"#a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			toks, err := NewLexer(c.line + "\n").Tokenize()
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, tk := range toks {
				if tk.Type == TOKEN_ID {
					ids = append(ids, tk.Literal)
				}
			}
			if len(ids) != len(c.wantIDs) {
				t.Fatalf("ids = %v; want %v", ids, c.wantIDs)
			}
			for i := range ids {
				if ids[i] != c.wantIDs[i] {
					t.Errorf("id %d = %q; want %q", i, ids[i], c.wantIDs[i])
				}
			}
		})
	}
}

// Failure and combination cases of the chain syntax: an `in` or `and` with nothing usable after it is left for whatever read it before, and the chain composes
// with an ordinal-free target, a state word and a modifier.
func TestSelectorChainsEdgeCases(t *testing.T) {
	// `and` with no operand after it does not end up in the selector; the line is not an error that this feature makes.
	prog, err := ParseFile("test \"t\"\n  tap #card containing \"A\" and\n")
	if err == nil {
		a := prog.Tests[0].Body[0].(ActionStep)
		if a.Sel.Also != "" {
			t.Errorf("a dangling and added an operand: %s", a.Sel.Also)
		}
	}
	// a state word and a modifier follow the last scope
	prog, err = ParseFile("test \"t\"\n  tap #card containing \"A\" and \"B\" enabled if visible optional\n  tap \"Buy\" in #a in #b in #c in #d\n")
	if err != nil {
		t.Fatal(err)
	}
	first := prog.Tests[0].Body[0].(ActionStep)
	if first.Sel.State != "enabled" || len(first.Sel.Also.List()) != 1 {
		t.Errorf("state or operand lost: %+v", first.Sel)
	}
	second := prog.Tests[0].Body[1].(ActionStep)
	if got := second.Sel.Ancestors.List(); len(got) != 3 || got[2].Text != "d" {
		t.Errorf("a chain of four containers: %+v", got)
	}
	// see and don't see take the chain too
	prog, err = ParseFile("test \"t\"\n  see \"Buy\" in #a in #b\n  don't see #card containing \"A\" and \"B\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if a := prog.Tests[0].Body[0].(AssertStep); a.Sel.Ancestors == "" {
		t.Errorf("see lost the chain: %+v", a.Sel)
	}
	if a := prog.Tests[0].Body[1].(AssertStep); !a.Negated || a.Sel.Also == "" {
		t.Errorf("don't see lost the operands: %+v", a)
	}
}
