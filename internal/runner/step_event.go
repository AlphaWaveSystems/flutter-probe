package runner

import (
	"errors"
	"fmt"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// StepStatus is the lifecycle state carried by a StepEvent.
type StepStatus string

const (
	StepStarted StepStatus = "started"
	StepPassed  StepStatus = "passed"
	StepFailed  StepStatus = "failed"
	// StepSkipped: the step failed but was marked `optional`, so the test
	// carried on without it.
	StepSkipped StepStatus = "skipped"
)

// StepEvent describes one step of a test as it runs. Two events are emitted
// per step — StepStarted before dispatch, then one of passed/failed/skipped
// after — so a UI can highlight the line being executed and keep the verdict
// on it afterwards. Nested steps (recipe bodies, conditional/loop/retry
// blocks) emit their own events with Depth > 0.
type StepEvent struct {
	File        string
	TestName    string
	Line        int // 1-based line in File; 0 when the step has no source position
	Description string
	Status      StepStatus
	Duration    time.Duration // zero on StepStarted
	Error       error         // set on StepFailed and StepSkipped
	Attempt     int           // test attempt this step belongs to (1 unless the test was retried)
	Depth       int           // 0 for top-level test steps
	At          time.Time     // wall-clock time this event was emitted
	// Target is the element an action step acts on. It is set on StepStarted, and only when a recorder is attached.
	Target *StepTarget
	// Visible is what the agent reported on screen when the step timed out, set on StepFailed only when the failure is the runner's own step timeout. It is data
	// for Studio's rule-based fixes and is kept out of every serialisation (`json:"-"`): a consumer that marshals or copies a StepEvent must not add a second, raw
	// copy of what the failure text already carries masked and cut.
	Visible VisibleItems `json:"-"`
	// SelectorIsID is true when the step's selector is an id (#name), not a text. The step text quotes both, so a
	// consumer that needs to tell them apart (the Studio triage) reads this flag.
	SelectorIsID bool
}

// StepTarget is the element an action step acts on. Text is the selector as the step resolved it, with resolved
// environment values masked (sysdialog.ScrubKnown). Lookup is the selector a recorder sends to find the element's
// bounds; it is never masked, because the device matches on it. A type step's typed text is never part of a target.
type StepTarget struct {
	Verb   string
	Text   string
	Lookup probelink.SelectorParam
}

// StepRecorder observes each step's start and end on the executing goroutine. Unlike OnStep it may block, because a recorder reads the device while the step is paused. The executor drops its errors: recording must never change a test's verdict.
type StepRecorder interface {
	BeginStep(client probelink.ProbeClient, ev StepEvent) error
	EndStep(client probelink.ProbeClient, ev StepEvent) error
}

// OnStep registers a callback fired before and after every step this
// executor runs. The callback runs on the executing goroutine and must not
// block.
func (e *Executor) OnStep(cb func(StepEvent)) {
	e.onStep = cb
}

// SetStepContext records the file, test name and attempt that later StepEvents
// are attributed to.
func (e *Executor) SetStepContext(file, testName string, attempt int) {
	e.stepFile, e.stepTest, e.stepAttempt = file, testName, attempt
}

func (e *Executor) emitStep(step interface{ GetLine() int }, desc string, status StepStatus, d time.Duration, err error) {
	if e.onStep == nil && e.recorder == nil {
		return
	}
	line := 0
	if step != nil {
		line = step.GetLine()
	}
	ev := StepEvent{
		File:        e.stepFile,
		TestName:    e.stepTest,
		Line:        line,
		Description: desc,
		Status:      status,
		Duration:    d,
		Error:       err,
		Attempt:     e.stepAttempt,
		Depth:       e.depth,
		At:          time.Now(),
	}
	if a, ok := step.(parser.ActionStep); ok && a.Sel != nil {
		ev.SelectorIsID = a.Sel.Kind == parser.SelectorID
	}
	if status == StepFailed {
		var timeout *stepTimeoutError
		if errors.As(err, &timeout) {
			ev.Visible = timeout.items
		}
	}
	if status == StepStarted && e.recorder != nil {
		if a, ok := step.(parser.ActionStep); ok {
			ev.Target = e.stepTarget(a)
		}
	}
	if e.onStep != nil {
		e.onStep(ev)
	}
	if e.recorder != nil {
		if status == StepStarted {
			_ = e.recorder.BeginStep(e.client, ev)
		} else {
			_ = e.recorder.EndStep(e.client, ev)
		}
	}
}

// stepTarget describes the element an action step acts on, or returns nil for the verbs that act on no element. It
// resolves the selector with the executor's variables but calls no device.
func (e *Executor) stepTarget(a parser.ActionStep) *StepTarget {
	if a.Sel == nil {
		return nil
	}
	switch a.Verb {
	case parser.VerbTap, parser.VerbDoubleTap, parser.VerbLongPress, parser.VerbType, parser.VerbClear,
		parser.VerbToggle, parser.VerbSwipe, parser.VerbScroll:
	default:
		return nil
	}
	sel := e.resolveSelector(*a.Sel)
	// Text is shown on the timeline, so it is masked. Lookup stays exact: the device matches on it.
	return &StepTarget{Verb: string(a.Verb), Text: sysdialog.ScrubKnown(selectorText(sel)), Lookup: toSelectorParam(sel)}
}

// scopedOperand writes one operand of a scoped selector: an #id as #id, a text in quotes.
func scopedOperand(v string, isID bool) string {
	if isID {
		return "#" + v
	}
	return fmt.Sprintf("%q", v)
}

// selectorText writes a resolved selector the way a ProbeScript step does, for the timeline.
func selectorText(s parser.Selector) string {
	if s.State != "" {
		// FP-259: the state is written after the selector, as in the script.
		plain := s
		plain.State = ""
		return selectorText(plain) + " " + s.State
	}
	if s.Match != "" {
		// FP-258: the mode is written before the quoted text, as in the script.
		plain := s
		plain.Match = ""
		return s.Match + " " + selectorText(plain)
	}
	switch s.Kind {
	case parser.SelectorID:
		return "#" + s.Text
	case parser.SelectorType:
		return fmt.Sprintf("type %q", s.Text)
	case parser.SelectorOrdinal:
		return fmt.Sprintf("%q (match %d)", s.Text, s.Ordinal)
	case parser.SelectorPositional:
		out := fmt.Sprintf("%s in %s", scopedOperand(s.Text, s.TargetID), scopedOperand(s.Container, s.RefID))
		for _, r := range s.Ancestors.List() {
			out += " in " + scopedOperand(r.Text, r.ID)
		}
		return out
	case parser.SelectorRelational:
		return fmt.Sprintf("%s %s %s", scopedOperand(s.Text, s.TargetID), s.Relation, scopedOperand(s.Anchor, s.RefID))
	case parser.SelectorContaining:
		out := fmt.Sprintf("%s containing %s", scopedOperand(s.Text, s.TargetID), scopedOperand(s.Anchor, s.RefID))
		for _, r := range s.Also.List() {
			out += " and " + scopedOperand(r.Text, r.ID)
		}
		return out
	}
	return fmt.Sprintf("%q", s.Text)
}

// OnStep registers a callback that receives StepEvents from every executor
// this runner creates (tests, hooks, retries, composite devices).
func (r *Runner) OnStep(cb func(StepEvent)) {
	r.onStep = cb
}

// OnStep registers a per-step callback for every device executor.
func (cr *CompositeRunner) OnStep(cb func(StepEvent)) {
	cr.onStep = cb
}
