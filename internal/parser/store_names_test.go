package parser

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// storesInto says whether the line is exactly one `store text of ... as <name>` step that stores into name.
func storesInto(line, name string) bool {
	prog, err := ParseFile("test \"t\"\n  " + line + "\n")
	if err != nil || prog == nil || len(prog.Tests) != 1 || len(prog.Tests[0].Body) != 1 {
		return false
	}
	step, ok := prog.Tests[0].Body[0].(ActionStep)
	return ok && step.Verb == VerbStoreText && step.Name == name && step.Sel != nil
}

// The device pane offers `store text of <selector> as <name>` with a name it takes from the selector, and a name that is a word of the language is
// not a name: `store text of "Save" as save` is read as two steps, `... as if` is a parse error. testdata/store-names.json holds the words the pane
// must not use (`reserved`) and, for every word of the lexer's keyword table as an id and as a text, the line the pane writes (`cases`). The
// TypeScript tests (studio/frontend/device-view-tests) hold the pane to that table; this test holds the table to the lexer and the parser: `reserved`
// is exactly the keywords the parser does not take as a name, every keyword has its two cases, and every line is one store step into its name (FP-293).
func TestStoreNamesFixtureAgreesWithTheKeywordTableAndParses(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/store-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Reserved []string `json:"reserved"`
		Cases    []struct {
			Selector string `json:"selector"`
			Name     string `json:"name"`
			Line     string `json:"line"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}

	word := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	var want []string
	for w := range keywords {
		if !word.MatchString(w) {
			t.Fatalf("keyword %q is not one lower-case word: the pane's name rule does not cover it", w)
		}
		id, text := storesInto("store text of #x as "+w, w), storesInto("store text of \"X\" as "+w, w)
		if id != text {
			t.Fatalf("keyword %q is a name after an id (%v) but not after a text (%v), or the reverse", w, id, text)
		}
		if !id {
			want = append(want, w)
		}
	}
	sort.Strings(want)
	if !reflect.DeepEqual(fixture.Reserved, want) {
		t.Fatalf("reserved names differ from the keywords the parser refuses as a name.\nfixture: %q\nparser:  %q", fixture.Reserved, want)
	}
	if len(want) < 100 {
		t.Fatalf("only %d keywords refused as a name: the check does not see the keyword table", len(want))
	}

	have := map[string]bool{}
	suffixed := 0
	for _, c := range fixture.Cases {
		have[c.Selector] = true
		if c.Line != "store text of "+c.Selector+" as "+c.Name {
			t.Errorf("%s: line %q is not the store step for the name %q", c.Selector, c.Line, c.Name)
		}
		if !storesInto(c.Line, c.Name) {
			t.Errorf("%s: %q is not one store step into %q", c.Selector, c.Line, c.Name)
		}
		if strings.HasSuffix(c.Name, "_text") {
			suffixed++
		}
	}
	for w := range keywords {
		for _, sel := range []string{"#" + w, `"` + strings.ToUpper(w[:1]) + w[1:] + `"`} {
			if !have[sel] {
				t.Errorf("no case for the selector %s", sel)
			}
		}
	}
	if suffixed < 2*len(want)-4 {
		t.Errorf("%d names got a suffix, want about two for each of the %d reserved words", suffixed, len(want))
	}
}
