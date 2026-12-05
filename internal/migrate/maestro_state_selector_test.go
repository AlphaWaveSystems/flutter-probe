package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-259: a Maestro selector with a text or an id and a state (enabled, checked, focused, selected) is written with the ProbeScript state word after the
// selector, and a selector with a text and an id is `"text" in #id`. Every line parses with the strict parser, and the state reaches the parsed selector.
func TestConvertYAML_StateAndCombinedSelectors(t *testing.T) {
	cases := []struct {
		name  string
		yaml  string
		want  string // the line the output holds
		state string // the Selector.State of the first step, "" for none
	}{
		{"enabled", "- tapOn:\n    text: Save\n    enabled: true\n", `tap on "Save" enabled`, "enabled"},
		{"enabled false is disabled", "- tapOn:\n    text: Save\n    enabled: false\n", `tap on "Save" disabled`, "disabled"},
		{"checked on an id", "- tapOn:\n    id: agree\n    checked: true\n", `tap on #agree checked`, "checked"},
		{"selected", "- tapOn:\n    text: Home\n    selected: true\n", `tap on "Home" selected`, "selected"},
		{"focused", "- tapOn:\n    id: email\n    focused: true\n", `tap on #email focused`, "focused"},
		{"long press", "- longPressOn:\n    text: Row\n    selected: true\n", `long press on "Row" selected`, "selected"},
		{"double tap", "- doubleTapOn:\n    id: x\n    enabled: true\n", `double tap on #x enabled`, "enabled"},
		{"with a scope", "- tapOn:\n    id: x\n    enabled: true\n    below: Email\n", `tap on #x below "Email" enabled`, "enabled"},
		{"with a regex text", "- tapOn:\n    text: \"Item.*\"\n    enabled: true\n", `tap on regex "Item.*" enabled`, "enabled"},
		{"optional", "- tapOn:\n    text: Save\n    enabled: true\n    optional: true\n", `tap on "Save" enabled if visible`, "enabled"},
		{"text and id", "- tapOn:\n    text: Save\n    id: save\n", `tap on "Save" in #save`, ""},
		{"text, id and state", "- tapOn:\n    text: Save\n    id: save\n    enabled: true\n", `tap on "Save" in #save enabled`, "enabled"},
		{"assert text and id", "- assertVisible:\n    text: Save\n    id: save\n", `see "Save" in #save`, ""},
		{"assert with a state keeps the check", "- assertVisible:\n    text: Save\n    enabled: true\n", `see "Save" is enabled`, ""},
		{"assert state on text and id", "- assertVisible:\n    text: Save\n    id: save\n    enabled: true\n", `see "Save" in #save is enabled`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(c.yaml)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(probe, c.want) {
				t.Errorf("missing %q in:\n%s", c.want, probe)
			}
			if strings.Contains(probe, "TODO") {
				t.Errorf("unexpected TODO in:\n%s", probe)
			}
			for _, w := range warnings {
				if strings.Contains(w, "dropped") || strings.Contains(w, "ignored") {
					t.Errorf("a key the converter consumed was reported as lost: %q", w)
				}
			}
			prog, err := parser.ParseFile(probe)
			if err != nil {
				t.Fatalf("the converted file must parse: %v\n%s", err, probe)
			}
			if a, ok := prog.Tests[0].Body[0].(parser.ActionStep); ok {
				if a.Sel == nil || a.Sel.State != c.state {
					t.Errorf("the parsed selector state = %+v; want %q\n%s", a.Sel, c.state, probe)
				}
			}
		})
	}
}

// A state that has no ProbeScript word is not lost without a word: the key is named in a warning and the selector is written without it.
func TestConvertYAML_StateWithNoWordIsReported(t *testing.T) {
	cases := []struct{ name, yaml, key string }{
		{"checked false", "- tapOn:\n    id: x\n    checked: false\n", "checked"},
		{"two states", "- tapOn:\n    text: Save\n    enabled: true\n    checked: true\n", "checked"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(c.yaml)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parser.ParseFile(probe); err != nil {
				t.Fatalf("must parse: %v\n%s", err, probe)
			}
			found := false
			for _, w := range warnings {
				if strings.Contains(w, c.key) {
					found = true
				}
			}
			if !found {
				t.Errorf("no warning names %q: %v\n%s", c.key, warnings, probe)
			}
		})
	}
}
