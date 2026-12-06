package parser

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The device pane puts a step at the editor cursor (studio/frontend/src/device-view/insertStep.ts). testdata/insert-places.json says, for a document
// and a cursor line, the text after the insert, or that nothing is inserted. This runs the same table through the real parser and counts the steps:
// an insert adds exactly one step, and a step put where the pane refuses to put it (outside every test body, in an examples table) is not one more
// step for the parser: it is dropped, or it is an error, with no warning of its own.

type placeCase struct {
	Name    string   `json:"name"`
	Lines   []string `json:"lines"`
	After   []string `json:"after"`
	Refused bool     `json:"refused"`
	Naive   []string `json:"naive"`
}

// stepCount is how many steps the parser keeps in the bodies of the tests, recipes, hooks and composite tests of src, or -1 when it does not parse
// (the same count as App.StepCount in studio/, which this package cannot import).
func stepCount(t *testing.T, src string) int {
	t.Helper()
	prog, err := ParseFile(src)
	if err != nil || prog == nil {
		return -1
	}
	var count func(steps []Step) int
	count = func(steps []Step) int {
		n := 0
		for _, s := range steps {
			n++
			switch st := s.(type) {
			case ConditionalStep:
				n += count(st.Then) + count(st.Else)
			case LoopStep:
				n += count(st.Body)
			case RetryStep:
				n += count(st.Body)
			}
		}
		return n
	}
	n := 0
	for _, x := range prog.Tests {
		n += count(x.Body)
	}
	for _, x := range prog.Hooks {
		n += count(x.Body)
	}
	for _, x := range prog.Recipes {
		n += count(x.Body)
	}
	for _, x := range prog.CompositeTests {
		n += count(x.Body)
	}
	return n
}

func TestInsertPlacesAgreeWithTheParser(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/insert-places.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []placeCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 10 {
		t.Fatalf("only %d cases: the table is not being read", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			before := stepCount(t, strings.Join(c.Lines, "\n")+"\n")
			if before < 0 {
				t.Fatalf("the document does not parse: %q", c.Lines)
			}
			if c.Refused {
				// What an insert there would have done: the step is not one more step for the parser.
				got := stepCount(t, strings.Join(c.Naive, "\n")+"\n")
				if got == before+1 {
					t.Errorf("the parser counts the step put at the refused place as one more step (%d to %d): the refusal is not needed", before, got)
				}
				return
			}
			if got := stepCount(t, strings.Join(c.After, "\n")+"\n"); got != before+1 {
				t.Errorf("after the insert the parser counts %d steps, want %d (before %d)", got, before+1, before)
			}
		})
	}
}
