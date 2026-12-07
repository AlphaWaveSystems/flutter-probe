// Package visual provides visual regression testing via pixel-level screenshot comparison.
package visual

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DiffResult holds the result of comparing two screenshots.
type DiffResult struct {
	BaselinePath  string
	ActualPath    string
	DiffPath      string // the diff image; empty when no pixel differed, because then no file was written
	DiffPercent   float64 // 0.0 – 100.0
	DiffPixels    int
	TotalPixels   int
	BaselineSize  image.Point // width and height of the baseline, zero when the baseline was only just recorded
	ActualSize    image.Point // width and height of the capture compared with it
	Passed        bool
	Threshold     float64
	// Created is true when there was no baseline and this screenshot was saved as the baseline: nothing was compared, and the
	// result is Passed only because there was nothing to differ from (FP-280).
	Created bool
}

// Comparator compares screenshots against stored baselines.
type Comparator struct {
	BaselineDir string  // directory holding baseline PNGs
	ActualDir   string  // directory for actual run PNGs
	DiffDir     string  // directory for diff images
	Threshold   float64 // max allowed diff % (e.g. 0.5 = 0.5%)
	PixelDelta  int     // per-pixel color distance threshold (0–255); 0 uses default of 8
	ProjectDir  string  // the folder an explicit baseline path is relative to (FP-263); empty means the working directory
	// RequireBaseline makes a missing baseline an error instead of saving the screenshot as the baseline (FP-280): a CI run
	// then fails on a baseline nobody committed, like Maestro's assertScreenshot. visual.require_baseline in probe.yaml, --visual-require-baseline.
	RequireBaseline bool
}

// Options are the per-step settings of one comparison (FP-263). The zero value is the plain `compare screenshot "name"`.
type Options struct {
	// BaselinePath is the reference image of `against "path.png"`, relative to the project folder. Empty means the baseline named by the step in BaselineDir.
	BaselinePath string
	// MatchPercent is `within N percent`: the share of pixels that must be unchanged, above 0 up to 100. Zero keeps the Threshold of the Comparator.
	MatchPercent float64
	// Source is how the capture was taken: SourceDevice (the device's whole screen) or SourceApp (the Flutter surface; the empty value means the same).
	// A baseline recorded by this comparison keeps it (FP-278, see BaselineSource).
	Source string
}

// The two kinds of capture a baseline can be recorded from (FP-278).
const (
	// SourceApp is the picture the agent takes of the Flutter surface. Every baseline recorded before FP-278 is one, and so is a baseline without a
	// metadata file.
	SourceApp = "app"
	// SourceDevice is the device's whole screen (simctl io / adb screencap): status bar, keyboard, system dialogs and all.
	SourceDevice = "device"
)

