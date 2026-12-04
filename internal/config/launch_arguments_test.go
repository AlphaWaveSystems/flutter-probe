package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// project.launch_arguments loads as a list, and an empty entry or one with a control character stops the load naming the key (FP-178).
func TestProjectLaunchArgumentsValidation(t *testing.T) {
	load := func(yaml string) (*Config, error) {
		p := filepath.Join(t.TempDir(), "probe.yaml")
		if err := os.WriteFile(p, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		return LoadFile(p)
	}
	for _, tc := range []struct {
		name, yaml string
		want       []string
		wantErr    string
	}{
		{"none", "project:\n  app: com.example.app\n", nil, ""},
		{"list", "project:\n  app: com.example.app\n  launch_arguments: [\"-ui_test\", \"-mode\", \"fast\", \"k=v\"]\n", []string{"-ui_test", "-mode", "fast", "k=v"}, ""},
		{"empty entry", "project:\n  launch_arguments: [\"-a\", \"\"]\n", nil, "project.launch_arguments[1]"},
		{"newline", "project:\n  launch_arguments: [\"a\\nb\"]\n", nil, "project.launch_arguments[0]"},
		{"nul", "project:\n  launch_arguments: [\"a\\u0000b\"]\n", nil, "project.launch_arguments[0]"},
		{"delete char", "project:\n  launch_arguments: [\"a\\u007fb\"]\n", nil, "project.launch_arguments[0]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := load(tc.yaml)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if !reflect.DeepEqual(cfg.Project.LaunchArguments, tc.want) {
				t.Fatalf("LaunchArguments = %v, want %v", cfg.Project.LaunchArguments, tc.want)
			}
		})
	}
}
