package mcp

import (
	"strings"
	"testing"
)

const reportWithSource = `{
  "generated_at": "2026-12-04T10:00:00Z",
  "total_tests": 3, "passed": 1, "failed": 2, "skipped": 0,
  "results": [
    {"name": "generated", "file": "tests/generated/login.probe", "passed": false, "skipped": false, "duration_ms": 10, "error": "boom", "source_file": "lib/login.dart", "source_line": 6},
    {"name": "by hand", "file": "tests/a.probe", "passed": false, "skipped": false, "duration_ms": 10, "error": "boom"},
    {"name": "partial", "file": "tests/generated/x.probe", "passed": true, "skipped": false, "duration_ms": 10, "source_file": "lib/x.dart", "source_line": 0}
  ]
}
`

// A structured result names the Dart file:line a generated test comes from, and only then.
func TestStructuredResultCarriesTheDartSource(t *testing.T) {
	res := structuredRun(reportWithSource, 1, nil)
	rs := res["results"].([]map[string]any)
	if rs[0]["source"] != "lib/login.dart:6" {
		t.Errorf("generated test: %v", rs[0])
	}
	for _, i := range []int{1, 2} {
		if _, has := rs[i]["source"]; has {
			t.Errorf("result %d must have no source: %v", i, rs[i])
		}
	}
}

// The run_tests description names the field, so an agent knows it can be there.
func TestStructuredSourceIsDocumented(t *testing.T) {
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	result, _ := resp["result"].(map[string]any)
	rawTools, _ := result["tools"].([]any)
	for _, tool := range rawTools {
		e, _ := tool.(map[string]any)
		if e["name"] == "run_tests" {
			if d, _ := e["description"].(string); !strings.Contains(d, "source (the Dart file:line a generated test comes from)") {
				t.Errorf("the run_tests description does not mention the source field")
			}
			return
		}
	}
	t.Fatal("no run_tests tool")
}
