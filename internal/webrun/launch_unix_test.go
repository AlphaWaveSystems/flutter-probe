//go:build !windows

package webrun

import (
	"bufio"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets this test binary stand in for Chrome: Launch runs os.Args[0] with Chrome's flags, and with FAKE_CHROME set the binary behaves like a
// Chrome that speaks the debugging pipe (reads NUL-terminated JSON on fd 3, answers on fd 4).
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_CHROME"); mode != "" {
		runFakeChrome(mode)
		return
	}
	os.Exit(m.Run())
}

func runFakeChrome(mode string) {
	out := os.Getenv("FAKE_OUT")
	_ = os.WriteFile(filepath.Join(out, "args"), []byte(strings.Join(os.Args[1:], "\n")), 0o600)
	if mode == "exit" {
		os.Exit(7)
	}
	if mode == "child" {
		c := exec.Command("sleep", "300") // same process group as the fake Chrome, like a helper process
		_ = c.Start()
		_ = os.WriteFile(filepath.Join(out, "child"), []byte(strconv.Itoa(c.Process.Pid)), 0o600)
	}
	nShots, lastURL := 0, ""
	in := bufio.NewReader(os.NewFile(3, "from-probe"))
	w := os.NewFile(4, "to-probe")
	for {
		msg, err := in.ReadBytes(0)
		if err != nil {
			return
		}
		var req struct {
			ID        int            `json:"id"`
			Method    string         `json:"method"`
			SessionID string         `json:"sessionId"`
			Params    map[string]any `json:"params"`
		}
		if json.Unmarshal(msg[:len(msg)-1], &req) != nil {
			continue
		}
		switch req.Method {
		case "Target.createTarget":
			b, _ := json.Marshal(req.Params)
			_ = os.WriteFile(filepath.Join(out, "target"), b, 0o600)
			w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"result":{"targetId":"t1"}}`), 0))
		case "Target.attachToTarget":
			w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"result":{"sessionId":"s1"}}`), 0))
		case "Emulation.setDeviceMetricsOverride":
			b, _ := json.Marshal(req.Params)
			_ = os.WriteFile(filepath.Join(out, "metrics"), b, 0o600)
			w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"result":{}}`), 0))
		case "Page.navigate":
			u, _ := req.Params["url"].(string)
			if u == "REFUSE" {
				w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"error":{"message":"bad url `+u+`"}}`), 0))
				continue
			}
			if u == "NXDOMAIN" {
				w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"result":{"errorText":"net::ERR_NAME_NOT_RESOLVED for `+u+`"}}`), 0))
				continue
			}
			_ = os.WriteFile(filepath.Join(out, "url"), []byte(u), 0o600)
			lastURL = u
			w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"result":{"frameId":"f1"}}`), 0))
		case "Page.captureScreenshot":
			if req.SessionID != "s1" {
				w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"error":{"message":"no session"}}`), 0))
				continue
			}
			b, _ := json.Marshal(req.Params)
			_ = os.WriteFile(filepath.Join(out, "shot"), b, 0o600)
			nShots++
			_ = os.WriteFile(filepath.Join(out, "shotcalls"), []byte(strconv.Itoa(nShots)), 0o600)
			if f, err := os.OpenFile(filepath.Join(out, "shottimes"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil { // when each capture arrived, for the tests that look at the gaps
				_, _ = f.WriteString(strconv.FormatInt(time.Now().UnixNano(), 10) + "\n")
				f.Close()
			}
			fail := func(msg string) {
				m, _ := json.Marshal(msg)
				w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"error":{"message":`+string(m)+`}}`), 0))
			}
			switch {
			case mode == "shot_retry2" && nShots <= 2, mode == "shot_never":
				fail("Not attached to an active page")
				continue
			case mode == "shot_other":
				fail("Internal error")
				continue
			case mode == "shot_echo":
				fail("cannot capture " + lastURL)
				continue
			case mode == "shot_echo_token": // only the token value, as a message about a bad session might
				if i := strings.Index(lastURL, "#"); i >= 0 {
					if q, err := url.ParseQuery(lastURL[i+1:]); err == nil {
						fail("bad session " + q.Get("probe_token"))
						continue
					}
				}
				fail("no token found in " + lastURL)
				continue
			}
			data := fakeShotPNG
			if mode == "badshot" {
				data = "bm90IGEgcG5n" // "not a png"
			}
			w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"result":{"data":"`+data+`"}}`), 0))
		case "Browser.close":
			if mode == "ignoreclose" || mode == "child" {
				continue // a Chrome that hangs: Close must kill it
			}
			w.Write(append([]byte(`{"id":`+strconv.Itoa(req.ID)+`,"result":{}}`), 0))
			os.Exit(0)
		}
	}
}

func startFake(t *testing.T, mode string) (*Browser, string) {
	t.Helper()
	out := t.TempDir()
	// the profile Launch makes goes under os.TempDir(): point that at this test's own folder, so nothing is made or removed anywhere else
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("FAKE_CHROME", mode)
	t.Setenv("FAKE_OUT", out)
	b, err := Launch(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b, out
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitDead(t *testing.T, pid int) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if !alive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("process %d is still alive", pid)
}

func waitFile(t *testing.T, p string) []byte {
	t.Helper()
	for i := 0; i < 100; i++ {
		if b, err := os.ReadFile(p); err == nil {
			return b
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no file %s", p)
	return nil
}

func TestLaunchFlagsAndNavigateOverThePipe(t *testing.T) {
	b, out := startFake(t, "normal")
	args := string(waitFile(t, filepath.Join(out, "args")))
	for _, want := range []string{"--headless=new", "--user-data-dir=" + b.ProfileDir(), "--remote-debugging-pipe", "--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-background-networking"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %s:\n%s", want, args)
		}
	}
	if strings.Contains(args, "remote-debugging-port") {
		t.Error("a debugging port must never be opened")
	}
	token := "SECRET-TOKEN-VALUE"
	page := "http://127.0.0.1:5555/#probe_ws=ws://127.0.0.1:5555/p&probe_token=" + token
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Navigate(ctx, page); err != nil {
		t.Fatal(err)
	}
	if got := string(waitFile(t, filepath.Join(out, "url"))); got != page {
		t.Fatalf("Chrome got %q", got)
	}
	// the token reached Chrome over the pipe only: it is in no argument
	if strings.Contains(args, token) || strings.Contains(args, "probe_token") || strings.Contains(args, "127.0.0.1:5555") {
		t.Fatalf("the page address is in the command line:\n%s", args)
	}
}

func TestNavigateErrorHoldsNoAddress(t *testing.T) {
	b, _ := startFake(t, "normal")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := b.Navigate(ctx, "REFUSE")
	if err == nil {
		t.Fatal("expected the refusal")
	}
	if strings.Contains(err.Error(), "REFUSE") && !strings.Contains(err.Error(), "***") {
		t.Fatalf("the address is in the error: %v", err)
	}
}

func TestCloseEndsOnlyOurChromeAndProfile(t *testing.T) {
	// a bystander process and a bystander directory next to ours
	bystander := exec.Command("sleep", "300")
	if err := bystander.Start(); err != nil {
		t.Skip("no sleep")
	}
	defer func() { _ = bystander.Process.Kill(); _ = bystander.Wait() }()
	other := t.TempDir()
	_ = os.WriteFile(filepath.Join(other, "keep"), []byte("x"), 0o600)
	userProfile := filepath.Join(t.TempDir(), "user-chrome-profile")
	if err := os.Mkdir(userProfile, 0o700); err != nil {
		t.Fatal(err)
	}

	b, _ := startFake(t, "normal")
	pid, profile := b.Pid(), b.ProfileDir()
	if _, err := os.Stat(profile); err != nil {
		t.Fatalf("no profile: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(profile), profilePrefix) {
		t.Fatalf("profile %q", profile)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	waitDead(t, pid)
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatalf("the profile is still there: %v", err)
	}
	if !alive(bystander.Process.Pid) {
		t.Fatal("Close ended a process it did not start")
	}
	if _, err := os.Stat(filepath.Join(other, "keep")); err != nil {
		t.Fatal("Close touched another directory")
	}
	if _, err := os.Stat(userProfile); err != nil {
		t.Fatal("Close touched another profile")
	}
	if err := b.Close(); err != nil {
		t.Fatalf("a second Close: %v", err)
	}
}

func TestCloseKillsAHungChromeAndItsHelpers(t *testing.T) {
	b, out := startFake(t, "child")
	childPid, _ := strconv.Atoi(string(waitFile(t, filepath.Join(out, "child"))))
	if !alive(childPid) {
		t.Fatal("the helper did not start")
	}
	pid, profile := b.Pid(), b.ProfileDir()
	start := time.Now()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 15*time.Second {
		t.Fatalf("Close took %v", time.Since(start))
	}
	waitDead(t, pid)
	waitDead(t, childPid)
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatal("the profile is still there")
	}
}

func TestChromeThatExitsAtOnce(t *testing.T) {
	b, _ := startFake(t, "exit")
	select {
	case <-b.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done was not closed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Navigate(ctx, "http://127.0.0.1:1/"); err == nil {
		t.Fatal("Navigate on a dead Chrome must fail")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.ProfileDir()); !os.IsNotExist(err) {
		t.Fatal("the profile is still there")
	}
}

func TestLaunchFailureLeavesNoProfile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if _, err := Launch("/nonexistent/chrome"); err == nil {
		t.Fatal("expected an error")
	}
	left, _ := filepath.Glob(filepath.Join(tmp, profilePrefix+"*"))
	if len(left) != 0 {
		t.Fatalf("a failed launch left a profile: %v", left)
	}
}

// The guard is tested through checkProfilePath, which only reads: the dangerous paths ("/", the home folder, the
// parent of the temporary directory) are handed to it and nothing can be deleted. Only paths inside this test's own
// t.TempDir() ever reach a function that deletes.
func TestProfileGuardRefusesOtherPaths(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, profilePrefix+"link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, profilePrefix+"file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	refused := map[string]string{
		"empty":                    "",
		"root":                     "/",
		"home folder":              home,
		"parent of the temp dir":   filepath.Dir(root),
		"the temp dir itself":      root,
		"relative":                 profilePrefix + "x",
		"relative with a prefix":   "relative/" + profilePrefix + "x",
		"unclean":                  root + "/../" + filepath.Base(root) + "/" + profilePrefix + "x",
		"symlink to outside":       link,
		"a file, not a directory":  file,
		"wrong name":               filepath.Join(root, "not-a-profile"),
		"right name, other folder": filepath.Join(t.TempDir(), profilePrefix+"x"),
		"right name, a level down": filepath.Join(outside, profilePrefix+"x"),
	}
	for name, p := range refused {
		if err := checkProfilePath(p, root); err == nil {
			t.Errorf("%s: checkProfilePath(%q) did not refuse", name, p)
		}
	}
	// the symlink and the folder it points at are still there after the checks (they only read)
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("the folder behind the symlink is gone")
	}
	good := filepath.Join(root, profilePrefix+"ok")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := checkProfilePath(good, root); err != nil {
		t.Errorf("a profile directory made here was refused: %v", err)
	}
}

// removeProfile itself: paths inside this test's own t.TempDir() only.
func TestRemoveProfileRefusesWithoutDeleting(t *testing.T) {
	keep := t.TempDir()
	// a relative path is read against the working directory: make that this test's folder too, so even a guard that failed could reach nothing else
	t.Chdir(keep)
	if err := os.WriteFile(filepath.Join(keep, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(keep, profilePrefix+"link")
	if err := os.Symlink(keep, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", "relative/" + profilePrefix + "x", keep, link} {
		b := &Browser{profile: p, tmp: keep}
		if err := b.removeProfile(); err == nil {
			t.Errorf("removeProfile(%q) did not refuse", p)
		}
	}
	if _, err := os.Stat(filepath.Join(keep, "f")); err != nil {
		t.Fatal("a refused removal deleted something")
	}
}

func TestRemoveProfileRemovesItsOwnDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), profilePrefix+"mine")
	if err := os.MkdirAll(filepath.Join(dir, "Default"), 0o700); err != nil {
		t.Fatal(err)
	}
	b := &Browser{profile: dir, tmp: filepath.Dir(dir)}
	if err := b.removeProfile(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the profile directory is still there")
	}
}

// The profile is made directly under os.TempDir() (here this test's own folder) and under nothing else.
func TestProfileIsMadeUnderTheTempDir(t *testing.T) {
	b, _ := startFake(t, "normal")
	tmp := filepath.Clean(os.Getenv("TMPDIR"))
	if filepath.Dir(b.ProfileDir()) != tmp || b.tmp != tmp {
		t.Fatalf("profile %q is not directly under %q (tmp %q)", b.ProfileDir(), tmp, b.tmp)
	}
	if err := checkProfilePath(b.ProfileDir(), b.tmp); err != nil {
		t.Fatalf("the guard refuses the profile Launch made: %v", err)
	}
}

// A Chrome that ended by itself has been reaped: its pid may belong to another process now, so Close must not signal the group.
func TestCloseDoesNotSignalTheGroupAfterAnExit(t *testing.T) {
	b, _ := startFake(t, "normal")
	var calls []int
	b.killGrp = func(pgid int) { calls = append(calls, pgid) }
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("Close signalled the process group %v after Chrome had exited", calls)
	}
	// and when Chrome died on its own before Close
	b2, _ := startFake(t, "exit")
	<-b2.Done()
	b2.killGrp = func(pgid int) { calls = append(calls, pgid) }
	if err := b2.Close(); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("Close signalled the group of a Chrome that was already gone: %v", calls)
	}
}

// A hung Chrome is still alive (not reaped) when Close ends its group, and the group is ended once, with this Chrome's pid.
func TestCloseEndsTheGroupOfAHungChromeOnce(t *testing.T) {
	b, out := startFake(t, "child")
	childPid, _ := strconv.Atoi(string(waitFile(t, filepath.Join(out, "child"))))
	pid := b.Pid()
	var calls []int
	b.killGrp = func(pgid int) {
		select {
		case <-b.exited:
			t.Error("the group was signalled after the leader was reaped")
		default:
		}
		calls = append(calls, pgid)
		killGroup(pgid) // the group of the Chrome this test started
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0] != pid {
		t.Fatalf("group signals = %v, want exactly [%d]", calls, pid)
	}
	waitDead(t, pid)
	waitDead(t, childPid)
}

// A relative TMPDIR still gives an absolute profile path, made under the folder that TMPDIR names from the working directory of the moment.
func TestRelativeTmpdirGivesAnAbsoluteProfile(t *testing.T) {
	t.Chdir(t.TempDir()) // the relative folder below is made inside this test's own temp dir
	if err := os.Mkdir("tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs("tmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CHROME", "normal")
	t.Setenv("FAKE_OUT", t.TempDir())
	t.Setenv("TMPDIR", "tmp")
	b, err := Launch(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if !filepath.IsAbs(b.ProfileDir()) || filepath.Dir(b.ProfileDir()) != want || b.tmp != want {
		t.Fatalf("profile %q, tmp %q, want an absolute path directly under %q", b.ProfileDir(), b.tmp, want)
	}
	if err := checkProfilePath(b.ProfileDir(), b.tmp); err != nil {
		t.Fatalf("the guard refuses the profile Launch made: %v", err)
	}
}

// fakeShotPNG is a 1x1 PNG, base64: what the fake Chrome answers Page.captureScreenshot with.
const fakeShotPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg=="

func TestNavigateSetsTheViewportThenOpensThePage(t *testing.T) {
	b, out := startFake(t, "normal")
	if err := b.SetViewport(1024, 600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	page := "http://127.0.0.1:5555/#probe_token=SECRET"
	if err := b.Navigate(ctx, page); err != nil {
		t.Fatal(err)
	}
	target := string(waitFile(t, filepath.Join(out, "target")))
	if strings.Contains(target, "SECRET") || !strings.Contains(target, "about:blank") {
		t.Errorf("the tab is made blank, the address is not in it: %s", target)
	}
	metrics := string(waitFile(t, filepath.Join(out, "metrics")))
	for _, want := range []string{`"width":1024`, `"height":600`, `"deviceScaleFactor":1`, `"mobile":false`} {
		if !strings.Contains(metrics, want) {
			t.Errorf("device metrics lack %s: %s", want, metrics)
		}
	}
	if got := string(waitFile(t, filepath.Join(out, "url"))); got != page {
		t.Errorf("the page opened was %q", got)
	}
	if w, h := b.Viewport(); w != 1024 || h != 600 {
		t.Errorf("viewport = %dx%d", w, h)
	}
	if err := b.SetViewport(800, 600); err == nil {
		t.Error("the size changed after the page was opened")
	}
}

func TestDefaultViewportIs1280x800(t *testing.T) {
	b, _ := startFake(t, "normal")
	if w, h := b.Viewport(); w != 1280 || h != 800 {
		t.Errorf("default viewport = %dx%d, want 1280x800", w, h)
	}
}

func TestSetViewportRefusesBadSizes(t *testing.T) {
	b, _ := startFake(t, "normal")
	for _, wh := range [][2]int{{0, 0}, {199, 800}, {1280, 199}, {4097, 800}, {1280, 4097}, {-1, 800}} {
		if err := b.SetViewport(wh[0], wh[1]); err == nil {
			t.Errorf("%dx%d was accepted", wh[0], wh[1])
		}
	}
	if w, h := b.Viewport(); w != 1280 || h != 800 {
		t.Errorf("a refused size changed the viewport to %dx%d", w, h)
	}
}

func TestScreenshotOverThePageSession(t *testing.T) {
	b, out := startFake(t, "normal")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := b.Screenshot(ctx); err == nil {
		t.Fatal("a picture before the page was opened")
	}
	if err := b.Navigate(ctx, "http://127.0.0.1:5555/"); err != nil {
		t.Fatal(err)
	}
	png, err := b.Screenshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(png) < 8 || string(png[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Errorf("not a PNG: %q", png)
	}
	if p := string(waitFile(t, filepath.Join(out, "shot"))); !strings.Contains(p, `"format":"png"`) {
		t.Errorf("capture params: %s", p)
	}
}

func TestScreenshotRefusesAnswerThatIsNotAPNG(t *testing.T) {
	b, _ := startFake(t, "badshot")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Navigate(ctx, "http://127.0.0.1:5555/"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Screenshot(ctx); err == nil || !strings.Contains(err.Error(), "not a PNG") {
		t.Errorf("err = %v", err)
	}
}

func TestNavigateErrorTextHoldsNoAddress(t *testing.T) {
	b, _ := startFake(t, "normal")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := b.Navigate(ctx, "NXDOMAIN")
	if err == nil || strings.Contains(strings.ReplaceAll(err.Error(), "***", ""), "NXDOMAIN") {
		t.Errorf("err = %v", err)
	}
}

func shotCalls(t *testing.T, out string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(out, "shotcalls"))
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(string(b))
	return n
}

// pageURLForm is the address of a real run (Server.PageURL): both keys, the token first, the values encoded.
const pageURLForm = "http://127.0.0.1:5555/#probe_token=SECRET-TOKEN%2Bvalue&probe_ws=ws%3A%2F%2F127.0.0.1%3A5555%2Fp"

func openPage(t *testing.T, mode string) (*Browser, string) {
	t.Helper()
	return openPageAt(t, mode, "http://127.0.0.1:5555/#probe_token=SECRET-TOKEN")
}

func openPageAt(t *testing.T, mode, pageURL string) (*Browser, string) {
	t.Helper()
	b, out := startFake(t, mode)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Navigate(ctx, pageURL); err != nil {
		t.Fatal(err)
	}
	return b, out
}

// Chrome answers "Not attached to an active page" twice while the navigation commits, then a picture: one picture, three captures.
func TestScreenshotRetriesWhileThePageCommits(t *testing.T) {
	b, out := openPage(t, "shot_retry2")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	png, err := b.Screenshot(ctx)
	if err != nil || len(png) < 8 {
		t.Fatalf("png %d bytes, err %v", len(png), err)
	}
	if n := shotCalls(t, out); n != 3 {
		t.Errorf("%d captures, want 3 (two refused, one answered)", n)
	}
}

// recordWaits replaces the wait between two tries by a recorder that returns at once, and restores it after the test.
func recordWaits(t *testing.T) *[]time.Duration {
	t.Helper()
	var waits []time.Duration
	old := shotWait
	shotWait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	t.Cleanup(func() { shotWait = old })
	return &waits
}

// The same answer for ever: the capture gives up after shotTries tries and says what Chrome said. There are shotTries-1 waits, one between each two tries
// and none after the last. (Nothing here measures wall time, so a loaded machine cannot make it fail.)
func TestScreenshotGivesUpOnAPageThatNeverAttaches(t *testing.T) {
	waits := recordWaits(t)
	b, out := openPage(t, "shot_never")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := b.Screenshot(ctx)
	if err == nil || !strings.Contains(err.Error(), "Not attached to an active page") {
		t.Fatalf("err = %v", err)
	}
	if n := shotCalls(t, out); n != shotTries {
		t.Errorf("%d captures, want %d", n, shotTries)
	}
	if len(*waits) != shotTries-1 {
		t.Fatalf("%d waits, want %d (between the tries, none after the last)", len(*waits), shotTries-1)
	}
	for _, d := range *waits {
		if d != shotRetryEvery {
			t.Errorf("a wait of %s, want %s", d, shotRetryEvery)
		}
	}
}

// The waits are real: with the real wait in place, two refusals are 200 ms apart each, read from the times the fake Chrome saw the captures arrive (a lower
// bound only: a slow machine makes the gaps longer, never shorter).
func TestScreenshotWaitsBetweenTries(t *testing.T) {
	b, out := openPage(t, "shot_retry2")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := b.Screenshot(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "shottimes"))
	if err != nil {
		t.Fatal(err)
	}
	var times []int64
	for _, f := range strings.Fields(string(raw)) {
		n, _ := strconv.ParseInt(f, 10, 64)
		times = append(times, n)
	}
	if len(times) != 3 {
		t.Fatalf("%d captures seen, want 3", len(times))
	}
	for i := 1; i < len(times); i++ {
		if gap := time.Duration(times[i] - times[i-1]); gap < shotRetryEvery-20*time.Millisecond {
			t.Errorf("capture %d came %s after the one before, want at least %s", i+1, gap, shotRetryEvery-20*time.Millisecond)
		}
	}
}

// Any other error is not retried: one capture, that error, and no wait.
func TestScreenshotDoesNotRetryOtherErrors(t *testing.T) {
	waits := recordWaits(t)
	b, out := openPage(t, "shot_other")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := b.Screenshot(ctx)
	if err == nil || !strings.Contains(err.Error(), "Internal error") {
		t.Fatalf("err = %v", err)
	}
	if n := shotCalls(t, out); n != 1 {
		t.Errorf("%d captures, want 1", n)
	}
	if len(*waits) != 0 {
		t.Errorf("%d waits for an error that is not retried", len(*waits))
	}
}

// A context that ends during the wait ends the retries then: the call returns about when the context does (300 ms), not at the end of the 200 ms wait that
// was running (the second wait ends at 400 ms). Without the context case in the wait it returns after 400 ms.
func TestScreenshotRetryStopsWhenTheContextEnds(t *testing.T) {
	b, out := openPage(t, "shot_never")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := b.Screenshot(ctx); err == nil {
		t.Fatal("expected an error")
	}
	if took := time.Since(start); took > 350*time.Millisecond {
		t.Errorf("returned after %s, want about 300 ms (the context)", took)
	}
	if n := shotCalls(t, out); n >= shotTries {
		t.Errorf("%d captures: the cancelled context did not stop the retries", n)
	}
}

// Chrome's error text may echo the page address, which holds the token: the error the caller gets does not.
func TestScreenshotErrorHoldsNoTokenWhenChromeEchoesTheAddress(t *testing.T) {
	b, _ := openPage(t, "shot_echo")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := b.Screenshot(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") || strings.Contains(err.Error(), "probe_token") {
		t.Fatalf("the token is in the error: %v", err)
	}
	if !strings.Contains(err.Error(), "cannot capture") {
		t.Errorf("the rest of Chrome's message was lost: %v", err)
	}
}

// Chrome may echo only the token value (a message about a bad session), not the address: that is a secret of its own.
func TestScreenshotErrorHoldsNoTokenWhenChromeEchoesOnlyTheToken(t *testing.T) {
	b, _ := openPageAt(t, "shot_echo_token", pageURLForm)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := b.Screenshot(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("the token value is in the error: %v", err)
	}
	if !strings.Contains(err.Error(), "bad session") {
		t.Errorf("the rest of Chrome's message was lost: %v", err)
	}
}

// The address a real run uses (both keys, the values encoded) loses the token whichever part Chrome echoes.
func TestScreenshotErrorHoldsNoTokenForTheRealAddressForm(t *testing.T) {
	b, _ := openPageAt(t, "shot_echo", pageURLForm)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := b.Screenshot(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, leak := range []string{"SECRET-TOKEN", "probe_token", "probe_ws"} {
		if strings.Contains(err.Error(), leak) {
			t.Fatalf("%q is in the error: %v", leak, err)
		}
	}
}

// A fragment with one pair that cannot be parsed (a bad percent escape) still gives the token.
func TestPageSecretsKeepTheTokenWhenAnotherPairIsBad(t *testing.T) {
	got := pageSecrets("http://127.0.0.1:5555/#probe_token=SECRET-TOKEN&bad=%zz")
	found := false
	for _, g := range got {
		if g == "SECRET-TOKEN" {
			found = true
		}
	}
	if !found {
		t.Errorf("the token is not among the secrets: %q", got)
	}
}

func TestPageSecretsHoldTheTokenValue(t *testing.T) {
	got := pageSecrets(pageURLForm)
	want := map[string]bool{pageURLForm: false, "probe_token=SECRET-TOKEN%2Bvalue&probe_ws=ws%3A%2F%2F127.0.0.1%3A5555%2Fp": false, "SECRET-TOKEN+value": false, "SECRET-TOKEN%2Bvalue": false}
	for _, g := range got {
		if _, ok := want[g]; ok {
			want[g] = true
		}
	}
	for w, seen := range want {
		if !seen {
			t.Errorf("pageSecrets lacks %q (got %q)", w, got)
		}
	}
	if len(pageSecrets("http://127.0.0.1:5555/")) != 1 {
		t.Error("an address with no fragment has secrets besides itself")
	}
}
