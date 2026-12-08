package runner

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/redact"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// FP-322: one redaction for every picture that leaves for an AI. The AI steps (`see ... with ai`, `read ... with ai`, --analyze) of FP-314 and the
// pictures the MCP take_screenshot tool and Studio's automation interface hand to the AI session that calls them all go through shotRedactor.capture:
// the agent's picture of the Flutter surface is taken into a private folder, every widget the ai.redact rules select is covered, and a picture is
// returned only when every rule could be resolved. Otherwise nothing is returned (fail closed), whatever the exit.

// redactMoreThanOne is what a redaction says when a selector matches several widgets and the agent reports only the first.
const redactMoreThanOne = "this probe_agent reports the box of the first match only, so a selector that matches several widgets cannot be redacted; update probe_agent to 0.35.0 or later to redact several matches"

// redactNotSent ends every refusal of a redaction for an AI step: the step failed and no provider saw the picture.
const redactNotSent = "the screenshot was not sent to the AI provider"

// redactNotReturned ends every refusal of a redaction for a tool that hands the picture to the AI session that called it.
const redactNotReturned = "the screenshot was not returned to the AI session"

// RedactNotReturned is redactNotReturned for the tools that read the refusal from the output of a run (the MCP take_screenshot tool).
const RedactNotReturned = redactNotReturned

var foundCountRE = regexp.MustCompile(`but found (\d+)`)

// shotRedactor is the ai.redact rules of a project and the connection to the app they are resolved on.
type shotRedactor struct {
	client probelink.ProbeClient
	rules  []config.RedactRule
	// notSent ends every refusal: what did not happen to the picture.
	notSent string
	// warn says what is not an error but is worth a look: a rule that matches nothing, a widget with no size. It is never nil.
	warn func(msg string)
}

// CaptureRedactedForSession takes the agent's picture of the Flutter surface of client and covers every widget the rules select, for a tool that hands the
// picture to the AI session that called it (the MCP take_screenshot step, Studio's automation interface). It is the same redaction as the AI steps use
// (FP-314): each box is scaled onto the picture and rounded outward, every match of a selector is covered, a rule that matches nothing is skipped with a
// warning, and a rule that cannot be resolved is an error with no picture. The unredacted capture is taken into a private folder and removed on every way
// out; nothing else is written. With no rules there is nothing to redact and the caller must not use this function. warn may be nil.
func CaptureRedactedForSession(ctx context.Context, client probelink.ProbeClient, rules []config.RedactRule, name string, warn func(msg string)) ([]byte, error) {
	if warn == nil {
		warn = func(string) {}
	}
	img, _, err := shotRedactor{client: client, rules: rules, notSent: redactNotReturned, warn: warn}.capture(ctx, name)
	return img, err
}

