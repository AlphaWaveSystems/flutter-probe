package mcp

import (
	"reflect"
	"strings"
	"testing"
)

// run_tests and run_script tell an agent how to pass environment values and defaults (FP-246).
func TestRunToolsDescribeEnvFlag(t *testing.T) {
	want := map[string][]string{
		"run_tests":  {"-e NAME=VALUE", "${NAME:-default}"},
		"run_script": {"-e USER=ana", "${NAME:-default}"},
	}
	found := map[string]bool{}
	for _, tool := range tools {
		needles, ok := want[tool.Name]
		if !ok {
			continue
		}
		found[tool.Name] = true
		text := tool.Description
		for _, p := range tool.InputSchema.Properties {
			text += "\n" + p.Description
		}
		for _, n := range needles {
			if !strings.Contains(text, n) {
				t.Errorf("%s does not mention %q", tool.Name, n)
			}
		}
	}
	for name := range want {
		if !found[name] {
			t.Errorf("%s is not in tools", name)
		}
	}
}

// -e NAME=VALUE in flags reaches the CLI as its own arguments, and is not mistaken for the refused --yes.
func TestBuildTestArgsPassesEnvFlags(t *testing.T) {
	args, err := buildTestArgs(map[string]string{"paths": "tests/", "flags": "-e USER=ana -e API=http://localhost:8080"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"test", "tests/", "-e", "USER=ana", "-e", "API=http://localhost:8080"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("args = %q, want %q", args, want)
	}
}
