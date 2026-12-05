package cli

import (
	"os"
	"strings"
	"testing"
)

// FP-280: `probe test` has --visual-require-baseline and sets visual.require_baseline from it, for the serial run and for the parallel
// orchestrator (the wiring is in runTests, which needs a device, so this reads it; the behaviour is tested in internal/visual and internal/runner).
func TestVisualRequireBaselineFlagIsWired(t *testing.T) {
	f := testCmd.Flags().Lookup("visual-require-baseline")
	if f == nil {
		t.Fatal("probe test has no --visual-require-baseline")
	}
	if f.DefValue != "false" {
		t.Errorf("default = %s, want false (a missing baseline is created unless asked otherwise)", f.DefValue)
	}
	src, _ := os.ReadFile("test.go")
	for _, want := range []string{
		`cmd.Flags().GetBool("visual-require-baseline")`,
		"cfg.Visual.RequireBaseline = true",
		"vc.RequireBaseline = cfg.Visual.RequireBaseline",
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("test.go lacks %q", want)
		}
	}
	orch, _ := os.ReadFile("../runner/orchestrator.go")
	if !strings.Contains(string(orch), "vc.RequireBaseline = po.cfg.Visual.RequireBaseline") {
		t.Error("the parallel orchestrator does not pass visual.require_baseline on")
	}
}
