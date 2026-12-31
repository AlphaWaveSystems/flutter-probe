package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// FP-278: what a screenshot shows. The agent's capture is the Flutter surface only: the on-screen keyboard, the status bar, a system dialog or a
// permission sheet is a native layer on top of the app and is not in it, so a report built from those frames hid the cause of a failure (a keyboard
// covering the button the test could not reach). On a local simulator or emulator `take screenshot` and the failure frame therefore take the device's
// whole screen (xcrun simctl io <udid> screenshot, adb exec-out screencap); the Flutter surface is the fallback, and the choice for a physical device and a cloud run.

// The screenshot sources: the value of `--screenshot-source` and `defaults.screenshot_source`.
const (
	// ShotSourceAuto takes the device's screen for `take screenshot` and the failure frame on a local simulator or emulator, and the Flutter surface
	// anywhere else. `compare screenshot` keeps the surface here, so no baseline changes without being asked to.
	ShotSourceAuto = "auto"
	// ShotSourceDevice takes the device's whole screen wherever a tool can: a simulator, an emulator and an Android phone. A physical iPhone and a
	// cloud run have none, and fall back to the surface with a note.
	ShotSourceDevice = visual.SourceDevice
	// ShotSourceApp always takes the picture the agent makes of the Flutter surface: what every earlier version did.
	ShotSourceApp = visual.SourceApp
	// ShotSourceBrowser is the picture the browser takes of the page in a web run: everything in the window, not only the Flutter surface.
	ShotSourceBrowser = "browser"
)

var shotSourceMode atomic.Value // string

// ParseShotSource checks a `--screenshot-source` or `defaults.screenshot_source` value. The empty value is auto.
func ParseShotSource(s string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case "", ShotSourceAuto:
		return ShotSourceAuto, nil
	case ShotSourceDevice, ShotSourceApp:
		return v, nil
	default:
		return "", fmt.Errorf("unknown screenshot source %q: use auto, device or app", s)
	}
}

// SetScreenshotSource sets what screenshots show for this process (`--screenshot-source`, `defaults.screenshot_source`). An unknown value is an error and changes nothing.
func SetScreenshotSource(s string) error {
	v, err := ParseShotSource(s)
	if err != nil {
		return err
	}
	shotSourceMode.Store(v)
	return nil
}

// ScreenshotSource is the source in force: auto until one is set.
func ScreenshotSource() string {
	if v, ok := shotSourceMode.Load().(string); ok && v != "" {
		return v
	}
	return ShotSourceAuto
}

var redactShotsMode atomic.Bool

// SetRedactScreenshots sets whether the `take screenshot` step saves its picture with the ai.redact regions of probe.yaml blacked out (`--redact-screenshots`,
// FP-322). The MCP take_screenshot tool turns it on: the picture goes to the AI session that called the tool. Without ai.redact rules it changes nothing.
func SetRedactScreenshots(on bool) { redactShotsMode.Store(on) }

// RedactScreenshots reports whether `take screenshot` redacts its picture: off until it is set.
func RedactScreenshots() bool { return redactShotsMode.Load() }

// Frame is one picture a test took, with where it came from.
type Frame struct {
	Path string `json:"path"`
	// Source is ShotSourceDevice (the device's whole screen) or ShotSourceApp (the Flutter surface only).
	Source string `json:"source"`
	// Note says what the picture does not show, or why it is not the kind that was asked for. Empty when there is nothing to add.
	Note string `json:"note,omitempty"`
	// ViewWidth and ViewHeight are the Flutter view's logical size read from the agent's answer to the capture, 0 when the picture is not the agent's
	// or the agent does not say. With the picture's pixel size they give the scale from a widget's bounds to the picture (FP-307). Not in the reports.
	ViewWidth  float64 `json:"-"`
	ViewHeight float64 `json:"-"`
}

// shotUse is what a picture is for.
type shotUse int

const (
	// useEvidence is a picture a person looks at: `take screenshot`, the failure frame.
	useEvidence shotUse = iota
	// useCompare is a picture that is compared pixel by pixel with a baseline.
	useCompare
)

