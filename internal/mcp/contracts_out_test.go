//go:build !windows

package mcp

import (
	"strings"
	"testing"
)

// run_tests and start_tests tell an agent about --contracts-out, and the flag reaches probe test as given.
func TestRunTestsDescribesContractsOut(t *testing.T) {
	for _, name := range []string{"run_tests", "start_tests"} {
		found := false
		for _, tool := range tools {
			if tool.Name != name {
				continue
			}
			found = true
			// start_tests points at run_tests for its flags, so the flag is described once, on run_tests.
			if name == "run_tests" {
				for _, want := range []string{"--contracts-out DIR", "Pact v3", "redacted", "non-mocked"} {
					if !strings.Contains(tool.Description, want) {
						t.Errorf("run_tests description lacks %q", want)
					}
				}
			} else if !strings.Contains(tool.Description, "see its description for the flags") {
				t.Errorf("start_tests must point to run_tests for the flags")
			}
		}
		if !found {
			t.Errorf("no %s tool", name)
		}
	}
}

func TestRunTestsPassesContractsOutThrough(t *testing.T) {
	useFakeProbe(t)
	s := &Server{}
	text, isErr, rpcErr := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "flags": "--contracts-out reports/pacts"})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	if !strings.Contains(text, "--contracts-out reports/pacts") {
		t.Errorf("the flag did not reach probe test: %s", text)
	}
}
