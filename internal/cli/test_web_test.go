package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/webrun"
)

// fakeBrowser stands in for Chrome: Navigate reads the page address like the agent does and, when connect is set, opens the page's connection.
type fakeBrowser struct {
	mu           sync.Mutex
	connect      bool
	navErr       error
	closed       int
	done         chan struct{}
	events       []string // "settled", "animations" and "shot", in the order the page and the browser were asked
	silent       bool     // when set, the page never answers its settled and wait calls
	settleErr    string   // when set, the page answers its settled call and its wait (animations) call with this error
	viewW, viewH int
	viewErr      error
	shotErr      error
	shots        int
	doneOnce     sync.Once
	pageConn     *websocket.Conn
}

func newFakeBrowser(connect bool) *fakeBrowser {
	return &fakeBrowser{connect: connect, done: make(chan struct{})}
}

func (b *fakeBrowser) Navigate(_ context.Context, pageURL string) error {
	if b.navErr != nil {
		return b.navErr
	}
	if !b.connect {
		return nil
	}
	u, err := url.Parse(pageURL)
	if err != nil {
		return err
	}
	q, err := url.ParseQuery(u.Fragment)
	if err != nil {
		return err
	}
	h := http.Header{"Origin": []string{u.Scheme + "://" + u.Host}}
	c, _, err := websocket.DefaultDialer.Dial(q.Get("probe_ws")+"?token="+url.QueryEscape(q.Get("probe_token")), h)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.pageConn = c
	b.mu.Unlock()
	go b.answerPage(c)
	return nil
}

// answerPage answers the calls the CLI makes to the page like the agent: the settled call gets an empty result (or settleErr), every call is noted.
func (b *fakeBrowser) answerPage(c *websocket.Conn) {
	for {
		_, msg, err := c.ReadMessage()
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Kind string `json:"kind"`
			} `json:"params"`
		}
		if json.Unmarshal(msg, &req) != nil || len(req.ID) == 0 {
			continue
		}
		b.mu.Lock()
		if req.Method == probelink.MethodSettled {
			b.events = append(b.events, "settled")
		}
		if req.Method == probelink.MethodWait && req.Params.Kind == "animations" {
			b.events = append(b.events, "animations")
		}
		errText, silent := b.settleErr, b.silent
		b.mu.Unlock()
		if silent && (req.Method == probelink.MethodSettled || req.Method == probelink.MethodWait) {
			continue
		}
		reply := `{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":{}}`
		if errText != "" {
			reply = `{"jsonrpc":"2.0","id":` + string(req.ID) + `,"error":{"code":-32000,"message":"` + errText + `"}}`
		}
		if err := c.WriteMessage(websocket.TextMessage, []byte(reply)); err != nil {
			return
		}
	}
}

func (b *fakeBrowser) eventLog() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.events...)
}

func (b *fakeBrowser) SetViewport(w, h int) error {
	b.mu.Lock()
	b.viewW, b.viewH = w, h
	b.mu.Unlock()
	return b.viewErr
}

// Screenshot answers like the browser: a PNG of the size the page was given.
func (b *fakeBrowser) Screenshot(context.Context) ([]byte, error) {
	b.mu.Lock()
	w, h, err := b.viewW, b.viewH, b.shotErr
	b.shots++
	b.events = append(b.events, "shot")
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes(), nil
}

func (b *fakeBrowser) Close() error {
	b.mu.Lock()
	b.closed++
	c := b.pageConn
	b.mu.Unlock()
	if c != nil {
		c.Close()
	}
	return nil
}

func (b *fakeBrowser) closedCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (c *countingServer) closeCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closes
}

func (h *webHarness) launched() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.launchs > 0
}

func (b *fakeBrowser) Done() <-chan struct{} { return b.done }
func (b *fakeBrowser) exit()                 { b.doneOnce.Do(func() { close(b.done) }) }

// countingServer is the real webrun server that counts how often it was closed.
type countingServer struct {
	webServer
	mu     sync.Mutex
	closes int
	url    string
}

func (c *countingServer) Close() error {
	c.mu.Lock()
	c.closes++
	c.mu.Unlock()
	return c.webServer.Close()
}

type webHarness struct {
	st      webStack
	browser *fakeBrowser
	server  *countingServer
	mu      sync.Mutex
	launchs int
}

