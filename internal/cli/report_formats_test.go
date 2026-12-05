package cli

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func TestTestCmdReportFlags(t *testing.T) {
	f := testCmd.Flags().Lookup("format")
	if f == nil || !strings.Contains(f.Usage, "html-detailed") {
		t.Errorf("--format usage must name html-detailed: %+v", f)
	}
	if testCmd.Flags().Lookup("test-suite-name") == nil {
		t.Error("probe test has no --test-suite-name")
	}
}

// `probe test --format html-detailed -o FILE`: the reporter newTestReporter builds writes one self-contained page with the steps.
func TestNewTestReporter_WritesHTML(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "fail.png")
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	if err := os.WriteFile(shot, png, 0o644); err != nil {
		t.Fatal(err)
	}
	results := []runner.TestResult{{
		TestName: "checkout", File: "t/c.probe", Row: -1, Error: errors.New("boom"), Duration: time.Second, Artifacts: []string{shot},
		Steps: []runner.StepRecord{{Line: 2, Description: `tap "Pay"`, Status: runner.StepFailed, Error: "boom", Artifacts: []string{"/sdcard/fail.png"}}},
	}}
	for _, format := range []string{"html", "html-detailed"} {
		out := filepath.Join(dir, format+".html")
		rep, err := newTestReporter(testCmd, nil, format, out, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := rep.Report(results); err != nil {
			t.Fatal(err)
		}
		page, _ := os.ReadFile(out)
		s := string(page)
		if !strings.Contains(s, "checkout") || !strings.Contains(s, "data:image/png;base64,") {
			t.Errorf("%s: not a self-contained page of the run", format)
		}
		if has := strings.Contains(s, `tap \"Pay\"`); has != (format == "html-detailed") {
			t.Errorf("%s: step list present = %v", format, has)
		}
	}
	if _, err := newTestReporter(testCmd, nil, "pdf", "", false); err == nil || !strings.Contains(err.Error(), "html-detailed") {
		t.Errorf("an unknown format must say what is valid: %v", err)
	}
}

// `probe report --format html-detailed` reads the steps of a JSON report written by `probe test --format json`.
func TestRunReport_DetailedFromJSON(t *testing.T) {
	dir := t.TempDir()
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	if err := os.MkdirAll(filepath.Join(dir, "shots"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shots", "fail.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "results.json")
	doc := `{"schema_version":1,"total_tests":1,"passed":0,"failed":1,"skipped":0,"results":[{"name":"checkout","file":"t/c.probe","passed":false,"skipped":false,"duration_ms":900,
"error":"nope","row":-1,"artifacts":["shots/fail.png"],"steps":[{"index":1,"line":2,"description":"tap \"Pay\"","status":"failed","duration_ms":850,"error":"nope","artifacts":["shots/fail.png"]}]}]}`
	if err := os.WriteFile(in, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(k, v string) {
		t.Helper()
		old := reportCmd.Flags().Lookup(k).Value.String()
		if err := reportCmd.Flags().Set(k, v); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = reportCmd.Flags().Set(k, old) })
	}
	out := filepath.Join(dir, "out", "r.html")
	set("input", in)
	set("output", out)
	set("format", "html-detailed")
	if err := runReport(reportCmd, nil); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(out)
	s := string(page)
	if !strings.Contains(s, "const DETAILED = true") || !strings.Contains(s, `"status":"failed"`) || strings.Count(s, "data:image/png;base64,") < 2 {
		t.Errorf("the detailed page lacks the steps or the embedded screenshots")
	}
	set("format", "pdf")
	if err := runReport(reportCmd, nil); err == nil {
		t.Error("an unknown format must be refused")
	}
}

func TestJUnitOptionsFromFlags_SuiteName(t *testing.T) {
	if err := testCmd.Flags().Set("test-suite-name", "Nightly"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testCmd.Flags().Set("test-suite-name", "") })
	if got := junitOptionsFromFlags(testCmd).SuiteName; got != "Nightly" {
		t.Errorf("SuiteName = %q", got)
	}
}
