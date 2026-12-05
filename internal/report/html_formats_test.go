package report_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// onePixelPNG is a valid 1x1 PNG.
var onePixelPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")

func fixedNow() time.Time { return time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC) }

// runFixture is a small run: a passing test with a screenshot step, and a failed test with nested steps, a failing step and
// the failure screenshot. dir holds the screenshots.
func runFixture(t *testing.T, dir string) []runner.TestResult {
	t.Helper()
	pass := filepath.Join(dir, "shots", "home.png")
	fail := filepath.Join(dir, "shots", "fail.png")
	for _, p := range []string{pass, fail} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, onePixelPNG, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return []runner.TestResult{
		{
			TestName: "opens the home screen", File: "tests/home.probe", Passed: true, Row: -1, Duration: 1200 * time.Millisecond,
			Artifacts: []string{pass},
			Steps: []runner.StepRecord{
				{Line: 3, Description: `see "Welcome"`, Status: runner.StepPassed, Duration: 40 * time.Millisecond},
				{Line: 4, Description: `take screenshot "home"`, Status: runner.StepPassed, Duration: 310 * time.Millisecond, Artifacts: []string{"/sdcard/home.png"}},
			},
		},
		{
			TestName: "checkout fails", File: "tests/checkout.probe", Row: -1, Duration: 5 * time.Second,
			Error:     errors.New(`element "Pay" not found`),
			Artifacts: []string{fail},
			Steps: []runner.StepRecord{
				{Line: 3, Description: `run recipe "log in"`, Status: runner.StepPassed, Duration: 900 * time.Millisecond},
				{Line: 9, Depth: 1, Description: `tap "Sign in"`, Status: runner.StepPassed, Duration: 120 * time.Millisecond},
				{Line: 5, Description: `tap "Pay"`, Status: runner.StepFailed, Duration: 4 * time.Second, Error: `element "Pay" not found`, Artifacts: []string{"/sdcard/fail.png"}},
				{Line: 6, Description: `see "Thanks"`, Status: runner.StepInterrupted},
			},
			StepsDropped: 2,
		},
		{TestName: "legacy flow", File: "tests/legacy.probe", Skipped: true, Row: -1},
	}
}

func render(t *testing.T, dir string, h *report.HTMLReport, results []runner.TestResult) string {
	t.Helper()
	var buf bytes.Buffer
	h.Now = fixedNow
	if err := h.Render(&buf, results, nil); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestHTMLReport_DetailedGolden(t *testing.T) {
	dir := t.TempDir()
	h := &report.HTMLReport{
		ProjectName: "Golden", Dir: dir, Detailed: true, Embed: true,
		Metadata:   &runner.RunMetadata{DeviceName: "Pixel 8", DeviceID: "emulator-5554", Platform: "android", OSVersion: "Android 14", AppID: "com.example.app", AppVersion: "1.2.3"},
		Properties: map[string]string{"build": "42"},
	}
	got := render(t, dir, h, runFixture(t, dir))
	checkGolden(t, "report_detailed.golden.html", got)
}

func TestHTMLReport_SummaryGolden(t *testing.T) {
	dir := t.TempDir()
	h := &report.HTMLReport{ProjectName: "Golden", Dir: dir, Embed: true}
	got := render(t, dir, h, runFixture(t, dir))
	checkGolden(t, "report_summary.golden.html", got)
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run: go test ./internal/report -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the page the report writes; review the change and run: go test ./internal/report -update", name)
	}
}