// capture is the redacted picture of the app's Flutter surface as PNG bytes, with what the agent said of the capture. It writes nothing that outlives the call.
func (r shotRedactor) capture(ctx context.Context, name string) ([]byte, probelink.ScreenshotInfo, error) {
	if r.client == nil {
		return nil, probelink.ScreenshotInfo{}, fmt.Errorf("capture screenshot: no connection to the app: %s", r.notSent)
	}
	dir, err := os.MkdirTemp("", "probe-redact-*")
	if err != nil {
		return nil, probelink.ScreenshotInfo{}, fmt.Errorf("capture screenshot: no private folder for the unredacted picture: %w", err)
	}
	defer os.RemoveAll(dir)
	info, err := probelink.ScreenshotPrivate(ctx, r.client, name, dir)
	if err != nil {
		return nil, probelink.ScreenshotInfo{}, fmt.Errorf("capture screenshot: %w", err)
	}
	// The picture is read through a handle on the private folder, by its name in it, so what the agent reported as the path cannot lead outside it.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, probelink.ScreenshotInfo{}, fmt.Errorf("read screenshot: %w", err)
	}
	defer root.Close()
	imgBytes, err := root.ReadFile(filepath.Base(info.Path))
	if err != nil {
		return nil, probelink.ScreenshotInfo{}, fmt.Errorf("read screenshot: %w", err)
	}

	// FP-307: the agent's bounds are logical pixels and the picture is physical ones, so each box is scaled onto the picture first. When the scale was
	// not known nothing is redacted reliably, so nothing is returned: the capture fails, and no AI sees the picture.
	size, err := imageSizeOf(imgBytes)
	if err != nil {
		return nil, probelink.ScreenshotInfo{}, fmt.Errorf("redact screenshot: %w", err)
	}
	var rects []image.Rectangle
	for _, rule := range r.rules {
		boxes, err := r.boxes(ctx, rule.Selector)
		if err != nil {
			return nil, probelink.ScreenshotInfo{}, err
		}
		for _, bounds := range boxes {
			rect, err := visual.PixelRect(logicalBox(bounds, Frame{ViewWidth: info.ViewWidth, ViewHeight: info.ViewHeight}), size)
			switch {
			case errors.Is(err, visual.ErrEmptyBox):
				// A widget the agent measured with no size has nothing on screen to hide, and the picture is still sent; but a match that exists is
				// never skipped without a word (the box of a match is read whole, see BoundsBox, so this is a measured zero, not a missing field).
				r.warn(fmt.Sprintf("ai.redact selector %q matched a widget with no size on the screen (%v): there is nothing of it to hide", rule.Selector, err))
				continue
			case errors.Is(err, visual.ErrNoScale):
				return nil, probelink.ScreenshotInfo{}, fmt.Errorf("redact screenshot: %s: %s", noScaleMessage, r.notSent)
			case err != nil:
				return nil, probelink.ScreenshotInfo{}, fmt.Errorf("redact screenshot %q: %w: %s", rule.Selector, err, r.notSent)
			}
			rects = append(rects, rect)
		}
	}
	imgBytes, err = redact.Redact(imgBytes, rects)
	if err != nil {
		return nil, probelink.ScreenshotInfo{}, fmt.Errorf("redact screenshot: %w", err)
	}
	return imgBytes, info, nil
}

// boxes is the box of every widget the redact selector matches when the agent is asked, in logical pixels. A picture is sent only when the
// host has established that every one of those matches is covered (FP-314):
//   - probe_agent 0.35.0 and later answers probe.selector_bounds with the count and the box of every match: all of them are covered, and when it
//     reports more matches than boxes (a match it could not measure, or more than its cap) the step fails.
//   - An older agent answers with the first match only, so the host asks `see` for exactly one (the agent's own count check, which every released
//     agent has): one match is covered; more than one fails, with the remedy; an answer the host cannot read fails.
//   - "Widget not found" alone is not believed. An agent before 0.35.0 gives that answer for a first match with no box of its own (a sliver),
//     a widget that is on the screen. So the host confirms it with the same count check: only a count of zero is "nothing to hide", and the rule
//     is skipped with a line that says so, because a typo looks the same. Any other count, or an answer it cannot read, fails.
func (r shotRedactor) boxes(ctx context.Context, selector string) ([]probelink.BoundsResult, error) {
	sel := toSelectorParam(redactSelector(selector))
	res, err := r.client.SelectorBounds(ctx, sel)
	if err != nil {
		var rpcErr *probelink.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != probelink.CodeWidgetNotFound {
			return nil, fmt.Errorf("resolve redact selector %q: %w: %s", selector, err, r.notSent)
		}
		n, countErr := r.matchCount(ctx, sel)
		switch {
		case countErr != nil:
			return nil, fmt.Errorf("redact screenshot: the agent found no box for the selector %q and the host could not confirm that it matches nothing (%v): %s", selector, countErr, r.notSent)
		case n > 0:
			return nil, fmt.Errorf("redact screenshot: the selector %q matches %d widget(s) and the agent reported no box for it (a widget with no box of its own, such as a sliver; probe_agent 0.35.0 and later measures it): %s", selector, n, r.notSent)
		}
		r.warn(fmt.Sprintf("ai.redact selector %q matches nothing on this screen: there is nothing to hide (check the selector if the widget should be here)", selector))
		return nil, nil
	}
	if res.Count > 0 || len(res.Matches) > 0 { // probe_agent 0.35.0 and later: every match
		if res.Count != len(res.Matches) {
			return nil, fmt.Errorf("redact screenshot: the selector %q matches %d widgets and the agent reported %d boxes: %s", selector, res.Count, len(res.Matches), r.notSent)
		}
		boxes := make([]probelink.BoundsResult, 0, len(res.Matches))
		for _, m := range res.Matches {
			boxes = append(boxes, probelink.BoundsResult{X: m.X, Y: m.Y, Width: m.Width, Height: m.Height})
		}
		return boxes, nil
	}
	// An older agent: is it exactly one?
	n, countErr := r.matchCount(ctx, sel)
	switch {
	case countErr != nil:
		return nil, fmt.Errorf("redact screenshot: could not tell how many widgets the selector %q matches (%v): %s", selector, countErr, r.notSent)
	case n > 1:
		return nil, fmt.Errorf("redact screenshot: the selector %q matches %d widgets: %s: %s", selector, n, redactMoreThanOne, r.notSent)
	case n == 0:
		return nil, fmt.Errorf("redact screenshot: the agent gave a box for the selector %q and then counted no match: %s", selector, r.notSent)
	}
	return []probelink.BoundsResult{{X: res.X, Y: res.Y, Width: res.Width, Height: res.Height}}, nil
}

