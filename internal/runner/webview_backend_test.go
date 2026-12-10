package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

func backendKind(b webViewBackend) string {
	switch b.(type) {
	case webViewCDP:
		return "cdp"
	case webViewAgent:
		return "agent"
	case webViewUnsupported:
		return "unsupported"
	}
	return "?"
}

// The backend is chosen by the platform of the device: Android reaches the page through its DevTools socket, iOS through the app's agent, anything else fails the
// step before anything is opened.
func TestWebViewBackendIsChosenByPlatform(t *testing.T) {
	for _, c := range []struct {
		platform device.Platform
		want     string
	}{
		{device.PlatformAndroid, "cdp"},
		{device.PlatformIOS, "agent"},
		{device.Platform(""), "unsupported"},
		{device.Platform("web"), "unsupported"},
	} {
		if got := backendKind(webViewBackendFor(c.platform)); got != c.want {
			t.Errorf("platform %q: backend %s, want %s", c.platform, got, c.want)
		}
	}
}

// A device that is neither Android nor iOS: the refusal is the step's error as it is (not wrapped as a WebView step error, so nothing treats its words as the
// page's), it names the step, and nothing is opened.
func TestWebViewUnsupportedPlatformRefusesBeforeOpeningAnything(t *testing.T) {
	wantFor := map[string]string{
		"tap":   "tap in webview: a WebView is reachable on Android and iOS only, and this device is neither",
		"type":  "type in webview: a WebView is reachable on Android and iOS only, and this device is neither",
		"see":   "see in webview: a WebView is reachable on Android and iOS only, and this device is neither",
		"dsee":  "don't see in webview: a WebView is reachable on Android and iOS only, and this device is neither",
		"wait":  "wait until in webview: a WebView is reachable on Android and iOS only, and this device is neither",
		"wait2": "wait until in webview: a WebView is reachable on Android and iOS only, and this device is neither",
	}
	want := []string{wantFor["tap"], wantFor["type"], wantFor["see"], wantFor["dsee"], wantFor["wait"], wantFor["wait2"]}
	r := newWebViewRig()
	r.e.deviceCtx.Platform = device.Platform("web")
	for i, st := range webviewSteps() {
		err := r.e.runStep(context.Background(), st)
		if err == nil || err.Error() != want[i] {
			t.Errorf("%T: err = %v, want %q", st, err, want[i])
		}
		if isWebViewStepError(err) {
			t.Errorf("%T: the refusal is wrapped as a WebView step error", st)
		}
	}
	if len(r.opens) != 0 {
		t.Errorf("a session was opened")
	}
	b := webViewBackendFor(device.Platform("web"))
	called := false
	if err := b.open(context.Background(), r.e, &DeviceContext{}, webViewRequest{}, func(WebViewPage) error { called = true; return nil }); err == nil || called {
		t.Errorf("open on an unsupported platform: err = %v, page used = %v", err, called)
	}
}

// The checks of the Android route run in a fixed order and each names the step, so a missing adb is reported before a missing app id.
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
		// An existing quirk, pinned here: Manager.ADB() returns a *device.ADB, so a manager with no adb gives a nil pointer inside a non-nil interface, and this
		// check passes. The first call through it would fail instead. Fixing it changes behaviour and is left to its own change.
		{"the manager's adb stands in for none (pins the typed-nil quirk of a manager with no adb)", &DeviceContext{Platform: device.PlatformAndroid, Manager: &device.Manager{}, AppID: "com.example.app"}, ""},
	} {
		err := b.check(&Executor{}, c.dc, "tap in webview")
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
	err := webViewBackendFor(device.PlatformAndroid).open(context.Background(), &Executor{}, dc, webViewRequest{Page: "Checkout", CallTimeout: 9 * time.Second}, func(WebViewPage) error { used = true; return nil })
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

// iosAgent is the agent connection of an iOS app: it answers probe.webview from a handler and records every call.
type iosAgent struct {
	fakeAIClient
	calls     []string
	deadlines []time.Duration // the time left to each call; 0 when the call had no deadline
	handler   func(p map[string]any) (json.RawMessage, error)
}

func (a *iosAgent) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if method != probelink.MethodWebView {
		return nil, fmt.Errorf("unexpected method %q", method)
	}
	b, _ := json.Marshal(params)
	a.calls = append(a.calls, string(b))
	left := time.Duration(0)
	if d, ok := ctx.Deadline(); ok {
		left = time.Until(d)
	}
	a.deadlines = append(a.deadlines, left)
	var p map[string]any
	_ = json.Unmarshal(b, &p)
	return a.handler(p)
}