func newWebHarness(t *testing.T, connect bool) *webHarness {
	t.Helper()
	h := &webHarness{browser: newFakeBrowser(connect)}
	real := realWebStack()
	h.st = webStack{
		start: func(dir string) (webServer, error) {
			s, err := real.start(dir)
			if err != nil {
				return nil, err
			}
			h.server = &countingServer{webServer: s, url: s.PageURL()}
			return h.server, nil
		},
		chrome: func(string, string) (string, webrun.ChromeSource, error) {
			return "/fake/chrome", webrun.SourceFlag, nil
		},
		version: func(context.Context, string) (webrun.ChromeVersion, error) {
			return webrun.ParseChromeVersion("Google Chrome 159.0.8154.110"), nil
		},
		launch: func(_ string, onStarted func(webBrowser)) (webBrowser, error) {
			h.mu.Lock()
			h.launchs++
			h.mu.Unlock()
			if onStarted != nil {
				onStarted(h.browser)
			}
			return h.browser, nil
		},
	}
	return h
}

func buildDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "index.html"), []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestWebSessionConnectsAndRecordsTheBrowser(t *testing.T) {
	h := newWebHarness(t, true)
	var out bytes.Buffer
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &out)
	if err != nil {
		t.Fatal(err)
	}
	if s.Browser != "Chrome/159.0.8154.110" {
		t.Errorf("Browser = %q", s.Browser)
	}
	if !s.Client.Connected() {
		t.Error("the client is not connected")
	}
	// the session token is in the page address only: nothing printed has it
	tok := tokenOf(t, h.server.url)
	if strings.Contains(out.String(), tok) {
		t.Errorf("the status output holds the session token: %q", out.String())
	}
	s.Close()
	if h.browser.closed != 1 || h.server.closes != 1 {
		t.Errorf("after Close: browser closed %d times, server %d (want 1 and 1)", h.browser.closed, h.server.closes)
	}
}

func tokenOf(t *testing.T, pageURL string) string {
	t.Helper()
	u, err := url.Parse(pageURL)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(u.Fragment)
	return q.Get("probe_token")
}

func TestWebSessionStopsEverythingWhenTheBrowserExitsFirst(t *testing.T) {
	h := newWebHarness(t, false)
	go func() { time.Sleep(50 * time.Millisecond); h.browser.exit() }()
	_, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 10*time.Second, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "exited before the page connected") {
		t.Fatalf("err = %v", err)
	}
	if h.browser.closed != 1 || h.server.closes != 1 {
		t.Errorf("browser closed %d, server closed %d (want 1 and 1)", h.browser.closed, h.server.closes)
	}
}

func TestWebSessionTimeoutNamesTheBuildRequirements(t *testing.T) {
	h := newWebHarness(t, false)
	_, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 100*time.Millisecond, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "PROBE_AGENT=true") || !strings.Contains(err.Error(), "did not connect") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), tokenOf(t, h.server.url)) {
		t.Error("the error holds the session token")
	}
	if h.browser.closed != 1 || h.server.closes != 1 {
		t.Errorf("browser closed %d, server closed %d (want 1 and 1)", h.browser.closed, h.server.closes)
	}
}

func TestWebSessionFailuresBeforeLaunchStartNoBrowser(t *testing.T) {
	cases := map[string]func(*webHarness){
		"chrome not found": func(h *webHarness) {
			h.st.chrome = func(string, string) (string, webrun.ChromeSource, error) {
				return "", "", &webrun.NotFoundError{Tried: []string{"google-chrome"}}
			}
		},
		"version unreadable": func(h *webHarness) {
			h.st.version = func(context.Context, string) (webrun.ChromeVersion, error) {
				return webrun.ChromeVersion{}, errors.New("boom")
			}
		},
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			h := newWebHarness(t, true)
			mod(h)
			if _, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", time.Second, &bytes.Buffer{}); err == nil {
				t.Fatal("want an error")
			}
			if h.launchs != 0 {
				t.Error("a browser was started")
			}
			if h.server.closes != 1 {
				t.Errorf("the server was closed %d times, want 1", h.server.closes)
			}
		})
	}
}

func TestWebSessionBadBuildFolder(t *testing.T) {
	h := newWebHarness(t, true)
	_, err := startWebSession(context.Background(), h.st, filepath.Join(t.TempDir(), "missing"), "", "", time.Second, &bytes.Buffer{})
	if err == nil || h.launchs != 0 {
		t.Fatalf("err = %v, launches = %d", err, h.launchs)
	}
}

