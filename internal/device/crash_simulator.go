package device

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Crash evidence for an iOS simulator (docs/proposals/crash-anr-capture.md, slice S4). When the app of a simulator dies, the system writes a crash report (.ips)
// into the HOST's diagnostic reports folder, a few seconds later. The report is found by the app's bundle id, the simulator's UDID in the process path and the time
// the test began; the folder is shared by every app on the host, so a file name never decides. Nothing here changes the simulator or the host: it lists a folder,
// reads files and asks the simulator one read-only question. Physical iPhones are not covered: nothing here reads a device's crash reports.

const (
	maxIPSBytes      = 4 << 20 // a report is about 50 KB; a larger file is not read
	maxIPSFiles      = 400     // files looked at in the folder (newest first)
	maxIPSFrames     = 60      // frames kept of the crashed thread
	maxIPSFieldRunes = 200
	iosLogMaxBytes   = 256 << 10
)

// HostRunner runs a host program (xcrun) and returns its combined output. devsettings.Runner has the same method, so one fake serves both.
type HostRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

var (
	launchdAppRE = regexp.MustCompile(`^\s*(-|\d{1,10})\s+(-?\d{1,10})\s+UIKitApplication:([A-Za-z0-9._-]{1,255})\[`)
	procNameRE   = regexp.MustCompile(`^[A-Za-z0-9._ -]{1,64}$`)
)

// SimAppPID reads which processes of the simulator the app has: `xcrun simctl spawn <udid> launchctl list` names every running app as
// UIKitApplication:<bundle id>[...] with its pid; an app that is not running is not listed at all (measured on an iOS 26.4 simulator, after a terminate and after a
// SIGSEGV). It returns the pid (0 when the app is not listed) and whether the simulator answered with a listing at all (a listing has lines of pid, status and
// label); a simulator that cannot be asked, or that answers with something else, returns ok=false, which the caller must not take for a death.
func SimAppPID(ctx context.Context, run HostRunner, udid, bundleID string) (pid int, ok bool) {
	if run == nil || !ValidSimUDID(udid) || !validBundleID(bundleID) {
		return 0, false
	}
	out, err := run.Run(ctx, "xcrun", "simctl", "spawn", udid, "launchctl", "list")
	if err != nil || len(out) > 4<<20 {
		return 0, false
	}
	return parseLaunchctlApp(string(out), bundleID)
}

var launchdLineRE = regexp.MustCompile(`^\s*(-|\d{1,10})\s+-?\d{1,10}\s+\S+`)

// ValidSimUDID reports whether s is a simulator UDID (a UUID).
func ValidSimUDID(s string) bool { return simUDIDRE.MatchString(s) }

var simUDIDRE = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)

var bundleIDRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validBundleID(s string) bool { return len(s) > 0 && len(s) <= 255 && bundleIDRE.MatchString(s) }

var probeTokenRE = regexp.MustCompile(`PROBE_TOKEN=\S+`)

var homePathRE = regexp.MustCompile(`/Users/[^/\s]+/`)

// maskHome turns the home folder of a path in a text into /Users/USER/, so a report does not carry the name of the person who ran the test.
func maskHome(s string) string {
	return probeTokenRE.ReplaceAllString(homePathRE.ReplaceAllString(s, "/Users/USER/"), "PROBE_TOKEN=[masked]") // the agent prints its session token to the log at start
}

