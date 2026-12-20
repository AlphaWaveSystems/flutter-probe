//go:build !windows

package webrun

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRealChrome runs the installed Chrome, when there is one (it skips otherwise, so a machine without Chrome stays green): it opens a page served on
// loopback with a secret in the address fragment, checks the page was requested and the fragment was not sent, then closes and checks nothing is left.
func TestRealChrome(t *testing.T) {
	chrome, _, err := FindChrome("", "", DefaultChromeEnv())
	if err != nil {
		t.Skipf("no Chrome here: %v", err)
	}
	ver, err := GetChromeVersion(context.Background(), chrome)
	if err != nil {
		t.Skipf("cannot run Chrome: %v", err)
	}
	t.Logf("Chrome %s", ver)

	got := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case got <- r.RequestURI:
		default:
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>probe</body></html>"))
	}))
	defer srv.Close()

	t.Setenv("TMPDIR", t.TempDir()) // the profile Launch makes goes under this test's own folder
	b, err := Launch(chrome)
	if err != nil {
		t.Fatal(err)
	}
	pid, profile := b.Pid(), b.ProfileDir()
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := b.Navigate(ctx, srv.URL+"/index.html#probe_token=REALSECRET"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(30 * time.Second)
	for seen := false; !seen; {
		select {
		case uri := <-got:
			if strings.Contains(uri, "REALSECRET") {
				t.Fatalf("the fragment was sent to the server: %s", uri)
			}
			seen = uri == "/index.html"
		case <-deadline:
			t.Fatal("Chrome never requested the page")
		}
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	waitDead(t, pid)
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatal("the profile is still there")
	}
}

// TestRealChromeScreenshot takes a picture of a page with the installed Chrome (skips without one): the picture has the asked size and shows what the
// page painted (a red page), not a blank one.
func TestRealChromeScreenshot(t *testing.T) {
	chrome, _, err := FindChrome("", "", DefaultChromeEnv())
	if err != nil {
		t.Skipf("no Chrome here: %v", err)
	}
	if _, err := GetChromeVersion(context.Background(), chrome); err != nil {
		t.Skipf("cannot run Chrome: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body style="margin:0;background:#ff0000"></body></html>`))
	}))
	defer srv.Close()

	t.Setenv("TMPDIR", t.TempDir())
	b, err := Launch(chrome)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.SetViewport(640, 480); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := b.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	var last string
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		data, err := b.Screenshot(ctx)
		if err != nil {
			last = err.Error() // the page may still be committing its navigation
			continue
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if sz := img.Bounds().Size(); sz.X != 640 || sz.Y != 480 {
			t.Fatalf("picture is %dx%d, want 640x480", sz.X, sz.Y)
		}
		r, g, bl, _ := img.At(320, 240).RGBA()
		if r>>8 == 255 && g>>8 == 0 && bl>>8 == 0 {
			return
		}
		last = fmt.Sprintf("pixel %d,%d,%d", r>>8, g>>8, bl>>8)
	}
	t.Fatalf("the picture never showed the red page (%s)", last)
}
