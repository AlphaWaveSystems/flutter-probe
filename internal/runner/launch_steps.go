package runner

import (
	"context"
	"fmt"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-178: the steps that name another app (`kill the app "id"`, `clear app data "id"`, `open the app "id"`) and `open the app with "arg" ...`.

// openAppShown is the line a step prints for `open the app`, with the app id and the launch arguments it was given.
func openAppShown(a parser.ActionStep) string {
	line := "open the app"
	if a.AppID != "" {
		line += " " + fmt.Sprintf("%q", a.AppID)
	}
	if len(a.Args) > 0 {
		quoted := make([]string, len(a.Args))
		for i, arg := range a.Args {
			quoted[i] = fmt.Sprintf("%q", arg)
		}
		line += " with " + strings.Join(quoted, " ")
	}
	return line
}

// isOtherApp is whether the step names an app other than the app under test.
func (e *Executor) isOtherApp(a parser.ActionStep) bool {
	if a.AppID == "" {
		return false
	}
	return e.deviceCtx == nil || a.AppID != e.deviceCtx.AppID
}

// otherAppStep runs a kill or clear step that names another app on the device. handled is false when the step is for the app under test, so the
// caller runs its usual path (which also drops and re-makes the agent connection; another app has none of its own).
func (e *Executor) otherAppStep(ctx context.Context, a parser.ActionStep) (handled bool, err error) {
	if !e.isOtherApp(a) {
		return false, nil
	}
	if e.deviceCtx == nil {
		fmt.Printf("    \033[33m⚠\033[0m  Skipping %s for another app (cloud mode)\n", strings.ReplaceAll(string(a.Verb), "_", " "))
		return true, nil
	}
	other, err := e.deviceCtx.ForApp(ctx, a.AppID)
	if err != nil {
		return true, err
	}
	switch a.Verb {
	case parser.VerbKill:
		return true, other.KillApp(ctx)
	case parser.VerbClearAppData:
		return true, other.ClearAppData(ctx)
	}
	return false, nil
}

// openAppStep runs `open the app` when it names another app or carries launch arguments. handled is false for the plain step.
// Launch arguments only take effect on a launch, so the app under test is force-stopped and started again with them, as `restart the app` does.
// Another app is launched (force-stopped first when arguments are given); the agent stays connected to the app under test.
func (e *Executor) openAppStep(ctx context.Context, a parser.ActionStep) (handled bool, err error) {
	if err := ValidateLaunchArgs(a.Args); err != nil {
		return true, fmt.Errorf("open the app: %w", err)
	}
	if e.deviceCtx == nil {
		fmt.Println("    \033[33m⚠\033[0m  Skipping open the app with a target or arguments (cloud mode)")
		return true, nil
	}
	if e.isOtherApp(a) {
		other, err := e.deviceCtx.ForApp(ctx, a.AppID)
		if err != nil {
			return true, err
		}
		if len(a.Args) > 0 {
			return true, other.RestartAppWith(ctx, a.Args)
		}
		return true, other.LaunchApp(ctx)
	}
	if len(a.Args) == 0 {
		return false, nil
	}
	return true, e.restartApp(ctx, a.Args)
}
