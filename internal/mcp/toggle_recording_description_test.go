package mcp

import (
	"strings"
	"testing"
)

// write_test's description is what an agent reads to write ProbeScript. It must name the toggle and recording steps, so an agent does not
// fall back on a `set` step that needs the state in advance, or on a recipe call that fails as unknown (FP-240).
func TestWriteTestDescriptionNamesToggleAndRecordingSteps(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"toggle airplane mode", "toggle appearance", `start recording "name"`, "stop recording"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q: an agent would not learn the step", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// The cheat sheet the agent reads next carries the same steps, as examples the strict parser accepts (TestCheatSheetExamplesParse).
func TestCheatSheetHasToggleAndRecordingSteps(t *testing.T) {
	for _, want := range []string{"toggle appearance", "toggle airplane mode", `start recording "dark-offline"`, "stop recording"} {
		if !strings.Contains(cheatSheetMD, want) {
			t.Errorf("cheat sheet does not contain %q", want)
		}
	}
}
