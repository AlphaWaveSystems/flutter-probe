package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// fakeRecorder is a videoRecorder that records how it was used and writes no file.
type fakeRecorder struct {
	started  []string
	stopped  int
	path     string
	startErr error
	stopErr  error
}

func (f *fakeRecorder) Start(_ context.Context, name string) error {
	f.started = append(f.started, name)
	return f.startErr
}

func (f *fakeRecorder) Stop(_ context.Context) (string, error) {
	f.stopped++
	return f.path, f.stopErr
}

func recordingExecutor(rec *fakeRecorder, wholeTest bool) *Executor {
	e := NewExecutor(nil, &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554"}, nil, time.Second, false)
	e.SetStepContext("f.probe", "checkout", 1)
	e.SetStepRecorder(func() videoRecorder { return rec }, wholeTest)
	return e
}

func runRec(e *Executor, s parser.ActionStep) error {
	return e.dispatchStep(context.Background(), context.Background(), s)
}

// TestRecordingStepsStartAndStopOneRecording: the name of the step names the file, the test name is the default, and the
// stopped file becomes an artifact of the test.
func TestRecordingStepsStartAndStopOneRecording(t *testing.T) {
	for _, tc := range []struct{ name, step, want string }{
		{"a named recording", "login-flow", "login-flow"},
		{"the test name by default", "", "checkout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			rec := &fakeRecorder{path: dir + "/clip.mp4"}
			e := recordingExecutor(rec, false)
			if err := runRec(e, parser.ActionStep{Verb: parser.VerbStartRecording, Name: tc.step}); err != nil {
				t.Fatal(err)
			}
			if len(rec.started) != 1 || rec.started[0] != tc.want {
				t.Errorf("started = %q, want [%q]", rec.started, tc.want)
			}
			if err := runRec(e, parser.ActionStep{Verb: parser.VerbStopRecording}); err != nil {
				t.Fatal(err)
			}
			if rec.stopped != 1 {
				t.Errorf("stopped %d times, want 1", rec.stopped)
			}
			if len(e.artifacts) != 1 || !strings.HasSuffix(e.artifacts[0], "clip.mp4") {
				t.Errorf("artifacts = %q, want the stopped file", e.artifacts)
			}
		})
	}
}

// TestRecordingStepsRefuseWrongOrder: a second start, and a stop with nothing running, are errors with a hint.
func TestRecordingStepsRefuseWrongOrder(t *testing.T) {
	rec := &fakeRecorder{path: "x.mp4"}
	e := recordingExecutor(rec, false)
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStopRecording}); err == nil || !strings.Contains(err.Error(), "start recording") {
		t.Errorf("stop first: error = %v, want a hint to start", err)
	}
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStartRecording}); err != nil {
		t.Fatal(err)
	}
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStartRecording}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("second start: error = %v, want already running", err)
	}
	if len(rec.started) != 1 {
		t.Errorf("a refused start must not start a recorder: started %d", len(rec.started))
	}
}

// TestRecordingStepsReportDeviceFailures: a recorder that cannot start or stop fails the step, and a failed start leaves
// no recording that a later stop would try to end.
func TestRecordingStepsReportDeviceFailures(t *testing.T) {
	rec := &fakeRecorder{startErr: errors.New("no screen recorder")}
	e := recordingExecutor(rec, false)
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStartRecording}); err == nil || !strings.Contains(err.Error(), "no screen recorder") {
		t.Fatalf("start error = %v", err)
	}
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStopRecording}); err == nil {
		t.Error("stop after a failed start must say that nothing runs")
	}

	rec2 := &fakeRecorder{stopErr: errors.New("file missing")}
	e2 := recordingExecutor(rec2, false)
	_ = runRec(e2, parser.ActionStep{Verb: parser.VerbStartRecording})
	if err := runRec(e2, parser.ActionStep{Verb: parser.VerbStopRecording}); err == nil || !strings.Contains(err.Error(), "file missing") {
		t.Errorf("stop error = %v", err)
	}
}

// TestRecordingStepsWhileTheWholeTestIsRecorded: with --video one recorder already runs on the device, so the steps start
// no second one and do not fail; the pair stays balanced.
func TestRecordingStepsWhileTheWholeTestIsRecorded(t *testing.T) {
	rec := &fakeRecorder{}
	e := recordingExecutor(rec, true)
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStartRecording}); err != nil {
		t.Fatal(err)
	}
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStopRecording}); err != nil {
		t.Fatal(err)
	}
	if len(rec.started) != 0 || rec.stopped != 0 {
		t.Errorf("recorder used (started %d, stopped %d), want untouched", len(rec.started), rec.stopped)
	}
	if err := runRec(e, parser.ActionStep{Verb: parser.VerbStopRecording}); err == nil {
		t.Error("a second stop must still fail")
	}
}

// TestFinishStepRecordingEndsARecordingTheTestLeftRunning: the end of the attempt stops it and keeps the file.
func TestFinishStepRecordingEndsARecordingTheTestLeftRunning(t *testing.T) {
	rec := &fakeRecorder{path: "left.mp4"}
	e := recordingExecutor(rec, false)
	_ = runRec(e, parser.ActionStep{Verb: parser.VerbStartRecording})
	e.finishStepRecording(context.Background())
	if rec.stopped != 1 || len(e.artifacts) != 1 {
		t.Errorf("stopped %d, artifacts %q; want 1 and the file", rec.stopped, e.artifacts)
	}
	e.finishStepRecording(context.Background()) // nothing left: no second stop
	if rec.stopped != 1 {
		t.Errorf("stopped %d after a second finish, want 1", rec.stopped)
	}
}

// TestRecordingStepsWithoutADeviceRunNothing: cloud mode skips them (the provider records the session).
func TestRecordingStepsWithoutADeviceRunNothing(t *testing.T) {
	e := NewExecutor(nil, nil, nil, time.Second, false)
	for _, v := range []parser.ActionVerb{parser.VerbStartRecording, parser.VerbStopRecording} {
		if err := runRec(e, parser.ActionStep{Verb: v}); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
}

// TestRecordingStepText: the step report names the step.
func TestRecordingStepText(t *testing.T) {
	for _, tc := range []struct {
		s    parser.ActionStep
		want string
	}{
		{parser.ActionStep{Verb: parser.VerbStartRecording}, "start recording"},
		{parser.ActionStep{Verb: parser.VerbStartRecording, Name: "a"}, `start recording "a"`},
		{parser.ActionStep{Verb: parser.VerbStopRecording}, "stop recording"},
	} {
		if got := stepRecordingText(tc.s); got != tc.want {
			t.Errorf("stepRecordingText = %q, want %q", got, tc.want)
		}
	}
}
