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

const rotateTestUDID = "AAAAAAAA-1111-2222-3333-444444444444"

// rotateHost plays the Mac for the iOS `rotate` step: simctl lists one booted simulator, the Simulator preferences hold its
// orientation, and the osascript key presses turn it the way Rotate Left and Rotate Right do.
type rotateHost struct {
	orientation string
	cmds        []string
}

var rotateCycle = []string{"Portrait", "LandscapeLeft", "PortraitUpsideDown", "LandscapeRight"}

func (h *rotateHost) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	h.cmds = append(h.cmds, name+" "+strings.Join(args, " "))
	switch name {
	case "defaults":
		return []byte(fmt.Sprintf("{\n    %q =     {\n        SimulatorWindowOrientation = %s;\n    };\n}\n", rotateTestUDID, h.orientation)), nil
	case "xcrun":
		return []byte(fmt.Sprintf(`{"devices":{"rt":[{"udid":%q,"name":"Step iPhone","state":"Booted"}]}}`, rotateTestUDID)), nil
	case "osascript":
		idx := 0
		for i, o := range rotateCycle {
			if o == h.orientation {
				idx = i
			}
		}
		n := 0
		fmt.Sscan(args[len(args)-1], &n)
		for i := 0; i < n; i++ {
			if args[len(args)-2] == "left" {
				idx = (idx + 1) % 4
			} else {
				idx = (idx + 3) % 4
			}
		}
		h.orientation = rotateCycle[idx]
	}
	return nil, nil
}

// TestRotateStepTurnsAnIOSSimulator checks the executor path of `rotate` on an iOS simulator: the step no longer warns and
// skips, it turns the simulator, and the orientation the Simulator reports afterwards is the one the step named.
func TestRotateStepTurnsAnIOSSimulator(t *testing.T) {
	for _, tc := range []struct {
		step, want string
	}{
		{"landscape", "LandscapeLeft"},
		{"reverse-landscape", "LandscapeRight"},
		{"reverse-portrait", "PortraitUpsideDown"},
		{"portrait", "Portrait"},
		{"left", "LandscapeLeft"},
		{"right", "LandscapeRight"},
	} {
		t.Run(tc.step, func(t *testing.T) {
			host := &rotateHost{orientation: "Portrait"}
			dc := &DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, SettingsRun: host}
			e := NewExecutor(nil, dc, nil, time.Second, false)
			if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbRotate, Name: tc.step}); err != nil {
				t.Fatalf("dispatchStep: %v", err)
			}
			if host.orientation != tc.want {
				t.Fatalf("rotate %s left the simulator in %s, want %s", tc.step, host.orientation, tc.want)
			}
		})
	}
}

// TestRotateStepIOSRefusals checks what the step must not do on iOS: take a bad orientation, run anything on a physical
// iPhone (it cannot be turned from the host, so it skips with a warning), or touch a device named "booted".
func TestRotateStepIOSRefusals(t *testing.T) {
	host := &rotateHost{orientation: "Portrait"}
	run := func(dc *DeviceContext, value string) error {
		dc.SettingsRun = host
		e := NewExecutor(nil, dc, nil, time.Second, false)
		return e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbRotate, Name: value})
	}
	if err := run(&DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID}, "diagonal"); err == nil || !strings.Contains(err.Error(), "orientation must be one of") {
		t.Errorf("a bad orientation: err = %v", err)
	}
	if err := run(&DeviceContext{Platform: device.PlatformIOS, Serial: rotateTestUDID, IsPhysical: true}, "landscape"); err != nil {
		t.Errorf("a physical iPhone skips with a warning, got %v", err)
	}
	if err := run(&DeviceContext{Platform: device.PlatformIOS, Serial: "booted"}, "landscape"); err == nil {
		t.Error("a device named booted must be refused")
	}
	if len(host.cmds) != 0 {
		t.Errorf("no host command expected for these refusals, ran %q", host.cmds)
	}
}
