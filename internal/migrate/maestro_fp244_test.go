package migrate_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-244: converter correctness. One golden case per example on the Maestro command pages
// (https://docs.maestro.dev/reference/commands-available/<command>). Every converted flow must
//   - give exactly the steps named here (a "TODO" stands for any "# TODO" line, checked by wantTodo),
//   - parse with the strict parser,
//   - pass the same lint `probe lint` runs, and
//   - hold no recipe-call accident: `open "x"` / `clear "x"` / `kill "x"` / `restart "x"` read as a call of a recipe named x.

// recipeCallAccident is a step line of a verb ProbeScript has for the app, followed by a quoted name with no `the app` between.
var recipeCallAccident = regexp.MustCompile(`^(open|clear|kill|restart|close)\s+"`)

func TestConvertYAML_MaestroDocExamplesFP244(t *testing.T) {
	const head = "appId: com.example.app\n---\n"
	cases := []struct {
		name     string
		yaml     string
		want     []string // the converted steps, in order; "TODO" stands for a "# TODO" line
		wantTodo []string // substrings, each of which must be in a TODO line
		warn     []string // substrings, each of which must be in the warnings
		noWarn   bool
	}{
		// launchApp (RC/launchapp): the default stops a running app first, so it is `restart the app`.
		{name: "launchApp", yaml: head + "- launchApp\n", want: []string{"restart the app"}, noWarn: true},
		{name: "launchApp by id of the app under test", yaml: head + "- launchApp: com.example.app\n", want: []string{"restart the app"}, noWarn: true},
		{name: "launchApp by id of another app", yaml: head + "- launchApp: com.other.app\n", want: []string{`kill the app "com.other.app"`, `open the app "com.other.app"`}, noWarn: true},
		{name: "launchApp clearState", yaml: head + "- launchApp:\n    clearState: true\n", want: []string{"clear app data"}, noWarn: true},
		{name: "launchApp stopApp false", yaml: head + "- launchApp:\n    stopApp: false\n", want: []string{"open the app"}, noWarn: true},
		{
			name: "launchApp permissions: all deny, one unset",
			yaml: head + "- launchApp:\n    permissions:\n      all: deny\n      notifications: unset\n",
			want: []string{"revoke all permissions", `unset permission "notifications"`, "restart the app"}, noWarn: true,
		},

		// stopApp, killApp, clearState (RC/stopapp, RC/killapp, RC/clearstate)
		{name: "stopApp", yaml: head + "- stopApp\n", want: []string{"kill the app"}, noWarn: true},
		{name: "stopApp of another app", yaml: head + "- stopApp: com.other.app\n", want: []string{`kill the app "com.other.app"`}, noWarn: true},
		{name: "killApp", yaml: head + "- killApp\n", want: []string{"kill the app"}, noWarn: true},
		{name: "killApp of another app", yaml: head + "- killApp: com.other.app\n", want: []string{`kill the app "com.other.app"`}, noWarn: true},
		{name: "clearState", yaml: head + "- clearState\n", want: []string{"clear app data"}, noWarn: true},
		{name: "clearState of another app", yaml: head + "- clearState: com.other.app\n", want: []string{`clear app data "com.other.app"`}, noWarn: true},

		// openLink (RC/openlink)
		{name: "openLink", yaml: head + "- openLink: https://example.com\n", want: []string{`open link "https://example.com"`}, noWarn: true},
		{
			name: "openLink with options",
			yaml: head + "- openLink:\n    link: https://example.com\n    autoVerify: true\n    browser: true\n",
			want: []string{`open link "https://example.com"`}, warn: []string{"openLink"},
		},

		// repeat (RC/repeat)
		{name: "repeat times", yaml: head + "- repeat:\n    times: 3\n    commands:\n      - tapOn: Button\n      - scroll\n", want: []string{"repeat 3 times", `tap on "Button"`, "scroll down"}, noWarn: true},
		{
			name: "repeat while notVisible",
			yaml: head + "- repeat:\n    while:\n      notVisible: \"ValueX\"\n    commands:\n      - tapOn: Button\n",
			want: []string{`repeat until "ValueX" appears`, `tap on "Button"`}, warn: []string{"no times limit"},
		},
		{
			name: "repeat while notVisible with times",
			yaml: head + "- repeat:\n    times: 10\n    while:\n      notVisible: \"someElement\"\n    commands:\n      - tapOn: Button\n",
			want: []string{`repeat until "someElement" appears up to 10 times`, `tap on "Button"`}, noWarn: true,
		},
		{
			name: "repeat while a script is true is a TODO, never repeat 1 times",
			yaml: head + "- repeat:\n    while:\n      true: ${output.counter < 3}\n    commands:\n      - tapOn: Button\n- back\n",
			want: []string{"TODO", "go back"}, wantTodo: []string{"repeat while"}, warn: []string{"repeat while was not converted"},
		},

		// swipe (RC/swipe)
		{name: "swipe by direction", yaml: head + "- swipe:\n    direction: LEFT\n", want: []string{"swipe left"}, noWarn: true},
		{name: "swipe from an element", yaml: head + "- swipe:\n    from:\n      id: \"feeditem_identifier\"\n    direction: UP\n", want: []string{"swipe up on #feeditem_identifier"}, noWarn: true},
		{
			name: "swipe from a point within an element",
			yaml: head + "- swipe:\n    from:\n      text: \"Desired card text\"\n      point: \"50%, 85%\"\n    direction: LEFT\n",
			want: []string{`swipe left on "Desired card text"`}, warn: []string{"point was not preserved"},
		},
		{name: "swipe by relative coordinates", yaml: head + "- swipe:\n    start: 90%, 50%\n    end: 10%, 50%\n", want: []string{"swipe from 90%,50% to 10%,50%"}, noWarn: true},
		{name: "swipe by absolute coordinates", yaml: head + "- swipe:\n    start: 100, 200\n    end: 300, 400\n", want: []string{"swipe from 100,200 to 300,400"}, noWarn: true},
		{name: "swipe with coordinates and a duration", yaml: head + "- swipe:\n    start: 90%, 50%\n    end: 10%, 50%\n    duration: 2000\n", want: []string{"swipe from 90%,50% to 10%,50% over 2000 ms"}, noWarn: true},
		{name: "swipe with a duration", yaml: head + "- swipe:\n    direction: LEFT\n    duration: 2000\n", want: []string{"swipe left"}, warn: []string{"swipe duration"}},
		{
			name: "swipe with start and no end is a TODO, never an empty swipe",
			yaml: head + "- swipe:\n    start: 90%, 50%\n- back\n",
			want: []string{"TODO", "go back"}, wantTodo: []string{"swipe start/end"}, warn: []string{"swipe with start/end"},
		},

		// scroll (RC/scroll): the documented form takes no argument
		{name: "scroll", yaml: head + "- scroll\n", want: []string{"scroll down"}, noWarn: true},

		// takeScreenshot (RC/takescreenshot)
		{name: "takeScreenshot path", yaml: head + "- takeScreenshot:\n    path: LoginScreen\n", want: []string{`take screenshot "LoginScreen"`}, noWarn: true},
		{name: "takeScreenshot shorthand", yaml: head + "- takeScreenshot: MainScreen\n", want: []string{`take screenshot "MainScreen"`}, noWarn: true},
		{name: "takeScreenshot in a subdirectory", yaml: head + "- takeScreenshot:\n    path: checkout/PaymentScreen\n", want: []string{`take screenshot "checkout/PaymentScreen"`}, noWarn: true},
		{
			name: "takeScreenshot cropOn and label",
			yaml: head + "- takeScreenshot:\n    path: LoginScreen\n    cropOn:\n      id: LoginFormContainer\n    label: Take a screenshot of the login form\n",
			want: []string{`take screenshot "LoginScreen" of #LoginFormContainer`}, warn: []string{"takeScreenshot label was not preserved"},
		},

		// assertScreenshot (RC/assertscreenshot): path is the reference image, thresholdPercentage is the match percentage
		{name: "assertScreenshot shorthand", yaml: head + "- assertScreenshot: splash.png\n", want: []string{`compare screenshot "splash" against "splash.png" within 95 percent`}, noWarn: true},
		{
			name: "assertScreenshot path, cropOn and threshold",
			yaml: head + "- assertScreenshot:\n    path: screen.png\n    cropOn:\n      id: banner\n    thresholdPercentage: 98\n",
			want: []string{`compare screenshot "screen" of #banner against "screen.png" within 98 percent`}, noWarn: true,
		},
		{
			name: "assertScreenshot threshold from a variable",
			yaml: "appId: com.example.app\nenv:\n  THRESHOLD_PERCENTAGE: 80\n---\n- assertScreenshot:\n    path: ./screenshot.png\n    thresholdPercentage: ${THRESHOLD_PERCENTAGE}\n",
			want: []string{`compare screenshot "screenshot" against "screenshot.png" within 95 percent`}, warn: []string{"thresholdPercentage ${THRESHOLD_PERCENTAGE} is not a number"},
		},

		// setAirplaneMode (RC/setairplanemode): the value is enabled or disabled
		{name: "setAirplaneMode enabled", yaml: head + "- setAirplaneMode: enabled\n", want: []string{"set airplane mode on"}, noWarn: true},
		{name: "setAirplaneMode disabled", yaml: head + "- setAirplaneMode: disabled\n", want: []string{"set airplane mode off"}, noWarn: true},

		// setPermissions (RC/setpermissions)
		{name: "setPermissions all allow", yaml: head + "- setPermissions:\n    permissions:\n      all: allow\n", want: []string{"grant all permissions"}, noWarn: true},
		{name: "setPermissions all deny", yaml: head + "- setPermissions:\n    permissions:\n      all: deny\n", want: []string{"revoke all permissions"}, noWarn: true},
		{
			name: "setPermissions for another app is not applied to the app under test",
			yaml: head + "- setPermissions:\n    appId: com.other.app\n    permissions:\n      camera: allow\n      notifications: deny\n- back\n",
			want: []string{"TODO", "go back"}, wantTodo: []string{"com.other.app"}, warn: []string{"another app"},
		},
		{
			name: "setPermissions of the app under test",
			yaml: head + "- setPermissions:\n    appId: com.example.app\n    permissions:\n      camera: allow\n      notifications: deny\n",
			want: []string{`allow permission "camera"`, `deny permission "notifications"`}, noWarn: true,
		},

		// retry (RC/retry): maxRetries counts the repeats after the first run (default 1, at most 3), `retry N times` counts every attempt
		{
			name: "retry maxRetries 3",
			yaml: head + "- retry:\n    maxRetries: 3\n    commands:\n      - tapOn:\n          id: 'button_that_might_not_be_here_yet'\n",
			want: []string{"retry 4 times", "tap on #button_that_might_not_be_here_yet"}, noWarn: true,
		},
		{name: "retry default is one retry", yaml: head + "- retry:\n    commands:\n      - tapOn: Go\n", want: []string{"retry 2 times", `tap on "Go"`}, noWarn: true},
		{name: "retry 0 is a single attempt", yaml: head + "- retry:\n    maxRetries: 0\n    commands:\n      - tapOn: Go\n", want: []string{"retry 1 times", `tap on "Go"`}, noWarn: true},
		{
			name: "retry above Maestro's limit of 3 is capped as Maestro does",
			yaml: head + "- retry:\n    maxRetries: 10\n    commands:\n      - tapOn: Go\n",
			want: []string{"retry 4 times", `tap on "Go"`}, warn: []string{"limit of 3"},
		},

		// inputText of a JavaScript value (FLOW/javascript): ProbeScript has no JavaScript, so the step is a TODO
		{
			name: "inputText of a script value",
			yaml: head + "- inputText: ${output.name}\n- back\n",
			want: []string{"TODO", "go back"}, wantTodo: []string{"output.name"}, warn: []string{"JavaScript expression"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			var got, todos []string
			for _, l := range stepLines(probe) {
				if strings.HasPrefix(l, "# TODO") {
					todos = append(todos, l)
					l = "TODO"
				}
				got = append(got, l)
			}
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("steps:\n%s\nwant:\n%s\nfull output:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"), probe)
			}
			for _, w := range tc.wantTodo {
				if !strings.Contains(strings.Join(todos, "\n"), w) {
					t.Errorf("no TODO line holds %q: %v", w, todos)
				}
			}
			all := strings.Join(warnings, "\n")
			for _, w := range tc.warn {
				if !strings.Contains(all, w) {
					t.Errorf("no warning holds %q: %v", w, warnings)
				}
			}
			if tc.noWarn && len(warnings) > 0 {
				t.Errorf("unexpected warnings: %v", warnings)
			}
			assertStrictAndLint(t, probe)
		})
	}
}

