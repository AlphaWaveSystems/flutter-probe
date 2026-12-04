package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeStudio answers the automation protocol and records what it was asked.
func fakeStudio(t *testing.T, results map[string]any) (calls *[]map[string]any) {
	t.Helper()
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"missing or wrong token"}`))
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		got = append(got, req)
		res, ok := results[req["method"].(string)]
		if !ok {
			_, _ = w.Write([]byte(`{"error":"unknown method"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": res})
	}))
	t.Cleanup(srv.Close)
	file := filepath.Join(t.TempDir(), "automation.json")
	doc, _ := json.Marshal(map[string]any{"url": srv.URL, "token": "tok123", "pid": 1})
	if err := os.WriteFile(file, doc, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROBE_STUDIO_AUTOMATION_FILE", file)
	return &got
}

func callTool(t *testing.T, name string, args map[string]any) map[string]any {
	t.Helper()
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 9, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	return resp["result"].(map[string]any)
}

func textOf(res map[string]any) string {
	c := res["content"].([]any)[0].(map[string]any)
	return c["text"].(string)
}

func TestStudioToolsCallTheAutomationEndpoint(t *testing.T) {
	calls := fakeStudio(t, map[string]any{
		"open_workspace": []any{map[string]any{"name": "a.probe"}},
		"connect":        map[string]any{"connected": true, "deviceId": "dev-1"},
		"run_file":       map[string]any{"started": true},
		"run_state":      map[string]any{"running": true, "current": map[string]any{"line": 4}},
		"screenshot":     "QUJD",
	})
	if txt := textOf(callTool(t, "studio_open_workspace", map[string]any{"path": "/w"})); !strings.Contains(txt, "a.probe") {
		t.Errorf("open_workspace: %s", txt)
	}
	callTool(t, "studio_connect", map[string]any{"device_id": "dev-1"})
	callTool(t, "studio_run_file", map[string]any{"path": "/w/a.probe"})
	if txt := textOf(callTool(t, "studio_run_state", nil)); !strings.Contains(txt, `"line":4`) {
		t.Errorf("run_state: %s", txt)
	}
	shot := callTool(t, "studio_screenshot", nil)
	img := shot["content"].([]any)[1].(map[string]any)
	if img["type"] != "image" || img["data"] != "QUJD" {
		t.Errorf("screenshot: %+v", img)
	}
	want := []string{"open_workspace", "connect", "run_file", "run_state", "screenshot"}
	for i, m := range want {
		if (*calls)[i]["method"] != m {
			t.Errorf("call %d = %v, want %s", i, (*calls)[i]["method"], m)
		}
	}
	if p := (*calls)[1]["params"].(map[string]any); p["deviceId"] != "dev-1" {
		t.Errorf("connect params: %v", p)
	}
}

func TestStudioToolsExplainWhenStudioIsNotRunning(t *testing.T) {
	t.Setenv("PROBE_STUDIO_AUTOMATION_FILE", filepath.Join(t.TempDir(), "missing.json"))
	res := callTool(t, "studio_run_state", nil)
	if res["isError"] != true || !strings.Contains(textOf(res), "PROBE_STUDIO_AUTOMATION=1") {
		t.Errorf("must tell how to enable it: %v", res)
	}
}

func TestStudioToolsSurfaceErrorsFromStudio(t *testing.T) {
	fakeStudio(t, map[string]any{}) // every method unknown
	res := callTool(t, "studio_cancel", nil)
	if res["isError"] != true || !strings.Contains(textOf(res), "unknown method") {
		t.Errorf("studio errors must come through: %v", res)
	}
}

