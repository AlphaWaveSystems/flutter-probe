//go:build !windows

package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// FP-308: list_files ran `probe lint <path> --list` for eight months and lint has no such flag. The offline sweep did not see it, because its stand-in
// `probe` answers to any arguments. This test makes the stand-in write down the command line of every call, with every optional argument of the
// tools that become a flag, and compares the distinct command lines with testdata/cli_invocations.golden. The probe CLI package reads the same file and
// checks each line against the real cobra command set (internal/cli/mcp_contract_test.go), so a flag or a subcommand that does not exist fails the
// build there. Regenerate the file with PROBE_UPDATE_GOLDEN=1 go test ./internal/mcp/ -run TestEveryCLIInvocation.
//
// What it cannot cover, and the golden file says so in its header: a tool that does not run the probe CLI (it reads a file, talks to the device
// manager, adb or xcrun, runs dart, calls the agent or Probe Studio, or answers from memory) has no command line to check; and a value of a flag is
// not checked, only its name, whether it takes a value, and the number of positional arguments.

const cliContractGolden = "testdata/cli_invocations.golden"

// noProbeCLI is every tool whose calls do not run the probe CLI, with the reason. A tool in this map must not run it; a tool that is not in it must.
var noProbeCLI = map[string]string{
	"list_devices":             "asks the device manager (adb, xcrun, emulator) directly",
	"list_simulators":          "asks the device manager (xcrun simctl) directly",
	"list_avds":                "asks the device manager (the emulator tool) directly",
	"start_device":             "starts a virtual device through the device manager",
	"shutdown_device":          "stops a virtual device through the device manager",
	"read_test":                "reads a file",
	"write_test":               "parses the script in the server and writes a file",
	"cancel_tests":             "stops a job that start_tests started",
	"test_status":              "reports on a job that start_tests started",
	"test_result":              "reports on a job that start_tests started",
	"migrate_maestro":          "converts in the server with the converter library, and lints in process",
	"get_report":               "reads a file",
	"cheat_sheet":              "answers from memory",
	"update_status":            "asks the update check, not the CLI",
	"list_annotated_tests":     "reads Dart files",
	"generate_annotated_tests": "runs dart (build_runner), not probe",
	"http_log":                 "reads files of a recording",
	"list_files":               "walks the folder in the server (FP-308); it ran `probe lint --list` before",
	"device_logs":              "reads the device log through the host command runner (adb, xcrun)",
	"set_permissions":          "grants permissions through the host command runner (adb, xcrun)",
	"contract_check":           "checks recorded exchanges against an OpenAPI file in the server",
	"contract_export":          "writes a Pact file from recorded exchanges in the server",
}

