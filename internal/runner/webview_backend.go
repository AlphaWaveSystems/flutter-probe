package runner

import (
	"context"
	"fmt"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// webViewRequest is what a backend needs to open the page of one WebView step, after the step's own texts are resolved.
type webViewRequest struct {
	// Page is the name of the page to open (a part of its title or address); empty means the only page.
	Page string
	// CallTimeout bounds one call to the page; zero means the backend's own default.
	CallTimeout time.Duration
}

// webViewBackend is how one kind of device reaches the page of a WebView. The steps (tap, type, see, wait, store) run against a WebViewPage and
// do not know which backend opened it: Android reaches the page through its DevTools socket (webViewCDP), every other platform has none yet
// (webViewUnsupported).
type webViewBackend interface {
	// check says why this device cannot be reached, before anything is opened. what names the step. The error is the step's error as it is.
	check(dc *DeviceContext, what string) error
	// open opens the page of one step, runs fn with it and always closes it again (see WebViewOpener).
	open(ctx context.Context, dc *DeviceContext, req webViewRequest, fn func(WebViewPage) error) error
}

// webViewBackendFor is the backend of a device platform.
func webViewBackendFor(p device.Platform) webViewBackend {
	if p == device.PlatformAndroid {
		return webViewCDP{}
	}
	return webViewUnsupported{}
}

// webViewUnsupported is every platform whose WebView is not reachable. It fails the step before anything is opened.
type webViewUnsupported struct{}

func (webViewUnsupported) check(_ *DeviceContext, what string) error {
	return fmt.Errorf("%s: only supported on Android (the WebView of an iOS app is not reachable yet, see docs/proposals/webview-content-automation.md)", what)
}

func (webViewUnsupported) open(context.Context, *DeviceContext, webViewRequest, func(WebViewPage) error) error {
	return fmt.Errorf("a WebView on this platform is not reachable")
}

// webViewCDP reaches the WebView of an Android app through its Chrome DevTools socket, forwarded with adb.
type webViewCDP struct{}

func (webViewCDP) adb(dc *DeviceContext) device.AdbRunner {
	var runner device.AdbRunner = dc.WebViewADB
	if runner == nil && dc.Manager != nil {
		runner = dc.Manager.ADB()
	}
	return runner
}

func (b webViewCDP) check(dc *DeviceContext, what string) error {
	if b.adb(dc) == nil {
		return fmt.Errorf("%s: no adb is available for this device", what)
	}
	if dc.AppID == "" {
		return fmt.Errorf("%s: the app id of this run is not known; set `app` under `project` in probe.yaml", what)
	}
	return nil
}

func (b webViewCDP) open(ctx context.Context, dc *DeviceContext, req webViewRequest, fn func(WebViewPage) error) error {
	opts := device.WebViewOptions{
		Runner:      b.adb(dc),
		Serial:      dc.Serial,
		AppID:       dc.AppID,
		Page:        req.Page,
		CallTimeout: req.CallTimeout,
		Redact:      sysdialog.ScrubKnown,
	}
	open := dc.WebViewOpen
	if open == nil {
		open = openWebViewPage
	}
	return open(ctx, opts, fn)
}
