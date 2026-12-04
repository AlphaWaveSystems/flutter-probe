package mcp

import (
	"strings"
	"testing"
)

// write_test's description is what an agent reads to write ProbeScript. It must name the selected state check and the appearance assertion, and the
// capability both need, so an agent does not fall back on asserting a tab by its text alone.
func TestWriteTestDescriptionNamesSelectedAndAppearance(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{`see "Home" is selected`, "see appearance dark", "see_selected"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q: an agent would not learn the step", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}
