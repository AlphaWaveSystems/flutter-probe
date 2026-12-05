package device

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	simUDID   = "11111111-2222-3333-4444-555555555555"
	otherUDID = "AAAAAAAA-2222-3333-4444-555555555555"
	simBundle = "dev.probe.fixture"
)

func identity(s string) string { return s }

// ipsFile builds a crash report the way the system writes one: a header line of JSON, then the body.
func ipsFile(bundle, udid, captured, signal, indicator, namespace, procName string) string {
	body := `{"pid":4242,"procName":"` + procName + `","procPath":"/Users/jane/Library/Developer/CoreSimulator/Devices/` + udid + `/data/Containers/Bundle/Application/X/Runner.app/Runner",` +
		`"coalitionName":"com.apple.CoreSimulator.SimDevice.` + udid + `","captureTime":"` + captured + `","faultingThread":1,` +
		`"exception":{"type":"EXC_CRASH","signal":"` + signal + `"},"termination":{"namespace":"` + namespace + `","indicator":"` + indicator + `","code":6},` +
		`"threads":[{"frames":[]},{"triggered":true,"name":"io.flutter.1.ui","frames":[{"imageIndex":0,"imageOffset":100,"symbol":"abort"},{"imageIndex":1,"imageOffset":8,"symbol":"main"},{"imageIndex":9,"imageOffset":7}]}],` +
		`"usedImages":[{"name":"libsystem_c.dylib"},{"path":"/Users/jane/Library/Developer/CoreSimulator/Devices/` + udid + `/data/Runner.app/Runner"}]}`
	return `{"app_name":"Runner","bundleID":"` + bundle + `","timestamp":"2026-12-04 10:00:00.00 +0100"}` + "\n" + body
}

func TestParseLaunchctlApp(t *testing.T) {
	list := "PID\tStatus\tLabel\n" +
		"-\t0\tcom.apple.SpringBoard\n" +
		"812\t0\tUIKitApplication:dev.probe.fixture[0xabcd][rb-legacy]\n" +
		"-\t0\tUIKitApplication:dev.probe.other[0x1234][rb-legacy]\n" +
		"900\t-9\tUIKitApplication:dev.probe.fixture.extra[0x1][rb-legacy]\n"
	tests := []struct {
		name, bundle string
		pid          int
		ok           bool
	}{
		{"running", "dev.probe.fixture", 812, true},
		{"listed but not running", "dev.probe.other", 0, true},
		{"a longer bundle id is another app", "dev.probe", 0, true},
		{"not listed in a listing: not running", "dev.probe.none", 0, true},
		{"no listing at all: nothing can be said", "", 0, false},
	}
	for _, tc := range tests {
		text := list
		if tc.bundle == "" {
			text, tc.bundle = "Could not find service\n", "dev.probe.fixture"
		}
		pid, ok := parseLaunchctlApp(text, tc.bundle)
		if pid != tc.pid || ok != tc.ok {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", tc.name, pid, ok, tc.pid, tc.ok)
		}
	}
}

type fakeHost struct {
	out   map[string]string
	err   error
	calls [][]string
}

func (f *fakeHost) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	if f.err != nil {
		return nil, f.err
	}
	return []byte(f.out[strings.Join(args, " ")]), nil
}

func TestSimAppPIDAsksOnlyForAValidSimulator(t *testing.T) {
	h := &fakeHost{out: map[string]string{"simctl spawn " + simUDID + " launchctl list": "812\t0\tUIKitApplication:" + simBundle + "[0x1][rb-legacy]\n"}}
	if pid, ok := SimAppPID(context.Background(), h, simUDID, simBundle); pid != 812 || !ok {
		t.Fatalf("got (%d, %v)", pid, ok)
	}
	for _, bad := range []string{"booted", "../x", "", simUDID + "x"} {
		before := len(h.calls)
		if _, ok := SimAppPID(context.Background(), h, bad, simBundle); ok || len(h.calls) != before {
			t.Errorf("udid %q: asked or answered", bad)
		}
	}
	if _, ok := SimAppPID(context.Background(), h, simUDID, "a b;c"); ok {
		t.Error("a bundle id with a space and a semicolon was accepted")
	}
	h.err = errors.New("boom")
	if _, ok := SimAppPID(context.Background(), h, simUDID, simBundle); ok {
		t.Error("a failing simctl counts as an answer: it must not be taken for a death")
	}
}

