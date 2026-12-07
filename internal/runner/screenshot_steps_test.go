package runner

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// writeShot writes a 10x10 red PNG with the first n pixels of the first row turned blue (n of 100 pixels differ from a plain red one).
func writeShot(t *testing.T, path string, blue int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for i := 0; i < 100; i++ {
		c := color.RGBA{R: 255, A: 255}
		if i < blue {
			c = color.RGBA{B: 255, A: 255}
		}
		img.Set(i%10, i/10, c)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// parseShotStep parses one ProbeScript line with the strict parser and returns its step, so the test runs what a script would.
func parseShotStep(t *testing.T, line string) parser.Step {
	t.Helper()
	prog, err := parser.ParseFile("test \"t\"\n  " + line + "\n")
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("%q: %d steps", line, len(prog.Tests[0].Body))
	}
	return prog.Tests[0].Body[0]
}

func shotExecutor(t *testing.T, dir, shot string) (*Executor, *fakeAIClient) {
	t.Helper()
	client := &fakeAIClient{screenshotPath: shot, bounds: probelink.BoundsResult{X: 0, Y: 0, Width: 5, Height: 5}, viewW: 10, viewH: 10} // the 10x10 shot is at a ratio of 1
	e := NewExecutor(client, nil, nil, 5*time.Second, false)
	e.SetVisual(&visual.Comparator{
		ProjectDir:  dir,
		BaselineDir: filepath.Join(dir, "base"), ActualDir: filepath.Join(dir, "act"), DiffDir: filepath.Join(dir, "diff"),
		Threshold: 0.5,
	})
	return e, client
}

// `compare screenshot "n" within 95 percent`: 4 of 100 pixels differ, so 96 percent match. It passes at 95 and fails at 97, and the
// default threshold of probe.yaml (0.5 percent) would have failed it.
func TestCompareScreenshotWithinPercent(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	writeShot(t, shot, 0)
	e, _ := shotExecutor(t, dir, shot)
	ctx := context.Background()
	if err := e.runStep(ctx, parseShotStep(t, `compare screenshot "home" within 95 percent`)); err != nil { // first run: the baseline
		t.Fatal(err)
	}
	writeShot(t, shot, 4)

	if err := e.runStep(ctx, parseShotStep(t, `compare screenshot "home" within 95 percent`)); err != nil {
		t.Errorf("96 percent match failed within 95 percent: %v", err)
	}
	err := e.runStep(ctx, parseShotStep(t, `compare screenshot "home" within 97 percent`))
	if err == nil || !strings.Contains(err.Error(), "matches 96.00%") || !strings.Contains(err.Error(), "at least 97%") {
		t.Errorf("96 percent match within 97 percent: err = %v", err)
	}
	err = e.runStep(ctx, parseShotStep(t, `compare screenshot "home"`))
	if err == nil || !strings.Contains(err.Error(), "visual regression") || !strings.Contains(err.Error(), "threshold 0.50%") {
		t.Errorf("without within the probe.yaml threshold applies: err = %v", err)
	}
}

// `against "path"`: the first run writes the reference image to that path (and its folders), a second run compares with it, and the name of the
// step does not pick the file.
func TestCompareScreenshotAgainstAnExplicitBaseline(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	writeShot(t, shot, 0)
	e, _ := shotExecutor(t, dir, shot)
	ctx := context.Background()
	step := parseShotStep(t, `compare screenshot "home" against "refs/ios/home.png"`)
	if err := e.runStep(ctx, step); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "refs", "ios", "home.png")); err != nil {
		t.Fatalf("the reference image was not written to the explicit path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "base", "home.png")); err == nil {
		t.Error("the named baseline was written although a path was given")
	}
	if err := e.runStep(ctx, step); err != nil {
		t.Fatalf("same picture: %v", err)
	}
	writeShot(t, shot, 20)
	if err := e.runStep(ctx, step); err == nil || !strings.Contains(err.Error(), "visual regression") {
		t.Fatalf("a different picture passed against the explicit baseline: %v", err)
	}
	// a path without an extension is a .png (Maestro's path: home)
	if err := e.runStep(ctx, parseShotStep(t, `compare screenshot "x" against "refs/noext"`)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "refs", "noext.png")); err != nil {
		t.Errorf("a path without an extension did not get .png: %v", err)
	}
}

