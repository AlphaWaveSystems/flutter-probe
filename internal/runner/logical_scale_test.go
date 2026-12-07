package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	"github.com/alphawavesystems/flutter-probe/internal/visual"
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
	var err error
	out := captureStdout(t, func() { err = e.runAssert(context.Background(), aiAssertStep("x")) })
	if err != nil {
		t.Fatalf("a widget with no size stopped the step: %v", err)
	}
	if fp.gotImage == nil {
		t.Error("the picture was not sent")
	}
	// a match that exists is never skipped without a word: the line names the rule
	if !strings.Contains(out, "ai.redact selector") || !strings.Contains(out, "no size on the screen") || !strings.Contains(out, e.aiCfg.Redact[0].Selector) {
		t.Errorf("no warning that names the rule in %q", out)
	}
}

// ---- FP-314, review: the unredacted picture, several matches, no match ----

// reportPNGs lists the PNG files in the report folder of the run (the current directory of the test is the run's).
func reportPNGs(t *testing.T) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join("reports", "screenshots"))
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func notFoundError() error {
	return &probelink.RPCError{Code: probelink.CodeWidgetNotFound, Message: "Widget not found: text(\"x\")"}
}

// The unredacted capture is taken into a private folder outside the report folder, and nothing of it is left on any way out.
func TestTheUnredactedPictureNeverStaysAfterARedaction(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	exits := []struct {
		name  string
		setup func(c *fakeAIClient)
		fail  bool
	}{
		{"success", func(c *fakeAIClient) {}, false},
		{"the scale is not known", func(c *fakeAIClient) { c.viewW, c.viewH = 0, 0 }, true},
		{"an older agent and two matches", func(c *fakeAIClient) { c.seeErr = errors.New("rpc error -32002: Expected exactly 1 \"x\" but found 2") }, true},
		{"the selector cannot be resolved", func(c *fakeAIClient) { c.boundsErr = errors.New("connection lost") }, true},
		{"a picture of another shape than the screen", func(c *fakeAIClient) { c.viewW, c.viewH = 100, 230 }, true},
	}
	for _, x := range exits {
		t.Run(x.name, func(t *testing.T) {
			shot, _ := scaledShot(t, 100, 200, 3, box)
			e, client, fp := redactExecutor(t, shot, box, 100, 200)
			x.setup(client)
			err := e.runAssert(context.Background(), aiAssertStep("x"))
			if (err != nil) != x.fail {
				t.Fatalf("err = %v, want failure %v", err, x.fail)
			}
			if len(client.privateDirs) != 1 {
				t.Fatalf("private captures = %v, want one", client.privateDirs)
			}
			dir := client.privateDirs[0]
			if rel, _ := filepath.Rel(os.TempDir(), dir); strings.HasPrefix(rel, "..") {
				if resolved, _ := filepath.EvalSymlinks(os.TempDir()); resolved == "" || !strings.HasPrefix(dir, resolved) {
					t.Errorf("the private folder %q is not under the temp folder", dir)
				}
			}
			if _, serr := os.Stat(dir); serr == nil {
				t.Errorf("the private folder %q was left behind", dir)
			}
			for _, f := range client.privateFiles {
				if _, serr := os.Stat(f); serr == nil {
					t.Errorf("the unredacted picture %q was left behind", f)
				}
			}
			// in the report folder there is nothing but the redacted picture, and only after a success
			files := reportPNGs(t)
			if x.fail && len(files) != 0 {
				t.Errorf("a failed redaction wrote %v to the report folder", files)
			}
			if !x.fail {
				if len(files) != 1 || !strings.Contains(files[0], "redacted") {
					t.Fatalf("report folder = %v, want only the redacted picture", files)
				}
				raw, _ := os.ReadFile(shot)
				kept, _ := os.ReadFile(filepath.Join("reports", "screenshots", files[0]))
				if bytes.Equal(raw, kept) {
					t.Error("the file in the report folder is the unredacted picture")
				}
				if info, _ := os.Stat(filepath.Join("reports", "screenshots", files[0])); info.Mode().Perm() != 0o600 {
					t.Errorf("the redacted file's mode is %v, want 0600", info.Mode().Perm())
				}
			}
			if x.fail && fp.gotImage != nil {
				t.Error("the provider was sent a picture")
			}
		})
	}
}

