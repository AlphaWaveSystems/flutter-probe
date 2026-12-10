package device

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The agent runs the same lookup function on an iOS WebView that the CLI runs on an Android one (probe_agent/lib/src/webview_js.dart, FP-328), so that a
// selector means the same thing on both. The Dart copy must be the Go function, byte for byte; this test fails when one of them is edited alone.
func TestTheAgentsFindTemplateIsTheCLIsFindFunction(t *testing.T) {
	src, err := os.ReadFile("../../probe_agent/lib/src/webview_js.dart")
	if err != nil {
		t.Fatalf("read the agent's WebView module: %v", err)
	}
	m := regexp.MustCompile(`(?s)const String webViewFindTemplate = r'''(.*?)''';`).FindSubmatch(src)
	if m == nil {
		t.Fatal("webViewFindTemplate is not a raw triple-quoted string in webview_js.dart any more; the test cannot read it")
	}
	if strings.Contains(findFunction, "'''") {
		t.Fatal("the Go function holds three single quotes, which end the Dart raw string")
	}
	dart := string(m[1])
	if dart == findFunction {
		return
	}
	// say where they first differ
	i := 0
	for i < len(dart) && i < len(findFunction) && dart[i] == findFunction[i] {
		i++
	}
	from := max(0, i-30)
	t.Errorf("the agent's find template differs from findFunction at byte %d (Dart length %d, Go length %d): Go has %q, Dart has %q",
		i, len(dart), len(findFunction), findFunction[from:min(len(findFunction), i+30)], dart[from:min(len(dart), i+30)])
}
