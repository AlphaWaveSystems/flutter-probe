package ide

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLintTextFencesUseTargetsToTheWorkspace: the editor's text may name a file outside the workspace. Its `use` is not read, the
// answer carries the fixed warning for it, and the answer never names the file or shows its text.
func TestLintTextFencesUseTargetsToTheWorkspace(t *testing.T) {
	base := t.TempDir()
	ws := filepath.Join(base, "app")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{filepath.Join(ws, "tests"), outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(outside, "secret.probe")
	if err := os.WriteFile(secret, []byte("recipe \"vault\"\n  tap \"Vault\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	text := "use \"../../outside/secret.probe\"\n\ntest \"t\"\n  open the app\n"
	got := lint(t, lintCall(t, ws, "tests/login.probe", text))

	warned := 0
	for _, f := range got {
		if f.Line == 1 && f.Severity == "warning" {
			warned++
		}
		for _, leak := range []string{"secret.probe", secret, "Vault"} {
			if strings.Contains(f.Message, leak) {
				t.Errorf("finding %+v names %q, which is outside the workspace", f, leak)
			}
		}
	}
	if warned != 1 {
		t.Fatalf("findings %+v: want one warning on line 1 for the use target", got)
	}
}