// shotWant is what one capture asks for.
type shotWant struct {
	use shotUse
	// surfaceOnly forces the Flutter surface: the step works in the surface's own coordinates (a crop to a widget's bounds).
	surfaceOnly bool
	// source, when not empty, is the source the capture must have (the one a baseline was recorded with); it wins over the setting.
	source string
	// pinned says source is the source of an existing baseline: a capture of the other kind cannot be compared with it.
	pinned bool
}

// errCompareInWeb is the answer to `compare screenshot` in a web run. The step returns it as it is: the step runner puts `line N: compare screenshot "name":` in
// front of it, so the text does not name the step again.
var errCompareInWeb = errors.New("not supported in a web run yet (pictures of a page are not compared with baselines); take screenshot works")

// resolveShotSource decides which capture to try: ShotSourceDevice or ShotSourceApp, and why not the device when the setting asked for it but it cannot be done here.
func resolveShotSource(mode string, want shotWant, dc *DeviceContext) (source, why string) {
	if want.surfaceOnly {
		return ShotSourceApp, ""
	}
	pick := mode
	if want.source != "" {
		pick = want.source
	} else if mode == ShotSourceAuto {
		if want.use == useCompare || dc == nil || dc.IsPhysical || (dc.Platform != device.PlatformIOS && dc.Platform != device.PlatformAndroid) {
			return ShotSourceApp, ""
		}
		pick = ShotSourceDevice
	}
	if pick != ShotSourceDevice {
		return ShotSourceApp, ""
	}
	switch {
	case dc == nil:
		return ShotSourceApp, "there is no local device to capture (a cloud run)"
	case dc.Platform != device.PlatformIOS && dc.Platform != device.PlatformAndroid:
		return ShotSourceApp, "the device's platform is not known"
	case dc.Platform == device.PlatformIOS && dc.IsPhysical:
		return ShotSourceApp, "there is no device-level capture for a physical iPhone"
	}
	return ShotSourceDevice, ""
}

// deviceScreenPNG takes the whole screen of the local device: a variable only so that a test can replace it.
var deviceScreenPNG = realDeviceScreenPNG

var (
	simUDIDShot  = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)
	adbSerialRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	errShotTimed = errors.New("timed out")
)

// shotCommandTimeout bounds one device capture. A simulator that is shutting down or an adb that hangs must not hold up the failure frame.
const shotCommandTimeout = 15 * time.Second

func realDeviceScreenPNG(ctx context.Context, dc *DeviceContext) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, shotCommandTimeout)
	defer cancel()
	switch dc.Platform {
	case device.PlatformIOS:
		if !simUDIDShot.MatchString(dc.Serial) {
			return nil, fmt.Errorf("%q is not a simulator id", dc.Serial)
		}
		dir, err := os.MkdirTemp("", "probe-simshot-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		file := filepath.Join(dir, "screen.png")
		out, err := exec.CommandContext(ctx, "xcrun", "simctl", "io", dc.Serial, "screenshot", "--type=png", file).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("simctl io screenshot: %w: %s", shotErr(ctx, err), device.CleanOneLine(string(out), 200))
		}
		return os.ReadFile(file)
	case device.PlatformAndroid:
		if !adbSerialRE.MatchString(dc.Serial) {
			return nil, fmt.Errorf("%q is not an adb serial", dc.Serial)
		}
		if dc.Manager == nil {
			return nil, errors.New("no adb")
		}
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, dc.Manager.ADB().Bin(), "-s", dc.Serial, "exec-out", "screencap", "-p")
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("adb screencap: %w: %s", shotErr(ctx, err), device.CleanOneLine(stderr.String(), 200))
		}
		return out, nil
	}
	return nil, fmt.Errorf("no device capture for platform %q", dc.Platform)
}

func shotErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errShotTimed
	}
	return err
}

// checkScreenPNG says why a device capture cannot be used, "" when it can: not a PNG, not decodable, or one flat black picture. A flat black picture is
// what adb screencap returns for a screen that is off and for an app that marks its window secure (FLAG_SECURE), where the surface capture still shows the app.
func checkScreenPNG(data []byte) string {
	if len(data) < 8 || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return "the capture is not a PNG"
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return "the capture cannot be decoded: " + err.Error()
	}
	b := img.Bounds()
	if b.Empty() {
		return "the capture is empty"
	}
	if flatBlack(img) {
		return "the capture is all black (the screen is off or locked, or the app hides its window from screen capture)"
	}
	return ""
}

