package runner

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// counterClient is an app with a counter label: every tap raises it, and reading the label gives its value.
type counterClient struct {
	fakeAIClient
	count int
	taps  int
}

func (c *counterClient) Tap(context.Context, probelink.SelectorParam) error {
	c.taps++
	c.count++
	return nil
}

func (c *counterClient) ReadText(context.Context, probelink.SelectorParam) (string, error) {
	return strconv.Itoa(c.count), nil
}

func runValueSrc(t *testing.T, src string, client *counterClient, vars map[string]string) error {
	t.Helper()
	prog, err := parser.ParseFile("test \"t\"\n" + src)
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{client: client, vars: vars}
	return e.dispatchStep(context.Background(), nil, prog.Tests[0].Body[0])
}

// The acceptance fixture of FP-251: tap until the counter label shows 3. The body stores the label, the condition reads it back each iteration.
func TestRepeatUntilVariableEquals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		src      string
		start    int
		wantTaps int
		wantErr  string
	}{
		{"loops until the counter shows 3", "  repeat until \"<n>\" equals \"3\" up to 10 times\n    tap \"Inc\"\n    store text of #count as n\n", 0, 3, ""},
		{"already there: the body never runs", "  repeat until \"<n>\" equals \"3\"\n    tap \"Inc\"\n    store text of #count as n\n", 3, 0, ""},
		{"fails at the bound when it never shows", "  repeat until \"<n>\" equals \"30\" up to 4 times\n    tap \"Inc\"\n    store text of #count as n\n", 0, 4, `repeat until "<n>" equals "30": does not hold after 4 iterations`},
		{"while stops when the value changes", "  repeat while \"<n>\" does not equal \"2\" up to 10 times\n    tap \"Inc\"\n    store text of #count as n\n", 0, 2, ""},
		{"while stops at the bound without failing", "  repeat while \"<n>\" does not equal \"99\" up to 3 times\n    tap \"Inc\"\n    store text of #count as n\n", 0, 3, ""},
		{"contains", "  repeat until \"<n>\" contains \"2\" up to 10 times\n    tap \"Inc\"\n    store text of #count as n\n", 0, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &counterClient{count: tc.start}
			err := runValueSrc(t, tc.src, c, map[string]string{"n": strconv.Itoa(tc.start)})
			if tc.wantErr == "" && err != nil {
				t.Fatalf("err = %v", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
			}
			if c.taps != tc.wantTaps {
				t.Errorf("body ran %d times, want %d", c.taps, tc.wantTaps)
			}
		})
	}
}

func TestIfVariableComparison(t *testing.T) {
	vars := map[string]string{"n": "3", "e": "", "s": "all done"}
	for _, tc := range []struct {
		cond     string
		wantTaps int // 1: the then branch ran; 2: the otherwise branch ran (it taps twice)
	}{
		{`if "<n>" equals "3"`, 1},
		{`if "<n>" equals "4"`, 2},
		{`if "<n>" does not equal "4"`, 1},
		{`if "<n>" does not equal "3"`, 2},
		{`if "<s>" contains "done"`, 1},
		{`if "<s>" does not contain "done"`, 2},
		{`if "<e>" is empty`, 1},
		{`if "<n>" is empty`, 2},
		{`if "<n>" is not empty`, 1},
		{`if "<e>" is not empty`, 2},
		{`if "<n>" equals "<n>"`, 1},
	} {
		t.Run(tc.cond, func(t *testing.T) {
			c := &counterClient{}
			if err := runValueSrc(t, "  "+tc.cond+"\n    tap \"Then\"\n  otherwise\n    tap \"Else\"\n    tap \"Else\"\n", c, vars); err != nil {
				t.Fatal(err)
			}
			if c.taps != tc.wantTaps {
				t.Errorf("%d taps, want %d", c.taps, tc.wantTaps)
			}
		})
	}
}

// The condition reads the variable when it runs, so a `let` / stored value that changed between two ifs gives each its own answer.
func TestIfVariableComparisonReadsTheCurrentValue(t *testing.T) {
	vars := map[string]string{"n": "1"}
	c := &counterClient{}
	src := "  if \"<n>\" equals \"2\"\n    tap \"Then\"\n"
	if err := runValueSrc(t, src, c, vars); err != nil || c.taps != 0 {
		t.Fatalf("n=1: err %v taps %d", err, c.taps)
	}
	vars["n"] = "2"
	if err := runValueSrc(t, src, c, vars); err != nil || c.taps != 1 {
		t.Fatalf("n=2: err %v taps %d", err, c.taps)
	}
}

// The step line shows the script's own text, never a resolved value.
func TestValueConditionStepDescription(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  if \"<n>\" equals \"3\"\n    tap \"A\"\n  if \"<n>\" is not empty\n    tap \"A\"\n  repeat until \"<n>\" equals \"3\" up to 4 times\n    tap \"A\"\n  repeat while \"<s>\" contains \"x\"\n    tap \"A\"\n")
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{vars: map[string]string{"n": "SECRET-VALUE"}}
	for i, want := range []string{
		`if "<n>" equals "3"`,
		`if "<n>" is not empty`,
		`repeat until "<n>" equals "3" up to 4 times`,
		`repeat while "<s>" contains "x" up to 10 times`,
	} {
		got := e.stepDescription(prog.Tests[0].Body[i])
		if got != want {
			t.Errorf("step %d described %q, want %q", i, got, want)
		}
		if strings.Contains(got, "SECRET") {
			t.Errorf("step %d shows a variable's value: %q", i, got)
		}
	}
}
