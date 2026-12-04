package devsettings

import (
	"context"
	"fmt"
	"strings"
)

// The `toggle appearance` and `toggle airplane mode` steps flip a state instead of setting it, so they first read the
// state the device is in. This file builds the read commands and parses what they print. The change itself is the same
// plan the `set` steps use (Plan and PlanAirplaneMode), so the device checks and the allow-lists stay in one place.

// PlanReadAppearance returns the command that prints the current appearance of one named device. It runs nothing.
func PlanReadAppearance(p Platform, device string) (Command, error) {
	// The device check is the one a change makes; light is a value both platforms accept.
	if _, err := Plan(Request{Platform: p, Device: device, Setting: Appearance, Value: "light"}); err != nil {
		return Command{}, err
	}
	switch p {
	case Android:
		return adb(device, "cmd", "uimode", "night"), nil
	case IOS:
		return Command{Name: "xcrun", Args: []string{"simctl", "ui", device, "appearance"}}, nil
	}
	return Command{}, fmt.Errorf("unknown platform %q (use android or ios)", p)
}

// ParseAppearance turns what PlanReadAppearance's command printed into "light" or "dark". Android prints
// "Night mode: yes|no|auto": auto follows the time of day or the battery saver, so the step cannot tell which way a flip
// goes and refuses it, naming the step that sets the state. iOS prints the word itself.
func ParseAppearance(p Platform, out string) (string, error) {
	o := strings.ToLower(strings.TrimSpace(out))
	switch p {
	case Android:
		switch {
		case strings.HasSuffix(o, "yes"):
			return "dark", nil
		case strings.HasSuffix(o, "no"):
			return "light", nil
		case strings.HasSuffix(o, "auto"):
			return "", fmt.Errorf("the night mode of the device is auto, so there is no current state to flip: run `set appearance light` or `set appearance dark` first")
		}
	case IOS:
		// simctl prints the word, and "unsupported" when the device has no appearance setting.
		if o == "light" || o == "dark" {
			return o, nil
		}
	}
	return "", fmt.Errorf("could not read the current appearance from %q", strings.TrimSpace(out))
}

// OppositeAppearance is the appearance a toggle changes to.
func OppositeAppearance(current string) string {
	if current == "dark" {
		return "light"
	}
	return "dark"
}

// PlanReadAirplaneMode returns the command that prints the airplane mode of one named Android emulator, after the checks
// PlanAirplaneMode makes (an emulator serial only; an iOS simulator, a physical device and a network address are refused).
func PlanReadAirplaneMode(p Platform, device string) (Command, error) {
	if _, err := PlanAirplaneMode(p, device, false); err != nil {
		return Command{}, err
	}
	return adb(device, "settings", "get", "global", "airplane_mode_on"), nil
}

// ParseAirplaneMode turns what PlanReadAirplaneMode's command printed into on or off.
func ParseAirplaneMode(out string) (bool, error) {
	switch strings.TrimSpace(out) {
	case "1":
		return true, nil
	case "0", "null":
		// An emulator that never changed the setting prints null: airplane mode is off.
		return false, nil
	}
	return false, fmt.Errorf("could not read the airplane mode from %q", strings.TrimSpace(out))
}

// Read runs one read command and returns its output. A nil run uses DefaultRunner.
func Read(ctx context.Context, run Runner, c Command) (string, error) {
	if run == nil {
		run = DefaultRunner
	}
	out, err := run.Run(ctx, c.Name, c.Args...)
	if err != nil {
		return "", fmt.Errorf("%s failed: %v: %s", c.Name, err, strings.TrimSpace(string(out)))
	}
	if looksFailed(string(out)) {
		return "", fmt.Errorf("the device refused the read: %s", strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