func TestParseIPS(t *testing.T) {
	tests := []struct {
		name, file, kind, summaryHas string
	}{
		{"a signal", ipsFile(simBundle, simUDID, "2026-12-04 10:00:00.123 +0100", "SIGABRT", "Abort trap: 6", "SIGNAL", "Runner"), "native_crash", "EXC_CRASH (SIGABRT): Abort trap: 6"},
		{"a watchdog kill is an unresponsive app", ipsFile(simBundle, simUDID, "2026-12-04 10:00:00.123 +0100", "", "scene-update watchdog transgression", "FRONTBOARD", "Runner"), "anr", "watchdog"},
	}
	for _, tc := range tests {
		rep, procPath, coalition, ok := ParseIPS([]byte(tc.file), identity)
		if !ok || string(rep.Kind) != tc.kind || !strings.Contains(rep.Summary, tc.summaryHas) || rep.PID != 4242 || rep.BundleID != simBundle {
			t.Errorf("%s: %+v ok=%v", tc.name, rep, ok)
		}
		if !strings.Contains(procPath, simUDID) || !strings.Contains(coalition, simUDID) {
			t.Errorf("%s: path and coalition are not returned for the match", tc.name)
		}
		if rep.Captured.IsZero() {
			t.Errorf("%s: capture time not read", tc.name)
		}
		joined := strings.Join(rep.Lines, "\n")
		for _, want := range []string{"crashed thread 1 io.flutter.1.ui", "0 libsystem_c.dylib abort", "+7"} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: the crash text lacks %q:\n%s", tc.name, want, joined)
			}
		}
		if strings.Contains(joined, "/Users/jane/") {
			t.Errorf("%s: the home folder is not masked:\n%s", tc.name, joined)
		}
	}
}

