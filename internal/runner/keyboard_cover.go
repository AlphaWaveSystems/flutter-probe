package runner

import (
	"sync/atomic"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

var closeKeyboardBeforeAction atomic.Bool

// SetCloseKeyboardBeforeAction makes tap, long press, double tap and type into close the on-screen keyboard first when the target lies under it
// (`--close-keyboard-before-action`, `defaults.close_keyboard_before_action`). Off, the step fails and says the target is under the keyboard
// (FP-277): the keyboard is a native overlay that Flutter's hit test does not see, so such a step used to pass without a person being able to do it.
func SetCloseKeyboardBeforeAction(on bool) { closeKeyboardBeforeAction.Store(on) }

// CloseKeyboardBeforeAction reports whether the keyboard is closed first when it covers an action's target.
func CloseKeyboardBeforeAction() bool { return closeKeyboardBeforeAction.Load() }

// forAction marks sel as the target of a pointer or typing action, so the agent can tell it apart from the selector of an assertion.
func forAction(sel probelink.SelectorParam) probelink.SelectorParam {
	sel.CloseKeyboard = CloseKeyboardBeforeAction()
	return sel
}
