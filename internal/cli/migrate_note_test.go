package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runMigrateMaestroCapture runs `probe migrate maestro <src>` and returns what it printed on stdout.
func runMigrateMaestroCapture(t *testing.T, src, out string) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	migrateMaestroCmd.Flags().Set("output", out)
	runErr := migrateMaestroCmd.RunE(migrateMaestroCmd, []string{src})
	migrateMaestroCmd.Flags().Set("output", "")
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	_ = runErr
	return string(b)
}

// The implicit-wait note shows when something converted, and stays away when every file failed.
func TestMigrateMaestro_ImplicitWaitNote(t *testing.T) {
	const note = "--implicit-wait"
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"converted", "- launchApp\n- tapOn: \"Go\"\n", true},
		{"converted with TODOs", "- launchApp\n- evalScript: foo()\n", true},
		{"all failed", "- tapOn: [unclosed\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src, out := t.TempDir(), t.TempDir()
			if err := os.WriteFile(filepath.Join(src, "f.yaml"), []byte(c.body), 0o644); err != nil {
				t.Fatal(err)
			}
			got := strings.Contains(runMigrateMaestroCapture(t, src, out), note)
			if got != c.want {
				t.Errorf("note shown = %v, want %v", got, c.want)
			}
		})
	}
}