func TestWebSessionNavigateFailureStopsBoth(t *testing.T) {
	h := newWebHarness(t, true)
	h.browser.navErr = errors.New("no pipe")
	if _, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", time.Second, &bytes.Buffer{}); err == nil {
		t.Fatal("want an error")
	}
	if h.browser.closed != 1 || h.server.closes != 1 {
		t.Errorf("browser closed %d, server closed %d", h.browser.closed, h.server.closes)
	}
}

func TestWebSessionWarnsOnOlderChromeButRuns(t *testing.T) {
	h := newWebHarness(t, true)
	h.st.version = func(context.Context, string) (webrun.ChromeVersion, error) {
		return webrun.ParseChromeVersion("Google Chrome 120.0.6099.71"), nil
	}
	var out bytes.Buffer
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &out)
	if err != nil {
		t.Fatalf("an older Chrome must not be refused: %v", err)
	}
	defer s.Close()
	if !strings.Contains(out.String(), "older than Chrome 159") || s.Browser != "Chrome/120.0.6099.71" {
		t.Errorf("warning or version wrong: %q / %q", out.String(), s.Browser)
	}
}

// flagsCmd gives a command with the flags the refusal reads.
func flagsCmd(t *testing.T, set map[string]string) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "test"}
	f := cmd.Flags()
	for _, n := range []string{"web-dir", "chrome", "window-size", "device", "devices", "locales", "locale", "cloud-provider"} {
		f.String(n, "", "")
	}
	for _, n := range []string{"host", "token", "app-path", "pay", "cloud-token", "adb", "flutter", "relay-url", "relay-token", "relay-session-id", "cloud-app", "cloud-device", "cloud-key", "cloud-secret"} {
		f.String(n, "", "")
	}
	for _, n := range []string{"dial-timeout", "token-timeout", "reconnect-delay"} {
		f.Duration(n, 0, "")
	}
	f.Bool("relay", false, "")
	f.Bool("no-relay", false, "")
	f.Bool("redact-screenshots", false, "")
	f.String("screenshot-source", "", "")
	f.Bool("no-video", false, "")
	f.String("cloud-url", "", "")
	f.String("video-resolution", "", "")
	f.Int("video-framerate", 0, "")
	f.StringSlice("grant", nil, "")
	for _, n := range []string{"parallel", "video", "upload-report", "upload-local", "upload-dry-run", "record", "no-grant-on-clear"} {
		f.Bool(n, false, "")
	}
	for _, n := range []string{"shard-split", "shard-all", "port", "agent-port", "driver-port"} {
		f.Int(n, 0, "")
	}
	f.StringArray("composite-device", nil, "")
	for k, v := range set {
		if err := f.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	return cmd
}

