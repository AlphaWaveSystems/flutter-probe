//go:build !windows

package mcp

import (
	"strings"
	"testing"
)

// run_tests tells an agent about --analyze, and says it is opt in and advisory.
func TestRunTestsDescribesAnalyze(t *testing.T) {
	found := false
	for _, tool := range tools {
		if tool.Name != "run_tests" {
			continue
		}
		found = true
		for _, want := range []string{"--analyze ", "--analyze-steps", "--analyze-report FILE", "opt in", "ai.redact", "never changes results", "provider: local"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("run_tests description lacks %q", want)
			}
		}
	}
	if !found {
		t.Fatal("no run_tests tool")
	}
}

// The flags reach probe test as given, through the handler, and nothing is added when the agent does not ask for the review.
func TestRunTestsPassesAnalyzeThrough(t *testing.T) {
	useFakeProbe(t)
	s := &Server{}
	text, isErr, rpcErr := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "flags": "--analyze --analyze-steps --analyze-report reports/ai.html"})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	if !strings.Contains(text, "--analyze --analyze-steps --analyze-report reports/ai.html") {
		t.Errorf("the flags did not reach probe test: %s", text)
	}

	text, isErr, rpcErr = call(t, s, "run_tests", map[string]string{"paths": "a.probe"})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	if strings.Contains(text, "--analyze") {
		t.Errorf("a run that did not ask for the review carries --analyze: %s", text)
	}
}
