package report_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-278: the HTML report says next to a frame whether it is the device's whole screen or the app surface only, and what the surface leaves out.

func renderFrames(t *testing.T, res runner.TestResult) string {
	t.Helper()
	var buf bytes.Buffer
	h := &report.HTMLReport{ProjectName: "P", Now: func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) }}
	if err := h.Render(&buf, []runner.TestResult{res}, nil); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestFrameLine(t *testing.T) {
	d := report.FrameLine(runner.Frame{Path: "/abs/reports/screenshots/failure_x_1.png", Source: runner.ShotSourceDevice})
	if !strings.HasPrefix(d, "failure_x_1.png: the device's whole screen") || strings.Contains(d, "/abs") {
		t.Errorf("device line = %q", d)
	}
	a := report.FrameLine(runner.Frame{Path: "kb_2.png", Source: runner.ShotSourceApp, Note: "the on-screen keyboard (about 300 logical pixels high) is up and is not in this picture"})
	if !strings.Contains(a, "kb_2.png: the app surface only: the on-screen keyboard") {
		t.Errorf("surface line with a note = %q", a)
	}
	plain := report.FrameLine(runner.Frame{Path: "kb_3.png", Source: runner.ShotSourceApp})
	if !strings.Contains(plain, "the app surface only") || !strings.Contains(plain, "not in it") {
		t.Errorf("surface line = %q", plain)
	}
	if empty := report.FrameLine(runner.Frame{}); strings.Contains(empty, "device's whole") {
		t.Errorf("a frame with no source is not a device frame: %q", empty)
	}
}

func TestHTMLReportShowsWhereEachFrameCameFrom(t *testing.T) {
	res := runner.TestResult{
		TestName: "login", Passed: false, Error: errors.New("boom"),
		Artifacts: []string{"shots/a.png", "shots/b.png"},
		Frames: []runner.Frame{
			{Path: "shots/a.png", Source: runner.ShotSourceDevice},
			{Path: "shots/b.png", Source: runner.ShotSourceApp, Note: "the on-screen keyboard is up </script><b>x</b>"},
		},
	}
	out := renderFrames(t, res)
	for _, want := range []string{"frame_notes", "a.png: the device's whole screen", "b.png: the app surface only: the on-screen keyboard is up", "frame-note"} {
		if !strings.Contains(out, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// a note is data: it cannot close the script block or add markup
	if strings.Contains(out, "</script><b>x</b>") {
		t.Error("a frame note reached the page unescaped")
	}
}

func TestHTMLReportWithoutFramesHasNoFrameNotes(t *testing.T) {
	out := renderFrames(t, runner.TestResult{TestName: "t", Passed: false, Error: errors.New("x"), Artifacts: []string{"shots/a.png"}})
	if strings.Contains(out, `"frame_notes"`) {
		t.Error("a run with no frame information (an older run, a cloud run) must not claim a source")
	}
}
