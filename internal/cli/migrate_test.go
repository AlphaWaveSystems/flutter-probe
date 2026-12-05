package cli

import (
	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestDiscoverYAMLFiles_Recursive covers the G-3 fix: real Maestro suites
// commonly organize flows into subdirectories (the social app's own real
// 76-flow suite is laid out exactly this way — flows/auth/, flows/settings/,
// etc.) — a single-level os.ReadDir here used to silently report "No
// Maestro YAML files found" for any project organized that way, rather than
// erroring or partially converting.
func TestDiscoverYAMLFiles_Recursive(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "top.yaml"), "- launchApp\n")
	mustWriteFile(t, filepath.Join(root, "auth", "login.yaml"), "- launchApp\n")
	mustWriteFile(t, filepath.Join(root, "settings", "logout.yaml"), "- launchApp\n")
	mustWriteFile(t, filepath.Join(root, "auth", "nested", "reset-password.yaml"), "- launchApp\n")

	files, err := migrate.DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatalf("discoverYAMLFiles: %v", err)
	}
	if len(files) != 4 {
		t.Fatalf("expected 4 files discovered, got %d: %+v", len(files), files)
	}
}

// TestDiscoverYAMLFiles_PreservesRelativeDir covers the companion fix:
// output paths mirror the source subdirectory instead of flattening
// everything into one directory, so two files with the same base name in
// different subdirectories (a real, plausible layout — different features
// each having their own "login.yaml", say) don't collide.
func TestDiscoverYAMLFiles_PreservesRelativeDir(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "auth", "login.yaml"), "- launchApp\n")
	mustWriteFile(t, filepath.Join(root, "settings", "login.yaml"), "- launchApp\n")

	files, err := migrate.DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatalf("discoverYAMLFiles: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d: %+v", len(files), files)
	}

	relDirs := make([]string, len(files))
	for i, f := range files {
		relDirs[i] = f.RelDir
	}
	sort.Strings(relDirs)
	want := []string{"auth", "settings"}
	for i := range want {
		if relDirs[i] != want[i] {
			t.Errorf("relDirs: got %v, want %v", relDirs, want)
			break
		}
	}
}

// TestDiscoverYAMLFiles_SingleFile covers passing a bare file path (not a
// directory) — the pre-existing, still-supported usage.
func TestDiscoverYAMLFiles_SingleFile(t *testing.T) {
	root := t.TempDir()
	yamlPath := filepath.Join(root, "solo.yaml")
	mustWriteFile(t, yamlPath, "- launchApp\n")

	files, err := migrate.DiscoverYAMLFiles([]string{yamlPath})
	if err != nil {
		t.Fatalf("discoverYAMLFiles: %v", err)
	}
	if len(files) != 1 || files[0].Path != yamlPath {
		t.Fatalf("expected exactly the given file, got %+v", files)
	}
}

// TestDiscoverYAMLFiles_IgnoresNonYAML confirms the recursive walk still
// only picks up .yaml/.yml files, not every file in the tree.
func TestDiscoverYAMLFiles_IgnoresNonYAML(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "flow.yaml"), "- launchApp\n")
	mustWriteFile(t, filepath.Join(root, "README.md"), "# not a flow\n")
	mustWriteFile(t, filepath.Join(root, "screenshots", "shot.png"), "not really a png")

	files, err := migrate.DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatalf("discoverYAMLFiles: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("expected exactly 1 YAML file, got %d: %+v", len(files), files)
	}
}

func mustWriteFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// FP-245: --strict fails when a step was lost or approximated, and still writes the files; without it the same flow exits zero.
func TestMigrateMaestroStrictFP245(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	flow := filepath.Join(src, "lossy.yaml")
	mustWriteFile(t, flow, "appId: com.example\n---\n- launchApp\n- tapOn:\n    text: Go\n    longPress: true\n")
	run := func(strict string) error {
		migrateMaestroCmd.Flags().Set("output", out)
		migrateMaestroCmd.Flags().Set("strict", strict)
		defer migrateMaestroCmd.Flags().Set("strict", "false")
		return migrateMaestroCmd.RunE(migrateMaestroCmd, []string{flow})
	}
	if err := run("false"); err != nil {
		t.Fatalf("without --strict the flow must convert with exit zero: %v", err)
	}
	err := run("true")
	if err == nil || !strings.Contains(err.Error(), "strict:") || !strings.Contains(err.Error(), "1 warning step") {
		t.Fatalf("--strict must fail with the counts, got %v", err)
	}
	if _, serr := os.Stat(filepath.Join(out, "lossy.probe")); serr != nil {
		t.Errorf("--strict still writes the converted file: %v", serr)
	}

	clean := filepath.Join(src, "clean.yaml")
	mustWriteFile(t, clean, "appId: com.example\n---\n- launchApp\n- tapOn: Go\n")
	migrateMaestroCmd.Flags().Set("strict", "true")
	defer migrateMaestroCmd.Flags().Set("strict", "false")
	if err := migrateMaestroCmd.RunE(migrateMaestroCmd, []string{clean}); err != nil {
		t.Errorf("--strict must pass for a flow that converts without loss: %v", err)
	}
}
