package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/ios"
)

// roundTrip writes a single JSON-RPC request to a fresh server and returns
// the parsed response. EOF after one line cleanly terminates Run().
func roundTrip(t *testing.T, req map[string]any) map[string]any {
	t.Helper()
	in, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal req: %v", err)
	}
	var out bytes.Buffer
	s := &Server{
		in:  bufio.NewReader(bytes.NewReader(append(in, '\n'))),
		out: &out,
	}
	if err := s.Run(); err != nil {
		t.Fatalf("server.Run: %v", err)
	}
	if out.Len() == 0 {
		return nil // notification, no response expected
	}
	var resp map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("unmarshal resp: %v\nraw: %s", err, out.String())
	}
	return resp
}

func TestInitialize(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
	})
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing result: %+v", resp)
	}
	info, _ := result["serverInfo"].(map[string]any)
	if name, _ := info["name"].(string); name != "probe-mcp" {
		t.Errorf("serverInfo.name = %q, want probe-mcp", name)
	}
}

func TestToolsList(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	result, _ := resp["result"].(map[string]any)
	rawTools, _ := result["tools"].([]any)

	got := map[string]bool{}
	for _, tool := range rawTools {
		entry, _ := tool.(map[string]any)
		name, _ := entry["name"].(string)
		got[name] = true
	}

	want := []string{
		// device lifecycle
		"list_devices", "list_simulators", "list_avds", "start_device", "shutdown_device", "set_device_setting", "device_logs", "set_permissions",
		// authoring & execution
		"get_widget_tree", "read_test", "write_test", "run_script", "run_tests",
		"start_tests", "test_status", "test_result", "cancel_tests",
		"list_files", "lint", "migrate_maestro", "take_screenshot",
		// annotation-driven tests
		"list_annotated_tests", "generate_annotated_tests",
		// reporting
		"get_report", "generate_test", "generate_report", "triage_failure", "system_dialog", "perf_trend", "perf_compare",
		// project management
		"init_project", "validate_project", "doctor", "record",
		// update check
		"update_status",
		// Probe Studio automation
		"studio_open_workspace", "studio_list_devices", "studio_connect", "studio_run_file", "studio_run_script", "studio_cancel",
		"studio_run_state", "studio_results", "studio_screenshot", "studio_widget_tree", "studio_ui_state",
		"studio_list_dir", "studio_read_file", "studio_disconnect",
		// held device session
		"session_open", "session_step", "session_close",
		// backend traffic and contracts
		"http_log", "contract_check", "contract_export",
		// syntax
		"cheat_sheet",
	}
	if len(got) != len(want) {
		t.Errorf("tool count = %d, want %d (got names: %v)", len(got), len(want), keys(got))
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("missing tool: %q", name)
		}
	}
}

func TestExistingToolsExposeDeviceArg(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/list",
	})
	result, _ := resp["result"].(map[string]any)
	rawTools, _ := result["tools"].([]any)

	wantDeviceArg := map[string]bool{
		"get_widget_tree": false,
		"run_script":      false,
		"run_tests":       false,
		"take_screenshot": false,
	}
	for _, tool := range rawTools {
		entry, _ := tool.(map[string]any)
		name, _ := entry["name"].(string)
		if _, expected := wantDeviceArg[name]; !expected {
			continue
		}
		schema, _ := entry["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["device"]; !ok {
			t.Errorf("tool %q missing device property", name)
		}
		wantDeviceArg[name] = true
	}
	for name, found := range wantDeviceArg {
		if !found {
			t.Errorf("tool %q not present in tools/list", name)
		}
	}
}

func TestUnknownMethod(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "no/such/method",
	})
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected error, got %+v", resp)
	}
	if code, _ := errObj["code"].(float64); int(code) != -32601 {
		t.Errorf("error.code = %v, want -32601", code)
	}
}

func TestNotificationProducesNoResponse(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	if resp != nil {
		t.Errorf("expected nil response for notification, got %+v", resp)
	}
}