func val(v any) json.RawMessage { b, _ := json.Marshal(map[string]any{"value": v}); return b }

const onePageListing = `{"pages":[{"index":0,"title":"Checkout","url":"https://example.test/checkout"}]}`

// visibleInput answers the lookup with a visible text field that holds the focus when asked to focus it.
func visibleInput(p map[string]any) any {
	args := p["args"].(map[string]any)
	return map[string]any{"count": 1, "visible": true, "focused": args["mode"] == "focus", "tag": "input", "inputType": "text", "x": 66.5, "y": 402.0, "w": 100.0, "h": 30.0,
		"vw": 402.0, "vh": 592.0, "text": "Total: 42.00 USD", "textLength": 16}
}

func okAgent() *iosAgent {
	return &iosAgent{handler: func(p map[string]any) (json.RawMessage, error) {
		if p["op"] == "pages" {
			return json.RawMessage(onePageListing), nil
		}
		switch p["fn"] {
		case "find":
			return val(visibleInput(p)), nil
		case "click":
			return val(map[string]any{"clicked": true}), nil
		case "insert":
			return val(map[string]any{"inserted": true}), nil
		}
		return nil, fmt.Errorf("unexpected call %v", p)
	}}
}

// iosExecutor is an executor on an iOS device context with no adb and no app id: the agent route needs neither.
func iosExecutor(agent *iosAgent) (*Executor, *int) {
	opens := 0
	e := &Executor{vars: map[string]string{}, timeout: 7 * time.Second}
	e.deviceCtx = &DeviceContext{
		Platform: device.PlatformIOS, Serial: "0F355527-8F90-472F-BEEB-F7F1AFBB1A77",
		WebViewOpen: func(context.Context, device.WebViewOptions, func(WebViewPage) error) error {
			opens++
			return errors.New("the Android route was used")
		},
	}
	e.client = agent
	return e, &opens
}

func fnOf(call string) string {
	var m map[string]any
	_ = json.Unmarshal([]byte(call), &m)
	if m["op"] == "pages" {
		return "pages"
	}
	fn := m["fn"].(string)
	if fn == "find" {
		fn += ":" + m["args"].(map[string]any)["mode"].(string)
	}
	return fn
}

func sequence(a *iosAgent) string {
	var s []string
	for _, c := range a.calls {
		s = append(s, fnOf(c))
	}
	return strings.Join(s, ",")
}

