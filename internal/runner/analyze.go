package runner

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/alphawavesystems/flutter-probe/internal/ai"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// MaxAnalyzedScreens is the most screens one test sends to the model under --analyze: a cost and time ceiling, so a long
// test with --analyze-steps cannot turn into hundreds of model calls.
const MaxAnalyzedScreens = 20

// ScreenAnalysis is the AI review of one screen of a passing test (`probe test --analyze`). It is advisory report data:
// it never changes a test's result.
type ScreenAnalysis struct {
	Label    string       // "final screen", or the step the screen was taken after
	Image    string       // the file of the screenshot the model saw (redacted per ai.redact), "" when none was taken
	Findings []ai.Finding // what the model reported; empty with Err empty means it looked and found nothing
	Err      string       // why this screen was not reviewed (no vision model, the endpoint failed, ...); Findings is empty then
}

// SetAnalyze turns on the AI review of the screens of this attempt (`probe test --analyze`). The review runs only where a
// caller asks for it (analyzeScreen); nothing is sent to a model otherwise.
func (e *Executor) SetAnalyze(on bool) { e.analyzeOn = on }

// Analysis returns the screens reviewed so far.
func (e *Executor) Analysis() []ScreenAnalysis { return e.analysis }

// analyzeScreen reviews the current screen with the configured vision model and records the outcome. It never returns an
// error and never fails a test: a problem is recorded on the screen's entry. The screenshot goes through the same
// ai.redact rules as every other "with ai" step, and nothing is sent when no provider is configured.
//
// A screen identical to the last reviewed one is not sent again. After the first provider error the rest of the attempt is
// not sent either, so a model server that is down costs one timeout, not one per step.
func (e *Executor) analyzeScreen(ctx context.Context, label string) {
	if !e.analyzeOn || e.analyzeStopped || len(e.analysis) >= MaxAnalyzedScreens {
		return
	}
	label = sysdialog.ScrubKnown(label)
	fail := func(err error) {
		e.analyzeStopped = true
		e.analysis = append(e.analysis, ScreenAnalysis{Label: label, Err: sysdialog.ScrubKnown(err.Error())})
	}
	if e.aiProvider == nil {
		if e.aiConfigErr != nil {
			fail(e.aiConfigErr)
			return
		}
		fail(fmt.Errorf("ai.provider is not configured in probe.yaml"))
		return
	}
	if !e.aiCfg.VisionEnabled() {
		fail(errNeedsVision("--analyze"))
		return
	}
	path, img, err := e.captureRedactedScreenshot(ctx, "analyze")
	if err != nil {
		fail(err)
		return
	}
	sum := sha256.Sum256(img)
	if e.analyzeHashed && sum == e.analyzeLast {
		return
	}
	e.analyzeLast, e.analyzeHashed = sum, true
	findings, err := ai.ReviewScreen(ctx, e.aiProvider, img)
	if err != nil {
		fail(err)
		return
	}
	// The model's text is shown in a report: a resolved environment value it echoed is masked, as in every other AI text.
	for i := range findings {
		findings[i].Text = sysdialog.ScrubKnown(findings[i].Text)
	}
	e.analysis = append(e.analysis, ScreenAnalysis{Label: label, Image: path, Findings: findings})
}

// runBodyAnalyzed runs the steps of a test body like RunBody and reviews the screen after each step that passed, when
// perStep is set. The caller reviews the final screen itself, once the whole body has passed.
func (e *Executor) runBodyAnalyzed(ctx context.Context, steps []parser.Step, perStep bool) error {
	if !e.analyzeOn || !perStep {
		return e.RunBody(ctx, steps)
	}
	for i, step := range steps {
		if err := e.runStep(ctx, step); err != nil {
			return err
		}
		e.analyzeScreen(ctx, fmt.Sprintf("after step %d: %s", i+1, e.stepDescription(step)))
	}
	return nil
}
