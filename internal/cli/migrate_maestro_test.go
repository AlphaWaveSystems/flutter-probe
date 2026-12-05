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

// A file that fails to convert makes the command exit non-zero, and --report writes the JSON.
func TestMigrateMaestro_ExitCodeAndReport(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	report := filepath.Join(t.TempDir(), "report.json")
	good := filepath.Join(src, "good.yaml")
	if err := os.WriteFile(good, []byte("- launchApp\n- tapOn: \"Go\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func() error {
		migrateMaestroCmd.Flags().Set("output", out)
		migrateMaestroCmd.Flags().Set("report", report)
		defer migrateMaestroCmd.Flags().Set("output", "")
		defer migrateMaestroCmd.Flags().Set("report", "")
		return migrateMaestroCmd.RunE(migrateMaestroCmd, []string{src})
	}
	if err := run(); err != nil {
		t.Fatalf("all files converted: want exit 0, got %v", err)
	}
	data, err := os.ReadFile(report)
	if err != nil || !strings.Contains(string(data), `"converted": 1`) {
		t.Fatalf("report: %v\n%s", err, data)
	}
	if err := os.WriteFile(filepath.Join(src, "bad.yaml"), []byte("- tapOn: [unclosed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "1 of 2 file(s) failed") {
		t.Fatalf("a failed file must give a non-zero exit, got %v", err)
	}
	data, _ = os.ReadFile(report)
	if !strings.Contains(string(data), `"failed": 1`) {
		t.Errorf("report must count the failure:\n%s", data)
	}
}

// FP-234: --format annotations (experimental) writes annotated Dart, marks the steps with no annotation form as TODO comments, and rejects
// an unknown format before anything is converted.
func TestMigrateMaestro_FormatAnnotations(t *testing.T) {
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "lib")
	// The point tap is written as TapAt since FP-242; hideKeyboard is the step the migrator still has no mapping for.
	flow := "- launchApp\n- tapOn: \"Go\"\n- tapOn:\n    point: \"50%,50%\"\n- hideKeyboard\n"
	if err := os.WriteFile(filepath.Join(src, "go-flow.yaml"), []byte(flow), 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(name, v string) { migrateMaestroCmd.Flags().Set(name, v) }
	reset := func() { set("output", ""); set("format", "probe") }
	defer reset()

	set("output", out)
	set("format", "dart")
	if err := migrateMaestroCmd.RunE(migrateMaestroCmd, []string{src}); err == nil || !strings.Contains(err.Error(), "unknown --format") {
		t.Fatalf("an unknown format must be refused, got %v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("nothing may be written for an unknown format")
	}

	set("format", "annotations")
	if err := migrateMaestroCmd.RunE(migrateMaestroCmd, []string{src}); err != nil {
		t.Fatal(err)
	}
	dart, err := os.ReadFile(filepath.Join(out, "go_flow.dart"))
	if err != nil {
		t.Fatalf("the Dart file must be written: %v", err)
	}
	for _, want := range []string{"@ProbeSuite(", "Tap(text: 'Go')", "TapAt(ScreenPoint.percent(50.0, 50.0))", "// TODO(migrate): close keyboard", "class GoFlow {}"} {
		if !strings.Contains(string(dart), want) {
			t.Errorf("missing %q in:\n%s", want, dart)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "go-flow.probe")); err == nil {
		t.Error("no .probe file is written with --format annotations")
	}
}

// The help says the format is experimental and names the build step.
func TestMigrateMaestro_FormatFlagIsDocumentedAsExperimental(t *testing.T) {
	f := migrateMaestroCmd.Flags().Lookup("format")
	if f == nil || f.DefValue != "probe" {
		t.Fatalf("--format must exist and default to probe: %+v", f)
	}
	for _, text := range []string{f.Usage, migrateMaestroCmd.Long} {
		if !strings.Contains(text, "experimental") {
			t.Errorf("help must say experimental: %q", text)
		}
	}
	if !strings.Contains(migrateMaestroCmd.Long, "dart run build_runner build") || !strings.Contains(migrateMaestroCmd.Long, "TODO(migrate)") {
		t.Errorf("the long help must name the build step and the TODO comments:\n%s", migrateMaestroCmd.Long)
	}
}