func TestHTMLReport_SelfContained(t *testing.T) {
	dir := t.TempDir()
	results := runFixture(t, dir)

	t.Run("html embeds the failed test's images only", func(t *testing.T) {
		out := render(t, dir, &report.HTMLReport{ProjectName: "P", Dir: dir, Embed: true}, results)
		if n := strings.Count(out, "data:image/png;base64,"); n != 1 {
			t.Errorf("embedded images = %d, want 1 (the failed test's)", n)
		}
		if !strings.Contains(out, "shots/home.png") {
			t.Error("the passing test's image should stay a link")
		}
		if strings.Contains(out, "const DETAILED = true") || strings.Contains(out, `"steps":`) {
			t.Error("the plain page must not carry the step list")
		}
	})
	t.Run("html-detailed embeds every image and lists the steps", func(t *testing.T) {
		out := render(t, dir, &report.HTMLReport{ProjectName: "P", Dir: dir, Embed: true, Detailed: true}, results)
		// test images: home (1), fail (1); step images: home step -> home.png, fail step -> fail.png
		if n := strings.Count(out, "data:image/png;base64,"); n != 4 {
			t.Errorf("embedded images = %d, want 4", n)
		}
		for _, want := range []string{"const DETAILED = true", `"status":"failed"`, `"status":"interrupted"`, `"steps_dropped":2`} {
			if !strings.Contains(out, want) {
				t.Errorf("page lacks %s", want)
			}
		}
	})
	t.Run("no external resource", func(t *testing.T) {
		out := render(t, dir, &report.HTMLReport{ProjectName: "P", Dir: dir, Embed: true, Detailed: true}, results)
		if m := regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?https?://|@import|url\(\s*["']?https?://`).FindString(out); m != "" {
			t.Errorf("the page loads an outside resource: %q", m)
		}
	})
}

func TestHTMLReport_EmbedLimitsAndSafety(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	big := append(append([]byte{}, onePixelPNG...), make([]byte, report.MaxEmbedImageBytes)...) // a PNG header, then too much
	notImage := write("notes.png", []byte("<script>alert(1)</script> this is not an image"))
	svg := write("x.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	bigPath := write("big.png", big)
	link := filepath.Join(dir, "link.png")
	if err := os.Symlink(write("real.png", onePixelPNG), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	res := []runner.TestResult{{TestName: "t", File: "f", Row: -1, Error: errors.New("x"), Artifacts: []string{notImage, svg, bigPath, link, filepath.Join(dir, "missing.png")}}}
	out := render(t, dir, &report.HTMLReport{ProjectName: "P", Dir: dir, Embed: true}, res)
	if strings.Contains(out, "data:") {
		t.Errorf("nothing here may be embedded: a non-image, an svg, an oversize image, a symlink, a missing file")
	}
	for _, name := range []string{"notes.png", "x.svg", "big.png", "link.png", "missing.png"} {
		if !strings.Contains(out, name) {
			t.Errorf("%s should stay linked", name)
		}
	}
}

func TestHTMLReport_StepTextIsData(t *testing.T) {
	dir := t.TempDir()
	res := []runner.TestResult{{
		TestName: "t", File: "f", Row: -1, Error: errors.New("x"),
		Steps: []runner.StepRecord{{Description: `tap "</script><img src=x onerror=alert(1)>"`, Status: runner.StepFailed, Error: `</script><b>`}},
	}}
	out := render(t, dir, &report.HTMLReport{ProjectName: "P", Dir: dir, Detailed: true}, res)
	if strings.Contains(out, "</script><img") || strings.Contains(out, "</script><b>") {
		t.Error("step text must not be able to close the data script")
	}
	if !strings.Contains(out, "escHtml(s.description)") {
		t.Error("the step table must escape the description")
	}
}

func TestRenderRun_WritesToAStream(t *testing.T) {
	dir := t.TempDir()
	results := runFixture(t, dir)
	for _, detailed := range []bool{false, true} {
		var buf bytes.Buffer
		err := report.RenderRun("Run")(&buf, runner.HTMLInput{Results: results, OutputDir: dir, Detailed: detailed, Properties: map[string]string{"k": "v"}})
		if err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		if !strings.HasPrefix(out, "<!DOCTYPE html>") || !strings.Contains(out, "data:image/png;base64,") || !strings.Contains(out, "checkout fails") {
			t.Errorf("detailed=%v: not a self-contained page (%d bytes)", detailed, len(out))
		}
		if got := strings.Contains(out, "const DETAILED = true"); got != detailed {
			t.Errorf("detailed=%v but page says %v", detailed, got)
		}
	}
}
