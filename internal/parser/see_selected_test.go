package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// `see "Home" is selected` says whether a tab, destination, chip or list tile is the selected one. "selected" is a word only right after the
// selector, so a variable or a recipe called selected keeps working elsewhere.
func TestSeeSelectedParses(t *testing.T) {
	cases := []struct {
		src     string
		negated bool
		sel     string
	}{
		{`see "Home" is selected`, false, "Home"},
		{`see "Home" selected`, false, "Home"},
		{`see #tab_home is selected`, false, "tab_home"},
		{`see the "Home" button is selected`, false, "Home"},
		{`see "Home" IS SELECTED`, false, "Home"},
		{`don't see "Home" is selected`, true, "Home"},
		{`dont see #tab_home is selected`, true, "tab_home"},
		{`see "Home" is selected optional`, false, "Home"},
	}
	for _, c := range cases {
		t.Run(c.src, func(t *testing.T) {
			prog := mustParse(t, "test \"t\"\n  "+c.src+"\n")
			a, ok := prog.Tests[0].Body[0].(parser.AssertStep)
			if !ok {
				t.Fatalf("step is %T, want an assertion", prog.Tests[0].Body[0])
			}
			if a.Check != parser.StateSelected || a.Negated != c.negated || a.Appearance != "" {
				t.Errorf("Check %v Negated %v Appearance %q; want selected, negated %v", a.Check, a.Negated, a.Appearance, c.negated)
			}
			if !strings.EqualFold(strings.TrimPrefix(a.Sel.Text, "#"), c.sel) {
				t.Errorf("selector text %q; want %q", a.Sel.Text, c.sel)
			}
		})
	}
}

// A quoted "selected" is still the text of a selector, and `selected` as a variable name keeps its meaning.
func TestSelectedStaysAnOrdinaryWordElsewhere(t *testing.T) {
	prog := mustParse(t, "test \"t\"\n  see \"selected\"\n  store \"x\" as selected\n  see \"<selected>\"\n")
	a := prog.Tests[0].Body[0].(parser.AssertStep)
	if a.Check != parser.StateNone || a.Sel.Text != "selected" {
		t.Errorf("see \"selected\": Check %v selector %q; want a plain see of the text", a.Check, a.Sel.Text)
	}
}

func TestSeeAppearanceParses(t *testing.T) {
	cases := []struct {
		src      string
		mode     string
		negated  bool
		optional bool
	}{
		{`see appearance dark`, "dark", false, false},
		{`see appearance light`, "light", false, false},
		{`see Appearance Dark`, "dark", false, false},
		{`don't see appearance dark`, "dark", true, false},
		{`dont see appearance light`, "light", true, false},
		{`see appearance dark optional`, "dark", false, true},
	}
	for _, c := range cases {
		t.Run(c.src, func(t *testing.T) {
			prog := mustParse(t, "test \"t\"\n  "+c.src+"\n")
			a, ok := prog.Tests[0].Body[0].(parser.AssertStep)
			if !ok {
				t.Fatalf("step is %T, want an assertion", prog.Tests[0].Body[0])
			}
			if !strings.EqualFold(a.Appearance, c.mode) || a.Negated != c.negated || a.Optional != c.optional {
				t.Errorf("Appearance %q Negated %v Optional %v; want %q %v %v", a.Appearance, a.Negated, a.Optional, c.mode, c.negated, c.optional)
			}
		})
	}
}

// Only dark and light are modes of what the device shows; the quoted text "appearance" stays a text selector.
func TestSeeAppearanceDoesNotCaptureOtherSteps(t *testing.T) {
	prog := mustParse(t, "test \"t\"\n  see \"appearance\"\n  see \"appearance\" is enabled\n")
	for i, st := range prog.Tests[0].Body {
		a := st.(parser.AssertStep)
		if a.Appearance != "" || a.Sel.Text != "appearance" {
			t.Errorf("step %d: Appearance %q selector %q; want the text selector \"appearance\"", i, a.Appearance, a.Sel.Text)
		}
	}
	if _, err := parser.ParseFile("test \"t\"\n  see appearance auto\n"); err == nil {
		t.Errorf("see appearance auto: want a parse error, the device only reports dark or light")
	}
}
