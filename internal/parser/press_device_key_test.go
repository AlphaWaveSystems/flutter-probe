package parser_test

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-256: `press lock|power|volume up|volume down` are device-key steps; every other `press ...` line keeps its meaning.
func TestPressDeviceKeySteps(t *testing.T) {
	for _, tt := range []struct{ step, name string }{
		{"press lock", "lock"},
		{"press power", "power"},
		{"press volume up", "volume up"},
		{"press volume down", "volume down"},
		{"press Volume Up", "volume up"},
		{"press LOCK", "lock"},
	} {
		t.Run(tt.step, func(t *testing.T) {
			prog, err := parseStrict("test \"t\"\n  " + tt.step + "\n  see \"x\"\n")
			if err != nil {
				t.Fatal(err)
			}
			a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
			if !ok || a.Verb != parser.VerbPressDeviceKey || a.Name != tt.name {
				t.Fatalf("got %#v, want press_device_key %q", prog.Tests[0].Body[0], tt.name)
			}
			if len(prog.Tests[0].Body) != 2 {
				t.Fatalf("the next line must stay a step of its own, got %d steps", len(prog.Tests[0].Body))
			}
		})
	}
}

// A line that goes on after the key, or spells it differently, is still a recipe call, as it was before FP-256.
func TestPressDeviceKeyNearMissesStayRecipeCalls(t *testing.T) {
	for _, src := range []string{"press lock screen", "press volume", "press volume loud", "press volume up now", "press the power", `press "lock"`, "press power button"} {
		prog, err := parseStrict("test \"t\"\n  " + src + "\n")
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if a, ok := prog.Tests[0].Body[0].(parser.ActionStep); ok && a.Verb == parser.VerbPressDeviceKey {
			t.Errorf("%q must stay a recipe call, got %#v", src, a)
		}
	}
}

// The keys at the end of a block (a dedent) and at the end of the file are steps too.
func TestPressDeviceKeyAtTheEndOfABlockAndFile(t *testing.T) {
	prog, err := parseStrict("test \"t\"\n  repeat 2 times\n    press volume down\n  press lock")
	if err != nil {
		t.Fatal(err)
	}
	if len(prog.Tests[0].Body) != 2 {
		t.Fatalf("got %d steps: %#v", len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	loop, ok := prog.Tests[0].Body[0].(parser.LoopStep)
	if !ok || len(loop.Body) != 1 {
		t.Fatalf("loop = %#v", prog.Tests[0].Body[0])
	}
	if in, ok := loop.Body[0].(parser.ActionStep); !ok || in.Verb != parser.VerbPressDeviceKey || in.Name != "volume down" {
		t.Fatalf("inner = %#v", loop.Body[0])
	}
	last, ok := prog.Tests[0].Body[1].(parser.ActionStep)
	if !ok || last.Verb != parser.VerbPressDeviceKey || last.Name != "lock" {
		t.Fatalf("last = %#v", prog.Tests[0].Body[1])
	}
}
