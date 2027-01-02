//go:build !windows

package mcp

import (
	"strings"
	"testing"
)

// The lint tool takes `contract` and `strict`; "true" passes the flag to probe lint, anything else leaves the lint as it was.
func TestLintToolFlagArguments(t *testing.T) {
	useFakeProbe(t)
	s := &Server{}
	tests := []struct {
		name string
		args map[string]string
		want string
		not  string
	}{
		{"contract true", map[string]string{"paths": "tests/a.probe", "contract": "true"}, "args: lint tests/a.probe --contract", ""},
		{"contract not set", map[string]string{"paths": "tests/a.probe"}, "args: lint tests/a.probe", "--contract"},
		{"contract false", map[string]string{"paths": "tests/a.probe", "contract": "false"}, "args: lint tests/a.probe", "--contract"},
		{"strict true", map[string]string{"paths": "tests/a.probe", "strict": "true"}, "args: lint tests/a.probe --strict", "--contract"},
		{"strict false", map[string]string{"paths": "tests/a.probe", "strict": "false"}, "args: lint tests/a.probe", "--strict"},
		{"both", map[string]string{"paths": "tests/a.probe", "contract": "true", "strict": "true"}, "args: lint tests/a.probe --contract --strict", ""},
		{"contract with no paths", map[string]string{"contract": "true"}, "args: lint --contract", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, isErr, rpcErr := call(t, s, "lint", tc.args)
			if rpcErr != nil || isErr {
				t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
			}
			if !strings.Contains(text, tc.want) {
				t.Errorf("text %q lacks %q", text, tc.want)
			}
			if tc.not != "" && strings.Contains(text, tc.not) {
				t.Errorf("text %q must not contain %q", text, tc.not)
			}
		})
	}
}

// The schema and the description tell an agent about the contract check.
func TestLintToolDescribesTheContractCheck(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "lint" {
			continue
		}
		prop, ok := tool.InputSchema.Properties["contract"]
		if !ok {
			t.Fatal("the lint schema has no contract property")
		}
		if !strings.Contains(prop.Description, "contracts.openapi") {
			t.Errorf("contract description: %s", prop.Description)
		}
		for _, want := range []string{"contracts.openapi", "OpenAPI", "mock"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("lint description lacks %q", want)
			}
		}
		return
	}
	t.Fatal("no lint tool")
}