// A client that cannot save privately cannot redact: nothing is written to the report folder instead.
func TestARedactionWithAClientThatCannotCaptureInPrivateIsRefused(t *testing.T) {
	t.Chdir(t.TempDir())
	shot, _ := scaledShot(t, 100, 200, 3, probelink.BoundsResult{X: 1, Y: 1, Width: 1, Height: 1})
	e := newTestExecutor()
	e.client = struct{ probelink.ProbeClient }{&fakeAIClient{screenshotPath: shot}}
	e.aiCfg.Redact = []config.RedactRule{{Selector: "#card"}}
	fp := &fakeVisionProvider{verdict: ai.VisionVerdict{True: true}}
	e.aiProvider = fp
	if err := e.runAssert(context.Background(), aiAssertStep("x")); err == nil || !strings.Contains(err.Error(), "privately") {
		t.Fatalf("err = %v", err)
	}
	if fp.gotImage != nil || len(reportPNGs(t)) != 0 {
		t.Error("something was sent or written")
	}
}

// Every widget the selector matches is covered.
func TestRedactionCoversEveryMatchOfASelector(t *testing.T) {
	first := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	second := probelink.BoundsBox{X: 10, Y: 100, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, first)
	// paint the second widget too, so the test sees it covered (or not)
	img := readPNG(t, shot).(*image.RGBA)
	for y := 300; y < 330; y++ {
		for x := 30; x < 120; x++ {
			img.Set(x, y, paintRed)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	_ = os.WriteFile(shot, buf.Bytes(), 0o600)

	e, client, fp := redactExecutor(t, shot, probelink.BoundsResult{X: first.X, Y: first.Y, Width: first.Width, Height: first.Height,
		Count: 2, Matches: []probelink.BoundsBox{{X: first.X, Y: first.Y, Width: first.Width, Height: first.Height}, second}}, 100, 200)
	_ = client
	if err := e.runAssert(context.Background(), aiAssertStep("x")); err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(fp.gotImage))
	if err != nil {
		t.Fatal(err)
	}
	black := color.RGBA{A: 255}
	for _, p := range []image.Point{{35, 65}, {35, 305}} {
		if !isColour(got.At(p.X, p.Y), black) {
			t.Errorf("the match at %v was sent un-redacted", p)
		}
	}
}

// More matches than boxes: the host cannot say it covered them all.
func TestRedactionFailsClosedWhenTheAgentReportsFewerBoxesThanMatches(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10, Count: 3, Matches: []probelink.BoundsBox{{X: 10, Y: 20, Width: 30, Height: 10}}}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	e, _, fp := redactExecutor(t, shot, box, 100, 200)
	err := e.runAssert(context.Background(), aiAssertStep("x"))
	if err == nil || !strings.Contains(err.Error(), "3 widgets") || fp.gotImage != nil {
		t.Fatalf("err = %v, sent %v", err, fp.gotImage != nil)
	}
}

