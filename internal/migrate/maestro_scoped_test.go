package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-173: Maestro's relative and container selectors become ProbeScript scoped selectors instead of a dropped key or a TODO.
func TestConvertYAML_ScopedSelectors(t *testing.T) {
	cases := []struct {
		name, yaml, want string
	}{
		{"below text", "- tapOn: {text: Buy, below: {text: Header}}", `tap on "Buy" below "Header"`},
		{"below plain text", "- tapOn: {text: Buy, below: Header}", `tap on "Buy" below "Header"`},
		{"above id", "- tapOn: {id: buy, above: {id: footer}}", `tap on #buy above #footer`},
		{"leftOf", "- tapOn: {text: Back, leftOf: {text: Next}}", `tap on "Back" left of "Next"`},
		{"rightOf", "- tapOn: {text: Next, rightOf: {text: Back}}", `tap on "Next" right of "Back"`},
		{"childOf text", "- tapOn: {text: Buy, childOf: {text: Alpha}}", `tap on "Buy" in "Alpha"`},
		{"childOf id", "- tapOn: {id: buy, childOf: {id: card}}", `tap on #buy in #card`},
		{"containsChild", "- tapOn: {id: card, containsChild: {text: Alpha}}", `tap on #card containing "Alpha"`},
		{"containsDescendants one", "- tapOn: {id: card, containsDescendants: [{text: Alpha}]}", `tap on #card containing "Alpha"`},
		{"assertVisible", "- assertVisible: {text: Buy, childOf: {id: card}}", `see "Buy" in #card`},
		{"assertNotVisible", "- assertNotVisible: {text: Buy, below: {text: Header}}", `don't see "Buy" below "Header"`},
		{"long press", "- longPressOn: {text: Buy, childOf: {text: Alpha}}", `long press on "Buy" in "Alpha"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML("---\n" + c.yaml + "\n")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(probe, c.want) {
				t.Errorf("missing %q in:\n%s", c.want, probe)
			}
			if strings.Contains(probe, "TODO") || len(warns) != 0 {
				t.Errorf("the selector converts cleanly, got warnings %v:\n%s", warns, probe)
			}
			if _, err := parser.ParseFile(probe); err != nil {
				t.Errorf("must parse: %v\n%s", err, probe)
			}
		})
	}
}

// A scoping selector that ProbeScript has no word for stays reported, never dropped silently.
func TestConvertYAML_ScopedSelectorsNotConverted(t *testing.T) {
	for name, yaml := range map[string]string{
		"a descendant with a state": "- tapOn: {id: card, containsDescendants: [{text: A}, {text: B, enabled: true}]}",
		"a nested relation":         "- tapOn: {text: Buy, below: {text: Header, enabled: true}}",
		"an id with a dash":         "- tapOn: {text: Buy, childOf: {id: my-card}}",
		"two scoping keys":          "- tapOn: {text: Buy, below: Header, above: Footer}",
		"a scoping key and index":   "- tapOn: {text: Buy, below: Header, index: 1}",
	} {
		t.Run(name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML("---\n" + yaml + "\n")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(probe, "TODO") || len(warns) == 0 {
				t.Errorf("want a TODO and a warning, got warnings %v:\n%s", warns, probe)
			}
		})
	}
}
