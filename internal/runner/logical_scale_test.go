package runner

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/ai"
	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-307 / FP-314: the agent measures a widget in logical pixels; its picture is physical. Both the crop of `of <widget>` and the redaction of ai.redact
// have to scale the box onto the picture.

var (
	paintBlue = color.RGBA{B: 255, A: 255}
	paintRed  = color.RGBA{R: 255, A: 255}
)

// scaledShot writes a picture of the view (viewW x viewH logical) at the given ratio, blue everywhere but a red rectangle where the widget is, and
// returns the path with the red rectangle in picture pixels. The rectangle is worked out here and not by the code under test: the widget's box rounded
// outward onto the picture's pixels.
func scaledShot(t *testing.T, viewW, viewH, ratio float64, box probelink.BoundsResult) (string, image.Rectangle) {
	t.Helper()
	w, h := int(math.Round(viewW*ratio)), int(math.Round(viewH*ratio))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, paintBlue)
		}
	}
	sx, sy := float64(w)/viewW, float64(h)/viewH
	red := image.Rect(
		int(math.Floor(box.X*sx+1e-6)), int(math.Floor(box.Y*sy+1e-6)),
		int(math.Ceil((box.X+box.Width)*sx-1e-6)), int(math.Ceil((box.Y+box.Height)*sy-1e-6)),
	).Intersect(img.Bounds())
	for y := red.Min.Y; y < red.Max.Y; y++ {
		for x := red.Min.X; x < red.Max.X; x++ {
			img.Set(x, y, paintRed)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, red
}

func readPNG(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func isColour(c color.Color, want color.RGBA) bool {
	r, g, b, a := c.RGBA()
	return uint8(r>>8) == want.R && uint8(g>>8) == want.G && uint8(b>>8) == want.B && uint8(a>>8) == want.A
}

// The ratios of real devices: 1 (mdpi), 2, 2.625 and 2.75 (Android), 3 (an iPhone Pro); and 1.5 for a capture taken at half the size of a ratio-3
// phone, and 2 for the layer fallback, which captures at 2 on a ratio-3 phone: the scale is the picture over the view, whatever made the picture.
var cropRatios = []struct {
	name  string
	ratio float64
}{
	{"ratio 1", 1}, {"ratio 2", 2}, {"ratio 2.625", 2.625}, {"ratio 2.75", 2.75}, {"ratio 3", 3},
	{"a capture at half size on a ratio-3 phone", 1.5}, {"the fixed-2.0 fallback on a ratio-3 phone", 2},
}

func TestTakeScreenshotOfCropsTheWidgetAtEveryPixelRatio(t *testing.T) {
	box := probelink.BoundsResult{X: 10.3, Y: 20.1, Width: 30.7, Height: 10.4}
	for _, c := range cropRatios {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			shot, red := scaledShot(t, 100, 200, c.ratio, box)
			e, client := shotExecutor(t, dir, shot)
			client.bounds = box
			client.viewW, client.viewH = 100, 200
			if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "card" of "Card"`)); err != nil {
				t.Fatal(err)
			}
			got := readPNG(t, strings.TrimSuffix(shot, ".png")+"_cropped.png")
			if b := got.Bounds(); b.Dx() != red.Dx() || b.Dy() != red.Dy() {
				t.Fatalf("cropped size = %v, want the widget's %dx%d", b, red.Dx(), red.Dy())
			}
			for y := 0; y < red.Dy(); y++ {
				for x := 0; x < red.Dx(); x++ {
					if !isColour(got.At(x, y), paintRed) {
						t.Fatalf("pixel (%d,%d) of the crop is not the widget's", x, y)
					}
				}
			}
		})
	}
}

func TestCompareScreenshotOfComparesTheWidgetsPixelsAtRatioThree(t *testing.T) {
	dir := t.TempDir()
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	e, client := shotExecutor(t, dir, shot)
	client.bounds = box
	client.viewW, client.viewH = 100, 200
	step := parseShotStep(t, `compare screenshot "card" of "Card"`)
	if err := e.runStep(context.Background(), step); err != nil { // the first run records the baseline: the widget's picture
		t.Fatal(err)
	}
	base := readPNG(t, filepath.Join(dir, "base", "card.png"))
	if b := base.Bounds(); b.Dx() != 90 || b.Dy() != 30 || !isColour(base.At(0, 0), paintRed) || !isColour(base.At(89, 29), paintRed) {
		t.Fatalf("the baseline is not the widget's 90x30 red region: %v", b)
	}
	if err := e.runStep(context.Background(), step); err != nil {
		t.Fatalf("the same widget against its baseline: %v", err)
	}
}

func TestCropOfAWidgetWithoutAScaleIsRefusedWithTheRemedy(t *testing.T) {
	dir := t.TempDir()
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	e, client := shotExecutor(t, dir, shot)
	client.bounds = box
	client.viewW, client.viewH = 0, 0 // a probe_agent before 0.26.0 says nothing about the view
	err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "card" of "Card"`))
	if err == nil || !strings.Contains(err.Error(), "probe_agent") || !strings.Contains(err.Error(), "update") {
		t.Fatalf("err = %v, want the cause and the remedy", err)
	}
	if _, serr := os.Stat(strings.TrimSuffix(shot, ".png") + "_cropped.png"); serr == nil {
		t.Error("a cropped file was written without a scale")
	}
	// a step without `of` is unchanged by an agent that says nothing
	if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "all"`)); err != nil {
		t.Errorf("a whole-screen screenshot needs no scale: %v", err)
	}
}

func TestCropOfAZeroSizeAndOfAWidgetOffTheScreen(t *testing.T) {
	for _, c := range []struct {
		name string
		box  probelink.BoundsResult
		want string
	}{
		{"zero size", probelink.BoundsResult{X: 10, Y: 20, Width: 0, Height: 10}, "no size"},
		{"negative size", probelink.BoundsResult{X: 10, Y: 20, Width: -4, Height: 10}, "no size"},
		{"wholly off the screen", probelink.BoundsResult{X: 500, Y: 900, Width: 30, Height: 10}, "does not overlap"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			shot, _ := scaledShot(t, 100, 200, 3, probelink.BoundsResult{X: 1, Y: 1, Width: 1, Height: 1})
			e, client := shotExecutor(t, dir, shot)
			client.bounds = c.box
			client.viewW, client.viewH = 100, 200
			err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "card" of "Card"`))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to say %q", err, c.want)
			}
		})
	}
}

