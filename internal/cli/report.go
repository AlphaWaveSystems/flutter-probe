package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"

	"github.com/spf13/cobra"
)

var reportCmd = &cobra.Command{
	Use:   "report",
	Short: "Generate an HTML report from a JSON results file",
	Example: `  probe report                                    # reads reports/results.json → reports/report.html
  probe report --format html-detailed             # also lists every step of every test
  probe report --input results.json --open        # open in browser after generation
  probe report --input ci/results.json -o ci/report.html`,
	RunE: runReport,
}

func init() {
	reportCmd.Flags().StringP("input", "i", "reports/results.json", "path to JSON results file (from probe test --format json)")
	reportCmd.Flags().String("format", "html", "output format: html (one self-contained page) or html-detailed (adds the step list of every test and all screenshots)")
	reportCmd.Flags().StringP("output", "o", "reports/report.html", "output file path")
	reportCmd.Flags().Bool("open", false, "open the report in the default browser after generation")
}

// jsonResultFile mirrors the JSON schema produced by runner.Reporter (writeJSON).
type jsonResultFile struct {
	GeneratedAt string              `json:"generated_at"`
	Metadata    *runner.RunMetadata `json:"metadata,omitempty"`
	Properties  map[string]string   `json:"properties,omitempty"`
	TotalTests  int                 `json:"total_tests"`
	Passed      int                 `json:"passed"`
	Failed      int                 `json:"failed"`
	Skipped     int                 `json:"skipped"`
	Results     []struct {
		Name      string   `json:"name"`
		File      string   `json:"file"`
		Passed    bool     `json:"passed"`
		Skipped   bool     `json:"skipped"`
		Duration  float64  `json:"duration_ms"`
		Error     string   `json:"error,omitempty"`
		Row       int      `json:"row,omitempty"`
		Tags      []string `json:"tags,omitempty"`
		Artifacts []string `json:"artifacts,omitempty"`
		Frames    []runner.Frame `json:"frames,omitempty"` // where each screenshot came from (FP-278)
		Crash     *struct {
			Kind    string `json:"kind"`
			Gone    bool   `json:"gone"`
			PID     int    `json:"pid"`
			Summary string `json:"summary"`
		} `json:"crash,omitempty"` // only for a failed test whose app died (--crash-evidence)
		Steps        []runner.ReportStep `json:"steps,omitempty"`
		StepsDropped int                 `json:"steps_dropped,omitempty"`
	} `json:"results"`
}

func runReport(cmd *cobra.Command, args []string) error {
	inputPath, _ := cmd.Flags().GetString("input")
	outputPath, _ := cmd.Flags().GetString("output")
	openBrowser, _ := cmd.Flags().GetBool("open")
	format, _ := cmd.Flags().GetString("format")
	if format != "html" && format != "html-detailed" {
		return fmt.Errorf("unknown format %q: must be html or html-detailed", format)
	}

	// Load project name from config (best-effort, respects --config flag)
	projectName := "FlutterProbe"
	if cfg, err := loadConfig(cmd); err == nil && cfg.Project.Name != "" {
		projectName = cfg.Project.Name
	}

	// Read JSON results file
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		return fmt.Errorf("reading results file %q: %w\n  Run: probe test --format json -o %s", inputPath, err, inputPath)
	}

	var jrf jsonResultFile
	if err := json.Unmarshal(raw, &jrf); err != nil {
		return fmt.Errorf("parsing results file: %w", err)
	}

	if len(jrf.Results) == 0 {
		return errors.New("results file contains no test results")
	}

	// Convert to runner.TestResult slice and build artifacts map
	results := make([]runner.TestResult, 0, len(jrf.Results))
	artifacts := make(map[string][]string)
	inputDir := filepath.Dir(inputPath)
	for _, r := range jrf.Results {
		// The artifact paths of a JSON report are relative to the report file; the page wants them relative to itself.
		for i, a := range r.Artifacts {
			if !filepath.IsAbs(a) {
				if abs, err := filepath.Abs(filepath.Join(inputDir, a)); err == nil {
					r.Artifacts[i] = abs
				}
			}
		}
		tr := runner.TestResult{
			TestName:  r.Name,
			File:      r.File,
			Passed:    r.Passed,
			Skipped:   r.Skipped,
			Duration:  time.Duration(r.Duration) * time.Millisecond,
			Row:       r.Row,
			Tags:      r.Tags,
			Artifacts: r.Artifacts,
			Frames:    r.Frames,
		}
		if r.Error != "" {
			tr.Error = errors.New(r.Error)
		}
		if c := r.Crash; c != nil {
			cr := &runner.CrashReport{Gone: c.Gone, Kind: device.ExitKind(c.Kind), Evidence: device.CrashEvidence{Summary: c.Summary}}
			if c.PID > 0 {
				cr.Evidence.Exit = &device.ExitRecord{PID: c.PID}
			}
			tr.Crash = cr
		}
		tr.StepsDropped = r.StepsDropped
		for _, st := range r.Steps {
			tr.Steps = append(tr.Steps, runner.StepRecord{
				Line: st.Line, Depth: st.Depth, Description: st.Description, Status: runner.StepStatus(st.Status),
				Duration: time.Duration(st.DurationMs * float64(time.Millisecond)), Error: st.Error, Artifacts: st.Artifacts,
			})
		}
		if len(r.Artifacts) > 0 {
			artifacts[r.Name] = r.Artifacts
		}
		results = append(results, tr)
	}

	// Ensure output directory exists
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return err
	}

	// Generate HTML report
	rep := report.NewHTMLReport(outputPath, projectName)
	if jrf.Metadata != nil {
		rep.Metadata = jrf.Metadata
	}
	rep.Properties = jrf.Properties
	rep.Detailed = format == "html-detailed"
	rep.Embed = true
	if err := rep.Write(results, artifacts); err != nil {
		return fmt.Errorf("generating report: %w", err)
	}

	statusOK(os.Stdout, "Report generated → %s", outputPath)
	fmt.Printf("       %d passed, %d failed, %d skipped  (%d total)\n",
		jrf.Passed, jrf.Failed, jrf.Skipped, jrf.TotalTests)

	if openBrowser {
		if err := rep.Open(); err != nil {
			fmt.Fprintf(os.Stderr, "  warning: could not open browser: %v\n", err)
		}
	}
	return nil
}
