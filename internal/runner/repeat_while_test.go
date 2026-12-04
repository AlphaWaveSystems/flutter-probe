package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// loopClient answers See from a script (true = the text is on screen) and counts the taps of the loop body.
// After the script runs out it keeps answering with the last value.
type loopClient struct {
	fakeAIClient
	visible []bool
	sees    int
	taps    int
	seeErr  error
}

func (c *loopClient) See(context.Context, probelink.SeeParams) error {
	if c.seeErr != nil {
		return c.seeErr
	}
	i := c.sees
	if i >= len(c.visible) {
		i = len(c.visible) - 1
	}
	c.sees++
	if c.visible[i] {
		return nil
	}
	return errors.New("not visible")
}

func (c *loopClient) Tap(context.Context, probelink.SelectorParam) error {
	c.taps++
	return nil
}

func runLoopSrc(t *testing.T, line string, client *loopClient) error {
	t.Helper()
	prog, err := parser.ParseFile("test \"t\"\n  " + line + "\n    tap \"Next\"\n")
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{client: client, vars: map[string]string{}}
	return e.dispatchStep(context.Background(), nil, prog.Tests[0].Body[0])
}

func TestRepeatWhileAndUntil(t *testing.T) {
	for _, tc := range []struct {
		name     string
		line     string
		visible  []bool
		wantTaps int
		wantErr  string
	}{
		{"while stops when the text is gone", `repeat while "More" appears`, []bool{true, true, false}, 2, ""},
		{"while never starts when the text is not there", `repeat while "More" appears`, []bool{false}, 0, ""},
		{"while stops at the default bound of 10", `repeat while "More" appears`, []bool{true}, 10, ""},
		{"while stops at an explicit bound", `repeat while "More" appears up to 3 times`, []bool{true}, 3, ""},
		{"until stops when the text shows up", `repeat until "Done" appears`, []bool{false, false, true}, 2, ""},
		{"until never runs when the text is already there", `repeat until "Done"`, []bool{true}, 0, ""},
		{"until fails at the bound when the text never shows", `repeat until "Done" appears up to 4 times`, []bool{false}, 4, `not visible after 4 iterations`},
		{"until that shows up on the last allowed check passes", `repeat until "Done" appears up to 2 times`, []bool{false, false, true}, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &loopClient{visible: tc.visible}
			err := runLoopSrc(t, tc.line, c)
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

// A dead connection is not "the text is gone": it must surface, not end the loop quietly.
func TestRepeatWhileSurfacesConnectionErrors(t *testing.T) {
	c := &loopClient{visible: []bool{true}, seeErr: errors.New("write tcp: broken pipe")}
	if err := runLoopSrc(t, `repeat while "More" appears`, c); err == nil {
		t.Fatal("a connection error ended the loop as if the text were gone")
	}
}

func TestRepeatWhileStepDescription(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  repeat while \"More\"\n    tap \"Next\"\n  repeat until #done up to 3 times\n    tap \"Next\"\n")
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{vars: map[string]string{}}
	for i, want := range []string{`repeat while "More" appears up to 10 times`, `repeat until "#done" appears up to 3 times`} {
		if got := e.stepDescription(prog.Tests[0].Body[i]); got != want {
			t.Errorf("step %d described %q, want %q", i, got, want)
		}
	}
}
