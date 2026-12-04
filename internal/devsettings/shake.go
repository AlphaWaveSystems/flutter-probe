package devsettings

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// `shake` is performed from the host, as `rotate` is (FP-248). The Dart agent runs inside the app and cannot shake the
// device, so it fails the step when asked (it used to answer ok and do nothing).
//
//   - An Android emulator is shaken through the emulator console (`adb emu sensor set acceleration x:y:z`): the
//     accelerometer reads a run of hard swings along the x axis and then the resting value, which is what a shake detector
//     (a threshold on the acceleration magnitude, counted over about half a second) looks for. A real phone has no such
//     command, so a physical Android device is an error.
//   - An iOS simulator is shaken through the Simulator app's Device > Shake menu (Control+Command+Z), driven through System
//     Events on the window of the one named simulator, the way FP-238 turns it. The Simulator gives no read-back for a
//     shake, so the step is done when the key press went through. A physical iPhone is an error.
//
// An app reacts to the shake only if it listens for one: the accelerometer on Android, the motion-shake event on iOS.

// What a shake does to an Android emulator: the swing along the x axis (m/s^2, well past the 9.81 of gravity, where a
// detector threshold sits), the number of swings, and the resting value the accelerometer goes back to.
const (
	shakeSwingMS2 = 30
	shakeSwings   = 10
	shakeRest     = "0:9.81:0"
)

// shakeInterval is the pause between two swings. A variable so tests do not wait.
var shakeInterval = 60 * time.Millisecond

// IsAndroidEmulator reports whether an adb serial is an emulator (emulator-5554), the only Android device a shake can be
// sent to from the host.
func IsAndroidEmulator(serial string) bool { return strings.HasPrefix(serial, "emulator-") }

// PlanShake returns the commands that shake one named Android emulator: the swings and the resting value. It runs
// nothing and has no pauses (ShakeAndroid adds them). An iOS simulator has no fixed command list, it is shaken by
// ShakeIOS; a physical Android device cannot be shaken from the host and is an error.
func PlanShake(p Platform, device string) ([]Command, error) {
	if err := checkDevice(device); err != nil {
		return nil, err
	}
	switch p {
	case Android:
		if !IsAndroidEmulator(device) {
			return nil, fmt.Errorf("shake is not supported on a physical Android device (%s): only an emulator can be shaken from the host", device)
		}
		var cmds []Command
		for i := 0; i < shakeSwings; i++ {
			sign := 1
			if i%2 == 1 {
				sign = -1
			}
			cmds = append(cmds, emuSensor(device, fmt.Sprintf("%d:9.81:0", sign*shakeSwingMS2)))
		}
		return append(cmds, emuSensor(device, shakeRest)), nil
	case IOS:
		return nil, fmt.Errorf("an iOS simulator is shaken by ShakeIOS (the Simulator app's Device > Shake menu)")
	}
	return nil, fmt.Errorf("unknown platform %q (use android or ios)", p)
}

func emuSensor(serial, xyz string) Command {
	return Command{Name: "adb", Args: []string{"-s", serial, "emu", "sensor", "set", "acceleration", xyz}}
}

// ShakeAndroid shakes one named Android emulator and checks the emulator console answered OK to every command, since
// `adb emu` exits 0 on a refusal ("KO: ..."). The accelerometer is put back to rest even when a swing failed.
func ShakeAndroid(ctx context.Context, run Runner, serial string) error {
	if run == nil {
		run = DefaultRunner
	}
	cmds, err := PlanShake(Android, serial)
	if err != nil {
		return err
	}
	var failed error
	for i, c := range cmds {
		out, err := run.Run(ctx, c.Name, c.Args...)
		if o := strings.TrimSpace(string(out)); err != nil || strings.Contains(o, "KO") {
			failed = fmt.Errorf("the emulator console refused the shake: %v %s", err, o)
			if i < len(cmds)-1 { // jump to the resting value
				if _, e := run.Run(ctx, cmds[len(cmds)-1].Name, cmds[len(cmds)-1].Args...); e != nil {
					failed = fmt.Errorf("%v (and the accelerometer could not be put back to rest: %v)", failed, e)
				}
			}
			return failed
		}
		if i < len(cmds)-1 {
			select {
			case <-time.After(shakeInterval):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return nil
}

// shakeScript raises the Simulator window whose title starts with argv[1], presses Control+Command+Z (Device > Shake) and
// gives the focus back to the app that had it. A key code (6 is Z), so it does not depend on the language of macOS.
const shakeScript = `on run argv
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
      key code 6 using {control down, command down}
      delay 0.4
    end tell
    set frontmost of process prevApp to true
  end tell
end run`

// ShakeIOS shakes one named, booted iOS simulator through the Simulator app's Device > Shake shortcut. The Simulator
// reports nothing back for a shake, so success means the key press reached the window.
func ShakeIOS(ctx context.Context, run Runner, udid string) error {
	if run == nil {
		run = DefaultRunner
	}
	if err := CheckDevice(udid); err != nil {
		return err
	}
	name, err := simulatorName(ctx, run, udid)
	if err != nil {
		return shakeScriptError(err)
	}
	out, err := run.Run(ctx, "osascript", "-e", shakeScript, name+" – ")
	if err != nil {
		return shakeScriptError(rotateScriptError(name, udid, err, string(out)))
	}
	return nil
}

// shakeScriptError says shake where the shared message says rotate.
func shakeScriptError(err error) error {
	return fmt.Errorf("%s", strings.NewReplacer("rotating", "shaking", "rotate", "shake").Replace(err.Error()))
}
