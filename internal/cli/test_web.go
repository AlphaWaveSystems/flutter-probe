package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/webrun"
)

// A Flutter web run (`probe test --web-dir <dir>`): the CLI serves the profile build on loopback, starts a headless Chrome on it and takes the one
// connection the page opens out to the CLI. After that the run is the same as on a phone, with no device behind it. See internal/webrun.

// webBrowser is the part of *webrun.Browser the run uses; a test gives it a stand-in.
type webBrowser interface {
	Navigate(ctx context.Context, pageURL string) error
	SetViewport(width, height int) error
	Screenshot(ctx context.Context) ([]byte, error)
	Close() error
	Done() <-chan struct{}
}

// webStack is what a web run touches outside the CLI, so a test can replace it.
type webStack struct {
	start   func(dir string) (webServer, error)
	chrome  func(flagPath, cfgPath string) (path string, source webrun.ChromeSource, err error)
	version func(ctx context.Context, chrome string) (webrun.ChromeVersion, error)
	launch  func(chrome string, onStarted func(webBrowser)) (webBrowser, error) // onStarted is called as soon as Chrome runs, before launch returns
}

// webServer is the part of *webrun.Server the run uses.
type webServer interface {
	PageURL() string
	Wait(ctx context.Context) (*probelink.Client, error)
	Close() error
}

func realWebStack() webStack {
	return webStack{
		start: func(dir string) (webServer, error) {
			s, err := webrun.Start(dir)
			if err != nil {
				return nil, err
			}
			return s, nil
		},
		chrome: func(flagPath, cfgPath string) (string, webrun.ChromeSource, error) {
			return webrun.FindChrome(flagPath, cfgPath, webrun.DefaultChromeEnv())
		},
		version: webrun.GetChromeVersion,
		launch: func(chrome string, onStarted func(webBrowser)) (webBrowser, error) {
			b, err := webrun.LaunchWith(chrome, func(b *webrun.Browser) { onStarted(b) })
			if err != nil {
				return nil, err
			}
			return b, nil
		},
	}
}

// webSession is a running web run: the connection to the page and what to stop afterwards.
type webSession struct {
	Client   probelink.ProbeClient // the page connection; its pictures are taken by the browser (webPageClient)
	Browser  string                // the exact browser build, "Chrome/159.0.8154.110"; recorded in every report
	Viewport string                // the page size, "1280x800"; pictures have this size
	close    func()
}

// Close ends the page connection, the browser the run started and the server, in that order.
func (w *webSession) Close() { w.close() }

// webRunDir is the build folder of a web run: --web-dir, else web.dir of probe.yaml. Empty means this is not a web run.
func webRunDir(cmd *cobra.Command, cfg *config.Config) string {
	if d, _ := cmd.Flags().GetString("web-dir"); strings.TrimSpace(d) != "" {
		return strings.TrimSpace(d)
	}
	return strings.TrimSpace(cfg.Web.Dir)
}