func TestStudioTokenIsNeverSentOffThisMachine(t *testing.T) {
	file := filepath.Join(t.TempDir(), "automation.json")
	for _, url := range []string{"http://evil.example:8080", "http://192.168.1.5:9000", "https://127.0.0.1:1", "file:///etc/passwd"} {
		doc, _ := json.Marshal(map[string]any{"url": url, "token": "secret", "pid": 1})
		if err := os.WriteFile(file, doc, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PROBE_STUDIO_AUTOMATION_FILE", file)
		res := callTool(t, "studio_run_state", nil)
		if res["isError"] != true || !strings.Contains(textOf(res), "loopback") && !strings.Contains(textOf(res), "unusable") {
			t.Errorf("%s must be refused before any request: %v", url, res)
		}
	}
	for _, ok := range []string{"http://127.0.0.1:1234", "http://localhost:1234", "http://[::1]:1234"} {
		if err := requireLoopbackURL(ok); err != nil {
			t.Errorf("%s is loopback: %v", ok, err)
		}
	}
}

func TestStudioConnectOverWiFiAndItsTestOnlyMode(t *testing.T) {
	calls := fakeStudio(t, map[string]any{
		"connect_wifi": map[string]any{"connected": true, "deviceId": "10.0.0.5:48686"},
		"test_wifi":    map[string]any{"message": "Agent reachable"},
	})
	callTool(t, "studio_connect", map[string]any{"host": "10.0.0.5", "port": "48690", "token": "abcdefgh1234"})
	callTool(t, "studio_connect", map[string]any{"host": "phone.local", "token": "abcdefgh1234", "test_only": "true"})
	if res := callTool(t, "studio_connect", nil); res["isError"] != true || !strings.Contains(textOf(res), "device_id, or host") {
		t.Errorf("no target must be explained: %v", res)
	}
	if res := callTool(t, "studio_connect", map[string]any{"host": "10.0.0.5", "port": "abc", "token": "t"}); res["isError"] != true {
		t.Errorf("a bad port must be refused: %v", res)
	}
	if len(*calls) != 2 || (*calls)[0]["method"] != "connect_wifi" || (*calls)[1]["method"] != "test_wifi" {
		t.Fatalf("calls = %v", *calls)
	}
	p := (*calls)[0]["params"].(map[string]any)
	if p["host"] != "10.0.0.5" || p["port"] != float64(48690) || p["token"] != "abcdefgh1234" {
		t.Errorf("params = %v", p)
	}
	if q := (*calls)[1]["params"].(map[string]any); q["port"] != float64(0) {
		t.Errorf("an omitted port is sent as 0 (Studio applies its default): %v", q)
	}
}

func TestStudioReadToolsReturnTheTreeAndTheState(t *testing.T) {
	calls := fakeStudio(t, map[string]any{
		"widget_tree": "Scaffold\n  AppBar\n    Text(\"Home\")",
		"ui_state":    map[string]any{"status": map[string]any{"connected": true, "deviceId": "dev-1"}, "run": map[string]any{"running": false}},
	})
	tree := textOf(callTool(t, "studio_widget_tree", nil))
	if tree != "Scaffold\n  AppBar\n    Text(\"Home\")" {
		t.Errorf("the tree must come back as plain text, not a quoted JSON string: %q", tree)
	}
	state := textOf(callTool(t, "studio_ui_state", nil))
	if !strings.Contains(state, `"connected":true`) || !strings.Contains(state, `"run"`) {
		t.Errorf("ui_state: %s", state)
	}
	if len(*calls) != 2 || (*calls)[0]["method"] != "widget_tree" || (*calls)[1]["method"] != "ui_state" {
		t.Errorf("calls = %v", *calls)
	}
}

func TestStudioWidgetTreeSaysWhenThereIsNone(t *testing.T) {
	fakeStudio(t, map[string]any{"widget_tree": ""})
	res := callTool(t, "studio_widget_tree", nil)
	if res["isError"] != true || !strings.Contains(textOf(res), "no widget tree") {
		t.Errorf("an empty tree must be reported, not returned as success: %v", res)
	}
}

func TestStudioReadToolsPassStudioErrorsThrough(t *testing.T) {
	fakeStudio(t, map[string]any{}) // every method unknown
	for _, name := range []string{"studio_widget_tree", "studio_ui_state"} {
		if res := callTool(t, name, nil); res["isError"] != true {
			t.Errorf("%s must surface Studio's error: %v", name, res)
		}
	}
}

// studio_run_script sends the script text to Studio's run_script method, not run_file, and says what it is for in its description.
func TestStudioRunScriptCallsRunScript(t *testing.T) {
	calls := fakeStudio(t, map[string]any{"run_script": map[string]any{"started": true, "path": "/w/.probe-agent/agent-1.probe"}})
	res := callTool(t, "studio_run_script", map[string]any{"script": "tap on \"Login\"\nsee \"Welcome\""})
	if res["isError"] == true || !strings.Contains(textOf(res), "started") {
		t.Fatalf("studio_run_script: %v", res)
	}
	if len(*calls) != 1 || (*calls)[0]["method"] != "run_script" {
		t.Fatalf("calls = %v; want one run_script", *calls)
	}
	if p := (*calls)[0]["params"].(map[string]any); p["script"] != "tap on \"Login\"\nsee \"Welcome\"" {
		t.Errorf("params = %v", p)
	}
	for _, tl := range tools {
		if tl.Name == "studio_run_script" {
			if len(tl.InputSchema.Required) != 1 || tl.InputSchema.Required[0] != "script" {
				t.Errorf("script must be required: %v", tl.InputSchema.Required)
			}
			for _, want := range []string{"studio_run_state", "session_step", "strict parser"} {
				if !strings.Contains(tl.Description, want) {
					t.Errorf("the description does not mention %q", want)
				}
			}
			return
		}
	}
	t.Error("studio_run_script is not in the tool list")
}