func TestParseIPSRefusesWhatIsNotAReport(t *testing.T) {
	for name, in := range map[string]string{
		"empty":       "",
		"no body":     `{"a":1}`,
		"not json":    "{}\nnot json",
		"no bundleID": "{}\n{\"pid\":1}",
		"a header with no bundle id and a body with none": "{\"app_name\":\"x\"}\n{\"pid\":1,\"bundleInfo\":{}}",
		"too large": "{}\n{\"bundleID\":\"a\",\"x\":\"" + strings.Repeat("a", maxIPSBytes) + "\"}",
	} {
		if _, _, _, ok := ParseIPS([]byte(in), nil); ok {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestParseIPSIsHostileTextSafeAndMasked(t *testing.T) {
	f := ipsFile(simBundle, simUDID, "2026-12-04 10:00:00.123 +0100", "SIGSEGV", "x\\u202e\\u001b[2Jevil token=SECRET", "SIGNAL", "Runner")
	rep, _, _, ok := ParseIPS([]byte(f), func(s string) string { return strings.ReplaceAll(s, "SECRET", "[masked]") })
	if !ok {
		t.Fatal("not parsed")
	}
	all := rep.Summary + "\n" + strings.Join(rep.Lines, "\n")
	if strings.ContainsAny(all, "\x1b\u202e") || strings.Contains(all, "SECRET") || !strings.Contains(all, "[masked]") {
		t.Errorf("hostile text got through or the mask was not applied:\n%q", all)
	}
}

func TestParseIPSCapsTheFrames(t *testing.T) {
	var frames []string
	for i := 0; i < maxIPSFrames+30; i++ {
		frames = append(frames, `{"imageIndex":0,"imageOffset":1,"symbol":"f"}`)
	}
	f := `{"bundleID":"a.b"}` + "\n" + `{"pid":1,"procName":"R","faultingThread":0,"threads":[{"frames":[` + strings.Join(frames, ",") + `]}],"usedImages":[{"name":"i"}]}`
	rep, _, _, ok := ParseIPS([]byte(f), nil)
	if !ok || !rep.Truncated || len(rep.Lines) > maxIPSFrames+5 {
		t.Errorf("frames not capped: ok=%v truncated=%v lines=%d", ok, rep.Truncated, len(rep.Lines))
	}
}

func TestFindSimCrash(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string, mod time.Time) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	cap := now.Format("2006-01-02 15:04:05.000 -0700")
	write("Runner-mine.ips", ipsFile(simBundle, simUDID, cap, "SIGABRT", "Abort trap: 6", "SIGNAL", "Runner"), now)
	write("Runner-other-sim.ips", ipsFile(simBundle, otherUDID, cap, "SIGSEGV", "x", "SIGNAL", "Runner"), now.Add(time.Second))
	write("Runner-other-app.ips", ipsFile("dev.probe.other", simUDID, cap, "SIGSEGV", "x", "SIGNAL", "Runner"), now.Add(2*time.Second))
	write("Runner-old.ips", ipsFile(simBundle, simUDID, cap, "SIGSEGV", "old", "SIGNAL", "Runner"), now.Add(-time.Hour))
	write("notes.txt", "not a report", now)
	write("Broken.ips", "garbage", now.Add(3*time.Second))

	rep, ok := FindSimCrash(dir, simUDID, simBundle, now.Add(-time.Minute), identity, nil)
	if !ok || !strings.HasSuffix(rep.Path, "Runner-mine.ips") || rep.PID != 4242 {
		t.Fatalf("found %+v ok=%v: the report must match the bundle id and the simulator, and be recent", rep, ok)
	}
	if _, ok := FindSimCrash(dir, simUDID, simBundle, now.Add(-time.Minute), identity, func(IPSReport) bool { return true }); ok {
		t.Error("a report the caller has already used was returned again")
	}
	if _, ok := FindSimCrash(dir, simUDID, simBundle, now.Add(time.Minute), identity, nil); ok {
		t.Error("a report older than the test was returned")
	}
	if _, ok := FindSimCrash(dir, "booted", simBundle, now.Add(-time.Minute), identity, nil); ok {
		t.Error("an invalid simulator id searched the folder")
	}
	if _, ok := FindSimCrash(dir, simUDID, simBundle, now.Add(-time.Minute), nil, nil); ok {
		t.Error("no masking function: nothing may be returned")
	}
	if _, ok := FindSimCrash(filepath.Join(dir, "missing"), simUDID, simBundle, now.Add(-time.Minute), identity, nil); ok {
		t.Error("a missing folder found a report")
	}
}

func TestCleanLogSliceKeepsTheTailAtAWholeLine(t *testing.T) {
	var in []string
	for i := 0; i < 50; i++ {
		in = append(in, "line "+strings.Repeat("x", 18)+" \x1b[2J")
	}
	in = append(in, "", "last /Users/bob/x token=S PROBE_TOKEN=abc123xyz")
	lines, cut, err := CleanLogSlice(strings.Join(in, "\n"), func(s string) string { return strings.ReplaceAll(s, "token=S", "token=[m]") }, 200)
	if err != nil || !cut {
		t.Fatalf("err=%v cut=%v", err, cut)
	}
	total := 0
	for _, l := range lines {
		total += len(l) + 1
		if strings.ContainsAny(l, "\x1b") || l == "" {
			t.Errorf("unclean or empty line %q", l)
		}
	}
	if total > 200 || lines[len(lines)-1] != "last /Users/USER/x token=[m] PROBE_TOKEN=[masked]" {
		t.Errorf("tail wrong: total=%d last=%q", total, lines[len(lines)-1])
	}
	if _, _, err := CleanLogSlice("a", nil, 10); err == nil {
		t.Error("no masking function was accepted")
	}
}

func TestSimLogSliceChecksItsArguments(t *testing.T) {
	h := &fakeHost{out: map[string]string{}}
	start := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	h.out["simctl spawn "+simUDID+" log show --start 2026-12-04 10:00:00 --style compact --predicate process == \"Runner\""] = "10:00:01 Runner: hello\n"
	lines, _, err := SimLogSlice(context.Background(), h, simUDID, "Runner", start, identity)
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines=%v err=%v", lines, err)
	}
	for _, bad := range []string{`R" OR 1`, "a;b", "", strings.Repeat("a", 65)} {
		n := len(h.calls)
		if _, _, err := SimLogSlice(context.Background(), h, simUDID, bad, start, identity); err == nil || len(h.calls) != n {
			t.Errorf("process %q was used in a predicate", bad)
		}
	}
}

type logAdb struct {
	args []string
	out  string
	err  error
}

func (f *logAdb) RunArgs(ctx context.Context, args ...string) ([]byte, error) {
	f.args = args
	return []byte(f.out), f.err
}

func TestAndroidLogSliceNamesTheDeviceAndTheStart(t *testing.T) {
	a := &logAdb{out: "12-04 10:00:01.000  1  2 E Tag: boom\n"}
	start := time.Date(2026, 12, 4, 10, 0, 0, 5e6, time.UTC)
	lines, cut, err := AndroidLogSlice(context.Background(), a, "emulator-5580", start, identity, 0)
	if err != nil || cut || len(lines) != 1 {
		t.Fatalf("lines=%v cut=%v err=%v", lines, cut, err)
	}
	got := strings.Join(a.args, " ")
	if !strings.HasPrefix(got, "-s emulator-5580 logcat -d -v threadtime -T ") || !strings.Contains(got, "12-04 10:00:00.005") {
		t.Errorf("command: %q", got)
	}
	if _, _, err := AndroidLogSlice(context.Background(), a, " ", start, identity, 0); err == nil {
		t.Error("an empty serial was accepted")
	}
	a.err = errors.New("offline")
	if _, _, err := AndroidLogSlice(context.Background(), a, "emulator-5580", start, identity, 0); err == nil {
		t.Error("an adb failure was swallowed")
	}
}
