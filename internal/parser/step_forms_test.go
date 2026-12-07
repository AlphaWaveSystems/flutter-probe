package parser_test

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// The lines in testdata/step-forms.json are what the device pane writes for each step form it offers (tap, see, a state check, wait until, store
// text, a tap inside a keyed parent, a tap at a point). The TypeScript tests (studio/frontend/device-view-tests) assert that table against the
// builder; this test asserts that every line the builder writes parses as exactly one step of the kind the form stands for, and that the
// parts read back as what the pane put in (FP-293). A refused request has line null and writes nothing.
func TestStepFormsFixtureParsesAsOneStepOfItsKind(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/step-forms.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string `json:"name"`
		Request struct {
			Form     string   `json:"form"`
			Selector string   `json:"selector"`
			State    string   `json:"state"`
			Scope    string   `json:"scope"`
			VarName  string   `json:"name"`
			XPct     *float64 `json:"xPct"`
			YPct     *float64 `json:"yPct"`
		} `json:"request"`
		Line *string `json:"line"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 40 {
		t.Fatalf("fixture too small: %d cases", len(cases))
	}
	states := map[string]parser.StateCheck{
		"enabled": parser.StateEnabled, "disabled": parser.StateDisabled, "checked": parser.StateChecked, "focused": parser.StateFocused,
		"selected": parser.StateSelected, "filled": parser.StateFilled, "empty": parser.StateEmpty,
	}
	seen := map[string]int{}
	for _, c := range cases {
		if c.Line == nil {
			continue // refused by the builder, nothing is inserted
		}
		seen[c.Request.Form]++
		r := c.Request
		t.Run(c.Name, func(t *testing.T) {
			if strings.ContainsAny(*c.Line, "\n\r") {
				t.Fatalf("line contains a line break: %q", *c.Line)
			}
			prog, err := parser.ParseFile("test \"t\"\n  " + *c.Line + "\n")
			if err != nil {
				t.Fatalf("parse error for %q: %v", *c.Line, err)
			}
			if len(prog.Tests) != 1 || len(prog.Tests[0].Body) != 1 {
				t.Fatalf("want one test with one step for %q, got %+v", *c.Line, prog.Tests)
			}
			switch step := prog.Tests[0].Body[0].(type) {
			case parser.ActionStep:
				switch r.Form {
				case "tap":
					if step.Verb != parser.VerbTap || step.Sel == nil || step.At != nil {
						t.Fatalf("%q: want a tap of a selector, got %+v", *c.Line, step)
					}
				case "tap-in":
					want := strings.TrimPrefix(r.Scope, "#")
					if step.Verb != parser.VerbTap || step.Sel == nil || step.Sel.Container != want || !step.Sel.RefID {
						t.Fatalf("%q: want a tap inside the id %q, got %+v", *c.Line, want, step.Sel)
					}
				case "store":
					if step.Verb != parser.VerbStoreText || step.Name != r.VarName || step.Sel == nil {
						t.Fatalf("%q: want store_text into %q, got verb %v name %q", *c.Line, r.VarName, step.Verb, step.Name)
					}
				case "tap-at":
					if step.Verb != parser.VerbTap || step.At == nil || !step.At.Percent {
						t.Fatalf("%q: want a tap at a percent point, got %+v", *c.Line, step)
					}
					wantX, wantY := math.Min(100, math.Max(0, math.Round(*r.XPct))), math.Min(100, math.Max(0, math.Round(*r.YPct)))
					if step.At.X != wantX || step.At.Y != wantY {
						t.Fatalf("%q: point %+v, want %v,%v", *c.Line, step.At, wantX, wantY)
					}
				default:
					t.Fatalf("%q: form %q parsed as an action step", *c.Line, r.Form)
				}
			case parser.AssertStep:
				if step.Negated || step.Count != 0 {
					t.Fatalf("%q: want a plain see, got %+v", *c.Line, step)
				}
				switch r.Form {
				case "see":
					if step.Check != parser.StateNone {
						t.Fatalf("%q: a see has no state check, got %v", *c.Line, step.Check)
					}
				case "see-state":
					if step.Check != states[r.State] {
						t.Fatalf("%q: state check %v, want %v", *c.Line, step.Check, states[r.State])
					}
				default:
					t.Fatalf("%q: form %q parsed as an assertion", *c.Line, r.Form)
				}
			case parser.WaitStep:
				if r.Form != "wait" || step.Kind != parser.WaitAppears || step.Pattern != "" {
					t.Fatalf("%q: want wait until ... appears, got %+v", *c.Line, step)
				}
			default:
				t.Fatalf("%q: step is %T", *c.Line, step)
			}
		})
	}
	for _, form := range []string{"tap", "see", "wait", "see-state", "tap-in", "store", "tap-at"} {
		if seen[form] == 0 {
			t.Errorf("the fixture has no parsed case of the form %q", form)
		}
	}
}
