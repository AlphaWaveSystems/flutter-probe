//go:build !windows

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-193: every MCP tool is called through the JSON-RPC entry point (tools/call), with valid arguments and with invalid ones, on a machine
// that has no device. Nothing here starts a simulator, an emulator or a phone: the PATH holds one stand-in `probe` script and nothing else, so
// adb, xcrun, emulator and dart cannot be found, and the device manager, the host command runner, the agent connection, Studio and the
// capture are fakes. What each tool is checked against is written down in docs/compat/mcp-tools.txt, and this test reads that file, so the
// page cannot claim more than the test runs. A run on a real device through the MCP is a separate task and is NOT done by this file.

// sweepProbe is the stand-in for the probe CLI. It prints its arguments, a widget tree block, and for `record` writes the output file. It only
// uses shell built-ins, because the PATH of the test holds nothing else.
const sweepProbe = `#!/bin/sh
echo "args: $*"
if [ -n "$PROBE_SWEEP_ARGV" ]; then
  for a in "$@"; do printf '%s\037' "$a"; done >> "$PROBE_SWEEP_ARGV"
  printf '\n' >> "$PROBE_SWEEP_ARGV"
fi
echo "[widget_tree]"
echo "Scaffold"
echo "[/widget_tree]"
case "$1" in
  record)
    while [ $# -gt 0 ]; do
      if [ "$1" = "--output" ]; then shift; printf 'test "recorded"\n  see "Home"\n' > "$1"; fi
      shift
    done ;;
esac
`

const toolMapPath = "../../docs/compat/mcp-tools.txt"

// toolClass is a row of docs/compat/mcp-tools.txt.
type toolClass struct{ offline, device string }

func readToolClasses(t *testing.T) map[string]toolClass {
	t.Helper()
	raw, err := os.ReadFile(toolMapPath)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]toolClass{}
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 4 {
			t.Fatalf("%s: want 4 fields in %q", toolMapPath, line)
		}
		name := strings.TrimSpace(f[0])
		if _, dup := out[name]; dup {
			t.Fatalf("%s: %s appears twice", toolMapPath, name)
		}
		out[name] = toolClass{strings.TrimSpace(f[1]), strings.TrimSpace(f[2])}
	}
	return out
}

// requireNoHostTools stops the test when a tool that could touch a device can be found. It is the safety belt of the whole file.
func requireNoHostTools(t *testing.T) {
	t.Helper()
	for _, name := range []string{"adb", "xcrun", "emulator", "dart", "flutter", "idevice_id", "iproxy", "idevicesyslog", "simctl"} {
		if p, err := exec.LookPath(name); err == nil {
			t.Fatalf("%s is on the PATH of the offline sweep (%s): it must not be", name, p)
		}
	}
}

// sweepEnv is an isolated working folder with every peer of the tools replaced.
type sweepEnv struct {
	s      *Server
	dir    string
	host   *fakeHost
	vars   map[string]string // values remembered from earlier calls: job_id, session_id
	spec   string
	studio *[]map[string]any
}

