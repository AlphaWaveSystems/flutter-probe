package devsettings

import (
	"context"
	"fmt"
	"strings"
)

// `press lock`, `press power`, `press volume up` and `press volume down` press a hardware button of the device (FP-256). They
// are done from the host, as `press home` is: the Dart agent runs inside the app and cannot press a button of the phone.
//
//   - Android (an emulator or a phone) takes the key event through adb: `input keyevent KEYCODE_SLEEP` for lock (the screen
//     goes off and the device locks, and a second press does not wake it, unlike the power key), KEYCODE_POWER for power (the
//     key itself: it toggles the screen), KEYCODE_VOLUME_UP and KEYCODE_VOLUME_DOWN.
//   - An iOS simulator has the Simulator app's Device > Lock (Command+L), driven through System Events on the window of the one
//     named simulator, as shake and rotate are. The Simulator has no power key and no volume keys, and simctl has no command for
//     any of them, so those fail with a message that says so: the step never passes without pressing something.
//   - A physical iPhone has no host command for any of the four, so the step fails and says so.

// DeviceKeys are the hardware keys `press <key>` takes besides the keys of the focused field and `press home`, in the form the
// script spells them.
var DeviceKeys = []string{"lock", "power", "volume up", "volume down"}

var androidKeyEvent = map[string]string{
	"lock":        "KEYCODE_SLEEP",
	"power":       "KEYCODE_POWER",
	"volume up":   "KEYCODE_VOLUME_UP",
	"volume down": "KEYCODE_VOLUME_DOWN",
}

// NormalizeDeviceKey lower-cases a key name, folds runs of white space and the aliases of the volume keys (volume_up,
// volume-up) to the spelling in DeviceKeys, and refuses anything else.
func NormalizeDeviceKey(key string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.NewReplacer("_", " ", "-", " ").Replace(k)
	k = strings.Join(strings.Fields(k), " ")
	if _, ok := androidKeyEvent[k]; !ok {
		return "", fmt.Errorf("key must be one of %s, not %q", strings.Join(DeviceKeys, ", "), key)
	}
	return k, nil
}

// PlanDeviceKey returns the commands that press one hardware key of one named Android device. It runs nothing. An iOS
// simulator has no fixed command list (only lock exists, through the Simulator app: LockIOS), so for iOS the plan is an error
// that says which key the Simulator can press.
func PlanDeviceKey(p Platform, device, key string) ([]Command, error) {
	if err := checkDevice(device); err != nil {
		return nil, err
	}
	k, err := NormalizeDeviceKey(key)
	if err != nil {
		return nil, err
	}
	switch p {
	case Android:
		return []Command{adb(device, "input", "keyevent", androidKeyEvent[k])}, nil
	case IOS:
		return nil, IOSDeviceKeyError(k)
	}
	return nil, fmt.Errorf("unknown platform %q (use android or ios)", p)
}

// IOSDeviceKeyError says why an iOS simulator cannot press the key. Lock is the one it can press, so it is no error there.
func IOSDeviceKeyError(key string) error {
	switch key {
	case "lock":
		return fmt.Errorf("an iOS simulator is locked by LockIOS (the Simulator app's Device > Lock)")
	case "power":
		return fmt.Errorf("press power is not supported on an iOS simulator: the Simulator app has no power key and simctl has no command for it; press lock locks it")
	case "volume up", "volume down":
		return fmt.Errorf("press %s is not supported on an iOS simulator: the Simulator app has no volume keys and simctl has no command for them", key)
	}
	return fmt.Errorf("press %s is not supported on an iOS simulator", key)
}

// PressDeviceKeyAndroid presses the key on one named Android device through adb.
func PressDeviceKeyAndroid(ctx context.Context, run Runner, serial, key string) error {
	cmds, err := PlanDeviceKey(Android, serial, key)
	if err != nil {
		return err
	}
	return ApplyCommands(ctx, run, Android, cmds)
}

// lockScript raises the Simulator window whose title starts with argv[1], presses Command+L (Device > Lock) and gives the
// focus back to the app that had it. A key code (37 is L), so it does not depend on the language of macOS.
const lockScript = `on run argv
  set winPrefix to item 1 of argv
  tell application "System Events"
    set prevApp to name of first process whose frontmost is true
    tell process "Simulator"
      set hits to {}
      repeat with w in windows
        if (name of w) starts with winPrefix then set end of hits to w
      end repeat
      if (count of hits) is 0 then error "no Simulator window for " & winPrefix
      if (count of hits) > 1 then error "more than one Simulator window for " & winPrefix
      perform action "AXRaise" of item 1 of hits
      set frontmost to true
      delay 0.4
      key code 37 using {command down}
      delay 0.4
    end tell
    set frontmost of process prevApp to true
  end tell
end run`

// LockIOS locks one named, booted iOS simulator through the Simulator app's Device > Lock shortcut. The Simulator reports
// nothing back for it, so success means the key press reached the window. Any other key is an error that says why.
func LockIOS(ctx context.Context, run Runner, udid, key string) error {
	if run == nil {
		run = DefaultRunner
	}
	if err := CheckDevice(udid); err != nil {
		return err
	}
	k, err := NormalizeDeviceKey(key)
	if err != nil {
		return err
	}
	if k != "lock" {
		return IOSDeviceKeyError(k)
	}
	name, err := simulatorName(ctx, run, udid)
	if err != nil {
		return lockScriptError(err)
	}
	out, err := run.Run(ctx, "osascript", "-e", lockScript, name+" – ")
	if err != nil {
		return lockScriptError(rotateScriptError(name, udid, err, string(out)))
	}
	return nil
}

// lockScriptError says lock where the shared message says rotate.
func lockScriptError(err error) error {
	return fmt.Errorf("%s", strings.NewReplacer("rotating", "locking", "rotate", "lock").Replace(err.Error()))
}