// An older agent reports the first match only: the host asks for the count, covers a single match, and refuses several, with the remedy.
func TestRedactionWithAnOlderAgentCountsTheMatches(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	for _, c := range []struct {
		name    string
		seeErr  error
		wantErr string
	}{
		{"exactly one match: covered", nil, ""},
		{"two matches: refused with the remedy", errors.New("rpc error -32002: Expected exactly 1 \"#card\" but found 2"), "0.35.0"},
		{"five matches", errors.New("rpc error -32002: Expected exactly 1 \"#card\" but found 5"), "5 widgets"},
		{"an answer that cannot be read", errors.New("timed out"), "could not tell how many"},
		{"the count says none although the box was found", errors.New("rpc error -32002: Expected exactly 1 \"#card\" but found 0"), "counted no match"},
		{"a count of one in a failure is not an answer", errors.New("rpc error -32002: Expected exactly 1 \"#card\" but found 1"), "could not tell how many"},
	} {
		t.Run(c.name, func(t *testing.T) {
			shot, _ := scaledShot(t, 100, 200, 3, box)
			e, client, fp := redactExecutor(t, shot, box, 100, 200)
			client.seeErr = c.seeErr
			err := e.runAssert(context.Background(), aiAssertStep("x"))
			if c.wantErr == "" {
				if err != nil || fp.gotImage == nil {
					t.Fatalf("err = %v, sent %v", err, fp.gotImage != nil)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) || !strings.Contains(err.Error(), "not sent") || fp.gotImage != nil {
				t.Fatalf("err = %v, sent %v; want a refusal that names %q", err, fp.gotImage != nil, c.wantErr)
			}
		})
	}
}

// A selector that matches nothing has nothing to leak: it is skipped with a line saying so, the other rules still apply, and the picture goes.
func TestARedactSelectorThatMatchesNothingIsSkippedWithAWarning(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, region := scaledShot(t, 100, 200, 3, box)
	e, client, fp := redactExecutor(t, shot, box, 100, 200)
	e.aiCfg.Redact = []config.RedactRule{{Selector: "#typo"}, {Selector: "#card_number"}}
	calls := 0
	client.boundsFor = func(sel probelink.SelectorParam) (probelink.BoundsResult, error) {
		calls++
		if sel.Text == "#typo" {
			return probelink.BoundsResult{}, notFoundError()
		}
		return box, nil
	}
	// the agent's own count agrees: no widget
	client.seeFor = func(sel probelink.SelectorParam) error {
		if sel.Text == "#typo" {
			return foundError(0)
		}
		return nil
	}
	out := captureStdout(t, func() {
		if err := e.runAssert(context.Background(), aiAssertStep("x")); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, `"#typo" matches nothing`) {
		t.Errorf("no warning in %q", out)
	}
	got, err := png.Decode(bytes.NewReader(fp.gotImage))
	if err != nil {
		t.Fatal(err)
	}
	if !isColour(got.At(region.Min.X+1, region.Min.Y+1), color.RGBA{A: 255}) {
		t.Error("the other rule did not redact its widget")
	}
	if calls != 2 {
		t.Errorf("selector lookups = %d, want both rules asked", calls)
	}
	if len(client.seeCalls) == 0 || client.seeCalls[0].Selector.Text != "#typo" || client.seeCalls[0].Count != 1 {
		t.Errorf("the count was not asked for the selector with no box: %+v", client.seeCalls)
	}
}

// foundError is what the agent's count check (`see` with a count of one) answers when the selector matches n widgets and n is not one.
func foundError(n int) error {
	return &probelink.RPCError{Code: -32002, Message: fmt.Sprintf("Expected exactly 1 \"x\" but found %d", n)}
}

// FP-314, review: "widget not found" from the agent is not proof that nothing is on the screen. An agent before 0.35.0 gives that answer for a
// first match that has no box of its own (a keyed sliver), a widget that is drawn. The host believes it only when the agent's count says zero.
func TestWidgetNotFoundAloneNeverSendsAnUnredactedPicture(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	for _, c := range []struct {
		name    string
		see     error
		wantErr string // "" is: the rule is skipped with the warning and the picture is sent
	}{
		{"the count says one widget", nil, "matches 1 widget"},
		{"the count says three widgets", foundError(3), "matches 3 widget"},
		{"the count says none", foundError(0), ""},
		{"the count cannot be asked", errors.New("connection lost"), "could not confirm"},
		{"the count is an answer that cannot be read", &probelink.RPCError{Code: -32002, Message: "something else"}, "could not confirm"},
		{"the count check also says not found", notFoundError(), "could not confirm"},
	} {
		t.Run(c.name, func(t *testing.T) {
			shot, _ := scaledShot(t, 100, 200, 3, box)
			e, client, fp := redactExecutor(t, shot, box, 100, 200)
			client.boundsErr = notFoundError()
			client.seeErr = c.see
			var err error
			out := captureStdout(t, func() { err = e.runAssert(context.Background(), aiAssertStep("x")) })
			if len(client.seeCalls) != 1 || client.seeCalls[0].Count != 1 || client.seeCalls[0].Selector.Text != "#card_number" {
				t.Fatalf("the host did not confirm the answer by a count: %+v", client.seeCalls)
			}
			if c.wantErr == "" {
				if err != nil || fp.gotImage == nil || !strings.Contains(out, "matches nothing") {
					t.Fatalf("err = %v, sent %v, output %q; want the rule skipped with the warning", err, fp.gotImage != nil, out)
				}
				return
			}
			if fp.gotImage != nil {
				t.Fatal("the unredacted picture was sent to the provider")
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) || !strings.Contains(err.Error(), "not sent to the AI provider") {
				t.Fatalf("err = %v, want a refusal that names %q", err, c.wantErr)
			}
			if strings.Contains(out, "matches nothing") {
				t.Errorf("the warning for no match was printed for a widget that is there: %q", out)
			}
			if files := reportPNGs(t); len(files) != 0 {
				t.Errorf("a refused redaction wrote %v to the report folder", files)
			}
		})
	}
}

// A count with no box at all (one match the agent could not measure) and more boxes than the count are both answers the host cannot rely on.
func TestRedactionFailsClosedWhenCountAndBoxesDisagree(t *testing.T) {
	one := probelink.BoundsBox{X: 10, Y: 20, Width: 30, Height: 10}
	for _, c := range []struct {
		name string
		box  probelink.BoundsResult
	}{
		{"one match and no box", probelink.BoundsResult{Count: 1}},
		{"two matches and no box", probelink.BoundsResult{Count: 2}},
		{"more boxes than matches", probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10, Count: 1, Matches: []probelink.BoundsBox{one, one}}},
		{"boxes and a count of zero", probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10, Matches: []probelink.BoundsBox{one}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			shot, _ := scaledShot(t, 100, 200, 3, probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10})
			e, client, fp := redactExecutor(t, shot, c.box, 100, 200)
			err := e.runAssert(context.Background(), aiAssertStep("x"))
			if err == nil || !strings.Contains(err.Error(), "not sent to the AI provider") || fp.gotImage != nil {
				t.Fatalf("err = %v, sent %v", err, fp.gotImage != nil)
			}
			if len(client.seeCalls) != 0 {
				t.Errorf("an agent that reports its count was asked again: %+v", client.seeCalls)
			}
		})
	}
}