func newSweepEnv(t *testing.T, withStandIns bool) *sweepEnv {
	t.Helper()
	dir := isolate(t)
	bin := t.TempDir()
	if withStandIns {
		if err := os.WriteFile(filepath.Join(bin, "probe"), []byte(sweepProbe), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	requireNoHostTools(t)

	e := &sweepEnv{dir: dir, vars: map[string]string{}}
	e.host = &fakeHost{reply: func(name string, args []string) ([]byte, error) {
		return []byte("I/flutter ( 123): fixture line\n"), nil
	}}
	e.s = &Server{hostRunner: e.host}
	t.Cleanup(e.s.stopJobs)

	// The agent connection of the session tools.
	e.s.sessionReg().dial = func(_ context.Context, host string, port int, token string) (probelink.ProbeClient, string, error) {
		if !withStandIns {
			return nil, "", errors.New("no agent in the offline sweep")
		}
		return &fakeSessionClient{}, "", nil
	}
	if !withStandIns {
		return e
	}

	// The capture of take_screenshot: the stand-in writes the picture the app would have written.
	e.s.inlineRunner = func(script, flags, deviceID string) (string, error) {
		shots := filepath.Join(dir, "reports", "screenshots")
		if err := os.MkdirAll(shots, 0o755); err != nil {
			return "", err
		}
		writePNG(t, filepath.Join(shots, "home_1.png"), 8, 8, false)
		return "ok", nil
	}
	prevDart := dartRunner
	t.Cleanup(func() { dartRunner = prevDart })
	dartRunner = func(ctx context.Context, d string, args ...string) ([]byte, error) {
		return []byte("Built with build_runner\n"), nil
	}

	// Files the tools read.
	writeFile(t, filepath.Join(dir, "tests", "login.probe"), validProbe)
	writeFile(t, filepath.Join(dir, "reports", "r.json"), `{"tests":[]}`)
	writeFile(t, filepath.Join(dir, "pubspec.yaml"), projectPubspec)
	writeFile(t, filepath.Join(dir, "lib", "screens", "login.dart"), "@ProbeSuite(name: 'login')\nclass LoginScreen {}\n")
	writeBundle(t, filepath.Join(dir, "rec", "run1", "login"), recExchange("0001", 1, `{"id":1,"name":"Rex"}`), recExchange("0002", 2, `{"id":2,"name":"Tom"}`))
	e.spec = writeSpec(t)

	// The Studio automation endpoint.
	e.studio = fakeStudio(t, map[string]any{
		"open_workspace": []any{map[string]any{"name": "login.probe"}},
		"list_devices":   []any{},
		"connect":        map[string]any{"connected": true, "deviceId": "fixture-device"},
		"run_file":       map[string]any{"started": true},
		"run_script":     map[string]any{"started": true},
		"cancel":         map[string]any{"cancelled": true},
		"run_state":      map[string]any{"running": false},
		"results":        map[string]any{"running": false, "results": []any{}},
		"screenshot":     "iVBORw0KGgo=",
		"widget_tree":    "Scaffold",
		"list_dir":       []any{map[string]any{"name": "login.probe"}},
		"read_file":      "test \"x\"\n",
		"disconnect":     map[string]any{"connected": false},
		"ui_state":       map[string]any{"connected": true},
	})
	return e
}

// sweepResult is what a tools/call answered, read from the JSON that would go over the wire.
type sweepResult struct {
	text    string
	isErr   bool // an isError result
	rpcErr  bool // a JSON-RPC error
	code    float64
	message string
	content []any
}

func (r sweepResult) refused() bool { return r.isErr || r.rpcErr }

func toolsCallLine(id int, name, arguments string) string {
	params := fmt.Sprintf(`{"name":%q`, name)
	if arguments != "" {
		params += `,"arguments":` + arguments
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, id, params+"}")
}

// do sends one line through Server.handle (the entry point Run uses for every request) and checks the answer is a well-formed one.
func (e *sweepEnv) do(t *testing.T, label, line string) (res sweepResult) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("%s: panic: %v", label, p)
		}
	}()
	resp := e.s.handle(line)
	if resp == nil {
		t.Fatalf("%s: no response for a request with an id", label)
	}
	wire, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("%s: the response does not encode: %v", label, err)
	}
	byID := checkJSONRPCLines(t, label, string(wire))
	var m map[string]any
	if err := json.Unmarshal(wire, &m); err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if len(byID) != 1 {
		t.Fatalf("%s: want one response, got %d", label, len(byID))
	}
	if errObj, ok := m["error"].(map[string]any); ok {
		res.rpcErr = true
		res.code, _ = errObj["code"].(float64)
		res.message, _ = errObj["message"].(string)
		return res
	}
	result, _ := m["result"].(map[string]any)
	res.isErr, _ = result["isError"].(bool)
	res.content, _ = result["content"].([]any)
	for i, c := range res.content {
		block, _ := c.(map[string]any)
		switch block["type"] {
		case "text":
			s, ok := block["text"].(string)
			if !ok {
				t.Errorf("%s: text block %d has no text", label, i)
			}
			if i == 0 {
				res.text = s
			}
		case "image":
			if d, _ := block["data"].(string); d == "" || block["mimeType"] == nil {
				t.Errorf("%s: image block %d lacks data or mimeType", label, i)
			}
		default:
			t.Errorf("%s: content block %d has type %v", label, i, block["type"])
		}
	}
	if !res.isErr && len(res.content) == 0 {
		t.Errorf("%s: a successful result with no content", label)
	}
	return res
}

