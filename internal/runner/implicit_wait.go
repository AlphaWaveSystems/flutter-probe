package runner

import (
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// isNotFoundError reports whether err says the step's target was not on screen
// (as opposed to being on screen in the wrong state, or a connection problem).
func isNotFoundError(err error) bool {
	if err == nil || isWebViewStepError(err) {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Widget not found") ||
		strings.Contains(msg, "but none of them is on screen") ||
		(strings.Contains(msg, "Expected to see") && strings.Contains(msg, "was not found"))
}

// isTransientAssertion reports a Flutter debug assertion thrown because the tree was caught
// mid-rebuild or mid-paint (an element with no render object yet, a boundary that needs
// paint): the same step succeeds a frame later.
func isTransientAssertion(err error) bool {
	if err == nil || isWebViewStepError(err) {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Failed assertion") &&
		(strings.Contains(msg, "_renderObject != null") || strings.Contains(msg, "debugNeedsPaint"))
}

// implicitWaitable reports whether a step should be retried while its target is
// missing: actions on a selector and a plain (non-negated, non-native) `see`.
// Steps that already tolerate absence (`if visible`, `optional`) and explicit waits
// are left alone.
func implicitWaitable(step parser.Step) bool {
	if isWebViewStep(step) {
		return false // the WebView steps are not part of the widget implicit wait
	}
	switch s := step.(type) {
	case parser.ActionStep:
		if s.Sel == nil || s.IfVisible || s.Optional {
			return false
		}
		switch s.Verb {
		case parser.VerbTap, parser.VerbType, parser.VerbLongPress, parser.VerbDoubleTap, parser.VerbClear, parser.VerbDrag:
			return true
		}
	case parser.AssertStep:
		return !s.Negated && !s.Native && !s.Optional && s.Count == 0 && s.Appearance == ""
	}
	return false
}

// isStateCheckStep reports a `see "X" is enabled|disabled|checked|focused|selected|filled|empty` or `contains` step.
func isStateCheckStep(step parser.Step) bool {
	a, ok := step.(parser.AssertStep)
	return ok && a.Check != parser.StateNone && !a.WithAI && !a.Native
}

// isStateMismatch reports the agent's answer to a state check whose target is there but not in the asked state yet
// (the agent words it `"X" is disabled`, `is not checked`, `contains "a", not "b"`, ...). A refusal ("cannot be evaluated",
// "not a checkable control") is not a mismatch and is never retried.
func isStateMismatch(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, m := range []string{" is disabled", " is enabled", " is not checked", " is checked", " is not selected", " is selected",
		" does not have focus", " has focus", " is empty", " is filled", `, not "`} {
		if strings.Contains(msg, m) {
			return !strings.Contains(msg, "cannot be") && !strings.Contains(msg, "is not a checkable") && !strings.Contains(msg, "is not a selectable")
		}
	}
	return false
}
