package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

const (
	csUDID   = "11111111-2222-3333-4444-555555555555"
	csBundle = "dev.probe.fixture"
)

// csHost answers the two host questions of the simulator look: the app list of the simulator and its log.
type csHost struct {
	mu       sync.Mutex
	pids     []string // one answer per `launchctl list`, the last repeated: a pid, or "-" / "none" (the app is not in the listing, as for an app that is not running)
	listCall int
	listErr  error
	logOut   string
	logErr   error
	calls    [][]string
}

func (h *csHost) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, append([]string{name}, args...))
	if name != "xcrun" || len(args) < 4 || args[0] != "simctl" || args[1] != "spawn" || args[2] != csUDID {
		return nil, errors.New("unexpected host call")
	}
	switch args[3] {
	case "launchctl":
		if h.listErr != nil {
			return nil, h.listErr
		}
		i := h.listCall
		h.listCall++
		if i >= len(h.pids) {
			i = len(h.pids) - 1
		}
		if h.pids[i] == "none" {
			return []byte("PID\tStatus\tLabel\n-\t0\tcom.apple.SpringBoard\n"), nil
		}
		return []byte("PID\tStatus\tLabel\n" + h.pids[i] + "\t0\tUIKitApplication:" + csBundle + "[0x1][rb-legacy]\n"), nil
	case "log":
		return []byte(h.logOut), h.logErr
	}
	return nil, errors.New("unexpected simctl call")
}

func (h *csHost) count(word string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.calls {
		for _, w := range c {
			if w == word {
				n++
				break
			}
		}
	}
	return n
}

func csReport(t *testing.T, dir, bundle, udid string, mod time.Time) {
	t.Helper()
	cap := mod.Format("2006-01-02 15:04:05.0000 -0700")
	body := `{"pid":4242,"procName":"Runner","procPath":"/Users/x/Library/Developer/CoreSimulator/Devices/` + udid + `/data/Runner.app/Runner",` +
		`"captureTime":"` + cap + `","faultingThread":0,"exception":{"type":"EXC_CRASH","signal":"SIGABRT"},"termination":{"namespace":"SIGNAL","indicator":"Abort trap: 6"},` +
		`"threads":[{"frames":[{"imageIndex":0,"imageOffset":1,"symbol":"abort"}]}],"usedImages":[{"name":"libsystem_c.dylib"}]}`
	p := filepath.Join(dir, "Runner-"+udid[:4]+".ips")
	if err := os.WriteFile(p, []byte(`{"bundleID":"`+bundle+`"}`+"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func csExecutor(h *csHost, dir string, physical bool) *Executor {
	dc := &DeviceContext{Serial: csUDID, Platform: device.PlatformIOS, AppID: csBundle, CrashEvidence: true, CrashHost: h, CrashReportsDir: dir, CrashPoll: time.Millisecond, IsPhysical: physical}
	e := NewExecutor(nil, dc, nil, time.Second, false)
	e.startedAt = time.Now().Add(-5 * time.Second)
	return e
}

func TestSimCrashFindsTheReportAndTheLog(t *testing.T) {
	dir := t.TempDir()
	csReport(t, dir, csBundle, csUDID, time.Now())
	h := &csHost{pids: []string{"-"}, logOut: "10:00:01 Runner[4242]: about to abort\n"}
	e := csExecutor(h, dir, false)
	e.collectCrashOnce(context.Background())
	c := e.CrashReport()
	if c == nil || !c.Gone || c.Kind != device.ExitNativeCrash || c.Evidence.Exit == nil || c.Evidence.Exit.PID != 4242 {
		t.Fatalf("report = %+v", c)
	}
	if want := "the app died during this test: native_crash (pid 4242): EXC_CRASH (SIGABRT): Abort trap: 6"; c.Line() != want {
		t.Errorf("line = %q, want %q", c.Line(), want)
	}
	if len(c.Evidence.CrashLines) < 3 || c.LogName != "simulator.log" || len(c.LogLines) != 1 {
		t.Errorf("crash lines %d, log %q %d", len(c.Evidence.CrashLines), c.LogName, len(c.LogLines))
	}
	// every call is a read of the named simulator
	for _, call := range h.calls {
		if call[0] != "xcrun" || call[2] != "spawn" || call[3] != csUDID {
			t.Errorf("a call that does not name the simulator: %q", call)
		}
	}
	// the files and the artifacts
	files, err := writeCrashFiles(t.TempDir(), "a.probe", "t", 1, c)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	if strings.Join(names, ",") != "exit.txt,crash.txt,simulator.log" {
		t.Errorf("files = %v", names)
	}
	c.Files = files
	if got := withCrashArtifacts([]string{"shot.png"}, c); len(got) != 4 || got[0] != "shot.png" {
		t.Errorf("artifacts = %v", got)
	}
	if got := withCrashArtifacts([]string{"shot.png"}, nil); len(got) != 1 {
		t.Errorf("a test with no crash evidence changed its artifacts: %v", got)
	}
}

func TestSimCrashDecisions(t *testing.T) {
	tests := []struct {
		name       string
		pids       []string
		report     string // "mine", "other-sim", "other-app", "old" or ""
		appStopped bool
		wantNil    bool
		wantKind   device.ExitKind
		wantLists  int // looks at the simulator
	}{
		{"the app is gone and its report is there", []string{"-"}, "mine", false, false, device.ExitNativeCrash, 1},
		{"the app has run again since and the report is there", []string{"900"}, "mine", false, false, device.ExitNativeCrash, 1},
		{"the app runs and no report: slow, not dead", []string{"900"}, "", false, true, "", 1},
		{"the report of another simulator is not ours", []string{"900"}, "other-sim", false, true, "", 1},
		{"the report of another app is not ours", []string{"900"}, "other-app", false, true, "", 1},
		{"a report from before the test is not ours", []string{"900"}, "old", false, true, "", 1},
		{"the test stopped the app on purpose", []string{"-"}, "", true, true, "", 1},
		{"gone and the report comes at the third look", []string{"-", "-", "-"}, "late", false, false, device.ExitNativeCrash, 3},
		{"gone and no report ever: said as unknown after the looks", []string{"none"}, "", false, false, device.ExitUnknown, crashSimPolls},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			switch tc.report {
			case "mine":
				csReport(t, dir, csBundle, csUDID, time.Now())
			case "other-sim":
				csReport(t, dir, csBundle, "AAAAAAAA-2222-3333-4444-555555555555", time.Now())
			case "other-app":
				csReport(t, dir, "dev.probe.other", csUDID, time.Now())
			case "old":
				csReport(t, dir, csBundle, csUDID, time.Now().Add(-time.Hour))
			}
			h := &csHost{pids: tc.pids}
			e := csExecutor(h, dir, false)
			e.appStopped = tc.appStopped
			if tc.report == "late" {
				go func() {
					for h.count("launchctl") < 2 {
						time.Sleep(time.Millisecond)
					}
					csReport(t, dir, csBundle, csUDID, time.Now())
				}()
			}
			e.collectCrashOnce(context.Background())
			c := e.CrashReport()
			if (c == nil) != tc.wantNil {
				t.Fatalf("report = %+v", c)
			}
			if c != nil && c.Kind != tc.wantKind {
				t.Errorf("kind = %q, want %q", c.Kind, tc.wantKind)
			}
			if tc.report != "late" && h.count("launchctl") != tc.wantLists {
				t.Errorf("looked at the simulator %d times, want %d", h.count("launchctl"), tc.wantLists)
			}
		})
	}
}