// parseLaunchctlApp finds the app's line in a `launchctl list` listing (tab or space separated: PID, status, label).
func parseLaunchctlApp(text, bundleID string) (pid int, ok bool) {
	listing := false
	for _, line := range strings.Split(text, "\n") {
		if launchdLineRE.MatchString(line) {
			listing = true
		}
		m := launchdAppRE.FindStringSubmatch(line)
		if m == nil || m[3] != bundleID {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(m[1], "%d", &n); err == nil && n > 0 {
			return n, true
		}
		return 0, true // listed without a pid
	}
	return 0, listing
}

// IPSReport is what is kept of one crash report. Every string is cleaned, cut and masked.
type IPSReport struct {
	BundleID string
	PID      int
	Process  string
	Path     string // the report file
	Captured time.Time
	Kind     ExitKind // native_crash, anr (a watchdog kill) or crash
	Summary  string   // one line: the exception, the signal and why the system ended the process
	Lines    []string // the crash text: the header lines and the frames of the crashed thread
	// Truncated is true when frames were left out.
	Truncated bool
}

type ipsBody struct {
	BundleID       string `json:"bundleID"`
	PID            int    `json:"pid"`
	ProcName       string `json:"procName"`
	ProcPath       string `json:"procPath"`
	CaptureTime    string `json:"captureTime"`
	CoalitionName  string `json:"coalitionName"`
	FaultingThread int    `json:"faultingThread"`
	Exception      struct {
		Type   string `json:"type"`
		Signal string `json:"signal"`
	} `json:"exception"`
	Termination struct {
		Namespace string `json:"namespace"`
		Indicator string `json:"indicator"`
		Code      int64  `json:"code"`
	} `json:"termination"`
	Threads []struct {
		Triggered bool   `json:"triggered"`
		Name      string `json:"name"`
		Queue     string `json:"queue"`
		Frames    []struct {
			ImageIndex  int    `json:"imageIndex"`
			ImageOffset int64  `json:"imageOffset"`
			Symbol      string `json:"symbol"`
		} `json:"frames"`
	} `json:"threads"`
	UsedImages []struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"usedImages"`
	BundleInfo struct {
		BundleID string `json:"CFBundleIdentifier"`
	} `json:"bundleInfo"`
}

// ipsHeader is the first line of a report. The bundle id is here on the simulator's reports (the body has it only as bundleInfo).
type ipsHeader struct {
	BundleID string `json:"bundleID"`
}

// ParseIPS reads one .ips file (measured on an iOS 26.4 simulator): a header line of JSON that names the bundle id, then the body as JSON. redact masks every text taken from it; nil leaves text as it is. A file that is not
// that shape returns ok=false.
func ParseIPS(data []byte, redact func(string) string) (rep IPSReport, matchPath string, coalition string, ok bool) {
	if len(data) == 0 || len(data) > maxIPSBytes {
		return rep, "", "", false
	}
	nl := bytes.IndexByte(data, '\n')
	if nl < 0 {
		return rep, "", "", false
	}
	var b ipsBody
	dec := json.NewDecoder(bytes.NewReader(data[nl+1:]))
	if err := dec.Decode(&b); err != nil {
		return rep, "", "", false
	}
	if b.BundleID == "" {
		var h ipsHeader
		if json.Unmarshal(data[:nl], &h) == nil && h.BundleID != "" {
			b.BundleID = h.BundleID
		} else {
			b.BundleID = b.BundleInfo.BundleID
		}
	}
	if b.BundleID == "" {
		return rep, "", "", false
	}
	if redact == nil {
		redact = func(s string) string { return s }
	}
	clean := func(s string, n int) string { return CleanOneLine(maskHome(redact(s)), n) }
	rep = IPSReport{BundleID: b.BundleID, PID: b.PID, Process: clean(b.ProcName, 64), Kind: ExitNativeCrash}
	if t, err := time.Parse("2006-01-02 15:04:05 -0700", b.CaptureTime); err == nil {
		rep.Captured = t
	}
	exc := b.Exception.Type
	if b.Exception.Signal != "" {
		exc += " (" + b.Exception.Signal + ")"
	}
	why := b.Termination.Indicator
	if strings.EqualFold(b.Termination.Namespace, "FRONTBOARD") || strings.EqualFold(b.Termination.Namespace, "WATCHDOG") || strings.Contains(strings.ToLower(why), "watchdog") {
		rep.Kind = ExitANR // the system ended an app that did not respond
	}
	parts := []string{}
	if exc != "" {
		parts = append(parts, exc)
	}
	if why != "" {
		parts = append(parts, why)
	}
	rep.Summary = clean(strings.Join(parts, ": "), 160)

	rep.Lines = append(rep.Lines, clean("process: "+b.ProcName+" (pid "+fmt.Sprint(b.PID)+") bundle: "+b.BundleID, maxIPSFieldRunes))
	if rep.Summary != "" {
		rep.Lines = append(rep.Lines, rep.Summary)
	}
	if ft := b.FaultingThread; ft >= 0 && ft < len(b.Threads) {
		th := b.Threads[ft]
		head := fmt.Sprintf("crashed thread %d", ft)
		if th.Name != "" {
			head += " " + th.Name
		} else if th.Queue != "" {
			head += " " + th.Queue
		}
		rep.Lines = append(rep.Lines, clean(head, maxIPSFieldRunes))
		for i, f := range th.Frames {
			if i == maxIPSFrames {
				rep.Truncated = true
				break
			}
			img := "?"
			if f.ImageIndex >= 0 && f.ImageIndex < len(b.UsedImages) {
				if img = b.UsedImages[f.ImageIndex].Name; img == "" {
					img = filepath.Base(b.UsedImages[f.ImageIndex].Path) // the file name only: the folders of a simulator's app hold the home folder
				}
				if img == "" || img == "." {
					img = "?"
				}
			}
			sym := f.Symbol
			if sym == "" {
				sym = fmt.Sprintf("+%d", f.ImageOffset)
			}
			rep.Lines = append(rep.Lines, clean(fmt.Sprintf("%2d  %s  %s", i, img, sym), maxIPSFieldRunes))
		}
	}
	return rep, b.ProcPath, b.CoalitionName, true
}

// DiagnosticReportsDir is the folder the system writes crash reports to for the signed-in user.
func DiagnosticReportsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Logs", "DiagnosticReports")
}

// FindSimCrash looks in dir for the newest crash report of the app on the simulator that was written at or after since. A report counts only when its bundle id is
// the app's and its process path or coalition names this simulator's UDID (the folder is shared by everything on the host). redact is applied to all text; it is
// required, like the Android collector's. skip, when set, drops a report the caller has already used. The text of the home folder is masked (the system prints /Users/USER/ already; any other home path is masked here).
func FindSimCrash(dir, udid, bundleID string, since time.Time, redact func(string) string, skip func(IPSReport) bool) (IPSReport, bool) {
	if dir == "" || redact == nil || !ValidSimUDID(udid) || !validBundleID(bundleID) {
		return IPSReport{}, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return IPSReport{}, false
	}
	type cand struct {
		path string
		mod  time.Time
	}
	var cands []cand
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".ips") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxIPSBytes || info.ModTime().Before(since) {
			continue
		}
		cands = append(cands, cand{filepath.Join(dir, e.Name()), info.ModTime()})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod.After(cands[j].mod) })
	if len(cands) > maxIPSFiles {
		cands = cands[:maxIPSFiles]
	}
	udidLow := strings.ToLower(udid)
	for _, c := range cands {
		data, err := os.ReadFile(c.path)
		if err != nil {
			continue
		}
		rep, procPath, coalition, ok := ParseIPS(data, redact)
		if !ok || rep.BundleID != bundleID {
			continue
		}
		if !strings.Contains(strings.ToLower(procPath), udidLow) && !strings.Contains(strings.ToLower(coalition), udidLow) {
			continue
		}
		if !rep.Captured.IsZero() && rep.Captured.Before(since) {
			continue
		}
		if skip != nil && skip(rep) {
			continue // a report an earlier test of the run already used
		}
		rep.Path = c.path
		return rep, true
	}
	return IPSReport{}, false
}

// SimLogSlice reads the simulator's log of one process from start to now: `xcrun simctl spawn <udid> log show --start <time> --style compact --predicate
// 'process == "<name>"'`. The process name must be plain (letters, digits, . _ - and space). The text is cleaned line by line, masked and cut to the last
// iosLogMaxBytes at a whole line; truncated says a cut happened. Read-only; the caller bounds it with ctx (the log database can be slow).
func SimLogSlice(ctx context.Context, run HostRunner, udid, process string, start time.Time, redact func(string) string) (lines []string, truncated bool, err error) {
	if run == nil || redact == nil || !ValidSimUDID(udid) || !procNameRE.MatchString(process) {
		return nil, false, fmt.Errorf("simulator log: invalid arguments")
	}
	out, err := run.Run(ctx, "xcrun", "simctl", "spawn", udid, "log", "show", "--start", start.Format("2006-01-02 15:04:05"), "--style", "compact",
		"--predicate", fmt.Sprintf(`process == "%s"`, process))
	if err != nil {
		return nil, false, fmt.Errorf("simulator log: %w", ctx.Err())
	}
	return CleanLogSlice(string(out), redact, iosLogMaxBytes)
}

// CleanLogSlice cleans a log text line by line (control and hidden characters become spaces, a line is cut at 400 runes), masks it, drops empty lines and keeps
// the last maxBytes of it at a whole line. truncated is true when the start was left out.
func CleanLogSlice(text string, redact func(string) string, maxBytes int) (lines []string, truncated bool, err error) {
	if redact == nil {
		return nil, false, fmt.Errorf("log slice: no masking function")
	}
	var all []string
	for _, l := range strings.Split(text, "\n") {
		if c := CleanOneLine(maskHome(redact(l)), 400); c != "" {
			all = append(all, c)
		}
	}
	total := 0
	keep := len(all)
	for keep > 0 && total+len(all[keep-1])+1 <= maxBytes {
		keep--
		total += len(all[keep]) + 1
	}
	return all[keep:], keep > 0, nil
}

// AndroidLogSlice reads the device's log from start (the device's wall clock, as `date` prints it) to now: `adb -s <serial> logcat -d -v threadtime -T
// '<MM-DD HH:MM:SS.mmm>'` (`adb logcat` quotes its own arguments, so the time is passed as it is; quoted twice, logcat refuses it: measured). It is read-only, cleaned line by line, masked and cut to the last maxBytes at a whole line (truncated says so). The slice is the whole
// device's log for those seconds, not only the app's: the process that died is gone, and the system's own lines around its death are part of why.
func AndroidLogSlice(ctx context.Context, runner AdbRunner, serial string, start time.Time, redact func(string) string, maxBytes int) (lines []string, truncated bool, err error) {
	if runner == nil || strings.TrimSpace(serial) == "" || redact == nil {
		return nil, false, fmt.Errorf("device log: invalid arguments")
	}
	if maxBytes <= 0 {
		maxBytes = iosLogMaxBytes
	}
	out, err := runner.RunArgs(ctx, "-s", serial, "logcat", "-d", "-v", "threadtime", "-T", start.Format("01-02 15:04:05.000"))
	if err != nil {
		return nil, false, fmt.Errorf("device log: %w", contextCause(ctx, err))
	}
	return CleanLogSlice(string(out), redact, maxBytes)
}
