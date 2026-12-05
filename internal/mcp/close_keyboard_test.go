//go:build !windows

package mcp

import (
	"os"
	"strings"
	"testing"
)

// FP-277: run_tests and mcp.md describe --close-keyboard-before-action (and what happens without it), and the flag reaches probe test through the
// handler as given. The live run of the setting on a device is in docs/compat/MATRIX.md ("Keyboard cover").
func TestRunTestsDescribesCloseKeyboard(t *testing.T) {
	found := false
	for _, tool := range tools {
		if tool.Name != "run_tests" {
			continue
		}
		found = true
		for _, want := range []string{"--close-keyboard-before-action", "is under the on-screen keyboard", "close keyboard"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("run_tests description lacks %q", want)
			}
		}
	}
	if !found {
		t.Fatal("no run_tests tool")
	}
	raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--close-keyboard-before-action", "is under the on-screen keyboard"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("mcp.md lacks %q", want)
		}
	}
}

func TestRunTestsPassesCloseKeyboardThrough(t *testing.T) {
	useFakeProbe(t)
	s := &Server{}
	text, isErr, rpcErr := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "flags": "--close-keyboard-before-action"})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	if !strings.Contains(text, "--close-keyboard-before-action") {
		t.Errorf("the flag did not reach probe test: %s", text)
	}
	text, isErr, rpcErr = call(t, s, "run_tests", map[string]string{"paths": "a.probe"})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	if strings.Contains(text, "close-keyboard") {
		t.Errorf("a run that did not ask for it carries the flag: %s", text)
	}
}