func TestCompareScreenshotRefusesABaselinePathOutsideTheProject(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	writeShot(t, shot, 0)
	e, _ := shotExecutor(t, dir, shot)
	for _, p := range []string{"../escape.png", "a/../../escape.png", "/tmp/abs.png", `\\share\x.png`, "notes.txt", ".", ".."} {
		step := parser.ActionStep{Verb: parser.VerbCompareShot, Name: "x", BaselinePath: p}
		if err := e.runStep(context.Background(), step); err == nil || !strings.Contains(err.Error(), "baseline path") {
			t.Errorf("baseline path %q: err = %v", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.png")); err == nil {
		t.Fatal("a baseline was written outside the project folder")
	}
}

// A baseline path made of text read from a page is refused like the other sinks.
func TestCompareScreenshotBaselinePathRefusesTaintedText(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	writeShot(t, shot, 0)
	e, _ := shotExecutor(t, dir, shot)
	e.setVar("fromPage", "evil", true)
	err := e.runStep(context.Background(), parser.ActionStep{Verb: parser.VerbCompareShot, Name: "x", BaselinePath: "<fromPage>.png"})
	if err == nil || !strings.Contains(err.Error(), "fromPage") {
		t.Fatalf("err = %v", err)
	}
}

// Without a comparator, a step that asks for `within` or `against` fails instead of passing by comparing nothing.
func TestCompareScreenshotWithoutComparatorFailsLoudlyForWithinAndAgainst(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	writeShot(t, shot, 0)
	e := NewExecutor(&fakeAIClient{screenshotPath: shot}, nil, nil, 5*time.Second, false)
	for _, line := range []string{`compare screenshot "a" within 90 percent`, `compare screenshot "a" against "a.png"`} {
		if err := e.runStep(context.Background(), parseShotStep(t, line)); err == nil || !strings.Contains(err.Error(), "not set up") {
			t.Errorf("%q: err = %v", line, err)
		}
	}
}

// `take screenshot "n" of "Card"` saves the picture cropped to the widget's bounds (5x5 of the 10x10 shot) next to the full one.
func TestTakeScreenshotOfCropsToTheWidget(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	writeShot(t, shot, 0)
	e, client := shotExecutor(t, dir, shot)
	if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "card" of "Card"`)); err != nil {
		t.Fatal(err)
	}
	if len(client.boundsCalls) != 1 || client.boundsCalls[0].Text != "Card" {
		t.Fatalf("bounds calls = %+v", client.boundsCalls)
	}
	cropped := filepath.Join(dir, "shot_cropped.png")
	f, err := os.Open(cropped)
	if err != nil {
		t.Fatalf("no cropped file: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 5 || b.Dy() != 5 {
		t.Errorf("cropped size = %v, want 5x5", b)
	}
	got := e.Artifacts()
	if len(got) != 2 || got[0] != shot || got[1] != cropped {
		t.Errorf("artifacts = %v, want the full and the cropped picture", got)
	}

	// a widget that cannot be found fails the step
	client.boundsErr = context.DeadlineExceeded
	if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "card" of "Card"`)); err == nil || !strings.Contains(err.Error(), "take screenshot") {
		t.Errorf("bounds error: err = %v", err)
	}
}

// A plain `take screenshot` is unchanged: one artifact, no bounds call.
func TestTakeScreenshotPlainIsUnchanged(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	writeShot(t, shot, 0)
	e, client := shotExecutor(t, dir, shot)
	if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "all"`)); err != nil {
		t.Fatal(err)
	}
	if len(client.boundsCalls) != 0 || len(e.Artifacts()) != 1 {
		t.Errorf("bounds calls %d, artifacts %v", len(client.boundsCalls), e.Artifacts())
	}
}
