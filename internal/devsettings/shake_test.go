package devsettings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// shakeHost plays the host for a shake: the emulator console answers each `emu sensor set` with OK (or KO for a value it
// refuses), simctl lists one simulator, and osascript is recorded.
type shakeHost struct {
	calls     []string
	koOn      string // a value the console refuses ("" = none)
	scriptOut string
	scriptErr error
	state     string
}

func (h *shakeHost) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	h.calls = append(h.calls, name+" "+strings.Join(args, " "))
	switch name {
	case "adb":
		if h.koOn != "" && strings.HasSuffix(args[len(args)-1], h.koOn) {
			return []byte("KO: bad value\n"), nil
		}
		return []byte("OK\n"), nil
	case "xcrun":
		state := h.state
		if state == "" {
			state = "Booted"
		}
		return []byte(fmt.Sprintf(`{"devices":{"rt":[{"udid":%q,"name":"Test iPhone","state":%q}]}}`, testUDID, state)), nil
	case "osascript":
		return []byte(h.scriptOut), h.scriptErr
	}
	return nil, errors.New("unexpected command " + name)
}

func quickShake(t *testing.T) {
	t.Helper()
	old := shakeInterval
	shakeInterval = time.Millisecond
	t.Cleanup(func() { shakeInterval = old })
}

func TestPlanShakeAndroidEmulator(t *testing.T) {
	cmds, err := PlanShake(Android, "emulator-5560")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != shakeSwings+1 {
		t.Fatalf("got %d commands, want %d swings and a rest", len(cmds), shakeSwings)
	}
	for i, c := range cmds {
		want := fmt.Sprintf("-s emulator-5560 emu sensor set acceleration %d:9.81:0", shakeSwingMS2*[]int{1, -1}[i%2])
		if i == len(cmds)-1 {
			want = "-s emulator-5560 emu sensor set acceleration " + shakeRest
		}
		if c.Name != "adb" || strings.Join(c.Args, " ") != want {
			t.Errorf("command %d = %s %v, want adb %s", i, c.Name, c.Args, want)
		}
	}
}

func TestPlanShakeRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, device string
		p            Platform
		want         string
	}{
		{"a physical Android device", "R58M12ABCDE", Android, "physical Android device"},
		{"booted", "booted", Android, "name one specific device"},
		{"no device", "", Android, "name one specific device"},
		{"a simulator has no plan", testUDID, IOS, "ShakeIOS"},
		{"unknown platform", "emulator-5554", Platform("web"), "unknown platform"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if cmds, err := PlanShake(tc.p, tc.device); err == nil || !strings.Contains(err.Error(), tc.want) || cmds != nil {
				t.Fatalf("PlanShake = %v, %v; want an error containing %q", cmds, err, tc.want)
			}
		})
	}
}

func TestShakeAndroidSendsEverySwingAndEndsAtRest(t *testing.T) {
	quickShake(t)
	h := &shakeHost{}
	if err := ShakeAndroid(context.Background(), h, "emulator-5560"); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != shakeSwings+1 {
		t.Fatalf("ran %d commands, want %d", len(h.calls), shakeSwings+1)
	}
	if last := h.calls[len(h.calls)-1]; !strings.HasSuffix(last, shakeRest) {
		t.Errorf("the last command %q must put the accelerometer back to rest", last)
	}
	if !strings.HasSuffix(h.calls[0], "30:9.81:0") || !strings.HasSuffix(h.calls[1], "-30:9.81:0") {
		t.Errorf("the swings must alternate sides: %q, %q", h.calls[0], h.calls[1])
	}
}

// adb emu exits 0 when the console says KO, so a refused swing must still fail the step, and the accelerometer must be put
// back to rest rather than left at a swing value.
func TestShakeAndroidFailsOnAConsoleRefusalAndRestoresRest(t *testing.T) {
	quickShake(t)
	h := &shakeHost{koOn: "-30:9.81:0"}
	err := ShakeAndroid(context.Background(), h, "emulator-5560")
	if err == nil || !strings.Contains(err.Error(), "refused the shake") {
		t.Fatalf("err = %v, want the console refusal", err)
	}
	if last := h.calls[len(h.calls)-1]; !strings.HasSuffix(last, shakeRest) {
		t.Errorf("after a refusal the last command must restore rest, got %q", last)
	}
}

