package runner

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// shakeHost plays the host for the `shake` step: the emulator console answers OK, simctl lists one booted simulator and
// osascript is recorded.
type shakeHost struct{ cmds []string }

func (h *shakeHost) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	h.cmds = append(h.cmds, name+" "+strings.Join(args, " "))
	if name == "xcrun" {
		return []byte(fmt.Sprintf(`{"devices":{"rt":[{"udid":%q,"name":"Step iPhone","state":"Booted"}]}}`, rotateTestUDID)), nil
	}
	return []byte("OK\n"), nil
}

func (h *shakeHost) count(prefix string) int {
	n := 0
	for _, c := range h.cmds {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// TestShakeStepRunsOnTheHost checks the executor path of `shake`: the step used to be sent to the agent, which answered ok
// and did nothing. On an emulator it now sends accelerometer swings, and on a simulator it presses Device > Shake.
func TestShakeStepRunsOnTheHost(t *testing.T) {
	t.Run("android emulator", func(t *testing.T) {
		host := &shakeHost{}
		dc := &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5560", SettingsRun: host}
		e := NewExecutor(nil, dc, nil, time.Second, false)
		if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbShake}); err != nil {
			t.Fatalf("dispatchStep: %v", err)
		}
		if n := host.count("adb -s emulator-5560 emu sensor set acceleration"); n < 2 {
			t.Fatalf("expected accelerometer swings on the named emulator, ran %q", host.cmds)
		}
	})
	t.Run("ios simulator", func(t *testing.T) {
		host := &shakeHost{}
		dc := &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, SettingsRun: host}
		e := NewExecutor(nil, dc, nil, time.Second, false)
		if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbShake}); err != nil {
			t.Fatalf("dispatchStep: %v", err)
		}
		if host.count("osascript") != 1 {
			t.Fatalf("expected one Simulator shake key press, ran %q", host.cmds)
		}
	})
}

// TestShakeAndRotateStepsNeverPassWithoutActing checks the cases where nothing can be shaken or turned: each is an error that
// names the step and the reason, and none runs a host command.
func TestShakeAndRotateStepsNeverPassWithoutActing(t *testing.T) {
	for _, tc := range []struct {
		name string
		dc   *DeviceContext // nil: cloud mode, no local device
		step parser.ActionStep
		want string
	}{
		{"shake in cloud mode", nil, parser.ActionStep{Verb: parser.VerbShake}, "shake: not supported without a local device"},
		{"rotate in cloud mode", nil, parser.ActionStep{Verb: parser.VerbRotate, Name: "landscape"}, "rotate: not supported without a local device"},
		{"shake on a physical android device", &DeviceContext{Platform: device.PlatformAndroid, Serial: "R58M12ABCDE"}, parser.ActionStep{Verb: parser.VerbShake}, "physical Android device"},
		{"shake on a physical iPhone", &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, IsPhysical: true}, parser.ActionStep{Verb: parser.VerbShake}, "physical iOS device"},
		{"shake on a device named booted", &DeviceContext{Platform: device.PlatformIOS, Serial: "booted"}, parser.ActionStep{Verb: parser.VerbShake}, "name one specific device"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := &shakeHost{}
			if tc.dc != nil {
				tc.dc.SettingsRun = host
			}
			e := NewExecutor(nil, tc.dc, nil, time.Second, false)
			err := e.dispatchStep(context.Background(), context.Background(), tc.step)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if len(host.cmds) != 0 {
				t.Errorf("no host command expected, ran %q", host.cmds)
			}
		})
	}
}
