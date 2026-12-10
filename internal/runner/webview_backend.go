package runner

import (
	"context"
	"encoding/json"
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
	check(e *Executor, dc *DeviceContext, what string) error
	// open opens the page of one step, runs fn with it and always closes it again (see WebViewOpener).
	open(ctx context.Context, e *Executor, dc *DeviceContext, req webViewRequest, fn func(WebViewPage) error) error
}

// webViewBackendFor is the backend of a device platform: Android through its DevTools socket, iOS through the app's agent.
func webViewBackendFor(p device.Platform) webViewBackend {
	switch p {
	case device.PlatformAndroid:
		return webViewCDP{}
	case device.PlatformIOS:
		return webViewAgent{}
	}
	return webViewUnsupported{}
}

// webViewUnsupported is every platform whose WebView is not reachable. It fails the step before anything is opened.
type webViewUnsupported struct{}

func (webViewUnsupported) check(_ *Executor, _ *DeviceContext, what string) error {
	return fmt.Errorf("%s: a WebView is reachable on Android and iOS only, and this device is neither", what)
}

func (webViewUnsupported) open(context.Context, *Executor, *DeviceContext, webViewRequest, func(WebViewPage) error) error {
	return fmt.Errorf("a WebView on this platform is not reachable")
}

// webViewAgent reaches the WebView of an app on an iOS device through the app's agent (probe.webview, capability webview_js): the agent finds the webview_flutter
// WebViewWidget on screen and runs the page's lookup, click and insertion itself. An agent that does not report the capability is refused by the client before
// anything is sent, with a message that says which agent runs and what to update.
type webViewAgent struct{}

func (webViewAgent) check(e *Executor, _ *DeviceContext, what string) error {
	if e.client == nil {
		return fmt.Errorf("%s: there is no connection to the app's agent, which the WebView steps on iOS need", what)
	}
	return nil
}

func (webViewAgent) open(ctx context.Context, e *Executor, _ *DeviceContext, req webViewRequest, fn func(WebViewPage) error) error {
	return device.WithAgentWebView(ctx, device.AgentWebViewOptions{
		// the client is read at each call: the executor replaces it when it reconnects
		Call: func(ctx context.Context, method string, params any) (json.RawMessage, error) {
			return e.client.Call(ctx, method, params)
		},
		Page:        req.Page,
		CallTimeout: req.CallTimeout,
		Redact:      sysdialog.ScrubKnown,
	}, func(s *device.WebViewSession) error { return fn(s) })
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

func (b webViewCDP) check(_ *Executor, dc *DeviceContext, what string) error {
	if b.adb(dc) == nil {
		return fmt.Errorf("%s: no adb is available for this device", what)
	}
	if dc.AppID == "" {
		return fmt.Errorf("%s: the app id of this run is not known; set `app` under `project` in probe.yaml", what)
	}
	return nil
}

func (b webViewCDP) open(ctx context.Context, _ *Executor, dc *DeviceContext, req webViewRequest, fn func(WebViewPage) error) error {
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