// assertStrictAndLint is the acceptance of FP-244 for one converted flow: the strict parser reads it, `probe lint` finds nothing wrong, and
// no step is a recipe call that was meant as an app step.
func assertStrictAndLint(t *testing.T, probe string) {
	t.Helper()
	prog, err := parser.ParseFile(probe)
	if err != nil {
		t.Fatalf("the strict parser rejects the converted output: %v\n%s", err, probe)
	}
	for _, test := range prog.Tests {
		for _, step := range test.Body {
			if call, ok := step.(parser.RecipeCall); ok {
				t.Errorf("line %d is a recipe call (%q), not an app step:\n%s", call.Line, call.Name, probe)
			}
		}
	}
	for _, l := range stepLines(probe) {
		if recipeCallAccident.MatchString(l) {
			t.Errorf("%q reads as a recipe call:\n%s", l, probe)
		}
	}
	cfg := config.Default()
	report, err := runner.LintSource(cfg, filepath.Join(t.TempDir(), "converted.probe"), probe)
	if err != nil {
		t.Fatalf("lint: %v\n%s", err, probe)
	}
	for _, f := range append(report.Program, report.References...) {
		t.Errorf("probe lint finds line %d: %s\n%s", f.Line, f.Message, probe)
	}
}

// A nested step is converted by the same rules: a launchApp or a retry inside a retry and a repeat keeps its meaning.
func TestConvertYAML_NestedStepsFP244(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("appId: com.example.app\n---\n- retry:\n    maxRetries: 2\n    commands:\n      - openLink: https://example.com\n      - repeat:\n          times: 2\n          commands:\n            - scroll\n")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(stepLines(probe), "\n")
	want := "retry 3 times\nopen link \"https://example.com\"\nrepeat 2 times\nscroll down"
	if got != want {
		t.Errorf("steps:\n%s\nwant:\n%s", got, want)
	}
	assertStrictAndLint(t, probe)
}
