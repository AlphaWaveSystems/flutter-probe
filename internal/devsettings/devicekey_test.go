package devsettings

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNormalizeDeviceKey(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"lock", "lock"}, {"Lock", "lock"}, {"POWER", "power"},
		{"volume up", "volume up"}, {"Volume  Down", "volume down"}, {"volume_up", "volume up"}, {"volume-down", "volume down"},
	} {
		got, err := NormalizeDeviceKey(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("NormalizeDeviceKey(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "home", "mute", "volume", "volume sideways", "lock; rm -rf /"} {
		if _, err := NormalizeDeviceKey(bad); err == nil || !strings.Contains(err.Error(), "key must be one of") {
			t.Errorf("NormalizeDeviceKey(%q): err = %v, want a refusal that lists the keys", bad, err)
		}
	}
}

func TestPlanDeviceKeyAndroid(t *testing.T) {
	for key, event := range map[string]string{
		"lock": "KEYCODE_SLEEP", "power": "KEYCODE_POWER", "volume up": "KEYCODE_VOLUME_UP", "volume down": "KEYCODE_VOLUME_DOWN",
	} {
		cmds, err := PlanDeviceKey(Android, "emulator-5580", key)
		if err != nil || len(cmds) != 1 {
			t.Fatalf("%s: %v %v", key, cmds, err)
		}
		got := cmds[0].Name + " " + strings.Join(cmds[0].Args, " ")
		if want := "adb -s emulator-5580 shell input keyevent " + event; got != want {
			t.Errorf("%s: got %q, want %q", key, got, want)
		}
	}
}

func TestPlanDeviceKeyRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		p      Platform
		device string
		key    string
		want   string
	}{
		{"booted", Android, "booted", "lock", "name one specific device"},
		{"no device", Android, "", "lock", "name one specific device"},
		{"unknown key", Android, "emulator-5580", "mute", "key must be one of"},
		{"ios power", IOS, testUDID, "power", "no power key"},
		{"ios volume up", IOS, testUDID, "volume up", "no volume keys"},
		{"ios volume down", IOS, testUDID, "volume down", "no volume keys"},
		{"ios lock goes through LockIOS", IOS, testUDID, "lock", "LockIOS"},
		{"unknown platform", Platform("web"), "emulator-5580", "lock", "unknown platform"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := PlanDeviceKey(tc.p, tc.device, tc.key); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestPressDeviceKeyAndroidRunsTheKeyEvent(t *testing.T) {
	h := &shakeHost{}
	if err := PressDeviceKeyAndroid(context.Background(), h, "emulator-5580", "volume up"); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 || h.calls[0] != "adb -s emulator-5580 shell input keyevent KEYCODE_VOLUME_UP" {
		t.Fatalf("calls = %q", h.calls)
	}
}

func TestLockIOSPressesCommandLInTheNamedSimulatorWindow(t *testing.T) {
	h := &shakeHost{}
	if err := LockIOS(context.Background(), h, testUDID, "lock"); err != nil {
		t.Fatal(err)
	}
	var script string
	for _, c := range h.calls {
		if strings.HasPrefix(c, "osascript ") {
			script = c
		}
	}
	if script == "" {
		t.Fatalf("no osascript call in %q", h.calls)
	}
	if !strings.HasSuffix(script, "Test iPhone – ") {
		t.Errorf("the window prefix must be the simulator's name, got %q", script)
	}
	if !strings.Contains(script, "key code 37 using {command down}") {
		t.Error("the script must press Command+L (Device > Lock) by key code")
	}
	if strings.Contains(lockScript, "%") || !strings.Contains(lockScript, "item 1 of argv") {
		t.Error("the window name must be read from argv, never built into the script")
	}
}

func TestLockIOSRefusalsAndMessages(t *testing.T) {
	for _, tc := range []struct {
		name, udid, key string
		host            *shakeHost
		want            string
	}{
		{"booted", "booted", "lock", &shakeHost{}, "name one specific device"},
		{"power is not on a simulator", testUDID, "power", &shakeHost{}, "no power key"},
		{"volume is not on a simulator", testUDID, "volume down", &shakeHost{}, "no volume keys"},
		{"an unknown key", testUDID, "mute", &shakeHost{}, "key must be one of"},
		{"a shut down simulator", testUDID, "lock", &shakeHost{state: "Shutdown"}, "boot it before locking"},
		{"no accessibility permission", testUDID, "lock", &shakeHost{scriptErr: errors.New("exit 1"), scriptOut: "not allowed assistive access (-25211)"}, "lock needs the macOS Accessibility permission"},
		{"no window", testUDID, "lock", &shakeHost{scriptErr: errors.New("exit 1"), scriptOut: "no Simulator window for Test iPhone"}, "open it with"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := LockIOS(context.Background(), tc.host, tc.udid, tc.key)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "rotat") {
				t.Errorf("a lock error must not talk about rotating: %v", err)
			}
			for _, c := range tc.host.calls {
				if strings.HasPrefix(c, "osascript ") && tc.want != "lock needs the macOS Accessibility permission" && tc.want != "open it with" {
					t.Errorf("a refused key must not reach the Simulator: %q", c)
				}
			}
		})
	}
}