// Every WebView step runs on an iOS device through the agent, with the calls its Android route makes through DevTools, and never through adb or the Android opener.
func TestWebViewStepsRunThroughTheAgentOnIOS(t *testing.T) {
	text := &parser.WebViewTarget{Kind: parser.WebViewText, Value: "Pay"}
	css := &parser.WebViewTarget{Kind: parser.WebViewCSS, Value: "#f", Page: "checkout"}
	for _, c := range []struct {
		name string
		step parser.Step
		want string
	}{
		{"tap", parser.ActionStep{Verb: parser.VerbTapWebView, WebView: text}, "pages,find:find,click"},
		{"type", parser.ActionStep{Verb: parser.VerbTypeWebView, Text: "hello", WebView: css}, "pages,find:find,find:focus,insert"},
		{"see", parser.AssertStep{WebView: text}, "pages,find:find"},
		{"wait", parser.WaitStep{Kind: parser.WaitWebView, WebView: text}, "pages,find:find"},
		{"store", parser.ActionStep{Verb: parser.VerbStoreWebView, Name: "total", WebView: css}, "pages,find:read"},
	} {
		agent := okAgent()
		e, opens := iosExecutor(agent)
		if err := e.runStep(context.Background(), c.step); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := sequence(agent); got != c.want {
			t.Errorf("%s: calls %s, want %s", c.name, got, c.want)
		}
		if *opens != 0 {
			t.Errorf("%s: the Android opener was used", c.name)
		}
		if c.name == "store" && e.vars["total"] != "Total: 42.00 USD" {
			t.Errorf("store: total = %q", e.vars["total"])
		}
	}
	// don't see: an element that is not there passes, one that is there fails
	agent := okAgent()
	inner := agent.handler
	agent.handler = func(p map[string]any) (json.RawMessage, error) {
		if p["fn"] == "find" {
			return val(map[string]any{"count": 0, "visible": false}), nil
		}
		return inner(p)
	}
	e, _ := iosExecutor(agent)
	if err := e.runStep(context.Background(), parser.AssertStep{Negated: true, WebView: css}); err != nil {
		t.Errorf("don't see, absent: %v", err)
	}
	e, _ = iosExecutor(okAgent())
	if err := e.runStep(context.Background(), parser.AssertStep{Negated: true, WebView: css}); err == nil || !strings.Contains(err.Error(), "expected not to see") {
		t.Errorf("don't see, present: %v", err)
	}
}

// The page name of a step picks one of several WebViews, and the call timeout of the executor reaches the agent calls as a deadline.
func TestWebViewStepsOnIOSPickThePageAndBoundTheCalls(t *testing.T) {
	agent := okAgent()
	inner := agent.handler
	agent.handler = func(p map[string]any) (json.RawMessage, error) {
		if p["op"] == "pages" {
			return json.RawMessage(`{"pages":[{"index":0,"title":"Checkout","url":"a"},{"index":1,"title":"Help centre","url":"b"}]}`), nil
		}
		return inner(p)
	}
	e, _ := iosExecutor(agent)
	if err := e.runStep(context.Background(), parser.AssertStep{WebView: &parser.WebViewTarget{Kind: parser.WebViewText, Value: "Pay", Page: "help"}}); err != nil {
		t.Fatal(err)
	}
	if last := agent.calls[len(agent.calls)-1]; !strings.Contains(last, `"page":1`) {
		t.Errorf("the lookup did not name page 1: %s", last)
	}
	for i, d := range agent.deadlines {
		// the executor's timeout is 7 s: a call is bounded by it, not by the driver's own default of 30 s
		if d < 5*time.Second || d > 7*time.Second {
			t.Errorf("call %d had %v left, want about the step timeout of 7s", i, d)
		}
	}
	// several pages and no name: the step says so, with the titles
	e, _ = iosExecutor(agent)
	err := e.runStep(context.Background(), parser.AssertStep{WebView: &parser.WebViewTarget{Kind: parser.WebViewText, Value: "Pay"}})
	var we *device.WebViewError
	if !errors.As(err, &we) || we.Kind != "several pages" || !strings.Contains(err.Error(), "see in webview: Found 2 WebView pages") {
		t.Errorf("err = %v", err)
	}
}

// An agent that does not report webview_js (the client refuses the call with the typed capability error) fails the step with the message that says which agent runs and
// what to update. It is a WebView step error, so nothing retries it or reconnects the agent.
func TestWebViewStepOnIOSWithAnAgentThatLacksTheCapability(t *testing.T) {
	refusal := &probelink.CapabilityError{Message: "a WebView step on iOS needs a probe_agent that supports it, and this app runs probe_agent v0.35.0, which does not: update probe_agent to the release that adds WebView steps on iOS and rebuild the app"}
	agent := &iosAgent{handler: func(map[string]any) (json.RawMessage, error) { return nil, refusal }}
	e, opens := iosExecutor(agent)
	start := time.Now()
	err := e.runStep(context.Background(), parser.ActionStep{Verb: parser.VerbTapWebView, WebView: &parser.WebViewTarget{Kind: parser.WebViewText, Value: "Pay"}})
	var we *device.WebViewError
	if err == nil || !errors.As(err, &we) || we.Kind != "agent too old" {
		t.Fatalf("err = %v", err)
	}
	if want := "tap in webview: " + refusal.Message; err.Error() != want {
		t.Errorf("err = %q\nwant %q", err.Error(), want)
	}
	if !isWebViewStepError(err) {
		t.Errorf("the refusal is not a WebView step error: it could be retried")
	}
	if len(agent.calls) != 1 || *opens != 0 || time.Since(start) > time.Second {
		t.Errorf("calls = %d, android opener = %d, took %v", len(agent.calls), *opens, time.Since(start))
	}
}