func TestCropOfAWidgetPartlyOffTheScreenKeepsTheVisiblePart(t *testing.T) {
	dir := t.TempDir()
	box := probelink.BoundsResult{X: 80, Y: 190, Width: 40, Height: 30} // reaches 20 px right of and 20 px below the 100x200 view
	shot, red := scaledShot(t, 100, 200, 3, box)
	e, client := shotExecutor(t, dir, shot)
	client.bounds = box
	client.viewW, client.viewH = 100, 200
	if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "card" of "Card"`)); err != nil {
		t.Fatal(err)
	}
	got := readPNG(t, strings.TrimSuffix(shot, ".png")+"_cropped.png")
	if b := got.Bounds(); b.Dx() != red.Dx() || b.Dy() != red.Dy() || b.Dx() != 60 || b.Dy() != 30 {
		t.Errorf("cropped size = %v, want the visible 60x30", b)
	}
}

// `of <widget>` always crops the agent's surface picture, whatever --screenshot-source says: the device picture has a status bar and system insets, so a
// widget's bounds do not map onto it by a scale alone. The mapping is only right for the surface, and this keeps it so.
func TestAWidgetCropIsAlwaysFromTheSurfaceWhateverTheScreenshotSource(t *testing.T) {
	simulator := &DeviceContext{Platform: device.PlatformIOS}
	for _, mode := range []string{ShotSourceAuto, ShotSourceDevice, ShotSourceApp} {
		for _, use := range []shotUse{useEvidence, useCompare} {
			src, why := resolveShotSource(mode, shotWant{use: use, surfaceOnly: true}, simulator)
			if src != ShotSourceApp || why != "" {
				t.Errorf("source %q, use %v: %q (%q), want the surface", mode, use, src, why)
			}
		}
	}
	// and the same widget crop under each setting really is the surface's (no device capture is made)
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	for _, mode := range []string{ShotSourceAuto, ShotSourceDevice, ShotSourceApp} {
		t.Run(mode, func(t *testing.T) {
			old := ScreenshotSource()
			t.Cleanup(func() { _ = SetScreenshotSource(old) })
			if err := SetScreenshotSource(mode); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			shot, red := scaledShot(t, 100, 200, 3, box)
			e, client := shotExecutor(t, dir, shot)
			e.deviceCtx = simulator
			client.bounds = box
			client.viewW, client.viewH = 100, 200
			deviceScreenPNG = func(context.Context, *DeviceContext) ([]byte, error) {
				t.Error("the device's screen was captured for a widget crop")
				return nil, nil
			}
			t.Cleanup(func() { deviceScreenPNG = realDeviceScreenPNG })
			if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "card" of "Card"`)); err != nil {
				t.Fatal(err)
			}
			if b := readPNG(t, strings.TrimSuffix(shot, ".png")+"_cropped.png").Bounds(); b.Dx() != red.Dx() || b.Dy() != red.Dy() {
				t.Errorf("cropped size = %v, want %dx%d", b, red.Dx(), red.Dy())
			}
		})
	}
}

// ---- ai.redact (FP-314) ----

