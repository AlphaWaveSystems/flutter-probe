package parser_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-251: `if "<a>" equals "<b>"` and `repeat while|until "<a>" equals "<b>"` compare text the script holds, with the comparisons of `assert`.
func TestValueConditionParses(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		op        parser.ValueOp
		left      string
		right     string
	}{
		{"equals", `if "<n>" equals "3"`, parser.ValueEquals, "<n>", "3"},
		{"is equal", `if "<n>" is equal "3"`, parser.ValueEquals, "<n>", "3"},
		{"does not equal", `if "<n>" does not equal "3"`, parser.ValueNotEquals, "<n>", "3"},
		{"is not equal", `if "<n>" is not equal "3"`, parser.ValueNotEquals, "<n>", "3"},
		{"contains", `if "<s>" contains "ok"`, parser.ValueContains, "<s>", "ok"},
		{"does not contain", `if "<s>" does not contain "ok"`, parser.ValueNotContains, "<s>", "ok"},
		{"is empty", `if "<s>" is empty`, parser.ValueEmpty, "<s>", ""},
		{"is not empty", `if "<s>" is not empty`, parser.ValueNotEmpty, "<s>", ""},
		{"upper case", `IF "<n>" EQUALS "3"`, parser.ValueEquals, "<n>", "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := firstTest(t, "  "+tc.src+"\n    tap \"A\"\n  otherwise\n    tap \"B\"\n")[0].(parser.ConditionalStep)
			if !ok || c.Value == nil || c.Value.Op != tc.op || c.Value.Left != tc.left || c.Value.Right != tc.right {
				t.Fatalf("step = %+v", c)
			}
			if c.Condition != "" || c.Platform != "" || c.Response != nil || len(c.Then) != 1 || len(c.Else) != 1 {
				t.Fatalf("a value condition also set another form: %+v", c)
			}
		})
	}
}

func TestValueConditionLoopParses(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		until     bool
		max       int
		op        parser.ValueOp
	}{
		{"until equals", `repeat until "<n>" equals "3"`, true, 10, parser.ValueEquals},
		{"until with a bound", `repeat until "<n>" equals "3" up to 6 times`, true, 6, parser.ValueEquals},
		{"while not equal", `repeat while "<n>" does not equal "3" up to 4 times`, false, 4, parser.ValueNotEquals},
		{"while empty", `repeat while "<n>" is empty up to 2`, false, 2, parser.ValueEmpty},
		{"until contains", `repeat until "<s>" contains "done"`, true, 10, parser.ValueContains},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, ok := firstTest(t, "  "+tc.src+"\n    tap \"A\"\n")[0].(parser.LoopStep)
			if !ok || l.Value == nil || l.Value.Op != tc.op || l.Until != tc.until || l.Max != tc.max || len(l.Body) != 1 || l.Condition != "" {
				t.Fatalf("step = %+v", l)
			}
		})
	}
}

// The text forms are unchanged: a quoted text with `appears` (or nothing) is still a condition on the screen.
func TestValueConditionLeavesTextFormsAlone(t *testing.T) {
	for _, src := range []string{`if "Equals" appears`, `if "Not empty"`, `if "contains"`} {
		c, ok := firstTest(t, "  "+src+"\n    tap \"A\"\n")[0].(parser.ConditionalStep)
		if !ok || c.Value != nil || c.Condition == "" {
			t.Errorf("%s parsed as %+v", src, c)
		}
	}
	l := firstTest(t, "  repeat while \"More\" appears up to 3 times\n    tap \"A\"\n")[0].(parser.LoopStep)
	if l.Value != nil || l.Condition != "More" {
		t.Errorf("text loop parsed as %+v", l)
	}
}

func TestValueConditionErrors(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"missing right side", `if "<n>" equals`, "quoted text to compare"},
		{"does without not", `if "<n>" does "3"`, `after "does"`},
		{"not without a word", `if "<n>" not "3"`, `after "not"`},
		{"loop missing right side", `repeat until "<n>" equals`, "quoted text to compare"},
		{"loop trailing words", `repeat until "<n>" equals "3" quickly`, "unexpected"},
		{"loop empty with trailing words", `repeat while "<n>" is empty quickly`, "unexpected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parser.ParseFile("test \"t\"\n  " + tc.src + "\n    tap \"A\"\n")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
