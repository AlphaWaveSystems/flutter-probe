package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// pageClient is a client whose pictures come from a browser (a web run): it says so, and answers the capture with a fixed file.
type pageClient struct {
	kbClient
	shots int
}

func (c *pageClient) BrowserPage() bool { return true }

func (c *pageClient) ScreenshotInfo(context.Context, string) (probelink.ScreenshotInfo, error) {
	c.shots++
	return probelink.ScreenshotInfo{Path: "/tmp/page.png", ViewWidth: 1280, ViewHeight: 800, Source: ShotSourceBrowser}, nil
}

func TestCaptureFrameOfABrowserPage(t *testing.T) {
	inTempDir(t)
	for _, mode := range []string{"auto", "device", "app"} {
		setMode(t, mode)
		cl := &pageClient{}
		// a device context would send a phone run to adb or simctl: a web run never takes the device path, whatever the setting says
		f, err := captureFrame(context.Background(), cl, simDC(), "page", shotWant{use: useEvidence})
		if err != nil {
			t.Fatalf("mode %s: %v", mode, err)
		}
		if f.Source != ShotSourceBrowser || f.Path != "/tmp/page.png" || f.Note != "" || f.ViewWidth != 1280 || f.ViewHeight != 800 {
			t.Errorf("mode %s: frame = %+v", mode, f)
		}
		if cl.shots != 1 {
			t.Errorf("mode %s: %d captures, want 1", mode, cl.shots)
		}
	}
}

func TestCaptureFrameOfABrowserPageRefusesWhatItCannotDo(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	cl := &pageClient{}
	if _, err := captureFrame(context.Background(), cl, nil, "x", shotWant{use: useCompare}); err == nil || !strings.Contains(err.Error(), "not supported in a web run") {
		t.Errorf("compare: err = %v", err)
	}
	if _, err := captureFrame(context.Background(), cl, nil, "x", shotWant{use: useEvidence, surfaceOnly: true}); err == nil || !strings.Contains(err.Error(), "of <selector>") {
		t.Errorf("crop: err = %v", err)
	}
	if cl.shots != 0 {
		t.Errorf("a refused step still took %d pictures", cl.shots)
	}
}

func TestFrameLineSaysBrowserPage(t *testing.T) {
	line := frameLine(Frame{Path: "/r/shot.png", Source: ShotSourceBrowser})
	if !strings.Contains(line, "the browser page") || strings.Contains(line, "app surface") {
		t.Errorf("line = %q", line)
	}
	if sourceName(ShotSourceBrowser) != "browser page" {
		t.Errorf("sourceName = %q", sourceName(ShotSourceBrowser))
	}
}

// The step reports the refusal once, in its own words, not wrapped in "take screenshot failed".
func TestCompareScreenshotStepInAWebRunSaysItsRefusalOnce(t *testing.T) {
	inTempDir(t)
	setMode(t, "auto")
	cl := &pageClient{}
	e := NewExecutor(cl, nil, nil, 5*time.Second, false)
	err := e.runStep(context.Background(), parseShotStep(t, `compare screenshot "home"`))
	if err == nil {
		t.Fatal("compare screenshot passed in a web run")
	}
	if !errors.Is(err, errCompareInWeb) || !strings.HasSuffix(err.Error(), ": "+errCompareInWeb.Error()) {
		t.Errorf("err = %q, want it to end with %q", err, errCompareInWeb)
	}
	if strings.Count(err.Error(), "compare screenshot") != 1 || strings.Contains(err.Error(), "take screenshot failed") {
		t.Errorf("the refusal is repeated or wrapped: %q", err)
	}
	if cl.shots != 0 {
		t.Errorf("%d pictures were taken", cl.shots)
	}
}
