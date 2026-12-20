package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// webPageClient is the page connection of a web run with one difference: pictures are taken by the browser (Page.captureScreenshot over the debugging
// pipe), because the agent cannot capture inside a web page and answers probe.screenshot with an error. Everything else goes to the agent unchanged.
// It is what makes `take screenshot` and the picture on a failure work on the web, with no change to the runner's steps.
type webPageClient struct {
	probelink.ProbeClient
	shot func(ctx context.Context) ([]byte, error)
	w, h int // the page size in CSS pixels: the picture's size, since the scale factor is 1
}

// BrowserPage says the pictures of this client come from the browser (see probelink.BrowserPageClient).
func (c *webPageClient) BrowserPage() bool { return true }

// Screenshot saves the browser's picture in the screenshot folder, as the agent's pictures are, and returns the path.
func (c *webPageClient) Screenshot(ctx context.Context, name string) (string, error) {
	info, err := c.ScreenshotInfo(ctx, name)
	return info.Path, err
}

// ScreenshotInfo is Screenshot with what is known about the picture: that the browser took it and how big the page is.
func (c *webPageClient) ScreenshotInfo(ctx context.Context, name string) (probelink.ScreenshotInfo, error) {
	data, err := c.ScreenshotBytes(ctx, name)
	if err != nil {
		return probelink.ScreenshotInfo{}, err
	}
	path, err := probelink.SaveScreenshotBytes(fmt.Sprintf("%s_%d.png", name, time.Now().UnixMilli()), data)
	if err != nil {
		return probelink.ScreenshotInfo{}, err
	}
	return probelink.ScreenshotInfo{Path: path, ViewWidth: float64(c.w), ViewHeight: float64(c.h), Source: runner.ShotSourceBrowser}, nil
}

// webSettleBound bounds the wait for the page to settle before a picture, the same bound a device capture uses.
const webSettleBound = 3 * time.Second

// ScreenshotBytes is the browser's picture, written nowhere. The agent's own capture on a phone first waits for the screen to settle (frames, animations,
// requests), so a picture is not taken half way through an animation; this does the same here with the agent's existing settled call, then takes the
// browser's picture. The wait is best effort: an agent that does not answer is not a reason to skip the picture.
func (c *webPageClient) ScreenshotBytes(ctx context.Context, _ string) ([]byte, error) {
	sctx, cancel := context.WithTimeout(ctx, webSettleBound)
	_ = c.ProbeClient.WaitSettled(sctx, 2*time.Second)
	cancel()
	data, err := c.shot(ctx)
	if err != nil {
		return nil, fmt.Errorf("the browser could not take the picture: %w", err)
	}
	return data, nil
}

// There is no ScreenshotInfoPrivate: a run that must redact its pictures (ai.redact with --redact-screenshots) asks for a private capture and gets
// probelink.ErrNoPrivateCapture, so nothing unredacted is written. Redaction on the web is not supported yet.
