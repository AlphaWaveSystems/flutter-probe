package migrate

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"gopkg.in/yaml.v3"
)

func warnsContain(warns []string, sub string) bool {
	for _, w := range warns {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}

// FP-245: an option key the converter has no form for is named in a warning, on every command.
func TestConvertYAML_UnknownOptionKeyIsWarnedFP245(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		key  string
	}{
		{"tapOn", "- tapOn:\n    text: Go\n    bogusKey: 1\n", "bogusKey"},
		{"tapOn longPress", "- tapOn:\n    text: Go\n    longPress: true\n", "longPress"},
		{"tapOn waitToSettleTimeoutMs", "- tapOn:\n    text: Go\n    waitToSettleTimeoutMs: 500\n", "waitToSettleTimeoutMs"},
		{"tapOn retryTapIfNoChange", "- tapOn:\n    text: Go\n    retryTapIfNoChange: true\n", "retryTapIfNoChange"},
		{"longPressOn", "- longPressOn:\n    text: Go\n    x1: 1\n", "x1"},
		{"doubleTapOn", "- doubleTapOn:\n    id: go\n    x1: 1\n", "x1"},
		{"inputText", "- inputText:\n    text: hi\n    x1: 1\n", "x1"},
		{"assertVisible", "- assertVisible:\n    text: Home\n    x1: 1\n", "x1"},
		{"assertNotVisible", "- assertNotVisible:\n    text: Home\n    x1: 1\n", "x1"},
		{"scroll", "- scroll:\n    x1: 1\n", "x1"},
		{"swipe", "- swipe:\n    direction: UP\n    x1: 1\n", "x1"},
		{"back", "- back:\n    x1: 1\n", "x1"},
		{"hideKeyboard", "- hideKeyboard:\n    x1: 1\n", "x1"},
		{"waitForAnimationToEnd", "- waitForAnimationToEnd:\n    timeout: 100\n    x1: 1\n", "x1"},
		{"waitForAnimationToEnd timeout", "- waitForAnimationToEnd:\n    timeout: 100\n", "timeout"},
		{"extendedWaitUntil", "- extendedWaitUntil:\n    visible: Done\n    timeout: 5000\n    x1: 1\n", "x1"},
		{"launchApp", "- launchApp:\n    clearState: true\n    x1: 1\n", "x1"},
		{"openLink", "- openLink:\n    link: https://example.com\n    x1: 1\n", "x1"},
		{"takeScreenshot", "- takeScreenshot:\n    path: shot\n    x1: 1\n", "x1"},
		{"scrollUntilVisible", "- scrollUntilVisible:\n    element:\n      text: End\n    centerElement: true\n", "centerElement"},
		{"setLocation", "- setLocation:\n    latitude: 1\n    longitude: 2\n    x1: 1\n", "x1"},
		{"repeat", "- repeat:\n    times: 2\n    commands:\n      - back\n    x1: 1\n", "x1"},
		{"retry", "- retry:\n    maxRetries: 2\n    commands:\n      - back\n    x1: 1\n", "x1"},
		{"runFlow", "- runFlow:\n    commands:\n      - back\n    x1: 1\n", "x1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := ConvertYAML("appId: com.example\n---\n" + tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			want := `option "` + tc.key + `" is not supported`
			if tc.name == "launchApp" {
				want = "launchApp " + tc.key + " was not converted" // launchApp names its own unknown keys
			}
			if !warnsContain(warns, want) {
				t.Errorf("want a warning containing %q, got %v\n%s", want, warns, probe)
			}
		})
	}
}

