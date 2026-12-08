package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-322: Studio's automation interface (the MCP studio_screenshot tool and the AI session behind it) gets the picture with the ai.redact widgets of the
// open workspace blacked out, or no picture. The device view of the Studio window is not this and stays as it was.

// redactShotClient is an agent with a 300x600 picture of a 100x200 view (a ratio-3 phone), blue, and one widget at (10, 20) of 30x10 logical pixels.
type redactShotClient struct {
	probelink.ProbeClient
	boundsErr error
	viewW     float64
	raw       []byte
	private   []string
}

func (c *redactShotClient) shot() []byte {
	if c.raw != nil {
		return c.raw
	}
	img := image.NewRGBA(image.Rect(0, 0, 300, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 300; x++ {
			img.Set(x, y, color.RGBA{B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func (c *redactShotClient) ScreenshotBytes(ctx context.Context, name string) ([]byte, error) {
	return c.shot(), nil
}

func (c *redactShotClient) ScreenshotInfoPrivate(ctx context.Context, name, dir string) (probelink.ScreenshotInfo, error) {
	p := filepath.Join(dir, name+".png")
	c.private = append(c.private, dir)
	if err := os.WriteFile(p, c.shot(), 0o600); err != nil {
		return probelink.ScreenshotInfo{}, err
	}
	return probelink.ScreenshotInfo{Path: p, ViewWidth: c.viewW, ViewHeight: 200}, nil
}

func (c *redactShotClient) SelectorBounds(ctx context.Context, sel probelink.SelectorParam) (probelink.BoundsResult, error) {
	if c.boundsErr != nil {
		return probelink.BoundsResult{}, c.boundsErr
	}
	return probelink.BoundsResult{X: 10, Y: 20, Width: 30, Height: 10}, nil
}

func (c *redactShotClient) See(ctx context.Context, p probelink.SeeParams) error { return nil }

// shotApp is an App connected to client, with a workspace whose probe.yaml is yaml ("" for none).
func shotApp(t *testing.T, client probelink.ProbeClient, yaml string) *App {
	t.Helper()
	ws := t.TempDir()
	if yaml != "" {
		if err := os.WriteFile(filepath.Join(ws, "probe.yaml"), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &App{ctx: context.Background(), workspace: ws}
	a.conn = &connection{client: client}
	return a
}

const redactYAML = "ai:\n  redact:\n    - selector: \"#card_number\"\n"

func decodeShot(t *testing.T, b64 string) image.Image {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func isShotColour(c color.Color, want color.RGBA) bool {
	r, g, b, a := c.RGBA()
	return uint8(r>>8) == want.R && uint8(g>>8) == want.G && uint8(b>>8) == want.B && uint8(a>>8) == want.A
}

// The widget's box (10,20 30x10 logical, so 30,60 90x30 in the picture's pixels) is black in what the automation interface returns, and the rest is not.
func TestAutomationScreenshotIsRedactedWithTheWorkspacesRules(t *testing.T) {
	client := &redactShotClient{viewW: 100}
	a := shotApp(t, client, redactYAML)
	srv := &automationServer{backend: a}
	res, err := srv.call("screenshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	img := decodeShot(t, res.(string))
	black, blue := color.RGBA{A: 255}, color.RGBA{B: 255, A: 255}
	for _, p := range []image.Point{{30, 60}, {119, 89}, {75, 75}} {
		if !isShotColour(img.At(p.X, p.Y), black) {
			t.Errorf("pixel %v of the widget was returned un-redacted", p)
		}
	}
	for _, p := range []image.Point{{29, 60}, {120, 89}, {75, 90}, {0, 0}, {299, 599}} {
		if !isShotColour(img.At(p.X, p.Y), blue) {
			t.Errorf("pixel %v outside the widget is not left alone", p)
		}
	}
	for _, d := range client.private {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("the private folder %s of the unredacted capture was left", d)
		}
	}
}

// A rule that cannot be resolved, a probe.yaml that cannot be read and an agent that does not say the size of the screen each give no picture.
func TestAutomationScreenshotFailsClosed(t *testing.T) {
	cases := []struct {
		name   string
		client *redactShotClient
		yaml   string
		want   string
	}{
		{"the agent cannot measure the widget", &redactShotClient{viewW: 100, boundsErr: errors.New("agent is busy")}, redactYAML, "agent is busy"},
		{"the agent does not say the size of the screen", &redactShotClient{viewW: 0}, redactYAML, "probe_agent"},
		{"probe.yaml cannot be read", &redactShotClient{viewW: 100}, "ai: [this is not\n", "probe.yaml cannot be read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := (&automationServer{backend: shotApp(t, c.client, c.yaml)}).call("screenshot", nil)
			if err == nil {
				t.Fatalf("a picture came back: %v", res)
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "not returned to the AI session") {
				t.Errorf("err = %v, want %q and the words that say nothing was returned", err, c.want)
			}
		})
	}
}

// Without ai.redact rules (no probe.yaml, or one without them) the picture is the agent's, as before, and no redaction is attempted.
func TestAutomationScreenshotWithoutRulesIsTheAgentsPicture(t *testing.T) {
	for name, yaml := range map[string]string{"no probe.yaml": "", "a probe.yaml without rules": "ai:\n  provider: none\n"} {
		t.Run(name, func(t *testing.T) {
			client := &redactShotClient{viewW: 0, boundsErr: errors.New("must not be asked")}
			res, err := (&automationServer{backend: shotApp(t, client, yaml)}).call("screenshot", nil)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := base64.StdEncoding.DecodeString(res.(string)); !bytes.Equal(got, client.shot()) {
				t.Error("the picture is not the agent's own")
			}
			if len(client.private) != 0 {
				t.Error("a private capture was made without rules")
			}
		})
	}
}
