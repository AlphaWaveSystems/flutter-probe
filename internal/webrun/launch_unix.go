//go:build !windows

package webrun

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// profilePrefix names the temporary profile directories made here; removeProfile refuses any other name.
const profilePrefix = "probe-web-chrome-"

// Browser is a headless Chrome this process started, with its own temporary profile. It is reached over --remote-debugging-pipe, not over a debugging
// port: a port on loopback lets any local process attach and read the page (its token included); a pipe belongs to this process alone. Close ends exactly
// this Chrome (its own process group) and removes exactly this profile directory.
type Browser struct {
	cmd      *exec.Cmd
	profile  string
	tmp      string         // the temporary directory the profile was made in (os.TempDir() at Launch): the only parent removeProfile accepts
	killGrp  func(pgid int) // ends a process group; a test replaces it to see when it is called
	toChrome io.WriteCloser
	replies  chan pipeReply
	exited   chan struct{}

	mu      sync.Mutex
	nextID  int
	closed  bool
	viewW   int // the page's size in CSS pixels (SetViewport; DefaultViewportWidth until then)
	viewH   int
	session string   // the debugging session of the page tab, set by Navigate
	secrets []string // the page address and its fragment (the session token is in it): removed from every error Chrome's answers put in a message
}

type pipeReply struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// chromeArgs are the command-line flags. The page address is never among them: it carries the session token, and a command line is readable by every
// local user.
func chromeArgs(profile string) []string {
	return []string{
		"--headless=new",
		"--user-data-dir=" + profile,
		"--remote-debugging-pipe",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-background-networking",
		"--disable-sync",
		"--disable-component-update",
		"--mute-audio",
		"about:blank",
	}
}

// Launch starts a headless Chrome from chromePath with a new temporary profile. Call Close to end it.
func Launch(chromePath string) (*Browser, error) { return LaunchWith(chromePath, nil) }

// LaunchWith is Launch with a hook: onStarted (when not nil) is called, from the goroutine that called LaunchWith, as soon as the process runs and the
// Browser can be closed, before LaunchWith returns. A caller that must end Chrome from another goroutine (a forced exit) registers the Browser there.
// Two gaps remain: between the fork/exec inside cmd.Start and the call, Chrome runs without being known to the caller, so a forced exit in that span
// ends the process without closing Chrome (whether Chrome then exits when its pipe closes is unverified); and between MkdirTemp and
// cmd.Start the profile directory exists but nothing is registered, so an exit there leaves an empty profile directory behind.
func LaunchWith(chromePath string, onStarted func(*Browser)) (*Browser, error) {
	// absolute, so that a relative TMPDIR still gives an absolute profile path (removeProfile refuses relative ones) and the profile does not depend on the working directory later
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil {
		return nil, fmt.Errorf("webrun: temporary directory: %w", err)
	}
	profile, err := os.MkdirTemp(tmp, profilePrefix)
	if err != nil {
		return nil, fmt.Errorf("webrun: temporary profile: %w", err)
	}
	b := &Browser{viewW: DefaultViewportWidth, viewH: DefaultViewportHeight, profile: profile, tmp: tmp, replies: make(chan pipeReply, 16), exited: make(chan struct{}), killGrp: killGroup}

	// fd 3 of the child is what Chrome reads, fd 4 is what it writes
	childRead, toChrome, err := os.Pipe()
	if err != nil {
		_ = b.removeProfile()
		return nil, err
	}
	fromChrome, childWrite, err := os.Pipe()
	if err != nil {
		childRead.Close()
		toChrome.Close()
		_ = b.removeProfile()
		return nil, err
	}
	cmd := exec.Command(chromePath, chromeArgs(profile)...)
	cmd.ExtraFiles = []*os.File{childRead, childWrite}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		for _, f := range []*os.File{childRead, toChrome, fromChrome, childWrite} {
			f.Close()
		}
		_ = b.removeProfile()
		return nil, fmt.Errorf("webrun: start Chrome: %w", err)
	}
	childRead.Close()
	childWrite.Close()
	b.cmd = cmd
	b.toChrome = toChrome

	go func() { _ = cmd.Wait(); close(b.exited) }()
	go b.readReplies(fromChrome)
	if onStarted != nil {
		onStarted(b)
	}
	return b, nil
}

