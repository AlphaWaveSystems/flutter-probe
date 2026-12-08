package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// FP-281: the tools that talk to the agent take a port, which becomes --agent-port of the probe test they run.

func TestMergePortArg(t *testing.T) {
	tests := []struct {
		name, flags, port string
		want              string
		wantErr           string
	}{
		{"no port, no flags", "", "", "", ""},
		{"no port keeps the flags", "--timeout 10s", "", "--timeout 10s", ""},
		{"a port with no flags", "", "48700", "--agent-port 48700", ""},
		{"a port after other flags", "--timeout 10s", "48700", "--timeout 10s --agent-port 48700", ""},
		{"spaces around the port", "", " 48700 ", "--agent-port 48700", ""},
		{"the lowest port", "", "1", "--agent-port 1", ""},
		{"the highest port", "", "65535", "--agent-port 65535", ""},
		{"zero", "", "0", "", "whole number from 1 to 65535"},
		{"negative", "", "-5", "", "whole number from 1 to 65535"},
		{"too large", "", "65536", "", "whole number from 1 to 65535"},
		{"text", "", "abc", "", "whole number from 1 to 65535"},
		{"a flag smuggled in the port", "", "48700 --yes", "", "whole number from 1 to 65535"},
		{"a leading zero", "", "048700", "", "whole number from 1 to 65535"},
		{"flags already name the port", "--agent-port 48750", "48700", "", "use one"},
		{"flags already name the port with =", "--agent-port=48750", "48700", "", "use one"},
		{"flags already name --port", "--port 48750", "48700", "", "use one"},
		{"the flags port alone is left to the CLI", "--agent-port 48750", "", "--agent-port 48750", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mergePortArg(tc.flags, tc.port)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want an error with %q, got %q, %v", tc.wantErr, got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestPortArgErrorShortensAHugeValue(t *testing.T) {
	_, err := mergePortArg("", strings.Repeat("9", 5000))
	if err == nil || len(err.Error()) > 200 {
		t.Errorf("the error repeats the whole value: %v", err)
	}
}

func portCallTool(s *Server, name string, args map[string]string) *mcpResponse {
	a, _ := json.Marshal(args)
	p, _ := json.Marshal(map[string]any{"name": name, "arguments": json.RawMessage(a)})
	return s.callTool(mcpRequest{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: p})
}

func portRespJSON(r *mcpResponse) string {
	b, _ := json.Marshal(r)
	return string(b)
}

// standInProbe puts a stand-in `probe` first on PATH that records its arguments, and returns a function that reads (and clears) them.
func standInProbe(t *testing.T) func() string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in probe is a shell script")
	}
	dir := t.TempDir()
	record := filepath.Join(dir, "args.txt")
	if err := os.WriteFile(filepath.Join(dir, "probe"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+record+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() string {
		b, _ := os.ReadFile(record)
		_ = os.Remove(record)
		return strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", " ")
	}
}

// get_widget_tree passes the port, with the device, to the probe test it runs; take_screenshot does the same through its inline run.
func TestDeviceToolsPassThePort(t *testing.T) {
	isolate(t)
	args := standInProbe(t)
	s := &Server{}
	portCallTool(s, "get_widget_tree", map[string]string{"device": "UDID-1", "port": "48687"})
	if got := args(); !strings.Contains(got, "--agent-port 48687") || !strings.Contains(got, "--device UDID-1") {
		t.Errorf("get_widget_tree: %q", got)
	}
	portCallTool(s, "get_widget_tree", map[string]string{"device": "UDID-3"})
	if got := args(); strings.Contains(got, "--agent-port") || !strings.Contains(got, "--device UDID-3") {
		t.Errorf("get_widget_tree without a port: %q", got)
	}

	var gotFlags, gotDevice string
	s.inlineRunner = func(script, flags, deviceID string) (string, error) {
		gotFlags, gotDevice = flags, deviceID
		return "ok", nil
	}
	portCallTool(s, "take_screenshot", map[string]string{"device": "UDID-2", "port": "48688"})
	if gotFlags != "--agent-port 48688 --redact-screenshots" || gotDevice != "UDID-2" {
		t.Errorf("take_screenshot: flags %q device %q", gotFlags, gotDevice)
	}
}

// A bad port is refused before anything runs, and a flags argument is not a way around the consent rule of the tools that have none.
func TestDeviceToolsRefuseABadPortAndIgnoreFlags(t *testing.T) {
	isolate(t)
	args := standInProbe(t)
	s := &Server{}
	for _, port := range []string{"0", "70000", "x", "48687 -y"} {
		resp := portCallTool(s, "get_widget_tree", map[string]string{"port": port})
		if !strings.Contains(portRespJSON(resp), "whole number from 1 to 65535") {
			t.Errorf("port %q: %s", port, portRespJSON(resp))
		}
		if got := args(); got != "" {
			t.Errorf("a bad port %q still ran probe: %q", port, got)
		}
	}
	portCallTool(s, "get_widget_tree", map[string]string{"flags": "--yes", "port": "48687"})
	if got := args(); strings.Contains(got, "--yes") {
		t.Errorf("get_widget_tree took a flags argument it does not declare: %q", got)
	}
}

// run_script and run_tests hand the port to the real CLI command line (a stand-in probe records its arguments).
func TestRunToolsPassThePortToTheCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in probe is a shell script")
	}
	isolate(t)
	args := standInProbe(t)
	s := &Server{}

	portCallTool(s, "run_script", map[string]string{"script": "test \"x\"\n  see \"a\"\n", "device": "emu-1", "port": "48690"})
	if got := args(); !strings.Contains(got, "--agent-port 48690") || !strings.Contains(got, "--device emu-1") {
		t.Errorf("run_script: %q", got)
	}

	portCallTool(s, "run_script", map[string]string{"script": "test \"x\"\n  see \"a\"\n", "format": "json", "port": "48691"})
	if got := args(); !strings.Contains(got, "--agent-port 48691") {
		t.Errorf("run_script json: %q", got)
	}

	portCallTool(s, "run_tests", map[string]string{"paths": "tests", "device": "emu-2", "port": "48692", "flags": "--timeout 5s"})
	if got := args(); !strings.Contains(got, "--agent-port 48692") || !strings.Contains(got, "--timeout 5s") {
		t.Errorf("run_tests: %q", got)
	}

	// Without a port nothing is added: the CLI chooses.
	portCallTool(s, "run_tests", map[string]string{"paths": "tests", "device": "emu-2"})
	if got := args(); strings.Contains(got, "--agent-port") {
		t.Errorf("run_tests without a port: %q", got)
	}

	// Both the port argument and a port in flags: refused, nothing runs.
	resp := portCallTool(s, "run_script", map[string]string{"script": "test \"x\"\n  see \"a\"\n", "flags": "--agent-port 1234", "port": "48693"})
	if !strings.Contains(portRespJSON(resp), "use one") {
		t.Errorf("both: %s", portRespJSON(resp))
	}
	if got := args(); got != "" {
		t.Errorf("both ran: %q", got)
	}
}

// Every tool that takes a port declares it in its schema, with the same description.
func TestPortToolsDeclareThePort(t *testing.T) {
	for name := range portTools {
		var found bool
		for _, tool := range tools {
			if tool.Name != name {
				continue
			}
			found = true
			p, ok := tool.InputSchema.Properties["port"]
			if !ok {
				t.Errorf("%s has no port property", name)
			} else if p.Description != portPropDescription {
				t.Errorf("%s: port description differs", name)
			}
		}
		if !found {
			t.Errorf("%s is not a tool", name)
		}
	}
}
