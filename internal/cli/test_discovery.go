package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// registerTestOutputDirFlag adds --test-output-dir to `probe test` (Maestro's flag of the same name).
func registerTestOutputDirFlag(f *pflag.FlagSet) {
	f.String("test-output-dir", "", "folder the run writes its artifacts to (screenshots, videos, recordings, crash evidence, performance history), like Maestro's --test-output-dir; overrides reports_folder of probe.yaml (default: reports). The pictures (take screenshot, the picture of a failed test) go to DIR/screenshots; without the flag they stay in reports/screenshots. The -o report file is separate")
}

// applyTestOutputDir sets the artifact folder of the run: --test-output-dir, else reports_folder of probe.yaml, else "reports"
// (Maestro: the flag overrides config.yaml's testOutputDir, which overrides the default). A flag given empty is refused.
func applyTestOutputDir(cmd *cobra.Command, cfg *config.Config) error {
	if !cmd.Flags().Changed("test-output-dir") {
		return nil
	}
	dir, _ := cmd.Flags().GetString("test-output-dir")
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return UsageError{fmt.Errorf("--test-output-dir needs a folder")}
	}
	cfg.Reports = dir
	// The pictures of the run (take screenshot, the failure picture, a redacted copy) follow the folder: <dir>/screenshots, the same folder
	// the report puts them in on a phone run. Without the flag they stay in ./reports/screenshots as before (reports_folder of probe.yaml
	// does not move them).
	probelink.SetScreenshotDir(filepath.Join(dir, "screenshots"))
	return nil
}

// testFilePlan is the files `probe test` runs for its paths, with how many of them, from the start, are the ones that
// tests.execution_order names.
type testFilePlan struct {
	Files        []string
	Ordered      int
	StopOnFailed bool     // tests.continue_on_failure is false
	Warnings     []string // what the configuration asked for that this run cannot honour
}

// planTestFiles finds the test files of the given paths with tests.include, and puts the files of tests.execution_order first.
func planTestFiles(cfg *config.Config, paths []string) (testFilePlan, error) {
	files, err := runner.CollectFilesGlob(paths, cfg.Tests.Include)
	if err != nil {
		return testFilePlan{}, err
	}
	plan := testFilePlan{Files: files, StopOnFailed: cfg.Tests.ContinueOnFailure != nil && !*cfg.Tests.ContinueOnFailure}
	if len(cfg.Tests.ExecutionOrder) == 0 {
		return plan, nil
	}
	ord := runner.OrderFiles(files, cfg.Tests.ExecutionOrder)
	plan.Files, plan.Ordered = ord.Files, ord.Ordered
	for _, n := range ord.Unmatched {
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("tests.execution_order: no test file matches %q", n))
	}
	return plan, nil
}