func TestStartDeviceArgValidation(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want string // substring of error message
	}{
		{"missing platform", map[string]any{}, "platform must be"},
		{"unknown platform", map[string]any{"platform": "blackberry"}, "platform must be"},
		{"android without avd", map[string]any{"platform": "android"}, "avd is required"},
		{"invalid timeout", map[string]any{"platform": "ios", "timeout": "5 weeks"}, "invalid timeout"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := roundTrip(t, map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "tools/call",
				"params":  map[string]any{"name": "start_device", "arguments": tc.args},
			})
			errObj, ok := resp["error"].(map[string]any)
			if !ok {
				t.Fatalf("expected error, got %+v", resp)
			}
			if msg, _ := errObj["message"].(string); !strings.Contains(msg, tc.want) {
				t.Errorf("error message %q does not contain %q", msg, tc.want)
			}
		})
	}
}

func TestShutdownDeviceRequiresUDIDOrSerial(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  map[string]any{"name": "shutdown_device", "arguments": map[string]any{}},
	})
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected error, got %+v", resp)
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "udid") || !strings.Contains(msg, "serial") {
		t.Errorf("error message %q should mention both udid and serial", msg)
	}
}

func TestWriteTestRejectsInvalidProbeScript(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "write_test",
			"arguments": map[string]any{
				"path":    "tests/invalid.probe",
				"content": "this is not valid probescript @@@ !!!\n  unterminated \"string",
			},
		},
	})
	result, _ := resp["result"].(map[string]any)
	isError, _ := result["isError"].(bool)
	if !isError {
		t.Error("write_test with invalid ProbeScript should return isError:true")
	}
	content, _ := result["content"].([]any)
	if len(content) > 0 {
		block, _ := content[0].(map[string]any)
		text, _ := block["text"].(string)
		if !strings.Contains(text, "syntax error") && !strings.Contains(text, "not written") {
			t.Errorf("error message %q should mention syntax error or not written", text)
		}
	}
}

func TestRunTestsCompositeDevices(t *testing.T) {
	// Verify that composite_devices is split into separate --composite-device flags.
	// We can't run probe here, but we can verify the schema exposes the parameter.
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
	})
	result, _ := resp["result"].(map[string]any)
	rawTools, _ := result["tools"].([]any)

	for _, tool := range rawTools {
		entry, _ := tool.(map[string]any)
		if name, _ := entry["name"].(string); name != "run_tests" {
			continue
		}
		schema, _ := entry["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["composite_devices"]; !ok {
			t.Error("run_tests tool missing composite_devices property")
		}
		return
	}
	t.Error("run_tests tool not found")
}

func TestNewToolsPresent(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
	})
	result, _ := resp["result"].(map[string]any)
	rawTools, _ := result["tools"].([]any)

	got := map[string]bool{}
	for _, tool := range rawTools {
		entry, _ := tool.(map[string]any)
		name, _ := entry["name"].(string)
		got[name] = true
	}

	for _, name := range []string{"init_project", "generate_report", "record"} {
		if !got[name] {
			t.Errorf("new tool %q not found in tools/list", name)
		}
	}
}

// fakeManager implements devManager and lets list_devices be tested without
// shelling out to adb/simctl. Methods that aren't exercised in this test
// return zero values so the interface is satisfied.
type fakeManager struct {
	devices []device.Device
	listErr error
	// lastOpts and lastAVD record what start_device passed on when it was given a model, OS, locale or force_create.
	lastOpts *device.StartOptions
	lastAVD  string
}

func (f *fakeManager) StartAndroidWith(ctx context.Context, avd string, o device.StartOptions, _ time.Duration) (*device.Device, error) {
	f.lastOpts, f.lastAVD = &o, avd
	name := avd
	if name == "" {
		name = "probe-fake"
	}
	return &device.Device{ID: "emulator-5556", Name: name, Platform: device.PlatformAndroid, State: "online"}, nil
}
func (f *fakeManager) StartIOSWith(ctx context.Context, udid string, o device.StartOptions) (*device.Device, error) {
	f.lastOpts = &o
	return &device.Device{ID: "NEW-UDID", Name: o.Name, Platform: device.PlatformIOS, State: "booted"}, nil
}

func (f *fakeManager) List(ctx context.Context) ([]device.Device, error) {
	return f.devices, f.listErr
}
func (f *fakeManager) Start(ctx context.Context, avd string, _, _ time.Duration) (*device.Device, error) {
	return &device.Device{ID: "emulator-5554", Name: avd, Platform: device.PlatformAndroid, State: "online"}, nil
}
func (f *fakeManager) StartIOS(ctx context.Context, udid string) (*device.Device, error) {
	if udid == "" {
		udid = "AUTO-UDID"
	}
	return &device.Device{ID: udid, Name: "iPhone 15", Platform: device.PlatformIOS, State: "booted"}, nil
}
func (f *fakeManager) StartIOSNamed(ctx context.Context, udid, name string) (*device.Device, error) {
	d, _ := f.StartIOS(ctx, udid)
	if name != "" {
		d.Name = name
	}
	return d, nil
}
func (f *fakeManager) SimCtl() *ios.SimCtl { return ios.New() }
func (f *fakeManager) ADB() *device.ADB    { return device.NewADB() }