func TestWebRunRefusesDeviceOptions(t *testing.T) {
	cfg := &config.Config{}
	for name, set := range map[string]map[string]string{
		"device":             {"device": "emulator-5554"},
		"devices":            {"devices": "a,b"},
		"parallel":           {"parallel": "true"},
		"shard-split":        {"shard-split": "2"},
		"shard-all":          {"shard-all": "2"},
		"locales":            {"locales": "de,ja"},
		"locale":             {"locale": "de"},
		"cloud-provider":     {"cloud-provider": "browserstack"},
		"composite":          {"composite-device": "A=emulator-5554"},
		"video":              {"video": "true"},
		"upload-report":      {"upload-report": "true"},
		"upload-local":       {"upload-local": "true"},
		"record":             {"record": "true"},
		"port":               {"port": "48700"},
		"agent-port":         {"agent-port": "48700"},
		"driver-port":        {"driver-port": "9000"},
		"host":               {"host": "10.0.0.2"},
		"token":              {"token": "abc"},
		"app-path":           {"app-path": "app.apk"},
		"grant":              {"grant": "camera"},
		"no-grant-on-clear":  {"no-grant-on-clear": "true"},
		"upload-dry-run":     {"upload-dry-run": "true"},
		"pay":                {"pay": "x402"},
		"cloud-token":        {"cloud-token": "k"},
		"dial-timeout":       {"dial-timeout": "5s"},
		"token-timeout":      {"token-timeout": "5s"},
		"reconnect-delay":    {"reconnect-delay": "1s"},
		"adb":                {"adb": "/x/adb"},
		"flutter":            {"flutter": "/x/flutter"},
		"relay":              {"relay": "true"},
		"no-relay":           {"no-relay": "true"},
		"redact-screenshots": {"redact-screenshots": "true"},
		"screenshot-source":  {"screenshot-source": "app"},
		"cloud-url":          {"cloud-url": "https://x"},
		"video-resolution":   {"video-resolution": "720x1280"},
		"video-framerate":    {"video-framerate": "2"},
		"relay-url":          {"relay-url": "wss://x"},
		"relay-token":        {"relay-token": "t"},
		"relay-session-id":   {"relay-session-id": "s"},
		"cloud-app":          {"cloud-app": "a.apk"},
		"cloud-device":       {"cloud-device": "d"},
		"cloud-key":          {"cloud-key": "k"},
		"cloud-secret":       {"cloud-secret": "s"},
	} {
		set["web-dir"] = "build/web"
		err := refuseWebCombinations(flagsCmd(t, set), cfg, "build/web")
		var u UsageError
		if err == nil || !errors.As(err, &u) {
			t.Errorf("%s: err = %v, want a usage error", name, err)
		}
	}
	// the config can carry a device farm or composite devices too
	vid := &config.Config{}
	vid.Defaults.VideoEnabled = true
	if err := refuseWebCombinations(flagsCmd(t, nil), vid, "build/web"); err == nil {
		t.Error("defaults.video in probe.yaml was accepted with a web run")
	}
	if err := refuseWebCombinations(flagsCmd(t, map[string]string{"no-video": "true"}), vid, "build/web"); err != nil {
		t.Errorf("--no-video must clear the defaults.video refusal: %v", err)
	}
	if err := refuseWebCombinations(flagsCmd(t, map[string]string{"no-video": "true", "video": "true"}), vid, "build/web"); err == nil {
		t.Error("--video must still be refused next to --no-video")
	}
	// the same device settings from probe.yaml are general defaults: a web run ignores them
	gen := &config.Config{}
	gen.Agent.DialTimeout = 5 * time.Second
	gen.Tools.ADB = "/x/adb"
	gen.Tools.Flutter = "/x/flutter"
	if err := refuseWebCombinations(flagsCmd(t, nil), gen, "build/web"); err != nil {
		t.Errorf("general defaults from probe.yaml must not refuse a web run: %v", err)
	}
	if err := refuseWebCombinations(flagsCmd(t, nil), &config.Config{Cloud: config.CloudConfig{Provider: "browserstack"}}, "build/web"); err == nil {
		t.Error("a cloud provider in probe.yaml was accepted with a web run")
	}
	if err := refuseWebCombinations(flagsCmd(t, nil), &config.Config{Cloud: config.CloudConfig{Token: "k"}}, "build/web"); err == nil {
		t.Error("cloud.token in probe.yaml was accepted with a web run")
	}
	if err := refuseWebCombinations(flagsCmd(t, nil), &config.Config{Hosted: config.HostedConfig{UploadReport: true}}, "build/web"); err == nil {
		t.Error("hosted.upload_report in probe.yaml was accepted with a web run")
	}
	if err := refuseWebCombinations(flagsCmd(t, nil), cfg, "build/web"); err != nil {
		t.Errorf("a plain web run was refused: %v", err)
	}
}

func TestChromeFlagNeedsAWebRun(t *testing.T) {
	err := refuseWebCombinations(flagsCmd(t, map[string]string{"chrome": "/x/chrome"}), &config.Config{}, "")
	if err == nil || !strings.Contains(err.Error(), "--web-dir") {
		t.Fatalf("err = %v", err)
	}
	if err := refuseWebCombinations(flagsCmd(t, nil), &config.Config{}, ""); err != nil {
		t.Errorf("a phone run was refused: %v", err)
	}
}

func TestWebRunDirFlagBeatsConfig(t *testing.T) {
	cfg := &config.Config{Web: config.WebConfig{Dir: "from-config"}}
	if got := webRunDir(flagsCmd(t, nil), cfg); got != "from-config" {
		t.Errorf("got %q", got)
	}
	if got := webRunDir(flagsCmd(t, map[string]string{"web-dir": " from-flag "}), cfg); got != "from-flag" {
		t.Errorf("got %q", got)
	}
	if got := webRunDir(flagsCmd(t, nil), &config.Config{}); got != "" {
		t.Errorf("got %q, want no web run", got)
	}
}