// refuseWebCombinations refuses the options that mean a device or several runs, before anything starts. A web run has one browser, no device and no
// device farm; --chrome only means something with a web run.
func refuseWebCombinations(cmd *cobra.Command, cfg *config.Config, webDir string) error {
	flags := cmd.Flags()
	chrome, _ := flags.GetString("chrome")
	size, _ := flags.GetString("window-size")
	if webDir == "" {
		if chrome != "" {
			return UsageError{errors.New("--chrome needs a web run: give --web-dir <build folder> (or web.dir in probe.yaml)")}
		}
		if strings.TrimSpace(size) != "" {
			return UsageError{errors.New("--window-size needs a web run: give --web-dir <build folder> (or web.dir in probe.yaml)")}
		}
		return nil
	}
	if _, err := webViewport(cmd, cfg); err != nil {
		return UsageError{err}
	}
	no := func(what string) error {
		return UsageError{fmt.Errorf("%s cannot be used with a web run (--web-dir): a web run has one browser and no device", what)}
	}
	if s, _ := flags.GetString("device"); s != "" {
		return no("--device")
	}
	if s, _ := flags.GetString("devices"); s != "" {
		return no("--devices")
	}
	if b, _ := flags.GetBool("parallel"); b {
		return no("--parallel")
	}
	for _, n := range []string{"shard-split", "shard-all"} {
		if v, _ := flags.GetInt(n); v != 0 {
			return no("--" + n)
		}
	}
	if s, _ := flags.GetString("locales"); strings.TrimSpace(s) != "" {
		return no("--locales")
	}
	if s, _ := flags.GetString("locale"); strings.TrimSpace(s) != "" {
		return no("--locale")
	}
	if s, _ := flags.GetString("cloud-provider"); s != "" || cfg.Cloud.Provider != "" {
		return no("a cloud provider")
	}
	if a, _ := flags.GetStringArray("composite-device"); len(a) > 0 || len(cfg.Composite.Devices) > 0 {
		return no("composite devices")
	}
	noVideo, _ := flags.GetBool("no-video") // an explicit --no-video clears defaults.video, as on a phone run
	if b, _ := flags.GetBool("video"); b || (cfg.Defaults.VideoEnabled && !noVideo) {
		return no("video recording (--video or defaults.video)")
	}
	// settings of the device and cloud paths: refused when given on the command line (the user meant them for this run); from probe.yaml they are general
	// defaults for every platform and a web run ignores them
	for _, n := range []string{"dial-timeout", "token-timeout", "reconnect-delay", "adb", "flutter", "relay", "no-relay", "cloud-url", "video-resolution", "video-framerate", "relay-url", "relay-token", "relay-session-id", "cloud-app", "cloud-device", "cloud-key", "cloud-secret"} {
		if f := flags.Lookup(n); f != nil && f.Changed {
			return no("--" + n)
		}
	}
	if b, _ := flags.GetBool("record"); b {
		return no("--record (not supported on the web yet)")
	}
	if b, _ := flags.GetBool("redact-screenshots"); b {
		return no("--redact-screenshots (a picture of a page cannot be redacted yet)")
	}
	if f := flags.Lookup("screenshot-source"); f != nil && f.Changed {
		return no("--screenshot-source (the browser takes the picture of the page; there is no device screen or app surface to choose)")
	}
	for _, n := range []string{"port", "agent-port", "driver-port"} {
		if v, _ := flags.GetInt(n); v != 0 {
			return no("--" + n)
		}
	}
	for _, n := range []string{"host", "token", "app-path"} {
		if v, _ := flags.GetString(n); v != "" {
			return no("--" + n)
		}
	}
	if g, _ := flags.GetStringSlice("grant"); len(g) > 0 {
		return no("--grant")
	}
	if b, _ := flags.GetBool("no-grant-on-clear"); b {
		return no("--no-grant-on-clear")
	}
	if b, _ := flags.GetBool("upload-dry-run"); b {
		return no("--upload-dry-run")
	}
	if v, _ := flags.GetString("pay"); v != "" {
		return no("--pay (an upload of the results)")
	}
	if v, _ := flags.GetString("cloud-token"); v != "" || cfg.Cloud.Token != "" {
		return no("a cloud upload token (--cloud-token or cloud.token)")
	}
	if b, _ := flags.GetBool("upload-report"); b || cfg.Hosted.UploadReport {
		return no("an upload of the report (--upload-report or hosted.upload_report)")
	}
	if b, _ := flags.GetBool("upload-local"); b {
		return no("--upload-local")
	}
	return nil
}

// startWebSession starts the server, the browser and waits for the page. Every step that fails stops what was started before it.
func startWebSession(ctx context.Context, st webStack, dir, chromeFlag, chromeCfg string, wait time.Duration, w io.Writer) (*webSession, error) {
	return startWebSessionAt(ctx, st, dir, chromeFlag, chromeCfg, webrun.Viewport{}, wait, w)
}