func TestSimCrashGuards(t *testing.T) {
	dir := t.TempDir()
	csReport(t, dir, csBundle, csUDID, time.Now())
	// a physical iPhone: no call, no report (crash evidence is not available for it)
	h := &csHost{pids: []string{"-"}}
	e := csExecutor(h, dir, true)
	e.collectCrashOnce(context.Background())
	if len(h.calls) != 0 || e.CrashReport() != nil {
		t.Errorf("physical: %d calls, report %v", len(h.calls), e.CrashReport())
	}
	// off
	h = &csHost{pids: []string{"-"}}
	e = csExecutor(h, dir, false)
	e.deviceCtx.CrashEvidence = false
	e.collectCrashOnce(context.Background())
	if len(h.calls) != 0 || e.CrashReport() != nil {
		t.Errorf("off: %d calls", len(h.calls))
	}
	// a serial that is not a simulator UDID is never put in a command
	h = &csHost{pids: []string{"-"}}
	e = csExecutor(h, dir, false)
	e.deviceCtx.Serial = "booted"
	e.collectCrashOnce(context.Background())
	if len(h.calls) != 0 {
		t.Errorf("a serial that is not a UDID reached simctl: %v", h.calls)
	}
	// the simulator cannot be asked: not a death
	h = &csHost{listErr: errors.New("no such device")}
	e = csExecutor(h, dir, false)
	e.collectCrashOnce(context.Background())
	if e.CrashReport() != nil {
		t.Errorf("an unanswered simulator was taken for a death: %+v", e.CrashReport())
	}
	// a cancelled run makes no call
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h = &csHost{pids: []string{"-"}}
	e = csExecutor(h, dir, false)
	e.collectCrashOnce(ctx)
	if len(h.calls) != 0 {
		t.Errorf("cancelled: %d calls", len(h.calls))
	}
}

func TestSimCrashOfOneTestIsNotBlamedOnTheNext(t *testing.T) {
	dir := t.TempDir()
	csReport(t, dir, csBundle, csUDID, time.Now())
	h := &csHost{pids: []string{"900"}}
	first := csExecutor(h, dir, false)
	first.collectCrashOnce(context.Background())
	if first.CrashReport() == nil {
		t.Fatal("the first test did not get the report")
	}
	second := &Executor{deviceCtx: first.deviceCtx, startedAt: time.Now().Add(-5 * time.Second)}
	second.collectCrashOnce(context.Background())
	if second.CrashReport() != nil {
		t.Errorf("the next test was given the same report: %+v", second.CrashReport())
	}
}

func TestSimCrashLogFailureKeepsTheReport(t *testing.T) {
	dir := t.TempDir()
	csReport(t, dir, csBundle, csUDID, time.Now())
	h := &csHost{pids: []string{"-"}, logErr: errors.New("log: timed out")}
	e := csExecutor(h, dir, false)
	e.collectCrashOnce(context.Background())
	c := e.CrashReport()
	if c == nil || len(c.LogLines) != 0 || c.LogName != "" {
		t.Fatalf("report = %+v", c)
	}
	files, err := writeCrashFiles(t.TempDir(), "a.probe", "t", 1, c)
	if err != nil || len(files) != 2 {
		t.Errorf("files = %v, err = %v: with no log there is no log file", files, err)
	}
}
