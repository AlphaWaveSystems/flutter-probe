package runner

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-322: the picture a tool hands to the AI session that called it (the MCP take_screenshot tool through `take screenshot --redact-screenshots`, Studio's
// automation interface through CaptureRedactedForSession) is the picture with the ai.redact widgets blacked out, or there is no picture.

const notReturned = "not returned to the AI session"

func sessionFake(t *testing.T, shot string, box probelink.BoundsResult, viewW, viewH float64) *fakeAIClient {
	t.Helper()
	t.Chdir(t.TempDir())
	return &fakeAIClient{screenshotPath: shot, bounds: box, viewW: viewW, viewH: viewH}
}

var cardRule = []config.RedactRule{{Selector: "#card_number"}}

// The widget is covered in the picture's pixels at every ratio, logical against physical (the FP-314 scale), and the rest of the picture is left alone.
func TestSessionScreenshotBlacksOutTheWidgetAtEveryPixelRatio(t *testing.T) {
	box := probelink.BoundsResult{X: 10.3, Y: 20.1, Width: 30.7, Height: 10.4}
	for _, c := range cropRatios {
		t.Run(c.name, func(t *testing.T) {
			shot, region := scaledShot(t, 100, 200, c.ratio, box)
			client := sessionFake(t, shot, box, 100, 200)
			data, err := CaptureRedactedForSession(context.Background(), client, cardRule, "studio", nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			black := color.RGBA{A: 255}
			for y := region.Min.Y; y < region.Max.Y; y++ {
				for x := region.Min.X; x < region.Max.X; x++ {
					if !isColour(got.At(x, y), black) {
						t.Fatalf("pixel (%d,%d) of the widget was returned un-redacted", x, y)
					}
				}
			}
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

// Every match of a selector is covered, as for the AI steps.
func TestSessionScreenshotCoversEveryMatchOfASelector(t *testing.T) {
	first := probelink.BoundsBox{X: 10, Y: 20, Width: 30, Height: 10}
	second := probelink.BoundsBox{X: 10, Y: 100, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10})
	img := readPNG(t, shot).(*image.RGBA)
	for y := 300; y < 330; y++ {
		for x := 30; x < 120; x++ {
			img.Set(x, y, paintRed)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	_ = os.WriteFile(shot, buf.Bytes(), 0o600)
	client := sessionFake(t, shot, probelink.BoundsResult{Count: 2, Matches: []probelink.BoundsBox{first, second}}, 100, 200)
	data, err := CaptureRedactedForSession(context.Background(), client, cardRule, "studio", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := png.Decode(bytes.NewReader(data))
	for _, p := range []image.Point{{35, 65}, {35, 305}} {
		if !isColour(got.At(p.X, p.Y), color.RGBA{A: 255}) {
			t.Errorf("the match at %v was returned un-redacted", p)
		}
	}
}

// A rule that cannot be resolved is no picture, with the reason and the words that say nothing was returned, for each way a rule can fail to resolve.
func TestSessionScreenshotFailsClosed(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	cases := []struct {
		name  string
		setup func(c *fakeAIClient)
		want  string
	}{
		{"the agent does not say the size of the screen", func(c *fakeAIClient) { c.viewW, c.viewH = 0, 0 }, "probe_agent"},
		{"the agent cannot measure the widget", func(c *fakeAIClient) { c.boundsErr = errors.New("agent is busy") }, "agent is busy"},
		{"the agent says not found and the count is not zero", func(c *fakeAIClient) { c.boundsErr = notFoundError(); c.seeErr = foundError(2) }, "2 widget"},
		{"the agent says not found and the count cannot be read", func(c *fakeAIClient) { c.boundsErr = notFoundError(); c.seeErr = errors.New("timeout") }, "could not confirm"},
		{"an older agent and several matches", func(c *fakeAIClient) { c.seeErr = foundError(3) }, "3 widgets"},
		{"fewer boxes than matches", func(c *fakeAIClient) {
			c.bounds = probelink.BoundsResult{Count: 3, Matches: []probelink.BoundsBox{{X: 10, Y: 20, Width: 30, Height: 10}}}
		}, "3 widgets"},
		// the default arm of the result of PixelRect: a box that cannot be placed on the picture is refused, not skipped (a skipped box is a widget left uncovered)
		{"the picture and the screen are not the same shape", func(c *fakeAIClient) { c.viewH = 400 }, "not the same shape"},
		{"the box is not a number", func(c *fakeAIClient) { c.bounds.X = math.NaN() }, "not a number"},
		{"the picture is not a PNG", func(c *fakeAIClient) { _ = os.WriteFile(c.screenshotPath, []byte("not a picture"), 0o600) }, "redact screenshot"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			shot, _ := scaledShot(t, 100, 200, 3, box)
			client := sessionFake(t, shot, box, 100, 200)
			c.setup(client)
			data, err := CaptureRedactedForSession(context.Background(), client, cardRule, "studio", nil)
			if err == nil || data != nil {
				t.Fatalf("a picture came back (%d bytes, err %v)", len(data), err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to say %q", err, c.want)
			}
			// every refusal that is about a rule says that nothing was returned (an undecodable capture is refused before any rule is read)
			if c.name != "the picture is not a PNG" && !strings.Contains(err.Error(), notReturned) {
				t.Errorf("err = %v, want it to say %q", err, notReturned)
			}
			if got := reportPNGs(t); len(got) != 0 {
				t.Errorf("a file was left in the report folder: %v", got)
			}
			for _, d := range client.privateDirs {
				if _, err := os.Stat(d); err == nil {
					t.Errorf("the private folder %s of the unredacted capture was left", d)
				}
			}
		})
	}
}

// A client that cannot capture into a private folder cannot be redacted safely, so there is no picture.
func TestSessionScreenshotFromAClientThatCannotCapturePrivately(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	client := sessionFake(t, shot, box, 100, 200)
	data, err := CaptureRedactedForSession(context.Background(), struct{ probelink.ProbeClient }{client}, cardRule, "studio", nil)
	if err == nil || data != nil {
		t.Fatalf("a picture came back (%d bytes, err %v)", len(data), err)
	}
}

// A rule that matches nothing is skipped with a warning (the AI steps do the same), and the picture is returned; the private capture is removed.
func TestSessionScreenshotWithARuleThatMatchesNothingWarnsAndReturnsThePicture(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	client := sessionFake(t, shot, box, 100, 200)
	client.boundsErr = notFoundError()
	client.seeErr = foundError(0)
	var warnings []string
	data, err := CaptureRedactedForSession(context.Background(), client, cardRule, "studio", func(m string) { warnings = append(warnings, m) })
	if err != nil || len(data) == 0 {
		t.Fatalf("err = %v, %d bytes", err, len(data))
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "matches nothing") {
		t.Errorf("warnings = %q", warnings)
	}
	for _, d := range client.privateDirs {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("the private folder %s of the unredacted capture was left", d)
		}
	}
}

// ---- the take screenshot step with --redact-screenshots ----

func redactShots(t *testing.T, on bool) {
	t.Helper()
	prev := RedactScreenshots()
	t.Cleanup(func() { SetRedactScreenshots(prev) })
	SetRedactScreenshots(on)
}

func shotStepExecutor(t *testing.T, shot string, box probelink.BoundsResult, rules []config.RedactRule) (*Executor, *fakeAIClient) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	e, client := shotExecutor(t, dir, shot)
	client.bounds, client.viewW, client.viewH = box, 100, 200
	e.aiCfg.Redact = rules
	return e, client
}

// With ai.redact rules, `take screenshot` saves the redacted picture as <name>_<ms>.png and nothing else: not the unredacted capture, in any folder.
func TestTakeScreenshotWithRedactSavesOnlyTheRedactedPicture(t *testing.T) {
	redactShots(t, true)
	box := probelink.BoundsResult{X: 10.3, Y: 20.1, Width: 30.7, Height: 10.4}
	for _, c := range cropRatios {
		t.Run(c.name, func(t *testing.T) {
			shot, region := scaledShot(t, 100, 200, c.ratio, box)
			e, client := shotStepExecutor(t, shot, box, cardRule)
			if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "pay"`)); err != nil {
				t.Fatal(err)
			}
			files := reportPNGs(t)
			if len(files) != 1 || !strings.HasPrefix(files[0], "pay_") || !strings.HasSuffix(files[0], ".png") {
				t.Fatalf("files in the screenshot folder = %v, want exactly one pay_<ms>.png", files)
			}
			got := readPNG(t, filepath.Join("reports", "screenshots", files[0]))
			for y := region.Min.Y; y < region.Max.Y; y++ {
				for x := region.Min.X; x < region.Max.X; x++ {
					if !isColour(got.At(x, y), color.RGBA{A: 255}) {
						t.Fatalf("pixel (%d,%d) of the widget is in the saved picture", x, y)
					}
				}
			}
			frames := e.Frames()
			if len(frames) != 1 || frames[0].Source != ShotSourceApp || !strings.Contains(frames[0].Note, "ai.redact") || filepath.Base(frames[0].Path) != files[0] {
				t.Errorf("frames = %+v", frames)
			}
			for _, d := range client.privateDirs {
				if _, err := os.Stat(d); err == nil {
					t.Errorf("the private folder %s of the unredacted capture was left", d)
				}
			}
		})
	}
}

// A rule that cannot be resolved fails the step and saves no picture at all.
func TestTakeScreenshotWithRedactSavesNothingWhenARuleCannotBeResolved(t *testing.T) {
	redactShots(t, true)
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	e, client := shotStepExecutor(t, shot, box, cardRule)
	client.boundsErr = errors.New("agent is busy")
	err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "pay"`))
	if err == nil || !strings.Contains(err.Error(), notReturned) {
		t.Fatalf("err = %v", err)
	}
	if files := reportPNGs(t); len(files) != 0 {
		t.Errorf("files in the screenshot folder = %v", files)
	}
	if len(e.Frames()) != 0 {
		t.Errorf("a frame was recorded: %+v", e.Frames())
	}
}

// The device's whole screen has native layers the rules cannot select, so with rules it is refused (never taken, never substituted), and the surface is
// taken for auto and app.
func TestTakeScreenshotWithRedactRefusesTheDeviceScreen(t *testing.T) {
	redactShots(t, true)
	prev := ScreenshotSource()
	t.Cleanup(func() { _ = SetScreenshotSource(prev) })
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	shot, _ := scaledShot(t, 100, 200, 3, box)
	e, _ := shotStepExecutor(t, shot, box, cardRule)
	if err := SetScreenshotSource(ShotSourceDevice); err != nil {
		t.Fatal(err)
	}
	err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "pay"`))
	if err == nil || !strings.Contains(err.Error(), "device") || !strings.Contains(err.Error(), notReturned) {
		t.Fatalf("err = %v", err)
	}
	if files := reportPNGs(t); len(files) != 0 {
		t.Errorf("files in the screenshot folder = %v", files)
	}
	for _, src := range []string{ShotSourceAuto, ShotSourceApp} {
		if err := SetScreenshotSource(src); err != nil {
			t.Fatal(err)
		}
		if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "pay"`)); err != nil {
			t.Errorf("source %s: %v", src, err)
		}
	}
}

// Without ai.redact rules nothing changes: the agent's own picture is the one the step keeps, with the flag on or off. And with rules but the flag off
// (a person running `probe test`) the picture is the agent's, as before: the rules are for pictures that go to an AI.
func TestTakeScreenshotWithoutRulesOrWithoutTheFlagIsUnchanged(t *testing.T) {
	box := probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}
	for _, c := range []struct {
		name  string
		flag  bool
		rules []config.RedactRule
	}{{"flag on, no rules", true, nil}, {"flag off, rules", false, cardRule}, {"flag off, no rules", false, nil}} {
		t.Run(c.name, func(t *testing.T) {
			redactShots(t, c.flag)
			shot, _ := scaledShot(t, 100, 200, 3, box)
			e, client := shotStepExecutor(t, shot, box, c.rules)
			if err := e.runStep(context.Background(), parseShotStep(t, `take screenshot "pay"`)); err != nil {
				t.Fatal(err)
			}
			frames := e.Frames()
			if len(frames) != 1 || frames[0].Path != shot {
				t.Fatalf("frames = %+v, want the agent's own file %s", frames, shot)
			}
			if len(client.privateDirs) != 0 || len(client.boundsCalls) != 0 {
				t.Errorf("a redaction was attempted (%d private captures, %d lookups)", len(client.privateDirs), len(client.boundsCalls))
			}
		})
	}
}

// The setting comes with the flag, and goes away with it: a Studio window runs many workspaces in one process.
func TestRedactScreenshotsIsAppliedAndResetByRunSettings(t *testing.T) {
	redactShots(t, false)
	if err := ApplyRunSettings(config.DefaultsConfig{}, RunSettingFlags{RedactShots: true}); err != nil {
		t.Fatal(err)
	}
	if !RedactScreenshots() {
		t.Fatal("--redact-screenshots did not turn the redaction on")
	}
	if err := ApplyRunSettings(config.DefaultsConfig{}, RunSettingFlags{}); err != nil {
		t.Fatal(err)
	}
	if RedactScreenshots() {
		t.Fatal("the redaction stayed on for the next run")
	}
}
