//go:build !windows

package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func useStructuredFakeProbe(t *testing.T, tree string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pass := write("pass.json", reportPass)
	mixed := write("mixed.json", reportMixed)
	treeFile := write("tree.txt", tree)
	script := `#!/bin/sh
case "$*" in
  *--format*json*)
    echo "status: running" >&2
    case "$*" in
      *--fail*) cat ` + mixed + `; exit 1 ;;
      *--norep*) echo "Error: no device" >&2; exit 4 ;;
      *) cat ` + pass + ` ;;
    esac ;;
  *--format*) echo "unexpected format" >&2; exit 9 ;;
  *probe-mcp-*) echo "[widget_tree]"; cat ` + treeFile + `; echo "[/widget_tree]" ;;
  *) echo "text mode: $*" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "probe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestRunTestsFormatJSON(t *testing.T) {
	useStructuredFakeProbe(t, "")
	s := &Server{}

	t.Run("passing run", func(t *testing.T) {
		m := callJSON(t, s, "run_tests", map[string]string{"paths": "a.probe", "format": "json"})
		if m["success"] != true || m["total"] != float64(2) || m["exit_code"] != float64(0) {
			t.Errorf("m = %v", m)
		}
	})
	t.Run("failing run is flagged isError and keeps the error", func(t *testing.T) {
		text, isErr, rpcErr := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "flags": "--fail", "format": "json"})
		if rpcErr != nil || !isErr {
			t.Fatalf("isErr = %v, rpcErr = %v", isErr, rpcErr)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, text)
		}
		if m["success"] != false || m["failed"] != float64(1) || m["exit_code"] != float64(1) {
			t.Errorf("m = %v", m)
		}
		if !strings.Contains(text, "timed out") {
			t.Errorf("the failing test's error is missing: %s", text)
		}
	})
	t.Run("stderr stays out of the document", func(t *testing.T) {
		text, _, _ := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "format": "json"})
		if strings.Contains(text, "status: running") {
			t.Errorf("status line leaked into the result: %s", text)
		}
	})
	t.Run("a run with no report", func(t *testing.T) {
		text, isErr, _ := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "flags": "--norep", "format": "json"})
		var m map[string]any
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, text)
		}
		if !isErr || m["success"] != false || m["exit_code"] != float64(4) || !strings.Contains(m["output"].(string), "no device") {
			t.Errorf("m = %v isErr = %v", m, isErr)
		}
	})
	t.Run("default output is unchanged", func(t *testing.T) {
		text, isErr, _ := call(t, s, "run_tests", map[string]string{"paths": "a.probe"})
		if isErr || !strings.HasPrefix(text, "text mode: test a.probe") || strings.Contains(text, "--format") {
			t.Errorf("text = %q isErr = %v", text, isErr)
		}
		text, _, _ = call(t, s, "run_tests", map[string]string{"paths": "a.probe", "format": "text"})
		if !strings.HasPrefix(text, "text mode:") {
			t.Errorf("format text = %q", text)
		}
	})
	t.Run("invalid format and a conflicting flag are refused", func(t *testing.T) {
		text, isErr, _ := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "format": "xml"})
		if !isErr || !strings.Contains(text, "format must be") {
			t.Errorf("format xml: %q isErr = %v", text, isErr)
		}
		text, isErr, _ = call(t, s, "run_tests", map[string]string{"paths": "a.probe", "flags": "--format junit", "format": "json"})
		if !isErr || !strings.Contains(text, "conflicts") {
			t.Errorf("conflict: %q isErr = %v", text, isErr)
		}
	})
	t.Run("consent and hosted-upload refusals still apply", func(t *testing.T) {
		for _, flags := range []string{"--yes", "--upload-report"} {
			if _, isErr, _ := call(t, s, "run_tests", map[string]string{"flags": flags, "format": "json"}); !isErr {
				t.Errorf("flags %q must still be refused with format json", flags)
			}
		}
	})
}

func TestRunScriptFormatJSON(t *testing.T) {
	useStructuredFakeProbe(t, "")
	s := &Server{}
	m := callJSON(t, s, "run_script", map[string]string{"script": "test \"x\"\n  see \"Hi\"", "format": "json"})
	if m["success"] != true || m["total"] != float64(2) {
		t.Errorf("m = %v", m)
	}
	// The default stays the CLI's text.
	text, _, _ := call(t, s, "run_script", map[string]string{"script": "test \"x\"\n  see \"Hi\""})
	if strings.HasPrefix(strings.TrimSpace(text), "{") {
		t.Errorf("default run_script output must stay text: %q", text)
	}
	if _, isErr, _ := call(t, s, "run_script", map[string]string{"script": "x", "format": "yaml"}); !isErr {
		t.Error("an invalid format must be refused")
	}
	if _, isErr, _ := call(t, s, "run_script", map[string]string{"script": "x", "flags": "--yes", "format": "json"}); !isErr {
		t.Error("--yes must still be refused with format json")
	}
	if _, isErr, _ := call(t, s, "run_script", map[string]string{"format": "json"}); !isErr {
		t.Error("a missing script must still be refused")
	}
}

func TestStartTestsAndTestResultFormatJSON(t *testing.T) {
	useStructuredFakeProbe(t, "")
	s := &Server{}
	start := callJSON(t, s, "start_tests", map[string]string{"paths": "a.probe", "flags": "--fail", "format": "json"})
	id, _ := start["job_id"].(string)
	waitJobFinished(t, s, id)

	m := callJSON2(t, s, "test_result", map[string]string{"job_id": id, "format": "json"})
	if m["job_id"] != id || m["state"] != "failed" || m["success"] != false || m["failed"] != float64(1) {
		t.Errorf("m = %v", m)
	}
	if _, has := m["output"]; has {
		t.Errorf("the structured result must not carry the raw output: %v", m)
	}
	// Without format the full retained output comes back, as before.
	raw := callJSON2(t, s, "test_result", map[string]string{"job_id": id})
	if _, has := raw["output"]; !has {
		t.Errorf("default test_result lost its output field: %v", raw)
	}
	if _, isErr, _ := call(t, s, "test_result", map[string]string{"job_id": id, "format": "csv"}); !isErr {
		// callJSON-style errors arrive as a JSON-RPC error here, which call reports as isErr too.
		t.Error("an invalid format must be refused")
	}

	// A run started without format json has no report: the structured result says so and keeps the tail.
	start = callJSON(t, s, "start_tests", map[string]string{"paths": "a.probe"})
	id2, _ := start["job_id"].(string)
	waitJobFinished(t, s, id2)
	m = callJSON2(t, s, "test_result", map[string]string{"job_id": id2, "format": "json"})
	if m["error"] != "no JSON report in the output" || m["job_id"] != id2 {
		t.Errorf("m = %v", m)
	}
}

func callJSON2(t *testing.T, s *Server, tool string, args map[string]string) map[string]any {
	t.Helper()
	text, _, rpcErr := call(t, s, tool, args)
	if rpcErr != nil {
		t.Fatalf("%s: rpc error %v", tool, rpcErr)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("%s: result is not JSON: %v\n%s", tool, err, text)
	}
	return m
}

func waitJobFinished(t *testing.T, s *Server, id string) {
	t.Helper()
	for i := 0; i < 400; i++ {
		m := callJSON(t, s, "test_status", map[string]string{"job_id": id})
		if m["state"] != "running" {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish", id)
}

func TestGetWidgetTreeCompact(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "widget_tree_login.txt"))
	if err != nil {
		t.Fatal(err)
	}
	useStructuredFakeProbe(t, string(raw))
	s := &Server{}
	full, isErr, _ := call(t, s, "get_widget_tree", map[string]string{})
	if isErr || !strings.Contains(full, "Listener(key=null)") {
		t.Fatalf("default get_widget_tree must return the full tree: %q", full[:min(len(full), 80)])
	}
	compact, isErr, _ := call(t, s, "get_widget_tree", map[string]string{"compact": "true"})
	if isErr || strings.Contains(compact, "Listener") || !strings.Contains(compact, "TextField key=[<'email'>]") {
		t.Errorf("compact get_widget_tree = %q", compact)
	}
	if len(compact) >= len(full) {
		t.Errorf("compact (%d bytes) is not smaller than full (%d bytes)", len(compact), len(full))
	}
	other, _, _ := call(t, s, "get_widget_tree", map[string]string{"compact": "false"})
	if other != full {
		t.Error("compact false must return the full tree")
	}
}
