package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var ansiForTagTest = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// --tag and --exclude-tags must reach the run: the filter itself is tested in the runner package, this checks the wiring
// from the command line (flags, helper and the two places that build the run options) with a dry run on real files.
func TestTestCommandPassesTagAndExcludeTagsToTheRun(t *testing.T) {
	dir := t.TempDir()
	probe := "test \"login\" @smoke\n  see \"x\"\n\ntest \"checkout\" @smoke @payments\n  see \"y\"\n\ntest \"settings\"\n  see \"z\"\n"
	if err := os.WriteFile(filepath.Join(dir, "a.probe"), []byte(probe), 0o644); err != nil {
		t.Fatal(err)
	}
	yaml := filepath.Join(dir, "probe.yaml")
	if err := os.WriteFile(yaml, []byte("project:\n  app: com.example.app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		want []string
	}{
		{"a tag with @ and another case", []string{"--tag", "@Smoke"}, []string{"login", "checkout"}},
		{"several tags select a test once", []string{"--tag", "smoke,payments"}, []string{"login", "checkout"}},
		{"excluded tags are skipped", []string{"--exclude-tags", "payments"}, []string{"login", "settings"}},
		{"include and exclude together", []string{"--tag", "smoke", "--exclude-tags", "@PAYMENTS"}, []string{"login"}},
		{"an unknown tag selects nothing", []string{"--tag", "nothing"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resetTagFlags := func() {
				for _, n := range []string{"tag", "exclude-tags"} {
					_ = testCmd.Flags().Set(n, "")
				}
				_ = testCmd.Flags().Set("dry-run", "false")
				_ = rootCmd.PersistentFlags().Set("config", "")
			}
			t.Cleanup(resetTagFlags)
			var err error
			out := captureStdoutForTest(t, func() {
				rootCmd.SetArgs(append([]string{"test", dir, "--dry-run", "--config", yaml}, c.args...))
				err = rootCmd.Execute()
				rootCmd.SetArgs(nil)
			})
			if err != nil {
				t.Fatalf("probe test failed: %v\n%s", err, out)
			}
			out = ansiForTagTest.ReplaceAllString(out, "")
			for _, name := range []string{"login", "checkout", "settings"} {
				wanted := false
				for _, w := range c.want {
					wanted = wanted || w == name
				}
				got := strings.Contains(out, "  "+name+" (")
				if got != wanted {
					t.Errorf("test %q selected = %v, want %v\n%s", name, got, wanted, out)
				}
			}
		})
	}
}