// Keys the converter reads, and Maestro's own defaults, produce no option warning.
func TestConvertYAML_ConsumedOptionKeysAreNotWarnedFP245(t *testing.T) {
	cases := []struct{ name, yaml string }{
		{"tapOn text optional", "- tapOn:\n    text: Go\n    optional: true\n"},
		{"tapOn id", "- tapOn:\n    id: go\n"},
		{"tapOn longPress false is the default", "- tapOn:\n    text: Go\n    longPress: false\n"},
		{"tapOn optional false is the default", "- tapOn:\n    text: Go\n    optional: false\n"},
		{"tapOn label is a name only", "- tapOn:\n    text: Go\n    label: Press go\n"},
		{"tapOn below", "- tapOn:\n    text: Go\n    below: Email\n"},
		{"inputText text", "- inputText:\n    text: hi\n"},
		{"assertVisible enabled", "- assertVisible:\n    text: Go\n    enabled: true\n"},
		{"swipe direction", "- swipe:\n    direction: UP\n"},
		{"extendedWaitUntil visible timeout", "- extendedWaitUntil:\n    visible: Done\n    timeout: 5000\n"},
		{"launchApp clearState", "- launchApp:\n    clearState: true\n"},
		{"launchApp stopApp true is the default", "- launchApp:\n    stopApp: true\n"},
		{"launchApp stopApp false", "- launchApp:\n    stopApp: false\n"},
		{"launchApp appId of the flow's own app", "- launchApp:\n    appId: com.example\n"},
		{"scrollUntilVisible default direction", "- scrollUntilVisible:\n    element:\n      text: End\n    direction: DOWN\n"},
		{"openLink link", "- openLink:\n    link: https://example.com\n"},
		{"repeat times commands", "- repeat:\n    times: 2\n    commands:\n      - back\n"},
		{"takeScreenshot path", "- takeScreenshot:\n    path: shot\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, warns, err := ConvertYAML("appId: com.example\n---\n" + tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			if warnsContain(warns, "is not supported by ProbeScript and was ignored") {
				t.Errorf("a consumed key was reported as ignored: %v", warns)
			}
		})
	}
}

