package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// replyRecorder records each host command and answers a read with the output set for its text.
type replyRecorder struct {
	cmds    []string
	replies map[string]string // a part of the command -> what it prints
}

func (r *replyRecorder) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	r.cmds = append(r.cmds, cmd)
	for part, out := range r.replies {
		if strings.Contains(cmd, part) {
			return []byte(out), nil
		}
	}
	return nil, nil
}

// TestToggleAppearanceFlipsTheCurrentState checks the executor path of `toggle appearance`: it reads the state of the
// device and runs the opposite, on Android and on an iOS simulator.
func TestToggleAppearanceFlipsTheCurrentState(t *testing.T) {
	const sim = "AAAAAAAA-0000-0000-0000-000000000000"
	for _, tc := range []struct {
		name    string
		dc      *DeviceContext
		replies map[string]string
		want    []string // the commands, in order: the read, then the change
	}{
		{"android light becomes dark", &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554"},
			map[string]string{"uimode night": "Night mode: no\n"},
			[]string{"adb -s emulator-5554 shell cmd uimode night", "adb -s emulator-5554 shell cmd uimode night yes"}},
		{"android dark becomes light", &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554"},
			map[string]string{"uimode night": "Night mode: yes\n"},
			[]string{"adb -s emulator-5554 shell cmd uimode night", "adb -s emulator-5554 shell cmd uimode night no"}},
		{"ios light becomes dark", &DeviceContext{Platform: device.PlatformIOS, Serial: sim},
			map[string]string{"appearance": "light\n"},
			[]string{"xcrun simctl ui " + sim + " appearance", "xcrun simctl ui " + sim + " appearance dark"}},
		{"ios dark becomes light", &DeviceContext{Platform: device.PlatformIOS, Serial: sim},
			map[string]string{"appearance": "dark\n"},
			[]string{"xcrun simctl ui " + sim + " appearance", "xcrun simctl ui " + sim + " appearance light"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &replyRecorder{replies: tc.replies}
			tc.dc.SettingsRun = rec
			e := NewExecutor(nil, tc.dc, nil, time.Second, false)
			if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbToggleAppearance}); err != nil {
				t.Fatalf("dispatchStep: %v", err)
			}
			if strings.Join(rec.cmds, "|") != strings.Join(tc.want, "|") {
				t.Errorf("commands = %q, want %q", rec.cmds, tc.want)
			}
		})
	}
}

// TestToggleAppearanceRefusals checks what the step refuses before it changes anything: a physical iOS device, an
// Android device on auto night mode (no state to flip), and a read it cannot understand.
func TestToggleAppearanceRefusals(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dc      *DeviceContext
		replies map[string]string
		want    string // a part of the error
		cmds    int    // commands that may have run: the read only
	}{
		{"physical iOS", &DeviceContext{Platform: device.PlatformIOS, Serial: "00008110-000A1B2C3D4E5F", IsPhysical: true}, nil, "physical iOS", 0},
		{"android auto", &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554"},
			map[string]string{"uimode night": "Night mode: auto\n"}, "set appearance", 1},
		{"unreadable", &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554"},
			map[string]string{"uimode night": "weird\n"}, "could not read", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &replyRecorder{replies: tc.replies}
			tc.dc.SettingsRun = rec
			e := NewExecutor(nil, tc.dc, nil, time.Second, false)
			err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbToggleAppearance})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one containing %q", err, tc.want)
			}
			if len(rec.cmds) != tc.cmds {
				t.Errorf("commands = %q, want %d (the read only, no change)", rec.cmds, tc.cmds)
			}
		})
	}
}

// TestToggleAirplaneModeFlipsTheCurrentState checks that the read state decides the command: on becomes off, off becomes on.
func TestToggleAirplaneModeFlipsTheCurrentState(t *testing.T) {
	for _, tc := range []struct{ name, state, want string }{
		{"on becomes off", "1\n", "adb -s emulator-5554 shell cmd connectivity airplane-mode disable"},
		{"off becomes on", "0\n", "adb -s emulator-5554 shell cmd connectivity airplane-mode enable"},
		{"never set becomes on", "null\n", "adb -s emulator-5554 shell cmd connectivity airplane-mode enable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &replyRecorder{replies: map[string]string{"airplane_mode_on": tc.state}}
			dc := &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554", SettingsRun: rec}
			e := NewExecutor(nil, dc, nil, time.Second, false)
			if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbToggleAirplaneMode}); err != nil {
				t.Fatalf("dispatchStep: %v", err)
			}
			want := []string{"adb -s emulator-5554 shell settings get global airplane_mode_on", tc.want}
			if strings.Join(rec.cmds, "|") != strings.Join(want, "|") {
				t.Errorf("commands = %q, want %q", rec.cmds, want)
			}
		})
	}
}

// TestToggleAirplaneModeRefusesWhatSetRefuses checks that a toggle reaches no device a `set airplane mode` would not,
// and runs no command (not even the read) on one it refuses.
func TestToggleAirplaneModeRefusesWhatSetRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		dc   *DeviceContext
	}{
		{"a physical device", &DeviceContext{Platform: device.PlatformAndroid, Serial: "R58M123ABC", IsPhysical: true}},
		{"an emulator serial the run marks physical", &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554", IsPhysical: true}},
		{"an iOS simulator", &DeviceContext{Platform: device.PlatformIOS, Serial: "AAAAAAAA-0000-0000-0000-000000000000"}},
		{"a network adb address", &DeviceContext{Platform: device.PlatformAndroid, Serial: "192.168.1.20:5555"}},
		{"a USB device the flag does not mark physical", &DeviceContext{Platform: device.PlatformAndroid, Serial: "R58M123ABC"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &replyRecorder{}
			tc.dc.SettingsRun = rec
			e := NewExecutor(nil, tc.dc, nil, time.Second, false)
			if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbToggleAirplaneMode}); err == nil {
				t.Error("the step ran, want a refusal")
			}
			if len(rec.cmds) != 0 {
				t.Errorf("commands = %q, want none", rec.cmds)
			}
		})
	}
}

// TestToggleStepsWithoutADeviceRunNothing checks the cloud-mode path.
func TestToggleStepsWithoutADeviceRunNothing(t *testing.T) {
	e := NewExecutor(nil, nil, nil, time.Second, false)
	for _, v := range []parser.ActionVerb{parser.VerbToggleAppearance, parser.VerbToggleAirplaneMode} {
		if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: v}); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
}
