package devsettings

import (
	"fmt"
	"strings"
)

// iosSpringboard is the home screen of an iOS simulator. Launching it brings the home screen to the front, which sends the
// app under test to the background, the same as the Home button.
const iosSpringboard = "com.apple.springboard"

func checkDevice(device string) error {
	if device == "" || strings.EqualFold(device, "booted") || !deviceRe.MatchString(device) {
		return fmt.Errorf("name one specific device (a serial or UDID); %q is not accepted", device)
	}
	return nil
}

// PlanHome returns the commands that press the Home button of one named device: the app under test goes to the background
// and the home screen shows. It runs nothing. Android sends the HOME key event; an iOS simulator launches its home screen.
func PlanHome(p Platform, device string) ([]Command, error) {
	if err := checkDevice(device); err != nil {
		return nil, err
	}
	switch p {
	case Android:
		return []Command{adb(device, "input", "keyevent", "KEYCODE_HOME")}, nil
	case IOS:
		return []Command{{Name: "xcrun", Args: []string{"simctl", "launch", device, iosSpringboard}}}, nil
	}
	return nil, fmt.Errorf("unknown platform %q (use android or ios)", p)
}

// RotateOrientations are the values `rotate` takes. "left" and "right" are the landscape sides: left is the device turned
// counter-clockwise (landscape), right clockwise (reverse landscape).
var RotateOrientations = []string{"portrait", "landscape", "reverse-portrait", "reverse-landscape", "left", "right"}

var rotateAlias = map[string]string{"left": "landscape", "right": "reverse-landscape", "upside-down": "reverse-portrait", "landscape-left": "landscape", "landscape-right": "reverse-landscape"}

// PlanRotate returns the commands that put one named Android device in the given orientation: auto-rotate off, then the
// rotation the user chose, so the screen stays there. It runs nothing. An iOS simulator has no fixed command list (simctl
// has no rotate; the Simulator app turns by key presses from the orientation it is in), so for iOS the plan is an error that
// points at RotateIOS, which does the turn and reads it back.
func PlanRotate(p Platform, device, orientation string) ([]Command, error) {
	if err := checkDevice(device); err != nil {
		return nil, err
	}
	o := strings.ToLower(strings.TrimSpace(orientation))
	if o == "" {
		o = "portrait"
	}
	if a, ok := rotateAlias[o]; ok {
		o = a
	}
	n, ok := androidOrientations[o]
	if !ok {
		return nil, fmt.Errorf("orientation must be one of %s, not %q", strings.Join(RotateOrientations, ", "), orientation)
	}
	switch p {
	case Android:
		return []Command{
			adb(device, "settings", "put", "system", "accelerometer_rotation", "0"),
			adb(device, "settings", "put", "system", "user_rotation", n),
		}, nil
	case IOS:
		return nil, fmt.Errorf("an iOS simulator is turned by RotateIOS (simctl has no rotate command; the Simulator app turns from the orientation it is in)")
	}
	return nil, fmt.Errorf("unknown platform %q (use android or ios)", p)
}
