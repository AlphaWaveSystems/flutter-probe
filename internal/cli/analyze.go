package cli

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	htmlreport "github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// defaultAnalysisReport is the file `probe test --analyze` writes, in the reports folder.
const defaultAnalysisReport = "analysis.html"

// registerAnalyzeFlags adds the --analyze flags to `probe test`.
func registerAnalyzeFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.Bool("analyze", false, "after each test that passes, ask the vision model of the ai: block to review its final screen for spelling, layout and UI defects, and write an HTML report (analysis.html in the reports folder). Opt in: nothing is sent unless this flag is set and ai: in probe.yaml is configured (provider: local keeps screenshots on your machine); ai.redact regions are blacked out before sending. Advisory, never changes results or the exit code")
	f.Bool("analyze-steps", false, "with --analyze: also review the screen after every step of the test body (at most 20 screens per test; a screen identical to the previous one is not sent again)")
	f.String("analyze-report", "", "with --analyze: write the AI review report to this file (default: <reports folder>/analysis.html)")
}

// analyzeRequested reports whether the run asked for the AI review: --analyze, or any flag that only makes sense with it
// (so a stray --analyze-steps is an error, never a silent no-op).
func analyzeRequested(cmd *cobra.Command) (analyze, steps bool, err error) {
	analyze, _ = cmd.Flags().GetBool("analyze")
	steps, _ = cmd.Flags().GetBool("analyze-steps")
	if !analyze && (steps || cmd.Flags().Changed("analyze-report")) {
		return false, false, fmt.Errorf("--analyze-steps and --analyze-report need --analyze")
	}
	return analyze, steps, nil
}

// validateAnalyzeConfig fails before any device work when --analyze is set but the ai: block cannot review a screenshot:
// never a silent skip, and never an implicit hosted model.
func validateAnalyzeConfig(cfg *config.Config) error {
	if !cfg.AI.Configured() {
		return fmt.Errorf("--analyze needs an ai: provider in probe.yaml (provider: local with endpoint and model keeps screenshots on your machine) — see `probe ai doctor`")
	}
	if cfg.AI.Provider == "local" && cfg.AI.Endpoint == "" {
		return fmt.Errorf("--analyze with ai.provider: local needs ai.endpoint in probe.yaml")
	}
	if !cfg.AI.VisionEnabled() {
		return fmt.Errorf("--analyze needs a model that can see images, but ai.vision is false in probe.yaml")
	}
	return nil
}

// analysisReportPath is where the AI review report goes.
func analysisReportPath(cmd *cobra.Command, cfg *config.Config) string {
	if p, _ := cmd.Flags().GetString("analyze-report"); p != "" {
		return p
	}
	return filepath.Join(cfg.Reports, defaultAnalysisReport)
}

// writeAnalysisReport writes the report of the AI review and prints a one-line summary on w. It cannot fail the run: a problem
// is a note on w, as for --ai-triage.
func writeAnalysisReport(w io.Writer, cfg *config.Config, results []runner.TestResult, path string) {
	c := htmlreport.CountAnalysis(results)
	if c.Tests == 0 {
		fmt.Fprintln(w, "  AI review: no passing test was reviewed")
		return
	}
	if err := htmlreport.WriteAnalysis(path, results, htmlreport.AnalysisOptions{ProjectName: cfg.Project.Name}); err != nil {
		fmt.Fprintf(w, "  AI review skipped: writing %s: %v (tests are unaffected)\n", path, err)
		return
	}
	switch {
	case c.Findings == 0 && c.Errors == 0:
		fmt.Fprintf(w, "  AI review: %d screen(s) in %d passing test(s), no spelling, layout or UI problem found (%s)\n", c.Screens, c.Tests, path)
	default:
		fmt.Fprintf(w, "  AI review: %d finding(s) on %d screen(s) in %d passing test(s); %d screen(s) not reviewed (%s)\n", c.Findings, c.Screens, c.Tests, c.Errors, path)
	}
}