// A forced exit (second Ctrl-C) runs the registered cleanup once, and only what a run registered.
func TestForcedExitRunsTheWebCleanupOnce(t *testing.T) {
	h := newWebHarness(t, true)
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	setForcedExitCleanup(s.Close)
	runForcedExitCleanup()
	runForcedExitCleanup() // nothing is registered any more
	if h.browser.closed != 1 || h.server.closes != 1 {
		t.Errorf("browser closed %d times, server %d (want 1 and 1)", h.browser.closed, h.server.closes)
	}
	setForcedExitCleanup(nil)
	runForcedExitCleanup() // nothing registered: no panic
}

// A second Ctrl-C while the browser is still starting (the page has not connected yet) runs the stop that startWebSession registered itself:
// the browser and the server are closed once, and the stop does not run again when the run ends.
func TestForcedExitDuringTheWaitClosesTheBrowser(t *testing.T) {
	setForcedExitCleanup(nil)
	h := newWebHarness(t, false) // the page never connects
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errc := make(chan error, 1)
	go func() {
		_, err := startWebSession(ctx, h.st, buildDir(t), "", "", time.Minute, &bytes.Buffer{})
		errc <- err
	}()
	// wait until the browser has been started: the session is now waiting for the page
	deadline := time.Now().Add(5 * time.Second)
	for !h.launched() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !h.launched() {
		t.Fatal("the browser was never started")
	}
	runForcedExitCleanup() // what the signal handler does on the second signal
	if got := h.browser.closedCount(); got != 1 {
		t.Fatalf("the browser was closed %d times by the forced exit, want 1", got)
	}
	cancel()
	<-errc
	if h.browser.closedCount() != 1 || h.server.closeCount() != 1 {
		t.Errorf("after the run ended: browser closed %d, server %d (want 1 and 1: the stop runs once)", h.browser.closedCount(), h.server.closeCount())
	}
	setForcedExitCleanup(nil)
}

// Chrome is running but launch has not returned (the second signal arrives in that gap): the stop registered by the launch hook ends it. A launch
// that only hands the browser back at its end would leave it running.
func TestForcedExitDuringLaunchClosesTheBrowser(t *testing.T) {
	setForcedExitCleanup(nil)
	h := newWebHarness(t, false)
	started := make(chan struct{})
	release := make(chan struct{})
	h.st.launch = func(_ string, onStarted func(webBrowser)) (webBrowser, error) {
		onStarted(h.browser) // the process runs; launch has not returned yet
		close(started)
		<-release
		return h.browser, nil
	}
	runCtx, stopRun := context.WithCancel(context.Background())
	defer stopRun()
	errc := make(chan error, 1)
	go func() {
		_, err := startWebSession(runCtx, h.st, buildDir(t), "", "", time.Minute, &bytes.Buffer{})
		errc <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the launch never started")
	}
	runForcedExitCleanup() // the second signal, while launch is still blocked
	if got := h.browser.closedCount(); got != 1 {
		t.Fatalf("the browser was closed %d times by the forced exit during the launch, want 1", got)
	}
	close(release)
	stopRun() // in a real run the process exits after the signal handler; here the run is ended by hand
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	select {
	case <-errc:
	case <-ctx.Done():
		t.Fatal("startWebSession did not return after the forced exit")
	}
	if h.browser.closedCount() != 1 {
		t.Errorf("browser closed %d times, want 1", h.browser.closedCount())
	}
	setForcedExitCleanup(nil)
}

// The hook registered after the stop ran closes the browser at once.
func TestLaunchHookAfterTheStopClosesAtOnce(t *testing.T) {
	setForcedExitCleanup(nil)
	h := newWebHarness(t, false)
	h.st.launch = func(_ string, onStarted func(webBrowser)) (webBrowser, error) {
		runForcedExitCleanup() // the stop runs before Chrome is known
		onStarted(h.browser)   // so the hook must close it now
		return h.browser, nil
	}
	_, _ = startWebSession(context.Background(), h.st, buildDir(t), "", "", 2*time.Second, &bytes.Buffer{})
	if got := h.browser.closedCount(); got != 1 {
		t.Errorf("browser closed %d times, want 1", got)
	}
	setForcedExitCleanup(nil)
}

func shotDir(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir()) // pictures are saved under reports/screenshots of the working folder
}

