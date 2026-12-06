package probelink

import (
	"context"
	"encoding/json"
	"errors"
	"math"
)

// ScreenshotBytesProvider is implemented by clients that can return one screenshot without writing it to the
// host's disk. Streaming callers (Studio's live view) need it: Screenshot saves every capture under
// reports/screenshots, which grows without bound at several frames a second.
type ScreenshotBytesProvider interface {
	ScreenshotBytes(ctx context.Context, name string) ([]byte, error)
}

// ErrNoInlineScreenshot is returned when the agent answered without the image data (an agent that predates
// inline screenshots, or a failed encode).
var ErrNoInlineScreenshot = errors.New("the agent did not return screenshot data")

type screenshotParams struct {
	Name string `json:"name"`
	// Inline asks the agent to return the PNG in the answer only and delete its own temporary copy. Agents that do
	// not know the field ignore it and behave as before.
	Inline bool `json:"inline,omitempty"`
}

func decodeInlineScreenshot(raw json.RawMessage) ([]byte, error) {
	var result ScreenshotResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if result.Data == "" {
		return nil, ErrNoInlineScreenshot
	}
	decoded, err := base64Decode(result.Data)
	if err != nil {
		return nil, err
	}
	if len(decoded) == 0 {
		return nil, ErrNoInlineScreenshot
	}
	return decoded, nil
}

// ScreenshotBytes returns one PNG and writes nothing on the host.
func (c *Client) ScreenshotBytes(ctx context.Context, name string) ([]byte, error) {
	raw, err := c.Call(ctx, MethodScreenshot, screenshotParams{Name: name, Inline: true})
	if err != nil {
		return nil, err
	}
	return decodeInlineScreenshot(raw)
}

// ScreenshotBytes returns one PNG and writes nothing on the host.
func (c *HTTPClient) ScreenshotBytes(ctx context.Context, name string) ([]byte, error) {
	raw, err := c.Call(ctx, MethodScreenshot, screenshotParams{Name: name, Inline: true})
	if err != nil {
		return nil, err
	}
	return decodeInlineScreenshot(raw)
}

// ScreenshotBytes returns one PNG from any client. A client that implements ScreenshotBytesProvider is asked
// directly (nothing is written on the host); for any other client it falls back to Screenshot and ReadFile, which
// does write a file.
func ScreenshotBytes(ctx context.Context, c ProbeClient, name string, readFile func(string) ([]byte, error)) ([]byte, error) {
	if p, ok := c.(ScreenshotBytesProvider); ok {
		return p.ScreenshotBytes(ctx, name)
	}
	path, err := c.Screenshot(ctx, name)
	if err != nil {
		return nil, err
	}
	return readFile(path)
}

// ScreenshotInfo is a saved screenshot and what the agent reported about the moment it was taken.
type ScreenshotInfo struct {
	Path string // the file on the host
	// KeyboardInset is the height of the on-screen keyboard in logical pixels, 0 when none is up or the agent does not say. The agent's capture
	// is the Flutter surface only, so a keyboard that is up is not in the picture.
	KeyboardInset float64
	// ViewWidth and ViewHeight are the Flutter view's size in logical pixels, 0 when the agent does not say (agents before 0.26.0): with the picture's
	// own size they give the scale from a widget's bounds, which are logical, to the picture's pixels (FP-307).
	ViewWidth, ViewHeight float64
}

// ScreenshotInfoProvider is implemented by clients that can say what the agent reported with a screenshot.
type ScreenshotInfoProvider interface {
	ScreenshotInfo(ctx context.Context, name string) (ScreenshotInfo, error)
}

// ScreenshotWithInfo takes the agent's screenshot of c. A client that is not a ScreenshotInfoProvider answers with the path only.
func ScreenshotWithInfo(ctx context.Context, c ProbeClient, name string) (ScreenshotInfo, error) {
	if p, ok := c.(ScreenshotInfoProvider); ok {
		return p.ScreenshotInfo(ctx, name)
	}
	path, err := c.Screenshot(ctx, name)
	return ScreenshotInfo{Path: path}, err
}

// rpcCaller is what screenshotInfo needs of a client.
type rpcCaller interface {
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
}

func screenshotInfo(ctx context.Context, c rpcCaller, name string) (ScreenshotInfo, error) {
	type params struct {
		Name string `json:"name"`
	}
	raw, err := c.Call(ctx, MethodScreenshot, params{Name: name})
	if err != nil {
		return ScreenshotInfo{}, err
	}
	var result ScreenshotResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return ScreenshotInfo{}, err
	}
	// The agent's path is never used as a host path as it is: see savedScreenshot.
	path, err := savedScreenshot(result)
	if err != nil {
		return ScreenshotInfo{}, err
	}
	inset := result.KeyboardInset
	if inset < 0 || inset != inset { // a negative or NaN value from the agent is not a height
		inset = 0
	}
	return ScreenshotInfo{Path: path, KeyboardInset: inset, ViewWidth: sizeOrZero(result.LogicalWidth), ViewHeight: sizeOrZero(result.LogicalHeight)}, nil
}

// sizeOrZero is v when it is a usable size, and 0 (not known) for a zero, negative, NaN or infinite one.
func sizeOrZero(v float64) float64 {
	if !(v > 0) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// SaveScreenshotBytes saves a PNG the host captured itself (the device's screen) in the screenshot folder under name, in a new file, and returns its
// absolute path. The name is made a file name the way an agent's path is (screenshotFileName), so it cannot choose another folder.
func SaveScreenshotBytes(name string, png []byte) (string, error) {
	return saveScreenshotFile(screenshotDir, name, png)
}