// startWebSessionAt is startWebSession with the page size (the zero value is the default, 1280x800).
func startWebSessionAt(ctx context.Context, st webStack, dir, chromeFlag, chromeCfg string, view webrun.Viewport, wait time.Duration, w io.Writer) (_ *webSession, err error) {
	view = view.Or()
	if err := view.Valid(); err != nil {
		return nil, err
	}
	srv, err := st.start(dir)
	if err != nil {
		return nil, fmt.Errorf("web build folder %q: %w", dir, err)
	}
	// What to stop, in the order it was started. A forced exit (second Ctrl-C) runs the same stop from the signal handler while this function may
	// still be starting things: the stops are guarded, run once, and a stop added after that ran is run at once.
	var (
		mu      sync.Mutex
		stops   []func()
		stopped bool
	)
	add := func(f func()) {
		mu.Lock()
		if stopped {
			mu.Unlock()
			f()
			return
		}
		stops = append(stops, f)
		mu.Unlock()
	}
	stopAll := func() {
		mu.Lock()
		if stopped {
			mu.Unlock()
			return
		}
		stopped = true
		todo := stops
		stops = nil
		mu.Unlock()
		for i := len(todo) - 1; i >= 0; i-- {
			todo[i]()
		}
	}
	add(func() { _ = srv.Close() })
	setForcedExitCleanup(stopAll) // from the first thing started; Chrome itself is registered by the launch hook (see LaunchWith for the gaps that remain)
	defer func() {
		if err != nil {
			stopAll()
			setForcedExitCleanup(nil)
		}
	}()

	chrome, source, err := st.chrome(chromeFlag, chromeCfg)
	if err != nil {
		return nil, err
	}
	ver, err := st.version(ctx, chrome)
	if err != nil {
		return nil, fmt.Errorf("reading the version of the Chrome from %s: %w", source, err)
	}
	if ver.Older() {
		statusWarn(w, "%s is older than Chrome %d, the version this was tried with; the run goes on", ver, webrun.TestedChromeMajor)
	}
	statusInfo(w, "Browser: %s (headless, from %s)", ver, source)

	// the stop for Chrome is registered by launch itself the moment the process runs, under the same lock as stopAll: a forced exit during the launch
	// ends it, and if the stop already ran, add closes the browser at once
	b, err := st.launch(chrome, func(b webBrowser) { add(func() { _ = b.Close() }) })
	if err != nil {
		return nil, fmt.Errorf("starting Chrome: %w", err)
	}

	if err := b.SetViewport(view.Width, view.Height); err != nil {
		return nil, fmt.Errorf("setting the page size: %w", err)
	}
	// the page address carries the session token: it goes to Chrome over the pipe and is never printed
	if err := b.Navigate(ctx, srv.PageURL()); err != nil {
		return nil, fmt.Errorf("opening the page in Chrome: %w", err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	go func() {
		select {
		case <-b.Done():
			cancel() // Chrome ended: there is nobody to wait for
		case <-waitCtx.Done():
		}
	}()
	client, err := srv.Wait(waitCtx)
	if err != nil {
		select {
		case <-b.Done():
			return nil, errors.New("the browser (Chrome) exited before the page connected")
		default:
		}
		if errors.Is(err, webrun.ErrOriginRefused) {
			return nil, err
		}
		return nil, fmt.Errorf("the page did not connect to the CLI within %s: %w — is the build in %q a profile build made with --dart-define=PROBE_AGENT=true, and does the app call ProbeAgent.start()?", wait, err, dir)
	}
	add(func() { client.Close() })
	pageClient := &webPageClient{ProbeClient: client, shot: b.Screenshot, w: view.Width, h: view.Height}
	return &webSession{Client: pageClient, Browser: ver.String(), Viewport: view.String(), close: stopAll}, nil
}

// webViewport is the page size of a web run: --window-size, else web.window_size of probe.yaml, else 1280x800.
func webViewport(cmd *cobra.Command, cfg *config.Config) (webrun.Viewport, error) {
	s, _ := cmd.Flags().GetString("window-size")
	from := "--window-size"
	if strings.TrimSpace(s) == "" {
		s, from = cfg.Web.WindowSize, "web.window_size"
	}
	v, err := webrun.ParseViewport(s)
	if err != nil {
		return webrun.Viewport{}, fmt.Errorf("%s: %w", from, err)
	}
	return v, nil
}

// webChromeFlag is the value of --chrome.
func webChromeFlag(cmd *cobra.Command) string {
	p, _ := cmd.Flags().GetString("chrome")
	return strings.TrimSpace(p)
}

// A second Ctrl-C ends the process with os.Exit, which skips every defer: the browser of a web run would stay up with its temporary profile.
// The run registers what to close here, and the signal handler runs it before it exits.
var forcedExit struct {
	mu sync.Mutex
	fn func()
}

func setForcedExitCleanup(fn func()) {
	forcedExit.mu.Lock()
	forcedExit.fn = fn
	forcedExit.mu.Unlock()
}

func runForcedExitCleanup() {
	forcedExit.mu.Lock()
	fn := forcedExit.fn
	forcedExit.fn = nil
	forcedExit.mu.Unlock()
	if fn != nil {
		fn()
	}
}
