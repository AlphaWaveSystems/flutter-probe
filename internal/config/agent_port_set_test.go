package config

import (
	"os"
	"path/filepath"
	"testing"
)

// agent.port in probe.yaml marks the port as set whatever its value, so a run never moves it; no agent.port is the default and may be moved.
func TestAgentPortSetIsKnownFromTheFile(t *testing.T) {
	for _, tc := range []struct {
		yaml    string
		want    int
		wantSet bool
	}{
		{"project:\n  app: com.example.app\n", 48686, false},
		{"project:\n  app: com.example.app\nagent:\n  port: 48686\n", 48686, true},
		{"project:\n  app: com.example.app\nagent:\n  port: 48731\n", 48731, true},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(tc.yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Agent.Port != tc.want || cfg.Agent.PortSet != tc.wantSet {
			t.Errorf("%q: port %d set %v, want %d %v", tc.yaml, cfg.Agent.Port, cfg.Agent.PortSet, tc.want, tc.wantSet)
		}
	}
}
