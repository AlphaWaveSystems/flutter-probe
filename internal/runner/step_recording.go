package runner

import (
	"context"
	"fmt"
	"sync"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// stepRecording is the state of the `start recording` and `stop recording` steps of one test attempt. It records the
// device screen between the two steps into the run's video folder, with the recorder the whole-test --video flag uses.
type stepRecording struct {
	mu      sync.Mutex
	rec     videoRecorder // the running recording; nil when none runs
	skipped bool          // `start recording` ran while the whole test is recorded, so the step did nothing and its stop must not fail
}

// startRecording is `start recording ["name"]`.
func (e *Executor) startRecording(ctx context.Context, name string) error {
	if e.deviceCtx == nil || e.newStepRecorder == nil {
		fmt.Println("    \033[33m⚠\033[0m  Skipping start recording (cloud mode: the provider records the session)")
		return nil
	}
	e.stepRec.mu.Lock()
	defer e.stepRec.mu.Unlock()
	if e.stepRec.rec != nil || e.stepRec.skipped {
		return fmt.Errorf("start recording: a recording is already running; add `stop recording` before starting another")
	}
	if e.wholeTestVideo {
		// One screen recorder runs per device (Android's screenrecord writes one fixed file), and the whole test is
		// already on video, so this step records nothing new. It is not an error: the span is in that video.
		e.stepRec.skipped = true
		fmt.Println("    \033[33m⚠\033[0m  start recording: the whole test is already recorded (--video), so no separate file is made")
		return nil
	}
	if name == "" {
		name = e.stepTest
	}
	if name == "" {
		name = "recording"
	}
	rec := e.newStepRecorder()
	if err := rec.Start(ctx, name); err != nil {
		return fmt.Errorf("start recording: %w", err)
	}
	e.stepRec.rec = rec
	return nil
}

// stopRecording is `stop recording`.
func (e *Executor) stopRecording(ctx context.Context) error {
	if e.deviceCtx == nil || e.newStepRecorder == nil {
		fmt.Println("    \033[33m⚠\033[0m  Skipping stop recording (cloud mode)")
		return nil
	}
	e.stepRec.mu.Lock()
	defer e.stepRec.mu.Unlock()
	if e.stepRec.skipped {
		e.stepRec.skipped = false
		return nil
	}
	if e.stepRec.rec == nil {
		return fmt.Errorf("stop recording: no recording is running; add `start recording` before it")
	}
	rec := e.stepRec.rec
	e.stepRec.rec = nil
	path, err := rec.Stop(ctx)
	if err != nil {
		return fmt.Errorf("stop recording: %w", err)
	}
	reportVideo(path, nil, e.AddArtifact)
	return nil
}

// finishStepRecording stops a recording the test left running, at the end of the attempt, so the device recorder does not
// outlive the test. The file is kept as an artifact, as one stopped by the step is.
func (e *Executor) finishStepRecording(ctx context.Context) {
	e.stepRec.mu.Lock()
	defer e.stepRec.mu.Unlock()
	e.stepRec.skipped = false
	if e.stepRec.rec == nil {
		return
	}
	rec := e.stepRec.rec
	e.stepRec.rec = nil
	path, err := rec.Stop(ctx)
	reportVideo(path, err, e.AddArtifact)
}

// SetStepRecorder gives the executor the recorder factory of `start recording`, and says whether the whole test is
// already recorded. nil leaves the steps without a recorder, which skips them (cloud mode).
func (e *Executor) SetStepRecorder(newRecorder func() videoRecorder, wholeTest bool) {
	e.newStepRecorder = newRecorder
	e.wholeTestVideo = wholeTest
}

// stepRecordingText is the report line of a recording step.
func stepRecordingText(s parser.ActionStep) string {
	if s.Verb == parser.VerbStopRecording {
		return "stop recording"
	}
	if s.Name != "" {
		return fmt.Sprintf("start recording %q", s.Name)
	}
	return "start recording"
}
