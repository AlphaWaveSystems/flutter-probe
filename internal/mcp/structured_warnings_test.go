package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// FP-280: the structured result of run_tests carries the CLI's warnings (they are on its standard error, which the JSON mode keeps apart),
// so a tests.execution_order name that matches no file is not lost.
func TestStatusWarnings(t *testing.T) {
	const warn = "  \x1b[33m⚠\x1b[0m  "
	tests := []struct {
		name   string
		stderr string
		want   []string
	}{
		{"empty", "", nil},
		{"one warning without colour codes", warn + "tests.execution_order: no test file matches \"ghost\"\n", []string{"tests.execution_order: no test file matches \"ghost\""}},
		{"plain text without the colour codes", "⚠  careful\n", []string{"careful"}},
		{"other status lines are not warnings", "  Running 1 test file(s)...\n" + warn + "w1\n  \x1b[32m✓\x1b[0m  done\n", []string{"w1"}},
		{"the same warning twice is listed once, in order", warn + "b\n" + warn + "a\n" + warn + "b\n", []string{"b", "a"}},
		{"a bare warning sign is skipped", warn + "\n", nil},
		{"windows line endings", warn + "w\r\n", []string{"w"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusWarnings(tc.stderr); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// run_tests with format json returns the warning of a run that otherwise passed, and no "warnings" key when there is none.
func TestRunTestsStructuredReturnsWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in for the CLI")
	}
	run := func(t *testing.T, stderrLine string) map[string]any {
		dir := t.TempDir()
		bin := filepath.Join(dir, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		report := filepath.Join(dir, "report.json")
		if err := os.WriteFile(report, []byte(reportPass), 0o644); err != nil {
			t.Fatal(err)
		}
		script := "#!/bin/sh\nPATH=/bin:/usr/bin\n"
		if stderrLine != "" {
			script += "printf '  \\033[33m\\342\\232\\240\\033[0m  %s\\n' '" + stderrLine + "' >&2\n"
		}
		script += "cat '" + report + "'\n"
		if err := os.WriteFile(filepath.Join(bin, "probe"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		resp := (&Server{}).runTests(1, map[string]string{"format": "json", "paths": "tests"})
		content := resp.Result.(map[string]any)["content"].([]map[string]any)
		var res map[string]any
		if err := json.Unmarshal([]byte(content[0]["text"].(string)), &res); err != nil {
			t.Fatalf("not JSON: %v\n%v", err, content[0]["text"])
		}
		return res
	}
	t.Run("a warning on stderr", func(t *testing.T) {
		res := run(t, `tests.execution_order: no test file matches "ghost"`)
		if res["success"] != true {
			t.Fatalf("the run passed, success = %v", res["success"])
		}
		w, _ := res["warnings"].([]any)
		if len(w) != 1 || w[0] != `tests.execution_order: no test file matches "ghost"` {
			t.Errorf("warnings = %v", res["warnings"])
		}
	})
	t.Run("no warning, no key", func(t *testing.T) {
		if res := run(t, ""); res["warnings"] != nil {
			t.Errorf("warnings = %v, want none", res["warnings"])
		}
	})
}

// FP-280: the tool descriptions an agent reads name the opt-in way to fail on a missing screenshot baseline and the warnings of a
// structured result; the flag reaches `probe test` as given.
func TestDescriptionsNameRequireBaselineAndWarnings(t *testing.T) {
	want := map[string][]string{
		"write_test": {"--visual-require-baseline", "visual.require_baseline", "PASSES with a warning"},
		"run_tests":  {"warnings (", "tests.execution_order name that matches no file"},
	}
	for name, subs := range want {
		found := false
		for _, tool := range tools {
			if tool.Name != name {
				continue
			}
			found = true
			for _, s := range subs {
				if !strings.Contains(tool.Description, s) {
					t.Errorf("%s description lacks %q", name, s)
				}
			}
		}
		if !found {
			t.Errorf("%s is not in tools", name)
		}
	}
	args, err := buildTestArgs(map[string]string{"paths": "tests", "flags": "--visual-require-baseline", "format": "json"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(args, []string{"test", "tests", "--visual-require-baseline", "--format", "json"}) {
		t.Errorf("args = %v", args)
	}
}
