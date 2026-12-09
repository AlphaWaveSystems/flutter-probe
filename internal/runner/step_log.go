package runner

import (
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"
)

// MaxStepsPerTest bounds the per-step list one test keeps for the reports. A loop that runs thousands of steps keeps the first
// MaxStepsPerTest and counts the rest (TestResult.StepsDropped), so a report stays a size a person and a CI upload can handle.
const MaxStepsPerTest = 2000

// maxStepTextRunes bounds the description and the error of one step in a report.
const maxStepTextRunes = 500

// StepInterrupted is the status of a step that had not ended when its attempt did (the attempt timed out or was cancelled
// while the step was running). Every other status is a StepStatus the executor emitted.
const StepInterrupted StepStatus = "interrupted"

// StepRecord is one step of a test as the reports show it: the entry of the per-step list of the JSON report and of the
// detailed HTML report. Steps are listed in the order they started; a step inside a recipe, a block or a loop follows its
// parent with a larger Depth.
type StepRecord struct {
	Line        int // 1-based line of the step in the test file; 0 when it has none
	Depth       int // 0 for a step of the test body, deeper for a step inside a recipe, an `if`, a `repeat` and so on
	Description string
	Status      StepStatus
	Duration    time.Duration
	Error       string   // set on a failed step, and on an optional step that failed and was skipped
	Artifacts   []string // files made while the step ran (a screenshot step's image); a block's list includes its inner steps'
}

// stepLog collects the StepRecords of one attempt from the executor's step events.
type stepLog struct {
	mu      sync.Mutex
	steps   []StepRecord
	stack   []int // index into steps of each step that has started and not ended; -1 for one past the cap
	artBase []int // len(artifacts) when each open step started (parallel to stack)
	dropped int
}

// observe records one step event. artifacts is the executor's artifact list at the time of the event.
func (l *stepLog) observe(ev StepEvent, artifacts []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ev.Status == StepStarted {
		idx := -1
		if len(l.steps) < MaxStepsPerTest {
			idx = len(l.steps)
			l.steps = append(l.steps, StepRecord{
				Line: ev.Line, Depth: ev.Depth, Description: cutRunes(ev.Description, maxStepTextRunes), Status: StepInterrupted,
			})
		} else {
			l.dropped++
		}
		l.stack = append(l.stack, idx)
		l.artBase = append(l.artBase, len(artifacts))
		return
	}
	if len(l.stack) == 0 {
		return
	}
	idx, base := l.stack[len(l.stack)-1], l.artBase[len(l.artBase)-1]
	l.stack, l.artBase = l.stack[:len(l.stack)-1], l.artBase[:len(l.artBase)-1]
	if idx < 0 {
		return
	}
	s := &l.steps[idx]
	s.Status, s.Duration = ev.Status, ev.Duration
	if ev.Error != nil {
		s.Error = cutRunes(ev.Error.Error(), maxStepTextRunes)
	}
	if base < len(artifacts) {
		s.Artifacts = append([]string(nil), artifacts[base:]...)
	}
}

// snapshot returns a copy of the steps recorded so far and how many were left out past the cap.
func (l *stepLog) snapshot() ([]StepRecord, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]StepRecord(nil), l.steps...), l.dropped
}

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "..."
}

// ReportStep is one entry of the "steps" list of a test in the JSON report (documented in the website's reports page).
type ReportStep struct {
	Index       int      `json:"index"` // 1-based position in the list
	Line        int      `json:"line,omitempty"`
	Depth       int      `json:"depth,omitempty"`
	Description string   `json:"description"`
	Status      string   `json:"status"` // passed | failed | skipped | interrupted
	DurationMs  float64  `json:"duration_ms"`
	Error       string   `json:"error,omitempty"`
	Artifacts   []string `json:"artifacts,omitempty"` // paths relative to the report file when it is written to a file
}

// ReportSteps renders the step list of a test for the JSON and the HTML report. Text is masked and made one line (reportText). An artifact
// is written only when it is one of the test's own artifacts: a step records the path the executor saw (an on-device path
// before the run pulls it), the test's list holds the path of the copy that was kept. A step path that is one of the test's own paths is that file. Any other
// is looked up in res.Pulled, the copies PullArtifacts made: a path it did not copy is not kept, so the step shows nothing, whatever the name. Only a result
// with no such record (a cloud run, a report file read back, a result Studio loaded) is matched by file name, and only when one kept file has that name:
// with two kept files of one name (a/shot.png and b/shot.png) a name alone does not say which the step took, so the step shows neither. A path the run
// did not keep (or refused to keep) never reaches a report.
func ReportSteps(res TestResult, outputDir string) []ReportStep {
	if len(res.Steps) == 0 {
		return nil
	}
	byPath := map[string]string{} // a path of the test's list -> the path the report shows
	byName := map[string]string{} // file name -> the path the report shows
	twice := map[string]bool{}    // file names of two different kept files
	for _, a := range res.Artifacts {
		shown := reportArtifactPath(a, outputDir)
		byPath[a] = shown
		name := filepath.Base(a)
		if other, ok := byName[name]; ok && other != shown {
			twice[name] = true
		}
		byName[name] = shown
	}
	shownFor := func(a string) (string, bool) {
		if p, ok := byPath[a]; ok {
			return p, true
		}
		if res.Pulled != nil {
			p, ok := byPath[res.Pulled[a]] // a path that was not copied is "", which is never kept
			return p, ok
		}
		if name := filepath.Base(a); !twice[name] {
			p, ok := byName[name]
			return p, ok
		}
		return "", false
	}
	out := make([]ReportStep, 0, len(res.Steps))
	for i, s := range res.Steps {
		js := ReportStep{
			Index: i + 1, Line: s.Line, Depth: s.Depth,
			Description: reportText(s.Description), Status: string(s.Status),
			DurationMs: float64(s.Duration.Microseconds()) / 1000, Error: reportText(s.Error),
		}
		for _, a := range s.Artifacts {
			if p, ok := shownFor(a); ok {
				js.Artifacts = append(js.Artifacts, p)
			}
		}
		out = append(out, js)
	}
	return out
}

// reportArtifactPath makes an artifact path portable: relative to the report's directory when it is inside it.
func reportArtifactPath(art, outputDir string) string {
	if outputDir != "" && filepath.IsAbs(art) {
		if rel, err := filepath.Rel(outputDir, art); err == nil {
			return rel
		}
	}
	return art
}
