package main

import "testing"

// StepCount is the parser's own count of the steps in a text, so a step that the parser drops (one outside every body) does not add to it.
func TestStepCountCountsTheStepsTheParserKeeps(t *testing.T) {
	a := NewApp()
	for _, c := range []struct {
		name, src string
		want      int
	}{
		{"a test with two steps", "test \"t\"\n  open the app\n  tap \"A\"\n", 2},
		{"an empty test", "test \"t\"\n", 0},
		{"an upper-case header is a test", "TEST \"t\"\n  tap \"A\"\n", 1},
		{"two tests, a recipe and a hook", "before each test\n  open the app\n\nrecipe \"r\"\n  tap \"A\"\n\ntest \"a\"\n  see \"x\"\n\ntest \"b\"\n  see \"y\"\n  see \"z\"\n", 5},
		{"nested steps are counted", "test \"t\"\n  repeat 2 times\n    tap \"A\"\n    tap \"B\"\n", 3},
		{"a step outside every body is dropped, not counted", "test \"t\"\n  tap \"A\"\ntap \"lost\"\n", 1},
		{"a text that does not parse", "test \"t\"\n  tap \"unterminated\n", -1},
		{"nothing", "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := a.StepCount(c.src); got != c.want {
				t.Errorf("StepCount = %d, want %d", got, c.want)
			}
		})
	}
}
