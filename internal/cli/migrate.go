package cli

import (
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
	Example: `  probe migrate maestro tests/maestro/
  probe migrate maestro flows/login.yaml --output tests/probe/
  probe migrate maestro .maestro/ --output tests/`,
	RunE: func(cmd *cobra.Command, args []string) error {
		outputDir, _ := cmd.Flags().GetString("output")
		reportPath, _ := cmd.Flags().GetString("report")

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
		rep := migrate.Migrate(yamlFiles, outputDir, cfg)
		fmt.Print(rep.Summary())
		if reportPath != "" {
			if err := rep.WriteJSON(reportPath); err != nil {
				return fmt.Errorf("writing report: %w", err)
			}
			fmt.Printf("\n  Report written to %s\n", reportPath)
		}
		if rep.Converted+rep.WithTODOs > 0 {
			fmt.Println("  Note: Maestro waits implicitly for elements to appear; ProbeScript steps fail at once.")
			fmt.Println("        Run migrated tests with `probe test --implicit-wait 7s` (or defaults.implicit_wait: 7s in probe.yaml).")
		}
		if rep.Failures() {
			return fmt.Errorf("%d of %d file(s) failed to convert or lint", rep.Failed, len(rep.Files))
		}
		return nil
	},
}

func init() {
	migrateMaestroCmd.Flags().String("report", "", "write the migration report (per-file verdicts and a summary by category) as JSON to this file")
	migrateMaestroCmd.Flags().StringP("output", "o", "", "output directory for .probe files")
	migrateCmd.AddCommand(migrateMaestroCmd)
	rootCmd.AddCommand(migrateCmd)
}
