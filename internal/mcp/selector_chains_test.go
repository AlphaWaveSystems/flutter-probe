package mcp

import (
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-241: write_test's description and mcp.md show the chained scopes and the variable in an #id, migrate_maestro's description says what a Maestro nested
// childOf and a several-item containsDescendants become, and the tools do what they say.
func TestSelectorChainsThroughTheMCP(t *testing.T) {
	for _, tool := range tools {
		switch tool.Name {
		case "write_test":
			for _, w := range []string{`tap "Buy" in #row in #list`, `tap #card containing "A" and "B"`, `tap #card_${N}`, "selector_chains"} {
				if !strings.Contains(tool.Description, w) {
					t.Errorf("write_test description does not contain %q", w)
				}
			}
		case "migrate_maestro":
			for _, w := range []string{`in #row in #list`, `containing "A" and "B"`, `#card_${N}`} {
				if !strings.Contains(tool.Description, w) {
					t.Errorf("migrate_maestro description does not contain %q", w)
				}
			}
		}
	}
	raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`tap "Buy" in #row in #list`, `tap #card containing "A" and "B"`, `tap #card_${N}`, "selector_chains"} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("mcp.md does not contain %q", w)
		}
	}

	dir := isolate(t)
	script := "test \"scopes\"\n  tap \"Buy\" in \"Row\" in #list\n  tap #card containing \"A\" and \"B\" and #star\n  tap #card_${N}\n  see \"Buy\" in #row in \"List\" in #page\n"
	path := dir + "/tests/scopes.probe"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": script}); isErr {
		t.Fatalf("write_test refused the chained scopes: %s", text)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(written))
	if err != nil {
		t.Fatalf("the written script does not parse: %v", err)
	}
	first, _ := prog.Tests[0].Body[0].(parser.ActionStep)
	if first.Sel == nil || len(first.Sel.Ancestors.List()) != 1 || first.Sel.Ancestors.List()[0] != (parser.ScopeRef{Text: "list", ID: true}) {
		t.Errorf("step 0 lost its outer container on the way: %+v", first.Sel)
	}
	second, _ := prog.Tests[0].Body[1].(parser.ActionStep)
	if second.Sel == nil || len(second.Sel.Also.List()) != 2 {
		t.Errorf("step 1 lost its further operands on the way: %+v", second.Sel)
	}
	third, _ := prog.Tests[0].Body[2].(parser.ActionStep)
	if third.Sel == nil || third.Sel.Text != "#card_${N}" {
		t.Errorf("step 2 lost its variable on the way: %+v", third.Sel)
	}

	text, isErr := annCall(t, "migrate_maestro", map[string]any{"yaml": "- tapOn:\n    text: Buy\n    childOf:\n      id: row\n      childOf:\n        id: list\n- tapOn:\n    id: card\n    containsDescendants:\n      - text: A\n      - text: B\n- tapOn:\n    id: \"card_${N}\"\n"})
	if isErr {
		t.Fatalf("migrate_maestro: %s", text)
	}
	for _, w := range []string{`tap on \"Buy\" in #row in #list`, `tap on #card containing \"A\" and \"B\"`, `tap on #card_${N}`} {
		if !strings.Contains(text, w) {
			t.Errorf("migrate_maestro result does not contain %s:\n%s", w, text)
		}
	}
	if strings.Contains(text, "# TODO") {
		t.Errorf("migrate_maestro left a TODO for a chained selector:\n%s", text)
	}
}
