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

// FP-307: the answer carries the view's logical size, the unit a widget's bounds are in; an agent before 0.26.0 sends none, and a value that is not a size is "not known".
func TestScreenshotInfoReadsTheViewSize(t *testing.T) {
	t.Chdir(t.TempDir())
	data := base64.StdEncoding.EncodeToString([]byte("PNGDATA"))
	for _, c := range []struct {
		name         string
		result       string
		wantW, wantH float64
	}{
		{"a phone", `{"path":"/d/a_1.png","data":"` + data + `","width":1206,"height":2622,"logicalWidth":402,"logicalHeight":874,"dpr":3}`, 402, 874},
		{"a fractional ratio", `{"path":"/d/a_2.png","data":"` + data + `","logicalWidth":411.4285714285714,"logicalHeight":914.2857142857143}`, 411.4285714285714, 914.2857142857143},
		{"an agent before 0.26.0 sends none", `{"path":"/d/a_3.png","data":"` + data + `"}`, 0, 0},
		{"zero is not a size", `{"path":"/d/a_4.png","data":"` + data + `","logicalWidth":0,"logicalHeight":0}`, 0, 0},
		{"a negative value is not a size", `{"path":"/d/a_5.png","data":"` + data + `","logicalWidth":-402,"logicalHeight":874}`, 0, 874},
	} {
		t.Run(c.name, func(t *testing.T) {
			cl := screenshotServer(t, c.result, nil)
			info, err := cl.ScreenshotInfo(context.Background(), "a")
			if err != nil {
				t.Fatal(err)
			}
			if info.ViewWidth != c.wantW || info.ViewHeight != c.wantH {
				t.Errorf("view = %v x %v; want %v x %v", info.ViewWidth, info.ViewHeight, c.wantW, c.wantH)
			}
		})
	}
}

// FP-314: a private capture goes into the folder it is given as a file only the user can read, and nothing goes to the report folder.
func TestScreenshotInfoPrivateSavesOnlyInThePrivateFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	data := base64.StdEncoding.EncodeToString([]byte("PNGDATA"))
	cl := screenshotServer(t, `{"path":"/d/a_1.png","data":"`+data+`","logicalWidth":402,"logicalHeight":874}`, nil)
	dir, err := os.MkdirTemp("", "probe-private-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	info, err := ScreenshotPrivate(context.Background(), cl, "a", dir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(info.Path) != dir {
		t.Errorf("saved in %q, want %q", filepath.Dir(info.Path), dir)
	}
	if st, err := os.Stat(info.Path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("file: %v, %v; want mode 0600", st, err)
	}
	if info.ViewWidth != 402 || info.ViewHeight != 874 {
		t.Errorf("view = %v x %v", info.ViewWidth, info.ViewHeight)
	}
	if entries, _ := os.ReadDir("reports"); len(entries) != 0 {
		t.Errorf("the report folder was written: %v", entries)
	}
}

// A client that has no private save is an error, not a quiet save in the report folder.
func TestScreenshotPrivateWithAClientThatCannotIsAnError(t *testing.T) {
	t.Chdir(t.TempDir())
	data := base64.StdEncoding.EncodeToString([]byte("PNGDATA"))
	cl := screenshotServer(t, `{"path":"/d/a_1.png","data":"`+data+`"}`, nil)
	var plain ProbeClient = struct{ ProbeClient }{cl}
	if _, err := ScreenshotPrivate(context.Background(), plain, "a", t.TempDir()); err == nil {
		t.Fatal("no error")
	}
	if entries, _ := os.ReadDir("reports"); len(entries) != 0 {
		t.Errorf("the report folder was written: %v", entries)
	}
}
