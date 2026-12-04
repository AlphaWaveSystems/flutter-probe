package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

func TestMigrateReport(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ok.yaml", "- launchApp\n- tapOn: \"Go\"\n")
	write("todo.yaml", "- launchApp\n- evalScript: foo()\n")
	write("bad.yaml", "- tapOn: [unclosed\n")
	files, err := DiscoverYAMLFiles([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	rep := Migrate(files, out, config.Default())
	if rep.Converted != 1 || rep.WithTODOs != 1 || rep.Failed != 1 || !rep.Failures() {
		t.Fatalf("counts: %+v", rep)
	}
	if rep.Categories["evalscript"] != 1 {
		t.Errorf("categories: %v", rep.Categories)
	}
	sum := rep.Summary()
	for _, want := range []string{"FAILED", "converted with 1 TODO", "1 converted, 1 converted with TODOs, 1 failed (of 3)", "evalscript"} {
		if !strings.Contains(sum, want) {
			t.Errorf("summary lacks %q:\n%s", want, sum)
		}
	}
	path := filepath.Join(t.TempDir(), "r.json")
	if err := rep.WriteJSON(path); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), `"converted_with_todos": 1`) {
		t.Errorf("json: %s", data)
	}
}

func TestMigrateReportLintErrorFailsFile(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	// a runFlow target that is not part of the run leaves a `use` the lint cannot resolve
	if err := os.WriteFile(filepath.Join(src, "m.yaml"), []byte("- runFlow: missing/none.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _ := DiscoverYAMLFiles([]string{src})
	rep := Migrate(files, out, config.Default())
	if rep.Converted != 0 {
		t.Fatalf("a flow with a dangling runFlow must not count as clean: %+v", rep)
	}
}

func TestCategory(t *testing.T) {
	for in, want := range map[string]string{
		"# TODO: runScript x.js runs JavaScript": "runscript",
		"# TODO: 'foo' unsupported":              "foo",
		"# TODO":                                 "other",
	} {
		if got := category(in); got != want {
			t.Errorf("category(%q)=%q want %q", in, got, want)
		}
	}
}

// Only a comment line counts as a TODO: step text that merely contains the marker does not.
func TestMigrateReportCountsOnlyCommentTODOs(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "t.yaml"), []byte("- launchApp\n- tapOn: \"press # TODO now\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _ := DiscoverYAMLFiles([]string{src})
	rep := Migrate(files, out, config.Default())
	if rep.Files[0].TODOs != 0 || rep.Converted != 1 {
		t.Fatalf("text containing the marker is not a TODO: %+v", rep.Files[0])
	}
}