// resolve fills "$name" values with what an earlier call returned.
func (e *sweepEnv) resolve(args map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range args {
		if s, ok := v.(string); ok && strings.HasPrefix(s, "$") {
			if got, ok := e.vars[s[1:]]; ok {
				v = got
			}
		}
		out[k] = v
	}
	return out
}

// sweepCase is one valid call of one tool.
type sweepCase struct {
	tool     string
	args     map[string]any
	contains string // a text the first block must hold
	image    bool   // the answer carries a picture
	capture  string // "job_id" or "session_id": remember it for later cases
	before   func(t *testing.T, e *sweepEnv)
}

func waitForJob(t *testing.T, e *sweepEnv) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		r := e.do(t, "poll", toolsCallLine(90, "test_status", mustJSON(t, map[string]any{"job_id": e.vars["job_id"]})))
		var m map[string]any
		_ = json.Unmarshal([]byte(r.text), &m)
		if m["state"] != "running" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the stand-in job did not finish: %s", r.text)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const sweepMaestro = "appId: com.example.fixture\n---\n- launchApp\n- tapOn: \"Login\"\n- assertVisible: \"Welcome\"\n"

func sweepCases() []sweepCase {
	return []sweepCase{
		{tool: "list_devices", args: map[string]any{}, contains: "[]"},
		{tool: "list_simulators", args: map[string]any{}},
		{tool: "list_avds", args: map[string]any{}},
		{tool: "start_device", args: map[string]any{"platform": "android", "avd": "Fixture_AVD"}, contains: "Fixture_AVD"},
		{tool: "shutdown_device", args: map[string]any{"serial": "emulator-5554"}},
		{tool: "set_device_setting", args: map[string]any{"device": "emulator-5554", "setting": "appearance", "value": "dark"}, contains: "args: device set --device emulator-5554 -- appearance dark"},
		{tool: "get_widget_tree", args: map[string]any{}, contains: "Scaffold"},
		{tool: "read_test", args: map[string]any{"path": "tests/login.probe"}, contains: "see \"Welcome\""},
		{tool: "write_test", args: map[string]any{"path": "tests/new.probe", "content": validProbe}, contains: "Written: tests/new.probe"},
		{tool: "run_script", args: map[string]any{"script": validProbe}, contains: "args: test "},
		{tool: "run_tests", args: map[string]any{"paths": "tests"}, contains: "args: test tests"},
		{tool: "start_tests", args: map[string]any{"paths": "tests"}, contains: "job_id", capture: "job_id"},
		{tool: "test_status", args: map[string]any{"job_id": "$job_id"}, contains: "job_id"},
		{tool: "test_result", args: map[string]any{"job_id": "$job_id"}, contains: "args: test tests", before: waitForJob},
		{tool: "cancel_tests", args: map[string]any{"job_id": "$job_id"}, contains: "finished"},
		{tool: "list_files", args: map[string]any{"path": "tests"}, contains: "tests/login.probe"},
		{tool: "migrate_maestro", args: map[string]any{"yaml": sweepMaestro}, contains: "Report"},
		{tool: "lint", args: map[string]any{"paths": "tests"}, contains: "args: lint tests"},
		{tool: "take_screenshot", args: map[string]any{"name": "home"}, contains: "home_1.png", image: true},
		{tool: "get_report", args: map[string]any{"path": "reports/r.json"}, contains: "tests"},
		{tool: "perf_trend", args: map[string]any{"metric": "launch"}, contains: "args: perf trend --metric launch"},
		{tool: "perf_compare", args: map[string]any{"baseline": "a.json", "candidate": "b.json"}, contains: "args: perf compare a.json b.json"},
		{tool: "generate_test", args: map[string]any{"prompt": "log in"}, contains: "args: generate prompt --prompt log in"},
		{tool: "init_project", args: map[string]any{}, contains: "args: init"},
		{tool: "validate_project", args: map[string]any{}, contains: "args: validate --format json"},
		{tool: "doctor", args: map[string]any{}, contains: "args: doctor --format json"},
		{tool: "cheat_sheet", args: map[string]any{}, contains: "tap"},
		{tool: "update_status", args: map[string]any{}, contains: "current"},
		{tool: "generate_report", args: map[string]any{"input": "reports/r.json"}, contains: "Report generated"},
		{tool: "triage_failure", args: map[string]any{"input": "reports/r.json"}, contains: "args: triage --input reports/r.json"},
		{tool: "system_dialog", args: map[string]any{"action": "list"}, contains: "args: system-dialog list"},
		{tool: "record", args: map[string]any{"output": "tests/recorded.probe", "timeout": "5s"}, contains: "Recording complete"},
		{tool: "list_annotated_tests", args: map[string]any{}, contains: "lib/screens/login.dart"},
		{tool: "generate_annotated_tests", args: map[string]any{}, contains: "\"ok\""},
		{tool: "http_log", args: map[string]any{"recording": "rec"}, contains: "run1/login/0001"},
		{tool: "contract_check", args: map[string]any{"recording": "rec", "spec": "$spec"}, contains: "checked"},
		{tool: "contract_export", args: map[string]any{"dir": "pact-out", "recording": "rec", "consumer": "fixture"}},
		{tool: "device_logs", args: map[string]any{"device": "emulator-5554"}, contains: "1 of 1 lines"}, // not the line itself: the redactor keeps the session tokens of other tests, which may be inside it
		{tool: "set_permissions", args: map[string]any{"device": "emulator-5554", "app": "com.example.fixture", "permission": "camera", "action": "grant"}},
		{tool: "session_open", args: map[string]any{"host": "127.0.0.1", "token": "tok"}, contains: "session_id", capture: "session_id"},
		{tool: "session_step", args: map[string]any{"session_id": "$session_id", "step": `see "Welcome"`}},
		{tool: "session_close", args: map[string]any{"session_id": "$session_id"}},
		{tool: "studio_open_workspace", args: map[string]any{"path": "."}, contains: "login.probe"},
		{tool: "studio_list_devices", args: map[string]any{}},
		{tool: "studio_connect", args: map[string]any{"device_id": "fixture-device"}, contains: "connected"},
		{tool: "studio_run_file", args: map[string]any{"path": "tests/login.probe", "line": 2}, contains: "started"},
		{tool: "studio_run_script", args: map[string]any{"script": validProbe}, contains: "started"},
		{tool: "studio_cancel", args: map[string]any{}, contains: "cancelled"},
		{tool: "studio_run_state", args: map[string]any{}, contains: "running"},
		{tool: "studio_results", args: map[string]any{}, contains: "results"},
		{tool: "studio_screenshot", args: map[string]any{}, image: true},
		{tool: "studio_widget_tree", args: map[string]any{}, contains: "Scaffold"},
		{tool: "studio_list_dir", args: map[string]any{"dir": "."}, contains: "login.probe"},
		{tool: "studio_read_file", args: map[string]any{"path": "tests/login.probe"}, contains: "test"},
		{tool: "studio_disconnect", args: map[string]any{}, contains: "connected"},
		{tool: "studio_ui_state", args: map[string]any{}, contains: "connected"},
	}
}

