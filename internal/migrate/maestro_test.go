package migrate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestConvertYAML_LoginFlow(t *testing.T) {
	yaml := `appId: com.example.app
---
- launchApp
- tapOn: "Sign In"
- tapOn: "Email"
- inputText: "user@test.com"
- tapOn: "Password"
- inputText: "pass123"
- tapOn: "Continue"
- assertVisible: "Dashboard"
`
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if len(warnings) > 0 {
		t.Logf("warnings: %v", warnings)
	}

	assertContains(t, probe, "restart the app")
	assertContains(t, probe, `tap on "Sign In"`)
	assertContains(t, probe, `type "user@test.com"`)
	assertContains(t, probe, `see "Dashboard"`)
}

func TestConvertYAML_Assertions(t *testing.T) {
	yaml := `---
- assertVisible: "Welcome"
- assertNotVisible: "Loading"
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, `see "Welcome"`)
	assertContains(t, probe, `don't see "Loading"`)
}

func TestConvertYAML_Navigation(t *testing.T) {
	yaml := `---
- back
- scroll
- swipe:
    direction: UP
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "go back")
	assertContains(t, probe, "scroll")
	assertContains(t, probe, "swipe up")
}

func TestConvertYAML_Screenshot(t *testing.T) {
	yaml := `---
- launchApp
- takeScreenshot: "home_screen"
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "take screenshot")
	assertContains(t, probe, "home_screen")
}

func TestConvertYAML_Wait(t *testing.T) {
	yaml := `---
- waitForAnimationToEnd
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "wait for idle")
}

func TestConvertYAML_LongPress(t *testing.T) {
	yaml := `---
- longPressOn: "Delete"
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "long press on")
}

func TestConvertYAML_EmptyFlow(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("---\n")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	// Should produce a minimal test block
	if probe == "" {
		t.Error("expected non-empty output")
	}
}

func TestConvertYAML_UnknownCommand_GeneratesComment(t *testing.T) {
	yaml := `---
- unknownFutureCommand: "value"
`
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "# TODO")
	if len(warnings) == 0 {
		t.Error("expected warnings for unknown command")
	}
}

// ---- G-3: 2.x syntax hardening ----
//
// The four commands named in the roadmap (setPermissions, relativePoint,
// retry, assertScreenshot) turned out not to appear anywhere in
// a real-world 76-flow Maestro suite — the actual, evidence-based gaps found
// by running the converter against that corpus were extendedWaitUntil (341
// uses), scrollUntilVisible (73), and eraseText (27). Both sets are covered
// below.

func mustParseProbe(t *testing.T, probe string) {
	t.Helper()
	if _, err := parser.ParseFile(probe); err != nil {
		t.Fatalf("converted output does not parse as valid ProbeScript: %v\noutput:\n%s", err, probe)
	}
}

func TestConvertYAML_SetPermissions(t *testing.T) {
	yaml := `---
- setPermissions:
    permissions:
      camera: allow
      location: deny
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, `allow permission "camera"`)
	assertContains(t, probe, `deny permission "location"`)
	mustParseProbe(t, probe)
}

func TestConvertYAML_SetPermissions_UnknownValueWarns(t *testing.T) {
	yaml := `---
- setPermissions:
    permissions:
      microphone: sometimes
`
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "# TODO")
	if len(warnings) == 0 {
		t.Error("expected a warning for an unset permission value")
	}
}

func TestConvertYAML_PointTaps(t *testing.T) {
	for _, tc := range []struct{ yaml, want string }{
		{"- tapOn:\n    point: \"47%,83%\"\n", "tap at 47%,83%"},
		{"- tapOn:\n    point: \"47%, 83%\"\n", "tap at 47%,83%"},
		{"- tapOn:\n    point: \"120,300\"\n", "tap at 120,300"},
		{"- longPressOn:\n    point: \"10%,90%\"\n", "long press at 10%,90%"},
		{"- doubleTapOn:\n    point: \"50%,50%\"\n", "double tap at 50%,50%"},
	} {
		probe, warnings, err := migrate.ConvertYAML("---\n" + tc.yaml)
		if err != nil {
			t.Fatalf("convert: %v", err)
		}
		assertContains(t, probe, tc.want)
		if len(warnings) != 0 || strings.Contains(probe, "TODO") {
			t.Errorf("%q: want a clean conversion, got warnings %v and:\n%s", tc.yaml, warnings, probe)
		}
		mustParseProbe(t, probe)
	}
}

// A point that is not a valid ProbeScript point is flagged, never dumped as a Go map or turned into a tap somewhere else.
func TestConvertYAML_RelativePoint_NotSilentlyMangled(t *testing.T) {
	for _, point := range []string{"47%,83", "150%,10%", "abc", "47%"} {
		yaml := "---\n- tapOn:\n    point: \"" + point + "\"\n"
		probe, warnings, err := migrate.ConvertYAML(yaml)
		if err != nil {
			t.Fatalf("convert: %v", err)
		}
		assertContains(t, probe, "# TODO")
		assertContains(t, probe, point)
		if strings.Contains(probe, "map[point:") || strings.Contains(probe, "tap at") {
			t.Errorf("%q: expected the point to be flagged, got: %s", point, probe)
		}
		if len(warnings) == 0 {
			t.Errorf("%q: expected a warning", point)
		}
	}
}

func TestConvertYAML_Retry(t *testing.T) {
	yaml := `---
- retry:
    maxRetries: 3
    commands:
      - tapOn: "Submit"
      - assertVisible: "Success"
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "retry 4 times") // maxRetries 3 is three repeats after the first run
	assertContains(t, probe, `tap on "Submit"`)
	assertContains(t, probe, `see "Success"`)
	mustParseProbe(t, probe)
}

func TestConvertYAML_Repeat_NestedStepsConverted(t *testing.T) {
	// Regression guard: `repeat`'s nested commands used to be dropped
	// entirely with a "requires manual migration" warning. They must now
	// actually convert, the same as retry's.
	yaml := `---
- repeat:
    times: 5
    commands:
      - tapOn: "Next"
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "repeat 5 times")
	assertContains(t, probe, `tap on "Next"`)
	mustParseProbe(t, probe)
}

func TestConvertYAML_AssertScreenshot(t *testing.T) {
	yaml := `---
- assertScreenshot:
    name: "home-screen"
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, `compare screenshot "home-screen"`)
	mustParseProbe(t, probe)
}

