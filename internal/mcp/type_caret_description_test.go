package mcp

import (
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-279: write_test's description and mcp.md say what a bare `type "x"` does (an agent writing a test would otherwise assume it replaces the text of the
// field), write_test accepts the form, and migrate_maestro writes Maestro's inputText as that plain type, not as `type ... into`.
func TestBareTypeThroughTheMCP(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, w := range []string{
			`type "XY" with no target inserts at the caret of the focused field`,
			`erase 3 characters then type "XY" leaves what is left plus XY`,
			`type "XY" into #field sets the whole text`,
			"type_at_caret",
		} {
			if !strings.Contains(tool.Description, w) {
				t.Errorf("write_test description does not contain %q", w)
			}
		}
	}
	raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "inserted at the caret of the focused field") {
		t.Errorf("mcp.md does not show the plain type")
	}

	dir := isolate(t)
	script := "test \"caret\"\n  tap on #field\n  erase 3 characters\n  type \"XY\"\n  type \"x\" into #other\n"
	path := dir + "/tests/caret.probe"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": script}); isErr {
		t.Fatalf("write_test refused the plain type: %s", text)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(written))
	if err != nil {
		t.Fatalf("the written script does not parse: %v", err)
	}
	bare, _ := prog.Tests[0].Body[2].(parser.ActionStep)
	named, _ := prog.Tests[0].Body[3].(parser.ActionStep)
	if bare.Verb != parser.VerbType || bare.Sel != nil || named.Sel == nil {
		t.Errorf("a bare type must stay bare and a named one named: %+v / %+v", bare, named)
	}

	text, isErr := annCall(t, "migrate_maestro", map[string]any{"yaml": "- tapOn:\n    id: field\n- eraseText: 3\n- inputText: XY\n"})
	if isErr {
		t.Fatalf("migrate_maestro: %s", text)
	}
	if !strings.Contains(text, `type \"XY\"`) || strings.Contains(text, " into ") {
		t.Errorf("migrate_maestro must write inputText as a plain type:\n%s", text)
	}
}
