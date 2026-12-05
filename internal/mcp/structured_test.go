package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reportPass = `{
  "generated_at": "2026-12-04T10:00:00Z",
  "total_tests": 2,
  "passed": 2,
  "failed": 0,
  "skipped": 0,
  "results": [
    {"name": "sign in", "file": "tests/a.probe", "passed": true, "skipped": false, "duration_ms": 1200, "device_name": "Pixel_8"},
    {"name": "sign out", "file": "tests/a.probe", "passed": true, "skipped": false, "duration_ms": 800}
  ]
}
`

const reportMixed = `{
  "generated_at": "2026-12-04T10:00:00Z",
  "total_tests": 3,
  "passed": 1,
  "failed": 1,
  "skipped": 1,
  "metadata": {"os": "darwin"},
  "results": [
    {"name": "sign in", "file": "tests/a.probe", "passed": true, "skipped": false, "duration_ms": 1000},
    {"name": "checkout", "file": "tests/b.probe", "passed": false, "skipped": false, "duration_ms": 5000, "error": "step 3: see \"Done\" timed out", "attempts": 2, "timed_out": true, "source_file": "lib/checkout.dart", "source_line": 42, "device_id": "emulator-5554", "artifacts": ["shots/checkout.png"], "crash": {"kind": "native_crash", "gone": true, "pid": 3682, "summary": "Fatal signal 6 (SIGABRT)"}, "perf": [{"x": 1}]},
    {"name": "legacy", "file": "tests/c.probe", "passed": false, "skipped": true, "duration_ms": 0}
  ]
}
`