func TestConvertYAML_AssertScreenshot_BareString(t *testing.T) {
	yaml := `---
- assertScreenshot
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "compare screenshot")
	mustParseProbe(t, probe)
}

func TestConvertYAML_ExtendedWaitUntil(t *testing.T) {
	yaml := `---
- extendedWaitUntil:
    visible: "ACCOUNT"
    timeout: 10000
`
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, `wait until "ACCOUNT" appears within 10 seconds`)
	if len(warnings) != 0 {
		t.Errorf("the timeout is converted now, so there is nothing to warn about: %v", warnings)
	}
	mustParseProbe(t, probe)
}

func TestConvertYAML_ScrollUntilVisible(t *testing.T) {
	yaml := `---
- scrollUntilVisible:
    element:
      id: "delete_button"
    direction: DOWN
`
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "scroll down until #delete_button appears")
	if len(warnings) != 0 {
		t.Errorf("a scrollUntilVisible with an element converts exactly, got warnings %v", warnings)
	}
	mustParseProbe(t, probe)
}

func TestConvertYAML_EraseText(t *testing.T) {
	yaml := `---
- tapOn:
    id: "login_email_field"
- eraseText: 60
`
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "erase 60 characters")
	if strings.Contains(probe, "clear") || len(warnings) != 0 {
		t.Errorf("eraseText: 60 is exact now, not approximated as clear: %v\n%s", warnings, probe)
	}
	mustParseProbe(t, probe)
}

func TestConvertYAML_SetLocation(t *testing.T) {
	yaml := `---
- setLocation:
    latitude: 37.7749
    longitude: -122.4194
`
	probe, _, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, probe, "set location 37.7749, -122.4194")
	mustParseProbe(t, probe)
}

// TestConvertYAML_SetAirplaneMode checks that Maestro's enabled and disabled become the step, and that the probe parses.
// Any other value stays a TODO comment with a warning, and is never turned into a state.
func TestConvertYAML_SetAirplaneMode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		yaml    string
		want    string // a line the probe must contain
		warning bool   // whether the conversion must warn
	}{
		{name: "enabled turns it on", yaml: "- setAirplaneMode: enabled\n", want: "set airplane mode on"},
		{name: "disabled turns it off", yaml: "- setAirplaneMode: disabled\n", want: "set airplane mode off"},
		{name: "another value stays a TODO", yaml: "- setAirplaneMode: true\n", want: "# TODO: setAirplaneMode", warning: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML("---\n" + tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			assertContains(t, probe, tc.want)
			if (len(warnings) > 0) != tc.warning {
				t.Errorf("warnings = %q, want a warning: %v", warnings, tc.warning)
			}
			if !tc.warning {
				mustParseProbe(t, probe)
			}
		})
	}
}

// TestConvertYAML_AirplaneTODOStaysOneLine checks that a value with a line break in it keeps its TODO comment on one line,
// so the value cannot put a live step into the migrated file.
func TestConvertYAML_AirplaneTODOStaysOneLine(t *testing.T) {
	yaml := "---\n- setAirplaneMode: \"enabled\\nset airplane mode on\"\n"
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	for _, line := range strings.Split(probe, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "set airplane mode") {
			t.Errorf("a live step came from a multi-line value: %q", line)
		}
	}
	if len(warnings) == 0 {
		t.Error("want a warning for a value that is not enabled or disabled")
	}
}

// TestConvertYAML_AirplaneTODOIsCapped checks that a long setAirplaneMode value keeps its TODO comment within 200
// characters, and that the cut is marked with an ellipsis.
func TestConvertYAML_AirplaneTODOIsCapped(t *testing.T) {
	yaml := "---\n- setAirplaneMode: \"" + strings.Repeat("x", 500) + "\"\n"
	probe, warnings, err := migrate.ConvertYAML(yaml)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if len(warnings) == 0 {
		t.Error("want a warning for a value that is not enabled or disabled")
	}
	found := false
	for _, line := range strings.Split(probe, "\n") {
		comment := strings.TrimSpace(line)
		if !strings.HasPrefix(comment, "# TODO: setAirplaneMode") {
			continue
		}
		found = true
		if n := utf8.RuneCountInString(comment); n > 200 {
			t.Errorf("the TODO comment is %d characters, want at most 200", n)
		}
		if !strings.HasSuffix(comment, "…") {
			t.Errorf("the cut comment does not end with an ellipsis: %q", comment)
		}
	}
	if !found {
		t.Error("no TODO comment for the value")
	}
}

// ---- Self-healer tests ----

func assertContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Errorf("expected output to contain %q\ngot:\n%s", needle, haystack)
	}
}

func TestConvertFile_RunFlowBecomesRecipeAndUse(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "in", "helpers"), 0o755))
	must(os.MkdirAll(filepath.Join(dir, "in", "flows"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "in", "helpers", "login-flow.yaml"), []byte("- tapOn: \"Login\"\n"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "in", "flows", "a.yaml"),
		[]byte("- launchApp\n- runFlow: ../helpers/login-flow.yaml\n"), 0o644))

	files, err := migrate.DiscoverYAMLFiles([]string{filepath.Join(dir, "in")})
	must(err)
	opts := migrate.Options{RecipeFiles: migrate.RunFlowTargets(files)}
	out := filepath.Join(dir, "out")
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f.Path), ".yaml")
		_, err := migrate.ConvertFileWith(f.Path, filepath.Join(out, f.RelDir, base+".probe"), opts)
		must(err)
	}

	flow, err := os.ReadFile(filepath.Join(out, "flows", "a.probe"))
	must(err)
	if !strings.Contains(string(flow), `use "../helpers/login-flow.probe"`) || !strings.Contains(string(flow), "flow login flow") {
		t.Errorf("flow should use the converted recipe file and call the recipe:\n%s", flow)
	}
	if strings.Contains(string(flow), ".yaml") {
		t.Errorf("no .yaml may remain in the converted flow:\n%s", flow)
	}
	helper, err := os.ReadFile(filepath.Join(out, "helpers", "login-flow.probe"))
	must(err)
	if !strings.HasPrefix(string(helper), `recipe "flow login flow"`) {
		t.Errorf("helper should be a recipe:\n%s", helper)
	}
}

func TestConvertYAML_EvalScriptIsAComment(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML("- evalScript: \"output.x = 1\"\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(probe, "\n") {
		l = strings.TrimSpace(l)
		if strings.Contains(l, "evalScript") && !strings.HasPrefix(l, "#") {
			t.Errorf("evalScript must be a # comment, got %q", l)
		}
	}
	if len(warns) == 0 {
		t.Error("expected a warning")
	}
}

func TestConvertYAML_RegexSelectorGetsATodo(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML("- extendedWaitUntil:\n    visible: \"Got.*it\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probe, "# TODO: Maestro matches") || len(warns) == 0 {
		t.Errorf("regex selector should be flagged:\n%s\n%v", probe, warns)
	}
}

func TestConvertYAML_PlainAlternationBecomesWaitAny(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML("- extendedWaitUntil:\n    visible: \"Got it|Login to X|Open menu\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probe, `wait until any of "Got it", "Login to X", "Open menu" appears`) || strings.Contains(probe, "TODO") {
		t.Errorf("plain alternation should become wait-any without a TODO:\n%s", probe)
	}
	for _, w := range warns {
		if strings.Contains(w, "regex") {
			t.Errorf("unexpected regex warning %q", w)
		}
	}
}

func TestConvertYAML_PressKey(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("- pressKey: Enter\n- pressKey: Back\n- pressKey: Home\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probe, "press enter") || !strings.Contains(probe, "go back") {
		t.Errorf("Enter and Back must convert:\n%s", probe)
	}
	if strings.Contains(probe, "press key") || strings.Contains(probe, "press the home") {
		t.Errorf("no made-up steps may remain:\n%s", probe)
	}
	if !strings.Contains(probe, "press home") || strings.Contains(probe, "# TODO") {
		t.Errorf("Home converts to press home (FP-179):\n%s", probe)
	}
}

func TestConvertFile_RunFlowOutsideRootWarns(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "flows"), 0o755); err != nil {
		t.Fatal(err)
	}
	flow := filepath.Join(dir, "flows", "a.yaml")
	if err := os.WriteFile(flow, []byte("- runFlow: ../helpers/login.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs(flow)
	out := filepath.Join(dir, "out", "a.probe")
	_, err := migrate.ConvertFileWith(flow, out, migrate.Options{Converted: map[string]bool{abs: true}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if !strings.Contains(string(b), "outside the migrate root") {
		t.Errorf("expected a TODO about the helper outside the root:\n%s", b)
	}
}

func TestConvertYAML_ConditionalRunFlow(t *testing.T) {
	probe, _, err := migrate.ConvertYAML(`- runFlow:
    when:
      visible: "Login to X"
    commands:
      - tapOn: "Login"
- runFlow:
    when:
      notVisible: "Home"
    commands:
      - tapOn: "Skip"
`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probe, "if \"Login to X\" appears\n    tap on \"Login\"") {
		t.Errorf("visible condition should become an if block:\n%s", probe)
	}
	if !strings.Contains(probe, "if \"Home\" appears") || !strings.Contains(probe, "otherwise\n    tap on \"Skip\"") {
		t.Errorf("notVisible should become if/otherwise:\n%s", probe)
	}
	if _, err := parser.ParseFile(probe); err != nil {
		t.Errorf("generated file must parse: %v\n%s", err, probe)
	}
}

func TestConvertYAML_PlatformRunFlow(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML(`- runFlow:
    when:
      platform: iOS
    commands:
      - tapOn: "Allow"
- runFlow:
    when:
      platform: Android
    commands:
      - tapOn: "OK"
- runFlow:
    when:
      platform: Web
    commands:
      - tapOn: "Web"
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"if platform is ios\n    tap on \"Allow\"", "if platform is android\n    tap on \"OK\"", "# TODO: runFlow when platform \"Web\""} {
		if !strings.Contains(probe, want) {
			t.Errorf("missing %q in:\n%s", want, probe)
		}
	}
	if len(warns) != 1 {
		t.Errorf("only the Web platform should warn, got %v", warns)
	}
	if _, err := parser.ParseFile(probe); err != nil {
		t.Errorf("generated file must parse: %v\n%s", err, probe)
	}
}

