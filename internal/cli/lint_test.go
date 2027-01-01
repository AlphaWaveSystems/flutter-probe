package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A warning never changes lint's exit status: only a file that cannot be read or parsed is an error.
func TestLintWarningsDoNotFailTheCommand(t *testing.T) {
	dir := t.TempDir()
	src := "test \"cart\"\n  see \"0 items\"\n"
	if err := os.WriteFile(filepath.Join(dir, "cart.probe"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := lintCmd.RunE(lintCmd, []string{dir}); err != nil {
		t.Errorf("lint returned %v for a warning-only file; warnings must not change the exit status", err)
	}
}

// --strict turns a warning into exit status 1 and prints the same findings; a clean file still passes, and an error is still reported as an error (#466).
func TestLintStrictFailsOnWarnings(t *testing.T) {
	write := func(name, src string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	warns := write("cart.probe", "test \"cart\"\n  see \"0 items\"\n")
	clean := write("login.probe", "test \"login\"\n  see \"Welcome\"\n")
	broken := write("broken.probe", "test \"broken\"\n  frobnicate the widget\n")

	plain, err := lintOutput(t, warns, clean)
	if err != nil {
		t.Fatalf("without --strict: %v", err)
	}

	if err := lintCmd.Flags().Set("strict", "true"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lintCmd.Flags().Set("strict", "false") })

	out, err := lintOutput(t, warns, clean)
	if err == nil || err.Error() != "1 file(s) have warnings (--strict)" {
		t.Errorf("a warning with --strict: err = %v", err)
	}
	if want := strings.TrimSuffix(plain, "  All files valid.\n"); want == plain || out != want {
		t.Errorf("the findings differ or the output calls the files valid:\n%s\nwithout --strict:\n%s", out, plain)
	}
	if out, err := lintOutput(t, clean); err != nil || !strings.Contains(out, "All files valid.") {
		t.Errorf("a clean file with --strict: err = %v\n%s", err, out)
	}
	if _, err := lintOutput(t, warns, broken); err == nil || err.Error() != "1 file(s) have errors" {
		t.Errorf("an error with --strict: err = %v", err)
	}
}