// readReplies reads the NUL-terminated JSON messages Chrome writes and keeps the answers (events are dropped).
func (b *Browser) readReplies(r io.ReadCloser) {
	defer r.Close()
	defer close(b.replies)
	br := bufio.NewReader(r)
	for {
		msg, err := br.ReadBytes(0)
		if len(msg) > 1 {
			var rep pipeReply
			if json.Unmarshal(msg[:len(msg)-1], &rep) == nil && rep.ID != 0 {
				select {
				case b.replies <- rep:
				case <-b.exited:
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (b *Browser) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return b.callIn(ctx, "", method, params)
}

// callIn is call for the page session (sessionID from Target.attachToTarget); an empty sessionID talks to the browser itself.
func (b *Browser) callIn(ctx context.Context, sessionID, method string, params any) (json.RawMessage, error) {
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.mu.Unlock()
	req := map[string]any{"id": id, "method": method, "params": params}
	if sessionID != "" {
		req["sessionId"] = sessionID
	}
	msg, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := b.toChrome.Write(append(msg, 0)); err != nil {
		return nil, fmt.Errorf("webrun: write to Chrome: %w", err)
	}
	for {
		select {
		case rep, ok := <-b.replies:
			if !ok {
				return nil, errors.New("webrun: Chrome closed its debugging pipe")
			}
			if rep.ID != id {
				continue
			}
			if rep.Error != nil {
				b.mu.Lock()
				secrets := b.secrets
				b.mu.Unlock()
				err := fmt.Errorf("webrun: Chrome refused %s: %s", method, rep.Error.Message)
				for _, s := range secrets {
					err = redact(err, s)
				}
				return nil, err
			}
			return rep.Result, nil
		case <-b.exited:
			return nil, errors.New("webrun: Chrome exited")
		case <-ctx.Done():
			return nil, fmt.Errorf("webrun: %s: %w", method, ctx.Err())
		}
	}
}

// SetViewport sets the page's size in CSS pixels. It must be called before Navigate.
func (b *Browser) SetViewport(width, height int) error {
	if width < MinViewport || width > MaxViewport || height < MinViewport || height > MaxViewport {
		return fmt.Errorf("webrun: the page size %dx%d is outside %d..%d", width, height, MinViewport, MaxViewport)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.session != "" {
		return errors.New("webrun: the page size cannot change after the page was opened")
	}
	b.viewW, b.viewH = width, height
	return nil
}

// Viewport is the size of the page in CSS pixels.
func (b *Browser) Viewport() (width, height int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.viewW, b.viewH
}

// Navigate opens pageURL in a new tab, over the pipe, at the size set by SetViewport (the scale factor is 1, so a picture's pixels are CSS pixels). The
// URL (it holds the session token) is only ever sent in the last step and is never in an error message.
func (b *Browser) Navigate(ctx context.Context, pageURL string) error {
	b.mu.Lock()
	b.secrets = pageSecrets(pageURL)
	b.mu.Unlock()
	w, h := b.Viewport()
	raw, err := b.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		return redact(err, pageURL)
	}
	var tgt struct {
		TargetID string `json:"targetId"`
	}
	if json.Unmarshal(raw, &tgt) != nil || tgt.TargetID == "" {
		return errors.New("webrun: Chrome gave no tab")
	}
	raw, err = b.call(ctx, "Target.attachToTarget", map[string]any{"targetId": tgt.TargetID, "flatten": true})
	if err != nil {
		return redact(err, pageURL)
	}
	var att struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(raw, &att) != nil || att.SessionID == "" {
		return errors.New("webrun: Chrome gave no session for the tab")
	}
	if _, err := b.callIn(ctx, att.SessionID, "Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": h, "deviceScaleFactor": 1, "mobile": false}); err != nil {
		return redact(err, pageURL)
	}
	raw, err = b.callIn(ctx, att.SessionID, "Page.navigate", map[string]any{"url": pageURL})
	if err != nil {
		return redact(err, pageURL)
	}
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if json.Unmarshal(raw, &nav) == nil && nav.ErrorText != "" {
		return redact(fmt.Errorf("webrun: Chrome could not open the page: %s", nav.ErrorText), pageURL)
	}
	b.mu.Lock()
	b.session = att.SessionID
	b.mu.Unlock()
	return nil
}

// A capture that Chrome answers with "Not attached to an active page" is tried again: shotTries tries, shotRetryEvery apart (about 1.8 s of waiting).
const (
	shotTries      = 10
	shotRetryEvery = 200 * time.Millisecond
)

// shotWait waits d between two tries and returns an error when ctx ends first. A variable so that a test can see the waits without sitting through them.
var shotWait = func(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Screenshot returns a PNG of the page as it is now: the whole viewport (width by height from Viewport), taken by the browser itself over the pipe. It
// shows what a person would see in that window, which the agent cannot capture inside a web page.
func (b *Browser) Screenshot(ctx context.Context) ([]byte, error) {
	b.mu.Lock()
	session := b.session
	b.mu.Unlock()
	if session == "" {
		return nil, errors.New("webrun: no page is open yet")
	}
	var raw json.RawMessage
	var err error
	// right after the page is opened Chrome may still be committing the navigation and answers "Not attached to an active page": try again briefly
	for try := 0; try < shotTries; try++ {
		raw, err = b.callIn(ctx, session, "Page.captureScreenshot", map[string]any{"format": "png"})
		if err == nil || !strings.Contains(err.Error(), "Not attached to an active page") {
			break
		}
		if try == shotTries-1 {
			break // the last try failed: nothing to wait for
		}
		if waitErr := shotWait(ctx, shotRetryEvery); waitErr != nil {
			return nil, err
		}
	}
	if err != nil {
		return nil, err
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Data == "" {
		return nil, errors.New("webrun: Chrome returned no picture")
	}
	png, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil || len(png) < 8 || string(png[:8]) != "\x89PNG\r\n\x1a\n" {
		return nil, errors.New("webrun: Chrome returned something that is not a PNG")
	}
	return png, nil
}

// pageSecrets are the strings of a page address that must not reach a message: the whole address and its fragment, which holds the token.
func pageSecrets(pageURL string) []string {
	out := []string{pageURL}
	if i := strings.Index(pageURL, "#"); i >= 0 && i+1 < len(pageURL) {
		frag := pageURL[i+1:]
		out = append(out, frag)
		// Chrome may echo only the token, so the token value (as written in the address and decoded) is a secret of its own
		// ParseQuery returns the pairs it could read together with the error for the one it could not, so q is used either way: a bad pair must not
		// drop the token from the secrets
		q, _ := url.ParseQuery(frag)
		if tok := q.Get("probe_token"); tok != "" {
			out = append(out, tok, url.QueryEscape(tok))
		}
	}
	return out
}

func redact(err error, secret string) error {
	if secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), secret, "***"))
}

// Close ends this Chrome and removes its profile directory. It asks Chrome to close, waits briefly, then kills the process group this package created. It
// touches no other process and no other directory. Safe to call more than once.
func (b *Browser) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = b.call(ctx, "Browser.close", map[string]any{})
	select {
	case <-b.exited:
		// Chrome ended by itself. The group is NOT signalled now: the leader has been reaped, so its pid (the group id) may already belong to another
		// process. Nothing here shows that Chrome ended its helpers on a clean exit; any that are left are not ended by this package.
	case <-time.After(2 * time.Second):
		// Chrome hung. While exited is open the leader has not been reaped, so the group id is still ours: end the group (the helpers go with it). The check
		// below narrows the window but is not atomic with the kill: the goroutine that reaps the leader can run between them. A group that is not ours could
		// only be hit if the pid were reused as a group leader in that gap, which is very unlikely.
		select {
		case <-b.exited: // it ended between the timer and here: the leader is gone, signal nothing
		default:
			b.killGrp(b.cmd.Process.Pid)
			<-b.exited
		}
	}
	b.toChrome.Close()
	return b.removeProfile()
}

// Pid is the process id of the Chrome started here.
func (b *Browser) Pid() int { return b.cmd.Process.Pid }

// ProfileDir is the temporary profile directory this Browser created.
func (b *Browser) ProfileDir() string { return b.profile }

// Done is closed when the Chrome process has exited, whoever ended it.
func (b *Browser) Done() <-chan struct{} { return b.exited }

func (b *Browser) removeProfile() error {
	if err := checkProfilePath(b.profile, b.tmp); err != nil {
		return err
	}
	return os.RemoveAll(b.profile)
}

// killGroup ends the process group pgid. Only Close calls it, with the pid of the Chrome it started (Setpgid made that pid the group id).
func killGroup(pgid int) { _ = syscall.Kill(-pgid, syscall.SIGKILL) }

// checkProfilePath says whether p is a directory Launch made, and so one removeProfile may delete: a direct child of tmp (the temporary directory
// Launch used) named with profilePrefix. It only reads (Lstat) and never deletes, so a test can hand it any path, "/" and the home folder included.
// Refused: empty, relative or unclean paths, a parent other than tmp (this also refuses "/", the home folder and the parent of tmp), a final name
// that does not start with profilePrefix, a symlink (even one named like a profile that points elsewhere) and anything that is not a directory.
// A path that does not exist passes: there is then nothing to remove.
func checkProfilePath(p, tmp string) error {
	errUnexpected := errors.New("webrun: refusing to remove an unexpected profile path")
	if p == "" || tmp == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p || filepath.Dir(p) != tmp || !strings.HasPrefix(filepath.Base(p), profilePrefix) {
		return errUnexpected
	}
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return errUnexpected
	}
	return nil
}
