package mcp

import (
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-259: write_test's description and mcp.md show the state filter, migrate_maestro's description says what a Maestro state selector becomes, and the tools
// do what they say: write_test accepts the forms and keeps the state, migrate_maestro writes the state word and the text-in-id form.
func TestSelectorStateThroughTheMCP(t *testing.T) {
	for _, tool := range tools {
		switch tool.Name {
		case "write_test":
			for _, w := range []string{`tap "Save" enabled`, `tap #agree checked`, "selector_state", `"Save" in #save`} {
				if !strings.Contains(tool.Description, w) {
					t.Errorf("write_test description does not contain %q", w)
				}
			}
		case "migrate_maestro":
			for _, w := range []string{`tap on "Save" enabled`, `"Save" in #save`} {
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
	for _, w := range []string{`tap "Save" enabled`, `tap #agree checked`, "selector_state", `tap "Save" in #save`} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("mcp.md does not contain %q", w)
		}
	}

	dir := isolate(t)
	script := "test \"pick\"\n  tap \"Save\" enabled\n  tap #agree checked\n  tap 2nd \"Item\" disabled\n  type \"x\" into \"Email\" focused\n"
	path := dir + "/tests/pick.probe"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": script}); isErr {
		t.Fatalf("write_test refused the state filter: %s", text)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(written))
	if err != nil {
		t.Fatalf("the written script does not parse: %v", err)
	}
	want := []string{"enabled", "checked", "disabled", "focused"}
	for i, w := range want {
		a, ok := prog.Tests[0].Body[i].(parser.ActionStep)
		if !ok || a.Sel == nil || a.Sel.State != w {
			t.Errorf("step %d lost its state %q on the way: %+v", i, w, prog.Tests[0].Body[i])
		}
	}

	text, isErr := annCall(t, "migrate_maestro", map[string]any{"yaml": "- tapOn:\n    text: Save\n    enabled: true\n- tapOn:\n    id: agree\n    checked: true\n- tapOn:\n    text: Save\n    id: save\n"})
	if isErr {
		t.Fatalf("migrate_maestro: %s", text)
	}
	for _, w := range []string{`tap on \"Save\" enabled`, `tap on #agree checked`, `tap on \"Save\" in #save`} {
		if !strings.Contains(text, w) {
			t.Errorf("migrate_maestro result does not contain %s:\n%s", w, text)
		}
	}
	if strings.Contains(text, "# TODO") {
		t.Errorf("migrate_maestro left a TODO for a state selector:\n%s", text)
	}
}
