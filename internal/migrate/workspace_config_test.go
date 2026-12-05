package migrate

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// convertWorkspace migrates a Maestro workspace written from files and returns the output folder and the report.
func convertWorkspace(t *testing.T, files map[string]string) (out string, rep Report) {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, files)
	found, err := DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	out = t.TempDir()
	rep = Migrate(found, out, config.Default())
	if rep.Failed != 0 {
		t.Fatalf("failures: %+v", rep.Files)
	}
	return out, rep
}

const wsFlow = "appId: com.example.app\n---\n- tapOn: \"Go\"\n"

// Each key of Maestro's config.yaml becomes its probe.yaml key, or one note that names it: none is dropped without a word.
func TestWorkspaceConfigKeysBecomeProbeYAML(t *testing.T) {
	tests := []struct {
		name      string
		config    string
		flows     []string // extra flow files (flow.yaml is always there)
		yaml      []string // text the probe.yaml holds
		notes     []string // text of the notes, one each, in order
		notYAML   []string // text the probe.yaml block must not hold
		noteCount int
	}{
		{
			name:   "flows globs become tests.include, .yaml globs become .probe",
			config: "flows:\n  - \"*\"\n  - \"smoke/*.yaml\"\n  - \"!smoke/skip.yml\"\n",
			flows:  []string{"smoke/a.yaml", "smoke/skip.yml"},
			yaml:   []string{"tests:\n  include:\n    - '*'\n    - smoke/*.probe\n    - '!smoke/skip.probe'\n"},
		},
		{
			name:   "only exclusions get the default star in front",
			config: "flows:\n  - \"!skip.yaml\"\n",
			flows:  []string{"skip.yaml"},
			yaml:   []string{"include:\n    - '*'\n    - '!skip.probe'\n"},
		},
		{
			name:    "no flows key writes no tests.include",
			config:  "includeTags: [smoke]\n",
			yaml:    []string{"defaults:\n  include_tags:\n    - smoke\n"},
			notYAML: []string{"include:\n    -", "tests:"},
		},
		{
			name:   "tags become defaults.include_tags and exclude_tags",
			config: "includeTags: [smoke, auth]\nexcludeTags: [wip]\n",
			yaml:   []string{"include_tags:\n    - smoke\n    - auth\n", "exclude_tags:\n    - wip\n"},
		},
		{
			name:   "executionOrder becomes tests.execution_order and continue_on_failure",
			config: "executionOrder:\n  continueOnFailure: false\n  flowsOrder:\n    - flow\n",
			yaml:   []string{"execution_order:\n    - flow\n", "continue_on_failure: false\n"},
		},
		{
			name:    "continueOnFailure alone, true, is written as set",
			config:  "executionOrder:\n  continueOnFailure: true\n",
			yaml:    []string{"continue_on_failure: true\n"},
			notYAML: []string{"execution_order"},
		},
		{
			name:    "no continueOnFailure writes none (the default is the same)",
			config:  "executionOrder:\n  flowsOrder: [flow]\n",
			yaml:    []string{"execution_order:\n    - flow\n"},
			notYAML: []string{"continue_on_failure"},
		},
		{
			name:   "testOutputDir becomes reports_folder",
			config: "testOutputDir: build/maestro-results\n",
			yaml:   []string{"reports_folder: build/maestro-results\n"},
		},
		{
			name:   "a flow name in flowsOrder becomes its file",
			config: "executionOrder:\n  flowsOrder:\n    - Sign up\n",
			flows:  nil,
			yaml:   []string{"execution_order:\n    - flow\n"},
			notes:  []string{`flowsOrder entry "Sign up" is a flow name: written as the file "flow"`},
		},
		{
			name:   "a flowsOrder entry that matches no flow is kept and noted",
			config: "executionOrder:\n  flowsOrder:\n    - ghost\n",
			yaml:   []string{"execution_order:\n    - ghost\n"},
			notes:  []string{`flowsOrder entry "ghost" matches no converted flow`},
		},
		{
			name:   "an appId of the config stands in when the flows set none",
			config: "appId: com.example.cfg\n",
			yaml:   []string{"project:\n  app: com.example.cfg\n"},
			flows:  nil,
		},
		{
			name: "every platform, cloud and unknown key is noted by name",
			config: "platform:\n  ios:\n    disableAnimations: true\n    snapshotKeyHonorModalViews: false\n  android:\n    disableAnimations: true\n" +
				"baselineBranch: main\nnotifications:\n  email:\n    enabled: true\n    recipients: [a@example.com]\n  slack:\n    endpoint: https://example.com/hook\nmystery: 1\n",
			notes: []string{
				"config.yaml baselineBranch was not converted", "config.yaml mystery was not converted: not a key probe knows",
				"config.yaml notifications.email.enabled was not converted", "config.yaml notifications.email.recipients was not converted",
				"config.yaml notifications.slack.endpoint was not converted", "config.yaml platform.android.disableAnimations was not converted",
				"config.yaml platform.ios.disableAnimations was not converted", "config.yaml platform.ios.snapshotKeyHonorModalViews was not converted",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{"config.yaml": tt.config, "flow.yaml": "appId: com.example.app\nname: Sign up\n---\n- tapOn: \"Go\"\n"}
			if tt.name == "an appId of the config stands in when the flows set none" {
				files["flow.yaml"] = "---\n- tapOn: \"Go\"\n"
			}
			for _, f := range tt.flows {
				files[f] = wsFlow
			}
			out, rep := convertWorkspace(t, files)
			b, err := os.ReadFile(filepath.Join(out, "probe.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.yaml {
				if !strings.Contains(string(b), want) {
					t.Errorf("probe.yaml lacks %q:\n%s", want, b)
				}
			}
			for _, bad := range tt.notYAML {
				if strings.Contains(string(b), bad) {
					t.Errorf("probe.yaml holds %q:\n%s", bad, b)
				}
			}
			if len(rep.Notes) != len(tt.notes) {
				t.Fatalf("notes = %q, want %d of them", rep.Notes, len(tt.notes))
			}
			for i, want := range tt.notes {
				if !strings.Contains(rep.Notes[i], want) {
					t.Errorf("note %d = %q, want it to hold %q", i, rep.Notes[i], want)
				}
			}
			// The file is valid probe.yaml: it loads, and its tests block is what the runner reads.
			if _, err := config.LoadFile(filepath.Join(out, "probe.yaml")); err != nil {
				t.Errorf("the written probe.yaml does not load: %v\n%s", err, b)
			}
		})
	}
}

// The converted tree, read with the written probe.yaml, runs the files Maestro's config.yaml selects and in its order: the flows the
// workspace selects, converted, equal what `probe test` collects with tests.include; and flowsOrder equals tests.execution_order.
func TestWorkspaceRoundTripSelectsAndOrdersLikeMaestro(t *testing.T) {
	configYAML := "flows:\n  - \"auth/**\"\n  - \"login.yaml\"\n  - \"!auth/wip/**\"\n  - \"!auth/skip.yaml\"\nexecutionOrder:\n  continueOnFailure: false\n  flowsOrder:\n    - login\n    - mfa\n"
	files := map[string]string{
		"config.yaml": configYAML, "login.yaml": wsFlow, "other.yaml": wsFlow, "auth/a.yaml": wsFlow, "auth/deep/mfa.yaml": wsFlow,
		"auth/wip/w.yaml": wsFlow, "auth/skip.yaml": wsFlow, "data/fixture.yaml": "users:\n  - bob\n",
	}
	root := t.TempDir()
	writeTree(t, root, files)
	ws, ok, err := LoadWorkspace(root)
	if err != nil || !ok {
		t.Fatalf("workspace: %v %v", ok, err)
	}
	selected, err := ws.Select()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, f := range selected {
		want = append(want, flowPath(f))
	}
	sort.Strings(want)

	out := t.TempDir()
	found, err := DiscoverYAMLFiles([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	if rep := Migrate(found, out, config.Default()); rep.Failed != 0 {
		t.Fatalf("failures: %+v", rep.Files)
	}
	cfg, err := config.LoadFile(filepath.Join(out, "probe.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	collected, err := runner.CollectFilesGlob([]string{out}, cfg.Tests.Include)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range collected {
		r, _ := filepath.Rel(out, f)
		got = append(got, strings.TrimSuffix(filepath.ToSlash(r), ".probe"))
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("probe collects %q, Maestro selects %q", got, want)
	}
	if want := []string{"auth/a", "auth/deep/mfa", "login"}; !reflect.DeepEqual(got, want) {
		t.Errorf("selected = %q, want %q", got, want)
	}

	ord := runner.OrderFiles(collected, cfg.Tests.ExecutionOrder)
	var first []string
	for _, f := range ord.Files[:ord.Ordered] {
		r, _ := filepath.Rel(out, f)
		first = append(first, strings.TrimSuffix(filepath.ToSlash(r), ".probe"))
	}
	if !reflect.DeepEqual(first, []string{"login", "auth/deep/mfa"}) || len(ord.Unmatched) != 0 {
		t.Errorf("ordered files = %q, unmatched %q", first, ord.Unmatched)
	}
	if cfg.Tests.ContinueOnFailure == nil || *cfg.Tests.ContinueOnFailure {
		t.Errorf("continue_on_failure = %v, want false", cfg.Tests.ContinueOnFailure)
	}
}