func TestConvertYAML_LiteralRegexForms(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML(`- assertVisible: ".*Professional Profile.*"
- assertVisible: "Comments (1)"
- extendedWaitUntil:
    visible: "No offers at this time\\.|Subscribe Now"
- assertVisible: "Joined .*!"
- extendedWaitUntil:
    visible: "Got.*it"
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`see "Professional Profile"`, `see "Comments (1)"`,
		`wait until any of "No offers at this time.", "Subscribe Now" appears`, `see regex "Joined .*!"`} {
		if !strings.Contains(probe, want) {
			t.Errorf("missing %q in:\n%s", want, probe)
		}
	}
	if strings.Count(probe, "# TODO") != 1 || len(warns) != 1 {
		t.Errorf("only the wait on a regex should keep a TODO, got %d TODO, warns %v:\n%s", strings.Count(probe, "# TODO"), warns, probe)
	}
}

func TestConvertYAML_OptionalTypeIntoAndAnimation(t *testing.T) {
	probe, _, err := migrate.ConvertYAML(`- tapOn:
    text: "Allow"
    optional: true
- tapOn:
    id: login_email_field
- eraseText
- inputText: "a@b.c"
- tapOn:
    id: login_password_field
- inputText: "secret"
- assertVisible:
    text: "Welcome"
    optional: true
- waitForAnimationToEnd
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`tap on "Allow" if visible`, `erase characters`, `type "a@b.c" into #login_email_field`,
		`type "secret" into #login_password_field`, `see "Welcome" optional`, "wait for idle"} {
		if !strings.Contains(probe, want) {
			t.Errorf("missing %q in:\n%s", want, probe)
		}
	}
	if _, err := parser.ParseFile(probe); err != nil {
		t.Errorf("must parse: %v\n%s", err, probe)
	}
}

