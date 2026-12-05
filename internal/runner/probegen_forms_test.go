package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-242: the golden of the annotation forms that were added for the grammar productions with no annotation form (annotation_forms in
// probe_gen/test/fixtures). Linting only proves a line parses; a line the parser reads as a recipe call (a spelling it does not know) parses
// too. This reads the golden with the strict parser and checks every step is the step it was written to be.
func TestProbeGenAnnotationFormsParseAsTheirSteps(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "probe_gen", "test", "fixtures", "annotation_forms.probe.golden"))
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(src))
	if err != nil {
		t.Fatalf("the golden does not parse: %v", err)
	}

	var verbs []parser.ActionVerb
	var recipeCalls []string
	var mocks, httpCalls, travels, waits, loops, conds int
	var walk func(steps []parser.Step)
	walk = func(steps []parser.Step) {
		for _, s := range steps {
			switch st := s.(type) {
			case parser.ActionStep:
				verbs = append(verbs, st.Verb)
			case parser.RecipeCall:
				recipeCalls = append(recipeCalls, st.Name)
			case parser.MockBlock:
				mocks++
			case parser.HTTPCallStep:
				httpCalls++
			case parser.TravelStep:
				travels++
			case parser.WaitStep:
				waits++
			case parser.LoopStep:
				loops++
				walk(st.Body)
			case parser.ConditionalStep:
				conds++
				walk(st.Then)
				walk(st.Else)
			}
		}
	}
	for _, td := range prog.Tests {
		walk(td.Body)
	}

	// The only recipe call is the one written on purpose (the recipe with its named arguments); any other would be a spelling the parser
	// does not know, read as a call to a recipe that does not exist.
	if len(recipeCalls) != 1 || recipeCalls[0] != "add item <arg>" {
		t.Errorf("recipe calls = %q, want only the call of the recipe \"add item\"", recipeCalls)
	}

	count := map[parser.ActionVerb]int{}
	for _, v := range verbs {
		count[v]++
	}
	want := map[parser.ActionVerb]int{
		parser.VerbPressDeviceKey:     4,
		parser.VerbSetAppearance:      2,
		parser.VerbRotate:             2,
		parser.VerbSetFontScale:       2,
		parser.VerbToggleAppearance:   1,
		parser.VerbToggleAirplaneMode: 1,
		parser.VerbStartRecording:     2,
		parser.VerbStopRecording:      1,
		parser.VerbUnsetPermission:    1,
		parser.VerbUnsetAllPerms:      1,
		parser.VerbErase:              3,
		parser.VerbCopyText:           2,
		parser.VerbKill:               1,
		parser.VerbClearAppData:       1,
		parser.VerbOpenLink:           1,
		parser.VerbTakeShot:           1,
		parser.VerbCompareShot:        2,
		parser.VerbDoubleTap:          3,
		parser.VerbLongPress:          3,
		parser.VerbSwipe:              5,
		parser.VerbScroll:             4, // three with until, one inside the repeat
	}
	for verb, n := range want {
		if count[verb] != n {
			t.Errorf("%s steps = %d, want %d", verb, count[verb], n)
		}
	}
	if waits != 3 { // wait until idle, and the two "appears matching"
		t.Errorf("wait steps = %d, want 3", waits)
	}
	if mocks != 4 || httpCalls != 3 || travels != 2 {
		t.Errorf("mocks=%d http calls=%d travels=%d, want 4, 3 and 2", mocks, httpCalls, travels)
	}
	if loops != 4 || conds != 5 {
		t.Errorf("loops=%d conditionals=%d, want 4 and 5", loops, conds)
	}

	// The details a plain step count would not show.
	for _, td := range prog.Tests {
		for _, s := range td.Body {
			switch st := s.(type) {
			case parser.ActionStep:
				if st.Verb == parser.VerbSwipe && st.Direction == "up" && st.Sel != nil {
					if st.StartPercent != 80 || st.Percent != 30 {
						t.Errorf("swipe up from/over = %d/%d, want 80/30", st.StartPercent, st.Percent)
					}
				}
				if st.Verb == parser.VerbTap && st.Sel != nil && st.Sel.Text == "Item" && (st.Repeat != 3 || st.EveryMs != 200) {
					t.Errorf("tap \"Item\" repeat = %d every %d ms, want 3 every 200", st.Repeat, st.EveryMs)
				}
				if st.Verb == parser.VerbScroll && st.Until != nil && st.Until.Text != "Terms" && st.Until.Text != "#top_banner" {
					t.Errorf("scroll until target = %q", st.Until.Text)
				}
			case parser.TravelStep:
				if len(st.Waypoints) == 2 && st.Duration != 10 {
					t.Errorf("travel duration = %v, want 10", st.Duration)
				}
			}
		}
	}
}

