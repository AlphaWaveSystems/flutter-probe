package devsettings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testUDID = "C815DCAA-CCEB-4130-B895-1B9EB3EA325B"

// fakeSimulator stands in for the host: it keeps one simulator's orientation, answers `defaults read` the way the real
// preferences print it, answers `simctl list`, and applies the key presses an osascript call asks for the way the Simulator
// app does (Rotate Left walks Portrait, LandscapeLeft, PortraitUpsideDown, LandscapeRight; Rotate Right walks back).
type fakeSimulator struct {
	orientation string // "" = never rotated, the key is not in the preferences
	state       string
	scriptOut   string
	scriptErr   error
	calls       []string
	osascripts  [][]string // the arguments after the script text
	stuck       bool       // the Simulator ignores the key presses
}

func (f *fakeSimulator) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	switch name {
	case "defaults":
		if f.orientation == "" {
			return []byte("{\n    \"OTHER-DEVICE\" =     {\n        SimulatorWindowOrientation = LandscapeRight;\n    };\n}\n"), nil
		}
		return []byte(fmt.Sprintf("{\n    \"OTHER-DEVICE\" =     {\n        SimulatorWindowOrientation = LandscapeRight;\n    };\n    %q =     {\n        ChromeTint = \"\";\n        SimulatorWindowOrientation = %s;\n        SimulatorWindowRotationAngle = \"-90\";\n    };\n}\n", testUDID, f.orientation)), nil
	case "xcrun":
		state := f.state
		if state == "" {
			state = "Booted"
		}
		return []byte(fmt.Sprintf(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-26-5":[{"udid":%q,"name":"Test iPhone","state":%q}]}}`, testUDID, state)), nil
	case "osascript":
		f.osascripts = append(f.osascripts, args[2:]) // after -e and the script text
		if f.scriptErr != nil {
			return []byte(f.scriptOut), f.scriptErr
		}
		n, _ := strconv.Atoi(args[4])
		cur := cycleIndex(firstNonEmpty(f.orientation, "Portrait"))
		for i := 0; i < n && !f.stuck; i++ {
			if args[3] == "left" {
				cur = (cur + 1) % 4
			} else {
				cur = (cur + 3) % 4
			}
		}
		if !f.stuck {
			f.orientation = iosOrientationCycle[cur]
		}
		return nil, nil
	}
	return nil, errors.New("unexpected command " + name)
}

func quick(t *testing.T) {
	t.Helper()
	old := rotateSettle
	rotateSettle = time.Millisecond
	t.Cleanup(func() { rotateSettle = old })
}

func TestRotateIOSReachesEveryOrientationFromEveryOrientation(t *testing.T) {
	quick(t)
	targets := map[string]string{
		"portrait": "Portrait", "landscape": "LandscapeLeft", "reverse-portrait": "PortraitUpsideDown", "reverse-landscape": "LandscapeRight",
		"left": "LandscapeLeft", "right": "LandscapeRight", "upside-down": "PortraitUpsideDown", "Landscape": "LandscapeLeft", "": "Portrait",
	}
	starts := append([]string{""}, iosOrientationCycle...)
	for in, want := range targets {
		for _, start := range starts {
			t.Run(fmt.Sprintf("%q from %q", in, start), func(t *testing.T) {
				f := &fakeSimulator{orientation: start}
				if err := RotateIOS(context.Background(), f, testUDID, in); err != nil {
					t.Fatal(err)
				}
				if got := firstNonEmpty(f.orientation, "Portrait"); got != want {
					t.Fatalf("ended in %s, want %s", got, want)
				}
			})
		}
	}
}

func TestRotateIOSLandscapeIsOneRotateLeftFromPortrait(t *testing.T) {
	quick(t)
	f := &fakeSimulator{}
	if err := RotateIOS(context.Background(), f, testUDID, "landscape"); err != nil {
		t.Fatal(err)
	}
	if len(f.osascripts) != 1 {
		t.Fatalf("osascript ran %d times: %v", len(f.osascripts), f.osascripts)
	}
	// window prefix is the simulator's name, then the direction and the count; the name is an argument, not script text
	if got := f.osascripts[0]; got[0] != "Test iPhone – " || got[1] != "left" || got[2] != "1" {
		t.Fatalf("osascript arguments = %q", got)
	}
}

func TestPlanRotateIOS(t *testing.T) {
	tests := []struct {
		from, to, dir string
		presses       int
	}{
		{"Portrait", "Portrait", "", 0},
		{"Portrait", "LandscapeLeft", "left", 1},
		{"Portrait", "LandscapeRight", "right", 1},
		{"Portrait", "PortraitUpsideDown", "left", 2},
		{"LandscapeLeft", "Portrait", "right", 1},
		{"LandscapeLeft", "LandscapeRight", "left", 2},
		{"LandscapeRight", "Portrait", "left", 1},
		{"PortraitUpsideDown", "LandscapeLeft", "right", 1},
	}
	for _, tt := range tests {
		t.Run(tt.from+" to "+tt.to, func(t *testing.T) {
			dir, n, err := PlanRotateIOS(tt.from, tt.to)
			if err != nil || dir != tt.dir || n != tt.presses {
				t.Fatalf("got %q x%d, %v; want %q x%d", dir, n, err, tt.dir, tt.presses)
			}
		})
	}
	if _, _, err := PlanRotateIOS("Sideways", "Portrait"); err == nil {
		t.Error("an unknown current orientation must be an error")
	}
}

func TestRotateIOSAlreadyThereDoesNotTouchTheSimulator(t *testing.T) {
	quick(t)
	f := &fakeSimulator{orientation: "LandscapeLeft"}
	if err := RotateIOS(context.Background(), f, testUDID, "landscape"); err != nil {
		t.Fatal(err)
	}
	if len(f.osascripts) != 0 {
		t.Fatalf("no key press expected, got %v", f.osascripts)
	}
}

func TestRotateIOSRefusals(t *testing.T) {
	quick(t)
	tests := []struct {
		name    string
		sim     *fakeSimulator
		udid    string
		value   string
		wantErr string
	}{
		{"booted is not a device", &fakeSimulator{}, "booted", "landscape", "name one specific device"},
		{"empty device", &fakeSimulator{}, "", "landscape", "name one specific device"},
		{"shell characters", &fakeSimulator{}, "A; rm -rf /", "landscape", "name one specific device"},
		{"bad orientation", &fakeSimulator{}, testUDID, "diagonal", "orientation must be one of"},
		{"shutdown simulator", &fakeSimulator{state: "Shutdown"}, testUDID, "landscape", "boot it before rotating"},
		{"unknown simulator", &fakeSimulator{}, "00000000-0000-0000-0000-000000000000", "landscape", "no simulator with the UDID"},
		{"no accessibility permission", &fakeSimulator{scriptErr: errors.New("exit 1"), scriptOut: "execution error: osascript is not allowed assistive access. (-1719)"}, testUDID, "landscape", "Accessibility permission"},
		{"no simulator window", &fakeSimulator{scriptErr: errors.New("exit 1"), scriptOut: "execution error: no Simulator window for Test iPhone –  (-2700)"}, testUDID, "landscape", "open -a Simulator"},
		{"two windows with the name", &fakeSimulator{scriptErr: errors.New("exit 1"), scriptOut: "execution error: more than one Simulator window for X"}, testUDID, "landscape", "more than one Simulator window"},
		{"the simulator ignores the keys", &fakeSimulator{stuck: true}, testUDID, "landscape", "did not reach LandscapeLeft"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := RotateIOS(context.Background(), tt.sim, tt.udid, tt.value)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestRotateIOSNeverTouchesAnotherSimulatorsState(t *testing.T) {
	// The other device in the preferences is LandscapeRight; this simulator has no entry, so it is Portrait and one Rotate Left
	// reaches landscape. Reading the wrong block would turn it the other way.
	quick(t)
	f := &fakeSimulator{}
	if err := RotateIOS(context.Background(), f, testUDID, "landscape"); err != nil {
		t.Fatal(err)
	}
	if f.osascripts[0][1] != "left" || f.osascripts[0][2] != "1" {
		t.Fatalf("got %v", f.osascripts[0])
	}
}

func TestParseIOSOrientation(t *testing.T) {
	plist := `{
    "AAAA-1" =     {
        ChromeTint = "";
        SimulatorExternalDisplay = 2114;
        SimulatorWindowOrientation = PortraitUpsideDown;
        SimulatorWindowRotationAngle = 180;
    };
    "BBBB-2" =     {
        SimulatorWindowOrientation = "LandscapeRight";
        SimulatorWindowRotationAngle = "-90";
    };
    "CCCC-3" =     {
        ChromeTint = "";
    };
    "EEEE-5" =     {
        SimulatorWindowGeometry =         {
            "WIN-1" =             {
                WindowScale = 1;
            };
        };
        SimulatorWindowOrientation = LandscapeLeft;
    };
}`
	for udid, want := range map[string]string{"AAAA-1": "PortraitUpsideDown", "BBBB-2": "LandscapeRight", "CCCC-3": "Portrait", "EEEE-5": "LandscapeLeft", "DDDD-4": "Portrait"} {
		if got := parseIOSOrientation(plist, udid); got != want {
			t.Errorf("%s: got %s, want %s", udid, got, want)
		}
	}
}

func TestIOSOrientationNoPreferencesYet(t *testing.T) {
	f := &failingDefaults{}
	got, err := IOSOrientation(context.Background(), f, testUDID)
	if err != nil || got != "Portrait" {
		t.Fatalf("got %q, %v", got, err)
	}
}

type failingDefaults struct{}

func (failingDefaults) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("The domain/default pair of (com.apple.iphonesimulator, DevicePreferences) does not exist"), errors.New("exit 1")
}

func TestApplyOrientationOnIOSTurnsTheSimulator(t *testing.T) {
	quick(t)
	f := &fakeSimulator{}
	if err := Apply(context.Background(), f, Request{Platform: IOS, Device: testUDID, Setting: Orientation, Value: "reverse-landscape"}); err != nil {
		t.Fatal(err)
	}
	if f.orientation != "LandscapeRight" {
		t.Fatalf("ended in %s", f.orientation)
	}
	if err := Apply(context.Background(), f, Request{Platform: IOS, Device: "booted", Setting: Orientation, Value: "landscape"}); err == nil {
		t.Fatal("booted must be refused")
	}
}

func TestRotateScriptTakesTheWindowNameAsAnArgument(t *testing.T) {
	// A simulator named to break out of a script string must stay data: the script text is fixed and never built from the name.
	if strings.Contains(rotateScript, "%") || !strings.Contains(rotateScript, "item 1 of argv") {
		t.Fatal("the script must read the window name from argv")
	}
}

// TestRotateIOSOnARealSimulator turns a real, booted simulator named by FLUTTERPROBE_ROTATE_UDID through every orientation and
// reads each back from the Simulator preferences. It needs macOS, the Simulator app with that device's window open and the
// Accessibility permission, so it is skipped unless the variable is set. It puts the simulator back in portrait.
func TestRotateIOSOnARealSimulator(t *testing.T) {
	udid := os.Getenv("FLUTTERPROBE_ROTATE_UDID")
	if udid == "" {
		t.Skip("set FLUTTERPROBE_ROTATE_UDID to a booted simulator (its window open in the Simulator app) to run this on a device")
	}
	ctx := context.Background()
	t.Cleanup(func() { _ = RotateIOS(ctx, nil, udid, "portrait") })
	for _, c := range []struct{ in, want string }{
		{"landscape", "LandscapeLeft"},
		{"reverse-landscape", "LandscapeRight"},
		{"reverse-portrait", "PortraitUpsideDown"},
		{"portrait", "Portrait"},
		{"right", "LandscapeRight"},
		{"left", "LandscapeLeft"},
		{"portrait", "Portrait"},
	} {
		if err := RotateIOS(ctx, nil, udid, c.in); err != nil {
			t.Fatalf("rotate %s: %v", c.in, err)
		}
		got, err := IOSOrientation(ctx, nil, udid)
		if err != nil || got != c.want {
			t.Fatalf("after rotate %s the simulator is %q (%v), want %s", c.in, got, err, c.want)
		}
	}
}
