package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/ai"
	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

func analyzeCmd(args ...string) *cobra.Command {
	c := &cobra.Command{Use: "test"}
	registerAnalyzeFlags(c)
	_ = c.ParseFlags(args)
	return c
}

func TestAnalyzeFlagsAreOffByDefault(t *testing.T) {
	a, s, err := analyzeRequested(analyzeCmd())
	if a || s || err != nil {
		t.Fatalf("analyze=%v steps=%v err=%v", a, s, err)
	}
}

func TestAnalyzeCompanionFlagsNeedAnalyze(t *testing.T) {
	for _, args := range [][]string{{"--analyze-steps"}, {"--analyze-report", "x.html"}} {
		if _, _, err := analyzeRequested(analyzeCmd(args...)); err == nil {
			t.Errorf("%v without --analyze must be an error, not a silent no-op", args)
		}
	}
	a, s, err := analyzeRequested(analyzeCmd("--analyze", "--analyze-steps"))
	if !a || !s || err != nil {
		t.Fatalf("analyze=%v steps=%v err=%v", a, s, err)
	}
}

func TestTestCommandHasAnalyzeFlags(t *testing.T) {
	for _, name := range []string{"analyze", "analyze-steps", "analyze-report"} {
		if testCmd.Flags().Lookup(name) == nil {
			t.Errorf("probe test has no --%s", name)
		}
	}
}

func TestValidateAnalyzeConfig(t *testing.T) {
	no := false
	tests := []struct {
		name    string
		ai      config.AIConfig
		wantErr string
	}{
		{"no ai block", config.AIConfig{}, "needs an ai: provider"},
		{"cloud provider without key", config.AIConfig{Provider: "openai"}, "needs an ai: provider"},
		{"local without endpoint", config.AIConfig{Provider: "local", Model: "m"}, "ai.endpoint"},
		{"text-only model", config.AIConfig{Provider: "local", Endpoint: "http://127.0.0.1:1234/v1", Model: "m", Vision: &no}, "see images"},
		{"local vision model", config.AIConfig{Provider: "local", Endpoint: "http://127.0.0.1:1234/v1", Model: "m"}, ""},
		{"byok key", config.AIConfig{Provider: "anthropic", APIKey: "k"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAnalyzeConfig(&config.Config{AI: tc.ai})
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestAnalysisReportPath(t *testing.T) {
	cfg := &config.Config{Reports: "out"}
	if got := analysisReportPath(analyzeCmd("--analyze"), cfg); got != filepath.Join("out", "analysis.html") {
		t.Errorf("default path = %q", got)
	}
	if got := analysisReportPath(analyzeCmd("--analyze", "--analyze-report", "x/y.html"), cfg); got != "x/y.html" {
		t.Errorf("explicit path = %q", got)
	}
}

func TestWriteAnalysisReport(t *testing.T) {
	cfg := &config.Config{}
	dir := t.TempDir()

	// nothing reviewed: a note, no file
	var out bytes.Buffer
	writeAnalysisReport(&out, cfg, []runner.TestResult{{TestName: "t", Passed: true}}, filepath.Join(dir, "none.html"))
	if !strings.Contains(out.String(), "no passing test was reviewed") {
		t.Errorf("output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "none.html")); err == nil {
		t.Error("a report was written with nothing reviewed")
	}

	// findings: a summary line and the file
	out.Reset()
	path := filepath.Join(dir, "r", "analysis.html")
	results := []runner.TestResult{{TestName: "welcome", Passed: true, Analysis: []runner.ScreenAnalysis{
		{Label: "final screen", Findings: []ai.Finding{{Category: ai.CategorySpelling, Text: `"Welcom" is misspelled`}}},
	}}}
	writeAnalysisReport(&out, cfg, results, path)
	if !strings.Contains(out.String(), "1 finding(s)") || !strings.Contains(out.String(), path) {
		t.Errorf("output = %q", out.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "Welcom") {
		t.Fatalf("report not written: %v", err)
	}

	// clean
	out.Reset()
	writeAnalysisReport(&out, cfg, []runner.TestResult{{TestName: "ok", Passed: true, Analysis: []runner.ScreenAnalysis{{Label: "final screen"}}}}, filepath.Join(dir, "c.html"))
	if !strings.Contains(out.String(), "no spelling, layout or UI problem found") {
		t.Errorf("output = %q", out.String())
	}

	// unwritable path: a note, never a panic or an error
	out.Reset()
	blocker := filepath.Join(dir, "file")
	_ = os.WriteFile(blocker, []byte("x"), 0o644)
	writeAnalysisReport(&out, cfg, results, filepath.Join(blocker, "sub", "a.html"))
	if !strings.Contains(out.String(), "AI review skipped") {
		t.Errorf("output = %q", out.String())
	}
}
