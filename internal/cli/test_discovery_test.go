package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

func discoveryCmd() *cobra.Command {
	c := &cobra.Command{Use: "test"}
	registerTestOutputDirFlag(c.Flags())
	return c
}

// Maestro: the flag overrides config.yaml's testOutputDir, which overrides the default.
func TestApplyTestOutputDirPriority(t *testing.T) {
	tests := []struct {
		name    string
		flag    []string
		cfgDir  string
		want    string
		wantErr bool
	}{
		{"default", nil, "reports", "reports", false},
		{"probe.yaml reports_folder", nil, "build/out", "build/out", false},
		{"the flag wins over the file", []string{"--test-output-dir", "ci/results"}, "build/out", "ci/results", false},
		{"the flag wins over the default", []string{"--test-output-dir=ci/results"}, "reports", "ci/results", false},
		{"an empty flag is refused", []string{"--test-output-dir", " "}, "reports", "reports", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := discoveryCmd()
			if err := c.ParseFlags(tt.flag); err != nil {
				t.Fatal(err)
			}
			cfg := &config.Config{Reports: tt.cfgDir}
			err := applyTestOutputDir(c, cfg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if cfg.Reports != tt.want {
				t.Errorf("reports folder = %q, want %q", cfg.Reports, tt.want)
			}
		})
	}
}

func TestPlanTestFiles(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"signup.probe", "verify.probe", "other.probe", "wip/x.probe"} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("test \"t\"\n  wait 1 seconds\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names := func(plan testFilePlan) []string {
		var out []string
		for _, f := range plan.Files {
			out = append(out, strings.TrimSuffix(filepath.Base(f), ".probe"))
		}
		return out
	}
	no := false

	plan, err := planTestFiles(&config.Config{}, []string{root})
	if err != nil || !reflect.DeepEqual(names(plan), []string{"other", "signup", "verify", "x"}) || plan.Ordered != 0 || plan.StopOnFailed {
		t.Errorf("default plan = %+v, %v", plan, err)
	}

	cfg := &config.Config{Tests: config.TestsConfig{
		Include: []string{"**", "!wip/**"}, ExecutionOrder: []string{"verify", "signup", "gone"}, ContinueOnFailure: &no,
	}}
	plan, err = planTestFiles(cfg, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(plan); !reflect.DeepEqual(got, []string{"verify", "signup", "other"}) || plan.Ordered != 2 || !plan.StopOnFailed {
		t.Errorf("plan = %v ordered %d stop %v", got, plan.Ordered, plan.StopOnFailed)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], `"gone"`) {
		t.Errorf("warnings = %v", plan.Warnings)
	}

	if _, err := planTestFiles(&config.Config{Tests: config.TestsConfig{Include: []string{"!wip/**"}}}, []string{root}); err == nil {
		t.Error("only negations must be refused")
	}
}