func TestConvertYAML_ScrollUntilVisibleAndKeyboard(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML(`- tapOn:
    id: login_password_field
- inputText: "secret"
- scrollUntilVisible:
    element:
      id: login_sign_in_button
    direction: DOWN
- tapOn:
    id: login_sign_in_button
- tapOn:
    id: email_field
- inputText: "a@b.c"
- tapOn:
    id: other_field
- inputText: "x"
- tapOn: "Done"
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"scroll down until #login_sign_in_button appears", "close keyboard\n"} {
		if !strings.Contains(probe, want) {
			t.Errorf("missing %q in:\n%s", want, probe)
		}
	}
	// keyboard closed before the scroll (after secret) and before the final tap, not between the two fields
	if strings.Count(probe, "close keyboard") != 2 {
		t.Errorf("want exactly 2 close keyboard, got %d:\n%s", strings.Count(probe, "close keyboard"), probe)
	}
	for _, w := range warns {
		if strings.Contains(w, "approximated") {
			t.Errorf("unexpected approximation warning: %s", w)
		}
	}
	if _, err := parser.ParseFile(probe); err != nil {
		t.Errorf("must parse: %v\n%s", err, probe)
	}
}

func TestConvertYAML_RelativeSelectorAndAssertionAlternation(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML(`- tapOn:
    below: "^Company$"
- assertVisible: "Create Your Account|Confirm Your Details"
- assertNotVisible: "Error|Failed"
`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(probe, "map[") {
		t.Errorf("a Go map must never be printed as a selector:\\n%s", probe)
	}
	for _, want := range []string{"# TODO: tapOn with a selector ProbeScript cannot express (below: ^Company$)",
		`see any of "Create Your Account", "Confirm Your Details"`, `don't see any of "Error", "Failed"`} {
		if !strings.Contains(probe, want) {
			t.Errorf("missing %q in:\n%s", want, probe)
		}
	}
	if len(warns) != 1 {
		t.Errorf("only the relative selector warns, got %v", warns)
	}
	if _, perr := parser.ParseFile(probe); perr != nil {
		t.Errorf("must parse: %v\n%s", perr, probe)
	}
}

func TestConvertYAML_TextEntryAfterUnconvertedTap(t *testing.T) {
	probe, _, err := migrate.ConvertYAML(`- tapOn:
    below: "^Company$"
- eraseText
- inputText: "x"
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(probe, "\n") {
		l = strings.TrimSpace(l)
		if l == "clear" || strings.HasPrefix(l, "type ") {
			t.Errorf("no bare clear/type may follow a tap that became a TODO: %q\n%s", l, probe)
		}
	}
	if _, perr := parser.ParseFile(probe); perr != nil {
		t.Errorf("must parse: %v\n%s", perr, probe)
	}
}

// ---- FP-155 / FP-156: launchApp options, clearState, killApp, stopApp ----

func assertNoBareClearQuote(t *testing.T, probe string) {
	t.Helper()
	for _, l := range strings.Split(probe, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, `clear "`) {
			t.Errorf("clearState/eraseText must never convert to clear \"<arg>\": %q\n%s", l, probe)
		}
	}
}

func TestConvertYAML_LaunchAppForms(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want []string
	}{
		{
			name: "bare string",
			yaml: "---\n- launchApp\n",
			want: []string{"restart the app"},
		},
		{
			name: "map with appId only",
			yaml: "---\n- launchApp:\n    appId: com.example.app\n",
			want: []string{"open the app"},
		},
		{
			name: "map with clearState true",
			yaml: "---\n- launchApp:\n    clearState: true\n",
			want: []string{"clear app data"},
		},
		{
			name: "map with clearState false",
			yaml: "---\n- launchApp:\n    clearState: false\n",
			want: []string{"restart the app"},
		},
		{
			name: "permissions all deny",
			yaml: "---\n- launchApp:\n    permissions:\n      all: deny\n",
			want: []string{"revoke all permissions", "restart the app"},
		},
		{
			name: "permissions all allow",
			yaml: "---\n- launchApp:\n    permissions:\n      all: allow\n",
			want: []string{"grant all permissions", "restart the app"},
		},
		{
			name: "permissions named",
			yaml: "---\n- launchApp:\n    permissions:\n      camera: allow\n      location: deny\n",
			want: []string{`allow permission "camera"`, `deny permission "location"`, "restart the app"},
		},
		{
			name: "another app and the keychain",
			yaml: "appId: com.example.app\n---\n- launchApp:\n    appId: com.other.app\n    clearState: true\n    clearKeychain: true\n",
			want: []string{`clear app data "com.other.app"`, "clear keychain", `open the app "com.other.app"`},
		},
		{
			name: "the flow's own app id adds no target",
			yaml: "appId: com.example.app\n---\n- launchApp:\n    appId: com.example.app\n",
			want: []string{"restart the app"},
		},
		{
			name: "arguments convert to launch arguments (FP-239)",
			yaml: "---\n- launchApp:\n    arguments:\n      foo: bar\n",
			want: []string{`open the app with "-foo" "bar"`, `open the app with "foo=bar"`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, _, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			for _, want := range tc.want {
				assertContains(t, probe, want)
			}
			assertNoBareClearQuote(t, probe)
			if strings.Contains(probe, "map[") {
				t.Errorf("a Go map must never leak into the output:\n%s", probe)
			}
			mustParseProbe(t, probe)
		})
	}
}

func TestConvertYAML_ClearStateForms(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"bare string", "---\n- clearState\n"},
		{"string app id", "---\n- clearState: com.example.app\n"},
		{"map with appId", "---\n- clearState:\n    appId: com.example.app\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, _, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			assertContains(t, probe, "clear app data")
			assertNoBareClearQuote(t, probe)
			if strings.Contains(probe, "map[") {
				t.Errorf("a Go map must never leak into the output:\n%s", probe)
			}
			mustParseProbe(t, probe)
		})
	}
}

func TestConvertYAML_ClearKeychainAndAppTargets(t *testing.T) {
	for _, tc := range []struct{ name, yaml, want string }{
		{"clearKeychain", "---\n- clearKeychain\n", "clear keychain"},
		{"clearState of another app", "appId: com.example.app\n---\n- clearState: com.other.app\n", `clear app data "com.other.app"`},
		{"clearState of the flow's app", "appId: com.example.app\n---\n- clearState: com.example.app\n", "clear app data"},
		{"launchApp string id", "appId: com.example.app\n---\n- launchApp: com.other.app\n", `open the app "com.other.app"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe, _, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			assertContains(t, probe, tc.want)
			if tc.name == "clearState of the flow's app" && strings.Contains(probe, `app data "`) {
				t.Errorf("the flow's own app needs no id:\n%s", probe)
			}
			mustParseProbe(t, probe)
		})
	}
}

