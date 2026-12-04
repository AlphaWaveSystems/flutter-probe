package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// A lint finding that is only a warning (here: an undefined <name> in a step) is listed under the file's warnings with the "lint: " prefix.
// It does not fail the file and does not count as an error.
func TestMigrateReportLintWarningStaysAWarning(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	body := "- launchApp\n- tapOn: \"Hi <who>\"\n"
	if err := os.WriteFile(filepath.Join(src, "w.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _ := DiscoverYAMLFiles([]string{src})
	rep := Migrate(files, out, config.Default())
	if len(rep.Files) != 1 {
		t.Fatalf("files: %+v", rep)
	}
	fr := rep.Files[0]
	t.Logf("verdict=%s warnings=%v errors=%v", fr.Verdict, fr.Warnings, fr.Errors)
	var lintWarn bool
	for _, w := range fr.Warnings {
		if strings.HasPrefix(w, "lint: line ") {
			lintWarn = true
		}
	}
	if !lintWarn {
		t.Fatalf("a lint warning must be listed as a warning: %+v", fr)
	}
	for _, e := range fr.Errors {
		if strings.HasPrefix(e, "lint: ") {
			t.Errorf("a lint warning must not be an error: %q", e)
		}
	}
	if fr.Verdict == VerdictFailed {
		t.Errorf("a warning must not fail the file: %+v", fr)
	}
}
