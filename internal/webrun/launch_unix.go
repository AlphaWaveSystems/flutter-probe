//go:build !windows

package webrun

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	toChrome io.WriteCloser
	replies  chan pipeReply
	exited   chan struct{}

	mu     sync.Mutex
	nextID int
	closed bool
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
func Launch(chromePath string) (*Browser, error) {
	profile, err := os.MkdirTemp("", profilePrefix)
	if err != nil {
		return nil, fmt.Errorf("webrun: temporary profile: %w", err)
	}
	b := &Browser{profile: profile, replies: make(chan pipeReply, 16), exited: make(chan struct{})}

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
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.mu.Unlock()
	msg, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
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
				return nil, fmt.Errorf("webrun: Chrome refused %s: %s", method, rep.Error.Message)
			}
			return rep.Result, nil
		case <-b.exited:
			return nil, errors.New("webrun: Chrome exited")
		case <-ctx.Done():
			return nil, fmt.Errorf("webrun: %s: %w", method, ctx.Err())
		}
	}
}

// Navigate opens pageURL in a new tab, over the pipe. The URL (it holds the session token) is never in an error message.
func (b *Browser) Navigate(ctx context.Context, pageURL string) error {
	if _, err := b.call(ctx, "Target.createTarget", map[string]any{"url": pageURL}); err != nil {
		return redact(err, pageURL)
	}
	return nil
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
	case <-time.After(2 * time.Second):
		// only the group of the process started here (Setpgid made its pid the group id)
		_ = syscall.Kill(-b.cmd.Process.Pid, syscall.SIGKILL)
		<-b.exited
	}
	// Chrome's helper processes share the group: end what is left of it too (the group id is only ours while a member lives, and the leader is waited for above)
	_ = syscall.Kill(-b.cmd.Process.Pid, syscall.SIGKILL)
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
	if err := checkProfilePath(b.profile); err != nil {
		return err
	}
	return os.RemoveAll(b.profile)
}

// checkProfilePath says whether p is a directory Launch made, and so one removeProfile may delete. It only reads
// (Lstat) and never deletes, so a test can hand it any path, "/" and the home folder included. Refused: empty,
// relative or unclean paths, a final name that does not start with profilePrefix (this also refuses "/", the home
// folder and the parent of a temporary directory), a symlink (even one named like a profile that points elsewhere)
// and anything that is not a directory. A path that does not exist passes: there is then nothing to remove.
func checkProfilePath(p string) error {
	errUnexpected := errors.New("webrun: refusing to remove an unexpected profile path")
	if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p || !strings.HasPrefix(filepath.Base(p), profilePrefix) {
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