func TestConvertYAML_KillAppAndStopAppForms(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
		warn bool
	}{
		{"killApp bare string", "---\n- killApp\n", "kill the app", false},
		{"stopApp bare string", "---\n- stopApp\n", "kill the app", false},
		{"killApp no argument", "appId: com.example.app\n---\n- killApp\n", "kill the app", false},
		{"stopApp no argument", "appId: com.example.app\n---\n- stopApp\n", "kill the app", false},
		{"killApp flow's own app id", "appId: com.example.app\n---\n- killApp: com.example.app\n", "kill the app", false},
		{"stopApp flow's own app id", "appId: com.example.app\n---\n- stopApp:\n    appId: com.example.app\n", "kill the app", false},
		{"killApp different app id", "appId: com.example.app\n---\n- killApp: com.other.app\n", `kill the app "com.other.app"`, false},
		{"stopApp different app id", "appId: com.example.app\n---\n- stopApp: com.other.app\n", `kill the app "com.other.app"`, false},
		{"killApp id that is no bundle id", "appId: com.example.app\n---\n- killApp: \"a b\"\n", "# TODO", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			assertContains(t, probe, tc.want)
			assertNoBareClearQuote(t, probe)
			if strings.Contains(probe, "map[") {
				t.Errorf("a Go map must never leak into the output:\n%s", probe)
			}
			if tc.warn && len(warnings) == 0 {
				t.Error("expected a warning naming the differing app id")
			}
			if !tc.warn && len(warnings) != 0 {
				t.Errorf("unexpected warnings: %v", warnings)
			}
			mustParseProbe(t, probe)
		})
	}
}

func TestConvertYAML_DroppedSelectorKeys(t *testing.T) {
	cases := []struct {
		name     string
		yaml     string
		contains []string
		noTODO   bool
		warn     bool
	}{
		{"tapOn with id and enabled/below: the state is written after the scoped selector (FP-259)", "---\n- tapOn: {id: x, enabled: false, below: \"Email\"}\n", []string{`tap on #x below "Email" disabled`}, true, false},
		{"tapOn checked false has no state word and is dropped", "---\n- tapOn: {id: x, checked: false}\n", []string{"selector key(s) checked not converted"}, false, true},
		{"tapOn with index and a scoping key: index dropped", "---\n- tapOn: {text: \"Save\", index: 1, below: \"Title\"}\n", []string{"# TODO: selector key(s) index not converted", `tap on "Save" below "Title"`}, false, true},
		{"tapOn with index and a state: only the index is dropped", "---\n- tapOn: {text: \"Save\", index: 1, enabled: true}\n", []string{"selector key(s) index not converted", `tap on "Save" enabled`}, false, true},
		{"tapOn with a negative index: dropped", "---\n- tapOn: {text: \"Save\", index: -1}\n", []string{"# TODO: selector key(s) index not converted"}, false, true},
		{"tapOn with id and a second scoping key keeps both dropped", "---\n- tapOn: {id: x, below: \"Email\", above: \"Foot\"}\n", []string{"selector key(s) above, below not converted"}, false, true},
		{"plain string selector", "---\n- tapOn: \"Plain\"\n", nil, true, false},
		{"text only assertion", "---\n- assertVisible: {text: \"X\"}\n", nil, true, false},
		{"assertVisible with traits dropped", "---\n- assertVisible: {text: \"X\", traits: \"button\"}\n", []string{"selector key(s) traits not converted"}, false, true},
		{"optional only selector", "---\n- tapOn: {text: \"X\", optional: true}\n", nil, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			mustParseProbe(t, probe)
			for _, want := range tc.contains {
				assertContains(t, probe, want)
			}
			if tc.noTODO && strings.Contains(probe, "# TODO") {
				t.Errorf("expected no # TODO:\n%s", probe)
			}
			if !tc.warn && len(warnings) != 0 {
				t.Errorf("unexpected warnings: %v", warnings)
			}
			if tc.warn && len(warnings) == 0 {
				t.Error("expected a warning naming the dropped selector keys")
			}
			if tc.warn && !strings.Contains(strings.Join(warnings, "; "), "selector key(s)") {
				t.Errorf("the warning must name the dropped selector keys, got %v", warnings)
			}
			if tc.warn && !strings.Contains(strings.Join(warnings, "; "), " dropped") {
				t.Errorf("the warning must say the keys were dropped, got %v", warnings)
			}
		})
	}
}

func TestConvertYAML_ExtendedWaitUntilForms(t *testing.T) {
	cases := []struct {
		name, src, want string
	}{
		{"visible text with timeout", "- extendedWaitUntil:\n    visible: \"Save\"\n    timeout: 10000\n", `wait until "Save" appears within 10 seconds`},
		{"visible text map, timeout rounded up", "- extendedWaitUntil:\n    visible:\n      text: \"Save\"\n    timeout: 2500\n", `wait until "Save" appears within 3 seconds`},
		{"visible id map", "- extendedWaitUntil:\n    visible:\n      id: save_btn\n    timeout: 5000\n", `wait until #save_btn appears within 5 seconds`},
		{"notVisible text", "- extendedWaitUntil:\n    notVisible: \"Loading\"\n    timeout: 5000\n", `wait until "Loading" disappears within 5 seconds`},
		{"notVisible id map, no timeout", "- extendedWaitUntil:\n    notVisible:\n      id: spinner\n", `wait until #spinner disappears`},
		{"visible text, no timeout", "- extendedWaitUntil:\n    visible: \"Save\"\n", `wait until "Save" appears`},
		{"timeout under a second is one second", "- extendedWaitUntil:\n    visible: \"Save\"\n    timeout: 200\n", `wait until "Save" appears within 1 seconds`},
		{"selector with neither text nor id", "- extendedWaitUntil:\n    visible:\n      enabled: true\n", `# TODO: extendedWaitUntil selector not converted`},
		{"plain alternation still becomes any-of", "- extendedWaitUntil:\n    visible: \"A|B\"\n", `wait until any of "A", "B" appears`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, warns, err := migrate.ConvertYAML(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("output %q does not contain %q", got, c.want)
			}
			if strings.Contains(c.want, "# TODO") && len(warns) == 0 {
				t.Error("a TODO line must come with a warning")
			}
			mustParseProbe(t, got)
		})
	}
}

