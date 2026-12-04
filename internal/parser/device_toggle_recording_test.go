package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// toggle appearance, toggle airplane mode, start recording and stop recording parse to their verbs (FP-240).
func TestParse_ToggleAndRecordingSteps(t *testing.T) {
	cases := []struct {
		step string
		verb parser.ActionVerb
		name string
	}{
		{"toggle appearance", parser.VerbToggleAppearance, ""},
		{"toggle airplane mode", parser.VerbToggleAirplaneMode, ""},
		{"start recording", parser.VerbStartRecording, ""},
		{`start recording "login-flow"`, parser.VerbStartRecording, "login-flow"},
		{"stop recording", parser.VerbStopRecording, ""},
	}
	for _, tc := range cases {
		t.Run(tc.step, func(t *testing.T) {
			prog := mustParse(t, "test \"t\"\n  "+tc.step+"\n  tap \"Next\"\n")
			body := prog.Tests[0].Body
			if len(body) != 2 {
				t.Fatalf("body has %d steps, want 2 (the step and the tap after it)", len(body))
			}
			a, ok := body[0].(parser.ActionStep)
			if !ok || a.Verb != tc.verb || a.Name != tc.name {
				t.Errorf("step = %#v, want verb %s name %q", body[0], tc.verb, tc.name)
			}
		})
	}
}

// A toggle that still names a selector is the old `toggle <selector>` step, so a Switch is not caught by the new words.
func TestParse_ToggleSelectorStaysAToggle(t *testing.T) {
	prog := mustParse(t, "test \"t\"\n  toggle \"Appearance\"\n  toggle #dark-switch\n")
	for i, s := range prog.Tests[0].Body {
		if a, ok := s.(parser.ActionStep); !ok || a.Verb != parser.VerbToggle {
			t.Errorf("step %d = %#v, want the toggle of a selector", i, s)
		}
	}
}

// Words after a step that takes none are an error, not dropped: `toggle appearance dark` is a likely mistake for `set appearance dark`.
func TestParse_ToggleAndRecordingRejectExtraWords(t *testing.T) {
	cases := []struct{ step, want string }{
		{"toggle appearance dark", "takes no argument"},
		{"toggle airplane mode on", "takes no argument"},
		{"stop recording now", "takes no argument"},
		{"start recording login", "expected an optional quoted name"},
		{`start recording "a" "b"`, "expected an optional quoted name"},
	}
	for _, tc := range cases {
		t.Run(tc.step, func(t *testing.T) {
			_, err := parser.ParseFile("test \"t\"\n  " + tc.step + "\n")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want one containing %q", err, tc.want)
			}
		})
	}
}
