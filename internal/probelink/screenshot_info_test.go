package probelink

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FP-278: the screenshot answer carries the keyboard height; a saved host capture is named and placed like the agent's.

func TestScreenshotInfoReadsTheKeyboardHeight(t *testing.T) {
	t.Chdir(t.TempDir())
	data := base64.StdEncoding.EncodeToString([]byte("PNGDATA"))
	for _, c := range []struct {
		name   string
		result string
		want   float64
	}{
		{"keyboard up", `{"path":"/d/a_1.png","data":"` + data + `","keyboardInset":336.5}`, 336.5},
		{"no keyboard field (no keyboard, or an agent from before)", `{"path":"/d/a_2.png","data":"` + data + `"}`, 0},
		{"zero", `{"path":"/d/a_3.png","data":"` + data + `","keyboardInset":0}`, 0},
		{"a negative value is not a height", `{"path":"/d/a_4.png","data":"` + data + `","keyboardInset":-12}`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			cl := screenshotServer(t, c.result, nil)
			info, err := cl.ScreenshotInfo(context.Background(), "a")
			if err != nil {
				t.Fatal(err)
			}
			if info.KeyboardInset != c.want {
				t.Errorf("KeyboardInset = %v; want %v", info.KeyboardInset, c.want)
			}
			if raw, err := os.ReadFile(info.Path); err != nil || string(raw) != "PNGDATA" {
				t.Errorf("saved file %q: %q, %v", info.Path, raw, err)
			}
			// Screenshot is the same call with the path only.
			path, err := cl.Screenshot(context.Background(), "a")
			if err != nil || path == "" {
				t.Errorf("Screenshot = %q, %v", path, err)
			}
		})
	}
}

func TestScreenshotWithInfoOnAClientWithoutIt(t *testing.T) {
	t.Chdir(t.TempDir())
	data := base64.StdEncoding.EncodeToString([]byte("PNGDATA"))
	cl := screenshotServer(t, `{"path":"/d/a_1.png","data":"`+data+`","keyboardInset":300}`, nil)
	// A wrapper that hides ScreenshotInfo: only the ProbeClient methods are reachable.
	var plain ProbeClient = struct{ ProbeClient }{cl}
	info, err := ScreenshotWithInfo(context.Background(), plain, "a")
	if err != nil || info.Path == "" || info.KeyboardInset != 0 {
		t.Errorf("info = %+v, err = %v; want the path and no keyboard height", info, err)
	}
	info, err = ScreenshotWithInfo(context.Background(), cl, "a")
	if err != nil || info.KeyboardInset != 300 {
		t.Errorf("info = %+v, err = %v; want the keyboard height from a client that has it", info, err)
	}
}

func TestSaveScreenshotBytesStaysInTheScreenshotFolder(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range []string{"kb_1.png", "../escape.png", "/etc/passwd", `..\win.png`, "", "CON.png", "a\x00b.png"} {
		p, err := SaveScreenshotBytes(name, []byte("x"))
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		rel, err := filepath.Rel(filepath.Join(dir, "reports", "screenshots"), p)
		resolved, _ := filepath.EvalSymlinks(filepath.Dir(p))
		wantDir, _ := filepath.EvalSymlinks(filepath.Join(dir, "reports", "screenshots"))
		if resolved != wantDir || strings.HasPrefix(rel, "..") || err != nil {
			t.Errorf("%q was saved at %q, outside the screenshot folder", name, p)
		}
	}
	// the same name twice does not overwrite
	a, _ := SaveScreenshotBytes("same.png", []byte("1"))
	b, _ := SaveScreenshotBytes("same.png", []byte("2"))
	if a == b {
		t.Error("a second capture of the same name overwrote the first")
	}
}
