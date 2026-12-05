package cli

import (
	"errors"
	"fmt"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/spf13/cobra"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Migrate test files from other frameworks to ProbeScript",
}

var migrateMaestroCmd = &cobra.Command{
	Use:   "maestro [dir|file]...",
	Short: "Convert Maestro YAML flows to ProbeScript .probe files",
	Long: `Convert Maestro YAML flows to ProbeScript .probe files.

With --format annotations (experimental) each flow is written instead as an annotated Dart file for flutter_probe_annotation: a
@ProbeSuite on a class, with the flow's tests, recipes and hooks as annotation steps. Put the output under lib/ of a Flutter package
that depends on flutter_probe_annotation and flutter_probe_gen, then run 'dart run build_runner build' to write the .probe files.
A step the annotations have no form for yet stays in the Dart as a clearly marked TODO(migrate) comment, with a warning. The
ProbeScript the converter makes is still linted, and its TODOs are counted in the report.`,
	Example: `  probe migrate maestro tests/maestro/
  probe migrate maestro flows/login.yaml --output tests/probe/
  probe migrate maestro .maestro/ --output tests/
  probe migrate maestro .maestro/ --output tests/ --strict   # CI gate: fail when any step was lost or approximated
  probe migrate maestro .maestro/ --format annotations --output lib/probe_tests/   # experimental`,
	RunE: func(cmd *cobra.Command, args []string) error {
		outputDir, _ := cmd.Flags().GetString("output")
		reportPath, _ := cmd.Flags().GetString("report")
		format, _ := cmd.Flags().GetString("format")
		strict, _ := cmd.Flags().GetBool("strict")
		if !migrate.ValidFormat(format) {
			return fmt.Errorf("unknown --format %q: use probe (the default) or annotations (experimental)", format)
		}
		annotations := format == migrate.FormatAnnotations

		if len(args) == 0 {
			args = []string{".maestro"}
		}

		yamlFiles, err := migrate.DiscoverYAMLFiles(args)
		if err != nil {
			return err
		}

		if len(yamlFiles) == 0 {
			fmt.Println("No Maestro YAML files found.")
			return nil
		}

		cfg, err := loadConfig(cmd)
		if err != nil {
			return err
		}
		rep := migrate.MigrateFormat(yamlFiles, outputDir, cfg, false, format)
		fmt.Print(rep.Summary())
		if reportPath != "" {
			if err := rep.WriteJSON(reportPath); err != nil {
				return fmt.Errorf("writing report: %w", err)
			}
			fmt.Printf("\n  Report written to %s\n", reportPath)
		}
		if annotations && rep.Converted+rep.WithTODOs > 0 {
			fmt.Println("  Note: annotations output is experimental. Put the .dart files under lib/ of a package that depends on")
			fmt.Println("        flutter_probe_annotation and flutter_probe_gen, then run `dart run build_runner build` to write the .probe files.")
		}
		if rep.Converted+rep.WithTODOs > 0 {
			fmt.Println("  Note: Maestro waits implicitly for elements to appear; ProbeScript steps fail at once.")
			fmt.Println("        Run migrated tests with `probe test --implicit-wait 7s` (or defaults.implicit_wait: 7s in probe.yaml).")
		}
		if rep.Failures() {
			return fmt.Errorf("%d of %d file(s) failed to convert or lint", rep.Failed, len(rep.Files))
		}
		if strict {
			if msg := rep.StrictError(); msg != "" {
				return errors.New(msg)
			}
		}
		return nil
	},
}

func init() {
	migrateMaestroCmd.Flags().String("report", "", "write the migration report (per-file verdicts and a summary by category) as JSON to this file")
	migrateMaestroCmd.Flags().StringP("output", "o", "", "output directory for .probe files (or .dart files with --format annotations)")
	migrateMaestroCmd.Flags().String("format", "probe", "output format: probe (ProbeScript .probe files) or annotations (annotated Dart for flutter_probe_annotation; experimental)")
	migrateMaestroCmd.Flags().Bool("strict", false, "exit non-zero when any step was lost or approximated (a TODO step or a conversion warning) or a file failed; the files are still written")
	migrateCmd.AddCommand(migrateMaestroCmd)
	rootCmd.AddCommand(migrateCmd)
}
