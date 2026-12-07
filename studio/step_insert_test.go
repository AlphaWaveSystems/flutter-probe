package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// src joins the lines of a ProbeScript text.
func src(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

// The check is of structure, not of a count: each refused case below has exactly one step more than its `before` (the count the device pane used to
// compare), and is refused because a block lost its body, was split, or a step changed its place.
func TestCheckStepInsertAcceptsOnlyTheFileBeforePlusTheOneStep(t *testing.T) {
	a := NewApp()
	ifBlock := src(`test "t"`, `  if "A" appears`, `    tap "B"`)
	for _, c := range []struct {
		name, before, after, step, why string
	}{
		// accepted
		{"a step below a step", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  tap "A"`, `  see #x`), "see #x", ""},
		{"a step above the other steps (every line below moves)", src(`test "t"`, `  tap "A"`, `  tap "B"`), src(`test "t"`, `  see #x`, `  tap "A"`, `  tap "B"`), "see #x", ""},
		{"the first step of an empty test", src(`test "t"`), src(`test "t"`, `  see #x`), "see #x", ""},
		{"the first step of an if block", ifBlock, src(`test "t"`, `  if "A" appears`, `    see #x`, `    tap "B"`), "see #x", ""},
		{"the last step of an if block", ifBlock, src(`test "t"`, `  if "A" appears`, `    tap "B"`, `    see #x`), "see #x", ""},
		{"a step after an if block", ifBlock, src(`test "t"`, `  if "A" appears`, `    tap "B"`, `  see #x`), "see #x", ""},
		{"the first step of an otherwise block", src(`test "t"`, `  if "A" appears`, `    tap "B"`, `  otherwise`, `    tap "C"`), src(`test "t"`, `  if "A" appears`, `    tap "B"`, `  otherwise`, `    see #x`, `    tap "C"`), "see #x", ""},
		{"the first step of a repeat block, tabs", src(`test "t"`, "\trepeat 2 times", "\t\ttap \"B\""), src(`test "t"`, "\trepeat 2 times", "\t\tsee #x", "\t\ttap \"B\""), "see #x", ""},
		{"the first step of a retry block", src(`test "t"`, `    retry 3 times`, `        tap "B"`), src(`test "t"`, `    retry 3 times`, `        see #x`, `        tap "B"`), "see #x", ""},
		{"a step equal to its neighbour", src(`test "t"`, `  see #x`), src(`test "t"`, `  see #x`, `  see #x`), "see #x", ""},
		{"a step in a recipe and in a hook", src(`before each test`, `  open the app`, ``, `recipe "r"`, `  tap "A"`), src(`before each test`, `  open the app`, ``, `recipe "r"`, `  tap "A"`, `  see #x`), "see #x", ""},
		{"CRLF line ends", "test \"t\"\r\n  tap \"A\"\r\n", "test \"t\"\r\n  tap \"A\"\r\n  see #x\r\n", "see #x", ""},
		{"a file that did not parse and parses with the step in it", src(`test "t"`, `  tap "unterminated`), src(`test "t"`, `  tap "A"`, `  see #x`), "see #x", ""},

		// refused: one step more by count, but not the file before plus the step
		{"a new step that takes over the body of the step above it", ifBlock, src(`test "t"`, `  if "A" appears`, `  if "C" appears`, `    tap "B"`), `if "C" appears`, insertNotOneNewStep},
		{"between an if line and its body (2 spaces)", ifBlock, src(`test "t"`, `  if "A" appears`, `  see #x`, `    tap "B"`), "see #x", insertNotOneNewStep},
		{"between a repeat line and its body (4 spaces)", src(`test "t"`, `    repeat 2 times`, `        tap "B"`), src(`test "t"`, `    repeat 2 times`, `    see #x`, `        tap "B"`), "see #x", insertNotOneNewStep},
		{"between a retry line and its body (tabs)", src(`test "t"`, "\tretry 3 times", "\t\ttap \"B\""), src(`test "t"`, "\tretry 3 times", "\tsee #x", "\t\ttap \"B\""), "see #x", insertNotOneNewStep},
		{"between an otherwise line and its body", src(`test "t"`, `  if "A" appears`, `    tap "B"`, `  otherwise`, `    tap "C"`), src(`test "t"`, `  if "A" appears`, `    tap "B"`, `  otherwise`, `  see #x`, `    tap "C"`), "see #x", insertNotOneNewStep},
		{"two spaces between two steps of a 4-space block: the block is split", src(`test "t"`, `  if "A" appears`, `    tap "B"`, `    tap "C"`), src(`test "t"`, `  if "A" appears`, `    tap "B"`, `  see #x`, `    tap "C"`), "see #x", insertNotOneNewStep},
		{"three spaces in a 2-space body: read as a recipe call", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  tap "A"`, `   see #x`), "see #x", insertNotOneNewStep},
		{"the step is there but a step moved from then to otherwise", src(`test "t"`, `  if "A" appears`, `    tap "B"`, `    tap "C"`, `  otherwise`, `    tap "D"`), src(`test "t"`, `  if "A" appears`, `    tap "B"`, `  otherwise`, `    tap "C"`, `    tap "D"`, `    see #x`), "see #x", insertNotOneNewStep},
		{"the step is there but a step moved into the block above", src(`test "t"`, `  repeat 2 times`, `    tap "B"`, `  tap "C"`), src(`test "t"`, `  repeat 2 times`, `    tap "B"`, `    tap "C"`, `  see #x`), "see #x", insertNotOneNewStep},
		{"one more step, but another one", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  tap "A"`, `  see #y`), "see #x", insertNotOneNewStep},
		{"the step and a change to another step", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  tap "B"`, `  see #x`), "see #x", insertNotOneNewStep},
		{"the step in place of another step", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  see #x`), "see #x", insertNotOneNewStep},
		{"outside every body: dropped by the parser", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  tap "A"`, `see #x`), "see #x", insertNotOneNewStep},
		{"into the code of a dart block", src(`test "t"`, `  run dart:`, `    print(1);`), src(`test "t"`, `  run dart:`, `    see #x`, `    print(1);`), "see #x", insertNotOneNewStep},
		{"two steps", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  tap "A"`, `  see #x`, `  see #x`), "see #x", insertNotOneNewStep},
		{"nothing inserted", ifBlock, ifBlock, "see #x", insertNotOneNewStep},
		{"a file that did not parse, parses now, and has no such step", src(`test "t"`, `  tap "unterminated`), src(`test "t"`, `  tap "A"`), "see #x", insertNotOneNewStep},
		{"a file that did not parse, parses now, and the step holds the steps below it", src(`test "t"`, `  tap "unterminated`), src(`test "t"`, `  if "Q" appears`, `    tap "B"`), `if "Q" appears`, insertNotOneNewStep},

		// refused: the step's own text
		{"a step that takes the steps below it as its body", src(`test "t"`, `  tap "A"`, `    tap "B"`), src(`test "t"`, `  if "Q" appears`, `    tap "B"`), `if "Q" appears`, insertNotOneNewStep},
		{"a line break in the step", src(`test "t"`), src(`test "t"`, `  see #x`, `  tap #y`), "see #x\n  tap #y", insertNotAStep},
		{"a carriage return in the step", src(`test "t"`), src(`test "t"`, `  see #x`), "see #x\r", insertNotAStep},
		{"an empty step", src(`test "t"`), src(`test "t"`), "", insertNotAStep},
		{"a step that is two steps: a keyword as the name of a store", src(`test "t"`), src(`test "t"`, `  store text of "Save" as save`), `store text of "Save" as save`, insertNotAStep},
		{"a step that does not parse", src(`test "t"`), src(`test "t"`, `  tap "unterminated`), `tap "unterminated`, insertNotAStep},
		{"a step with a step inside it", src(`test "t"`), src(`test "t"`, `  tap "A" within 5 seconds`), `tap "A" within 5 seconds`, insertNotAStep},

		// refused: the file
		{"the file does not parse before or after", src(`test "t"`, `  tap "unterminated`), src(`test "t"`, `  tap "unterminated`, `  see #x`), "see #x", insertFileUnparsed},
		{"the file parsed and does not with the step", src(`test "t"`, `  tap "A"`), src(`test "t"`, `  tap "A`, `  see #x`), "see #x", insertBreaksParse},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := a.CheckStepInsert(c.before, c.after, c.step)
			if want := (StepInsertVerdict{OK: c.why == "", Why: c.why}); got != want {
				t.Errorf("CheckStepInsert = %+v, want %+v\nbefore:\n%s\nafter:\n%s", got, want, c.before, c.after)
			}
		})
	}
}

// The outline has every step the parser keeps, with the body it is in and how deep: the steps of an if and of its otherwise, of repeat and retry,
// of a step with a time limit, of the device blocks of a composite test, of recipes and hooks. A step the outline did not have could change or
// vanish without the check seeing it.
func TestStepOutlineHasEveryStepWithItsBodyAndDepth(t *testing.T) {
	text := src(
		`before each test`, `  open the app`, ``,
		`recipe "r"`, `  tap "A"`, ``,
		`test "t"`,
		`  if "A" appears`, `    tap "B"`, `  otherwise`, `    tap "C"`,
		`  repeat 2 times`, `    tap "D"`,
		`  retry 3 times`, `    tap "E"`,
		`  run dart:`, `    print(1);`,
		`  tap "F" within 5 seconds`, ``,
		`composite test "c"`, `  devices:`, `    A: "x"`, `    B: "y"`,
		`  A:`, `    tap "G"`, `    if "H" appears`, `      tap "I"`,
		`  B:`, `    see "J"`,
	)
	entries, ok := stepOutline(text)
	if !ok {
		t.Fatal("the text does not parse")
	}
	var got []string
	for _, e := range entries {
		got = append(got, fmt.Sprintf("%d %s %s", e.Depth, e.Role, e.Kind))
	}
	want := []string{
		"0  Program",
		"1 Recipes RecipeDef", "2 Body ActionStep",
		"1 Hooks HookDef", "2 Body ActionStep",
		"1 Tests TestDef",
		"2 Body ConditionalStep", "3 Then ActionStep", "3 Else ActionStep",
		"2 Body LoopStep", "3 Body ActionStep",
		"2 Body RetryStep", "3 Body ActionStep",
		"2 Body DartBlock",
		"2 Body TimedStep", "3 Inner ActionStep",
		"1 CompositeTests CompositeTestDef",
		"2 Body DeviceStep", "3 Step ActionStep",
		"2 Body DeviceStep", "3 Step ConditionalStep", "4 Then ActionStep",
		"2 Body DeviceStep", "3 Step AssertStep",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("outline:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Each step's own text is in its entry, and its line number is not: the same steps one line lower are the same outline.
	for _, letter := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"} {
		n := 0
		for _, e := range entries {
			if strings.Contains(e.Sig, `"`+letter+`"`) {
				n++
			}
		}
		if n == 0 {
			t.Errorf("no entry holds the text %q", letter)
		}
	}
	lower, _ := stepOutline("\n" + text)
	if len(lower) != len(entries) {
		t.Fatalf("one line lower: %d entries, want %d", len(lower), len(entries))
	}
	for i := range entries {
		if lower[i] != entries[i] {
			t.Errorf("entry %d differs when the text is one line lower: %+v, %+v", i, lower[i], entries[i])
		}
	}
	if _, ok := stepOutline(src(`test "t"`, `  tap "unterminated`)); ok {
		t.Error("a text that does not parse has an outline")
	}
}

type placeCase struct {
	Name    string   `json:"name"`
	Lines   []string `json:"lines"`
	Step    string   `json:"step"`
	EOL     string   `json:"eol"`
	After   []string `json:"after"`
	Refused bool     `json:"refused"`
	Naive   []string `json:"naive"`
}

func (c placeCase) text(lines []string) string {
	eol := c.EOL
	if eol == "" {
		eol = "\n"
	}
	return strings.Join(lines, eol) + eol
}

// testdata/insert-places.json says, for a document and a cursor line, the text after the device pane's insert (`after`), or that the pane puts
// nothing there (`refused`); `naive` is the text a step written at the cursor line's own indentation would give. The TypeScript tests
// (studio/frontend/device-view-tests) hold the pane to `after`; this holds the table to the parser through the check Studio asks before it changes
// the editor: every `after` is the document plus exactly the one step, and no `naive` is, so the placement rules and the refusals are needed.
func TestInsertPlacesFixtureThroughTheCheck(t *testing.T) {
	raw, err := os.ReadFile("../testdata/insert-places.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []placeCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	accepted, naive, crlf := 0, 0, 0
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			before := c.text(c.Lines)
			if _, ok := stepOutline(before); !ok {
				t.Fatalf("the document does not parse: %q", c.Lines)
			}
			if c.EOL == "\r\n" {
				crlf++
			}
			if c.Refused == (c.After != nil) {
				t.Fatal("a case is refused or has an after, not both and not neither")
			}
			if c.After != nil {
				accepted++
				if got := a.CheckStepInsert(before, c.text(c.After), c.Step); !got.OK {
					t.Errorf("the insert is refused (%s):\n%s", got.Why, c.text(c.After))
				}
			}
			if c.Naive != nil {
				naive++
				if got := a.CheckStepInsert(before, c.text(c.Naive), c.Step); got.OK {
					t.Errorf("the step at the cursor line's own indentation is accepted, so the rule is not needed:\n%s", c.text(c.Naive))
				}
			}
		})
	}
	if accepted < 25 || naive < 20 || crlf < 4 {
		t.Fatalf("%d accepted, %d naive and %d CRLF cases: the table is not being read", accepted, naive, crlf)
	}
}

// Every line the device pane can write (testdata/step-forms.json, held to the builder by the TypeScript tests) is a step the check takes: put below
// a step of a test, it is accepted. A form the check called "not a step" could never be inserted.
func TestEveryStepFormIsAStepForTheCheck(t *testing.T) {
	raw, err := os.ReadFile("../testdata/step-forms.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string  `json:"name"`
		Line *string `json:"line"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	n := 0
	for _, c := range cases {
		if c.Line == nil {
			continue
		}
		n++
		before := src(`test "t"`, `  if "A" appears`, `    tap "B"`)
		if got := a.CheckStepInsert(before, src(`test "t"`, `  if "A" appears`, `    `+*c.Line, `    tap "B"`), *c.Line); !got.OK {
			t.Errorf("%s: %q is refused (%s)", c.Name, *c.Line, got.Why)
		}
	}
	if n < 25 {
		t.Fatalf("only %d lines: the table is not being read", n)
	}
}
