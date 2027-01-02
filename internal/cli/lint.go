package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/contract"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
	"github.com/spf13/cobra"
)

var lintCmd = &cobra.Command{
	Use:   "lint [file|dir]...",
	Short: "Validate .probe files without running them",
	Example: `  probe lint tests/
  probe lint tests/login.probe
  probe lint --strict tests/          # also fail on warnings, for CI
  probe lint --contract tests/        # also check each mock against contracts.openapi of probe.yaml`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig(cmd)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		searchPaths := args
		if len(searchPaths) == 0 {
			searchPaths = []string{"tests"}
		}

		// --contract: each `when ... respond` mock is checked against the OpenAPI files of contracts.openapi (FP-210).
		var spec *contract.Spec
		if useContract, _ := cmd.Flags().GetBool("contract"); useContract {
			spec, err = loadContractSpec(cfg)
			if err != nil {
				return err
			}
		}

		files, err := runner.CollectFiles(searchPaths)
		if err != nil {
			return fmt.Errorf("collecting files: %w", err)
		}

		strict, _ := cmd.Flags().GetBool("strict")
		errs, warned := 0, 0
		for _, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				fmt.Printf("  \033[31m✗\033[0m  %s — %s\n", f, err)
				errs++
				continue
			}
			prog, err := parser.ParseFile(string(src))
			if err != nil {
				fmt.Printf("  \033[31m✗\033[0m  %s — parse error: %s\n", f, err)
				errs++
				continue
			}

			// Lint checks: a reference a run could not resolve is an error and fails the command; a placeholder that
			// no value defines is a warning. The program rules and the reference rules run in runner.LintFile.
			report, err := runner.LintFile(cfg, f)
			if err != nil {
				fmt.Printf("  \033[31m✗\033[0m  %s — %s\n", f, err)
				errs++
				continue
			}
			var problems, warnings []string
			for _, ref := range report.References {
				line := fmt.Sprintf("line %d: %s", ref.Line, ref.Message)
				if ref.Warning {
					warnings = append(warnings, line)
				} else {
					problems = append(problems, line)
				}
			}
			if spec != nil {
				for _, f := range runner.LintContract(spec, prog) {
					line := fmt.Sprintf("line %d: %s", f.Line, f.Message)
					if f.Warning {
						warnings = append(warnings, line)
					} else {
						problems = append(problems, line)
					}
				}
			}
			var program []string
			for _, p := range report.Program {
				program = append(program, programFindingText(p))
			}
			warnings = append(program, warnings...)
			if len(problems) == 0 && len(warnings) == 0 {
				statusOK(os.Stdout, "%s  (%d test(s))", f, len(prog.Tests))
				continue
			}
			if len(problems) > 0 {
				errs++
				fmt.Printf("  \033[31m✗\033[0m  %s\n", f)
			} else {
				fmt.Printf("  \033[33m⚠\033[0m  %s\n", f)
			}
			if len(warnings) > 0 {
				warned++
			}
			for _, p := range problems {
				fmt.Printf("     %s\n", p)
			}
			for _, w := range warnings {
				fmt.Printf("     %s\n", w)
			}
		}

		fmt.Println()
		if errs > 0 {
			return fmt.Errorf("%d file(s) have errors", errs)
		}
		if strict && warned > 0 {
			return fmt.Errorf("%d file(s) have warnings (--strict)", warned)
		}
		fmt.Println("  All files valid.")
		return nil
	},
}

func init() {
	lintCmd.Flags().Bool("strict", false, "exit with status 1 when any file has a warning; without it only errors fail the command")
	lintCmd.Flags().Bool("contract", false, "check every when/respond mock against the OpenAPI files in contracts.openapi of probe.yaml")
}

// loadContractSpec reads the OpenAPI files that contracts.openapi names. It is an error to ask for a contract check when none is configured.
func loadContractSpec(cfg *config.Config) (*contract.Spec, error) {
	paths := cfg.ContractPaths()
	if len(paths) == 0 {
		return nil, fmt.Errorf("--contract needs contracts.openapi in probe.yaml: one OpenAPI 3.x file or a list of them")
	}
	spec, err := contract.Load(paths)
	if err != nil {
		return nil, err
	}
	if spec.Empty() {
		return nil, fmt.Errorf("contracts.openapi: %s declares no operations, so there is nothing to check a mock against", strings.Join(spec.Files(), ", "))
	}
	return spec, nil
}

// programFindingText is how `probe lint` prints a finding from the program checks: with a `line N:` prefix, so a script that
// reads the output finds the line the same way as for a reference finding. A message that already names its line (the count and
// zero-state warnings say `test "x", line 4: ...`) is printed as it is, so the line is not said twice.
func programFindingText(f runner.LintFinding) string {
	if f.Line <= 0 || strings.Contains(f.Message, fmt.Sprintf(", line %d:", f.Line)) {
		return f.Message
	}
	return fmt.Sprintf("line %d: %s", f.Line, f.Message)
}
