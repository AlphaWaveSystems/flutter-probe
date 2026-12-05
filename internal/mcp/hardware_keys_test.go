//go:build !windows

package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// write_test's description names the hardware keys (FP-256), and the handler takes a script that uses them: it parses it with
// the strict parser and writes the file, while a key it does not know is not a step and a half-written one is refused.
func TestWriteTestShowsAndAcceptsHardwareKeys(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		flat := strings.Join(strings.Fields(tool.Description), " ")
		for _, want := range []string{"press lock", "press power", "press volume up", "press volume down", "Android", "iOS simulator takes press lock"} {
			if !strings.Contains(flat, want) {
				t.Errorf("write_test description does not mention %q", want)
			}
		}
	}
	s := &Server{}
	path := filepath.Join(t.TempDir(), "keys.probe")
	content := "test \"hardware keys\"\n  press volume up\n  press volume down\n  press lock\n  press power\n  press home\n  open the app\n"
	text, isErr, rpcErr := call(t, s, "write_test", map[string]string{"path": path, "content": content})
	if rpcErr != nil || isErr {
		t.Fatalf("isErr = %v, rpcErr = %v, text = %s", isErr, rpcErr, text)
	}
	prog, err := parser.ParseFile(content)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, st := range prog.Tests[0].Body {
		if a, ok := st.(parser.ActionStep); ok && a.Verb == parser.VerbPressDeviceKey {
			keys = append(keys, a.Name)
		}
	}
	if strings.Join(keys, ",") != "volume up,volume down,lock,power" {
		t.Errorf("keys = %v", keys)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != content {
		t.Errorf("file not written as given: %v", err)
	}
}
