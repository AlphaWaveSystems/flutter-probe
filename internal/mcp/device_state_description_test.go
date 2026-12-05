package mcp

import (
	"strings"
	"testing"
)

// write_test's description is what an agent reads to write ProbeScript. FP-255: it must name the font scale step and the Maestro spellings of
// the appearance and orientation steps, so an agent does not write them as recipe calls that fail as unknown steps.
func TestWriteTestDescriptionNamesFontScaleAndMaestroSpellings(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"set font scale 1.3", "set font scale accessibility-large", "set dark mode on|off", "see dark mode", "set orientation landscape"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q: an agent would not learn the step", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// The cheat sheet carries the same steps as examples the strict parser accepts (TestCheatSheetExamplesParse).
func TestCheatSheetHasFontScaleAndMaestroSpellings(t *testing.T) {
	for _, want := range []string{"set font scale 1.3", "set font scale accessibility-large", "set dark mode on", "see light mode", "set orientation landscape"} {
		if !strings.Contains(cheatSheetMD, want) {
			t.Errorf("cheat sheet does not contain %q", want)
		}
	}
}
