package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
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
	t.Cleanup(func() { probelink.SetScreenshotDir("") })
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

// #1149: --test-output-dir moves the pictures of the run (take screenshot, the failure picture, a redacted copy) too, to <dir>/screenshots.
// Without the flag they stay in ./reports/screenshots, whatever reports_folder says.
func TestTestOutputDirMovesThePicturesOfTheRun(t *testing.T) {
	abs := t.TempDir()
	tests := []struct {
		name   string
		flag   []string
		cfgDir string
		want   string
	}{
		{"no flag: the default folder", nil, "reports", filepath.Join("reports", "screenshots")},
		{"no flag, reports_folder set: the pictures stay in the default folder", nil, "build/out", filepath.Join("reports", "screenshots")},
		{"a relative folder", []string{"--test-output-dir", "ci/results"}, "reports", filepath.Join("ci", "results", "screenshots")},
		{"an absolute folder", []string{"--test-output-dir", abs}, "reports", filepath.Join(abs, "screenshots")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Cleanup(func() { probelink.SetScreenshotDir("") })
			probelink.SetScreenshotDir("")
			c := discoveryCmd()
			if err := c.ParseFlags(tt.flag); err != nil {
				t.Fatal(err)
			}
			if err := applyTestOutputDir(c, &config.Config{Reports: tt.cfgDir}); err != nil {
				t.Fatal(err)
			}
			if got := probelink.ScreenshotDir(); got != tt.want {
				t.Errorf("the folder of the pictures = %q, want %q", got, tt.want)
			}
		})
	}
}

// The file really lands there: nothing is written to ./reports/screenshots when the flag names another folder, and the saved path is one
// the report can link to.
func TestTestOutputDirReceivesTheSavedPicture(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	t.Cleanup(func() { probelink.SetScreenshotDir("") })
	for _, dir := range []string{"ci/results", filepath.Join(t.TempDir(), "elsewhere")} {
		c := discoveryCmd()
		if err := c.ParseFlags([]string{"--test-output-dir", dir}); err != nil {
			t.Fatal(err)
		}
		if err := applyTestOutputDir(c, &config.Config{Reports: "reports"}); err != nil {
			t.Fatal(err)
		}
		path, err := probelink.SaveScreenshotBytes("shot.png", []byte("\x89PNG fake"))
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsAbs(path) {
			t.Errorf("the saved path %q is not absolute", path)
		}
		wantDir := filepath.Join(dir, "screenshots")
		if !filepath.IsAbs(wantDir) {
			wantDir = filepath.Join(work, wantDir)
		}
		// t.TempDir paths can sit behind a link (macOS /var -> /private/var): compare the files, not the spellings
		if want, err := filepath.EvalSymlinks(wantDir); err != nil {
			t.Fatalf("nothing was written to %s: %v", wantDir, err)
		} else if got, _ := filepath.EvalSymlinks(filepath.Dir(path)); got != want {
			t.Errorf("saved in %s, want %s", got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(work, "reports")); err == nil {
		t.Error("a picture was written to ./reports although --test-output-dir named another folder")
	}
}

// The folder a phone run copies the pictures into: every combination of --test-output-dir, reports_folder and -o. Without the flag it is what it
// was before (reports_folder, or next to the -o file); with the flag it is DIR/screenshots, also when -o is given.
func TestScreenshotCopyDir(t *testing.T) {
	tests := []struct {
		name    string
		reports string // cfg.Reports: reports_folder, or the flag's DIR when the flag is given
		outFile string
		flag    bool
		want    string
	}{
		{"no flag, default reports folder", "reports", "", false, filepath.Join("reports", "screenshots")},
		{"no flag, reports_folder set", "build/out", "", false, filepath.Join("build", "out", "screenshots")},
		{"no flag, -o file", "reports", "ci/r.json", false, filepath.Join("ci", "screenshots")},
		{"no flag, reports_folder and -o: -o wins as before", "build/out", "ci/r.json", false, filepath.Join("ci", "screenshots")},
		{"flag, no -o", "res", "", true, filepath.Join("res", "screenshots")},
		{"flag wins over reports_folder (cfg.Reports is the flag's folder)", "res", "", true, filepath.Join("res", "screenshots")},
		{"flag and -o: the flag's folder", "res", "ci/r.json", true, filepath.Join("res", "screenshots")},
		{"flag with an absolute folder and -o elsewhere", "/abs/res", "/other/r.html", true, filepath.Join("/abs/res", "screenshots")},
		{"-o in the working folder, no flag", "reports", "r.json", false, "screenshots"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := screenshotCopyDir(tt.reports, tt.outFile, tt.flag); got != tt.want {
				t.Errorf("screenshotCopyDir(%q, %q, %v) = %q, want %q", tt.reports, tt.outFile, tt.flag, got, tt.want)
			}
		})
	}
}

// probe test uses screenshotCopyDir for the phone and cloud copy folder (the old inline choice ignored --test-output-dir when -o was given).
func TestProbeTestUsesScreenshotCopyDir(t *testing.T) {
	src, err := os.ReadFile("test.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `screenshotDir := screenshotCopyDir(reportsBase, outFile, cmd.Flags().Changed("test-output-dir"))`) {
		t.Error("probe test must choose the picture copy folder with screenshotCopyDir")
	}
	if strings.Contains(string(src), `screenshotDir = filepath.Join(filepath.Dir(outFile), "screenshots")`) {
		t.Error("the old inline choice of the picture copy folder is back")
	}
}