func TestToolNamesAreTheToolsOfToolsList(t *testing.T) {
	names := ToolNames()
	if len(names) != len(tools) || len(names) < 40 {
		t.Fatalf("ToolNames has %d names for %d tools", len(names), len(tools))
	}
	seen := map[string]bool{}
	for i, n := range names {
		if n != tools[i].Name || seen[n] {
			t.Fatalf("name %d is %q (tool %q, duplicate %v)", i, n, tools[i].Name, seen[n])
		}
		seen[n] = true
	}
}

// Every tool has a row in docs/compat/mcp-tools.txt and a valid call here, and nothing else is named.
func TestEveryToolHasAMatrixRowAndAnOfflineCase(t *testing.T) {
	classes := readToolClasses(t)
	cases := map[string]bool{}
	for _, c := range sweepCases() {
		if cases[c.tool] {
			t.Errorf("two valid cases for %s", c.tool)
		}
		cases[c.tool] = true
	}
	for _, name := range ToolNames() {
		if _, ok := classes[name]; !ok {
			t.Errorf("%s has no row in docs/compat/mcp-tools.txt", name)
		}
		if !cases[name] {
			t.Errorf("%s has no valid case in sweepCases", name)
		}
	}
	listed := map[string]bool{}
	for _, name := range ToolNames() {
		listed[name] = true
	}
	for name, c := range classes {
		if !listed[name] {
			t.Errorf("docs/compat/mcp-tools.txt lists %s, which is not a tool", name)
		}
		if c.offline != "offline" && c.offline != "stand-in" && c.offline != "arguments" {
			t.Errorf("%s: unknown offline class %q", name, c.offline)
		}
		if c.device != "yes" && c.device != "no" && c.device != "partly" {
			t.Errorf("%s: unknown device column %q", name, c.device)
		}
	}
	for name := range cases {
		if !listed[name] {
			t.Errorf("a valid case names %s, which is not a tool", name)
		}
	}
}

