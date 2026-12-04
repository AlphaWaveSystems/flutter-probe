package mcp

import (
	"strings"
	"testing"
)

// write_test's description is what an agent reads to write ProbeScript: it must show the point forms (FP-169) and the capability they need.
func TestWriteTestDescriptionShowsPointForms(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"tap at 50%,50%", "double tap at", "long press at", `long press "Item" at 90%,50%`, "swipe from 50%,80% to 50%,20%", "point_input"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q: an agent would not learn the point form", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows how to read a widget's text into a variable (FP-170).
func TestWriteTestDescriptionShowsStoreText(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"store text of #total as amount", "read_text"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows the value assertions and fail (FP-171).
func TestWriteTestDescriptionShowsValueAssertions(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{`assert "<amount>" equals "42"`, "is not empty", `fail "message"`} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}
