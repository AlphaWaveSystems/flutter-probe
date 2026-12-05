package runner_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

func crashedResult() runner.TestResult {
	return runner.TestResult{
		TestName: "dies", File: "tests/a.probe", Row: -1, Duration: time.Second, Error: errors.New("tap: connection closed"),
		Artifacts: []string{"/work/reports/crash/dies-1/crash.txt", "/work/reports/crash/dies-1/logcat.txt"},
		Crash: &runner.CrashReport{Gone: true, Kind: device.ExitNativeCrash,
			Evidence: device.CrashEvidence{Summary: "Fatal signal 6 (SIGABRT)", Exit: &device.ExitRecord{PID: 3682}}},
	}
}

// A failed test whose app died carries the one-line cause under its failure and lists the crash files as artifacts; a failed test with no evidence is unchanged.
func TestJUnitShowsTheCrashLineAndFiles(t *testing.T) {
	got := junitWith(t, runner.JUnitOptions{Artifacts: true, ArtifactBase: "/work/reports"}, []runner.TestResult{crashedResult()})
	for _, want := range []string{"the app died during this test: native_crash (pid 3682): Fatal signal 6 (SIGABRT)", "artifact: crash/dies-1/crash.txt", "artifact: crash/dies-1/logcat.txt"} {
		if !strings.Contains(got, want) {
			t.Errorf("the JUnit report lacks %q:\n%s", want, got)
		}
	}
	plain := crashedResult()
	plain.Crash, plain.Artifacts = nil, nil
	if out := junitWith(t, runner.JUnitOptions{}, []runner.TestResult{plain}); strings.Contains(out, "the app died") {
		t.Errorf("a test with no crash evidence mentions a crash:\n%s", out)
	}
}