// contractCalls are calls with every optional argument that the server turns into a flag or a word of the command line. They run after the cases of
// the offline sweep.
func contractCalls() []sweepCase {
	return []sweepCase{
		{tool: "run_tests", args: map[string]any{
			"paths": "tests/a.probe tests/b.probe", "tag": "smoke", "include_tags": "a,b", "exclude_tags": "c", "test_output_dir": "out",
			"flags": "--timeout 30s -e USER=ana", "device": "emulator-5554", "composite_devices": "a=android b=ios",
		}},
		{tool: "run_tests", args: map[string]any{"paths": "tests", "format": "json", "port": "48700"}},
		{tool: "start_tests", args: map[string]any{
			"paths": "tests/a.probe", "tag": "smoke", "include_tags": "a", "exclude_tags": "c", "test_output_dir": "out",
			"flags": "--timeout 30s", "device": "emulator-5554", "composite_devices": "a=android", "port": "50123",
		}, capture: "job_id"},
		{tool: "run_script", args: map[string]any{"script": validProbe, "device": "emulator-5554", "flags": "--timeout 10s", "port": "48700"}},
		{tool: "get_widget_tree", args: map[string]any{"device": "emulator-5554", "compact": "true", "port": "48700"}},
		{tool: "get_widget_tree", args: map[string]any{"format": "json"}},
		{tool: "take_screenshot", args: map[string]any{"name": "home", "device": "emulator-5554", "port": "48700", "source": "device"}, image: true},
		{tool: "lint", args: map[string]any{"paths": "tests tests/a.probe", "contract": "true"}},
		{tool: "lint", args: map[string]any{"paths": "tests", "strict": "true"}},
		{tool: "perf_trend", args: map[string]any{"metric": "launch", "filter": "login", "last": "5", "history": "reports/perf-history.jsonl"}},
		{tool: "perf_compare", args: map[string]any{"baseline": "a.json", "candidate": "b.json", "tolerance": "10", "metrics": "memory,cpu"}},
		{tool: "generate_test", args: map[string]any{"prompt": "log in", "output": "tests/new.probe", "model": "claude-sonnet-4-20250514"}},
		{tool: "generate_report", args: map[string]any{"input": "reports/r.json", "output": "reports/out.html", "format": "html-detailed", "flags": "--open"}},
		{tool: "triage_failure", args: map[string]any{"input": "reports/r.json", "output": "reports/triage.json"}},
		{tool: "record", args: map[string]any{"output": "tests/rec2.probe", "device": "emulator-5554", "timeout": "5s", "keep_pauses": "true"}},
		{tool: "set_device_setting", args: map[string]any{"device": "emulator-5554", "app": "com.example.app", "setting": "language", "value": "de"}},
		{tool: "doctor", args: map[string]any{"config": "probe.yaml"}},
		{tool: "validate_project", args: map[string]any{"config": "probe.yaml"}},
		{tool: "system_dialog", args: map[string]any{"action": "see", "title": "Allow", "app": "com.example.app", "device": "emulator-5554"}},
		{tool: "system_dialog", args: map[string]any{"action": "list", "title": "Allow", "app": "com.example.app", "device": "emulator-5554"}},
		{tool: "system_dialog", args: map[string]any{"action": "tap", "button": "Allow", "title": "Allow", "app": "com.example.app", "device": "emulator-5554"}},
		{tool: "system_dialog", args: map[string]any{"action": "dismiss", "title": "Allow", "app": "com.example.app", "device": "emulator-5554"}},
		{tool: "system_dialog", args: map[string]any{"action": "wait", "gone": "true", "title": "Allow", "app": "com.example.app", "device": "emulator-5554"}},
		{tool: "system_dialog", args: map[string]any{"action": "sign-in-sandbox", "title": "Sign In", "app": "com.example.app", "device": "emulator-5554"}},
	}
}

var (
	inlineTmpName = regexp.MustCompile(`[^ \x1f]*probe-mcp-[0-9]+\.probe`)
)

// drainArgv returns the command lines the stand-in probe wrote since the last drain, and empties the log.
func drainArgv(t *testing.T, log string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	if err := os.Truncate(log, 0); err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" {
			continue
		}
		out = append(out, strings.Split(strings.TrimSuffix(line, "\x1f"), "\x1f"))
	}
	return out
}

func normalizeArgv(dirs []string, argv []string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		for _, d := range dirs {
			a = strings.ReplaceAll(a, d, "<workspace>")
		}
		out[i] = inlineTmpName.ReplaceAllString(a, "<tmp>/probe-mcp.probe")
	}
	return out
}

