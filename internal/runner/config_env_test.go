package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// probe.yaml environment: entries become <NAME> variables of every test; a data-driven row of the same name wins (FP-181).
func TestSeedVarsFromConfigEnvironment(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		row  map[string]string
		want map[string]string
	}{
		{"env only", map[string]string{"API_BASE": "http://x"}, nil, map[string]string{"API_BASE": "http://x"}},
		{"row wins", map[string]string{"USER": "a"}, map[string]string{"USER": "b"}, map[string]string{"USER": "b"}},
		{"both", map[string]string{"A": "1"}, map[string]string{"B": "2"}, map[string]string{"A": "1", "B": "2"}},
		{"none", nil, nil, map[string]string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &Runner{cfg: &config.Config{Env: tc.env}}
			e := newTestExecutor()
			r.seedVars(e, tc.row)
			for k, v := range tc.want {
				if got := e.resolve("<" + k + ">"); got != v {
					t.Errorf("<%s> = %q, want %q", k, got, v)
				}
			}
		})
	}
}

func TestSeedVarsMasksCredentialLookingValues(t *testing.T) {
	r := &Runner{cfg: &config.Config{Env: map[string]string{"API_TOKEN": "s3cr3t-value-123"}}}
	r.seedVars(newTestExecutor(), nil)
	if got := sysdialog.ScrubKnown("failed with s3cr3t-value-123"); got == "failed with s3cr3t-value-123" {
		t.Errorf("credential-looking environment value was not masked: %q", got)
	}
}

// A placeholder named by probe.yaml environment: is not reported as undefined by the reference check.
func TestLintKnowsConfigEnvironmentNames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.probe")
	src := "test \"t\"\n  type \"<API_BASE>\" into \"Field\"\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	count := func(cfg *config.Config) int {
		f, err := LintReferences(cfg, path)
		if err != nil {
			t.Fatal(err)
		}
		return len(f)
	}
	with := count(&config.Config{Env: map[string]string{"API_BASE": "x"}})
	without := count(&config.Config{})
	if without == 0 {
		t.Skip("lint does not flag undefined placeholders in this step shape")
	}
	if with != 0 {
		t.Errorf("findings with environment defined: %d, want 0", with)
	}
}