// The edge-case golden (annotation_forms_edges): the strings with quotes and backslashes read back as the text that was written, the
// boundary values arrive as written, and the forms next to the modifiers keep every part.
func TestProbeGenAnnotationFormsEdgesReadBack(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "probe_gen", "test", "fixtures", "annotation_forms_edges.probe.golden"))
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(string(src))
	if err != nil {
		t.Fatalf("the golden does not parse: %v", err)
	}
	var actions []parser.ActionStep
	var waits []parser.WaitStep
	var travels []parser.TravelStep
	var mocks []parser.MockBlock
	var walk func([]parser.Step)
	walk = func(steps []parser.Step) {
		for _, s := range steps {
			switch st := s.(type) {
			case parser.ActionStep:
				actions = append(actions, st)
			case parser.WaitStep:
				waits = append(waits, st)
			case parser.TravelStep:
				travels = append(travels, st)
			case parser.MockBlock:
				mocks = append(mocks, st)
			case parser.LoopStep:
				walk(st.Body)
			case parser.ConditionalStep:
				walk(st.Then)
			case parser.RetryStep:
				walk(st.Body)
			case parser.TimedStep:
				walk([]parser.Step{st.Inner})
			}
		}
	}
	for _, td := range prog.Tests {
		walk(td.Body)
	}
	find := func(verb parser.ActionVerb, ok func(parser.ActionStep) bool) *parser.ActionStep {
		for i := range actions {
			if actions[i].Verb == verb && ok(actions[i]) {
				return &actions[i]
			}
		}
		return nil
	}
	if a := find(parser.VerbOpen, func(a parser.ActionStep) bool { return a.AppID != "" }); a == nil || len(a.Args) != 3 || a.Args[0] != `say "hi"` || a.Args[1] != `back\slash` || a.Args[2] != "two words" {
		t.Errorf("open the app arguments did not read back: %+v", a)
	}
	if a := find(parser.VerbStartRecording, func(parser.ActionStep) bool { return true }); a == nil || a.Name != `a "quoted" name` {
		t.Errorf("start recording name: %+v", a)
	}
	if a := find(parser.VerbTap, func(a parser.ActionStep) bool { return a.Sel != nil && a.Sel.Match == parser.MatchRegex }); a == nil || a.Sel.Text != `Order \d+ "x"` {
		t.Errorf("regex selector text did not read back: %+v", a)
	}
	if a := find(parser.VerbTap, func(a parser.ActionStep) bool { return a.Sel != nil && a.Sel.Match == parser.MatchExact }); a == nil || a.Sel.Text != `She said "no"` {
		t.Errorf("exact selector text did not read back: %+v", a)
	}
	if len(waits) < 1 || waits[0].Pattern != `\$[0-9]+\.[0-9]{2}` {
		t.Errorf("wait matching pattern did not read back: %+v", waits)
	}
	if a := find(parser.VerbCompareShot, func(a parser.ActionStep) bool { return a.BaselinePath != "" }); a == nil || a.BaselinePath != `base lines/a "b".png` {
		t.Errorf("baseline path did not read back: %+v", a)
	}
	// Boundaries.
	if a := find(parser.VerbTap, func(a parser.ActionStep) bool { return a.Sel == nil && a.Repeat == 50 }); a == nil || a.EveryMs != 10000 {
		t.Errorf("tap at, 50 times every 10000 ms: %+v", a)
	}
	if a := find(parser.VerbSwipe, func(a parser.ActionStep) bool { return a.At != nil && a.At.Percent && a.At.X == 0 && a.At.Y == 100 }); a == nil || a.EndAt.X != 100 || a.DurationMs != 1 {
		t.Errorf("swipe between the corners over 1 ms: %+v", a)
	}
	if a := find(parser.VerbSwipe, func(a parser.ActionStep) bool { return a.StartPercent == 1 }); a == nil || a.Percent != 100 {
		t.Errorf("swipe from 1 over 100 percent: %+v", a)
	}
	if a := find(parser.VerbCompareShot, func(a parser.ActionStep) bool { return a.MatchPercent == 0.5 }); a == nil {
		t.Errorf("compare within 0.5 percent not read back")
	}
	if len(travels) != 2 || travels[0].Duration != 0.5 || travels[0].Waypoints[0].Lat != "-90.0" || travels[1].Duration != 2.5 {
		t.Errorf("travel boundaries: %+v", travels)
	}
	if len(mocks) != 2 || mocks[0].DelayMs != 1000 || !mocks[1].Fail || mocks[1].Path != `/a "b"` {
		t.Errorf("mock boundaries: %+v", mocks)
	}
	// The modifiers keep every part of the form they follow.
	if a := find(parser.VerbTap, func(a parser.ActionStep) bool { return a.Sel != nil && a.Sel.Text == "Save" && a.Optional }); a == nil ||
		a.Sel.State != "enabled" || a.At == nil || a.At.X != 10 || a.Repeat != 3 || !a.IfVisible {
		t.Errorf("optional tap with state, point, repeat and if visible: %+v", a)
	}
	if a := find(parser.VerbTap, func(a parser.ActionStep) bool { return a.Sel != nil && strings.TrimPrefix(a.Sel.Text, "#") == "go" }); a == nil || a.Sel.State != "focused" {
		t.Errorf("tap #go focused within 5 seconds: %+v", a)
	}
	if a := find(parser.VerbDrag, func(parser.ActionStep) bool { return true }); a == nil || a.Sel.Match != parser.MatchExact || a.To.Kind != parser.SelectorContaining {
		t.Errorf("drag with an exact source and a containing target: %+v", a)
	}
}
