package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// isolate puts a test in an empty directory with no probe CLI, no Studio and a stub device manager, so every tool runs without
// a device, a CLI or a network and nothing it writes lands in the repository.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", filepath.Join(dir, "no-bin"))
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("PROBE_STUDIO_AUTOMATION_FILE", filepath.Join(dir, "no-studio.json"))
	prev := deviceManager
	t.Cleanup(func() { deviceManager = prev })
	deviceManager = func() devManager { return &fakeManager{devices: []device.Device{}} }
	return dir
}

// captureProcessStdout points os.Stdout at a pipe until the returned function is called, which returns everything written.
func captureProcessStdout(t *testing.T) func() string {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = pw
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&buf, pr)
	}()
	return func() string {
		os.Stdout = orig
		_ = pw.Close()
		<-done
		_ = pr.Close()
		return buf.String()
	}
}

// serve feeds the lines to a server and returns what its output writer received.
func serve(t *testing.T, lines ...string) string {
	t.Helper()
	var out bytes.Buffer
	s := &Server{in: bufio.NewReader(strings.NewReader(strings.Join(lines, "\n") + "\n")), out: &out}
	finished := make(chan error, 1)
	go func() { finished <- s.Run() }()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("Run did not finish for %v", lines)
	}
	return out.String()
}

func callLine(id int, name string, args map[string]string) string {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": id, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	return string(b)
}

// checkJSONRPCLines fails unless every line is one JSON-RPC 2.0 response (exactly one of result and error) and returns them by id.
func checkJSONRPCLines(t *testing.T, label, out string) map[string]map[string]any {
	t.Helper()
	byID := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Errorf("%s: output line is not JSON: %.200q", label, line)
			continue
		}
		if m["jsonrpc"] != "2.0" {
			t.Errorf("%s: jsonrpc = %v in %.200q", label, m["jsonrpc"], line)
		}
		_, hasResult := m["result"]
		_, hasError := m["error"]
		if hasResult == hasError {
			t.Errorf("%s: want exactly one of result and error: %.200q", label, line)
		}
		if hasError {
			e, _ := m["error"].(map[string]any)
			if _, ok := e["code"].(float64); !ok || e["message"] == nil {
				t.Errorf("%s: error without code and message: %.200q", label, line)
			}
		} else if res, ok := m["result"].(map[string]any); ok {
			if c, has := res["content"]; has {
				if _, ok := c.([]any); !ok {
					t.Errorf("%s: content is not an array: %.200q", label, line)
				}
			}
			if v, has := res["isError"]; has {
				if _, ok := v.(bool); !ok {
					t.Errorf("%s: isError is not a boolean: %.200q", label, line)
				}
			}
		}
		byID[fmt.Sprint(m["id"])] = m
	}
	return byID
}

// sampleArgs fills every property of a tool with a short placeholder.
func sampleArgs(tool mcpTool, required bool) map[string]string {
	args := map[string]string{}
	if required {
		for _, name := range tool.InputSchema.Required {
			args[name] = "x"
		}
		return args
	}
	for name := range tool.InputSchema.Properties {
		args[name] = "x"
	}
	return args
}

// Every tool, called with no arguments, with its required arguments and with all of them, with no device, no CLI and no Studio:
// nothing may reach the process stdout (it is the JSON-RPC channel), and the server's output must be JSON-RPC lines only.
func TestEveryToolKeepsStdoutPureJSONRPC(t *testing.T) {
	isolate(t)
	if len(tools) < 40 {
		t.Fatalf("only %d tools registered; the guard would be vacuous", len(tools))
	}
	for _, tool := range tools {
		for _, mode := range []string{"none", "required", "all"} {
			t.Run(tool.Name+"/"+mode, func(t *testing.T) {
				var args map[string]string
				switch mode {
				case "none":
					args = map[string]string{}
				case "required":
					args = sampleArgs(tool, true)
				default:
					args = sampleArgs(tool, false)
				}
				stop := captureProcessStdout(t)
				out := serve(t, callLine(7, tool.Name, args))
				leaked := stop()
				if leaked != "" {
					t.Errorf("%s wrote to the process stdout: %.300q", tool.Name, leaked)
				}
				byID := checkJSONRPCLines(t, tool.Name, out)
				resp, ok := byID["7"]
				if !ok {
					t.Fatalf("%s: no response for id 7: %.300q", tool.Name, out)
				}
				if e, isErr := resp["error"].(map[string]any); isErr && e["code"] != float64(-32602) {
					// A tool answers a refused argument with -32602 and every other failure with an isError result.
					t.Errorf("%s: JSON-RPC error %v for a tool failure; want an isError result", tool.Name, e)
				}
			})
		}
	}
}

