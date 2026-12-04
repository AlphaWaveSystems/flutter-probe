package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestRepeatWhileUntilParses(t *testing.T) {
	for _, tc := range []struct {
		name, src, cond string
		until           bool
		max             int
	}{
		{"while, default bound", `repeat while "More" appears`, "More", false, 10},
		{"while without appears", `repeat while "More"`, "More", false, 10},
		{"until", `repeat until "Done" appears`, "Done", true, 10},
		{"id condition", `repeat until #done`, "#done", true, 10},
		{"explicit bound", `repeat while "More" appears up to 3 times`, "More", false, 3},
		{"bound without times", `repeat until "Done" up to 25`, "Done", true, 25},
		{"upper case keywords", `REPEAT WHILE "More" appears UP TO 2 TIMES`, "More", false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, ok := firstTest(t, "  "+tc.src+"\n    tap \"A\"\n")[0].(parser.LoopStep)
			if !ok || l.Condition != tc.cond || l.Until != tc.until || l.Max != tc.max || len(l.Body) != 1 {
				t.Fatalf("step = %+v", l)
			}
		})
	}
}

func TestRepeatWhileUntilErrors(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"no condition", `repeat while`, "expects a quoted text"},
		{"bound zero", `repeat while "A" up to 0 times`, "at least 1"},
		{"bound not a number", `repeat while "A" up to many times`, "expects a number"},
		{"up without to", `repeat while "A" up 3 times`, "up to N times"},
		{"trailing words", `repeat until "A" appears quickly`, "unexpected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parser.ParseFile("test \"t\"\n  " + tc.src + "\n    tap \"A\"\n")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// The counted form is unchanged, and carries no condition.
func TestRepeatCountedFormUnchanged(t *testing.T) {
	l := firstTest(t, "  repeat 3 times\n    tap \"A\"\n")[0].(parser.LoopStep)
	if l.Count != 3 || l.Condition != "" || l.Max != 0 {
		t.Fatalf("loop = %+v", l)
	}
}
