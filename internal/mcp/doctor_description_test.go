package mcp

import (
	"strings"
	"testing"
)

// The doctor tool's description is what an agent reads to decide to call it: it must say it also checks the annotation
// setup (FP-230).
func TestDoctorDescriptionMentionsTheAnnotationChecks(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "doctor" {
			continue
		}
		for _, want := range []string{"flutter_probe_annotation", "flutter_probe_gen", "build_runner", "tests/generated"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("doctor description does not contain %q: an agent would not know it checks annotation projects", want)
			}
		}
		return
	}
	t.Fatal("doctor is not in tools")
}