// Any failure to resolve a redact selector says the picture was not sent.
func TestARedactSelectorThatCannotBeResolvedSaysNothingWasSent(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	e, client, fp := redactExecutor(t, shot, box, 100, 200)
	client.boundsErr = &probelink.RPCError{Code: -32002, Message: "#card_number matches 2 widget(s), but the first has no box that can be measured"}
	err := e.runAssert(context.Background(), aiAssertStep("x"))
	if err == nil || !strings.Contains(err.Error(), "no box that can be measured") || !strings.Contains(err.Error(), "not sent to the AI provider") || fp.gotImage != nil {
		t.Fatalf("err = %v, sent %v", err, fp.gotImage != nil)
	}
	if len(client.seeCalls) != 0 {
		t.Errorf("see was asked: %+v", client.seeCalls)
	}
}

// FP-307, review: `compare screenshot ... of <widget>` takes its picture from the surface under every --screenshot-source, like `take screenshot ... of`:
// the widget's box is measured in the surface, so a crop of the device's screen would be another region. No device capture is made, and the baseline
// it records is the widget.
func TestACompareOfAWidgetIsAlwaysFromTheSurfaceWhateverTheScreenshotSource(t *testing.T) {
	simulator := &DeviceContext{Platform: device.PlatformIOS}
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	for _, mode := range []string{ShotSourceAuto, ShotSourceDevice, ShotSourceApp} {
		t.Run(mode, func(t *testing.T) {
			old := ScreenshotSource()
			t.Cleanup(func() { _ = SetScreenshotSource(old) })
			if err := SetScreenshotSource(mode); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			shot, _ := scaledShot(t, 100, 200, 3, box)
			e, client := shotExecutor(t, dir, shot)
			e.deviceCtx = simulator
			client.bounds = box
			client.viewW, client.viewH = 100, 200
			deviceCaptures := 0
			deviceScreenPNG = func(context.Context, *DeviceContext) ([]byte, error) {
				deviceCaptures++
				return nil, errors.New("the device's screen is not what a widget is cut from")
			}
			t.Cleanup(func() { deviceScreenPNG = realDeviceScreenPNG })
			step := parseShotStep(t, `compare screenshot "card" of "Card"`)
			want, err := e.compareShotWant(step.(parser.ActionStep), visual.Options{})
			if err != nil || !want.surfaceOnly {
				t.Fatalf("compareShotWant = %+v, %v; want the surface only", want, err)
			}
			for run, what := range []string{"records the baseline", "compares with it"} {
				if err := e.runStep(context.Background(), step); err != nil {
					t.Fatalf("run %d (%s): %v", run+1, what, err)
				}
			}
			if deviceCaptures != 0 {
				t.Errorf("the device's screen was captured %d time(s) for a widget comparison", deviceCaptures)
			}
			base := readPNG(t, filepath.Join(dir, "base", "card.png"))
			if b := base.Bounds(); b.Dx() != 90 || b.Dy() != 30 || !isColour(base.At(0, 0), paintRed) || !isColour(base.At(89, 29), paintRed) {
				t.Fatalf("the baseline is not the widget's 90x30 red region: %v", b)
			}
		})
	}
}
