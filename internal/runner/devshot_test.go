package runner

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// FP-278: what a screenshot shows (the device's whole screen or the app surface), and how a baseline keeps the kind it was recorded from.

// pngOf makes a w x h PNG of one color, with a stripe of another so it is not flat.
func pngOf(t *testing.T, w, h int, c color.Color, stripe bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	if stripe {
		for x := 0; x < w; x++ {
			img.Set(x, h/2, color.RGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// kbClient is a client whose surface screenshot has a fixed file, size and keyboard height, and that counts its screenshot calls.
type kbClient struct {
	fakeAIClient
	path    string
	inset   float64
	err     error
	surface int
	settled int
	// events is the order of the settle waits and the device capture ("settled", "animations", "shot"); waitErr and settledErr are what the agent answers to the
	// second and the first wait; block makes the first wait last until its context ends (an agent that does not answer); waitKind and waitTimeout are what the
	// second wait asked for.
	events     []string
	waitErr    error
	settledErr error
	block      bool
	// settledDelay is how long the first wait lasts before it answers; blockWait makes the second wait last until its context ends (at most 10 s, so that a
	// second wait that is not bound by the context cannot hang the test).
	settledDelay time.Duration
	blockWait    bool
	waitKind     string
	waitTimeout  float64
}

func (c *kbClient) Screenshot(ctx context.Context, name string) (string, error) {
	info, err := c.ScreenshotInfo(ctx, name)
	return info.Path, err
}

func (c *kbClient) ScreenshotInfo(ctx context.Context, name string) (probelink.ScreenshotInfo, error) {
	c.surface++
	if c.err != nil {
		return probelink.ScreenshotInfo{}, c.err
	}
	return probelink.ScreenshotInfo{Path: c.path, KeyboardInset: c.inset, ViewWidth: c.viewW, ViewHeight: c.viewH}, nil
}

func (c *kbClient) WaitSettled(ctx context.Context, d time.Duration) error {
	c.settled++
	c.events = append(c.events, "settled")
	if c.block {
		<-ctx.Done()
		return ctx.Err()
	}
	if c.settledDelay > 0 {
		time.Sleep(c.settledDelay)
	}
	return c.settledErr
}

func (c *kbClient) Wait(ctx context.Context, p probelink.WaitParams) error {
	c.events = append(c.events, p.Kind)
	c.waitKind, c.waitTimeout = p.Kind, p.Timeout
	if c.blockWait {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
	return c.waitErr
}

func simDC() *DeviceContext {
	return &DeviceContext{Platform: device.PlatformIOS, Serial: "C46137B2-1811-4C9C-AB77-1F9E2B7C13BA"}
}
func emuDC() *DeviceContext {
	return &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5614"}
}

// inTempDir runs the test in a new folder: screenshots are saved under ./reports/screenshots.
func inTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	return dir
}

// setMode sets the screenshot source for the test and restores it.
func setMode(t *testing.T, mode string) {
	t.Helper()
	old := ScreenshotSource()
	if err := SetScreenshotSource(mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetScreenshotSource(old) })
}

// fakeDeviceShot replaces the device capture and returns a counter of calls.
func fakeDeviceShot(t *testing.T, data []byte, err error) *int {
	t.Helper()
	n := new(int)
	old := deviceScreenPNG
	deviceScreenPNG = func(ctx context.Context, dc *DeviceContext) ([]byte, error) {
		*n++
		return data, err
	}
	t.Cleanup(func() { deviceScreenPNG = old })
	return n
}

func TestParseShotSource(t *testing.T) {
	for _, c := range []struct {
		in, want string
		bad      bool
	}{
		{"", "auto", false},
		{"auto", "auto", false},
		{"device", "device", false},
		{"app", "app", false},
		{" Device ", "device", false},
		{"APP", "app", false},
		{"screen", "", true},
		{"both", "", true},
		{"true", "", true},
	} {
		got, err := ParseShotSource(c.in)
		if c.bad {
			if err == nil || !strings.Contains(err.Error(), "use auto, device or app") {
				t.Errorf("ParseShotSource(%q) err = %v; want the list of values", c.in, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("ParseShotSource(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	setMode(t, "device")
	if err := SetScreenshotSource("nonsense"); err == nil {
		t.Fatal("an unknown value was accepted")
	}
	if ScreenshotSource() != "device" {
		t.Errorf("a refused value changed the source to %q", ScreenshotSource())
	}
}

func TestResolveShotSource(t *testing.T) {
	phoneAndroid := &DeviceContext{Platform: device.PlatformAndroid, Serial: "R58M12345", IsPhysical: true}
	iphone := &DeviceContext{Platform: device.PlatformIOS, Serial: "00008110-001234567890401E", IsPhysical: true}
	for _, c := range []struct {
		name    string
		mode    string
		want    shotWant
		dc      *DeviceContext
		source  string
		whyPart string
	}{
		{"auto evidence on a simulator", "auto", shotWant{use: useEvidence}, simDC(), "device", ""},
		{"auto evidence on an emulator", "auto", shotWant{use: useEvidence}, emuDC(), "device", ""},
		{"auto compare keeps the surface", "auto", shotWant{use: useCompare}, simDC(), "app", ""},
		{"auto evidence on a physical iPhone", "auto", shotWant{use: useEvidence}, iphone, "app", ""},
		{"auto evidence on a physical Android phone", "auto", shotWant{use: useEvidence}, phoneAndroid, "app", ""},
		{"auto evidence with a device context that has no platform", "auto", shotWant{use: useEvidence}, &DeviceContext{Serial: "s"}, "app", ""},
		{"device with a device context that has no platform", "device", shotWant{use: useEvidence}, &DeviceContext{Serial: "s"}, "app", "platform is not known"},
		{"auto evidence in a cloud run", "auto", shotWant{use: useEvidence}, nil, "app", ""},
		{"device on a simulator, compare", "device", shotWant{use: useCompare}, simDC(), "device", ""},
		{"device on a physical Android phone", "device", shotWant{use: useEvidence}, phoneAndroid, "device", ""},
		{"device on a physical iPhone has no tool", "device", shotWant{use: useEvidence}, iphone, "app", "physical iPhone"},
		{"device in a cloud run says so", "device", shotWant{use: useEvidence}, nil, "app", "cloud run"},
		{"app on a simulator", "app", shotWant{use: useEvidence}, simDC(), "app", ""},
		{"a crop to a widget takes the surface even when the device is asked for", "device", shotWant{use: useEvidence, surfaceOnly: true}, simDC(), "app", ""},
		{"a device baseline wins over the setting app", "app", shotWant{use: useCompare, source: "device", pinned: true}, simDC(), "device", ""},
		{"a surface baseline wins over the setting device", "device", shotWant{use: useCompare, source: "app", pinned: true}, simDC(), "app", ""},
		{"a device baseline on a physical iPhone cannot be taken", "auto", shotWant{use: useCompare, source: "device", pinned: true}, iphone, "app", "physical iPhone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src, why := resolveShotSource(c.mode, c.want, c.dc)
			if src != c.source {
				t.Errorf("source = %q; want %q", src, c.source)
			}
			if c.whyPart == "" && why != "" {
				t.Errorf("why = %q; want none", why)
			}
			if c.whyPart != "" && !strings.Contains(why, c.whyPart) {
				t.Errorf("why = %q; want it to contain %q", why, c.whyPart)
			}
		})
	}
}

func TestCheckScreenPNG(t *testing.T) {
	ok := pngOf(t, 20, 40, color.RGBA{R: 250, G: 240, B: 250, A: 255}, false)
	white := pngOf(t, 20, 40, color.White, false)
	black := pngOf(t, 20, 40, color.Black, false)
	transparent := pngOf(t, 20, 40, color.RGBA{}, false)
	blackWithDot := func() []byte {
		img := image.NewRGBA(image.Rect(0, 0, 20, 40))
		for y := 0; y < 40; y++ {
			for x := 0; x < 20; x++ {
				img.Set(x, y, color.Black)
			}
		}
		img.Set(19, 39, color.RGBA{R: 1, A: 255})
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		return buf.Bytes()
	}()
	for _, c := range []struct {
		name string
		data []byte
		want string // "" = usable, else a part of the reason
	}{
		{"a normal screen", ok, ""},
		{"a flat white screen is a real screen", white, ""},
		{"one non-black pixel is a real screen", blackWithDot, ""},
		{"flat black (screen off or a secure window)", black, "all black"},
		{"nothing drawn", transparent, "all black"},
		{"empty", nil, "not a PNG"},
		{"text, not an image", []byte("adb: device offline"), "not a PNG"},
		{"a PNG cut short", ok[:len(ok)/2], "cannot be decoded"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := checkScreenPNG(c.data)
			if c.want == "" && got != "" {
				t.Errorf("rejected a usable capture: %s", got)
			}
			if c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("reason = %q; want it to contain %q", got, c.want)
			}
		})
	}
}

func TestCaptureFrameDeviceScreen(t *testing.T) {
	dir := inTempDir(t)
	setMode(t, "auto")
	n := fakeDeviceShot(t, pngOf(t, 30, 60, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true), nil)
	cl := &kbClient{path: "/never/used.png"}
	f, err := captureFrame(context.Background(), cl, simDC(), "kb", shotWant{use: useEvidence})
	if err != nil {
		t.Fatal(err)
	}
	if f.Source != ShotSourceDevice || f.Note != "" {
		t.Fatalf("frame = %+v; want the device screen with no note", f)
	}
	if *n != 1 || cl.surface != 0 {
		t.Errorf("device captures %d, surface captures %d; want 1 and 0 (the surface is not taken as well)", *n, cl.surface)
	}
	if cl.settled != 1 {
		t.Errorf("the app was asked to settle %d times; want once before the device capture", cl.settled)
	}
	if !strings.HasPrefix(f.Path, dir) && !strings.HasPrefix(f.Path, "/private"+dir) {
		t.Errorf("path %q is not in the test folder", f.Path)
	}
	base := filepath.Base(f.Path)
	if !strings.HasPrefix(base, "kb_") || !strings.HasSuffix(base, ".png") {
		t.Errorf("file name %q; want kb_<millis>.png (the MCP tool finds the picture by that name)", base)
	}
	data, err := os.ReadFile(f.Path)
	if err != nil || checkScreenPNG(data) != "" {
		t.Errorf("the saved file is not the capture: %v", err)
	}
}

func TestCaptureFrameFallsBackToTheSurface(t *testing.T) {
	for _, c := range []struct {
		name     string
		data     []byte
		err      error
		wantPart string
	}{
		{"the tool fails", nil, errors.New("simctl io screenshot: Invalid device state"), "Invalid device state"},
		{"the screen is black", pngOf(t, 30, 60, color.Black, false), nil, "all black"},
		{"the tool printed text", []byte("error: no devices"), nil, "not a PNG"},
		{"the tool timed out", nil, errShotTimed, "timed out"},
	} {
		t.Run(c.name, func(t *testing.T) {
			inTempDir(t)
			setMode(t, "auto")
			fakeDeviceShot(t, c.data, c.err)
			cl := &kbClient{path: "/tmp/surface.png"}
			f, err := captureFrame(context.Background(), cl, emuDC(), "x", shotWant{use: useEvidence})
			if err != nil {
				t.Fatalf("a failed device capture must still give a frame: %v", err)
			}
			if f.Source != ShotSourceApp || f.Path != "/tmp/surface.png" {
				t.Fatalf("frame = %+v; want the surface picture", f)
			}
			if !strings.Contains(f.Note, c.wantPart) || !strings.Contains(f.Note, "surface was captured instead") {
				t.Errorf("note = %q; want the reason %q and what happened", f.Note, c.wantPart)
			}
		})
	}
}

func TestCaptureFrameNoCaptureAtAllIsAnError(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	fakeDeviceShot(t, nil, errors.New("offline"))
	cl := &kbClient{err: errors.New("agent is gone")}
	if _, err := captureFrame(context.Background(), cl, emuDC(), "x", shotWant{use: useEvidence}); err == nil || !strings.Contains(err.Error(), "agent is gone") {
		t.Fatalf("err = %v; want the agent's error when neither capture works", err)
	}
	if _, err := captureFrame(context.Background(), cl, emuDC(), "x", shotWant{use: useEvidence}); err == nil || !strings.Contains(err.Error(), "the device capture failed (offline)") {
		t.Fatalf("err = %v; want the device capture's reason in the error when both fail", err)
	}
	if _, err := captureFrame(context.Background(), nil, nil, "x", shotWant{use: useEvidence}); err == nil {
		t.Fatal("no client and no device: want an error, not a panic")
	}
}

func TestCaptureFrameSurfaceSaysWhenTheKeyboardIsUp(t *testing.T) {
	for _, c := range []struct {
		name     string
		mode     string
		dc       *DeviceContext
		inset    float64
		wantNote string // part of the note, "" for none
	}{
		{"no keyboard", "app", simDC(), 0, ""},
		{"keyboard up, surface only by setting", "app", simDC(), 291, "keyboard (about 291 logical pixels high)"},
		{"keyboard up, physical iPhone", "auto", &DeviceContext{Platform: device.PlatformIOS, IsPhysical: true}, 336, "not in this picture"},
		{"keyboard up, cloud run", "auto", nil, 300, "--screenshot-source device"},
	} {
		t.Run(c.name, func(t *testing.T) {
			inTempDir(t)
			setMode(t, c.mode)
			n := fakeDeviceShot(t, nil, errors.New("must not be called"))
			cl := &kbClient{path: "/tmp/s.png", inset: c.inset}
			f, err := captureFrame(context.Background(), cl, c.dc, "x", shotWant{use: useEvidence})
			if err != nil {
				t.Fatal(err)
			}
			if f.Source != ShotSourceApp || *n != 0 {
				t.Fatalf("frame %+v, device captures %d; want the surface only", f, *n)
			}
			if c.wantNote == "" && f.Note != "" {
				t.Errorf("note = %q; want none", f.Note)
			}
			if c.wantNote != "" && !strings.Contains(f.Note, c.wantNote) {
				t.Errorf("note = %q; want it to contain %q", f.Note, c.wantNote)
			}
		})
	}
}

func TestCaptureFrameAnOldClientStillWorks(t *testing.T) {
	// A client that does not report the keyboard (the interface of before FP-278) is taken through Screenshot.
	inTempDir(t)
	setMode(t, "app")
	rec := &shotRecorder{}
	f, err := captureFrame(context.Background(), rec, nil, "old", shotWant{use: useEvidence})
	if err != nil || f.Source != ShotSourceApp || len(rec.names) != 1 || rec.names[0] != "old" {
		t.Fatalf("frame %+v, err %v, calls %v", f, err, rec.names)
	}
}

func TestDeviceScreenRefusesAnIdThatIsNotOne(t *testing.T) {
	// The id goes to xcrun and adb as an argument: a value that looks like a flag, or has a space or a path, is refused before any program runs.
	ctx := context.Background()
	for _, id := range []string{"", "--help", "-s", "a b", "../../x", "C46137B2-1811-4C9C-AB77-1F9E2B7C13BA; id"} {
		if _, err := realDeviceScreenPNG(ctx, &DeviceContext{Platform: device.PlatformIOS, Serial: id}); err == nil || !strings.Contains(err.Error(), "not a simulator id") {
			t.Errorf("ios id %q: err = %v", id, err)
		}
	}
	for _, id := range []string{"", "-e", "--help", "emu lator", "a;b"} {
		if _, err := realDeviceScreenPNG(ctx, &DeviceContext{Platform: device.PlatformAndroid, Serial: id}); err == nil || !strings.Contains(err.Error(), "not an adb serial") {
			t.Errorf("android serial %q: err = %v", id, err)
		}
	}
	if _, err := realDeviceScreenPNG(ctx, &DeviceContext{Platform: device.PlatformAndroid, Serial: "emulator-5554"}); err == nil {
		t.Error("an Android context without an adb manager: want an error, not a panic")
	}
}

// compareExec is an executor with a comparator in dir, a surface client and a fake device screen.
func compareExec(t *testing.T, dc *DeviceContext, cl *kbClient) (*Executor, *visual.Comparator) {
	t.Helper()
	cmp := visual.NewComparatorWithConfig(t.TempDir(), 0.5, 0)
	e := NewExecutor(cl, dc, nil, time.Second, false)
	e.SetVisual(cmp)
	return e, cmp
}

func compareStep(e *Executor, name string) error {
	return e.runStep(context.Background(), parser.ActionStep{Verb: parser.VerbCompareShot, Name: name, Line: 1})
}

func writeSurfacePNG(t *testing.T, dir string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, "surface.png")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCompareShotWantTable(t *testing.T) {
	surface := pngOf(t, 20, 40, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true)
	for _, c := range []struct {
		name      string
		mode      string
		baseline  string // "", "app" (a baseline with no metadata file) or "device"
		sel       bool
		wantErr   string // part of the error, "" for none
		wantPin   string // the source the capture must have, "" when not pinned
		wantNoPin bool
	}{
		{"no baseline, auto: the surface, nothing pinned", "auto", "", false, "", "", true},
		{"no baseline, device: nothing pinned (a first run records the device screen)", "device", "", false, "", "", true},
		{"a legacy baseline under auto stays the surface", "auto", "app", false, "", "app", false},
		{"a legacy baseline under app stays the surface", "app", "app", false, "", "app", false},
		{"a legacy baseline under device asks for a new baseline", "device", "app", false, "recorded from the app surface, but this run asks for the device screen", "", false},
		{"a device baseline under auto stays the device screen", "auto", "device", false, "", "device", false},
		{"a device baseline under device is the device screen", "device", "device", false, "", "device", false},
		{"a device baseline under app asks for a new baseline", "app", "device", false, "recorded from the device screen, but this run asks for the app surface", "", false},
		{"a device baseline with of <selector> cannot be a crop", "auto", "device", true, "compares a crop of the app surface", "", false},
		{"a legacy baseline with of <selector> is fine under device (the crop is the surface)", "device", "app", true, "", "app", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			inTempDir(t)
			setMode(t, c.mode)
			cl := &kbClient{path: writeSurfacePNG(t, t.TempDir(), surface)}
			e, cmp := compareExec(t, nil, cl)
			if c.baseline != "" {
				if err := os.MkdirAll(cmp.BaselineDir, 0o755); err != nil {
					t.Fatal(err)
				}
				p := filepath.Join(cmp.BaselineDir, "home.png")
				if err := os.WriteFile(p, surface, 0o644); err != nil {
					t.Fatal(err)
				}
				if c.baseline == "device" {
					if err := os.WriteFile(p+".meta.json", []byte(`{"source":"device"}`), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			a := parser.ActionStep{Verb: parser.VerbCompareShot, Name: "home", Line: 1}
			if c.sel {
				a.Sel = &parser.Selector{Kind: parser.SelectorText, Text: "Card"}
			}
			want, err := e.compareShotWant(a, visual.Options{})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v; want it to contain %q", err, c.wantErr)
				}
				if !strings.Contains(err.Error(), "delete the baseline") {
					t.Errorf("err = %q; want it to say how to switch (delete the baseline)", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.wantNoPin && (want.pinned || want.source != "") {
				t.Errorf("want = %+v; want nothing pinned", want)
			}
			if !c.wantNoPin && (!want.pinned || want.source != c.wantPin) {
				t.Errorf("want = %+v; want pinned to %q", want, c.wantPin)
			}
		})
	}
}

// The whole step: a device baseline is recorded with its metadata, compared with the device screen, and not with the surface.
func TestCompareScreenshotStepKeepsTheBaselineKind(t *testing.T) {
	inTempDir(t)
	setMode(t, "device")
	screenA := pngOf(t, 30, 60, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true)
	screenB := pngOf(t, 30, 60, color.RGBA{R: 10, G: 10, B: 90, A: 255}, true)
	surface := pngOf(t, 24, 40, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true)
	cl := &kbClient{path: writeSurfacePNG(t, t.TempDir(), surface)}
	e, cmp := compareExec(t, simDC(), cl)

	// First run under --screenshot-source device records a device baseline and its metadata.
	n := fakeDeviceShot(t, screenA, nil)
	if err := compareStep(e, "home"); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if src, ok, _ := cmp.BaselineSource("home", visual.Options{}); !ok || src != "device" {
		t.Fatalf("baseline source = %q, exists %v; want device", src, ok)
	}
	if cl.surface != 0 {
		t.Errorf("the surface was captured %d times for a device baseline", cl.surface)
	}

	// The same screen again passes, and under auto too (the baseline is the kind that is taken).
	setMode(t, "auto")
	if err := compareStep(e, "home"); err != nil {
		t.Fatalf("second run under auto: %v", err)
	}
	if *n != 2 || cl.surface != 0 {
		t.Errorf("device captures %d, surface %d; want 2 and 0", *n, cl.surface)
	}

	// Another screen fails as a visual regression, as before.
	fakeDeviceShot(t, screenB, nil)
	if err := compareStep(e, "home"); err == nil || !strings.Contains(err.Error(), "visual regression") {
		t.Fatalf("a different screen: err = %v; want a visual regression", err)
	}

	// Asking for the surface against a device baseline says how to switch and does not capture anything.
	setMode(t, "app")
	before := cl.surface
	err := compareStep(e, "home")
	if err == nil || !strings.Contains(err.Error(), "recorded from the device screen") || !strings.Contains(err.Error(), "delete the baseline") {
		t.Fatalf("app against a device baseline: err = %v", err)
	}
	if cl.surface != before {
		t.Error("the step captured before it refused")
	}

	// A device baseline on a run that can only capture the surface (a physical iPhone, a cloud run) fails, it does not compare unlike pictures.
	setMode(t, "auto")
	e2 := NewExecutor(cl, nil, nil, time.Second, false)
	e2.SetVisual(cmp)
	err = compareStep(e2, "home")
	if err == nil || !strings.Contains(err.Error(), "could only capture the app surface") {
		t.Fatalf("device baseline in a cloud run: err = %v", err)
	}

	// The device capture failing for a device baseline also fails the step (the surface fallback would mismatch).
	fakeDeviceShot(t, nil, errors.New("simctl io screenshot: Invalid device state"))
	err = compareStep(e, "home")
	if err == nil || !strings.Contains(err.Error(), "could only capture the app surface") || !strings.Contains(err.Error(), "Invalid device state") {
		t.Fatalf("device capture failure against a device baseline: err = %v", err)
	}
}

// A baseline recorded before FP-278 (a PNG with no metadata) keeps being compared with the surface under the default setting, and a switch is explicit.
func TestCompareScreenshotStepLegacyBaselineUnchanged(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	surface := pngOf(t, 24, 40, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true)
	cl := &kbClient{path: writeSurfacePNG(t, t.TempDir(), surface)}
	e, cmp := compareExec(t, simDC(), cl)
	n := fakeDeviceShot(t, pngOf(t, 30, 60, color.RGBA{R: 1, G: 2, B: 3, A: 255}, true), nil)
	if err := os.MkdirAll(cmp.BaselineDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmp.BaselineDir, "home.png"), surface, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := compareStep(e, "home"); err != nil {
		t.Fatalf("a legacy baseline under auto on a simulator: %v", err)
	}
	if *n != 0 || cl.surface != 1 {
		t.Errorf("device captures %d, surface %d; want the surface only", *n, cl.surface)
	}
	setMode(t, "device")
	err := compareStep(e, "home")
	if err == nil || !strings.Contains(err.Error(), "recorded from the app surface") || !strings.Contains(err.Error(), ".meta.json") {
		t.Fatalf("legacy baseline under device: err = %v; want the switch explained", err)
	}
	// After the baseline is deleted the step records the device screen.
	_ = os.Remove(filepath.Join(cmp.BaselineDir, "home.png"))
	if err := compareStep(e, "home"); err != nil {
		t.Fatal(err)
	}
	if src, _, _ := cmp.BaselineSource("home", visual.Options{}); src != "device" {
		t.Errorf("re-recorded baseline source = %q; want device", src)
	}
}

func TestTakeScreenshotStepRecordsTheFrame(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	fakeDeviceShot(t, pngOf(t, 30, 60, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true), nil)
	cl := &kbClient{path: "/tmp/surface.png"}
	e := NewExecutor(cl, simDC(), nil, time.Second, false)
	if err := e.runStep(context.Background(), parser.ActionStep{Verb: parser.VerbTakeShot, Name: "kb", Line: 1}); err != nil {
		t.Fatal(err)
	}
	if len(e.Frames()) != 1 || e.Frames()[0].Source != ShotSourceDevice {
		t.Fatalf("frames = %+v; want one device frame", e.Frames())
	}
	if arts := e.Artifacts(); len(arts) != 1 || arts[0] != e.Frames()[0].Path {
		t.Errorf("artifacts = %v; want the frame's file", arts)
	}
	// "of <selector>" crops in the surface's coordinates, so it takes the surface even though the device screen is the default.
	n := 0
	old := deviceScreenPNG
	deviceScreenPNG = func(context.Context, *DeviceContext) ([]byte, error) {
		n++
		return nil, errors.New("must not be called")
	}
	t.Cleanup(func() { deviceScreenPNG = old })
	cl2 := &kbClient{path: writeSurfacePNG(t, t.TempDir(), pngOf(t, 24, 40, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true))}
	cl2.fakeAIClient.bounds = probelink.BoundsResult{X: 2, Y: 2, Width: 10, Height: 10}
	cl2.fakeAIClient.viewW, cl2.fakeAIClient.viewH = 24, 40 // the 24x40 picture is at a ratio of 1
	e2 := NewExecutor(cl2, simDC(), nil, time.Second, false)
	step := parser.ActionStep{Verb: parser.VerbTakeShot, Name: "crop", Line: 1, Sel: &parser.Selector{Kind: parser.SelectorText, Text: "Card"}}
	if err := e2.runStep(context.Background(), step); err != nil {
		t.Fatal(err)
	}
	if n != 0 || cl2.surface != 1 {
		t.Errorf("device captures %d, surface %d; want the surface for a crop", n, cl2.surface)
	}
}

func TestFrameLineSaysWhatThePictureShows(t *testing.T) {
	d := frameLine(Frame{Path: "/x/y/kb_1.png", Source: ShotSourceDevice})
	if !strings.Contains(d, "kb_1.png: the device screen") || strings.Contains(d, "/x/y") {
		t.Errorf("device line = %q", d)
	}
	a := frameLine(Frame{Path: "/x/y/kb_1.png", Source: ShotSourceApp, Note: keyboardNote(300)})
	if !strings.Contains(a, "the app surface only") || !strings.Contains(a, "keyboard") {
		t.Errorf("surface line = %q", a)
	}
	if !strings.Contains(d, frameMark) || !strings.Contains(a, frameMark) {
		t.Error("the mark the MCP tool looks for is missing")
	}
}

// The failure frame of a failed test is the device screen on a simulator, and the note is printed with it and kept for the reports.
func TestFailureFrameIsTheDeviceScreen(t *testing.T) {
	for _, c := range []struct {
		name       string
		mode       string
		dc         *DeviceContext
		deviceErr  error
		inset      float64
		wantSource string
		wantNote   string
	}{
		{"simulator, auto", "auto", simDC(), nil, 0, ShotSourceDevice, ""},
		{"emulator, auto", "auto", emuDC(), nil, 0, ShotSourceDevice, ""},
		{"surface asked for, keyboard up", "app", simDC(), nil, 300, ShotSourceApp, "keyboard"},
		{"cloud run (no device context), keyboard up", "auto", nil, nil, 250, ShotSourceApp, "not in this picture"},
		{"device capture fails, the frame is still made", "auto", simDC(), errors.New("Invalid device state"), 0, ShotSourceApp, "Invalid device state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			inTempDir(t)
			setMode(t, c.mode)
			fakeDeviceShot(t, pngOf(t, 30, 60, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true), c.deviceErr)
			cl := &kbClient{path: "/tmp/surface.png", inset: c.inset}
			exec := NewExecutor(cl, c.dc, nil, time.Second, false)
			var out bytes.Buffer
			old := cleanupOut
			cleanupOut = &out
			t.Cleanup(func() { cleanupOut = old })
			r := &Runner{deviceCtx: c.dc}
			r.finishAttempt(context.Background(), exec, &parser.Program{}, parser.TestDef{Name: "login fails"}, errors.New("boom"), cl, nil)
			if len(exec.Frames()) != 1 {
				t.Fatalf("frames = %+v; want one failure frame\n%s", exec.Frames(), out.String())
			}
			f := exec.Frames()[0]
			if f.Source != c.wantSource {
				t.Errorf("source = %q; want %q", f.Source, c.wantSource)
			}
			if c.wantSource == ShotSourceDevice && !strings.Contains(filepath.Base(f.Path), "failure_login_fails_") {
				t.Errorf("file %q is not named after the test", f.Path)
			}
			if c.wantNote == "" && f.Note != "" {
				t.Errorf("note = %q; want none", f.Note)
			}
			if c.wantNote != "" && (!strings.Contains(f.Note, c.wantNote) || !strings.Contains(out.String(), c.wantNote)) {
				t.Errorf("note %q / output %q; want %q in both", f.Note, out.String(), c.wantNote)
			}
			if !strings.Contains(out.String(), "failure screenshot saved: "+f.Path) {
				t.Errorf("output lacks the saved line:\n%s", out.String())
			}
		})
	}
}

// A passing test takes no failure frame.
func TestNoFailureFrameWhenTheTestPassed(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	n := fakeDeviceShot(t, nil, errors.New("must not be called"))
	cl := &kbClient{path: "/tmp/surface.png"}
	exec := NewExecutor(cl, simDC(), nil, time.Second, false)
	r := &Runner{deviceCtx: simDC()}
	r.finishAttempt(context.Background(), exec, &parser.Program{}, parser.TestDef{Name: "ok"}, nil, cl, nil)
	if *n != 0 || cl.surface != 0 || len(exec.Frames()) != 0 {
		t.Errorf("device %d, surface %d, frames %v; want nothing", *n, cl.surface, exec.Frames())
	}
}

// shotEvents makes the fake device capture add "shot" to the client's events, so a test sees what the picture waited for.
func shotEvents(t *testing.T, cl *kbClient) {
	t.Helper()
	old := deviceScreenPNG
	data := pngOf(t, 30, 60, color.RGBA{R: 240, G: 240, B: 250, A: 255}, true)
	deviceScreenPNG = func(ctx context.Context, dc *DeviceContext) ([]byte, error) {
		cl.events = append(cl.events, "shot")
		return data, nil
	}
	t.Cleanup(func() { deviceScreenPNG = old })
}

// The settled call of the agent misses a radio's dot and an ink ripple (they run on tickers it does not track): the wait for animations follows it, and the
// picture is taken after both.
func TestDevicePictureWaitsForSettledThenAnimations(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	cl := &kbClient{path: "/never/used.png"}
	shotEvents(t, cl)
	if _, err := captureFrame(context.Background(), cl, simDC(), "anim", shotWant{use: useEvidence}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cl.events, ","); got != "settled,animations,shot" {
		t.Errorf("order = %s, want settled,animations,shot", got)
	}
	if cl.waitKind != "animations" || cl.waitTimeout != animationBound.Seconds() {
		t.Errorf("the second wait asked for %q with a timeout of %v s; want animations and %v s", cl.waitKind, cl.waitTimeout, animationBound.Seconds())
	}
}

// An agent that errors on either wait (an older agent that does not know the wait for animations) does not stop the picture, and the second wait is still tried
// when only the first failed.
func TestDevicePictureIsTakenWhenAWaitFails(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	for _, c := range []struct {
		name       string
		settledErr error
		waitErr    error
	}{
		{"the settled call fails", errors.New("settled: boom"), nil},
		{"the animations wait fails", nil, errors.New("unknown wait kind")},
		{"both fail", errors.New("settled: boom"), errors.New("unknown wait kind")},
	} {
		t.Run(c.name, func(t *testing.T) {
			cl := &kbClient{path: "/never/used.png", settledErr: c.settledErr, waitErr: c.waitErr}
			shotEvents(t, cl)
			f, err := captureFrame(context.Background(), cl, simDC(), "anim", shotWant{use: useEvidence})
			if err != nil || f.Source != ShotSourceDevice {
				t.Fatalf("frame = %+v, err = %v; want the device picture", f, err)
			}
			if got := strings.Join(cl.events, ","); got != "settled,animations,shot" {
				t.Errorf("order = %s, want settled,animations,shot", got)
			}
		})
	}
}

// An agent that does not answer the first wait spends the one bound: the picture comes after at most that bound, and no second wait is sent.
func TestDevicePictureTakesNoSecondWaitOnceTheBoundIsSpent(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	cl := &kbClient{path: "/never/used.png", block: true}
	shotEvents(t, cl)
	start := time.Now()
	if _, err := captureFrame(context.Background(), cl, simDC(), "anim", shotWant{use: useEvidence}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > settleBound+2*time.Second {
		t.Errorf("the picture took %v; want about the bound of %v", d, settleBound)
	}
	if got := strings.Join(cl.events, ","); got != "settled,shot" {
		t.Errorf("order = %s, want settled,shot (no animations wait after the bound)", got)
	}
}

// Both waits share one bound: a first wait that takes 2 s leaves 1 s for the second, so a screen that never stops animating costs the bound, not the bound
// plus the second wait's own time.
func TestDevicePictureWaitsShareOneBound(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	cl := &kbClient{path: "/never/used.png", settledDelay: 2 * time.Second, blockWait: true}
	shotEvents(t, cl)
	start := time.Now()
	if _, err := captureFrame(context.Background(), cl, simDC(), "anim", shotWant{use: useEvidence}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > settleBound+time.Second {
		t.Errorf("the picture took %v; want about %v (one bound for both waits)", d, settleBound)
	}
	if got := strings.Join(cl.events, ","); got != "settled,animations,shot" {
		t.Errorf("order = %s, want settled,animations,shot", got)
	}
}

// A client with no wait at all (a nil client, or a double that panics) does not take the run down.
func TestSettleSurvivesAClientThatPanics(t *testing.T) {
	settle(context.Background(), nil)
	settle(context.Background(), panicWaitClient{})
}

type panicWaitClient struct{ probelink.ProbeClient }
