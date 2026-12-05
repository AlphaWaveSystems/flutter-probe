package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

// FP-252: what ProbeScript already has is mapped, and what it has no form for stays a TODO with a warning. Each case is a Maestro flow
// body; every converted output goes through the strict parser and `probe lint`.
func TestConvertYAML_FP252(t *testing.T) {
	cases := []struct {
		name      string
		yaml      string
		want      []string // each must appear in the ProbeScript
		absent    []string // none may appear
		wantWarn  string   // empty: no warning at all; else a warning that contains it
		wantTodos int      // the number of lines that start with "# TODO"
	}{
		// index: 0-based in Maestro, ordinal (1-based) in ProbeScript
		{
			name: "index 0 is 1st", yaml: "- tapOn:\n    text: \"Item\"\n    index: 0\n",
			want: []string{"tap on 1st \"Item\""}, absent: []string{"# TODO"},
		},
		{
			name: "index of an id", yaml: "- tapOn:\n    id: \"row_card\"\n    index: 2\n",
			want: []string{"tap on 3rd #row_card"},
		},
		{
			name: "ordinal suffixes", yaml: "- tapOn: {text: A, index: 10}\n- tapOn: {text: A, index: 11}\n- tapOn: {text: A, index: 20}\n- tapOn: {text: A, index: 21}\n- tapOn: {text: A, index: 101}\n",
			want: []string{"tap on 11th \"A\"", "tap on 12th \"A\"", "tap on 21st \"A\"", "tap on 22nd \"A\"", "tap on 102nd \"A\""},
		},
		{
			name: "index written as a text", yaml: "- tapOn: {text: A, index: \"1\"}\n",
			want: []string{"tap on 2nd \"A\""},
		},
		{
			name: "index on a long press, a double tap and the assertions",
			yaml: "- longPressOn: {text: A, index: 1}\n- doubleTapOn: {text: A, index: 1}\n- assertVisible: {text: A, index: 1}\n- assertNotVisible: {id: a_b, index: 3}\n",
			want: []string{"long press on 2nd \"A\"", "double tap on 2nd \"A\"", "see 2nd \"A\"", "don't see 4th #a_b"},
		},
		{
			name: "text typed after an indexed tap goes to the focused field",
			yaml: "- tapOn: {id: field, index: 1}\n- inputText: abc\n",
			want: []string{"tap on 2nd #field", "type \"abc\""}, absent: []string{" into "},
		},
		{
			name: "index with a relational selector has no single form", yaml: "- tapOn: {text: Item, index: 1, below: Title}\n",
			want: []string{"# TODO: selector key(s) index not converted", "tap on \"Item\" below \"Title\""}, wantWarn: "index dropped", wantTodos: 1,
		},
		{
			name: "index with a state keeps the state word and drops the index", yaml: "- tapOn: {text: Item, index: 1, enabled: true}\n",
			want: []string{"# TODO: selector key(s) index not converted", "tap on \"Item\" enabled"}, wantWarn: "index dropped", wantTodos: 1,
		},
		{
			name: "a negative index is not an ordinal", yaml: "- tapOn: {text: Item, index: -1}\n",
			want: []string{"# TODO: selector key(s) index not converted"}, wantWarn: "index dropped", wantTodos: 1,
		},
		{
			name: "a tap with a state is the state word (FP-259)", yaml: "- tapOn: {text: Go, enabled: true}\n",
			want: []string{"tap on \"Go\" enabled"}, absent: []string{"# TODO"},
		},

		// relational selectors, childOf and states (already converted before this ticket: kept as regressions)
		{
			name: "below above leftOf rightOf",
			yaml: "- tapOn: {text: S, below: T}\n- tapOn: {text: S, above: F}\n- tapOn: {text: S, leftOf: C}\n- tapOn: {text: S, rightOf: C}\n",
			want: []string{"tap on \"S\" below \"T\"", "tap on \"S\" above \"F\"", "tap on \"S\" left of \"C\"", "tap on \"S\" right of \"C\""}, absent: []string{"# TODO"},
		},
		{
			name: "childOf is in", yaml: "- tapOn: {text: Edit, childOf: {id: row_1}}\n",
			want: []string{"tap on \"Edit\" in #row_1"}, absent: []string{"# TODO"},
		},
		{
			name: "assertion states",
			yaml: "- assertVisible: {text: Go, enabled: true}\n- assertVisible: {text: Go, enabled: false}\n- assertVisible: {text: O, checked: true}\n- assertVisible: {text: F, focused: true}\n- assertVisible: {text: T, selected: true}\n",
			want: []string{"see \"Go\" is enabled", "see \"Go\" is disabled", "see \"O\" is checked", "see \"F\" is focused", "see \"T\" is selected"}, absent: []string{"# TODO"},
		},

		// extendedWaitUntil
		{
			name: "wait timeout is within", yaml: "- extendedWaitUntil: {visible: Done, timeout: 10000}\n- extendedWaitUntil: {notVisible: Spinner, timeout: 5000}\n",
			want: []string{"wait until \"Done\" appears within 10 seconds", "wait until \"Spinner\" disappears within 5 seconds"},
		},
		{
			name: "wait on a selector with a relation is not silently narrowed", yaml: "- extendedWaitUntil: {visible: {text: Done, below: X}, timeout: 3000}\n",
			want: []string{"# TODO: selector key(s) below not converted", "wait until \"Done\" appears within 3 seconds"}, wantWarn: "below dropped", wantTodos: 1,
		},
		{
			name: "wait on a not visible selector with an index", yaml: "- extendedWaitUntil: {notVisible: {id: spin, index: 1}}\n",
			want: []string{"# TODO: selector key(s) index not converted", "wait until #spin disappears"}, wantWarn: "index dropped", wantTodos: 1,
		},
		{
			name: "scroll until a selector with a state is not silently narrowed", yaml: "- scrollUntilVisible: {element: {text: Buy, enabled: true}}\n",
			want: []string{"# TODO: selector key(s) enabled not converted", "scroll down until \"Buy\" appears"}, wantWarn: "enabled dropped", wantTodos: 1,
		},

		// travel, addMedia, random input, clipboard, AI, inline runFlow, killApp
		{
			name: "travel", yaml: "- travel:\n    points:\n      - 37.7749,-122.4194\n      - 37.7849,-122.4094\n",
			want: []string{"travel to", "37.7749, -122.4194", "37.7849, -122.4094"},
		},
		{
			name: "addMedia", yaml: "- addMedia:\n    - pic.png\n    - vid.mp4\n",
			want: []string{"add media \"pic.png\"", "add media \"vid.mp4\""},
		},
		{
			name: "random input", yaml: "- inputRandomText\n- inputRandomNumber\n- inputRandomEmail\n- inputRandomPersonName\n- inputRandomText:\n    length: 12\n- inputRandomNumber:\n    length: 4\n",
			want: []string{"type \"<random.text>\"", "type \"<random.number>\"", "type \"<random.email>\"", "type \"<random.name>\"", "type \"<random.text(12)>\"", "type \"<random.number(1000,9999)>\""},
		},
		{
			name: "setClipboard and pasteText type the pasted text", yaml: "- setClipboard: hello\n- pasteText\n",
			want: []string{"copy \"hello\" to clipboard", "paste from clipboard\n  type \"<clipboard>\""},
		},
		{
			name: "AI commands",
			yaml: "- assertWithAI:\n    assertion: a login button is visible\n- assertNoDefectsWithAI\n- extractTextWithAI:\n    query: the order number\n    outputVariable: ord\n",
			want: []string{"see \"a login button is visible\" with ai", "assert no defects with ai", "read \"the order number\" with ai into \"ord\""},
		},
		{
			name: "extractTextWithAI without a variable uses Maestro's aiOutput", yaml: "- extractTextWithAI:\n    query: the order number\n",
			want: []string{"read \"the order number\" with ai into \"aiOutput\""},
		},
		{
			name: "inline runFlow", yaml: "- runFlow:\n    commands:\n      - tapOn: A\n      - tapOn: B\n",
			want: []string{"tap on \"A\"", "tap on \"B\""}, absent: []string{"# TODO"},
		},
		{
			name: "inline runFlow with a screen condition", yaml: "- runFlow:\n    when:\n      visible: B\n    commands:\n      - tapOn: B\n",
			want: []string{"if \"B\" appears\n    tap on \"B\""},
		},
		{
			name: "killApp", yaml: "- killApp\n- killApp: com.other.app\n",
			want: []string{"kill the app\n", "kill the app \"com.other.app\""},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML("appId: com.example.app\n---\n" + tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			assertStrictAndLint(t, probe)
			for _, w := range tc.want {
				assertContains(t, probe, w)
			}
			for _, a := range tc.absent {
				if strings.Contains(probe, a) {
					t.Errorf("output must not contain %q:\n%s", a, probe)
				}
			}
			if got := strings.Count(probe, "# TODO"); got != tc.wantTodos {
				t.Errorf("TODO lines: got %d, want %d:\n%s", got, tc.wantTodos, probe)
			}
			joined := strings.Join(warnings, "; ")
			if tc.wantWarn == "" && joined != "" {
				t.Errorf("unexpected warnings: %v", warnings)
			}
			if tc.wantWarn != "" && !strings.Contains(joined, tc.wantWarn) {
				t.Errorf("warnings %v do not contain %q", warnings, tc.wantWarn)
			}
		})
	}
}
