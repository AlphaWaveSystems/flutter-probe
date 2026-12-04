package devsettings

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// An iOS simulator has no simctl command to rotate. What the Simulator app offers is Device > Rotate Left (Command+Left
// arrow) and Rotate Right (Command+Right arrow), which turn the device the way the physical turn would: the app gets the
// orientation change and lays itself out again. This file drives those two shortcuts through System Events, on the window of
// the one named simulator, and reads the orientation back from the Simulator preferences (the key
// SimulatorWindowOrientation of the device) to know where to start and to prove where it ended.
//
// The host needs the Simulator app open with a window for the device, and the program that runs probe needs the macOS
// Accessibility permission (System Settings > Privacy & Security > Accessibility). Both cases fail with a message that says so.

// iosOrientationCycle is the order Rotate Left walks through, starting at portrait: one Rotate Left from portrait gives
// landscape (the device turned counter-clockwise, the same side as Android's landscape), a Rotate Right gives reverse landscape.
var iosOrientationCycle = []string{"Portrait", "LandscapeLeft", "PortraitUpsideDown", "LandscapeRight"}

// iosOrientationOf maps a rotate value (already lower-cased, aliases resolved) to the Simulator's name for it.
var iosOrientationOf = map[string]string{
	"portrait":          "Portrait",
	"landscape":         "LandscapeLeft",
	"reverse-portrait":  "PortraitUpsideDown",
	"reverse-landscape": "LandscapeRight",
}

const simulatorPrefs = "com.apple.iphonesimulator"

// rotateSettle is how long the Simulator gets to write the new orientation before it is read back. A variable so tests do not wait.
var rotateSettle = 400 * time.Millisecond

const rotateReadbackTries = 8

// rotateScript raises the Simulator window whose title starts with argv[1], presses Command+Left (argv[2] = left) or
// Command+Right (argv[2] = right) argv[3] times, and gives the focus back to the app that had it. Key codes, not menu
// names, so it does not depend on the language of macOS. The window name is an argument, never part of the script text.
const rotateScript = `on run argv
  set winPrefix to item 1 of argv
  set dirName to item 2 of argv
  set presses to (item 3 of argv) as integer
  set kc to 123
  if dirName is "right" then set kc to 124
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
      repeat presses times
        key code kc using {command down}
        delay 0.6
      end repeat
    end tell
    set frontmost of process prevApp to true
  end tell
end run`

// ResolveIOSOrientation turns a rotate value into the Simulator's orientation name: portrait, landscape, reverse-portrait,
// reverse-landscape and the aliases left, right, upside-down (an empty value is portrait).
func ResolveIOSOrientation(orientation string) (string, error) {
	o := strings.ToLower(strings.TrimSpace(orientation))
	if o == "" {
		o = "portrait"
	}
	if a, ok := rotateAlias[o]; ok {
		o = a
	}
	n, ok := iosOrientationOf[o]
	if !ok {
		return "", fmt.Errorf("orientation must be one of %s, not %q", strings.Join(RotateOrientations, ", "), orientation)
	}
	return n, nil
}

// PlanRotateIOS returns the key presses that turn a simulator from the orientation `from` to the orientation `to` (both
// Simulator names such as LandscapeLeft): the direction and how many times. Zero presses means it is already there. It
// runs nothing.
func PlanRotateIOS(from, to string) (direction string, presses int, err error) {
	fi, ti := cycleIndex(from), cycleIndex(to)
	if fi < 0 {
		return "", 0, fmt.Errorf("the simulator reports an orientation this version does not know: %q", from)
	}
	if ti < 0 {
		return "", 0, fmt.Errorf("unknown orientation %q", to)
	}
	switch (ti - fi + 4) % 4 {
	case 0:
		return "", 0, nil
	case 1:
		return "left", 1, nil
	case 2:
		return "left", 2, nil
	default:
		return "right", 1, nil
	}
}

func cycleIndex(name string) int {
	for i, n := range iosOrientationCycle {
		if n == name {
			return i
		}
	}
	return -1
}

