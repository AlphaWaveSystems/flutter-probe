package migrate

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func checksums(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			out[p] = sha256.Sum256(b)
		}
		return nil
	})
	return out
}

const wsConfig = `flows:
  - "smoke/*"
  - "login.yaml"
  - "**/*.yaml"
  - "!wip/*"
includeTags: [smoke]
excludeTags: [slow]
executionOrder:
  continueOnFailure: false
  flowsOrder:
    - login
onFlowStart:
  - launchApp
onFlowComplete:
  - stopApp
`

func wsFiles() map[string]string {
	flow := "appId: com.example.app\n---\n- tapOn: \"Go\"\n"
	return map[string]string{
		"config.yaml":       wsConfig,
		"login.yaml":        "appId: com.example.app\nname: Login works\ntags:\n  - smoke\n  - slow\n---\n- tapOn: \"Login\"\n",
		"smoke/a.yaml":      flow,
		"smoke/b.yml":       flow,
		"deep/c.yaml":       flow,
		"wip/d.yaml":        flow,
		"data/fixture.yaml": "users:\n  - bob\n",
		"notes.txt":         "not yaml",
		"sub/helper.yaml":   "appId: com.example.app\n---\n- tapOn: \"Helper\"\n",
		"smoke/uses.yaml":   "appId: com.example.app\n---\n- runFlow: ../sub/helper.yaml\n",
	}
}

func relPaths(root string, files []YAMLFile) []string {
	var out []string
	for _, f := range files {
		r, _ := filepath.Rel(root, f.Path)
		out = append(out, filepath.ToSlash(r))
	}
	sort.Strings(out)
	return out
}

func TestWorkspaceSelectsTheFlowsMaestroWouldRun(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, wsFiles())
	files, err := DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(relPaths(root, files), ",")
	// config.yaml, the wip exclusion, non-flow YAML and non-YAML files are out; the helper that
	// smoke/uses.yaml pulls in with runFlow comes along.
	want := "deep/c.yaml,login.yaml,smoke/a.yaml,smoke/b.yml,smoke/uses.yaml,sub/helper.yaml"
	if got != want {
		t.Errorf("selected flows\n got %s\nwant %s", got, want)
	}
	for _, f := range files {
		if f.Workspace == nil {
			t.Errorf("%s has no Workspace", f.Path)
		}
	}
}

func TestWorkspaceDefaultGlobIsTopLevelOnly(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"config.yaml":  "includeTags: [a]\n",
		"one.yaml":     "appId: x\n---\n- tapOn: \"A\"\n",
		"sub/two.yaml": "appId: x\n---\n- tapOn: \"B\"\n",
	})
	files, err := DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(relPaths(root, files), ","); got != "one.yaml" {
		t.Errorf("got %s, want one.yaml", got)
	}
}

func TestWorkspaceMigrationHooksTagsProbeYAMLAndOriginalsUntouched(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, wsFiles())
	before := checksums(t, root)
	files, err := DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	rep := Migrate(files, out, config.Default())
	if rep.Failed != 0 {
		t.Fatalf("failures: %+v", rep.Files)
	}
	login, err := os.ReadFile(filepath.Join(out, ".", "login.probe"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(login)
	for _, want := range []string{"before each test\n", "after each test\n", `test "Login works"`, "@smoke @slow"} {
		if !strings.Contains(s, want) {
			t.Errorf("login.probe lacks %q:\n%s", want, s)
		}
	}
	if strings.Index(s, "before each test") > strings.Index(s, "test \"Login works\"") {
		t.Error("hooks must come before the test")
	}
	// The helper is a recipe: no hooks, no test.
	helper, err := os.ReadFile(filepath.Join(out, "sub", "helper.probe"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(helper), "before each test") {
		t.Errorf("recipe got hooks:\n%s", helper)
	}
	py, err := os.ReadFile(filepath.Join(out, "probe.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"app: com.example.app", "include_tags:\n    - smoke", "exclude_tags:\n    - slow", "execution_order:\n    - login", "continue_on_failure: false", "- '!wip/*'"} {
		if !strings.Contains(string(py), want) {
			t.Errorf("probe.yaml lacks %q:\n%s", want, py)
		}
	}
	if len(rep.Notes) != 0 {
		t.Errorf("every key of this config converts, notes = %v", rep.Notes)
	}
	after := checksums(t, root)
	for p, sum := range before {
		if after[p] != sum {
			t.Errorf("original %s changed", p)
		}
	}
	if len(after) != len(before) {
		t.Errorf("files added to the source tree: %d -> %d", len(before), len(after))
	}
}

func TestWorkspaceNeverOverwritesProbeYAML(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, wsFiles())
	files, _ := DiscoverYAMLFiles([]string{root})
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "probe.yaml"), []byte("mine: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Migrate(files, out, config.Default())
	b, _ := os.ReadFile(filepath.Join(out, "probe.yaml"))
	if string(b) != "mine: true\n" {
		t.Errorf("probe.yaml overwritten: %s", b)
	}
	if !strings.Contains(strings.Join(rep.Notes, "|"), "already exists") {
		t.Errorf("notes = %v", rep.Notes)
	}
}

func TestWorkspaceDryRunWritesNothing(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, wsFiles())
	files, _ := DiscoverYAMLFiles([]string{root})
	out := t.TempDir()
	rep := MigrateWith(files, out, config.Default(), true)
	if rep.ProbeYAML == "" {
		t.Error("dry run should carry the probe.yaml text")
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("dry run wrote %d entries", len(entries))
	}
}

func TestPlainDirectorySkipsNonFlowYAML(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"a.yaml":    "appId: x\n---\n- tapOn: \"A\"\n",
		"data.yaml": "users:\n  - bob\n",
		"list.yaml": "- tapOn: \"L\"\n",
	})
	files, err := DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(relPaths(root, files), ","); got != "a.yaml,list.yaml" {
		t.Errorf("got %s", got)
	}
}

func TestGlobRegexp(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"*", "a.yaml", true},
		{"*", "sub/a.yaml", false},
		{"**/*.yaml", "a.yaml", true},
		{"**/*.yaml", "x/y/a.yaml", true},
		{"sub", "sub/a.yaml", true},
		{"sub", "sub/deeper/a.yaml", false},
		{"sub/*.yml", "sub/a.yaml", false},
		{"./sub/*", "sub/a.yaml", true},
		{"a?.yaml", "ab.yaml", true},
		{"a?.yaml", "a/.yaml", false},
	}
	for _, c := range cases {
		if got := globRegexp(c.glob).MatchString(c.path); got != c.want {
			t.Errorf("glob %q on %q = %v, want %v", c.glob, c.path, got, c.want)
		}
	}
}
