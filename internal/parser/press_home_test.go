package parser_test

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-179: `press home`, `background the app [for N seconds]` and the longer rotate values parse with the strict parser.
func TestPressHomeBackgroundRotate(t *testing.T) {
	tests := []struct {
		name string
		step string
		verb parser.ActionVerb
		ms   int
		word string
	}{
		{"press home", "press home", parser.VerbPressHome, 0, ""},
		{"background default", "background the app", parser.VerbBackgroundApp, 1000, ""},
		{"background app", "background app for 3 seconds", parser.VerbBackgroundApp, 3000, ""},
		{"background fractional", "background the app for 0.5 seconds", parser.VerbBackgroundApp, 500, ""},
		{"rotate reverse landscape", "rotate reverse-landscape", parser.VerbRotate, 0, "reverse-landscape"},
		{"rotate landscape", "rotate landscape", parser.VerbRotate, 0, "landscape"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prog, err := parseStrict("test \"t\"\n  " + tt.step + "\n")
			if err != nil {
				t.Fatal(err)
			}
			a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
			if !ok || a.Verb != tt.verb || a.DurationMs != tt.ms || a.Name != tt.word {
				t.Fatalf("got %#v", prog.Tests[0].Body[0])
			}
		})
	}
}

func TestBackgroundLineErrorsAndRecipes(t *testing.T) {
	for _, src := range []string{"background the app for", "background the app for soon seconds", "background the app now", "background the app for 601 seconds"} {
		if _, err := parseStrict("test \"t\"\n  " + src + "\n"); err == nil {
			t.Errorf("%q must be a parse error", src)
		}
	}
	// a recipe whose name starts with background, or press home with more words, stays a recipe call
	for _, src := range []string{"background colour", "press home screen"} {
		prog, err := parseStrict("test \"t\"\n  " + src + "\n")
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if _, ok := prog.Tests[0].Body[0].(parser.ActionStep); ok {
			t.Errorf("%q must stay a recipe call", src)
		}
	}
}

func parseStrict(src string) (*parser.Program, error) { return parser.ParseFile(src) }
