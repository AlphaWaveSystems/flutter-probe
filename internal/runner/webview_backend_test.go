package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// The backend is chosen by the platform of the device: Android reaches the page through its DevTools socket, every other platform fails the step
// before anything is opened.
func TestWebViewBackendIsChosenByPlatform(t *testing.T) {
	for _, c := range []struct {
		platform device.Platform
		want     string
	}{
		{device.PlatformAndroid, "cdp"},
		{device.PlatformIOS, "unsupported"},
		{device.Platform(""), "unsupported"},
		{device.Platform("web"), "unsupported"},
	} {
		got := "unsupported"
		if _, ok := webViewBackendFor(c.platform).(webViewCDP); ok {
			got = "cdp"
		}
		if got != c.want {
			t.Errorf("platform %q: backend %s, want %s", c.platform, got, c.want)
		}
	}
}

func TestWebViewUnsupportedBackendRefusesBeforeOpeningAnything(t *testing.T) {
	b := webViewBackendFor(device.PlatformIOS)
	err := b.check(&DeviceContext{Platform: device.PlatformIOS}, "tap in webview")
	if err == nil || !strings.HasPrefix(err.Error(), "tap in webview: only supported on Android") {
		t.Fatalf("check = %v", err)
	}
	called := false
	if err := b.open(context.Background(), &DeviceContext{}, webViewRequest{}, func(WebViewPage) error { called = true; return nil }); err == nil || called {
		t.Errorf("open on an unsupported platform: err = %v, page used = %v", err, called)
	}
}

// The checks run in a fixed order and each names the step, so a missing adb is reported before a missing app id.
func TestWebViewCDPChecksAdbThenAppID(t *testing.T) {
	b := webViewBackendFor(device.PlatformAndroid)
	for _, c := range []struct {
		name string
		dc   *DeviceContext
		want string
	}{
		{"no adb and no app id", &DeviceContext{Platform: device.PlatformAndroid}, "tap in webview: no adb is available for this device"},
		{"adb but no app id", &DeviceContext{Platform: device.PlatformAndroid, WebViewADB: noAdb{}}, "tap in webview: the app id of this run is not known"},
		{"adb and app id", &DeviceContext{Platform: device.PlatformAndroid, WebViewADB: noAdb{}, AppID: "com.example.app"}, ""},
		{"the manager's adb stands in for none", &DeviceContext{Platform: device.PlatformAndroid, Manager: &device.Manager{}, AppID: "com.example.app"}, ""},
	} {
		err := b.check(c.dc, "tap in webview")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.HasPrefix(err.Error(), c.want)):
			t.Errorf("%s: err = %v, want it to start with %q", c.name, err, c.want)
		}
	}
}

// What the step resolved reaches the options of the page: the device, the app, the page name, the call timeout, the adb and the masking.
func TestWebViewCDPOpenPassesTheRequestOn(t *testing.T) {
	var got device.WebViewOptions
	adb := noAdb{}
	dc := &DeviceContext{
		Platform: device.PlatformAndroid, Serial: "emulator-5600", AppID: "com.example.app", WebViewADB: adb,
		WebViewOpen: func(_ context.Context, o device.WebViewOptions, fn func(WebViewPage) error) error {
			got = o
			return fn(&fakePage{})
		},
	}
	used := false
	err := webViewBackendFor(device.PlatformAndroid).open(context.Background(), dc, webViewRequest{Page: "Checkout", CallTimeout: 9 * time.Second}, func(WebViewPage) error { used = true; return nil })
	if err != nil || !used {
		t.Fatalf("open: err = %v, page used = %v", err, used)
	}
	if got.Serial != "emulator-5600" || got.AppID != "com.example.app" || got.Page != "Checkout" || got.CallTimeout != 9*time.Second {
		t.Errorf("options = %+v", got)
	}
	if got.Runner != adb {
		t.Errorf("runner = %v, want the context's adb", got.Runner)
	}
	sysdialog.NoteSecret("w1-secret-value-4c7d")
	if got.Redact == nil || strings.Contains(got.Redact("a w1-secret-value-4c7d b"), "w1-secret-value-4c7d") || got.Redact("plain text") != "plain text" {
		t.Errorf("the page's text must be masked with the run's secrets and plain text left alone")
	}
}
