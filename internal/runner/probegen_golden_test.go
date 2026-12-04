package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// Every golden file the probe_gen emitter produces must lint clean, so an emitter that writes a line the grammar rejects (a state
// together with contains on one line, a misspelled wait) fails here and not in a user's checked-in file.
func TestProbeGenGoldensLint(t *testing.T) {
	goldens, err := filepath.Glob(filepath.Join("..", "..", "probe_gen", "test", "fixtures", "*.probe.golden"))
	if err != nil || len(goldens) == 0 {
		t.Fatalf("no probe_gen goldens found (%v)", err)
	}
	for _, g := range goldens {
		name := strings.TrimSuffix(filepath.Base(g), ".probe.golden")
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(g)
			if err != nil {
				t.Fatal(err)
			}
			lr, err := LintSource(config.Default(), g, string(src))
			if err != nil {
				t.Fatalf("generated output does not parse: %v", err)
			}
			for _, f := range lr.References {
				if !f.Warning {
					t.Errorf("line %d: %s", f.Line, f.Message)
				}
			}
		})
	}
}
