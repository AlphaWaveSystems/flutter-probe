package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// contracts.openapi is one path or a list; a relative path is relative to the folder of the probe.yaml.
func TestContractsOpenAPIIsReadFromTheFile(t *testing.T) {
	dir := t.TempDir()
	abs := filepath.Join(dir, "elsewhere", "api.json")
	tests := []struct {
		name string
		yaml string
		want []string
	}{
		{"none", "project:\n  app: com.example.app\n", nil},
		{"one path", "contracts:\n  openapi: api/openapi.yaml\n", []string{filepath.Join(dir, "api", "openapi.yaml")}},
		{"a list", "contracts:\n  openapi:\n    - a.yaml\n    - sub/b.json\n", []string{filepath.Join(dir, "a.yaml"), filepath.Join(dir, "sub", "b.json")}},
		{"an absolute path", "contracts:\n  openapi: [" + abs + "]\n", []string{abs}},
		{"empty entries are dropped", "contracts:\n  openapi: ['', a.yaml]\n", []string{filepath.Join(dir, "a.yaml")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "probe.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.ContractPaths()
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ContractPaths() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestContractsOpenAPIRejectsAMapping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe.yaml")
	if err := os.WriteFile(path, []byte("contracts:\n  openapi:\n    file: a.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil {
		t.Error("a mapping for contracts.openapi must be an error")
	}
}
