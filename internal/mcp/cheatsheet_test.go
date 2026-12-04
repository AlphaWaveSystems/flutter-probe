package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

const grammarPage = "../../website/src/content/docs/probescript/grammar.md"

func TestCheatSheetUpToDate(t *testing.T) {
	md, err := os.ReadFile(grammarPage)
	if err != nil {
		t.Fatal(err)
	}
	want := buildCheatSheet(string(md))
	if os.Getenv("UPDATE_CHEAT_SHEET") == "1" {
		if err := os.WriteFile("cheat_sheet.md", []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if cheatSheetMD != want {
		t.Fatalf("internal/mcp/cheat_sheet.md is stale against grammar.md; regenerate with: UPDATE_CHEAT_SHEET=1 go test ./internal/mcp -run TestCheatSheetUpToDate")
	}
}

func TestBuildCheatSheet(t *testing.T) {
	md := "## 1. Lexical\n\n### Keywords\n\n```ebnf\nkeyword = \"tap\" | \"see\" ;\n```\n\n### Compound keywords\n\n```ebnf\nc = \"long press\" ;\n```\n\n### Tap\n\n```probe\ntest \"a\"\n  tap \"X\"\n```\n\n```probe\ntest \"b\"\n  tap \"Y\"\n```\n\n```ebnf\nignored = \"z\" ;\n```\n\n### Wait\n\n```probe\ntest \"c\"\n  wait 1 second\n```\n"
	got := buildCheatSheet(md)
	for _, want := range []string{"tap, see, long press", "### Tap\n", "### Wait\n", `tap "Y"`, "wait 1 second"} {
		if !strings.Contains(got, want) {
			t.Errorf("sheet lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "### Tap\n") != 1 {
		t.Errorf("a heading with two examples must appear once:\n%s", got)
	}
	if strings.Contains(got, "ignored") {
		t.Errorf("ebnf blocks must not be copied:\n%s", got)
	}
}

// Every example in the embedded sheet is valid ProbeScript for the strict parser.
func TestCheatSheetExamplesParse(t *testing.T) {
	n := 0
	for _, b := range grammarBlocks(cheatSheetMD) {
		if b.Info != "probe" {
			continue
		}
		n++
		if _, err := parser.ParseFile(b.Body); err != nil {
			t.Errorf("cheat sheet example does not parse: %v\n%s", err, b.Body)
		}
	}
	if n < 40 {
		t.Errorf("cheat sheet has %d examples, want at least 40", n)
	}
}

func TestCheatSheetSection(t *testing.T) {
	tests := []struct {
		name, section string
		wantOK        bool
		contains      []string
		excludes      []string
	}{
		{"whole sheet", "", true, []string{"### Reserved words", "### Tap and gestures", "### Waits"}, nil},
		{"one section", "tap", true, []string{"### Tap and gestures"}, []string{"### Waits"}},
		{"case-insensitive", "WAIT", true, []string{"### Waits"}, []string{"### Tap and gestures"}},
		{"unknown", "no-such-section", false, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, names, ok := cheatSheetSection(cheatSheetMD, tc.section)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if len(names) < 10 {
				t.Errorf("names = %v", names)
			}
			for _, c := range tc.contains {
				if !strings.Contains(text, c) {
					t.Errorf("missing %q", c)
				}
			}
			for _, c := range tc.excludes {
				if strings.Contains(text, c) {
					t.Errorf("unexpected %q", c)
				}
			}
		})
	}
}

func callSheetTool(t *testing.T, name string, args map[string]any) map[string]any {
	t.Helper()
	return roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 9, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
}

func TestCheatSheetToolListedAndCallable(t *testing.T) {
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	raw, _ := json.Marshal(resp)
	if !strings.Contains(string(raw), `"name":"cheat_sheet"`) {
		t.Fatal("cheat_sheet is not in tools/list")
	}

	res, _ := callSheetTool(t, "cheat_sheet", map[string]any{})["result"].(map[string]any)
	if res["isError"] == true {
		t.Fatalf("cheat_sheet errored: %v", res)
	}
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if text != cheatSheetMD {
		t.Error("cheat_sheet without section must return the whole sheet")
	}

	res, _ = callSheetTool(t, "cheat_sheet", map[string]any{"section": "nope"})["result"].(map[string]any)
	if res["isError"] != true {
		t.Error("an unknown section must be an error that lists the sections")
	}
	if !strings.Contains(res["content"].([]any)[0].(map[string]any)["text"].(string), "Tap and gestures") {
		t.Error("the error must list the section names")
	}
}

func TestInitializeSendsInstructions(t *testing.T) {
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	result, _ := resp["result"].(map[string]any)
	ins, _ := result["instructions"].(string)
	if ins == "" {
		t.Fatal("initialize carries no instructions")
	}
	// Every tool the instructions name must exist in tools/list.
	list := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	raw, _ := json.Marshal(list)
	for _, name := range []string{"cheat_sheet", "doctor", "list_devices", "start_device", "get_widget_tree", "take_screenshot",
		"session_open", "session_step", "session_close", "write_test", "lint", "run_tests", "start_tests", "test_status",
		"test_result", "triage_failure", "get_report"} {
		if !strings.Contains(ins, name) {
			t.Errorf("instructions do not mention %s", name)
		}
		if !strings.Contains(string(raw), `"name":"`+name+`"`) {
			t.Errorf("instructions name %s, which is not a tool", name)
		}
	}
}

func TestCheatSheetFileIsCommitted(t *testing.T) {
	if _, err := os.Stat(filepath.Join(".", "cheat_sheet.md")); err != nil {
		t.Fatal(err)
	}
}