func TestEveryCLIInvocationOfAToolIsRecorded(t *testing.T) {
	golden, err := filepath.Abs(cliContractGolden) // before the sweep moves the working directory to a temporary folder
	if err != nil {
		t.Fatal(err)
	}
	e := newSweepEnv(t, true)
	log := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("PROBE_SWEEP_ARGV", log)
	dirs := []string{e.dir}
	if real, err := filepath.EvalSymlinks(e.dir); err == nil && real != e.dir {
		dirs = append([]string{real}, dirs...)
	}

	// The screenshot tool runs its script through a runner that the sweep replaces; the command line it would have built is recorded here.
	var inline [][]string
	stub := e.s.inlineRunner
	e.s.inlineRunner = func(script, flags, deviceID string) (string, error) {
		inline = append(inline, inlineScriptArgs("/tmp/probe-mcp-1.probe", flags, deviceID))
		return stub(script, flags, deviceID)
	}

	e.vars["spec"] = e.spec
	seen := map[string]bool{} // tools that ran the probe CLI in at least one call
	distinct := map[string]bool{}
	id := 1000
	for _, c := range append(sweepCases(), contractCalls()...) {
		if c.before != nil {
			c.before(t, e)
		}
		id++
		r := e.do(t, c.tool, toolsCallLine(id, c.tool, mustJSON(t, e.resolve(c.args))))
		if c.capture == "job_id" {
			var m map[string]any
			if err := json.Unmarshal([]byte(r.text), &m); err == nil && m["job_id"] != nil {
				e.vars["job_id"] = fmt.Sprint(m["job_id"])
			}
		}
		if c.capture == "session_id" {
			e.vars["session_id"] = sessionID(t, r.text)
		}
		if c.tool == "start_tests" {
			waitForJob(t, e) // the run starts the CLI in the background
		}
		got := drainArgv(t, log)
		if c.tool == "take_screenshot" {
			got = append(got, inline...)
			inline = nil
		}
		if len(got) > 0 {
			seen[c.tool] = true
		}
		for _, argv := range got {
			var line strings.Builder
			enc := json.NewEncoder(&line)
			enc.SetEscapeHTML(false) // keep <workspace> and <tmp> readable
			if err := enc.Encode(normalizeArgv(dirs, argv)); err != nil {
				t.Fatal(err)
			}
			distinct[strings.TrimSuffix(line.String(), "\n")] = true
		}
	}

	// A tool is in noProbeCLI or it ran the CLI, and the map is not allowed to be stale in either direction.
	for _, name := range ToolNames() {
		_, listed := noProbeCLI[name]
		switch {
		case listed && seen[name]:
			t.Errorf("%s ran the probe CLI but is listed in noProbeCLI (%s)", name, noProbeCLI[name])
		case !listed && !seen[name] && !strings.HasPrefix(name, "studio_") && !strings.HasPrefix(name, "session_"):
			t.Errorf("%s never ran the probe CLI in a sweep call and is not listed in noProbeCLI: add a call that runs it, or the reason", name)
		}
	}
	for name := range noProbeCLI {
		if !contains(ToolNames(), name) {
			t.Errorf("noProbeCLI lists %s, which is not a tool", name)
		}
	}

	lines := make([]string, 0, len(distinct))
	for l := range distinct {
		lines = append(lines, l)
	}
	sort.Strings(lines)
	want := renderCLIGolden(lines)
	if os.Getenv("PROBE_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v: run PROBE_UPDATE_GOLDEN=1 go test ./internal/mcp/ -run TestEveryCLIInvocation", err)
	}
	if string(have) != want {
		t.Errorf("the command lines the tools run changed. Review the difference, then regenerate with PROBE_UPDATE_GOLDEN=1 go test ./internal/mcp/ -run TestEveryCLIInvocation and let the CLI test (internal/cli) check them:\n%s", lineDiff(string(have), want))
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func renderCLIGolden(lines []string) string {
	var b strings.Builder
	b.WriteString("# The distinct probe command lines the MCP tools run in the offline sweep and in the all-arguments calls (internal/mcp/cli_contract_test.go).\n")
	b.WriteString("# One JSON array per line, with <workspace> and <tmp> for the folders of the test. internal/cli/mcp_contract_test.go checks every line against the real\n")
	b.WriteString("# cobra commands: the subcommand, the flag names, whether a flag takes a value, and the positional arguments. A flag value is not checked.\n")
	b.WriteString("# Tools that do not run the probe CLI, and so have no line here:\n")
	names := make([]string, 0, len(noProbeCLI))
	for n := range noProbeCLI {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(&b, "#   %s: %s\n", n, noProbeCLI[n])
	}
	b.WriteString("#   studio_* and session_*: Probe Studio's automation endpoint and the agent connection, not the CLI\n")
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	return b.String()
}

func lineDiff(have, want string) string {
	hs, ws := map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(have, "\n") {
		hs[l] = true
	}
	var out []string
	for _, l := range strings.Split(want, "\n") {
		ws[l] = true
		if !hs[l] {
			out = append(out, "+ "+l)
		}
	}
	for _, l := range strings.Split(have, "\n") {
		if !ws[l] {
			out = append(out, "- "+l)
		}
	}
	return strings.Join(out, "\n")
}