// With no connection to the agent the step says so, as its own error.
func TestWebViewStepOnIOSWithNoAgentConnection(t *testing.T) {
	e, _ := iosExecutor(nil)
	e.client = nil
	err := e.runStep(context.Background(), parser.ActionStep{Verb: parser.VerbTapWebView, WebView: &parser.WebViewTarget{Kind: parser.WebViewText, Value: "Pay"}})
	if err == nil || err.Error() != "tap in webview: there is no connection to the app's agent, which the WebView steps on iOS need" || isWebViewStepError(err) {
		t.Errorf("err = %v", err)
	}
}

// The executor replaces its client when it reconnects: every call goes to the client it holds at that moment.
func TestWebViewAgentBackendUsesTheClientHeldAtEachCall(t *testing.T) {
	first, second := okAgent(), okAgent()
	e, _ := iosExecutor(first)
	err := webViewBackendFor(device.PlatformIOS).open(context.Background(), e, e.deviceCtx, webViewRequest{}, func(p WebViewPage) error {
		e.client = second // a reconnect between the listing of the pages and the lookup
		return p.See(context.Background(), device.Text("Pay"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if sequence(first) != "pages" || sequence(second) != "find:find" {
		t.Errorf("first client got %q, second got %q", sequence(first), sequence(second))
	}
}

// A secret the run knows is masked in what the agent says about a failure.
func TestWebViewStepOnIOSMasksTheAgentsWords(t *testing.T) {
	sysdialog.NoteSecret("w3-secret-value-9a1c")
	agent := okAgent()
	inner := agent.handler
	agent.handler = func(p map[string]any) (json.RawMessage, error) {
		if p["fn"] == "find" {
			return nil, &probelink.RPCError{Code: probelink.CodeInternalError, Message: "The WebView of this app cannot be reached: w3-secret-value-9a1c"}
		}
		return inner(p)
	}
	e, _ := iosExecutor(agent)
	err := e.runStep(context.Background(), parser.AssertStep{WebView: &parser.WebViewTarget{Kind: parser.WebViewText, Value: "Pay"}})
	if err == nil || strings.Contains(err.Error(), "w3-secret-value-9a1c") || !strings.Contains(err.Error(), "cannot be reached") {
		t.Errorf("err = %v", err)
	}
}

// The step's error for a failed insertion carries no word of the agent: whatever the agent's error says about the typed text, in whatever form (the exact text, another
// case, with a control character for a space), the error is the same fixed message.
func TestWebViewTypeStepOnIOSDoesNotRepeatTheTypedText(t *testing.T) {
	const typed = "zq literal typed 9"
	want := "type in webview: the app's agent could not insert the <typed text> into the page (an internal error of the agent, code -32603); its message is not shown, because it could quote the text"
	for _, echo := range []string{typed, strings.ToUpper(typed), strings.ReplaceAll(typed, " ", "\x01"), "123"} {
		agent := okAgent()
		inner := agent.handler
		agent.handler = func(p map[string]any) (json.RawMessage, error) {
			if p["fn"] == "insert" {
				return nil, &probelink.RPCError{Code: probelink.CodeInternalError, Message: "insert failed for " + echo}
			}
			return inner(p)
		}
		e, _ := iosExecutor(agent)
		err := e.runStep(context.Background(), parser.ActionStep{Verb: parser.VerbTypeWebView, Text: typed, WebView: &parser.WebViewTarget{Kind: parser.WebViewCSS, Value: "#f"}})
		if err == nil || err.Error() != want {
			t.Errorf("echo %q: err = %v", echo, err)
		}
	}
}
