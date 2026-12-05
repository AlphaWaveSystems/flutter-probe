package runner

import (
	"bytes"
	"context"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// FP-280: `compare screenshot` against a baseline that does not exist passes and creates it, and says so loudly; with
// visual.require_baseline it fails and writes nothing.
func TestCompareScreenshotMissingBaseline(t *testing.T) {
	setup := func(t *testing.T, require bool) (*Executor, *bytes.Buffer, string) {
		dir := t.TempDir()
		shot := filepath.Join(dir, "shot.png")
		writeSolidPNG(t, shot, color.RGBA{R: 255, A: 255})
		e := NewExecutor(&fakeAIClient{screenshotPath: shot}, nil, nil, 5*time.Second, false)
		e.SetVisual(&visual.Comparator{
			ProjectDir: dir, BaselineDir: filepath.Join(dir, "base"), ActualDir: filepath.Join(dir, "act"),
			DiffDir: filepath.Join(dir, "diff"), Threshold: 0.5, RequireBaseline: require,
		})
		var warn bytes.Buffer
		e.warnOut = &warn
		return e, &warn, dir
	}

	tests := []struct {
		name string
		step parser.ActionStep
		file func(dir string) string
	}{
		{"named baseline", parser.ActionStep{Verb: parser.VerbCompareShot, Name: "home"}, func(d string) string { return filepath.Join(d, "base", "home.png") }},
		{"against a path", parser.ActionStep{Verb: parser.VerbCompareShot, Name: "home", BaselinePath: "refs/home.png"}, func(d string) string { return filepath.Join(d, "refs", "home.png") }},
		{"with within", parser.ActionStep{Verb: parser.VerbCompareShot, Name: "home", BaselinePath: "refs/home.png", MatchPercent: 99}, func(d string) string { return filepath.Join(d, "refs", "home.png") }},
	}
	for _, tc := range tests {
		t.Run("default creates it and warns: "+tc.name, func(t *testing.T) {
			e, warn, dir := setup(t, false)
			if err := e.runStep(context.Background(), tc.step); err != nil {
				t.Fatalf("the first run must pass: %v", err)
			}
			if _, err := os.Stat(tc.file(dir)); err != nil {
				t.Errorf("the baseline was not written: %v", err)
			}
			for _, want := range []string{"NOTHING WAS COMPARED", "no baseline image", "require_baseline", "--visual-require-baseline", tc.file(dir)} {
				if !strings.Contains(warn.String(), want) {
					t.Errorf("the warning lacks %q:\n%s", want, warn.String())
				}
			}
			// the second run compares: no warning
			warn.Reset()
			if err := e.runStep(context.Background(), tc.step); err != nil {
				t.Fatalf("second run: %v", err)
			}
			if warn.Len() != 0 {
				t.Errorf("a run that compared against an existing baseline warned:\n%s", warn.String())
			}
		})
		t.Run("required fails and writes nothing: "+tc.name, func(t *testing.T) {
			e, warn, dir := setup(t, true)
			err := e.runStep(context.Background(), tc.step)
			if err == nil || !strings.Contains(err.Error(), "no baseline image") || !strings.Contains(err.Error(), "home") {
				t.Fatalf("a missing baseline must fail and name the step, got %v", err)
			}
			if _, statErr := os.Stat(tc.file(dir)); statErr == nil {
				t.Error("the baseline was written although it is required")
			}
			if warn.Len() != 0 {
				t.Errorf("a failed step needs no extra warning:\n%s", warn.String())
			}
		})
	}
}