func TestListDevicesEncodesJSON(t *testing.T) {
	prev := deviceManager
	defer func() { deviceManager = prev }()
	deviceManager = func() devManager {
		return &fakeManager{devices: []device.Device{
			{ID: "emulator-5554", Name: "Pixel 7", Platform: device.PlatformAndroid, State: "online", OSVersion: "Android 14"},
			{ID: "ABCD-UDID", Name: "iPhone 15", Platform: device.PlatformIOS, State: "booted", OSVersion: "iOS 18.6"},
		}}
	}

	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  map[string]any{"name": "list_devices", "arguments": map[string]any{}},
	})

	result, _ := resp["result"].(map[string]any)
	content, _ := result["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("expected 1 content block, got %d", len(content))
	}
	block, _ := content[0].(map[string]any)
	text, _ := block["text"].(string)

	var got []map[string]any
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("payload is not JSON: %v\nraw: %s", err, text)
	}
	if len(got) != 2 {
		t.Fatalf("got %d devices, want 2", len(got))
	}
	if got[0]["id"] != "emulator-5554" || got[0]["platform"] != "android" {
		t.Errorf("first entry wrong: %+v", got[0])
	}
	if got[1]["id"] != "ABCD-UDID" || got[1]["platform"] != "ios" {
		t.Errorf("second entry wrong: %+v", got[1])
	}
}

func TestStartDeviceIOSAutoSelect(t *testing.T) {
	prev := deviceManager
	defer func() { deviceManager = prev }()
	deviceManager = func() devManager { return &fakeManager{} }

	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "start_device",
			"arguments": map[string]any{"platform": "ios"},
		},
	})

	result, _ := resp["result"].(map[string]any)
	content, _ := result["content"].([]any)
	block, _ := content[0].(map[string]any)
	text, _ := block["text"].(string)

	var got map[string]any
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("payload not JSON: %v", err)
	}
	if got["platform"] != "ios" || got["state"] != "booted" {
		t.Errorf("unexpected payload: %+v", got)
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// ---- migrate_maestro (MCP surface for `probe migrate maestro`) ----

func TestMigrateMaestro_ConvertsRecursively(t *testing.T) {
	src := t.TempDir()
	out := t.TempDir()
	sub := filepath.Join(src, "auth")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	flow := "appId: com.example.app\n---\n- launchApp\n- tapOn: \"Sign In\"\n- assertVisible: \"Dashboard\"\n"
	if err := os.WriteFile(filepath.Join(src, "smoke.yaml"), []byte(flow), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "login.yaml"), []byte(flow), 0644); err != nil {
		t.Fatal(err)
	}

	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "migrate_maestro", "arguments": map[string]any{"source": src, "output": out}},
	})
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("expected result, got %+v", resp)
	}
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "2 converted, 0 converted with TODOs, 0 failed (of 2)") || !strings.Contains(text, `"verdict": "converted"`) {
		t.Errorf("expected 2/2 converted, got: %s", text)
	}
	// output mirrors the source subdirectory layout
	for _, p := range []string{filepath.Join(out, "smoke.probe"), filepath.Join(out, "auth", "login.probe")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected converted file %s: %v", p, err)
		}
	}
}

func TestMigrateMaestro_ReportsTODOsAndFailures(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.yaml"), []byte("- launchApp\n- evalScript: foo()\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "b.yaml"), []byte("- tapOn: [unclosed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "migrate_maestro", "arguments": map[string]any{"source": src, "output": t.TempDir()}},
	})
	text := resp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	for _, want := range []string{"0 converted, 1 converted with TODOs, 1 failed (of 2)", `"verdict": "converted_with_todos"`, `"verdict": "failed"`, "evalscript"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func migrateText(t *testing.T, args map[string]any) string {
	t.Helper()
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "migrate_maestro", "arguments": args},
	})
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("expected result, got %+v", resp)
	}
	return result["content"].([]any)[0].(map[string]any)["text"].(string)
}