func TestProtocolFaultsAreJSONRPCErrors(t *testing.T) {
	isolate(t)
	tests := []struct {
		name string
		line string
		id   string
		code float64
	}{
		{"not json", `{"jsonrpc":`, "<nil>", -32700},
		{"unknown method", `{"jsonrpc":"2.0","id":3,"method":"resources/nope"}`, "3", -32601},
		{"unknown tool", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"no_such_tool","arguments":{}}}`, "3", -32602},
		{"params not an object", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":"text"}`, "3", -32602},
		{"missing argument", callLine(3, "read_test", map[string]string{}), "3", -32602},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			byID := checkJSONRPCLines(t, tc.name, serve(t, tc.line))
			resp := byID[tc.id]
			if resp == nil {
				t.Fatalf("no response for id %s", tc.id)
			}
			e, _ := resp["error"].(map[string]any)
			if e == nil || e["code"] != tc.code {
				t.Fatalf("response = %v, want JSON-RPC error %v", resp, tc.code)
			}
		})
	}
}

func TestToolFailuresAreIsErrorResults(t *testing.T) {
	dir := isolate(t)
	missing := filepath.Join(dir, "missing.probe")
	tests := []struct {
		name string
		line string
	}{
		{"file not found", callLine(4, "read_test", map[string]string{"path": missing})},
		{"probe CLI absent", callLine(4, "lint", map[string]string{"paths": dir})},
		{"no device", callLine(4, "get_widget_tree", map[string]string{})},
		{"syntax error", callLine(4, "write_test", map[string]string{"path": filepath.Join(dir, "a.probe"), "content": "this is not valid probescript @@@ !!!\n  unterminated \"string"})},
		{"no Studio", callLine(4, "studio_list_devices", map[string]string{})},
		{"unknown job", callLine(4, "test_status", map[string]string{"job_id": "nope"})},
		{"migrate source missing", callLine(4, "migrate_maestro", map[string]string{"source": filepath.Join(dir, "no-such-dir")})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := checkJSONRPCLines(t, tc.name, serve(t, tc.line))["4"]
			if resp == nil {
				t.Fatal("no response")
			}
			if resp["error"] != nil {
				t.Fatalf("a tool failure came back as a JSON-RPC error: %v", resp["error"])
			}
			res, _ := resp["result"].(map[string]any)
			if res["isError"] != true {
				t.Fatalf("result = %v, want isError:true", res)
			}
			content, _ := res["content"].([]any)
			if len(content) == 0 {
				t.Fatal("an isError result carries its message in content")
			}
		})
	}
}

// fakeProbeCLI puts a probe on PATH that sleeps; it returns a file that exists once the CLI is running.
func fakeProbeCLI(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in for the CLI")
	}
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(dir, "started")
	script := "#!/bin/sh\nPATH=/bin:/usr/bin\ntouch '" + started + "'\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "probe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return started
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", path)
}

func TestCancelledNotificationStopsTheCallAndSuppressesItsResponse(t *testing.T) {
	dir := isolate(t)
	started := fakeProbeCLI(t, dir)

	pr, pw := io.Pipe()
	out := &syncBuffer{}
	s := &Server{in: bufio.NewReader(pr), out: out}
	finished := make(chan error, 1)
	go func() { finished <- s.Run() }()

	// 11 is a long call that the client cancels.
	fmt.Fprintln(pw, callLine(11, "lint", map[string]string{"paths": dir}))
	waitForFile(t, started)
	begin := time.Now()
	fmt.Fprintln(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":11,"reason":"user"}}`)
	// A cancellation for a call that is not running is harmless, and so is one with no id.
	fmt.Fprintln(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":999}}`)
	fmt.Fprintln(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{}}`)
	fmt.Fprintln(pw, `{"jsonrpc":"2.0","id":13,"method":"tools/list"}`)
	_ = pw.Close()

	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the cancelled call kept the server busy (the CLI was not stopped)")
	}
	if took := time.Since(begin); took > 20*time.Second {
		t.Errorf("cancellation took %v", took)
	}
	byID := checkJSONRPCLines(t, "cancel", out.String())
	if _, answered := byID["11"]; answered {
		t.Errorf("a cancelled call got a response: %v", byID["11"])
	}
	if byID["13"] == nil {
		t.Errorf("the request after the cancellation was not answered: %q", out.String())
	}
}

func TestCancelledNotificationOverHandleReturnsIsError(t *testing.T) {
	dir := isolate(t)
	started := fakeProbeCLI(t, dir)
	s := &Server{out: io.Discard}

	got := make(chan *mcpResponse, 1)
	go func() { got <- s.handle(callLine(21, "lint", map[string]string{"paths": dir})) }()
	waitForFile(t, started)
	if resp := s.handle(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":21}}`); resp != nil {
		t.Fatalf("a notification got a response: %v", resp)
	}
	select {
	case resp := <-got:
		res, _ := resp.Result.(map[string]any)
		if resp.Error != nil || res["isError"] != true {
			t.Fatalf("response = %+v, want an isError result", resp)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the call was not cancelled")
	}
}

func TestCallsRunConcurrentlyAndAnswerOnce(t *testing.T) {
	dir := isolate(t)
	var lines []string
	for i := 1; i <= 20; i++ {
		lines = append(lines, callLine(i, "read_test", map[string]string{"path": filepath.Join(dir, fmt.Sprintf("n%d.probe", i))}))
	}
	byID := checkJSONRPCLines(t, "burst", serve(t, lines...))
	if len(byID) != 20 {
		t.Fatalf("got %d distinct responses, want 20", len(byID))
	}
}