// flatBlack reports whether every pixel is black (an alpha of 0 counts: nothing was drawn).
func flatBlack(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r != 0 || g != 0 || bl != 0 {
				return false
			}
		}
	}
	return true
}

// keyboardNote is what a surface-only picture says when the keyboard is up.
func keyboardNote(inset float64) string {
	return fmt.Sprintf("the on-screen keyboard (about %.0f logical pixels high) is up and is not in this picture, which shows only the Flutter surface; "+
		"on a simulator or emulator use --screenshot-source device to see it", inset)
}

// captureFrame takes one picture for want and says where it came from. The device's screen is taken when it can be, and any failure of it falls back to the
// agent's surface capture with the reason in Note, so a frame is still made. An error is returned only when no capture could be made at all.
func captureFrame(ctx context.Context, client probelink.ProbeClient, dc *DeviceContext, name string, want shotWant) (Frame, error) {
	if probelink.IsBrowserPage(client) {
		// a web run: the browser takes the picture (the agent cannot inside a page). The device sources and baselines do not apply here.
		switch {
		case want.use == useCompare:
			return Frame{}, errCompareInWeb
		case want.surfaceOnly:
			return Frame{}, errors.New("`of <selector>` is not supported in a web run yet (a crop needs the widget's place in the picture); take the whole page instead")
		}
		info, err := probelink.ScreenshotWithInfo(ctx, client, name)
		if err != nil {
			return Frame{}, err
		}
		return Frame{Path: info.Path, Source: ShotSourceBrowser, ViewWidth: info.ViewWidth, ViewHeight: info.ViewHeight}, nil
	}
	source, why := resolveShotSource(ScreenshotSource(), want, dc)
	note := ""
	if why != "" {
		note = "the surface was captured instead of the device screen: " + why
	}
	if source == ShotSourceDevice {
		// The agent's own capture waits for the screen to settle first; do the same, within a short bound.
		settle(ctx, client)
		data, err := deviceScreenPNG(ctx, dc)
		reason := ""
		if err != nil {
			reason = err.Error()
		} else if r := checkScreenPNG(data); r != "" {
			reason = r
		}
		if reason == "" {
			path, serr := probelink.SaveScreenshotBytes(fmt.Sprintf("%s_%d.png", name, time.Now().UnixMilli()), data)
			if serr == nil {
				return Frame{Path: path, Source: ShotSourceDevice}, nil
			}
			reason = serr.Error()
		}
		note = "the device capture failed (" + reason + "); the surface was captured instead"
	}
	if client == nil {
		return Frame{}, errors.New("no connection to the app")
	}
	info, err := probelink.ScreenshotWithInfo(ctx, client, name)
	if err != nil {
		if note != "" {
			// Neither capture worked: say what the device capture did, so a screen that is off (black) is not only an agent that did not answer.
			return Frame{}, fmt.Errorf("%w (%s)", err, note)
		}
		return Frame{}, err
	}
	f := Frame{Path: info.Path, Source: ShotSourceApp, Note: note, ViewWidth: info.ViewWidth, ViewHeight: info.ViewHeight}
	if info.KeyboardInset > 0 {
		kn := keyboardNote(info.KeyboardInset)
		if f.Note != "" {
			f.Note += "; " + kn
		} else {
			f.Note = kn
		}
	}
	return f, nil
}

// frameMark is the start of the line a screenshot step prints about its picture; the MCP take_screenshot tool reads that line to say what the picture shows.
const frameMark = "\U0001F4F7"

// frameLine is the line a screenshot step prints: which kind of picture it made, and the note when there is one.
func frameLine(f Frame) string {
	kind := "the app surface only"
	switch f.Source {
	case ShotSourceDevice:
		kind = "the device screen"
	case ShotSourceBrowser:
		kind = "the browser page"
	}
	line := fmt.Sprintf("    \033[36m%s\033[0m  screenshot %s: %s", frameMark, filepath.Base(f.Path), kind)
	if f.Note != "" {
		line += "; " + f.Note
	}
	return line
}

// printFrameNote prints what a picture shows (see frameLine).
func printFrameNote(f Frame) {
	fmt.Println(frameLine(f))
}

