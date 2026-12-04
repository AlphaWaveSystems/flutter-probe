package migrate

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// updateCorpus rewrites the golden files: go test ./internal/migrate -run TestCorpusGolden -update
var updateCorpus = flag.Bool("update", false, "rewrite the corpus golden files")

// verdictRank orders the verdicts from best to worst.
var verdictRank = map[string]int{VerdictConverted: 0, VerdictWithTODOs: 1, VerdictFailed: 2}

// TestCorpusGolden converts every flow in testdata/corpus on its own and compares the ProbeScript and the verdict with the
// goldens next to it (<name>.probe, <name>.verdict). A verdict may never get worse than the golden one, even with -update.
func TestCorpusGolden(t *testing.T) {
	flows, err := filepath.Glob(filepath.Join("testdata", "corpus", "*.yaml"))
	if err != nil || len(flows) < 30 {
		t.Fatalf("corpus: want at least 30 flows, got %d (%v)", len(flows), err)
	}
	for _, flow := range flows {
		name := strings.TrimSuffix(filepath.Base(flow), ".yaml")
		t.Run(name, func(t *testing.T) {
			abs, _ := filepath.Abs(flow)
			rep := MigrateWith([]YAMLFile{{Path: abs}}, "", config.Default(), true)
			if len(rep.Files) != 1 {
				t.Fatalf("want one file report, got %d", len(rep.Files))
			}
			fr := rep.Files[0]
			gotVerdict := fmt.Sprintf("%s todos=%d\n", fr.Verdict, fr.TODOs)
			probePath := strings.TrimSuffix(flow, ".yaml") + ".probe"
			verdictPath := strings.TrimSuffix(flow, ".yaml") + ".verdict"

			oldVerdict, verr := os.ReadFile(verdictPath)
			if verr == nil {
				old := strings.Fields(string(oldVerdict))[0]
				if verdictRank[fr.Verdict] > verdictRank[old] {
					t.Fatalf("verdict got worse: %s -> %s", old, fr.Verdict)
				}
			}
			if *updateCorpus {
				if err := os.WriteFile(probePath, []byte(fr.Probe), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(verdictPath, []byte(gotVerdict), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			if verr != nil {
				t.Fatalf("no golden %s; run with -update", verdictPath)
			}
			if string(oldVerdict) != gotVerdict {
				t.Errorf("verdict: got %q, golden %q (run with -update if the change is an improvement)", gotVerdict, oldVerdict)
			}
			wantProbe, err := os.ReadFile(probePath)
			if err != nil {
				t.Fatalf("no golden %s; run with -update", probePath)
			}
			if fr.Probe != string(wantProbe) {
				t.Errorf("ProbeScript differs from %s (run with -update if intended):\n--- got\n%s\n--- want\n%s", probePath, fr.Probe, wantProbe)
			}
		})
	}
}
