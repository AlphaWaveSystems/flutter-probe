package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-241: a childOf inside a childOf is a chain of containers, containsDescendants with several items is one `containing ... and ...`, an id with a ${NAME} in
// it stays as the #id, and copyTextFrom with a containment selector copies by that selector. Every line converted parses with the strict parser.
func TestConvertYAML_SelectorChainsFP241(t *testing.T) {
	cases := []struct {
		name, yaml, want string
	}{
		{"nested childOf", "- tapOn: {text: Buy, childOf: {id: row, childOf: {id: list}}}", `tap on "Buy" in #row in #list`},
		{"three levels", "- tapOn: {id: buy, childOf: {text: Row, childOf: {text: List, childOf: {id: page}}}}", `tap on #buy in "Row" in "List" in #page`},
		{"plain text operands", "- tapOn: {text: Buy, childOf: {text: Row, childOf: List}}", `tap on "Buy" in "Row" in "List"`},
		{"assertVisible chain", "- assertVisible: {text: Buy, childOf: {id: row, childOf: {id: list}}}", `see "Buy" in #row in #list`},
		{"long press chain", "- longPressOn: {text: Buy, childOf: {text: Row, childOf: {text: List}}}", `long press on "Buy" in "Row" in "List"`},
		{"two descendants", "- tapOn: {id: card, containsDescendants: [{text: A}, {text: B}]}", `tap on #card containing "A" and "B"`},
		{"three descendants with an id", "- tapOn: {text: Row, containsDescendants: [{text: A}, {id: star}, B]}", `tap on "Row" containing "A" and #star and "B"`},
		{"an id with a variable", `- tapOn: {id: "card_${N}"}`, `tap on #card_${N}`},
		{"an id that is a variable", `- tapOn: {id: "${ROW_ID}"}`, `tap on #${ROW_ID}`},
		{"a variable in a scope", `- tapOn: {text: Buy, childOf: {id: "${ROW_ID}", childOf: {id: list}}}`, `tap on "Buy" in #${ROW_ID} in #list`},
		{"a variable text in a chain", `- tapOn: {text: "${ITEM}", childOf: {text: Row, childOf: {id: list}}}`, `tap on "${ITEM}" in "Row" in #list`},
		{"copyTextFrom childOf", "- copyTextFrom: {text: Total, childOf: {id: card}}", `copy text of "Total" in #card to clipboard`},
		{"copyTextFrom chain", "- copyTextFrom: {id: price, childOf: {id: row, childOf: {id: list}}}", `copy text of #price in #row in #list to clipboard`},
		{"copyTextFrom containsDescendants", "- copyTextFrom: {id: card, containsDescendants: [{text: A}, {text: B}]}", `copy text of #card containing "A" and "B" to clipboard`},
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
			if strings.Contains(probe, "TODO") {
				t.Errorf("the selector converts, got a TODO:\n%s", probe)
			}
			for _, w := range warns {
				if !strings.Contains(w, "env variables") {
					t.Errorf("unexpected warning %q:\n%s", w, probe)
				}
			}
			if _, err := parser.ParseFile(probe); err != nil {
				t.Errorf("must parse: %v\n%s", err, probe)
			}
		})
	}
}

// What has no ProbeScript form stays a visible TODO with a warning, never a selector with a part missing.
func TestConvertYAML_SelectorChainsNotConvertedFP241(t *testing.T) {
	for name, yaml := range map[string]string{
		"a chain level with a state":      "- tapOn: {text: Buy, childOf: {id: row, enabled: true, childOf: {id: list}}}",
		"a chain level with a relation":   "- tapOn: {text: Buy, childOf: {id: row, below: {text: Header}}}",
		"an output variable in an id":     "- tapOn: {id: \"${output.id}\"}",
		"an id with a dash in a chain":    "- tapOn: {text: Buy, childOf: {id: row, childOf: {id: my-list}}}",
		"an empty list of descendants":    "- tapOn: {id: card, containsDescendants: []}",
		"a descendant with another key":   "- tapOn: {id: card, containsDescendants: [{text: A, index: 1}]}",
		"copyTextFrom below stays a TODO": "- copyTextFrom: {id: price, below: {text: Total}}",
	} {
		t.Run(name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML("---\n" + yaml + "\n")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(probe, "TODO") || len(warns) == 0 {
				t.Errorf("want a TODO and a warning, got warnings %v:\n%s", warns, probe)
			}
			if strings.Contains(probe, " in #list") || strings.Contains(probe, "containing") {
				t.Errorf("a half-converted selector slipped through:\n%s", probe)
			}
		})
	}
}