func TestMigrateMaestro_DryRunWritesNothing(t *testing.T) {
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(filepath.Join(src, "a.yaml"), []byte("- launchApp\n- evalScript: foo()\n"), 0644); err != nil {
		t.Fatal(err)
	}
	text := migrateText(t, map[string]any{"source": src, "output": out, "dry_run": "true"})
	if _, err := os.Stat(out); err == nil {
		t.Errorf("dry_run must not create the output directory")
	}
	if _, err := os.Stat(filepath.Join(src, "a.probe")); err == nil {
		t.Errorf("dry_run must not write next to the source")
	}
	for _, want := range []string{`"probe":`, `"todo_lines"`, "converted_with_todos"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestMigrateMaestro_InlineYAML(t *testing.T) {
	text := migrateText(t, map[string]any{"yaml": "- launchApp\n- tapOn: \"Go\"\n"})
	if !strings.Contains(text, `"verdict": "converted"`) || !strings.Contains(text, `tap`) {
		t.Errorf("inline yaml must be converted and returned:\n%s", text)
	}
}

// FP-239: a launchApp option converts through the MCP tool (the inline yaml form), or is flagged, never dropped.
func TestMigrateMaestro_LaunchAppOptionsFP239(t *testing.T) {
	for _, tc := range []struct {
		name, yaml string
		want       []string
	}{
		{"arguments", "appId: com.example.app\n---\n- launchApp:\n    arguments:\n      foo: bar\n", []string{`open the app with \"-foo\" \"bar\"`, `open the app with \"foo=bar\"`, "if platform is ios"}},
		{"clearState and clearKeychain", "appId: com.example.app\n---\n- launchApp:\n    clearState: true\n    clearKeychain: true\n", []string{"clear app data", "clear keychain"}},
		{"permissions", "appId: com.example.app\n---\n- launchApp:\n    permissions:\n      all: deny\n", []string{"revoke all permissions"}},
		{"unset permission converts", "appId: com.example.app\n---\n- launchApp:\n    permissions:\n      camera: unset\n      all: unset\n", []string{`unset permission \"camera\"`, "unset all permissions"}},
		{"photos limited is flagged", "appId: com.example.app\n---\n- launchApp:\n    permissions:\n      photos: limited\n", []string{"# TODO: permission", "converted_with_todos"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := migrateText(t, map[string]any{"yaml": tc.yaml})
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q in:\n%s", want, text)
				}
			}
		})
	}
}

// FP-244: the MCP tool returns the corrected conversions (a plain launchApp restarts, retry counts its attempts, openLink is `open link`).
func TestMigrateMaestro_CorrectnessFP244(t *testing.T) {
	text := migrateText(t, map[string]any{"yaml": "appId: com.example.app\n---\n- launchApp\n- openLink: https://example.com\n- retry:\n    maxRetries: 3\n    commands:\n      - tapOn: Go\n- assertScreenshot:\n    path: home.png\n"})
	for _, want := range []string{`restart the app`, `open link \"https://example.com\"`, `retry 4 times`, `compare screenshot \"home\"`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestMigrateMaestro_RequiresSource(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "migrate_maestro", "arguments": map[string]any{}},
	})
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected error, got %+v", resp)
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "source is required") {
		t.Errorf("unexpected error message: %q", msg)
	}
}

func TestSystemDialogToolValidatesArguments(t *testing.T) {
	call := func(args map[string]any) map[string]any {
		return roundTrip(t, map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "system_dialog", "arguments": args},
		})
	}
	// Unknown action and tap without a button are rejected before anything runs.
	for name, args := range map[string]map[string]any{
		"unknown action": {"action": "type"}, // typing is deliberately not exposed
		"tap no button":  {"action": "tap"},
	} {
		resp := call(args)
		errObj, ok := resp["error"].(map[string]any)
		if !ok {
			t.Errorf("%s: expected a JSON-RPC error, got %+v", name, resp)
			continue
		}
		if msg, _ := errObj["message"].(string); msg == "" {
			t.Errorf("%s: error needs a message", name)
		}
	}
}

func TestSystemDialogToolDoesNotExposeTyping(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "system_dialog" {
			continue
		}
		for prop := range tool.InputSchema.Properties {
			if prop == "text" || prop == "value" || prop == "password" || prop == "field" {
				t.Errorf("system_dialog must not accept %q: secrets must not pass through an agent", prop)
			}
		}
		return
	}
	t.Fatal("system_dialog tool not found")
}

