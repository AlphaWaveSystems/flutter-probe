package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-241: the further containers and operands a script writes reach the agent as the selector's chain and also, with every text resolved (a ${NAME} or <var>
// in them is put in), and a plain scoped selector sends neither.
func TestSelectorChainsReachTheAgent(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n" + `  tap "Buy" in #row in #list
  tap "Buy" in #row in "${LIST_NAME}" in #page
  tap #card containing "A" and "B" and #star
  tap #card_${ROW_N}
  tap #${ROW_ID} containing "A"
  tap "Buy" in "Row"
`)
	if err != nil {
		t.Fatal(err)
	}
	mc := &matchClient{scriptedClient: &scriptedClient{fakeAIClient: &fakeAIClient{}, tapAlwaysOK: true, seeAlwaysOK: true}}
	e := NewExecutor(mc, nil, nil, 5*time.Second, false)
	e.SetEnv(EnvLayers{Flag: map[string]string{"LIST_NAME": "Groceries", "ROW_N": "7", "ROW_ID": "row_3"}})
	for _, st := range prog.Tests[0].Body {
		if err := e.dispatchStep(context.Background(), context.Background(), st); err != nil {
			t.Fatal(err)
		}
	}
	want := []probelink.SelectorParam{
		{Kind: "positional", Text: "Buy", Container: "row", RefIsID: true, Chain: `[{"text":"list","is_id":true}]`},
		{Kind: "positional", Text: "Buy", Container: "row", RefIsID: true, Chain: `[{"text":"Groceries"},{"text":"page","is_id":true}]`},
		{Kind: "containing", Text: "card", TextIsID: true, Anchor: "A", Also: `[{"text":"B"},{"text":"star","is_id":true}]`},
		{Kind: "id", Text: "#card_7"},
		{Kind: "containing", Text: "row_3", TextIsID: true, Anchor: "A"},
		{Kind: "positional", Text: "Buy", Container: "Row"},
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

// The params the agent reads: chain and also are JSON arrays, and a selector without them has neither field.
func TestSelectorChainsOnTheWireAreArrays(t *testing.T) {
	sel := toSelectorParam(parser.Selector{
		Kind: parser.SelectorPositional, Text: "Buy", Container: "Row",
		Ancestors: parser.NewScopeRefs([]parser.ScopeRef{{Text: "list", ID: true}}),
	})
	b, err := jsonOf(sel)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"kind":"positional","text":"Buy","container":"Row","chain":[{"text":"list","is_id":true}]}`; b != want {
		t.Errorf("wire = %s; want %s", b, want)
	}
	plain, _ := jsonOf(toSelectorParam(parser.Selector{Kind: parser.SelectorPositional, Text: "Buy", Container: "Row"}))
	if plain != `{"kind":"positional","text":"Buy","container":"Row"}` {
		t.Errorf("a selector without scopes grew fields: %s", plain)
	}
}

// The timeline and the failed-selector line show the scopes the way the script writes them.
func TestSelectorChainsInTheTimeline(t *testing.T) {
	cases := []struct {
		sel  parser.Selector
		want string
	}{
		{parser.Selector{Kind: parser.SelectorPositional, Text: "Buy", Container: "Row", Ancestors: parser.NewScopeRefs([]parser.ScopeRef{{Text: "list", ID: true}})}, `"Buy" in "Row" in #list`},
		{parser.Selector{Kind: parser.SelectorPositional, Text: "buy", TargetID: true, Container: "row", RefID: true, Ancestors: parser.NewScopeRefs([]parser.ScopeRef{{Text: "List"}, {Text: "page", ID: true}})}, `#buy in #row in "List" in #page`},
		{parser.Selector{Kind: parser.SelectorContaining, Text: "card", TargetID: true, Anchor: "A", Also: parser.NewScopeRefs([]parser.ScopeRef{{Text: "B"}, {Text: "star", ID: true}})}, `#card containing "A" and "B" and #star`},
	}
	for _, c := range cases {
		if got := selectorText(c.sel); got != c.want {
			t.Errorf("selectorText = %s; want %s", got, c.want)
		}
	}
}

// A chain with an empty operand can never match and the lint says so.
func TestSelectorChainsLint(t *testing.T) {
	bad := []parser.Selector{
		{Kind: parser.SelectorPositional, Text: "Buy", Container: "Row", Ancestors: parser.NewScopeRefs([]parser.ScopeRef{{Text: ""}})},
		{Kind: parser.SelectorContaining, Text: "card", Anchor: "A", Also: parser.NewScopeRefs([]parser.ScopeRef{{Text: ""}})},
	}
	for _, s := range bad {
		if selectorProblem(s) == "" {
			t.Errorf("selectorProblem(%+v) = empty; want a problem", s)
		}
	}
	ok := parser.Selector{Kind: parser.SelectorPositional, Text: "Buy", Container: "Row", Ancestors: parser.NewScopeRefs([]parser.ScopeRef{{Text: "List"}})}
	if p := selectorProblem(ok); p != "" {
		t.Errorf("selectorProblem = %q for a good chain", p)
	}
}

func jsonOf(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

// A step that runs again (a retry, a repeat, the next test of an examples table) puts its variables in afresh: the parsed selector keeps the template, and an
// unset variable stays as written instead of becoming empty.
func TestSelectorChainsKeepTheTemplateBetweenRuns(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  tap \"Buy\" in #row in #${LIST}\n  tap #card containing \"A\" and \"${WHO}\"\n")
	if err != nil {
		t.Fatal(err)
	}
	mc := &matchClient{scriptedClient: &scriptedClient{fakeAIClient: &fakeAIClient{}, tapAlwaysOK: true, seeAlwaysOK: true}}
	e := NewExecutor(mc, nil, nil, 5*time.Second, false)
	for _, who := range []string{"one", "two"} {
		e.SetEnv(EnvLayers{Flag: map[string]string{"LIST": "list_" + who, "WHO": who}})
		for _, st := range prog.Tests[0].Body {
			if err := e.dispatchStep(context.Background(), context.Background(), st); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := []probelink.SelectorParam{
		{Kind: "positional", Text: "Buy", Container: "row", RefIsID: true, Chain: `[{"text":"list_one","is_id":true}]`},
		{Kind: "containing", Text: "card", TextIsID: true, Anchor: "A", Also: `[{"text":"one"}]`},
		{Kind: "positional", Text: "Buy", Container: "row", RefIsID: true, Chain: `[{"text":"list_two","is_id":true}]`},
		{Kind: "containing", Text: "card", TextIsID: true, Anchor: "A", Also: `[{"text":"two"}]`},
	}
	if len(mc.taps) != len(want) {
		t.Fatalf("taps = %d; want %d: %+v", len(mc.taps), len(want), mc.taps)
	}
	for i, w := range want {
		if mc.taps[i] != w {
			t.Errorf("tap %d = %+v; want %+v", i, mc.taps[i], w)
		}
	}
	// the parsed step still holds the template
	if got := prog.Tests[0].Body[0].(parser.ActionStep).Sel.Ancestors; !strings.Contains(string(got), "${LIST}") {
		t.Errorf("the parsed chain lost its template: %s", got)
	}
}