func TestResultFormat(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		wantErr  bool
	}{
		{"", "text", false},
		{"text", "text", false},
		{"json", "json", false},
		{" JSON ", "json", false},
		{"xml", "", true},
		{"junit", "", true},
	} {
		got, err := resultFormat(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("resultFormat(%q) = %q, %v; want %q, err=%v", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestWithJSONFormat(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in      []string
		want    string
		wantErr bool
	}{
		{"adds the flag", []string{"test", "a.probe"}, "test a.probe --format json", false},
		{"already json", []string{"test", "--format", "json"}, "test --format json", false},
		{"already json with equals", []string{"test", "--format=json"}, "test --format=json", false},
		{"junit conflicts", []string{"test", "--format", "junit"}, "", true},
		{"junit with equals conflicts", []string{"test", "--format=junit"}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := withJSONFormat(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err == nil && strings.Join(got, " ") != tc.want {
				t.Errorf("got %q, want %q", strings.Join(got, " "), tc.want)
			}
		})
	}
	// The input slice is not modified.
	in := make([]string, 2, 8)
	in[0], in[1] = "test", "a.probe"
	_, _ = withJSONFormat(in)
	if len(in) != 2 || cap(in) != 8 || in[:3][2] != "" {
		t.Errorf("withJSONFormat wrote into its input: %v", in[:3])
	}
}

func TestStructuredRun(t *testing.T) {
	t.Run("passing run", func(t *testing.T) {
		res := structuredRun(reportPass, 0, nil)
		if res["success"] != true || res["total"] != 2 || res["passed"] != 2 || res["failed"] != 0 {
			t.Fatalf("res = %v", res)
		}
		if res["duration_ms"] != int64(2000) {
			t.Errorf("duration_ms = %v", res["duration_ms"])
		}
		first := res["results"].([]map[string]any)[0]
		if first["status"] != "passed" || first["device"] != "Pixel_8" || first["file"] != "tests/a.probe" {
			t.Errorf("first = %v", first)
		}
		if _, has := first["error"]; has {
			t.Errorf("a passed test has no error key: %v", first)
		}
	})
	t.Run("failed and skipped", func(t *testing.T) {
		res := structuredRun(reportMixed, 1, nil)
		if res["success"] != false || res["failed"] != 1 || res["skipped"] != 1 {
			t.Fatalf("res = %v", res)
		}
		rs := res["results"].([]map[string]any)
		if rs[1]["status"] != "failed" || rs[1]["attempts"] != 2 || rs[1]["timed_out"] != true || rs[1]["device"] != "emulator-5554" {
			t.Errorf("failed entry = %v", rs[1])
		}
		if !strings.Contains(rs[1]["error"].(string), "timed out") {
			t.Errorf("error lost: %v", rs[1])
		}
		if rs[2]["status"] != "skipped" {
			t.Errorf("skipped entry = %v", rs[2])
		}
		// Fields that only an agent debugging perf needs are not carried.
		if _, has := rs[1]["perf"]; has {
			t.Errorf("perf must not be in the compact result: %v", rs[1])
		}
	})
	t.Run("exit code beats a clean report", func(t *testing.T) {
		if res := structuredRun(reportPass, 2, nil); res["success"] != false {
			t.Errorf("success with exit 2 = %v", res["success"])
		}
	})
	t.Run("status lines and ndjson events before the report", func(t *testing.T) {
		out := "using device Pixel_8\n{\"event\":\"test\",\"name\":\"sign in\",\"passed\":true}\n" + reportPass
		res := structuredRun(out, 0, nil)
		if res["success"] != true || res["total"] != 2 {
			t.Errorf("res = %v", res)
		}
	})
	t.Run("no report", func(t *testing.T) {
		res := structuredRun("Error: no device connected\n", 1, nil)
		if res["success"] != false || res["exit_code"] != 1 {
			t.Fatalf("res = %v", res)
		}
		if res["error"] != "no JSON report in the output" || !strings.Contains(res["output"].(string), "no device connected") {
			t.Errorf("res = %v", res)
		}
		if _, has := res["results"]; has {
			t.Errorf("no results without a report: %v", res)
		}
	})
	t.Run("clean exit without a report", func(t *testing.T) {
		// --output sent the report to a file: the run itself succeeded.
		if res := structuredRun("", 0, nil); res["success"] != true {
			t.Errorf("res = %v", res)
		}
	})
	t.Run("long output is cut to the tail", func(t *testing.T) {
		out := strings.Repeat("line of output\n", 1000)
		got := structuredRun(out, 1, nil)["output"].(string)
		if len(got) > structuredOutputTail+64 || !strings.HasPrefix(got, "...(earlier output cut)") {
			t.Errorf("output not bounded: %d bytes, prefix %q", len(got), got[:30])
		}
	})
}

// A fake probe that prints a JSON report only when it is run with --format json, keeps its status lines on stderr,
// and prints a widget-tree block for an inline script run.
// callJSON2 is callJSON for a result whose isError flag may be set (a failed run).
func TestFormatSchema(t *testing.T) {
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	result, _ := resp["result"].(map[string]any)
	rawTools, _ := result["tools"].([]any)
	props := map[string]map[string]any{}
	desc := map[string]string{}
	for _, tool := range rawTools {
		e, _ := tool.(map[string]any)
		name, _ := e["name"].(string)
		schema, _ := e["inputSchema"].(map[string]any)
		p, _ := schema["properties"].(map[string]any)
		props[name] = p
		desc[name], _ = e["description"].(string)
	}
	for _, name := range []string{"run_script", "run_tests", "start_tests", "test_result"} {
		p, ok := props[name]["format"].(map[string]any)
		if !ok || !strings.Contains(p["description"].(string), "json") {
			t.Errorf("%s has no documented format argument: %v", name, props[name]["format"])
		}
	}
	if _, ok := props["get_widget_tree"]["compact"]; !ok {
		t.Error("get_widget_tree has no compact argument")
	}
	// The first sentence of each description is what the generated tool tables show: it must not change.
	for name, first := range map[string]string{
		"get_widget_tree": "Dump the live widget tree from the running Flutter app.",
		"run_script":      "Execute an ad-hoc inline ProbeScript without creating a file.",
		"run_tests":       "Run FlutterProbe .probe test files against the connected Flutter app.",
	} {
		if !strings.HasPrefix(desc[name], first) {
			t.Errorf("%s description no longer starts with %q", name, first)
		}
	}
}

func TestCompactWidgetTree(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{"keyed widgets and controls stay, the rest goes", "A(key=null)\n  Scaffold(key=[<'home'>])\n    Padding(key=null)\n      Text(key=null)\n        RichText(key=null)\n      TextField(key=[<'email'>])\n",
			"Scaffold key=[<'home'>]\n  Text\n  TextField key=[<'email'>]"},
		{"a kept widget under dropped ones moves up", "Root(key=null)\n  Wrapper(key=null)\n    Deep(key=null)\n      ElevatedButton(key=[<'go'>])\n",
			"ElevatedButton key=[<'go'>]"},
		{"siblings return to the right level", "Scaffold(key=null)\n  Column(key=null)\n    Text(key=null)\n  AppBar(key=null)\n",
			"Scaffold\n  Text\n  AppBar"},
		{"generic type names are matched on the class", "Text<String>(key=null)\n", "Text<String>"},
		{"lines outside the dump's shape are dropped", "garbage\nText(key=null)\n", "Text"},
		{"nothing kept returns the input", "Padding(key=null)\n", "Padding(key=null)\n"},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := compactWidgetTree(tc.in); got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// The fixture is a hand-built tree in the shape of the agent's dump of a small login screen (Material app, two text
// fields, two buttons, an app bar), not a capture from a device. The test pins that compact keeps every selector an
// agent needs and reports the size of both forms.
func TestCompactWidgetTreeFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "widget_tree_login.txt"))
	if err != nil {
		t.Fatal(err)
	}
	full := strings.TrimRight(string(raw), "\n")
	compact := compactWidgetTree(full)
	for _, want := range []string{"Scaffold key=[<'login_screen'>]", "TextField key=[<'email'>]", "TextField key=[<'password'>]",
		"ElevatedButton key=[<'sign_in_button'>]", "TextButton key=[<'forgot_password'>]", "AppBar"} {
		if !strings.Contains(compact, want) {
			t.Errorf("compact tree lost %q:\n%s", want, compact)
		}
	}
	for _, gone := range []string{"RichText", "Listener", "key=null"} {
		if strings.Contains(compact, gone) {
			t.Errorf("compact tree still has %q", gone)
		}
	}
	// Every line of the compact tree is a line of the full tree (nothing invented).
	fullLines := map[string]bool{}
	for _, l := range strings.Split(full, "\n") {
		typ, key, _ := splitTreeLine(strings.TrimSpace(l))
		if key == "null" {
			fullLines[typ] = true
		} else {
			fullLines[typ+" key="+key] = true
		}
	}
	for _, l := range strings.Split(compact, "\n") {
		if !fullLines[strings.TrimSpace(l)] {
			t.Errorf("compact line %q is not in the full tree", l)
		}
	}
	t.Logf("full: %d bytes, %d lines; compact: %d bytes, %d lines (%.1f%% of the bytes)",
		len(full), strings.Count(full, "\n")+1, len(compact), strings.Count(compact, "\n")+1, 100*float64(len(compact))/float64(len(full)))
	if len(compact)*5 > len(full) {
		t.Errorf("compact tree is %d bytes of %d: expected under a fifth", len(compact), len(full))
	}
}

