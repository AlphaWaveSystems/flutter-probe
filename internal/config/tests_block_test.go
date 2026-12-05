package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTestsBlock(t *testing.T) {
	tests := []struct {
		name      string
		yaml      string
		include   []string
		order     []string
		continue_ *bool
	}{
		{"absent", "project:\n  app: x\n", nil, nil, nil},
		{"lists", "tests:\n  include: [\"auth/*\", \"!auth/wip.probe\"]\n  execution_order: [signup, verify]\n  continue_on_failure: false\n",
			[]string{"auth/*", "!auth/wip.probe"}, []string{"signup", "verify"}, boolPtr(false)},
		{"a single string is a list of one", "tests:\n  include: \"**\"\n  execution_order: signup\n", []string{"**"}, []string{"signup"}, nil},
		{"continue true", "tests:\n  continue_on_failure: true\n", nil, nil, boolPtr(true)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "probe.yaml")
			if err := os.WriteFile(p, []byte(tt.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual([]string(cfg.Tests.Include), tt.include) || !reflect.DeepEqual([]string(cfg.Tests.ExecutionOrder), tt.order) {
				t.Errorf("tests = %+v", cfg.Tests)
			}
			if (cfg.Tests.ContinueOnFailure == nil) != (tt.continue_ == nil) ||
				(tt.continue_ != nil && *cfg.Tests.ContinueOnFailure != *tt.continue_) {
				t.Errorf("continue_on_failure = %v, want %v", cfg.Tests.ContinueOnFailure, tt.continue_)
			}
		})
	}
}

func boolPtr(b bool) *bool { return &b }
