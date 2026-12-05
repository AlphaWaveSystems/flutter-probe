package main

import (
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// runResultFor is what the window gets for a finished test: the basic result, plus only these three things the engine reports about it. The
// crash line goes through the same last guard as other engine text (no absolute path, one line, no control or invisible character, bounded) even
// though the engine cleans it, and none of the three is read by the requests to an AI provider.
func (a *App) runResultFor(res runner.TestResult, conn *connection) RunResult {
	rr := toRunResult(res)
	a.mu.Lock()
	ws := a.workspace
	a.mu.Unlock()
	if res.Crash != nil {
		rr.Crash = oneLine(withoutPaths(res.Crash.Line(), ws))
	}
	if res.TimedOut {
		rr.TimedOut = true
		rr.TimeLimitSeconds = res.TimeLimit.Seconds()
	}
	if res.SourceFile != "" {
		// The path is the one the generator wrote (relative to the Dart package); it passes the same last guard as other engine text.
		rr.Source = oneLine(withoutPaths(res.SourceRef(), ws))
	}
	if res.Attempts > 1 {
		rr.Attempts = res.Attempts
		rr.EarlierFailures = earlierFailures(res, ws)
	}
	if conn != nil && conn.cfg != nil {
		rr.CrashHint = wantsCrashHint(res, crashEvidenceDevice(conn.platform, conn.deviceCtx), conn.cfg.Defaults.CrashEvidence)
	}
	return rr
}

// maxEarlierFailures is how many replaced attempts the window lists; more are counted in Attempts and not listed.
const maxEarlierFailures = 5

// earlierFailures lists the failed attempts a retry replaced: every attempt of the log but the last (whose error is the result's own), cleaned
// to one line by the same last guard as the crash line.
func earlierFailures(res runner.TestResult, ws string) []AttemptNote {
	var out []AttemptNote
	for i, at := range res.AttemptLog {
		if i == len(res.AttemptLog)-1 || at.Passed {
			continue
		}
		if len(out) == maxEarlierFailures {
			break
		}
		msg := "(no error text)"
		if at.Error != nil {
			msg = oneLine(withoutPaths(at.Error.Error(), ws))
		}
		out = append(out, AttemptNote{Attempt: i + 1, Error: msg})
	}
	return out
}

// wantsCrashHint says whether to tell the person how to find out why the app died: the test failed with the kind of error a lost connection gives, on a
// device the engine can collect crash evidence from (see crashEvidenceDevice), with crash evidence off, and no evidence came with the result.
func wantsCrashHint(res runner.TestResult, evidenceDevice, evidenceOn bool) bool {
	return !res.Passed && !res.Skipped && res.Crash == nil && !evidenceOn && evidenceDevice && runner.IsConnectionLost(res.Error)
}

// crashEvidenceDevice says whether the engine collects crash evidence from this device when the run asks for it: an Android device, or an iOS simulator. For
// iOS it is the engine's own rule (collectSimCrashOnce in internal/runner/crash_sim.go): the device is not physical and its id is a simulator's UDID. A physical
// iOS device, a platform Studio does not know (a WiFi connection tells nothing) and no device context have no crash evidence, so no hint.
func crashEvidenceDevice(platform device.Platform, dc *runner.DeviceContext) bool {
	switch platform {
	case device.PlatformAndroid:
		return true
	case device.PlatformIOS:
		return dc != nil && !dc.IsPhysical && device.ValidSimUDID(dc.Serial)
	}
	return false
}
