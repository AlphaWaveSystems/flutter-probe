package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// TestPressDeviceKeyStepRunsOnTheHost checks the executor path of `press lock|power|volume up|volume down` (FP-256): the key goes
// through adb to the one named Android device and the Simulator app for lock on an iOS simulator, never to the agent.
func TestPressDeviceKeyStepRunsOnTheHost(t *testing.T) {
	for key, event := range map[string]string{"lock": "KEYCODE_SLEEP", "power": "KEYCODE_POWER", "volume up": "KEYCODE_VOLUME_UP", "volume down": "KEYCODE_VOLUME_DOWN"} {
		t.Run("android "+key, func(t *testing.T) {
			host := &shakeHost{}
			dc := &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5580", SettingsRun: host}
			e := NewExecutor(nil, dc, nil, time.Second, false)
			if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbPressDeviceKey, Name: key}); err != nil {
				t.Fatalf("dispatchStep: %v", err)
			}
			if len(host.cmds) != 1 || host.cmds[0] != "adb -s emulator-5580 shell input keyevent "+event {
				t.Fatalf("ran %q, want one key event %s on the named emulator", host.cmds, event)
			}
		})
	}
	t.Run("ios simulator lock", func(t *testing.T) {
		host := &shakeHost{}
		dc := &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, SettingsRun: host}
		e := NewExecutor(nil, dc, nil, time.Second, false)
		if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbPressDeviceKey, Name: "lock"}); err != nil {
			t.Fatalf("dispatchStep: %v", err)
		}
		if host.count("osascript") != 1 {
			t.Fatalf("expected one Simulator lock key press, ran %q", host.cmds)
		}
	})
}

// TestPressDeviceKeyStepNeverPassesWithoutPressing: each case that cannot press the key is an error that names the key and the
// reason, and none runs a host command.
func TestPressDeviceKeyStepNeverPassesWithoutPressing(t *testing.T) {
	for _, tc := range []struct {
		name string
		dc   *DeviceContext // nil: cloud mode, no local device
		key  string
		want string
	}{
		{"cloud mode", nil, "lock", "press lock: not supported without a local device"},
		{"simulator power", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID}, "power", "no power key"},
		{"simulator volume up", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID}, "volume up", "no volume keys"},
		{"simulator volume down", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID}, "volume down", "no volume keys"},
		{"physical iPhone lock", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, IsPhysical: true}, "lock", "physical iOS device"},
		{"physical iPhone volume", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, IsPhysical: true}, "volume up", "physical iOS device"},
		{"a device named booted", &DeviceContext{Platform: device.PlatformAndroid, Serial: "booted"}, "lock", "name one specific device"},
		{"a key that is not a hardware key", &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5580"}, "mute", "key must be one of"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := &shakeHost{}
			if tc.dc != nil {
				tc.dc.SettingsRun = host
			}
			e := NewExecutor(nil, tc.dc, nil, time.Second, false)
			err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbPressDeviceKey, Name: tc.key})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			for _, c := range host.cmds {
				if strings.HasPrefix(c, "osascript") || strings.Contains(c, "keyevent") {
					t.Errorf("no key press expected, ran %q", c)
				}
			}
		})
	}
}

// TestPressHomeMarksTheAppForOpenTheApp: `press home` leaves a mark that `open the app` takes once to bring the app back to the
// front (FP-256). A press that did nothing (a physical iPhone skips it) leaves none, and a failed press leaves none.
func TestPressHomeMarksTheAppForOpenTheApp(t *testing.T) {
	for _, tc := range []struct {
		name string
		dc   *DeviceContext
		want bool
	}{
		{"android emulator", &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5580"}, true},
		{"ios simulator", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID}, true},
		{"physical iPhone skips the press", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, IsPhysical: true}, false},
		{"a device named booted fails the press", &DeviceContext{Platform: device.PlatformAndroid, Serial: "booted"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.dc.SettingsRun = &shakeHost{}
			_ = tc.dc.PressHome(context.Background())
			if got := tc.dc.TakeHomePressed(); got != tc.want {
				t.Fatalf("first take = %v, want %v", got, tc.want)
			}
			if tc.dc.TakeHomePressed() {
				t.Error("the mark must be taken once")
			}
		})
	}
	dc := &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5580", SettingsRun: &shakeHost{}}
	if err := dc.PressDeviceKey(context.Background(), "lock"); err != nil {
		t.Fatal(err)
	}
	if dc.TakeHomePressed() {
		t.Error("a hardware key other than home leaves no mark")
	}
}