// AddFrame records a picture a test took: as an artifact, and with its source and note for the reports.
func (e *Executor) AddFrame(f Frame) {
	if f.Path == "" {
		return
	}
	e.artifacts = append(e.artifacts, f.Path)
	e.frames = append(e.frames, f)
}

// Frames returns the pictures of the test with where each came from.
func (e *Executor) Frames() []Frame { return e.frames }

// sourceName is a source in words, for a sentence.
func sourceName(source string) string {
	if source == ShotSourceDevice {
		return "device screen"
	}
	if source == ShotSourceBrowser {
		return "browser page"
	}
	return "app surface"
}

// sizeNote is the sentence for a visual failure whose pictures differ in size, with its leading separator, "" when they agree.
func sizeNote(r *visual.DiffResult) string {
	if n := r.SizeNote(); n != "" {
		return " (" + n + ")"
	}
	return ""
}

// compareShotWant decides which capture a `compare screenshot` step takes. An existing baseline is compared with a capture of the kind it was recorded from
// (a baseline with no metadata file is the Flutter surface, as every baseline was before FP-278), so nothing mismatches silently. A setting that asks for the
// other kind is an error that says how to switch: delete the baseline and let the step record it again. A step that has no baseline yet records one of the
// kind the setting asks for: the surface under auto, so that no baseline changes without being asked to (the device screen holds a clock).
func (e *Executor) compareShotWant(a parser.ActionStep, opts visual.Options) (shotWant, error) {
	want := shotWant{use: useCompare, surfaceOnly: a.Sel != nil}
	if e.visual == nil {
		return want, nil
	}
	base, exists, err := e.visual.BaselineSource(a.Name, opts)
	if err != nil {
		return want, err
	}
	if !exists {
		return want, nil
	}
	mode := ScreenshotSource()
	switch {
	case want.surfaceOnly && base == ShotSourceDevice:
		// A crop to a widget is made from the surface capture, so its baseline is a surface one; a device baseline here was recorded another way.
		return want, fmt.Errorf("the baseline was recorded from the device screen, but `of <selector>` compares a crop of the app surface; " +
			"delete the baseline to record it again")
	case mode != ShotSourceAuto && mode != base && !want.surfaceOnly:
		return want, fmt.Errorf("the baseline was recorded from the %s, but this run asks for the %s (--screenshot-source %s); "+
			"delete the baseline (and its .meta.json) to record it again from the %s, or run with --screenshot-source %s",
			sourceName(base), sourceName(mode), mode, sourceName(mode), base)
	}
	want.source = base
	want.pinned = true
	return want, nil
}

// The waits before a device picture. settleBound bounds both of them together; animationBound is the longest the wait for scheduled frames asks the agent to wait
// inside that time.
const (
	settleBound    = 3 * time.Second
	animationBound = 2 * time.Second
)

// settle waits, within one short bound, for the app to report that the screen is settled, the way the agent's own capture does first, and then for the frames that
// are still scheduled. The settled call alone is not enough: the agent's settled check looks at the animation controllers it tracks and at the frame phase, and a
// radio's dot or an ink ripple runs on tickers it does not track, so it returns while they are still moving (a tap on a radio followed at once by a picture showed
// the dot on the old choice and half a ripple, on an iOS simulator and an Android emulator). The agent's wait for animations (frames still scheduled) sees them, so it
// follows. Both waits are best effort: a client that cannot answer, an agent that does not know the second wait, or a screen that animates for ever is not a reason to skip
// the picture (the second wait ends after animationBound, so such a screen costs at most that much, once per picture). The second call is skipped only when the 3 s bound has run out: a first wait that errors (at its own 2 s timeout, say) still leaves the rest of the bound for the animations call.
func settle(ctx context.Context, client probelink.ProbeClient) {
	if client == nil {
		return
	}
	defer func() { _ = recover() }()                      // a client that does not implement it (a test double) must not take the run down
	sctx, cancel := context.WithTimeout(ctx, settleBound) // one bound for both waits: a silent agent costs at most this
	defer cancel()
	_ = client.WaitSettled(sctx, 2*time.Second)
	if sctx.Err() != nil { // the bound is spent when the agent did not answer the first call: no second call
		return
	}
	_ = client.Wait(sctx, probelink.WaitParams{Kind: "animations", Timeout: animationBound.Seconds()})
}
