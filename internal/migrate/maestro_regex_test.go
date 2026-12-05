package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-258: a Maestro text selector is a regular expression that matches the whole text. The converter writes the `regex` form for what a substring would
// widen, and the plain text for what a substring already says. Every line it writes parses with the strict parser.
func TestConvertYAML_RegexSelectorsUseTheRegexForm(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want []string // lines the output holds
		no   []string // text the output must not hold
	}{
		{"starts with", "- tapOn: \"Item.*\"\n", []string{`tap on regex "Item.*"`}, []string{"TODO"}},
		{"ends with", "- tapOn: \".*Item\"\n", []string{`tap on regex ".*Item"`}, []string{"TODO"}},
		{"digit run with a hash", "- tapOn: \"Order #\\\\d+\"\n", []string{`tap on regex "Order #\\d+"`}, []string{"TODO"}},
		{"assert", "- assertVisible: \"Item \\\\d+\"\n", []string{`see regex "Item \\d+"`}, []string{"TODO"}},
		{"assert not", "- assertNotVisible: \"Item.*\"\n", []string{`don't see regex "Item.*"`}, []string{"TODO"}},
		{"map text", "- tapOn:\n    text: \"Row \\\\d+\"\n", []string{`tap on regex "Row \\d+"`}, []string{"TODO"}},
		{"map text with a scope", "- tapOn:\n    text: \"Row \\\\d+\"\n    below: \"Header\"\n", []string{`tap on regex "Row \\d+" below "Header"`}, []string{"TODO"}},
		{"alternation", "- tapOn: \"Yes|No\"\n", []string{`tap on regex "Yes|No"`}, []string{"TODO"}},
		{"optional becomes if visible", "- tapOn:\n    text: \"Item.*\"\n    optional: true\n", []string{`tap on regex "Item.*" if visible`}, []string{"TODO"}},
		// What a substring already says stays plain text, as before.
		{"contains", "- tapOn: \".*Continue.*\"\n", []string{`tap on "Continue"`}, []string{"regex", "TODO"}},
		{"plain text", "- tapOn: \"Login\"\n", []string{`tap on "Login"`}, []string{"regex", "TODO"}},
		{"escaped dot", "- tapOn: \"time\\\\.\"\n", []string{`tap on "time."`}, []string{"regex", "TODO"}},
		// A wait has no regex form: it keeps its TODO, now pointing at the form that exists.
		{"wait stays a TODO", "- extendedWaitUntil:\n    visible: \"Got.*it\"\n", []string{"# TODO: Maestro matches", "see regex"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			probe, _, err := migrate.ConvertYAML(c.yaml)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(probe, w) {
					t.Errorf("missing %q in:\n%s", w, probe)
				}
			}
			for _, n := range c.no {
				if strings.Contains(probe, n) {
					t.Errorf("unexpected %q in:\n%s", n, probe)
				}
			}
			if _, err := parser.ParseFile(probe); err != nil {
				t.Errorf("the converted file must parse: %v\n%s", err, probe)
			}
		})
	}
}

// The regular expression survives the round trip: what the converter writes parses back to the same pattern.
func TestConvertYAML_RegexSelectorRoundTrip(t *testing.T) {
	for _, pat := range []string{`Item.*`, `Order #\d+`, `Item \d+`, `(a|b) \[x\]`} {
		yaml := "- tapOn: \"" + strings.ReplaceAll(pat, `\`, `\\`) + "\"\n"
		probe, _, err := migrate.ConvertYAML(yaml)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := parser.ParseFile(probe)
		if err != nil {
			t.Fatalf("%q: %v\n%s", pat, err, probe)
		}
		a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
		if !ok || a.Sel == nil || a.Sel.Match != parser.MatchRegex || a.Sel.Text != pat {
			t.Errorf("%q came back as %+v; want the regex mode and the same pattern\n%s", pat, a.Sel, probe)
		}
	}
}