// The session's client takes its pictures from the browser: a PNG of the page size, saved like the agent's, tagged as the browser's.
func TestWebSessionPicturesComeFromTheBrowser(t *testing.T) {
	shotDir(t)
	h := newWebHarness(t, true)
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Viewport != "1280x800" {
		t.Errorf("default page size = %q, want 1280x800", s.Viewport)
	}
	if !probelink.IsBrowserPage(s.Client) {
		t.Fatal("the session client does not say its pictures come from the browser")
	}
	info, err := probelink.ScreenshotWithInfo(context.Background(), s.Client, "after_taps")
	if err != nil {
		t.Fatal(err)
	}
	if info.Source != "browser" || info.ViewWidth != 1280 || info.ViewHeight != 800 {
		t.Errorf("info = %+v", info)
	}
	data, err := os.ReadFile(info.Path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 1280 || cfg.Height != 800 {
		t.Errorf("picture config = %+v, err %v", cfg, err)
	}
	if !strings.Contains(filepath.Base(info.Path), "after_taps") {
		t.Errorf("file name = %s", info.Path)
	}
	// the Screenshot method (used by the steps that read the path only) saves too
	p2, err := s.Client.Screenshot(context.Background(), "second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p2); err != nil {
		t.Error(err)
	}
	// a private capture is not offered: a run that redacts its pictures gets an error, never an unredacted file
	if _, err := probelink.ScreenshotPrivate(context.Background(), s.Client, "x", t.TempDir()); err == nil {
		t.Error("a private capture was offered for a web run")
	}
}

func TestWebSessionPageSize(t *testing.T) {
	shotDir(t)
	h := newWebHarness(t, true)
	s, err := startWebSessionAt(context.Background(), h.st, buildDir(t), "", "", webrun.Viewport{Width: 1024, Height: 600}, 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	info, err := probelink.ScreenshotWithInfo(context.Background(), s.Client, "sized")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(info.Path)
	if c, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width != 1024 || c.Height != 600 || s.Viewport != "1024x600" {
		t.Errorf("picture %+v, viewport %q, err %v", c, s.Viewport, err)
	}
}

func TestWebSessionRefusesABadPageSizeBeforeAnythingStarts(t *testing.T) {
	h := newWebHarness(t, true)
	_, err := startWebSessionAt(context.Background(), h.st, buildDir(t), "", "", webrun.Viewport{Width: 50, Height: 50}, time.Second, &bytes.Buffer{})
	if err == nil || h.launched() {
		t.Fatalf("err = %v, launched = %v", err, h.launched())
	}
}

func TestWebSessionPageSizeFailureStopsBoth(t *testing.T) {
	h := newWebHarness(t, true)
	h.browser.viewErr = errors.New("size refused")
	_, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", time.Second, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "size refused") {
		t.Fatalf("err = %v", err)
	}
	if h.browser.closedCount() != 1 || h.server.closeCount() != 1 {
		t.Errorf("browser closed %d, server %d", h.browser.closedCount(), h.server.closeCount())
	}
}

func TestWebSessionPictureFailureSaysTheBrowserFailed(t *testing.T) {
	shotDir(t)
	h := newWebHarness(t, true)
	h.browser.shotErr = errors.New("Chrome exited")
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.Client.Screenshot(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "the browser could not take the picture") || !strings.Contains(err.Error(), "Chrome exited") {
		t.Errorf("err = %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join("reports", "screenshots")); len(entries) != 0 {
		t.Errorf("a failed capture left %d files", len(entries))
	}
}

func TestWebViewportPrecedence(t *testing.T) {
	cfg := &config.Config{}
	v, err := webViewport(flagsCmd(t, nil), cfg)
	if err != nil || v.String() != "1280x800" {
		t.Errorf("default = %v, %v", v, err)
	}
	cfg.Web.WindowSize = "1024x600"
	if v, err = webViewport(flagsCmd(t, nil), cfg); err != nil || v.String() != "1024x600" {
		t.Errorf("config = %v, %v", v, err)
	}
	if v, err = webViewport(flagsCmd(t, map[string]string{"window-size": "800x500"}), cfg); err != nil || v.String() != "800x500" {
		t.Errorf("flag = %v, %v", v, err)
	}
	cfg.Web.WindowSize = "huge"
	if _, err = webViewport(flagsCmd(t, nil), cfg); err == nil || !strings.Contains(err.Error(), "web.window_size") {
		t.Errorf("bad config value: err = %v", err)
	}
	if _, err = webViewport(flagsCmd(t, map[string]string{"window-size": "10x10"}), &config.Config{}); err == nil || !strings.Contains(err.Error(), "--window-size") {
		t.Errorf("bad flag value: err = %v", err)
	}
}

func TestWindowSizeNeedsAWebRunAndAGoodValue(t *testing.T) {
	if err := refuseWebCombinations(flagsCmd(t, map[string]string{"window-size": "1280x800"}), &config.Config{}, ""); err == nil {
		t.Error("--window-size without a web run was accepted")
	}
	if err := refuseWebCombinations(flagsCmd(t, map[string]string{"window-size": "bad"}), &config.Config{}, "build/web"); err == nil {
		t.Error("a bad --window-size was accepted")
	} else if _, ok := err.(UsageError); !ok {
		t.Errorf("not a usage error: %T", err)
	}
	if err := refuseWebCombinations(flagsCmd(t, map[string]string{"window-size": "1024x600"}), &config.Config{}, "build/web"); err != nil {
		t.Errorf("a good --window-size was refused: %v", err)
	}
}

// A picture waits for the page to settle first, as the agent's own capture does on a phone (so an animation that is half way is not what the picture shows):
// the agent's settled call goes out, and only after it the browser is asked.
func TestWebPictureWaitsForThePageToSettleFirst(t *testing.T) {
	shotDir(t)
	h := newWebHarness(t, true)
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Client.Screenshot(context.Background(), "after_tap"); err != nil {
		t.Fatal(err)
	}
	got := h.browser.eventLog()
	if len(got) != 3 || got[0] != "settled" || got[1] != "animations" || got[2] != "shot" {
		t.Errorf("order = %v, want [settled animations shot]", got)
	}
}

// A page that cannot settle (an error, or no answer) does not stop the picture.
func TestWebPictureIsTakenEvenWhenTheSettledCallFails(t *testing.T) {
	shotDir(t)
	h := newWebHarness(t, true)
	h.browser.settleErr = "agent busy"
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path, err := s.Client.Screenshot(context.Background(), "x")
	if err != nil {
		t.Fatalf("the picture was not taken: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	if got := h.browser.eventLog(); len(got) != 3 || got[0] != "settled" || got[1] != "animations" || got[2] != "shot" {
		t.Errorf("order = %v, want [settled animations shot]", got)
	}
}

// A page that never answers the settle calls does not stop the picture: it is taken after the one settle bound (3 s), not after each wait's own bound.
func TestWebPictureIsTakenWhenThePageNeverAnswersTheSettleCalls(t *testing.T) {
	shotDir(t)
	h := newWebHarness(t, true)
	h.browser.silent = true
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	path, err := s.Client.Screenshot(ctx, "silent")
	took := time.Since(start)
	if err != nil {
		t.Fatalf("the picture was not taken: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	if took < webSettleBound-100*time.Millisecond {
		t.Errorf("the picture came after %s: it did not wait for the settle bound", took)
	}
	if took > webSettleBound+2*time.Second {
		t.Errorf("the picture came after %s, want about %s", took, webSettleBound)
	}
	// no animations call once the bound is spent: give a late one time to reach the fake's reader before looking
	time.Sleep(300 * time.Millisecond) // a margin for a late call to arrive, not a synchronisation
	for _, e := range h.browser.eventLog() {
		if e == "animations" {
			t.Errorf("an animations call was sent after the settle bound was spent: %v", h.browser.eventLog())
		}
	}
	if got := h.browser.eventLog(); len(got) == 0 || got[len(got)-1] != "shot" {
		t.Errorf("events = %v, want the browser asked last", got)
	}
}

// A settle that fails is traced (with -v) and does not stop the picture.
func TestWebSettleFailureIsTraced(t *testing.T) {
	shotDir(t)
	h := newWebHarness(t, true)
	h.browser.settleErr = "agent busy"
	s, err := startWebSession(context.Background(), h.st, buildDir(t), "", "", 5*time.Second, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var lines []string
	s.Client.(*webPageClient).trace = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	if _, err := s.Client.Screenshot(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || !strings.Contains(lines[0], "settle before the picture") || !strings.Contains(lines[0], "agent busy") {
		t.Errorf("trace = %q", lines)
	}
}
