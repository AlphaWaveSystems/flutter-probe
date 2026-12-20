//go:build !windows

package mcp

import (
	"reflect"
	"strings"
	"testing"
)

// web_dir and chrome_path reach `probe test` as --web-dir and --chrome, each as its own argument (a folder with spaces stays one).
func TestBuildTestArgsPassesTheWebRunOptions(t *testing.T) {
	args, err := buildTestArgs(map[string]string{"paths": "tests/web", "web_dir": "build/my web", "chrome_path": "/opt/Google Chrome/chrome", "window_size": "1024x600"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"test", "tests/web", "--web-dir", "build/my web", "--chrome", "/opt/Google Chrome/chrome", "--window-size", "1024x600"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("args = %q, want %q", args, want)
	}
	// without them a phone run is unchanged
	plain, err := buildTestArgs(map[string]string{"paths": "tests/"})
	if err != nil || strings.Contains(strings.Join(plain, " "), "--web-dir") || strings.Contains(strings.Join(plain, " "), "--chrome") || strings.Contains(strings.Join(plain, " "), "--window-size") {
		t.Errorf("a plain run got web flags: %q (%v)", plain, err)
	}
	// a consent flag smuggled through either is refused like everywhere else
	for _, k := range []string{"web_dir", "chrome_path", "window_size"} {
		if _, err := buildTestArgs(map[string]string{k: "--yes"}); err == nil {
			t.Errorf("--yes through %s was accepted", k)
		}
	}
}

func TestWebRunOptionsAreInBothToolSchemasAndDescriptions(t *testing.T) {
	for _, k := range []string{"web_dir", "chrome_path", "window_size"} {
		if _, ok := testRunProps[k]; !ok {
			t.Errorf("%s is not in the schema of run_tests and start_tests", k)
		}
	}
	for _, tool := range tools {
		switch tool.Name {
		case "run_tests":
			for _, want := range []string{"--web-dir", "--chrome", "PROBE_CHROME", "browser", "--window-size", "1280x800"} {
				if !strings.Contains(tool.Description, want) {
					t.Errorf("run_tests does not describe %q", want)
				}
			}
		case "doctor":
			if !strings.Contains(tool.Description, "Chrome") {
				t.Error("doctor's description does not mention the web checks")
			}
		}
	}
}

// The tool handlers run the CLI with the flags: checked through a fake probe that prints its arguments.
func TestRunTestsHandlerPassesTheWebRunOptions(t *testing.T) {
	useStructuredFakeProbe(t, "")
	s := &Server{}
	text, isErr, rpcErr := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "web_dir": "build/web", "chrome_path": "/x/chrome"})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	if !strings.Contains(text, "--web-dir build/web") || !strings.Contains(text, "--chrome /x/chrome") {
		t.Errorf("the CLI did not get the flags: %s", text)
	}
}
