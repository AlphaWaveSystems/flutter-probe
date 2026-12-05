package runner

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-279: a run that attaches to an app that is already running (left behind the launcher by an earlier run) must have its first `open the app`
// bring the app to the front. The agent's own `open` runs inside the app and passed while the launcher still showed.

// fakeAdb is an adb that logs every call to a file and fails the ones whose arguments contain failOn (when set).
func fakeAdb(t *testing.T, failOn string) (adb, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake adb is a shell script")
	}
	dir := t.TempDir()
	log = filepath.Join(dir, "adb.log")
	adb = filepath.Join(dir, "adb")
	script := "#!/bin/sh\necho \"$@\" >> '" + log + "'\n"
	if failOn != "" {
		script += "case \"$*\" in *'" + failOn + "'*) echo boom >&2; exit 1;; esac\n"
	}
	if err := os.WriteFile(adb, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return adb, log
}

func openFirstContext(adb string) *DeviceContext {
	return &DeviceContext{
		Manager:  device.NewManagerWithPaths(device.ToolPaths{ADB: adb}),
		Platform: device.PlatformAndroid,
		Serial:   "emulator-5999",
		AppID:    "com.example.app",
	}
}

func starts(t *testing.T, log string) int {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, "am start") && strings.Contains(l, "com.example.app/") {
			n++
		}
	}
	return n
}

func openStep(t *testing.T, e *Executor) error {
	t.Helper()
	return e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbOpen})
}

func TestFirstOpenTheAppBringsARunningAppToTheFront(t *testing.T) {
	adb, log := fakeAdb(t, "")
	dc := openFirstContext(adb)
	e := NewExecutor(&fakeAIClient{}, dc, nil, time.Second, false)

	if err := openStep(t, e); err != nil {
		t.Fatal(err)
	}
	if got := starts(t, log); got != 1 {
		t.Fatalf("the first `open the app` must start the launcher activity once to bring the app forward, ran it %d times", got)
	}
	if err := openStep(t, e); err != nil {
		t.Fatal(err)
	}
	if got := starts(t, log); got != 1 {
		t.Errorf("only the first `open the app` brings the app forward, the second ran the launcher again (%d)", got)
	}
}

func TestOpenTheAppAfterThisRunStartedTheAppDoesNotLaunchAgain(t *testing.T) {
	adb, log := fakeAdb(t, "")
	dc := openFirstContext(adb)
	if err := dc.LaunchApp(context.Background()); err != nil { // what `restart the app` and a launch do: the app is in front
		t.Fatal(err)
	}
	before := starts(t, log)
	e := NewExecutor(&fakeAIClient{}, dc, nil, time.Second, false)
	if err := openStep(t, e); err != nil {
		t.Fatal(err)
	}
	if got := starts(t, log); got != before {
		t.Errorf("the app was started by this run, so it is in front: no further launch (before %d, after %d)", before, got)
	}
}

func TestOpenTheAppAfterPressHomeLaunchesOnce(t *testing.T) {
	adb, log := fakeAdb(t, "")
	dc := openFirstContext(adb)
	dc.SettingsRun = &shakeHost{}
	if err := dc.PressHome(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(&fakeAIClient{}, dc, nil, time.Second, false)
	if err := openStep(t, e); err != nil {
		t.Fatal(err)
	}
	if got := starts(t, log); got != 1 {
		t.Errorf("after press home the step launches the app once, not twice (press home and the first-run bring-forward): %d", got)
	}
}

func TestFirstOpenTheAppStillPassesWhenTheLauncherCannotBeRun(t *testing.T) {
	adb, log := fakeAdb(t, "am start")
	e := NewExecutor(&fakeAIClient{}, openFirstContext(adb), nil, time.Second, false)
	if err := openStep(t, e); err != nil {
		t.Fatalf("a device that cannot bring the app forward keeps the step passing, as before: %v", err)
	}
	if err := openStep(t, e); err != nil {
		t.Fatal(err)
	}
	if got := starts(t, log); got != 1 {
		t.Errorf("the failed bring-forward is tried once, not at every step: %d", got)
	}
}

func TestOpenTheAppWithoutALocalDevice(t *testing.T) {
	e := NewExecutor(&fakeAIClient{}, nil, nil, time.Second, false)
	if err := openStep(t, e); err != nil {
		t.Fatalf("cloud mode has no device to bring forward and the step is the agent's open: %v", err)
	}
}

func TestTakeNeverLaunchedIsOnceAndALaunchClearsIt(t *testing.T) {
	adb, _ := fakeAdb(t, "")
	dc := openFirstContext(adb)
	if !dc.TakeNeverLaunched() || dc.TakeNeverLaunched() {
		t.Fatal("the mark must be taken exactly once")
	}
	dc = openFirstContext(adb)
	if err := dc.RestartAppWith(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if dc.TakeNeverLaunched() {
		t.Error("a restart puts the app in front: nothing is left to bring forward")
	}
}

// A device context with no device manager (a unit-test context) has nothing to run the launcher with: the step is the agent's open, as before.
func TestFirstOpenTheAppWithNoDeviceManagerDoesNotPanic(t *testing.T) {
	dc := &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5999", AppID: "com.example.app"}
	e := NewExecutor(&fakeAIClient{}, dc, nil, time.Second, false)
	if err := openStep(t, e); err != nil {
		t.Fatal(err)
	}
}