// The example in the MCP guide is a real structured result: it parses, and every key it shows is one structuredRun
// produces.
func TestMCPGuideStructuredExample(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "website", "src", "content", "docs", "tools", "mcp.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "## Structured results and a compact widget tree")
	if !ok {
		t.Fatal("the guide has no structured results section")
	}
	_, rest, _ = strings.Cut(rest, "```json\n")
	block, _, _ := strings.Cut(rest, "\n```")
	var shown map[string]any
	if err := json.Unmarshal([]byte(block), &shown); err != nil {
		t.Fatalf("the guide's example is not JSON: %v\n%s", err, block)
	}
	real := structuredRun(reportMixed, 1, nil)
	for k := range shown {
		if _, has := real[k]; !has {
			t.Errorf("the guide shows top-level key %q that a result does not have", k)
		}
	}
	realEntries := real["results"].([]map[string]any)
	for _, e := range shown["results"].([]any) {
		for k := range e.(map[string]any) {
			found := false
			for _, re := range realEntries {
				if _, has := re[k]; has {
					found = true
				}
			}
			if !found {
				t.Errorf("the guide shows result key %q that no result entry has", k)
			}
		}
	}
}

// The run result of a failed test whose app died carries the report's crash object and the crash files among its artifacts.
func TestStructuredRunCarriesTheCrashEvidence(t *testing.T) {
	report := `{"generated_at":"2026-12-04T10:00:00Z","total_tests":1,"passed":0,"failed":1,"skipped":0,"results":[` +
		`{"name":"dies","file":"a.probe","passed":false,"error":"connection closed","artifacts":["crash/dies-1/crash.txt","crash/dies-1/logcat.txt"],` +
		`"crash":{"kind":"native_crash","gone":true,"pid":3682,"summary":"Fatal signal 6 (SIGABRT)","files":["crash/dies-1/crash.txt","crash/dies-1/logcat.txt"]}},` +
		`{"name":"fine","file":"a.probe","passed":true}]}`
	res := structuredRun(report, 1, nil)
	results := res["results"].([]map[string]any)
	crash, ok := results[0]["crash"].(map[string]any)
	if !ok || crash["kind"] != "native_crash" || crash["summary"] != "Fatal signal 6 (SIGABRT)" {
		t.Fatalf("crash = %v", results[0]["crash"])
	}
	if arts, _ := results[0]["artifacts"].([]string); len(arts) != 2 || arts[1] != "crash/dies-1/logcat.txt" {
		t.Errorf("artifacts = %v", results[0]["artifacts"])
	}
	if _, has := results[1]["crash"]; has {
		t.Error("a passing test has a crash key")
	}
}