// matchCount is how many widgets the selector matches by the agent's own count check, `see` with a count of one: no error is exactly one, and
// its failure names the number it found. Any other answer is an error: the count is not known.
func (r shotRedactor) matchCount(ctx context.Context, sel probelink.SelectorParam) (int, error) {
	seeErr := r.client.See(ctx, probelink.SeeParams{Selector: sel, Count: 1})
	if seeErr == nil {
		return 1, nil
	}
	m := foundCountRE.FindStringSubmatch(seeErr.Error())
	if m == nil {
		return 0, seeErr
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n == 1 {
		return 0, fmt.Errorf("an answer that cannot be read: %v", seeErr)
	}
	return n, nil
}

// redactedFrameNote is what the picture of a redacted `take screenshot` says it shows.
const redactedFrameNote = "the ai.redact regions of probe.yaml are blacked out, and the picture is the Flutter surface only: a keyboard, a system dialog or any other native layer is not in it"

// captureRedactedFrame is the picture of `take screenshot` when --redact-screenshots is on and probe.yaml has ai.redact rules (FP-322): the agent's picture
// of the Flutter surface with every widget the rules select covered, saved as <name>_<ms>.png in the screenshot folder, the only file this step leaves.
// The device's whole screen has native layers whose widgets the rules cannot select, so it is never used here, and asking for it is an error. Any
// failure to resolve a rule is an error and no file is written (the unredacted capture lives in a private folder and is removed).
func (e *Executor) captureRedactedFrame(ctx context.Context, name string) (Frame, error) {
	if ScreenshotSource() == ShotSourceDevice {
		return Frame{}, fmt.Errorf("take screenshot: --screenshot-source device cannot be combined with --redact-screenshots and ai.redact rules: the device's whole screen has native layers (the keyboard, system dialogs) that the rules cannot select, so it is not taken; use auto or app: %s", redactNotReturned)
	}
	r := e.redactor()
	r.notSent = redactNotReturned
	img, info, err := r.capture(ctx, name)
	if err != nil {
		return Frame{}, err
	}
	path, err := probelink.SaveScreenshotBytes(fmt.Sprintf("%s_%d.png", name, time.Now().UnixMilli()), img)
	if err != nil {
		return Frame{}, fmt.Errorf("write redacted screenshot: %w", err)
	}
	return Frame{Path: path, Source: ShotSourceApp, Note: redactedFrameNote, ViewWidth: info.ViewWidth, ViewHeight: info.ViewHeight}, nil
}
