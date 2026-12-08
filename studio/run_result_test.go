package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

func crashReport(summary string) *runner.CrashReport {
	return &runner.CrashReport{Gone: true, Kind: device.ExitUnknown, Evidence: device.CrashEvidence{Summary: summary}}
}

func lostConnection() error {
	return errors.New("probelink: write: write tcp 127.0.0.1:1->127.0.0.1:2: use of closed network connection")
}

// The three things Studio takes from the engine's result, and nothing else.
func TestRunResultForCopiesTheCrashLineTheTimeoutAndTheHint(t *testing.T) {
	a := &App{}
	a.SetWorkspace("/work/space")
	conn := &connection{platform: device.PlatformAndroid, cfg: &config.Config{}}
	res := runner.TestResult{TestName: "t", File: "/work/space/tests/a.probe", Error: errors.New("boom"), Crash: crashReport("java.lang.OutOfMemoryError at /work/space/lib/x.dart\nsecond line\u202e")}
	rr := a.runResultFor(res, conn)
	if !strings.HasPrefix(rr.Crash, "the app died during this test: ") || !strings.Contains(rr.Crash, "OutOfMemoryError") {
		t.Errorf("crash line = %q", rr.Crash)
	}
	// the last guard: one line, no control or invisible character, no workspace path
	if strings.ContainsAny(rr.Crash, "\n\u202e") || strings.Contains(rr.Crash, "/work/space") {
		t.Errorf("the crash line was not cleaned: %q", rr.Crash)
	}
	if rr.TimedOut || rr.TimeLimitSeconds != 0 || rr.CrashHint {
		t.Errorf("a plain failure got timeout or hint fields: %+v", rr)
	}
	timed := a.runResultFor(runner.TestResult{TestName: "t", Error: errors.New("test exceeded 90s"), TimedOut: true, TimeLimit: 90 * time.Second}, conn)
	if !timed.TimedOut || timed.TimeLimitSeconds != 90 {
		t.Errorf("timeout fields = %+v", timed)
	}
	pass := a.runResultFor(runner.TestResult{TestName: "t", Passed: true}, conn)
	if pass.Crash != "" || pass.TimedOut || pass.CrashHint {
		t.Errorf("a passing test carries failure fields: %+v", pass)
	}
	if a.runResultFor(res, nil).CrashHint {
		t.Error("a hint without a connection")
	}
}