// A conversion warning must reach the agent in the tool result, and nothing may be written to
// the process stdout, which carries the JSON-RPC stream.
func TestMigrateMaestro_WarningsInResultNotOnStdout(t *testing.T) {
	src := t.TempDir()
	out := t.TempDir()
	flow := "appId: com.example.app\n---\n- launchApp\n- evalScript: ${output.x = 1}\n"
	if err := os.WriteFile(filepath.Join(src, "w.yaml"), []byte(flow), 0644); err != nil {
		t.Fatal(err)
	}

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "migrate_maestro", "arguments": map[string]any{"source": src, "output": out}},
	})
	w.Close()
	os.Stdout = oldStdout
	stray, _ := io.ReadAll(r)

	if len(stray) != 0 {
		t.Errorf("migrate_maestro wrote %q to stdout; only JSON-RPC may go there", stray)
	}
	text := resp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "warning: w.yaml: evalScript requires manual conversion") {
		t.Errorf("the warning must be in the tool result, got: %s", text)
	}
	if strings.Contains(text, "\x1b[") {
		t.Errorf("the result must not carry ANSI escapes: %q", text)
	}
}

// migrate_maestro must treat runFlow like `probe migrate maestro`: the helper becomes a recipe
// file and the caller `use`s it, instead of a call to a recipe that does not exist.
func TestMigrateMaestro_RunFlowBecomesRecipe(t *testing.T) {
	src := t.TempDir()
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "helpers"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "helpers", "login.yaml"), []byte("- tapOn: \"Login\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.yaml"), []byte("- launchApp\n- runFlow: helpers/login.yaml\n"), 0644); err != nil {
		t.Fatal(err)
	}
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "migrate_maestro", "arguments": map[string]any{"source": src, "output": out}},
	})
	text := resp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "2 converted, 0 converted with TODOs, 0 failed (of 2)") || !strings.Contains(text, `"verdict": "converted"`) {
		t.Fatalf("both files should convert: %s", text)
	}
	helper, err := os.ReadFile(filepath.Join(out, "helpers", "login.probe"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(helper), `recipe "flow login"`) {
		t.Errorf("the helper must be a recipe:\n%s", helper)
	}
	main, _ := os.ReadFile(filepath.Join(out, "main.probe"))
	if !strings.Contains(string(main), `use "helpers/login.probe"`) || strings.Contains(string(main), "TODO") {
		t.Errorf("the caller must use the recipe file:\n%s", main)
	}
}

func TestMigrateMaestro_WorkspaceConfigSelectsFlowsAndWritesProbeYAML(t *testing.T) {
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	files := map[string]string{
		"config.yaml": "flows:\n  - \"keep/*\"\nexcludeTags: [slow]\nonFlowStart:\n  - launchApp\n",
		"keep/a.yaml": "appId: com.example.app\ntags: [smoke]\n---\n- tapOn: \"Go\"\n",
		"skip/b.yaml": "appId: com.example.app\n---\n- tapOn: \"No\"\n",
	}
	for rel, body := range files {
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := migrateText(t, map[string]any{"source": src, "output": out})
	if !strings.Contains(text, "1 converted") || strings.Contains(text, "b.yaml") {
		t.Errorf("only the flows glob should convert:\n%s", text)
	}
	if !strings.Contains(text, `"probe_yaml"`) || !strings.Contains(text, "exclude_tags:\\n    - slow") || !strings.Contains(text, "tests:\\n  include:\\n    - keep/*") {
		t.Errorf("report lacks the probe.yaml with the tag filter and tests.include:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(out, "probe.yaml")); err != nil {
		t.Errorf("probe.yaml not written: %v", err)
	}
	probe, _ := os.ReadFile(filepath.Join(out, "keep", "a.probe"))
	if !strings.Contains(string(probe), "before each test") || !strings.Contains(string(probe), "@smoke") {
		t.Errorf("hook or tag missing:\n%s", probe)
	}
}

// FP-234: migrate_maestro takes format "annotations" (experimental), the same as probe migrate maestro --format annotations.
func TestMigrateMaestro_FormatAnnotations(t *testing.T) {
	// The point tap has a form since FP-242 and is written as TapAt; hideKeyboard is the step the migrator still has no mapping for.
	flow := "- launchApp\n- tapOn: \"Go\"\n- tapOn:\n    point: \"50%,50%\"\n- hideKeyboard\n"
	text := migrateText(t, map[string]any{"yaml": flow, "format": "annotations"})
	for _, want := range []string{`"format": "annotations"`, `"dart":`, "@ProbeSuite(", "Tap(text: 'Go')", "TapAt(ScreenPoint.percent(50.0, 50.0))", "TODO(migrate): close keyboard", "Format: annotations (experimental)", `"verdict": "converted_with_todos"`, "annotation-gap"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}

	// Writing: .dart files only, and a dry run writes nothing.
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(filepath.Join(src, "go.yaml"), []byte(flow), 0o644); err != nil {
		t.Fatal(err)
	}
	migrateText(t, map[string]any{"source": src, "output": out, "format": "annotations", "dry_run": "true"})
	if _, err := os.Stat(out); err == nil {
		t.Error("dry_run must not create the output directory")
	}
	migrateText(t, map[string]any{"source": src, "output": out, "format": "annotations"})
	if _, err := os.Stat(filepath.Join(out, "go.dart")); err != nil {
		t.Errorf("expected go.dart: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "go.probe")); err == nil {
		t.Error("no .probe file with format annotations")
	}
}

func TestMigrateMaestro_UnknownFormatIsRefused(t *testing.T) {
	resp := roundTrip(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "migrate_maestro", "arguments": map[string]any{"yaml": "- launchApp\n", "format": "dart"}},
	})
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected error, got %+v", resp)
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, `unknown format "dart"`) {
		t.Errorf("unexpected error message: %q", msg)
	}
}

