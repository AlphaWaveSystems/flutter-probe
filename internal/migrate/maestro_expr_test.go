package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestConvertYAML_JavaScriptExpressionsFP165(t *testing.T) {
	tests := []struct {
		name, yaml string
		want       []string
		notWant    []string
		envWarn    string // expected in the env warning ("" = no env warning at all)
	}{
		{"output var is a TODO", "- tapOn: ${output.name}\n", []string{"is a JavaScript expression", "# TODO"}, []string{"uses Maestro env"}, ""},
		{"copiedText becomes the clipboard", "- inputText: ${maestro.copiedText}\n", []string{`type "<clipboard>"`}, []string{"JavaScript expression", "uses Maestro env"}, ""},
		{"expression with Math", "- inputText: ${'a' + Math.random()}\n", []string{"JavaScript expression"}, []string{"uses Maestro env"}, ""},
		{"string literal folds", "- inputText: ${'hello'}\n", []string{`type "hello"`}, []string{"TODO", "uses Maestro env"}, ""},
		{"number literal folds", "- inputText: ${42}\n", []string{`type "42"`}, []string{"TODO"}, ""},
		{"plain name stays an env reference", "- inputText: ${USER}\n", []string{`type "${USER}"`, "uses Maestro env variables (USER)"}, []string{"TODO"}, "USER"},
		{"mixed keeps only the name in the warning", "- inputText: ${USER}\n- inputText: ${output.x}\n", []string{"uses Maestro env variables (USER)"}, []string{"variables (USER, output.x)"}, "USER"},
		{"runScript", "- runScript: setup.js\n", []string{"# TODO: runScript setup.js runs JavaScript", "run dart:"}, nil, ""},
		{"runScript map", "- runScript:\n    file: setup.js\n", []string{"runScript setup.js"}, nil, ""},
		{"assertTrue", "- assertTrue: ${output.x == 1}\n", []string{"# TODO: assertTrue ${output.x == 1} is a JavaScript condition"}, []string{"uses Maestro env"}, ""},
		{"assertTrue name equals text", "- assertTrue: ${NAME == 'abc'}\n", []string{`assert "${NAME}" equals "abc"`}, []string{"TODO"}, "NAME"},
		{"assertTrue not equal", "- assertTrue: ${A != B}\n", []string{`assert "${A}" does not equal "${B}"`}, []string{"TODO"}, "A"},
		{"assertTrue number", "- assertTrue: ${COUNT === 3}\n", []string{`assert "${COUNT}" equals "3"`}, []string{"TODO"}, "COUNT"},
		{"assertTrue dotted stays a TODO", "- assertTrue: ${output.x == 'a'}\n", []string{"# TODO: assertTrue"}, nil, ""},
		{"assertTrue with an operator stays a TODO", "- assertTrue: ${A > 1}\n", []string{"# TODO: assertTrue"}, nil, ""},
		{"evalScript names the closest feature", "- evalScript: ${output.x = 'a'}\n", []string{"store \"value\" as name", "run dart:"}, []string{"uses Maestro env"}, ""},
		{"evalScript with http.get points to call", "- evalScript: ${output.r = http.get('https://x.test/a')}\n", []string{"# TODO: evalScript", "call GET|POST|PUT|PATCH|DELETE", "and store json"}, nil, ""},
		{"evalScript with http.post points to call", "- evalScript: ${http.post('https://x.test/a', {headers: {A: 'b'}})}\n", []string{"# TODO: evalScript", "with header"}, nil, ""},
		{"evalScript without http has no call hint", "- evalScript: ${output.x = 'a'}\n", []string{"# TODO: evalScript"}, []string{"call GET"}, ""},
		{"evalScript with a name that only ends in http has no call hint", "- evalScript: ${myhttp.get = 1}\n", []string{"# TODO: evalScript"}, []string{"call GET"}, ""},
		{"copyTextFrom by id", "- copyTextFrom:\n    id: price\n", []string{"copy text of #price to clipboard"}, []string{"TODO"}, ""},
		{"copyTextFrom by text", "- copyTextFrom:\n    text: Total\n", []string{`copy text of "Total" to clipboard`}, []string{"TODO"}, ""},
		{"copyTextFrom with a position stays a TODO", "- copyTextFrom:\n    id: price\n    below: Total\n", []string{"# TODO: copyTextFrom #price"}, []string{"copy text of"}, ""},
		{"copyTextFrom with an unquoted expression parses", "- copyTextFrom: ${x}\n", []string{"copyTextFrom ${x}"}, nil, ""},
		{"unquoted value with a colon-space parses", "- evalScript: ${output.o = {a: 1}}\n", []string{"evalScript"}, nil, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(probe+"\n"+strings.Join(warns, "\n"), w) {
					t.Errorf("missing %q:\n%s\n%v", w, probe, warns)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(probe+"\n"+strings.Join(warns, "\n"), w) {
					t.Errorf("must not contain %q:\n%s\n%v", w, probe, warns)
				}
			}
			if _, err := parser.ParseFile(probe); err != nil {
				t.Errorf("generated ProbeScript does not parse: %v\n%s", err, probe)
			}
		})
	}
}

func TestConvertYAML_JavaScriptEdgesFP165(t *testing.T) {
	// a quote inside an unquoted expression survives the YAML retry
	probe, _, err := migrate.ConvertYAML("- evalScript: ${output.o = {a: 'x'}}\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probe, "{a: 'x'}") {
		t.Errorf("quoted text must be kept intact:\n%s", probe)
	}
	// a TODO line that mentions ${NAME} is not a use of NAME
	_, warns, _ := migrate.ConvertYAML("- runScript: x.js\n- evalScript: ${USER_NAME}\n")
	if strings.Contains(strings.Join(warns, ";"), "uses Maestro env") {
		t.Errorf("a ${NAME} only inside a TODO comment is not an env use: %v", warns)
	}
	// each literal form folds to its own value
	for yaml, want := range map[string]string{
		"- inputText: ${'ab'}\n":   `type "ab"`,
		"- inputText: ${\"cd\"}\n": `type "cd"`,
		"- inputText: ${-7}\n":     `type "-7"`,
		"- inputText: ${3.5}\n":    `type "3.5"`,
	} {
		p, _, _ := migrate.ConvertYAML(yaml)
		if !strings.Contains(p, want) {
			t.Errorf("%s: want %s in\n%s", yaml, want, p)
		}
	}
}