// A valid call of every tool, in the order of the cases (a later case may use what an earlier one returned). A tool of class offline or
// stand-in must answer a result that is not an error; a tool of class arguments must refuse, because the host tool it needs is absent.
func TestEveryToolAnswersAValidCallOffline(t *testing.T) {
	classes := readToolClasses(t)
	e := newSweepEnv(t, true)
	e.vars["spec"] = e.spec
	id := 100
	for _, c := range sweepCases() {
		t.Run(c.tool, func(t *testing.T) {
			if c.before != nil {
				c.before(t, e)
			}
			id++
			args := mustJSON(t, e.resolve(c.args))
			r := e.do(t, c.tool, toolsCallLine(id, c.tool, args))
			class := classes[c.tool]
			if class.offline == "arguments" {
				if !r.refused() {
					t.Fatalf("%s is class arguments but answered a result: %.300q", c.tool, r.text)
				}
				return
			}
			if r.refused() {
				t.Fatalf("%s: valid call refused (rpc=%v isError=%v code=%v): %.400q %s", c.tool, r.rpcErr, r.isErr, r.code, r.text, r.message)
			}
			if c.contains != "" && !strings.Contains(r.text, c.contains) {
				t.Errorf("%s: answer lacks %q: %.400q", c.tool, c.contains, r.text)
			}
			if c.image {
				if len(r.content) < 2 {
					t.Errorf("%s: want a picture block, got %d blocks", c.tool, len(r.content))
				}
			}
			switch c.capture {
			case "job_id":
				var m map[string]any
				if err := json.Unmarshal([]byte(r.text), &m); err != nil || m["job_id"] == nil {
					t.Fatalf("no job_id in %q", r.text)
				}
				e.vars["job_id"] = fmt.Sprint(m["job_id"])
			case "session_id":
				e.vars["session_id"] = sessionID(t, r.text)
			}
		})
	}

	// What the stand-ins were asked is part of the check: no host command beyond the two the tools build, and no device was named but the fixture's.
	for _, call := range e.host.calls {
		if !strings.HasPrefix(call, "adb -s emulator-5554 ") {
			t.Errorf("an unexpected host command reached the fake runner: %q", call)
		}
	}
	if len(e.host.calls) != 2 {
		t.Errorf("host commands = %q, want the log read and the permission grant", e.host.calls)
	}
}