func redactExecutor(t *testing.T, shot string, box probelink.BoundsResult, viewW, viewH float64) (*Executor, *fakeAIClient, *fakeVisionProvider) {
	t.Helper()
	t.Chdir(t.TempDir())
	e := newTestExecutor()
	client := &fakeAIClient{screenshotPath: shot, bounds: box, viewW: viewW, viewH: viewH}
	e.client = client
	e.aiCfg.Redact = []config.RedactRule{{Selector: "#card_number"}}
	fp := &fakeVisionProvider{verdict: ai.VisionVerdict{True: true}}
	e.aiProvider = fp
	return e, client, fp
}

func TestRedactionBlacksOutTheWidgetAtEveryPixelRatio(t *testing.T) {
	box := probelink.BoundsResult{X: 10.3, Y: 20.1, Width: 30.7, Height: 10.4}
	for _, c := range cropRatios {
		t.Run(c.name, func(t *testing.T) {
			shot, region := scaledShot(t, 100, 200, c.ratio, box)
			e, _, fp := redactExecutor(t, shot, box, 100, 200)
			if err := e.runAssert(context.Background(), aiAssertStep("x")); err != nil {
				t.Fatal(err)
			}
			got, err := png.Decode(bytes.NewReader(fp.gotImage))
			if err != nil {
				t.Fatal(err)
			}
			black := color.RGBA{A: 255}
			for y := region.Min.Y; y < region.Max.Y; y++ {
				for x := region.Min.X; x < region.Max.X; x++ {
					if !isColour(got.At(x, y), black) {
						t.Fatalf("pixel (%d,%d) of the widget was sent un-redacted", x, y)
					}
				}
			}
			// nothing around it is blacked out: the box is not larger than the widget by more than the rounding
			for _, p := range []image.Point{{region.Min.X - 2, region.Min.Y}, {region.Max.X + 1, region.Max.Y - 1}, {region.Min.X, region.Max.Y + 1}, {0, 0}} {
				if p.X < 0 || p.Y < 0 || !p.In(got.Bounds()) {
					continue
				}
				if !isColour(got.At(p.X, p.Y), paintBlue) {
					t.Errorf("pixel %v outside the widget is not left alone", p)
				}
			}
		})
	}
}

// When the scale cannot be established nothing is redacted reliably, so nothing is sent: the step fails, the provider sees no picture, and no
// redacted file is written.
func TestRedactionFailsClosedWithoutAScale(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	e, client, fp := redactExecutor(t, shot, box, 0, 0) // an agent before 0.26.0
	err := e.runAssert(context.Background(), aiAssertStep("x"))
	if err == nil || !strings.Contains(err.Error(), "not sent") || !strings.Contains(err.Error(), "probe_agent") {
		t.Fatalf("err = %v, want it to say the picture was not sent, with the remedy", err)
	}
	if fp.gotImage != nil || fp.gotAssertion != "" {
		t.Error("the provider was asked although the scale was unknown")
	}
	if len(client.boundsCalls) == 0 {
		t.Error("the bounds were not even asked for")
	}
	if entries, _ := os.ReadDir(filepath.Join("reports", "screenshots")); len(entries) != 0 {
		t.Errorf("a redacted file was written: %v", entries)
	}
	// the other two AI steps fail closed the same way
	if err := e.runAssertNoDefects(context.Background(), parser.AssertNoDefectsStep{Line: 1}); err == nil {
		t.Error("`see no defects with ai` went ahead without a scale")
	}
	if err := e.runReadWithAI(context.Background(), readActionStep("the card number", "n")); err == nil {
		t.Error("`read ... with ai` went ahead without a scale")
	}
	if fp.gotImage != nil {
		t.Error("the provider was sent a picture")
	}
}

// A run without ai.redact rules is unchanged by an agent that says nothing about the view.
func TestWithoutRedactRulesTheAgentNeedsNoScale(t *testing.T) {
	shot, _ := scaledShot(t, 100, 200, 3, probelink.BoundsResult{X: 1, Y: 1, Width: 1, Height: 1})
	e, client, fp := redactExecutor(t, shot, probelink.BoundsResult{}, 0, 0)
	e.aiCfg.Redact = nil
	if err := e.runAssert(context.Background(), aiAssertStep("x")); err != nil {
		t.Fatal(err)
	}
	if len(client.boundsCalls) != 0 || fp.gotImage == nil {
		t.Errorf("bounds calls %d, picture sent %v", len(client.boundsCalls), fp.gotImage != nil)
	}
}

func TestRedactionOfAWidgetWithNoSizeHasNothingToHide(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 0, Height: 0}
	shot, _ := scaledShot(t, 100, 200, 3, probelink.BoundsResult{X: 1, Y: 1, Width: 1, Height: 1})
	e, _, fp := redactExecutor(t, shot, box, 100, 200)
	if err := e.runAssert(context.Background(), aiAssertStep("x")); err != nil {
		t.Fatalf("a widget with no size stopped the step: %v", err)
	}
	if fp.gotImage == nil {
		t.Error("the picture was not sent")
	}
}