// The flow header: name, tags and the hooks are carried, env is warned about with the way to pass it, every other key is named.
func TestConvertYAML_FlowHeaderFP245(t *testing.T) {
	src := `appId: com.example.app
name: Login flow
tags:
  - smoke
  - regression
env:
  USER: alice
jsEngine: graaljs
properties:
  foo: bar
onFlowStart:
  - launchApp
  - tapOn: Skip
onFlowComplete:
  - tapOn: Logout
---
- tapOn: Login
`
	probe, warns, err := ConvertYAML(src)
	if err != nil {
		t.Fatal(err)
	}
	// The conversion takes a name from the file; ConvertYAML has none, so the hooks and the test line are checked through a file below.
	for _, key := range []string{"jsEngine", "properties"} {
		if !warnsContain(warns, `flow header: key "`+key+`" is not supported`) {
			t.Errorf("header key %s must be named in a warning, got %v", key, warns)
		}
	}
	for _, key := range []string{"appId", "name", "tags", "env", "onFlowStart", "onFlowComplete"} {
		if warnsContain(warns, `key "`+key+`"`) {
			t.Errorf("header key %s is converted and must not be reported as ignored: %v", key, warns)
		}
	}
	if !warnsContain(warns, "-e NAME=VALUE") || !warnsContain(warns, "USER") {
		t.Errorf("env must be a warning that names USER and says how to pass it (-e), got %v", warns)
	}
	for _, want := range []string{"before each test", "after each test", `tap on "Skip"`, `tap on "Logout"`} {
		if !strings.Contains(probe, want) {
			t.Errorf("missing %q in:\n%s", want, probe)
		}
	}

	dir := t.TempDir()
	in := filepath.Join(dir, "login.yaml")
	if err := os.WriteFile(in, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	text, _, _, err := ConvertFileText(in, filepath.Join(dir, "login.probe"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`test "Login flow"`, "@smoke @regression"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

// The test the ticket asks for: for every option key of every step, either the converter reads it (removing it changes the output) or the
// conversion warns about it. It is checked through ConvertYAML from the outside, on the corpus and on the samples below, so it fails if a
// new command is added whose keys are neither read nor warned.
func TestConvertYAML_NoOptionKeyIsDroppedSilentlyFP245(t *testing.T) {
	samples := []string{
		"- tapOn:\n    text: Go\n    longPress: true\n    waitToSettleTimeoutMs: 5\n    bogus: 1\n",
		"- inputText:\n    text: hi\n    bogus: 1\n",
		"- assertVisible:\n    text: Home\n    enabled: true\n    bogus: 1\n",
		"- swipe:\n    direction: UP\n    duration: 400\n    bogus: 1\n",
		"- scroll:\n    bogus: 1\n",
		"- launchApp:\n    clearState: true\n    bogus: 1\n",
		"- waitForAnimationToEnd:\n    timeout: 100\n",
		"- repeat:\n    times: 2\n    commands:\n      - tapOn:\n          text: A\n          bogus: 1\n",
		"- extendedWaitUntil:\n    visible: Done\n    timeout: 5000\n    bogus: 1\n",
		"- openLink:\n    link: https://example.com\n    bogus: 1\n",
	}
	files, _ := filepath.Glob(filepath.Join("testdata", "corpus", "*.yaml"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		samples = append(samples, string(b))
	}
	checked := 0
	for _, src := range samples {
		for _, doc := range strings.Split(src, "\n---") {
			var steps []interface{}
			if yaml.Unmarshal([]byte(doc), &steps) != nil {
				continue
			}
			for _, raw := range steps {
				step, ok := raw.(map[string]interface{})
				if !ok || len(step) != 1 {
					continue
				}
				for cmd, v := range step {
					opts, ok := v.(map[string]interface{})
					if !ok {
						continue
					}
					keys := make([]string, 0, len(opts))
					for k := range opts {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					base := "appId: com.example\n---\n"
					full := convertSingle(t, base, cmd, opts, "")
					for _, k := range keys {
						if cosmeticOptionKeys[k] {
							continue
						}
						if b, isBool := opts[k].(bool); isBool && !b {
							continue
						}
						without := convertSingle(t, base, cmd, opts, k)
						if without.probe != full.probe || strings.Join(without.warns, "|") != strings.Join(full.warns, "|") {
							checked++
							continue // read: removing it changes the output
						}
						if strings.Contains(full.probe, "# TODO") {
							continue // a step left as a TODO has its own warning
						}
						if !warnsContain(full.warns, `option "`+k+`"`) && !defaultValueOf(cmd, k, opts[k]) {
							t.Errorf("%s option %q is neither read by the converter nor warned about:\n%s\nwarnings: %v", cmd, k, full.probe, full.warns)
						}
					}
				}
			}
		}
	}
	if checked < 8 {
		t.Errorf("the check read only %d option keys; the samples no longer cover it", checked)
	}
}

type converted struct {
	probe string
	warns []string
}

// defaultValueOf reports whether a key that changes nothing holds a Maestro default (so ignoring it loses nothing).
func defaultValueOf(cmd, k string, v interface{}) bool {
	c := &converter{appID: "com.example"}
	return c.noOpOption(cmd, k, v)
}

// convertSingle converts one command with its options (leaving out the key `drop`, when set) and returns the ProbeScript and warnings.
func convertSingle(t *testing.T, header, cmd string, opts map[string]interface{}, drop string) converted {
	t.Helper()
	cp := map[string]interface{}{}
	for k, v := range deepCopyMap(opts) {
		if k != drop {
			cp[k] = v
		}
	}
	b, err := yaml.Marshal([]interface{}{map[string]interface{}{cmd: cp}})
	if err != nil {
		t.Fatal(err)
	}
	probe, warns, err := ConvertYAML(header + string(b))
	if err != nil {
		t.Fatal(err)
	}
	return converted{probe, warns}
}

// The report counts TODO steps and warning steps, and Lossy / StrictError are what --strict checks.
func TestMigrateReportCountsAndStrictFP245(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("clean.yaml", "appId: com.example\n---\n- launchApp\n- tapOn: Go\n")
	files, err := DiscoverYAMLFiles([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	clean := Migrate(files, filepath.Join(dir, "out"), config.Default())
	if clean.Lossy() || clean.StrictError() != "" || clean.TODOSteps != 0 || clean.WarningSteps != 0 {
		t.Errorf("a clean flow must not be lossy: %+v", clean)
	}

	write("lossy.yaml", "appId: com.example\njsEngine: rhino\n---\n- tapOn:\n    text: Go\n    longPress: true\n- evalScript: foo()\n")
	files, err = DiscoverYAMLFiles([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	rep := Migrate(files, filepath.Join(dir, "out2"), config.Default())
	if rep.TODOSteps < 1 || rep.WarningSteps < 2 {
		t.Errorf("want at least 1 TODO step and 2 warning steps (jsEngine, longPress), got %d and %d", rep.TODOSteps, rep.WarningSteps)
	}
	if !rep.Lossy() || !strings.Contains(rep.StrictError(), "strict:") {
		t.Errorf("a flow with losses must be lossy in strict mode: %q", rep.StrictError())
	}
	if !strings.Contains(rep.Summary(), "TODO step(s)") || !strings.Contains(rep.Summary(), "warning step(s)") {
		t.Errorf("the summary must carry the counts:\n%s", rep.Summary())
	}
	var perFile int
	for _, f := range rep.Files {
		perFile += f.WarningSteps
	}
	if perFile != rep.WarningSteps {
		t.Errorf("per-file warning counts (%d) must add up to the total (%d)", perFile, rep.WarningSteps)
	}
}

// The "export these variables" note and lint findings say nothing was lost, so they are not counted.
func TestStepWarningsIgnoresInformationalFP245(t *testing.T) {
	got := stepWarnings([]string{
		"uses Maestro env variables (A) — export them",
		"lint: line 3: something",
		`tapOn: option "x" is not supported by ProbeScript and was ignored`,
	})
	if got != 1 {
		t.Errorf("stepWarnings = %d, want 1", got)
	}
}