func TestConvertYAML_AssertVisibleStateFilters(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		want    string
		todoKey string // key that must appear in a TODO line; "" means no TODO expected
	}{
		{"enabled true (text)", "---\n- assertVisible:\n    text: \"Save\"\n    enabled: true\n", `see "Save" is enabled`, ""},
		{"enabled false (id)", "---\n- assertVisible:\n    id: save_btn\n    enabled: false\n", `see #save_btn is disabled`, ""},
		{"checked true (text)", "---\n- assertVisible:\n    text: \"X\"\n    checked: true\n", `see "X" is checked`, ""},
		{"checked false (id)", "---\n- assertVisible:\n    id: cb_btn\n    checked: false\n", `don't see #cb_btn is checked`, ""},
		{"focused true (text)", "---\n- assertVisible:\n    text: \"F\"\n    focused: true\n", `see "F" is focused`, ""},
		{"focused false (id)", "---\n- assertVisible:\n    id: f_btn\n    focused: false\n", `don't see #f_btn is focused`, ""},
		{"first of enabled/checked wins", "---\n- assertVisible:\n    text: \"X\"\n    enabled: true\n    checked: true\n", `see "X" is enabled`, "checked"},
		{"selected true (text)", "---\n- assertVisible:\n    text: \"Home\"\n    selected: true\n", `see "Home" is selected`, ""},
		{"selected false (id)", "---\n- assertVisible:\n    id: tab_home\n    selected: false\n", `don't see #tab_home is selected`, ""},
		{"assertNotVisible unchanged", "---\n- assertNotVisible:\n    text: \"X\"\n    enabled: false\n", `don't see "X"`, "enabled"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, warns, err := migrate.ConvertYAML(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("output %q does not contain %q", got, c.want)
			}
			if c.todoKey == "" {
				if strings.Contains(got, "# TODO") {
					t.Errorf("output %q should have no # TODO line", got)
				}
			} else if !strings.Contains(got, "selector key(s) "+c.todoKey+" not converted") {
				t.Errorf("output %q does not name dropped key %q in a TODO line", got, c.todoKey)
			}
			if strings.Contains(got, "# TODO") && len(warns) == 0 {
				t.Error("a TODO line must come with a warning")
			}
			if c.todoKey == "" && len(warns) != 0 {
				t.Errorf("a clean conversion must not warn, got %v", warns)
			}
			if c.todoKey != "" && !strings.Contains(strings.Join(warns, "; "), "selector key(s) "+c.todoKey+" dropped") {
				t.Errorf("the warning must name %q as dropped, got %v", c.todoKey, warns)
			}
			mustParseProbe(t, got)
		})
	}
}

func TestConvertYAML_RepeatWhileAndRetryFile(t *testing.T) {
	cases := []struct {
		name            string
		src             string
		wantContains    []string
		wantNotContains string
		minWarnings     int
	}{
		{"repeat while visible converts with the default bound", "- repeat:\n    while:\n      visible: \"X\"\n    commands:\n      - tapOn: \"Next\"\n", []string{`repeat while "X" appears`, `tap on "Next"`}, "up to", 1},
		{"repeat while notVisible is repeat until", "- repeat:\n    while:\n      notVisible: \"X\"\n    times: 4\n    commands:\n      - tapOn: \"Next\"\n", []string{`repeat until "X" appears up to 4 times`}, "# TODO", 0},
		{"repeat while regex stays a TODO", "- repeat:\n    while:\n      visible: \"Item [0-9]+ (a|b)\"\n    commands:\n      - tapOn: \"Next\"\n", []string{"# TODO: repeat while visible"}, "repeat while \"", 1},
		{"repeat while script stays a TODO", "- repeat:\n    while:\n      true: ${x}\n    commands:\n      - tapOn: \"Next\"\n", []string{"# TODO: repeat while with a script"}, "repeat while \"", 1},
		{"repeat with times converts as today", "- repeat:\n    times: 3\n    commands:\n      - tapOn: \"A\"\n", []string{"repeat 3 times", `tap on "A"`}, "# TODO", 0},
		{"retry with file converts runFlow", "- retry:\n    maxRetries: 2\n    file: sub.yaml\n", []string{"retry 3 times", "runFlow sub.yaml"}, "", 0},
		{"retry with commands behaves as today", "- retry:\n    maxRetries: 2\n    commands:\n      - tapOn: \"A\"\n", []string{"retry 3 times", `tap on "A"`}, "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, warns, err := migrate.ConvertYAML(c.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.wantContains {
				if !strings.Contains(got, w) {
					t.Fatalf("output %q does not contain %q", got, w)
				}
			}
			if c.wantNotContains != "" && strings.Contains(got, c.wantNotContains) {
				t.Errorf("output %q contains forbidden %q", got, c.wantNotContains)
			}
			if len(warns) < c.minWarnings {
				t.Errorf("expected at least %d warnings, got %v", c.minWarnings, warns)
			}
			mustParseProbe(t, got)
		})
	}
}

