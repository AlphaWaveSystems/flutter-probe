package visual_test

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// FP-280: a missing baseline is created by the first run and the result says so (Created); with RequireBaseline it is an error and
// no file is written, like Maestro's assertScreenshot.
func TestCompareMissingBaseline(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}

	t.Run("default: created and reported as created", func(t *testing.T) {
		c, dir := newDiffComparator(t, 0.5)
		actual := filepath.Join(dir, "actual.png")
		createTestPNG(t, actual, 10, 10, red)
		res, err := c.Compare("home", actual)
		if err != nil {
			t.Fatal(err)
		}
		if !res.Passed || !res.Created {
			t.Errorf("Passed = %v, Created = %v; want both true", res.Passed, res.Created)
		}
		if _, err := os.Stat(res.BaselinePath); err != nil {
			t.Errorf("the baseline was not written: %v", err)
		}
	})

	t.Run("an existing baseline is not reported as created", func(t *testing.T) {
		c, dir := newDiffComparator(t, 0.5)
		actual := filepath.Join(dir, "actual.png")
		createTestPNG(t, actual, 10, 10, red)
		if _, err := c.Compare("home", actual); err != nil {
			t.Fatal(err)
		}
		res, err := c.Compare("home", actual)
		if err != nil {
			t.Fatal(err)
		}
		if res.Created {
			t.Error("the second run compared against a baseline and must not say Created")
		}
	})

	tests := []struct {
		name string
		opts visual.Options
		file func(dir string) string // the baseline file the step names
	}{
		{"named baseline", visual.Options{}, func(dir string) string { return filepath.Join(dir, "baselines", "home.png") }},
		{"explicit against path", visual.Options{BaselinePath: "refs/home.png"}, func(dir string) string { return filepath.Join(dir, "refs", "home.png") }},
	}
	for _, tc := range tests {
		t.Run("RequireBaseline fails and writes nothing: "+tc.name, func(t *testing.T) {
			c, dir := newDiffComparator(t, 0.5)
			c.ProjectDir = dir
			c.RequireBaseline = true
			actual := filepath.Join(dir, "actual.png")
			createTestPNG(t, actual, 10, 10, red)
			res, err := c.CompareWith("home", actual, tc.opts)
			if err == nil {
				t.Fatalf("a missing baseline passed: %+v", res)
			}
			if !strings.Contains(err.Error(), "no baseline") || !strings.Contains(err.Error(), "require_baseline") {
				t.Errorf("the error does not name the cause and the setting: %v", err)
			}
			if _, statErr := os.Stat(tc.file(dir)); statErr == nil {
				t.Error("the baseline was written although it is required")
			}
		})
	}

	t.Run("RequireBaseline still compares an existing baseline", func(t *testing.T) {
		c, dir := newDiffComparator(t, 0.5)
		actual := filepath.Join(dir, "actual.png")
		other := filepath.Join(dir, "other.png")
		createTestPNG(t, actual, 10, 10, red)
		createTestPNG(t, other, 10, 10, blue)
		if _, err := c.Compare("home", actual); err != nil { // creates it, before the setting
			t.Fatal(err)
		}
		c.RequireBaseline = true
		same, err := c.Compare("home", actual)
		if err != nil || !same.Passed || same.Created {
			t.Fatalf("same image: %+v, %v", same, err)
		}
		diff, err := c.Compare("home", other)
		if err != nil {
			t.Fatal(err)
		}
		if diff.Passed {
			t.Error("a different image passed")
		}
	})

	t.Run("RequireBaseline: a baseline that is a directory is not 'missing'", func(t *testing.T) {
		c, dir := newDiffComparator(t, 0.5)
		c.RequireBaseline = true
		if err := os.MkdirAll(filepath.Join(dir, "baselines", "home.png"), 0o755); err != nil {
			t.Fatal(err)
		}
		actual := filepath.Join(dir, "actual.png")
		createTestPNG(t, actual, 10, 10, red)
		_, err := c.Compare("home", actual)
		if err == nil || strings.Contains(err.Error(), "no baseline") {
			t.Errorf("a directory in place of the baseline must be a load error, got %v", err)
		}
	})
}
