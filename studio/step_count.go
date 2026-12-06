package main

import "github.com/alphawavesystems/flutter-probe/internal/parser"

// StepCount is how many steps the given ProbeScript text holds in the bodies of its tests, recipes, hooks and composite tests, counting the steps
// nested in `if`, `repeat`, `retry` and device blocks, or -1 when the text does not parse. It reads nothing and runs nothing. The device pane checks an
// insert with it: the text with the new step must parse into exactly one step more than before, or the step is not put in (a step that lands outside
// every body is dropped by the parser without an error, and only the count shows it).
func (a *App) StepCount(content string) int {
	prog, err := parser.ParseFile(content)
	if err != nil || prog == nil {
		return -1
	}
	n := 0
	for _, t := range prog.Tests {
		n += countSteps(t.Body)
	}
	for _, h := range prog.Hooks {
		n += countSteps(h.Body)
	}
	for _, r := range prog.Recipes {
		n += countSteps(r.Body)
	}
	for _, c := range prog.CompositeTests {
		n += countSteps(c.Body)
	}
	return n
}

func countSteps(steps []parser.Step) int {
	n := 0
	for _, s := range steps {
		n++
		switch st := s.(type) {
		case parser.ConditionalStep:
			n += countSteps(st.Then) + countSteps(st.Else)
		case parser.LoopStep:
			n += countSteps(st.Body)
		case parser.RetryStep:
			n += countSteps(st.Body)
		case parser.DeviceStep:
			n += countSteps([]parser.Step{st.Step})
		}
	}
	return n
}
