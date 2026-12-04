package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// resetTagFlagsForTest puts the three tag flags back to "not given": a slice flag appends once it was set.
func resetTagFlagsForTest() {
	for _, n := range []string{"include-tags", "tag", "exclude-tags"} {
		f := testCmd.Flags().Lookup(n)
		if sv, ok := f.Value.(pflag.SliceValue); ok {
			_ = sv.Replace(nil)
		}
		f.Changed = false
	}
}

func TestCleanTags(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"nothing", nil, nil},
		{"only empties", []string{"", " ", ","}, nil},
		{"commas and spaces", []string{"smoke, critical", " wip "}, []string{"smoke", "critical", "wip"}},
		{"order is kept", []string{"b", "a"}, []string{"b", "a"}},
	}
	for _, c := range cases {
		if got := cleanTags(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: cleanTags(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// resolveTagFilters: a flag replaces the probe.yaml list of its kind, an empty flag clears it, no flag keeps it,
// --tag and --include-tags are one filter and every occurrence of a repeated flag counts.
func TestResolveTagFilters(t *testing.T) {
	cfg := &config.Config{}
	cfg.Defaults.IncludeTags = []string{"smoke"}
	cfg.Defaults.ExcludeTags = []string{"flaky", "wip"}
	cases := []struct {
		name        string
		args        []string
		cfg         *config.Config
		wantInclude []string
		wantExclude []string
	}{
		{"no flags, no config", nil, nil, nil, nil},
		{"no flags, config applies", nil, cfg, []string{"smoke"}, []string{"flaky", "wip"}},
		{"include flag replaces config include only", []string{"--include-tags", "dev"}, cfg, []string{"dev"}, []string{"flaky", "wip"}},
		{"exclude flag replaces config exclude only", []string{"--exclude-tags", "slow"}, cfg, []string{"smoke"}, []string{"slow"}},
		{"--tag is the include alias", []string{"--tag", "dev"}, cfg, []string{"dev"}, []string{"flaky", "wip"}},
		{"-t is the include alias", []string{"-t", "dev"}, cfg, []string{"dev"}, []string{"flaky", "wip"}},
		{"comma list", []string{"--include-tags", "dev,pull-request"}, nil, []string{"dev", "pull-request"}, nil},
		{"repeated flag adds up", []string{"--include-tags", "dev", "--include-tags", "pull-request"}, nil, []string{"dev", "pull-request"}, nil},
		{"--tag and --include-tags merge", []string{"--tag", "a", "--include-tags", "b"}, nil, []string{"b", "a"}, nil},
		{"repeated exclude", []string{"--exclude-tags", "a", "--exclude-tags", "b,c"}, nil, nil, []string{"a", "b", "c"}},
		{"empty include clears the config", []string{"--include-tags", ""}, cfg, nil, []string{"flaky", "wip"}},
		{"empty exclude clears the config", []string{"--exclude-tags", ""}, cfg, []string{"smoke"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resetTagFlagsForTest()
			t.Cleanup(resetTagFlagsForTest)
			if err := testCmd.Flags().Parse(c.args); err != nil {
				t.Fatal(err)
			}
			inc, exc := resolveTagFilters(testCmd, c.cfg)
			if !slices.Equal(inc, c.wantInclude) || !slices.Equal(exc, c.wantExclude) {
				t.Errorf("include %q exclude %q, want include %q exclude %q", inc, exc, c.wantInclude, c.wantExclude)
			}
		})
	}
}

func TestConfigReadsDefaultTagLists(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte("defaults:\n  include_tags: [smoke, critical]\n  exclude_tags:\n    - wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Defaults.IncludeTags, []string{"smoke", "critical"}) || !slices.Equal(cfg.Defaults.ExcludeTags, []string{"wip"}) {
		t.Errorf("include_tags %q, exclude_tags %q", cfg.Defaults.IncludeTags, cfg.Defaults.ExcludeTags)
	}
}

// The whole path on real files: flags, probe.yaml defaults and the override rule reach the run (a dry run lists the selected tests).
func TestTestCommandTagFiltersEndToEnd(t *testing.T) {
	dir := t.TempDir()
	probe := "test \"flow a\" @dev @pull-request\n  see \"x\"\n\ntest \"flow b\" @dev\n  see \"y\"\n\ntest \"flow c\"\n  see \"z\"\n"
	if err := os.WriteFile(filepath.Join(dir, "a.probe"), []byte(probe), 0o644); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	plain := write("plain.yaml", "project:\n  app: com.example.app\n")
	withDefaults := write("defaults.yaml", "project:\n  app: com.example.app\ndefaults:\n  include_tags: [dev]\n  exclude_tags: [pull-request]\n")
	cases := []struct {
		name string
		cfg  string
		args []string
		want []string
	}{
		{"--include-tags", plain, []string{"--include-tags", "dev"}, []string{"flow a", "flow b"}},
		{"--include-tags repeated", plain, []string{"--include-tags", "pull-request", "--include-tags", "dev"}, []string{"flow a", "flow b"}},
		{"--tag still works", plain, []string{"--tag", "pull-request"}, []string{"flow a"}},
		{"--tag and --include-tags together", plain, []string{"--tag", "pull-request", "--include-tags", "dev"}, []string{"flow a", "flow b"}},
		{"exclude repeated keeps the untagged test", plain, []string{"--exclude-tags", "pull-request", "--exclude-tags", "dev"}, []string{"flow c"}},
		{"config defaults apply", withDefaults, nil, []string{"flow b"}},
		{"include flag overrides the config include", withDefaults, []string{"--include-tags", "pull-request"}, nil},
		{"exclude flag overrides the config exclude", withDefaults, []string{"--exclude-tags", "nothing"}, []string{"flow a", "flow b"}},
		{"empty exclude flag clears the config exclude", withDefaults, []string{"--exclude-tags", ""}, []string{"flow a", "flow b"}},
		{"empty include flag clears the config include", withDefaults, []string{"--include-tags", ""}, []string{"flow b", "flow c"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(func() {
				resetTagFlagsForTest()
				_ = testCmd.Flags().Set("dry-run", "false")
				_ = rootCmd.PersistentFlags().Set("config", "")
			})
			var err error
			out := captureStdoutForTest(t, func() {
				rootCmd.SetArgs(append([]string{"test", dir, "--dry-run", "--config", c.cfg}, c.args...))
				err = rootCmd.Execute()
				rootCmd.SetArgs(nil)
			})
			if err != nil {
				t.Fatalf("probe test failed: %v\n%s", err, out)
			}
			out = ansiForTagTest.ReplaceAllString(out, "")
			for _, name := range []string{"flow a", "flow b", "flow c"} {
				got := strings.Contains(out, "  "+name+" (")
				if want := slices.Contains(c.want, name); got != want {
					t.Errorf("test %q selected = %v, want %v\n%s", name, got, want, out)
				}
			}
		})
	}
}