func TestConvertYAML_WrongLinesFP161(t *testing.T) {
	cases := []struct {
		name, yaml string
		want       []string
		notWant    []string
		warn       bool
	}{
		{"openLink string", "- openLink: \"https://x.com/a\"\n", []string{`open link "https://x.com/a"`}, []string{`open "`}, false},
		{"openLink map", "- openLink:\n    link: \"myapp://x\"\n", []string{`open link "myapp://x"`}, []string{`open ""`}, false},
		{"openLink map options", "- openLink:\n    link: \"myapp://x\"\n    browser: true\n", []string{`open link "myapp://x"`}, nil, true},
		{"openLink empty", "- openLink:\n    browser: true\n", []string{"# TODO: openLink"}, nil, true},
		{"setPermissions all allow", "- setPermissions:\n    permissions:\n      all: allow\n", []string{"grant all permissions"}, []string{`permission "all"`}, false},
		{"setPermissions all deny", "- setPermissions:\n    permissions:\n      all: deny\n", []string{"revoke all permissions"}, []string{`permission "all"`}, false},
		{"screenshot string", "- takeScreenshot: home\n", []string{`take screenshot "home"`}, nil, false},
		{"screenshot path map", "- takeScreenshot:\n    path: home\n", []string{`take screenshot "home"`}, nil, false},
		{"screenshot crop keeps the element", "- takeScreenshot:\n    path: home\n    cropOn:\n      id: x\n", []string{`take screenshot "home" of #x`}, nil, false},
		{"screenshot crop by a selector that cannot crop warns", "- takeScreenshot:\n    path: home\n    cropOn:\n      text: x\n      index: 1\n", []string{`take screenshot "home"`}, []string{" of "}, true},
		{"swipe direction", "- swipe:\n    direction: LEFT\n", []string{"swipe left"}, nil, false},
		{"swipe start end", "- swipe:\n    start: 90%, 50%\n    end: 10%, 50%\n", []string{"swipe from 90%,50% to 10%,50%"}, []string{"TODO", "\nswipe down"}, false},
		{"swipe start end duration", "- swipe:\n    start: 90%, 50%\n    end: 10%, 50%\n    duration: 800\n", []string{"swipe from 90%,50% to 10%,50% over 800 ms"}, []string{"TODO"}, false},
		{"swipe start end pixels", "- swipe:\n    start: 10, 500\n    end: 300, 500\n", []string{"swipe from 10,500 to 300,500"}, []string{"TODO"}, false},
		{"swipe mixed units stays a TODO", "- swipe:\n    start: 90%, 50%\n    end: 10, 500\n", []string{"# TODO: swipe start/end"}, []string{"swipe from"}, true},
		{"swipe percent over 100 stays a TODO", "- swipe:\n    start: 190%, 50%\n    end: 10%, 50%\n", []string{"# TODO: swipe start/end"}, []string{"swipe from"}, true},
		{"swipe duration out of range stays a TODO", "- swipe:\n    start: 9%, 5%\n    end: 10%, 50%\n    duration: 0\n", []string{"# TODO: swipe start/end"}, []string{"swipe from"}, true},
		{"swipe start only", "- swipe:\n    start: 90%, 50%\n    direction: LEFT\n", []string{"# TODO: swipe start/end"}, []string{"swipe left"}, true},
		{"swipe end only", "- swipe:\n    end: 10%, 50%\n", []string{"# TODO: swipe start/end"}, nil, true},
		{"swipe right", "- swipe:\n    direction: RIGHT\n", []string{"swipe right"}, nil, false},
		{"swipe from element", "- swipe:\n    from:\n      id: menu\n    direction: UP\n", []string{"swipe up on #menu"}, nil, false},
		{"swipe no direction", "- swipe:\n    duration: 300\n", []string{"# TODO: swipe needs a direction"}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				assertContains(t, probe, w)
			}
			for _, w := range tc.notWant {
				if strings.Contains(probe, w) {
					t.Errorf("output must not contain %q:\n%s", w, probe)
				}
			}
			if tc.warn != (len(warns) > 0) {
				t.Errorf("warnings = %v, want warning: %v", warns, tc.warn)
			}
			mustParseProbe(t, probe)
		})
	}
}

