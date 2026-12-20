package runner_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

var webMeta = runner.RunMetadata{DeviceName: "Chrome (headless)", Platform: "web", Browser: "Chrome/159.0.8154.110", ProbeVersion: "0.26.0", Provider: "local"}

func renderWith(t *testing.T, f runner.Format, meta runner.RunMetadata) string {
	t.Helper()
	var buf bytes.Buffer
	rep := runner.NewReporter(f, &buf, false)
	rep.SetMetadata(meta)
	if err := rep.Report([]runner.TestResult{{TestName: "t", File: "tests/a.probe", Passed: true, Row: -1}}); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// A web run records the exact browser build, in the JSON metadata and as a JUnit suite property.
func TestBrowserIsInTheJSONAndJUnitReports(t *testing.T) {
	var doc struct {
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(renderWith(t, runner.FormatJSON, webMeta)), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Metadata["browser"] != "Chrome/159.0.8154.110" || doc.Metadata["platform"] != "web" {
		t.Errorf("metadata = %v", doc.Metadata)
	}
	if got := renderWith(t, runner.FormatJUnit, webMeta); !strings.Contains(got, `name="browser" value="Chrome/159.0.8154.110"`) {
		t.Errorf("no browser property in the JUnit report:\n%s", got)
	}
}

// A phone run has no browser field: the report is the same as before.
func TestPhoneReportsHaveNoBrowserField(t *testing.T) {
	phone := runner.RunMetadata{DeviceName: "Pixel 7", Platform: "android", ProbeVersion: "0.26.0", Provider: "local"}
	if got := renderWith(t, runner.FormatJSON, phone); strings.Contains(got, `"browser"`) {
		t.Errorf("a phone JSON report has a browser field:\n%s", got)
	}
	if got := renderWith(t, runner.FormatJUnit, phone); strings.Contains(got, `"browser"`) {
		t.Errorf("a phone JUnit report has a browser property:\n%s", got)
	}
}