// Invalid arguments: the tools that check their own required arguments refuse a call without them. The others hand the empty value on to the
// peer that refuses it (the probe CLI, or Probe Studio, which the fake Studio does not do), or treat it as a call that finds nothing to do. The
// second list is explicit, so a new tool must be put in one of the two on purpose.
var delegatesRequiredArguments = map[string]string{
	"set_device_setting":    "the probe CLI refuses a missing device, setting or value",
	"session_close":         "closing an unknown session is reported, not an error (as the tool says)",
	"studio_open_workspace": "Probe Studio refuses a missing path",
	"studio_run_file":       "Probe Studio refuses a missing path",
	"studio_run_script":     "Probe Studio refuses a missing script",
	"studio_list_dir":       "Probe Studio refuses a missing folder",
	"studio_read_file":      "Probe Studio refuses a missing path",
}

func TestToolsRefuseMissingRequiredArguments(t *testing.T) {
	e := newSweepEnv(t, true)
	id := 200
	for _, tool := range tools {
		if len(tool.InputSchema.Required) == 0 {
			continue
		}
		t.Run(tool.Name, func(t *testing.T) {
			id++
			r := e.do(t, tool.Name, toolsCallLine(id, tool.Name, "{}"))
			if _, delegated := delegatesRequiredArguments[tool.Name]; delegated {
				if r.refused() {
					t.Errorf("%s is listed as delegating its required arguments to the CLI, but refuses them itself: remove it from the list", tool.Name)
				}
				return
			}
			if !r.refused() {
				t.Errorf("%s answered a call without %v: %.300q", tool.Name, tool.InputSchema.Required, r.text)
			}
		})
	}
}

// Invalid values that name something: each of these must be refused by the tool, not run.
func TestToolsRefuseInvalidValues(t *testing.T) {
	e := newSweepEnv(t, true)
	cases := []struct {
		tool string
		args string
		want string // a text of the refusal
	}{
		{"start_device", `{"platform":"windows"}`, "platform must be"},
		{"start_device", `{"platform":"android"}`, "avd is required"},
		{"start_device", `{"platform":"android","avd":"a","timeout":"soon"}`, "invalid timeout"},
		{"shutdown_device", `{}`, "udid"},
		{"write_test", `{"path":"tests/x.txt","content":"x"}`, ".probe"},
		{"write_test", `{"path":"tests/x.probe","content":"this is not valid probescript @@@ !!!\n  unterminated \"string"}`, "syntax error"},
		{"write_test", `{"path":"tests/generated/x.probe","content":"test \"a\"\n  see \"b\"\n"}`, "generated"},
		{"read_test", `{"path":"tests/missing.probe"}`, "Cannot read file"},
		{"run_script", `{"script":"test \"a\"\n  see \"b\"\n","flags":"--upload-url x"}`, "hosted upload"},
		{"run_script", `{"script":"test \"a\"\n  see \"b\"\n","flags":"--yes"}`, "--yes"},
		{"run_tests", `{"flags":"-y"}`, "--yes"},
		{"run_tests", `{"format":"xml"}`, "format"},
		{"start_tests", `{"paths":"tests","flags":"--upload-token t"}`, "hosted upload"},
		{"test_status", `{"job_id":"nope"}`, ""},
		{"test_result", `{"job_id":"nope"}`, ""},
		{"cancel_tests", `{"job_id":"nope"}`, ""},
		{"migrate_maestro", `{}`, "source is required"},
		{"get_report", `{"path":"reports/missing.json"}`, "Cannot read report"},
		{"perf_compare", `{"baseline":"a.json"}`, "required"},
		{"generate_test", `{}`, "prompt is required"},
		{"cheat_sheet", `{"section":"no such section"}`, "no cheat sheet section"},
		{"system_dialog", `{"action":"explode"}`, "unknown action"},
		{"system_dialog", `{"action":"tap"}`, "needs a button"},
		{"record", `{"timeout":"soon"}`, "invalid timeout"},
		{"http_log", `{}`, "session_id"},
		{"http_log", `{"recording":"rec","status":"abc"}`, "status"},
		{"contract_check", `{"recording":"rec"}`, ""},
		{"contract_export", `{"recording":"rec"}`, ""},
		{"device_logs", `{"device":"not a device!"}`, ""},
		{"set_permissions", `{"device":"emulator-5554","app":"com.example.fixture","permission":"teleport","action":"grant"}`, ""},
		{"session_open", `{"host":"127.0.0.1"}`, ""},
		{"session_step", `{"session_id":"s-none","step":"see \"x\""}`, ""},
		{"studio_connect", `{}`, "device_id"},
		{"studio_run_file", `{"path":"tests/login.probe","line":"two"}`, "number"},
	}
	for i, c := range cases {
		t.Run(fmt.Sprintf("%s/%d", c.tool, i), func(t *testing.T) {
			r := e.do(t, c.tool, toolsCallLine(300+i, c.tool, c.args))
			if !r.refused() {
				t.Fatalf("%s %s was not refused: %.300q", c.tool, c.args, r.text)
			}
			if c.want != "" && !strings.Contains(strings.ToLower(r.text+" "+r.message), strings.ToLower(c.want)) {
				t.Errorf("%s: the refusal does not say %q: %q %q", c.tool, c.want, r.text, r.message)
			}
		})
	}
}

