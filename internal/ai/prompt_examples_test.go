package ai

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// The data-driven example in the system prompt is what the model copies. It must parse, with the examples
// block after the test body (column 0), the rows as data and not as steps.
func TestPromptDataDrivenExampleParses(t *testing.T) {
	const marker = "Data-driven tests:\n"
	i := strings.Index(probeScriptSystemPrompt, marker)
	if i < 0 {
		t.Fatal("system prompt lost its data-driven section")
	}
	section := probeScriptSystemPrompt[i+len(marker):]
	if j := strings.Index(section, "\n\n  ("); j >= 0 {
		section = section[:j]
	} else {
		t.Fatal("data-driven section has no closing note")
	}
	var src strings.Builder
	for _, l := range strings.Split(section, "\n") {
		src.WriteString(strings.TrimPrefix(l, "  ") + "\n")
	}
	if !strings.Contains(src.String(), "\nwith examples:\n") {
		t.Fatalf("the examples block must start at column 0:\n%s", src.String())
	}
	prog, err := parser.ParseFile(src.String())
	if err != nil {
		t.Fatalf("prompt example does not parse: %v\n%s", err, src.String())
	}
	if len(prog.Tests) != 1 {
		t.Fatalf("want 1 test, got %d", len(prog.Tests))
	}
	tc := prog.Tests[0]
	if len(tc.Body) != 1 {
		t.Errorf("example rows must not be read as steps: body has %d steps", len(tc.Body))
	}
	if tc.Examples == nil || len(tc.Examples.Headers) != 1 || len(tc.Examples.Rows) != 2 {
		t.Fatalf("examples not attached to the test: %+v", tc.Examples)
	}
}
