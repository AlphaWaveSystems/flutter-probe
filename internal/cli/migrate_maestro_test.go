package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `probe migrate maestro` turns a runFlow helper into a recipe file and the caller `use`s it.
func TestMigrateMaestro_RunFlowBecomesRecipe(t *testing.T) {
	src := t.TempDir()
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "helpers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "helpers", "login.yaml"), []byte("- tapOn: \"Login\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.yaml"), []byte("- launchApp\n- runFlow: helpers/login.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := migrateMaestroCmd.Flags().Set("output", out); err != nil {
		t.Fatal(err)
	}
	defer migrateMaestroCmd.Flags().Set("output", "")
	if err := migrateMaestroCmd.RunE(migrateMaestroCmd, []string{src}); err != nil {
		t.Fatal(err)
	}
	helper, err := os.ReadFile(filepath.Join(out, "helpers", "login.probe"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(helper), `recipe "flow login"`) {
		t.Errorf("the helper must be a recipe:\n%s", helper)
	}
	main, _ := os.ReadFile(filepath.Join(out, "main.probe"))
	if !strings.Contains(string(main), `use "helpers/login.probe"`) {
		t.Errorf("the caller must use the recipe file:\n%s", main)
	}
}