// Whatever shape the arguments take, and with no stand-in at all (no CLI, no agent, no Studio, no host tool), every tool answers with
// a well-formed result or error and never panics.
func TestEveryToolSurvivesMalformedArguments(t *testing.T) {
	e := newSweepEnv(t, false)
	long := strings.Repeat("a", 5000)
	every := func(v any) string {
		m := map[string]any{}
		for _, tool := range tools {
			for name := range tool.InputSchema.Properties {
				m[name] = v
			}
		}
		return mustJSON(t, m)
	}
	// Properties of a single tool only: a key of another tool is an unknown one, which a tool must ignore.
	only := func(tool mcpTool, v any) string {
		m := map[string]any{}
		for name := range tool.InputSchema.Properties {
			m[name] = v
		}
		return mustJSON(t, m)
	}
	id := 400
	for _, tool := range tools {
		variants := []struct{ name, args string }{
			{"omitted", ""},
			{"null", "null"},
			{"empty object", "{}"},
			{"array", "[]"},
			{"string", `"text"`},
			{"number", "7"},
			{"every property a number", only(tool, 123)},
			{"every property true", only(tool, true)},
			{"every property null", only(tool, nil)},
			{"every property an object", only(tool, map[string]any{"a": []int{1}})},
			{"every property empty", only(tool, "")},
			{"every property very long", only(tool, long)},
			{"every property hostile text", only(tool, "x\"\n$(touch pwned) `id` ; \x00 \u202e")},
			{"unknown arguments only", `{"no_such_argument":"x","another":1}`},
			{"every argument of every tool", every("x")},
		}
		for _, v := range variants {
			t.Run(tool.Name+"/"+v.name, func(t *testing.T) {
				id++
				r := e.do(t, tool.Name+"/"+v.name, toolsCallLine(id, tool.Name, v.args))
				if r.rpcErr && r.code != -32602 {
					t.Errorf("JSON-RPC error %v %q for malformed arguments; want -32602 or an isError result", r.code, r.message)
				}
			})
		}
	}
	if _, err := os.Stat(filepath.Join(e.dir, "pwned")); err == nil {
		t.Fatal("a hostile argument created a file")
	}
	if len(e.host.calls) != 0 {
		// With the hostile values the host runner may be asked for a command line, never for one that is not adb or xcrun.
		for _, c := range e.host.calls {
			if !strings.HasPrefix(c, "adb ") && !strings.HasPrefix(c, "xcrun ") {
				t.Errorf("an unexpected host command reached the fake runner: %q", c)
			}
		}
	}
}

// A request that is not a tools/call stays well formed too: the unknown tool and a missing name.
func TestUnknownToolAndMissingNameAreInvalidParams(t *testing.T) {
	e := newSweepEnv(t, false)
	for _, line := range []string{
		toolsCallLine(1, "no_such_tool", "{}"),
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":[]}`,
	} {
		r := e.do(t, line, line)
		if !r.rpcErr || r.code != -32602 {
			t.Errorf("%s: want -32602, got rpc=%v code=%v text=%q", line, r.rpcErr, r.code, r.text)
		}
	}
}