func TestShakeAndroidPhysicalDeviceRunsNothing(t *testing.T) {
	h := &shakeHost{}
	if err := ShakeAndroid(context.Background(), h, "R58M12ABCDE"); err == nil || !strings.Contains(err.Error(), "physical Android device") {
		t.Fatalf("err = %v", err)
	}
	if len(h.calls) != 0 {
		t.Errorf("a physical device must run no command, ran %q", h.calls)
	}
}

func TestShakeAndroidStopsWhenTheContextEnds(t *testing.T) {
	old := shakeInterval
	shakeInterval = time.Hour
	t.Cleanup(func() { shakeInterval = old })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ShakeAndroid(ctx, &shakeHost{}, "emulator-5560"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestShakeIOSPressesShakeInTheNamedSimulatorWindow(t *testing.T) {
	h := &shakeHost{}
	if err := ShakeIOS(context.Background(), h, testUDID); err != nil {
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
	if !strings.Contains(script, "key code 6 using {control down, command down}") {
		t.Error("the script must press Control+Command+Z (Device > Shake) by key code")
	}
	if strings.Contains(shakeScript, "%") || !strings.Contains(shakeScript, "item 1 of argv") {
		t.Error("the window name must be read from argv, never built into the script")
	}
}

func TestShakeIOSRefusalsAndMessages(t *testing.T) {
	for _, tc := range []struct {
		name, udid string
		host       *shakeHost
		want       string
	}{
		{"booted", "booted", &shakeHost{}, "name one specific device"},
		{"a shut down simulator", testUDID, &shakeHost{state: "Shutdown"}, "boot it before shaking"},
		{"no accessibility permission", testUDID, &shakeHost{scriptErr: errors.New("exit 1"), scriptOut: "not allowed assistive access (-25211)"}, "shake needs the macOS Accessibility permission"},
		{"no window", testUDID, &shakeHost{scriptErr: errors.New("exit 1"), scriptOut: "no Simulator window for Test iPhone"}, "open it with"},
		{"two windows", testUDID, &shakeHost{scriptErr: errors.New("exit 1"), scriptOut: "more than one Simulator window"}, "so shake cannot tell which"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ShakeIOS(context.Background(), tc.host, tc.udid)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "rotat") {
				t.Errorf("a shake error must not talk about rotating: %v", err)
			}
		})
	}
}

// TestShakeAndroidOnARealEmulator shakes the emulator named by FLUTTERPROBE_SHAKE_SERIAL (for example emulator-5560) and reads
// the accelerometer back to prove the console took the commands and the resting value is restored. Skipped unless set.
func TestShakeAndroidOnARealEmulator(t *testing.T) {
	serial := os.Getenv("FLUTTERPROBE_SHAKE_SERIAL")
	if serial == "" {
		t.Skip("set FLUTTERPROBE_SHAKE_SERIAL to a running emulator (emulator-5554) to run this on a device")
	}
	if err := ShakeAndroid(context.Background(), nil, serial); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("adb", "-s", serial, "emu", "sensor", "get", "acceleration").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "acceleration = "+shakeRest) {
		t.Fatalf("after the shake the accelerometer reads %q (%v), want rest %s", out, err, shakeRest)
	}
}

// TestShakeIOSOnARealSimulator presses Device > Shake in the simulator named by FLUTTERPROBE_SHAKE_UDID. It needs macOS, the
// Simulator app with that device's window open and the Accessibility permission. Skipped unless set.
func TestShakeIOSOnARealSimulator(t *testing.T) {
	udid := os.Getenv("FLUTTERPROBE_SHAKE_UDID")
	if udid == "" {
		t.Skip("set FLUTTERPROBE_SHAKE_UDID to a booted simulator (its window open in the Simulator app) to run this on a device")
	}
	if err := ShakeIOS(context.Background(), nil, udid); err != nil {
		t.Fatal(err)
	}
}