// IOSOrientation reads the orientation the Simulator app holds for one device: Portrait, LandscapeLeft,
// PortraitUpsideDown or LandscapeRight. A device the preferences do not list has not been rotated since it booted, so it is
// Portrait.
func IOSOrientation(ctx context.Context, run Runner, udid string) (string, error) {
	if run == nil {
		run = DefaultRunner
	}
	if err := CheckDevice(udid); err != nil {
		return "", err
	}
	out, err := run.Run(ctx, "defaults", "read", simulatorPrefs, "DevicePreferences")
	if err != nil {
		if strings.Contains(string(out), "does not exist") {
			return "Portrait", nil
		}
		return "", fmt.Errorf("defaults read failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return parseIOSOrientation(string(out), udid), nil
}

var orientationKeyRe = regexp.MustCompile(`SimulatorWindowOrientation\s*=\s*"?([A-Za-z]+)"?\s*;`)

// parseIOSOrientation finds the device's block in the old-style plist text `defaults read` prints and returns its
// orientation, or Portrait when the device or the key is not there. The block holds nested dictionaries (the window
// geometry), so it is cut out by matching braces, and only a key of the block itself counts.
func parseIOSOrientation(plist, udid string) string {
	loc := regexp.MustCompile(`"?` + regexp.QuoteMeta(udid) + `"?\s*=\s*\{`).FindStringIndex(plist)
	if loc == nil {
		return "Portrait"
	}
	depth, end := 1, -1
	var top strings.Builder // the text at depth 1: the block's own keys
	for i := loc[1]; i < len(plist) && end < 0; i++ {
		switch plist[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = i
			}
		default:
			if depth == 1 {
				top.WriteByte(plist[i])
			}
		}
	}
	if m := orientationKeyRe.FindStringSubmatch(top.String()); m != nil {
		return m[1]
	}
	return "Portrait"
}

type simctlList struct {
	Devices map[string][]struct {
		UDID  string `json:"udid"`
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"devices"`
}

// simulatorName returns the name the booted simulator has (the Simulator window title starts with it).
func simulatorName(ctx context.Context, run Runner, udid string) (string, error) {
	out, err := run.Run(ctx, "xcrun", "simctl", "list", "devices", "--json")
	if err != nil {
		return "", fmt.Errorf("simctl list failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	var l simctlList
	if err := json.Unmarshal(out, &l); err != nil {
		return "", fmt.Errorf("simctl list gave no JSON: %v", err)
	}
	for _, ds := range l.Devices {
		for _, d := range ds {
			if d.UDID != udid {
				continue
			}
			if d.State != "Booted" {
				return "", fmt.Errorf("simulator %s is %s: boot it before rotating", udid, strings.ToLower(d.State))
			}
			return d.Name, nil
		}
	}
	return "", fmt.Errorf("no simulator with the UDID %s", udid)
}

// RotateIOS turns one named, booted iOS simulator to the orientation (portrait, landscape, reverse-portrait,
// reverse-landscape, left, right) and confirms from the Simulator preferences that it got there. It changes only that
// simulator's window and gives the keyboard focus back to the app that had it. A nil run uses DefaultRunner.
func RotateIOS(ctx context.Context, run Runner, udid, orientation string) error {
	if run == nil {
		run = DefaultRunner
	}
	if err := CheckDevice(udid); err != nil {
		return err
	}
	target, err := ResolveIOSOrientation(orientation)
	if err != nil {
		return err
	}
	from, err := IOSOrientation(ctx, run, udid)
	if err != nil {
		return err
	}
	direction, presses, err := PlanRotateIOS(from, target)
	if err != nil {
		return err
	}
	if presses == 0 {
		return nil
	}
	name, err := simulatorName(ctx, run, udid)
	if err != nil {
		return err
	}
	out, err := run.Run(ctx, "osascript", "-e", rotateScript, name+" – ", direction, fmt.Sprint(presses))
	if err != nil {
		return rotateScriptError(name, udid, err, string(out))
	}
	for i := 0; i < rotateReadbackTries; i++ {
		time.Sleep(rotateSettle)
		got, err := IOSOrientation(ctx, run, udid)
		if err != nil {
			return err
		}
		if got == target {
			return nil
		}
	}
	return fmt.Errorf("the simulator %s did not reach %s (the Simulator app still reports it as %s)", name, target, firstNonEmpty(lastOrientation(ctx, run, udid), from))
}

func lastOrientation(ctx context.Context, run Runner, udid string) string {
	o, _ := IOSOrientation(ctx, run, udid)
	return o
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// rotateScriptError names what to fix for the two failures a person can fix: the Accessibility permission and a missing window.
func rotateScriptError(name, udid string, err error, out string) error {
	o := strings.TrimSpace(out)
	switch {
	case strings.Contains(o, "not allowed assistive access") || strings.Contains(o, "-25211") || strings.Contains(o, "-1719"):
		return fmt.Errorf("rotate needs the macOS Accessibility permission for the program that runs probe (System Settings > Privacy & Security > Accessibility): %s", o)
	case strings.Contains(o, "no Simulator window"):
		return fmt.Errorf("the Simulator app shows no window for %q: open it with `open -a Simulator --args -CurrentDeviceUDID %s` and run again", name, udid)
	case strings.Contains(o, "more than one Simulator window"):
		return fmt.Errorf("more than one Simulator window is named %q, so rotate cannot tell which to turn: rename or shut down the other simulator", name)
	}
	return fmt.Errorf("osascript failed: %v: %s", err, o)
}
