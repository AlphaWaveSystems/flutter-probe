package runner

import (
	"path/filepath"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// #1149: a redacted copy of a picture goes to the folder of the run's pictures, which is --test-output-dir's screenshots folder when the flag is
// given. Only a test sets redactedScreenshotDir; it is empty in a run.
func TestRedactedScreenshotFollowsTheRunsPictureFolder(t *testing.T) {
	old := redactedScreenshotDir
	redactedScreenshotDir = ""
	t.Cleanup(func() { redactedScreenshotDir = old; probelink.SetScreenshotDir("") })
	dir := filepath.Join(t.TempDir(), "out", "screenshots")
	probelink.SetScreenshotDir(dir)
	path, err := writeRedactedScreenshot("home", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(filepath.Dir(dir))
	got, _ := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(path)))
	if got != want || filepath.Base(filepath.Dir(path)) != "screenshots" {
		t.Errorf("redacted copy saved at %s, want it under %s", path, dir)
	}
}
