package report_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/ai"
	"github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

func analysisFixture(t *testing.T) []runner.TestResult {
	t.Helper()
	dir := t.TempDir()
	shot := filepath.Join(dir, "welcome.png")
	if err := os.WriteFile(shot, onePixelPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	return []runner.TestResult{
		{TestName: "welcome <screen>", File: "tests/welcome.probe", Passed: true, Analysis: []runner.ScreenAnalysis{
			{Label: "final screen", Image: shot, Findings: []ai.Finding{
				{Category: ai.CategorySpelling, Text: `"Welcom" is misspelled <b>bold</b>`},
				{Category: ai.CategoryLayout, Text: "The button overlaps the footer."},
			}},
			{Label: "after step 2: tap Continue", Image: shot},
			{Label: "after step 3", Err: "ai: endpoint returned 503"},
		}},
		{TestName: "not reviewed", Passed: true},
		{TestName: "failed", Passed: false},
	}
}

func TestRenderAnalysis(t *testing.T) {
	results := analysisFixture(t)
	var buf bytes.Buffer
	if err := report.RenderAnalysis(&buf, results, report.AnalysisOptions{ProjectName: "Demo", Now: fixedNow}); err != nil {
		t.Fatal(err)
	}
	page := buf.String()

	for _, want := range []string{
		"AI review of passing tests", "Demo", "2026-12-04 09:30:00",
		"Spelling", "Layout", "&#34;Welcom&#34; is misspelled &lt;b&gt;bold&lt;/b&gt;", // the model's text is escaped
		"welcome &lt;screen&gt;", "tests/welcome.probe",
		"No spelling, layout or UI problem found.", // the clean screen
		"Not reviewed: ai: endpoint returned 503",
		"data:image/png;base64,", // the screenshot is inside the page
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(page, "<b>bold</b>") {
		t.Error("model text was not escaped")
	}
	if strings.Contains(page, "not reviewed</h2>") || strings.Contains(page, ">failed<") {
		t.Error("a test without a review is listed")
	}
	// Self-contained: no external resource.
	if m := regexp.MustCompile(`(src|href)="https?://`).FindString(page); m != "" {
		t.Errorf("page links an external resource: %s", m)
	}
}

func TestRenderAnalysisEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := report.RenderAnalysis(&buf, []runner.TestResult{{TestName: "t", Passed: true}}, report.AnalysisOptions{Now: fixedNow}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "No passing test was reviewed.") {
		t.Error("an empty review must say so")
	}
}

func TestCountAnalysis(t *testing.T) {
	got := report.CountAnalysis(analysisFixture(t))
	want := report.AnalysisCounts{Tests: 1, Screens: 2, Findings: 2, Errors: 1}
	if got != want {
		t.Errorf("CountAnalysis = %+v, want %+v", got, want)
	}
}

func TestWriteAnalysisCreatesPrivateFileInNewDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reports", "analysis.html")
	if err := report.WriteAnalysis(path, analysisFixture(t), report.AnalysisOptions{Now: fixedNow}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o077 != 0 && !isWindows() {
		t.Errorf("the report holds screenshots and is mode %v", fi.Mode().Perm())
	}
}

func isWindows() bool { return os.PathSeparator == '\\' }
