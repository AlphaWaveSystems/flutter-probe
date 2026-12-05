package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// write_test's description is what an agent reads to write ProbeScript: it must show the point forms (FP-169) and the capability they need.
func TestWriteTestDescriptionShowsPointForms(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"tap at 50%,50%", "double tap at", "long press at", `long press "Item" at 90%,50%`, "swipe from 50%,80% to 50%,20%", "point_input", `tap "Item" 3 times every 200 ms`, `tap at 50%,50% 4 times`} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q: an agent would not learn the point form", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows how to read a widget's text into a variable (FP-170).
func TestWriteTestDescriptionShowsStoreText(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"store text of #total as amount", "read_text"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows the value assertions and fail (FP-171).
func TestWriteTestDescriptionShowsValueAssertions(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{`assert "<amount>" equals "42"`, "is not empty", `fail "message"`} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description and mcp.md show the scoped selectors (FP-173).
func TestWriteTestDescriptionShowsScopedSelectors(t *testing.T) {
	want := []string{`tap "Buy" in #card_a`, `tap "Buy" below #header`, `tap #card_a containing "Alpha"`, "scoped_selectors"}
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, w := range want {
			if !strings.Contains(tool.Description, w) {
				t.Errorf("write_test description does not contain %q", w)
			}
		}
		raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []string{`tap "Buy" in #card_b`, `tap #card_a containing "Alpha"`, "scoped_selectors"} {
			if !strings.Contains(string(raw), w) {
				t.Errorf("mcp.md does not contain %q", w)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows the platform branch (FP-174).
func TestWriteTestDescriptionShowsPlatformBranch(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		if !strings.Contains(tool.Description, "if platform is ios") {
			t.Error("write_test description does not show `if platform is ios`")
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows the conditional loops and their bound (FP-176).
func TestWriteTestDescriptionShowsConditionalLoops(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{`repeat while "More" appears up to 5 times`, `repeat until "Done" appears`, "defaults to 10"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not mention %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows the Home, background and rotate steps (FP-179).
func TestWriteTestDescriptionShowsHomeBackgroundRotate(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"press home", "background the app for 3 seconds", "bring the app to the foreground", "ProbeLaunchArguments", "rotate portrait|landscape|reverse-portrait|reverse-landscape"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not mention %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows launch arguments, another app as a target and the keychain-only reset (FP-178).
func TestWriteTestDescriptionShowsLaunchArgumentsAndAppTargets(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{`open the app with "-ui_test" "mode=fast"`, `kill the app "com.other.app"`, `clear app data "com.other.app"`, "clear keychain", "project.launch_arguments"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not mention %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description shows `optional` on wait/AI/response steps and the state-check retry inside within (FP-180).
func TestWriteTestDescriptionShowsOptionalAndStateRetry(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"within also retries a state check", `see "Save" is enabled within 10 seconds`, "wait for response, see response, read ... with ai"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description names `see response ... matches contract`, which checks recorded traffic against contracts.openapi (FP-211).
func TestWriteTestDescriptionShowsMatchesContract(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		flat := strings.Join(strings.Fields(tool.Description), " ") // the description is wrapped
		for _, want := range []string{`see response GET "/api/orders" matches contract`, "contracts.openapi", `"not checked"`} {
			if !strings.Contains(flat, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description names the JSON type checks `json "path" is <type>` (FP-215).
func TestWriteTestDescriptionShowsJSONTypeChecks(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		flat := strings.Join(strings.Fields(tool.Description), " ") // the description is wrapped
		for _, want := range []string{`json "data.items" is array`, "is not null", "number, string, boolean, array, object, null"} {
			if !strings.Contains(flat, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// An iOS simulator is turned by rotate (FP-238), so neither the write_test nor the set_device_setting description may
// still say it skips rotate or that orientation is Android only.
func TestRotateDescriptionsSayAnIOSSimulatorTurns(t *testing.T) {
	want := map[string][]string{
		"write_test":         {"turns an Android device or an iOS simulator", "Accessibility permission"},
		"set_device_setting": {"orientation (Android; on an iOS simulator it turns the Simulator window", "Accessibility permission"},
	}
	for _, tool := range tools {
		for _, w := range want[tool.Name] {
			if !strings.Contains(tool.Description, w) {
				t.Errorf("%s description does not mention %q", tool.Name, w)
			}
		}
		if tool.Name == "write_test" && strings.Contains(tool.Description, "skips rotate with a warning") {
			t.Error("write_test description still says an iOS simulator skips rotate")
		}
		if tool.Name == "set_device_setting" && strings.Contains(tool.Description, "orientation (Android only)") {
			t.Error("set_device_setting description still says orientation is Android only")
		}
	}
}

// shake is sent from the host (FP-248), so the write_test description must say where it works and that it fails elsewhere
// instead of passing.
func TestShakeDescriptionSaysWhereItWorksAndFails(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, w := range []string{"shake shakes an Android emulator", "iOS simulator", "fails on a physical device", "never a silent pass"} {
			if !strings.Contains(tool.Description, w) {
				t.Errorf("write_test description does not mention %q", w)
			}
		}
		return
	}
	t.Fatal("write_test is not in tools")
}

// write_test's description, the cheat sheet and mcp.md show the comparison of two texts as a condition and as a loop condition (FP-251), and write_test
// accepts the forms end to end: it parses them, writes the file, and refuses a loop that is missing its comparison.
func TestWriteTestValueConditionsFP251(t *testing.T) {
	forms := []string{`if "<n>" equals "3"`, `repeat until "<n>" equals "3" up to 8 times`}
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{forms[0], forms[1], "store text of #count as n"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not mention %q", want)
			}
		}
	}
	for _, doc := range []struct{ name, text string }{{"cheat sheet", cheatSheetMD}, {"mcp.md", readDoc(t, mcpGuidePath)}} {
		for _, want := range forms {
			if !strings.Contains(doc.text, want) {
				t.Errorf("%s does not show %q", doc.name, want)
			}
		}
	}

	dir := isolate(t)
	path := filepath.Join(dir, "tests", "counter.probe")
	src := "test \"counter\"\n  store text of #count as n\n  repeat until \"<n>\" equals \"3\" up to 8 times\n    tap \"Add\"\n    store text of #count as n\n  if \"<n>\" equals \"3\"\n    see \"Done\"\n  otherwise\n    fail \"counter is <n>\"\n"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": src}); isErr || !strings.Contains(text, "Written") {
		t.Fatalf("write_test refused the value conditions: error=%v %q", isErr, text)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != src {
		t.Fatalf("the written file differs: %v", err)
	}
	bad := filepath.Join(dir, "tests", "bad.probe")
	if text, isErr := annCall(t, "write_test", map[string]any{"path": bad, "content": "test \"t\"\n  repeat until \"<n>\" equals\n    tap \"Add\"\n"}); !isErr || !strings.Contains(text, "quoted text to compare") {
		t.Fatalf("want a syntax error for a loop without the compared text, got error=%v %q", isErr, text)
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("a refused write created the file")
	}
}

// migrate_maestro returns the platform and script conditions (FP-251): a platform with a screen condition nests, a script condition is a TODO with a warning.
func TestMigrateMaestro_ConditionsFP251(t *testing.T) {
	text := migrateText(t, map[string]any{"yaml": "appId: com.example.app\n---\n- runFlow:\n    when:\n      platform: iOS\n      visible: \"Allow\"\n    commands:\n      - tapOn: \"Allow\"\n- repeat:\n    while:\n      true: ${n < 3}\n    commands:\n      - tapOn: \"Next\"\n"})
	for _, want := range []string{`if platform is ios`, `if \"Allow\" appears`, `# TODO: repeat while with a script`, "converted_with_todos"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "repeat 1 times") {
		t.Errorf("a script loop became repeat 1 times:\n%s", text)
	}
}

// migrate_maestro maps a selector index to an ordinal and pasteText to a typed paste (FP-252), and keeps an index next to a relation as a TODO.
func TestMigrateMaestro_OrdinalAndPasteFP252(t *testing.T) {
	text := migrateText(t, map[string]any{"yaml": "appId: com.example.app\n---\n- tapOn:\n    text: \"Item\"\n    index: 0\n- pasteText\n- tapOn:\n    text: \"Item\"\n    index: 1\n    below: \"Title\"\n- extractTextWithAI:\n    query: \"the code\"\n"})
	for _, want := range []string{`tap on 1st \"Item\"`, `paste from clipboard`, `type \"\u003cclipboard\u003e\"`, `# TODO: selector key(s) index not converted`, `with ai into \"aiOutput\"`, "converted_with_todos"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

// FP-254: migrate_maestro turns skipOn into a TODO line; it used to print the Go value of the YAML node (map[platform:iOS]) into the ProbeScript.
func TestMigrateMaestro_SkipOnIsATODOFP254(t *testing.T) {
	text := migrateText(t, map[string]any{"yaml": "appId: com.example.app\n---\n- skipOn:\n    platform: iOS\n- tapOn: \"Go\"\n"})
	for _, want := range []string{`# TODO: skipOn is a platform condition`, `if platform is ios`, `tap on \"Go\"`, "converted_with_todos"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "map[") {
		t.Errorf("a Go map reached the ProbeScript:\n%s", text)
	}
}

// FP-249: write_test accepts a repeated tap and the file it wrote parses with the strict parser; a repeat on a step that does not repeat, or out of
// range, is refused before anything is written.
func TestWriteTestRepeatedTap(t *testing.T) {
	dir := isolate(t)
	good := filepath.Join(dir, "tests", "repeat.probe")
	src := "test \"t\"\n  tap \"Item\" 3 times every 200 ms\n  tap at 50%,50% 2 times\n  tap \"Map\" at 80%,20% 2 times\n"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": good, "content": src}); isErr {
		t.Fatalf("write_test refused a repeated tap: %s", text)
	}
	b, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(b))
	if err != nil {
		t.Fatal(err)
	}
	if a := prog.Tests[0].Body[0].(parser.ActionStep); a.Repeat != 3 || a.EveryMs != 200 {
		t.Errorf("the written step parses as repeat %d every %d ms", a.Repeat, a.EveryMs)
	}
	for _, bad := range []string{"double tap \"Item\" 3 times", "tap \"Item\" 99 times", "tap \"Item\" 3 times every 0 ms"} {
		path := filepath.Join(dir, "tests", "bad.probe")
		if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": "test \"t\"\n  " + bad + "\n"}); !isErr {
			t.Errorf("write_test accepted %q: %s", bad, text)
		}
	}
}

// FP-258: write_test's description and mcp.md show the text modes, migrate_maestro's description says what a regular-expression selector becomes, and
// the tools do what they say: write_test accepts the forms and keeps them, migrate_maestro writes the regex form.
func TestTextModesThroughTheMCP(t *testing.T) {
	for _, tool := range tools {
		switch tool.Name {
		case "write_test":
			for _, w := range []string{`tap exact "Item 1"`, `tap regex "Item \\d+"`, "text_match", "--match-whole"} {
				if !strings.Contains(tool.Description, w) {
					t.Errorf("write_test description does not contain %q", w)
				}
			}
		case "migrate_maestro":
			if !strings.Contains(tool.Description, `tap on regex "Item.*"`) {
				t.Error("migrate_maestro description does not say a regular-expression selector becomes the regex form")
			}
		}
	}
	raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`tap exact "Item 1"`, `tap regex "Item \\d+"`, "text_match", "--match-whole"} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("mcp.md does not contain %q", w)
		}
	}

	dir := isolate(t)
	script := "test \"pick\"\n  tap exact \"Item 1\"\n  tap regex \"Item \\\\d+\"\n  see exactly 3 regex \"Order #\\\\d+\"\n"
	path := dir + "/tests/pick.probe"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": script}); isErr {
		t.Fatalf("write_test refused the text modes: %s", text)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(written))
	if err != nil {
		t.Fatalf("the written script does not parse: %v", err)
	}
	if a, ok := prog.Tests[0].Body[1].(parser.ActionStep); !ok || a.Sel.Match != parser.MatchRegex || a.Sel.Text != `Item \d+` {
		t.Errorf("the regex mode was lost on the way: %+v", prog.Tests[0].Body[1])
	}

	text, isErr := annCall(t, "migrate_maestro", map[string]any{"yaml": "- tapOn: \"Item.*\"\n- tapOn: \"Order #\\\\d+\"\n- assertVisible: \"Item \\\\d+\"\n"})
	if isErr {
		t.Fatalf("migrate_maestro: %s", text)
	}
	for _, w := range []string{`tap on regex \"Item.*\"`, `tap on regex \"Order #\\\\d+\"`, `see regex \"Item \\\\d+\"`} {
		if !strings.Contains(text, w) {
			t.Errorf("migrate_maestro result does not contain %s:\n%s", w, text)
		}
	}
	if strings.Contains(text, "# TODO") {
		t.Errorf("migrate_maestro left a TODO for a regex selector:\n%s", text)
	}
}

// write_test's description shows how to copy a widget's text to the clipboard and erase characters (FP-250), and the tool takes both end to end.
func TestWriteTestShowsAndAcceptsCopyTextAndErase(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "write_test" {
			continue
		}
		for _, want := range []string{"copy text of #orderId to clipboard", "erase 5 characters", "erase characters is 50", "<clipboard>"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("write_test description does not contain %q", want)
			}
		}
	}
	const script = "test \"reuse a generated id\"\n  open the app\n  copy text of #orderId to clipboard\n  tap on #search_field\n  erase 5 characters\n  type \"<clipboard>\"\n  store text of #orderId as id\n  type \"<id>\" into #other\n"
	dir := isolate(t)
	path := dir + "/reuse.probe"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": script}); isErr {
		t.Fatalf("write_test refused the script: %s", text)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != script {
		t.Fatalf("the file is %q (%v); want the script as written", got, err)
	}
	for _, bad := range []string{"erase 101 characters", "erase 0 characters", "copy text of"} {
		bp := dir + "/bad.probe"
		text, isErr := annCall(t, "write_test", map[string]any{"path": bp, "content": "test \"t\"\n  " + bad + "\n"})
		if !isErr {
			t.Errorf("write_test accepted %q: %s", bad, text)
		}
		if _, err := os.Stat(bp); err == nil {
			t.Errorf("a refused %q created the file", bad)
			os.Remove(bp)
		}
	}
}

// FP-263: the screenshot steps' crop, baseline path and match percentage are in write_test's description and mcp.md, and the tools take them end to end:
// write_test keeps them, migrate_maestro writes them for takeScreenshot and assertScreenshot.
func TestScreenshotStepsThroughTheMCP(t *testing.T) {
	forms := []string{`against "refs/home.png"`, "within 95 percent", `take screenshot "card" of "Card"`}
	for _, tool := range tools {
		if tool.Name == "write_test" {
			for _, w := range forms {
				if !strings.Contains(tool.Description, w) {
					t.Errorf("write_test description does not contain %q", w)
				}
			}
		}
		if tool.Name == "migrate_maestro" && !strings.Contains(tool.Description, "thresholdPercentage becomes within N percent") {
			t.Error("migrate_maestro description does not say what assertScreenshot becomes")
		}
	}
	raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`against "baselines/hero.png" within 95 percent`, `take screenshot "price" of "Price Label"`} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("mcp.md does not contain %q", w)
		}
	}

	dir := isolate(t)
	script := "test \"shots\"\n  take screenshot \"price\" of \"Price Label\"\n  compare screenshot \"hero\" against \"refs/hero.png\" within 95 percent\n  compare screenshot \"p\" of #price within 99.5 percent\n"
	path := dir + "/tests/shots.probe"
	if text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": script}); isErr {
		t.Fatalf("write_test refused the screenshot forms: %s", text)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(written))
	if err != nil {
		t.Fatalf("the written script does not parse: %v", err)
	}
	body := prog.Tests[0].Body
	if a, ok := body[0].(parser.ActionStep); !ok || a.Verb != parser.VerbTakeShot || a.Sel == nil || a.Sel.Text != "Price Label" {
		t.Errorf("take screenshot of lost on the way: %+v", body[0])
	}
	if a, ok := body[1].(parser.ActionStep); !ok || a.BaselinePath != "refs/hero.png" || a.MatchPercent != 95 {
		t.Errorf("against/within lost on the way: %+v", body[1])
	}

	text, isErr := annCall(t, "migrate_maestro", map[string]any{"yaml": "- takeScreenshot:\n    path: card\n    cropOn:\n      id: price\n- assertScreenshot:\n    path: refs/hero.png\n    cropOn:\n      id: hero\n    thresholdPercentage: 98\n"})
	if isErr {
		t.Fatalf("migrate_maestro: %s", text)
	}
	for _, w := range []string{`take screenshot \"card\" of #price`, `compare screenshot \"hero\" of #hero against \"refs/hero.png\" within 98 percent`} {
		if !strings.Contains(text, w) {
			t.Errorf("migrate_maestro result does not contain %s:\n%s", w, text)
		}
	}
}
