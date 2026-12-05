package runner

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/hosted"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// Crash evidence for an iOS simulator (docs/proposals/crash-anr-capture.md, slice S4). It has the same contract as the Android look (collectCrashOnce): only when
// the run asked for it, only after a step failed, read-only, bounded, once per test attempt in effect, and never a change to the step's error. The simulator
// writes the crash report on the host a few seconds after the process dies, so a dead app with no report yet is looked at again for up to crashSimPolls looks.
// Physical iPhones have no crash evidence: nothing here reads a device's crash reports, and the run says nothing about it.

const (
	crashSimPolls     = 30 // looks at a simulator whose app is gone and has no report yet (the report was written 5 to 12 s after the death in the measurements)
	crashSimPollEvery = time.Second
	crashSimLogLimit  = 20 * time.Second // the simulator's log can be slow to read
)

// hostExec runs a host program for real.
type hostExec struct{}

func (hostExec) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// collectSimCrash looks at one simulator after a step failed. since is how long ago the test attempt began.
func collectSimCrash(ctx context.Context, run device.HostRunner, dir, udid, bundle string, since, poll time.Duration, seen *seenCrashes, appStopped bool) *CrashReport {
	scr := hosted.NewScrubber()
	redact := func(s string) string { return scr.ScrubText(sysdialog.ScrubKnown(s)) }
	window := since + crashWindowGrace
	if window > crashMaxWindow {
		window = crashMaxWindow
	}
	now := time.Now()
	start := now.Add(-window)
	skip := func(r device.IPSReport) bool {
		return seen.has(device.ExitRecord{PID: r.PID, WallClock: r.Captured})
	}
	for attempt := 1; attempt <= crashSimPolls; attempt++ {
		pid, ok := device.SimAppPID(ctx, run, udid, bundle)
		if !ok {
			return nil // the simulator could not be asked: not a death
		}
		if rep, found := device.FindSimCrash(dir, udid, bundle, start, redact, skip); found {
			rec := device.ExitRecord{PID: rep.PID, WallClock: rep.Captured, Kind: rep.Kind, Process: rep.Process, Description: rep.Summary}
			seen.mark(rec)
			c := &CrashReport{Gone: pid == 0, Kind: rep.Kind, Evidence: device.CrashEvidence{Package: bundle, Exit: &rec, Exits: []device.ExitRecord{rec},
				Summary: device.CleanOneLine(rep.Summary, 160), CrashLines: rep.Lines, Truncated: rep.Truncated}}
			if rep.Process != "" {
				lctx, cancel := context.WithTimeout(ctx, crashSimLogLimit)
				lines, cut, err := device.SimLogSlice(lctx, run, udid, rep.Process, now.Add(-since), redact)
				cancel()
				if err == nil && len(lines) > 0 {
					c.LogLines, c.LogName, c.LogTruncated = lines, "simulator.log", cut
				}
			}
			return c
		}
		if pid > 0 || appStopped {
			return nil // the app runs and no report is recent (slow, not dead), or the test stopped it on purpose
		}
		if attempt < crashSimPolls {
			select {
			case <-time.After(poll):
			case <-ctx.Done():
				return nil
			}
		}
	}
	return &CrashReport{Gone: true, Kind: device.ExitUnknown, Evidence: device.CrashEvidence{Package: bundle}}
}

// collectSimCrashOnce is collectCrashOnce for an iOS simulator.
func (e *Executor) collectSimCrashOnce(ctx context.Context) {
	dc := e.deviceCtx
	if dc == nil || !dc.CrashEvidence || dc.IsPhysical || !device.ValidSimUDID(dc.Serial) || strings.TrimSpace(dc.AppID) == "" || e.crashReport != nil ||
		e.crashTries >= crashMaxCollections || ctx.Err() != nil {
		return
	}
	var run device.HostRunner = dc.CrashHost
	if run == nil {
		run = hostExec{}
	}
	dir := dc.CrashReportsDir
	if dir == "" {
		dir = device.DiagnosticReportsDir()
	}
	e.crashTries++
	poll := dc.CrashPoll
	if poll <= 0 {
		poll = crashSimPollEvery
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(crashSimPolls)*poll+crashSimLogLimit)
	defer cancel()
	since := time.Duration(0)
	if !e.startedAt.IsZero() {
		since = time.Since(e.startedAt)
	}
	e.crashReport = collectSimCrash(cctx, run, dir, dc.Serial, dc.AppID, since, poll, &dc.seenCrashes, e.appStopped)
}
