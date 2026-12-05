//go:build !windows

package mcp

import (
	"reflect"
	"strings"
	"testing"
)

// test_output_dir reaches `probe test` as --test-output-dir, as its own argument (a folder with spaces stays one), and a --yes
// smuggled through it is refused like in every other parameter.
func TestBuildTestArgsPassesTestOutputDir(t *testing.T) {
	args, err := buildTestArgs(map[string]string{"paths": "tests/", "test_output_dir": "build/maestro results"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"test", "tests/", "--test-output-dir", "build/maestro results"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("args = %q, want %q", args, want)
	}
	if _, err := buildTestArgs(map[string]string{"test_output_dir": "-y"}); err == nil {
		t.Error("a consent flag smuggled through test_output_dir must be refused")
	}
	if _, ok := testRunProps["test_output_dir"]; !ok {
		t.Error("test_output_dir must be in the schema of run_tests and start_tests")
	}
}

// The tool handlers run the CLI with the flag: run_tests and start_tests, checked through a fake probe that prints its arguments.
func TestRunTestsHandlerPassesTestOutputDir(t *testing.T) {
	useStructuredFakeProbe(t, "")
	s := &Server{}
	text, isErr, rpcErr := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "test_output_dir": "ci/out"})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	if !strings.Contains(text, "--test-output-dir ci/out") {
		t.Errorf("the CLI did not get the flag: %s", text)
	}
	for _, tool := range tools {
		if tool.Name == "run_tests" || tool.Name == "start_tests" {
			if _, ok := tool.InputSchema.Properties["test_output_dir"]; !ok {
				t.Errorf("%s has no test_output_dir parameter", tool.Name)
			}
		}
	}
}