// The hint says how to find out why the app died, only when it would help: a lost-connection failure, on a device the engine collects crash evidence from (the rule is
// runner.CrashEvidenceSupported, which the collectors use too: an Android device with a package name as the app id, or an iOS simulator with an app id), with evidence
// off and none attached. project.app is optional, and without it turning evidence on collects nothing, so there is no hint. It goes through runResultFor with a real
// connection, as a run does.
func TestCrashHintForADeviceThatHasCrashEvidence(t *testing.T) {
	const simUDID = "0123ABCD-0123-4123-8123-0123456789AB"
	const physicalUDID = "00008110-001A2B3C4D5E6F78"
	const pkg, bundle = "com.example.app", "com.example.App"
	lost := runner.TestResult{TestName: "t", Error: lostConnection()}
	// The device contexts are the engine's shape (Platform, Serial, AppID, IsPhysical), as runner.NewConfiguredDeviceContext makes them for a connection.
	androidCtx := func(mod func(*runner.DeviceContext)) *runner.DeviceContext {
		dc := &runner.DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554", AppID: pkg}
		if mod != nil {
			mod(dc)
		}
		return dc
	}
	iosCtx := func(mod func(*runner.DeviceContext)) *runner.DeviceContext {
		dc := &runner.DeviceContext{Platform: device.PlatformIOS, Serial: simUDID, AppID: bundle}
		if mod != nil {
			mod(dc)
		}
		return dc
	}
	android := func(dc *runner.DeviceContext) *connection {
		return &connection{platform: device.PlatformAndroid, deviceCtx: dc}
	}
	ios := func(dc *runner.DeviceContext) *connection {
		return &connection{platform: device.PlatformIOS, deviceCtx: dc}
	}
	// A WiFi connection as Studio makes it (studio/app.go): the platform is iOS by default and flagged unknown, the serial is host:port.
	wifi := func(mod func(*runner.DeviceContext)) *connection {
		dc := &runner.DeviceContext{Platform: device.PlatformIOS, Serial: "192.168.1.20:48686", AppID: bundle}
		if mod != nil {
			mod(dc)
		}
		return &connection{platform: device.PlatformIOS, platformUnknown: true, deviceCtx: dc}
	}
	for _, tc := range []struct {
		name     string
		res      runner.TestResult
		conn     *connection
		evidence bool
		want     bool
	}{
		{"android, lost connection, evidence off", lost, android(androidCtx(nil)), false, true},
		{"android phone (physical) has evidence too", lost, android(androidCtx(func(dc *runner.DeviceContext) { dc.IsPhysical = true; dc.Serial = "R58M123" })), false, true},
		{"android, no project.app: nothing would be collected", lost, android(androidCtx(func(dc *runner.DeviceContext) { dc.AppID = "" })), false, false},
		{"android, an app id that is not a package name", lost, android(androidCtx(func(dc *runner.DeviceContext) { dc.AppID = "not a package" })), false, false},
		{"android, no serial", lost, android(androidCtx(func(dc *runner.DeviceContext) { dc.Serial = "" })), false, false},
		{"android with no device context", lost, android(nil), false, false},
		{"ios simulator", lost, ios(iosCtx(nil)), false, true},
		{"ios simulator, lower case id", lost, ios(iosCtx(func(dc *runner.DeviceContext) { dc.Serial = strings.ToLower(simUDID) })), false, true},
		{"ios simulator, no project.app: nothing would be collected", lost, ios(iosCtx(func(dc *runner.DeviceContext) { dc.AppID = "" })), false, false},
		{"ios simulator, a blank app id", lost, ios(iosCtx(func(dc *runner.DeviceContext) { dc.AppID = "  " })), false, false},
		{"physical ios: no evidence, no hint", lost, ios(iosCtx(func(dc *runner.DeviceContext) { dc.IsPhysical = true; dc.Serial = physicalUDID })), false, false},
		{"physical ios with an id shaped like a simulator's", lost, ios(iosCtx(func(dc *runner.DeviceContext) { dc.IsPhysical = true })), false, false},
		{"ios whose id is not a simulator's", lost, ios(iosCtx(func(dc *runner.DeviceContext) { dc.Serial = physicalUDID })), false, false},
		{"ios with no device context", lost, ios(nil), false, false},
		{"a WiFi connection (platform iOS by default, flagged unknown, serial host:port)", lost, wifi(nil), false, false},
		{"a WiFi connection whose serial happens to be a simulator's UDID", lost, wifi(func(dc *runner.DeviceContext) { dc.Serial = simUDID }), false, false},
		{"a platform that is neither", lost, &connection{platform: device.Platform("web"), deviceCtx: iosCtx(func(dc *runner.DeviceContext) { dc.Platform = device.Platform("web") })}, false, false},
		{"android, evidence is on", lost, android(androidCtx(nil)), true, false},
		{"ios simulator, evidence is on", lost, ios(iosCtx(nil)), true, false},
		{"an ordinary failure on a simulator", runner.TestResult{TestName: "t", Error: errors.New("Expected to see \"x\"")}, ios(iosCtx(nil)), false, false},
		{"no error", runner.TestResult{TestName: "t"}, ios(iosCtx(nil)), false, false},
		{"it passed", runner.TestResult{TestName: "t", Passed: true, Error: lostConnection()}, ios(iosCtx(nil)), false, false},
		{"it was skipped", runner.TestResult{TestName: "t", Skipped: true, Error: lostConnection()}, android(androidCtx(nil)), false, false},
		{"evidence came with it", runner.TestResult{TestName: "t", Error: lostConnection(), Crash: crashReport("x")}, ios(iosCtx(nil)), false, false},
	} {
		tc.conn.cfg = &config.Config{}
		tc.conn.cfg.Defaults.CrashEvidence = tc.evidence
		a := &App{}
		a.SetWorkspace("/work/space")
		if got := a.runResultFor(tc.res, tc.conn).CrashHint; got != tc.want {
			t.Errorf("%s: hint = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The crash line and the timeout are for the window only: nothing of them goes into what an Explain, a Suggest a fix or the chat sends to a provider.
func TestCrashAndTimeoutFieldsAreNotInWhatTheProviderGets(t *testing.T) {
	const marker = "CRASHSECRET-9f2c"
	a := &App{}
	a.track.begin("/work/space/tests/a.probe", RunPlan{})
	a.track.result(RunResult{Name: "t", File: "/work/space/tests/a.probe", Error: "step failed", Crash: "the app died during this test: " + marker, TimedOut: true, TimeLimitSeconds: 77, CrashHint: true})
	st := a.track.snapshot()
	if got := summarizeRun(st); strings.Contains(got, marker) || strings.Contains(got, "77") || !strings.Contains(got, "step failed") {
		t.Errorf("the chat's run summary = %q", got)
	}
	failures, _, _, _ := a.explainFailures("")
	if len(failures) != 1 {
		t.Fatalf("failures = %+v", failures)
	}
	for _, f := range failures {
		all := f.Test + f.File + f.Error
		if strings.Contains(all, marker) || strings.Contains(all, "77") || f.Error != "step failed" {
			t.Errorf("what Explain would send = %+v", f)
		}
	}
}

// A real run puts the timeout fields on the result the window gets (executeRun uses runResultFor, not the bare mapping).
func TestExecuteRunSendsTheTimeoutFieldsOfAResult(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.probe")
	if err := os.WriteFile(file, []byte("test \"slow\"\n  tap \"Go\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: context.Background(), hub: newEventHub()}
	cfg := &config.Config{}
	cfg.Defaults.Timeout = 10 * time.Second
	cfg.Defaults.TestTimeout = 300 * time.Millisecond
	conn := &connection{client: &slowFake{}, cfg: cfg, platform: device.PlatformAndroid}
	a.conn = conn
	events, unsub := a.hub.subscribe()
	defer unsub()
	results, err := a.executeRun(context.Background(), file, runSelection{}, RunPlan{})
	var got *RunResult
	var names []string
	for len(events) > 0 && got == nil {
		ev := <-events
		names = append(names, ev.Name)
		if ev.Name == "run:result" {
			r := ev.Data[0].(RunResult)
			got = &r
		}
	}
	if got == nil {
		t.Fatalf("no run:result event (events %v, results %+v, err %v)", names, results, err)
	}
	if got.Passed || !got.TimedOut || got.TimeLimitSeconds < 0.29 || got.TimeLimitSeconds > 0.31 {
		t.Errorf("result = %+v, want a timed-out failure with a 0.3 s limit", *got)
	}
}

// slowFake answers every call after two seconds (or when the call's context ends): a step that outlives the test's time limit.
type slowFake struct{ runFake }

func (f *slowFake) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	select {
	case <-time.After(2 * time.Second):
		return json.RawMessage(`{}`), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *slowFake) Tap(ctx context.Context, _ probelink.SelectorParam) error {
	select {
	case <-time.After(2 * time.Second):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A test the retries ran more than once: the count, and the failed attempts before the last, each cleaned to one line.
func TestRunResultForCarriesTheAttemptsOfARetriedTest(t *testing.T) {
	a := &App{}
	a.SetWorkspace("/work/space")
	conn := &connection{platform: device.PlatformIOS, cfg: &config.Config{}}
	log := []runner.AttemptOutcome{
		{Passed: false, Error: errors.New("line 3: see \"x\": not found at /work/space/tests/a.probe\nsecond line")},
		{Passed: false, Error: errors.New("connection reset by peer \u202e")},
		{Passed: true},
	}
	rr := a.runResultFor(runner.TestResult{TestName: "t", Passed: true, Attempts: 3, AttemptLog: log}, conn)
	if rr.Attempts != 3 || len(rr.EarlierFailures) != 2 {
		t.Fatalf("result = %+v", rr)
	}
	if rr.EarlierFailures[0].Attempt != 1 || rr.EarlierFailures[1].Attempt != 2 {
		t.Errorf("attempt numbers = %+v", rr.EarlierFailures)
	}
	for _, f := range rr.EarlierFailures {
		if strings.ContainsAny(f.Error, "\n\u202e") || strings.Contains(f.Error, "/work/space") {
			t.Errorf("an earlier failure was not cleaned: %q", f.Error)
		}
	}
	if !strings.Contains(rr.EarlierFailures[0].Error, "not found") || !strings.Contains(rr.EarlierFailures[0].Error, "tests/a.probe") {
		t.Errorf("first earlier failure = %q", rr.EarlierFailures[0].Error)
	}
	// a failure on every attempt: the last attempt's error is the result's own, so it is not listed twice
	failed := a.runResultFor(runner.TestResult{TestName: "t", Error: errors.New("last"), Attempts: 2, AttemptLog: []runner.AttemptOutcome{{Error: errors.New("first")}, {Error: errors.New("last")}}}, conn)
	if failed.Attempts != 2 || len(failed.EarlierFailures) != 1 || failed.EarlierFailures[0].Error != "first" {
		t.Errorf("failed result = %+v", failed)
	}
	// one attempt: nothing about retries
	once := a.runResultFor(runner.TestResult{TestName: "t", Passed: true, Attempts: 1, AttemptLog: log[2:]}, conn)
	if once.Attempts != 0 || once.EarlierFailures != nil {
		t.Errorf("a test that ran once carries retry fields: %+v", once)
	}
	if none := a.runResultFor(runner.TestResult{TestName: "t", Passed: true}, conn); none.Attempts != 0 {
		t.Errorf("a result with no attempt count: %+v", none)
	}
}

func TestEarlierFailuresAreCappedAndNeverListTheLastAttempt(t *testing.T) {
	var log []runner.AttemptOutcome
	for i := 0; i < 9; i++ {
		log = append(log, runner.AttemptOutcome{Error: errors.New("e")})
	}
	got := earlierFailures(runner.TestResult{Attempts: 9, AttemptLog: log}, "")
	if len(got) != maxEarlierFailures {
		t.Errorf("listed %d earlier failures, want the cap of %d", len(got), maxEarlierFailures)
	}
	if got[len(got)-1].Attempt != maxEarlierFailures {
		t.Errorf("attempt numbers = %+v", got)
	}
	if got := earlierFailures(runner.TestResult{AttemptLog: []runner.AttemptOutcome{{Error: errors.New("only")}}}, ""); len(got) != 0 {
		t.Errorf("the only attempt is the last: %+v", got)
	}
	if got := earlierFailures(runner.TestResult{AttemptLog: []runner.AttemptOutcome{{}, {}}}, ""); len(got) != 1 || got[0].Error != "(no error text)" {
		t.Errorf("an attempt with no error text = %+v", got)
	}
}

// The attempts are for the window only: they are not in what the chat or an Explain sends.
func TestAttemptFieldsAreNotInWhatTheProviderGets(t *testing.T) {
	const marker = "EARLIERSECRET-31ab"
	a := &App{}
	a.track.begin("/work/space/tests/a.probe", RunPlan{})
	a.track.result(RunResult{Name: "t", File: "/work/space/tests/a.probe", Error: "step failed", Attempts: 7391, EarlierFailures: []AttemptNote{{Attempt: 1, Error: marker}}})
	if got := summarizeRun(a.track.snapshot()); strings.Contains(got, marker) || strings.Contains(got, "attempt") || strings.Contains(got, "7391") {
		t.Errorf("the chat's run summary = %q", got)
	}
	failures, _, _, _ := a.explainFailures("")
	for _, f := range failures {
		if strings.Contains(f.Test+f.File+f.Error, marker) || strings.Contains(f.Test+f.File+f.Error, "7391") || f.Error != "step failed" {
			t.Errorf("what Explain would send = %+v", f)
		}
	}
}

// A failed generated test carries the Dart file:line it comes from to the window; a hand-written one carries none, and the text passes the last
// guard.
func TestRunResultForCopiesTheDartSource(t *testing.T) {
	a := &App{}
	a.SetWorkspace("/work/space")
	gen := runner.TestResult{TestName: "t", File: "tests/generated/login.probe", Error: errors.New("boom"), SourceFile: "lib/login.dart", SourceLine: 6}
	if rr := a.runResultFor(gen, nil); rr.Source != "lib/login.dart:6" {
		t.Errorf("source = %q", rr.Source)
	}
	hand := runner.TestResult{TestName: "t", File: "tests/a.probe", Error: errors.New("boom")}
	if rr := a.runResultFor(hand, nil); rr.Source != "" {
		t.Errorf("a hand-written test has no source, got %q", rr.Source)
	}
	odd := runner.TestResult{TestName: "t", File: "x.probe", Error: errors.New("boom"), SourceFile: "lib/a\nb\u202e.dart", SourceLine: 3}
	if rr := a.runResultFor(odd, nil); strings.ContainsAny(rr.Source, "\n\u202e") {
		t.Errorf("the source was not cleaned: %q", rr.Source)
	}
}