// The tool schema documents the format argument and calls it experimental, and the website example uses it.
func TestMigrateMaestro_SchemaDocumentsFormat(t *testing.T) {
	var found bool
	for _, tool := range tools {
		if tool.Name != "migrate_maestro" {
			continue
		}
		found = true
		p, ok := tool.InputSchema.Properties["format"]
		if !ok {
			t.Fatal("migrate_maestro has no format property")
		}
		if !strings.Contains(p.Description, "experimental") || !strings.Contains(p.Description, "annotations") {
			t.Errorf("format description: %q", p.Description)
		}
		if !strings.Contains(tool.Description, "experimental") || !strings.Contains(tool.Description, "TODO(migrate)") {
			t.Errorf("tool description must say experimental and name the TODO comments")
		}
	}
	if !found {
		t.Fatal("migrate_maestro not listed")
	}
}

func TestMigrateMaestro_WebsiteDocumentsFormat(t *testing.T) {
	doc, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`format: "annotations"`, "experimental", "TODO(migrate)", "flutter_probe_annotation", "dart run build_runner build"} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("mcp.md must mention %q for migrate_maestro format annotations", want)
		}
	}
}

// FP-245: migrate_maestro always reports todo_steps and warning_steps, names an ignored option key, and with strict "true" fails the call
// (isError) when a step was lost or approximated.
func TestMigrateMaestro_StrictAndCountsFP245(t *testing.T) {
	lossy := "appId: com.example\njsEngine: rhino\n---\n- tapOn:\n    text: Go\n    longPress: true\n"
	call := func(args map[string]any) (string, bool) {
		resp := roundTrip(t, map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "migrate_maestro", "arguments": args},
		})
		res := resp["result"].(map[string]any)
		isErr, _ := res["isError"].(bool)
		return res["content"].([]any)[0].(map[string]any)["text"].(string), isErr
	}

	text, isErr := call(map[string]any{"yaml": lossy})
	if isErr {
		t.Errorf("without strict the call must not be an error:\n%s", text)
	}
	for _, want := range []string{`"warning_steps": 2`, `"todo_steps": 0`, `option \"longPress\" is not supported`, `key \"jsEngine\" is not supported`, "2 warning step(s)"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}

	text, isErr = call(map[string]any{"yaml": lossy, "strict": "true"})
	if !isErr || !strings.Contains(text, "strict:") {
		t.Errorf("strict must fail the call and say why (isError=%v):\n%s", isErr, text)
	}

	text, isErr = call(map[string]any{"yaml": "appId: com.example\n---\n- launchApp\n- tapOn: Go\n", "strict": "true"})
	if isErr {
		t.Errorf("strict must pass for a flow that converts without loss:\n%s", text)
	}
}