func TestConvertYAML_EquivalentsFP162(t *testing.T) {
	cases := []struct {
		name, yaml string
		want       []string
		notWant    []string
		warn       bool
	}{
		{"addMedia list", "- addMedia:\n    - a.jpg\n    - b.png\n", []string{`add media "a.jpg"`, `add media "b.png"`}, nil, false},
		{"addMedia empty", "- addMedia: []\n", []string{"# TODO: addMedia"}, nil, true},
		{"assertWithAI", "- assertWithAI:\n    assertion: looks right\n", []string{`see "looks right" with ai`}, []string{"optional"}, false},
		{"assertWithAI optional", "- assertWithAI:\n    assertion: looks right\n    optional: true\n", []string{`see "looks right" with ai optional`}, nil, false},
		{"assertWithAI none", "- assertWithAI:\n    optional: true\n", []string{"# TODO: assertWithAI"}, nil, true},
		{"assertNoDefectsWithAI map", "- assertNoDefectsWithAI:\n    optional: true\n", []string{"assert no defects with ai"}, nil, true},
		{"assertNoDefectsWithAI bare", "- assertNoDefectsWithAI\n", []string{"assert no defects with ai"}, nil, false},
		{"extractTextWithAI", "- extractTextWithAI:\n    query: the code\n    outputVariable: otp\n", []string{`read "the code" with ai into "otp"`}, nil, false},
		{"extractTextWithAI default output variable", "- extractTextWithAI:\n    query: the code\n", []string{`read "the code" with ai into "aiOutput"`}, nil, false},
		{"extractTextWithAI missing query", "- extractTextWithAI:\n    outputVariable: otp\n", []string{"# TODO: extractTextWithAI"}, nil, true},
		{"random text", "- inputRandomText\n", []string{`type "<random.text>"`}, nil, false},
		{"random text length", "- inputRandomText:\n    length: 6\n", []string{`type "<random.text(6)>"`}, nil, false},
		{"random number", "- inputRandomNumber\n", []string{`type "<random.number>"`}, nil, false},
		{"random number length", "- inputRandomNumber:\n    length: 4\n", []string{`type "<random.number(1000,9999)>"`}, nil, false},
		{"random number length one", "- inputRandomNumber:\n    length: 1\n", []string{`type "<random.number(0,9)>"`}, nil, false},
		{"random email", "- inputRandomEmail\n", []string{`type "<random.email>"`}, nil, false},
		{"random name", "- inputRandomPersonName\n", []string{`type "<random.name>"`}, nil, false},
		{"eraseText bare", "- eraseText\n", []string{"erase characters"}, []string{"# eraseText", "clear"}, false},
		{"eraseText N", "- eraseText: 5\n", []string{"erase 5 characters"}, []string{"# eraseText", "clear"}, false},
		{"eraseText over the cap", "- eraseText: 120\n", []string{"erase 100 characters"}, []string{"clear"}, true},
		{"eraseText with a computed count", "- eraseText: ${N}\n", []string{"# TODO: eraseText"}, []string{"  erase "}, true},
		{"copyTextFrom id", "- copyTextFrom:\n    id: order_id\n", []string{"copy text of #order_id to clipboard"}, []string{"TODO"}, false},
		{"copyTextFrom text", "- copyTextFrom: \"Order total\"\n", []string{`copy text of "Order total" to clipboard`}, []string{"TODO"}, false},
		{"copyTextFrom with a position is left as a TODO", "- copyTextFrom:\n    id: price\n    below: Total\n", []string{"# TODO: copyTextFrom"}, []string{"copy text of"}, true},
		{"copiedText reads the clipboard", "- inputText: ${maestro.copiedText}\n", []string{`type "<clipboard>"`}, []string{"TODO", "${"}, false},
		{"pressKey tab", "- pressKey: Tab\n", []string{"press tab"}, nil, false},
		{"pressKey escape", "- pressKey: Escape\n", []string{"press escape"}, nil, false},
		{"pressKey backspace", "- pressKey: Backspace\n", []string{"press backspace"}, nil, false},
		{"pressKey space", "- pressKey: Space\n", []string{"press space"}, nil, false},
		{"pressKey arrows", "- pressKey: Arrow Up\n- pressKey: down\n- pressKey: LEFT\n- pressKey: right\n", []string{"press up", "press down", "press left", "press right"}, nil, false},
		{"pressKey return", "- pressKey: Return\n", []string{"press enter"}, []string{"TODO"}, false},
		{"pressKey esc", "- pressKey: Esc\n", []string{"press escape"}, nil, false},
		{"pressKey home", "- pressKey: Home\n", []string{"press home"}, []string{"# TODO"}, false},
		{"pressKey lock", "- pressKey: Lock\n", []string{"press lock"}, []string{"# TODO"}, false},
		{"pressKey power", "- pressKey: Power\n", []string{"press power"}, []string{"# TODO"}, true},
		{"pressKey volume up", "- pressKey: Volume Up\n", []string{"press volume up"}, []string{"# TODO"}, true},
		{"pressKey volume down", "- pressKey: Volume Down\n", []string{"press volume down"}, []string{"# TODO"}, true},
		{"pressKey volume spelled with an underscore", "- pressKey: volume_up\n", []string{"press volume up"}, []string{"# TODO"}, true},
		{"pressKey remote dpad", "- pressKey: Remote Dpad Up\n", []string{"# TODO: pressKey Remote Dpad Up"}, []string{"press remote"}, true},
		{"pressKey tv input", "- pressKey: TV Input HDMI 1\n", []string{"# TODO: pressKey TV Input HDMI 1"}, nil, true},
		{"pressKey unknown", "- pressKey: Mute\n", []string{"# TODO: pressKey Mute"}, []string{"press mute"}, true},
		{"setClipboard", "- setClipboard: hello\n", []string{`copy "hello" to clipboard`}, nil, false},
		{"pasteText", "- pasteText\n", []string{"paste from clipboard", `type "<clipboard>"`}, nil, false},
		{"setDarkMode on", "- setDarkMode: enabled\n", []string{"set appearance dark"}, nil, false},
		{"setDarkMode bool off", "- setDarkMode: false\n", []string{"set appearance light"}, nil, false},
		{"setDarkMode bad", "- setDarkMode: maybe\n", []string{"# TODO: setDarkMode"}, nil, true},
		{"setOrientation portrait", "- setOrientation: PORTRAIT\n", []string{"rotate portrait"}, nil, false},
		{"setOrientation landscape", "- setOrientation: LANDSCAPE_LEFT\n", []string{"rotate landscape"}, nil, false},
		{"setOrientation landscape right", "- setOrientation: LANDSCAPE_RIGHT\n", []string{"rotate reverse-landscape"}, nil, false},
		{"setOrientation map", "- setOrientation:\n    orientation: PORTRAIT\n", []string{"rotate portrait"}, nil, false},
		{"setOrientation upside", "- setOrientation: UPSIDE_DOWN\n", []string{"rotate reverse-portrait"}, nil, false},
		{"setOrientation unknown", "- setOrientation: SIDEWAYS\n", []string{"# TODO: setOrientation"}, nil, true},
		{"travel", "- travel:\n    points:\n      - 37.7749,-122.4194\n      - -33.8, 151.2\n", []string{"travel to", "37.7749, -122.4194", "-33.8, 151.2"}, nil, false},
		{"travel speed", "- travel:\n    points:\n      - 1,2\n    speed: 5\n", []string{"travel to"}, nil, true},
		{"travel bad", "- travel:\n    points:\n      - nope\n", []string{"# TODO: travel"}, nil, true},
		{"startRecording", "- startRecording: run\n", []string{`start recording "run"`}, []string{"TODO"}, false},
		{"startRecording keeps the stem of a path", "- startRecording: login.mp4\n", []string{`start recording "login"`}, []string{"TODO"}, false},
		{"startRecording path map", "- startRecording:\n    path: flows/login\n", []string{`start recording "login"`}, []string{"TODO"}, true},
		{"startRecording bare", "- startRecording\n", []string{"start recording\n"}, []string{"TODO"}, false},
		{"stopRecording", "- stopRecording\n", []string{"stop recording"}, []string{"TODO"}, false},
		{"stopRecording map form", "- stopRecording:\n", []string{"stop recording"}, []string{"TODO"}, false},
		{"scroll bare", "- scroll\n", []string{"scroll down"}, []string{"# scroll"}, false},
		{"toggleDarkMode", "- toggleDarkMode\n", []string{"toggle appearance"}, []string{"TODO"}, false},
		{"toggleAirplaneMode", "- toggleAirplaneMode\n", []string{"toggle airplane mode"}, []string{"TODO"}, false},
		{"toggleAirplaneMode map form", "- toggleAirplaneMode:\n", []string{"toggle airplane mode"}, []string{"TODO"}, false},
		{"unknown bare", "- fooBar\n", []string{"# TODO: migrate 'fooBar'"}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				assertContains(t, probe, w)
			}
			for _, w := range tc.notWant {
				if strings.Contains(probe, w) {
					t.Errorf("output must not contain %q:\n%s", w, probe)
				}
			}
			if tc.warn != (len(warns) > 0) {
				t.Errorf("warnings = %v, want warning: %v", warns, tc.warn)
			}
			mustParseProbe(t, probe)
		})
	}
}
