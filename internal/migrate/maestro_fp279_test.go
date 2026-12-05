package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

// FP-279: Maestro's inputText types at the caret of the focused field, so the text is added to what the field already holds, and
// `eraseText: 3` then `inputText: XY` leaves the rest plus XY. ProbeScript's `type "x"` with no target does the same, while `type "x" into #f` sets the
// whole text; the converter therefore writes the plain `type "x"` after the tap that focused the field, never `into`.
func TestConvertYAML_FP279_InputTextIsAPlainType(t *testing.T) {
	cases := []struct {
		name   string
		yaml   string
		lines  string // the step lines of the single test, joined with newlines, in order
		absent []string
	}{
		{
			name:  "a tap on an id then inputText",
			yaml:  "- tapOn:\n    id: email\n- inputText: \"user@test.com\"\n",
			lines: "tap on #email\ntype \"user@test.com\"",
		},
		{
			name:  "a tap on a text then inputText",
			yaml:  "- tapOn: Search\n- inputText: shoes\n",
			lines: "tap on \"Search\"\ntype \"shoes\"",
		},
		{
			name:  "eraseText then inputText keeps the order the caret needs",
			yaml:  "- tapOn:\n    id: field\n- eraseText: 3\n- inputText: XY\n",
			lines: "tap on #field\nerase 3 characters\ntype \"XY\"",
		},
		{
			name:  "two fields in a row",
			yaml:  "- tapOn:\n    id: a\n- inputText: one\n- tapOn:\n    id: b\n- inputText: two\n",
			lines: "tap on #a\ntype \"one\"\ntap on #b\ntype \"two\"",
		},
		{
			name:  "two inputText steps after one tap go to the same field one after the other",
			yaml:  "- tapOn:\n    id: a\n- inputText: one\n- inputText: two\n",
			lines: "tap on #a\ntype \"one\"\ntype \"two\"",
		},
		{
			name:  "inputText with no tap before it is the same plain type",
			yaml:  "- inputText: hello\n",
			lines: "type \"hello\"",
		},
		{
			name:  "text with a quote and a variable",
			yaml:  "- tapOn:\n    id: note\n- inputText: 'say \"hi\" ${NAME}'\n",
			lines: "tap on #note\ntype \"say \\\"hi\\\" ${NAME}\"",
		},
		{
			name:  "inputText after a tap on an indexed field is still the focused field",
			yaml:  "- tapOn: {id: field, index: 1}\n- inputText: abc\n",
			lines: "tap on 2nd #field\ntype \"abc\"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, _, err := migrate.ConvertYAML("appId: com.example.app\n---\n" + tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			assertStrictAndLint(t, probe)
			var steps []string
			for _, l := range strings.Split(probe, "\n") {
				if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "test ") {
					steps = append(steps, l)
				}
			}
			if got := strings.Join(steps, "\n"); got != tc.lines {
				t.Errorf("steps:\n%s\nwant:\n%s\n(full output)\n%s", got, tc.lines, probe)
			}
			if strings.Contains(probe, " into ") {
				t.Errorf("`type ... into` replaces the whole text and must not be written for inputText:\n%s", probe)
			}
		})
	}
}

// A text entry after a tap that could not be converted still has no field to act on: it is the TODO it was before.
func TestConvertYAML_FP279_UnconvertedTapStillFlagsTheText(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("appId: com.example.app\n---\n- tapOn: {point: \"50%,50%\", relativePoint: true}\n- inputText: x\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probe, "# TODO") {
		t.Errorf("an unconverted tap must stay flagged:\n%s", probe)
	}
}