// baselineMeta is the small file beside a baseline that says how the baseline was captured. Only a device baseline has one: no file means SourceApp.
type baselineMeta struct {
	Source string `json:"source"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// metaPath is the metadata file of the baseline at baselinePath.
func metaPath(baselinePath string) string { return baselinePath + ".meta.json" }

// BaselinePath is the file the baseline of a step is (or will be) stored in.
func (c *Comparator) BaselinePath(name string, opts Options) (string, error) {
	if opts.BaselinePath != "" {
		return c.ResolveBaseline(opts.BaselinePath)
	}
	return filepath.Join(c.BaselineDir, name+".png"), nil
}

// BaselineSource says how the baseline of a step was captured, and whether there is one. A baseline with no metadata file (every one recorded before
// FP-278) is SourceApp, so it keeps being compared with the Flutter surface and never silently mismatches a device capture. A metadata file that
// cannot be read or names something else is also SourceApp: a damaged file must not turn into a device capture of a surface baseline.
func (c *Comparator) BaselineSource(name string, opts Options) (source string, exists bool, err error) {
	p, err := c.BaselinePath(name, opts)
	if err != nil {
		return "", false, err
	}
	if _, serr := os.Stat(p); serr != nil {
		if os.IsNotExist(serr) {
			return "", false, nil
		}
		return "", false, serr
	}
	raw, rerr := os.ReadFile(metaPath(p))
	if rerr != nil {
		return SourceApp, true, nil
	}
	var m baselineMeta
	if json.Unmarshal(raw, &m) != nil || m.Source != SourceDevice {
		return SourceApp, true, nil
	}
	return SourceDevice, true, nil
}

// writeMeta records how a baseline was captured. Nothing is written for SourceApp, and a stale file of an earlier baseline at the same path is removed.
func writeMeta(baselinePath, source string, size image.Point) error {
	mp := metaPath(baselinePath)
	if source != SourceDevice {
		if err := os.Remove(mp); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(baselineMeta{Source: SourceDevice, Width: size.X, Height: size.Y})
	if err != nil {
		return err
	}
	return os.WriteFile(mp, append(raw, '\n'), 0o644)
}

// MaxDiff is the share of pixels (0-100) allowed to differ for these options: 100 minus MatchPercent, or the Comparator's Threshold when MatchPercent is 0.
func (c *Comparator) MaxDiff(o Options) float64 {
	if o.MatchPercent > 0 {
		return 100 - o.MatchPercent
	}
	return c.Threshold
}

// ResolveBaseline turns the path of `against "path"` into a file path inside the project folder. A path that is absolute, or climbs out of the
// folder with "..", is refused: the first run writes a baseline there. A path without an extension gets ".png" (Maestro's path: "home" is home.png).
func (c *Comparator) ResolveBaseline(p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("visual: the baseline path is empty")
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.VolumeName(p) != "" {
		return "", fmt.Errorf("visual: the baseline path %q is absolute; use a path relative to the project folder", p)
	}
	clean := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(p, `\`, "/")))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean == "." {
		return "", fmt.Errorf("visual: the baseline path %q leaves the project folder", p)
	}
	if filepath.Ext(clean) == "" {
		clean += ".png"
	}
	if strings.ToLower(filepath.Ext(clean)) != ".png" {
		return "", fmt.Errorf("visual: the baseline path %q must be a .png file", p)
	}
	base := c.ProjectDir
	if base == "" {
		base = "."
	}
	return filepath.Join(base, clean), nil
}

// NewComparator creates a Comparator with sensible defaults.
func NewComparator(projectDir string) *Comparator {
	return &Comparator{
		ProjectDir:  projectDir,
		BaselineDir: filepath.Join(projectDir, "visual-baselines"),
		ActualDir:   filepath.Join(projectDir, "reports", "visual-actual"),
		DiffDir:     filepath.Join(projectDir, "reports", "visual-diff"),
		Threshold:   0.5,
	}
}

// NewComparatorWithConfig creates a Comparator using the provided visual settings.
func NewComparatorWithConfig(projectDir string, threshold float64, pixelDelta int) *Comparator {
	c := NewComparator(projectDir)
	if threshold > 0 {
		c.Threshold = threshold
	}
	if pixelDelta > 0 {
		c.PixelDelta = pixelDelta
	}
	return c
}

// Compare compares [actualPath] against the baseline named [name].
// If no baseline exists, it is created (first-run acceptance).
func (c *Comparator) Compare(name string, actualPath string) (*DiffResult, error) {
	return c.CompareWith(name, actualPath, Options{})
}

// CompareWith is Compare with the per-step settings of FP-263: an explicit baseline file and a match percentage.
func (c *Comparator) CompareWith(name string, actualPath string, opts Options) (*DiffResult, error) {
	if err := os.MkdirAll(c.BaselineDir, 0755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.DiffDir, 0755); err != nil {
		return nil, err
	}

	maxDiff := c.MaxDiff(opts)
	baselinePath := filepath.Join(c.BaselineDir, name+".png")
	if opts.BaselinePath != "" {
		explicit, err := c.ResolveBaseline(opts.BaselinePath)
		if err != nil {
			return nil, err
		}
		baselinePath = explicit
		if err := os.MkdirAll(filepath.Dir(baselinePath), 0755); err != nil {
			return nil, err
		}
	}
	diffPath := filepath.Join(c.DiffDir, name+"_diff_"+timestamp()+".png")

	// First run: save as baseline
	if _, err := os.Stat(baselinePath); os.IsNotExist(err) {
		if c.RequireBaseline {
			return nil, fmt.Errorf("visual: no baseline image at %s, and visual.require_baseline (--visual-require-baseline) is set, so the screenshot is not saved as one; "+
				"record the baseline with a run without the setting and commit it, or copy a reference image there", baselinePath)
		}
		if err := copyFile(actualPath, baselinePath); err != nil {
			return nil, fmt.Errorf("visual: save baseline: %w", err)
		}
		var size image.Point
		if img, lerr := loadPNG(baselinePath); lerr == nil {
			size = img.Bounds().Size()
		}
		if err := writeMeta(baselinePath, opts.Source, size); err != nil {
			return nil, fmt.Errorf("visual: save baseline metadata: %w", err)
		}
		return &DiffResult{
			BaselinePath: baselinePath,
			ActualPath:   actualPath,
			DiffPercent:  0,
			Passed:       true,
			Threshold:    maxDiff,
			Created:      true,
		}, nil
	}

	// Load both images
	baseline, err := loadPNG(baselinePath)
	if err != nil {
		return nil, fmt.Errorf("visual: load baseline: %w", err)
	}
	actual, err := loadPNG(actualPath)
	if err != nil {
		return nil, fmt.Errorf("visual: load actual: %w", err)
	}

	// Compare pixel by pixel
	delta := c.PixelDelta
	if delta <= 0 {
		delta = 8
	}
	diffImg, diffPixels, totalPixels := pixelDiff(baseline, actual, delta)
	diffPct := 0.0
	if totalPixels > 0 {
		diffPct = float64(diffPixels) / float64(totalPixels) * 100.0
	}

	// Write the diff image. DiffPath names it only when it was written: with no differing pixel there is no file.
	if diffPixels > 0 {
		if err := savePNG(diffImg, diffPath); err != nil {
			return nil, fmt.Errorf("visual: save diff: %w", err)
		}
	} else {
		diffPath = ""
	}

	result := &DiffResult{
		BaselinePath: baselinePath,
		ActualPath:   actualPath,
		DiffPath:     diffPath,
		DiffPercent:  diffPct,
		DiffPixels:   diffPixels,
		TotalPixels:  totalPixels,
		BaselineSize: baseline.Bounds().Size(),
		ActualSize:   actual.Bounds().Size(),
		Passed:       diffPct <= maxDiff,
		Threshold:    maxDiff,
	}
	return result, nil
}

// CropToBounds loads the PNG at path, crops it to bounds, saves the result
// to a sibling file (name_cropped.png), and returns that new path. Used by
// `compare screenshot "x" of "Widget"` to scope a visual-regression
// comparison to a single widget instead of the full screen — both the
// first-run baseline and every subsequent actual image get cropped the
// same way, so the stored baseline is itself just the widget's region, not
// a full screenshot.
//
// bounds is clamped to the image's actual dimensions rather than erroring
// outright, since RenderBox geometry captured mid-animation or right after
// a layout change can be very slightly stale by the time the screenshot
// lands — the same tolerance redaction already applies (see
// captureRedactedScreenshot in internal/runner/executor.go).
func CropToBounds(path string, bounds image.Rectangle) (string, error) {
	img, err := loadPNG(path)
	if err != nil {
		return "", fmt.Errorf("crop: load %s: %w", path, err)
	}
	return cropImage(path, img, bounds)
}

// cropImage crops an image that is already loaded (from path) to bounds, clamped to the image, and writes <path>_cropped.png.
func cropImage(path string, img image.Image, bounds image.Rectangle) (string, error) {
	crop := bounds.Intersect(img.Bounds())
	if crop.Empty() {
		return "", fmt.Errorf("crop: requested region %v does not overlap the screenshot's bounds %v", bounds, img.Bounds())
	}
	cropped := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	draw.Draw(cropped, cropped.Bounds(), img, crop.Min, draw.Src)

	croppedPath := strings.TrimSuffix(path, ".png") + "_cropped.png"
	if err := savePNG(cropped, croppedPath); err != nil {
		return "", fmt.Errorf("crop: save %s: %w", croppedPath, err)
	}
	return croppedPath, nil
}

// SizeNote is a sentence for a failed comparison whose two pictures differ in size (a baseline taken another way, or on another device), "" when
// the sizes agree or are not known. Without it the failure reads as a plain pixel difference.
func (r *DiffResult) SizeNote() string {
	if r.BaselineSize == (image.Point{}) || r.ActualSize == (image.Point{}) || r.BaselineSize == r.ActualSize {
		return ""
	}
	return fmt.Sprintf("the baseline is %dx%d pixels and this capture is %dx%d: the pictures differ in size, so it was probably recorded another way or on another device",
		r.BaselineSize.X, r.BaselineSize.Y, r.ActualSize.X, r.ActualSize.Y)
}

// UpdateBaseline replaces the baseline with the current actual image.
func (c *Comparator) UpdateBaseline(name, actualPath string) error {
	baselinePath := filepath.Join(c.BaselineDir, name+".png")
	if err := copyFile(actualPath, baselinePath); err != nil {
		return err
	}
	// The new picture is not known to come from the device, so an earlier metadata file must not claim it does.
	return writeMeta(baselinePath, SourceApp, image.Point{})
}

// ---- Image diff ----

// pixelDiff produces a diff image and returns the number of differing pixels.
// pixelDelta controls the per-pixel color distance threshold (0–255).
func pixelDiff(a, b image.Image, pixelDelta int) (image.Image, int, int) {
	bounds := a.Bounds()
	bBounds := b.Bounds()

	// Use the larger bounds
	w := bounds.Max.X
	h := bounds.Max.Y
	if bBounds.Max.X > w {
		w = bBounds.Max.X
	}
	if bBounds.Max.Y > h {
		h = bBounds.Max.Y
	}

	diff := image.NewRGBA(image.Rect(0, 0, w, h))
	diffPixels := 0
	total := w * h

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			aR, aG, aB, aA := pixelAt(a, x, y)
			bR, bG, bB, bA := pixelAt(b, x, y)

			dr := absDiff(aR, bR)
			dg := absDiff(aG, bG)
			db := absDiff(aB, bB)
			da := absDiff(aA, bA)

			maxDelta := math.Max(math.Max(float64(dr), float64(dg)), math.Max(float64(db), float64(da)))
			if maxDelta > float64(pixelDelta) {
				diffPixels++
				// Highlight diff in red with original brightness
				brightness := uint8((float64(aR)*0.3 + float64(aG)*0.6 + float64(aB)*0.1) / 2)
				diff.SetRGBA(x, y, color.RGBA{R: 255, G: brightness, B: brightness, A: 255})
			} else {
				// Blend original image (grayed out) in non-diff areas
				gray := uint8((float64(aR)*0.3 + float64(aG)*0.6 + float64(aB)*0.1) * 0.5)
				diff.SetRGBA(x, y, color.RGBA{R: gray, G: gray, B: gray, A: 255})
			}
		}
	}
	return diff, diffPixels, total
}

func pixelAt(img image.Image, x, y int) (uint8, uint8, uint8, uint8) {
	if x >= img.Bounds().Max.X || y >= img.Bounds().Max.Y {
		return 0, 0, 0, 0
	}
	r, g, b, a := img.At(x, y).RGBA()
	return uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)
}

func absDiff(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

// ---- File I/O ----

func loadPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

func savePNG(img image.Image, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

func timestamp() string {
	return time.Now().Format("20060102_150405")
}
