package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/alphawavesystems/flutter-probe/internal/contract"
	"image"
	"io"
	mathrand "math/rand"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/ai"
	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/l10n"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/redact"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// generateToken creates a random 32-character hex token for pre-shared restart tokens.
func generateToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Executor walks an AST body and dispatches commands to a ProbeLink client.
type Executor struct {
	client               probelink.ProbeClient
	deviceCtx            *DeviceContext              // nil in dry-run mode
	onReconnect          func(probelink.ProbeClient) // callback to update Runner's client ref
	timeout              time.Duration
	recipes              map[string]parser.RecipeDef // loaded recipes by name
	envWarned            map[string]bool
	useNote              string              // appended to "unknown recipe call" (missing `use` targets)
	vars                 map[string]string   // variable scope for data-driven tests
	clip                 *clipboardTaint     // the taint of the device clipboard; shared by the executors of one device (see clipboard)
	callEnv              []map[string]string // the named arguments of the recipe calls that are running, outermost first (see runRecipeCall)
	tainted              map[string]bool     // names of variables whose value came from a page (see taint.go); nothing in production code sets one yet
	verbose              bool
	depth                int                // indentation depth for verbose logging
	artifacts            []string           // collected screenshot paths (on-device)
	visual               *visual.Comparator // nil if visual regression is not configured
	warnOut              io.Writer          // where warnf writes; nil means os.Stderr
	aiCfg                config.AIConfig    // from probe.yaml's ai: block
	aiProvider           ai.VisionProvider  // nil unless ai.provider/ai.api_key are both set and valid
	aiConfigErr          error              // set by SetAI when ai.provider has an unrecognized value
	aiText               ai.TextCompleter   // set only when ai.vision: false (text-only `with ai`)
	analyzeOn            bool               // `probe test --analyze`: screens of this attempt are reviewed by the AI model
	analyzeStopped       bool               // a review failed, so the rest of the attempt sends nothing more
	analyzeHashed        bool               // analyzeLast holds the hash of the last screen sent
	analyzeLast          [32]byte
	analysis             []ScreenAnalysis
	selectorFailures     []selectorFailure  // failed selector steps of this executor, for FailedSelector
	resolvedSelectors    []resolvedSelector // selectors the running step resolved, cleared when the step ends
	maxReconnectAttempts int                // max auto-reconnect attempts per call (default 4)
	startedAt            time.Time          // when this executor (one test attempt) was made
	testLimit            time.Duration      // the attempt's per-test limit (defaults.test_timeout); zero is off. A literal wait at or above it fails at once
	crashReport          *CrashReport       // set by collectCrashOnce when the app died during the test
	crashTries           int                // collections tried so far
	appStopped           bool               // the test stopped the app on purpose (a kill step) and has not launched it again
	hooks                executorTestHooks  // set only by tests
	reconnectBackoff     time.Duration      // base delay for exponential reconnect backoff (default 1s)
	reconnectMu          sync.Mutex         // serializes concurrent tryReconnect calls
	clientGen            atomic.Uint64      // incremented on each successful reconnect
	stateRetry           bool               // inside `within`: a state check that does not hold yet is retried (FP-180)
	implicitWait         time.Duration      // retry a step whose target is not on screen yet for up to this long (0 = off)
	perfBudgetMs         float64            // slow-frame budget for measuring windows (0 = agent default)
	perf                 perfState          // open measuring window and finished measurements
	http                 httpState          // recorded backend traffic bookkeeping (`wait for response`, mocks)
	contractFiles        []string           // contracts.openapi, resolved; read on the first `matches contract` step (FP-211)
	contractSpec         *contract.Spec     // the loaded contract
	contractErr          error              // why contractSpec could not be loaded
	envLayers            EnvLayers          // where ${NAME} values come from besides the process environment
	launchTimeout        time.Duration      // bounds restart/clear-data force-stop+relaunch+reconnect (default 120s, from agent.launch_timeout)

	frames []Frame // the pictures the test took, with where each came from (FP-278)

	recorder    StepRecorder
	onStep      func(StepEvent) // optional per-step observer (Studio live highlight)
	stepFile    string          // attribution for StepEvents
	stepTest    string
	stepAttempt int

	// `start recording` / `stop recording` (FP-240): the recorder factory, whether the whole test is already recorded, and the state.
	newStepRecorder func() videoRecorder
	wholeTestVideo  bool
	stepRec         stepRecording
}

// NewExecutor creates an Executor.
func NewExecutor(client probelink.ProbeClient, deviceCtx *DeviceContext, onReconnect func(probelink.ProbeClient), timeout time.Duration, verbose bool) *Executor {
	return &Executor{
		client:      client,
		deviceCtx:   deviceCtx,
		onReconnect: onReconnect,
		timeout:     timeout,
		recipes:     make(map[string]parser.RecipeDef),
		vars:        make(map[string]string),
		verbose:     verbose,
	}
}

// SetReconnectPolicy configures the auto-reconnect behavior. Both values are taken
// from agent.reconnect_attempts and agent.reconnect_backoff in probe.yaml.
// Zero values fall back to defaults (4 attempts, 1s base) when first used.
func (e *Executor) SetReconnectPolicy(attempts int, backoff time.Duration) {
	e.maxReconnectAttempts = attempts
	e.reconnectBackoff = backoff
}

// defaultLaunchTimeout is used when SetLaunchTimeout is never called (e.g. dry-run mode)
// or is called with a zero value.
const defaultLaunchTimeout = 120 * time.Second

// SetLaunchTimeout configures the timeout applied to `restart the app`/`clear app data`,
// taken from agent.launch_timeout in probe.yaml. A zero value falls back to the default.
// SetImplicitWait makes tap/type/long press/double tap/clear/swipe/drag and plain `see`
// steps wait up to d for their target to appear instead of failing at once (the
// behaviour of Maestro's implicit waiting). 0 turns it off.
func (e *Executor) SetImplicitWait(d time.Duration) {
	e.implicitWait = d
}

func (e *Executor) SetLaunchTimeout(d time.Duration) {
	e.launchTimeout = d
}

// launchTimeoutOrDefault returns the configured launch timeout, or defaultLaunchTimeout
// if it was never set.
func (e *Executor) launchTimeoutOrDefault() time.Duration {
	if e.launchTimeout <= 0 {
		return defaultLaunchTimeout
	}
	return e.launchTimeout
}

// RegisterRecipe adds a recipe to the executor's scope.
func (e *Executor) RegisterRecipe(r parser.RecipeDef) {
	e.recipes[r.Name] = r
}

// SetVar sets a variable (used for data-driven row substitution).
func (e *Executor) SetVar(key, value string) {
	e.setVar(key, value, false)
}

// SetVisual configures visual regression comparison for this executor.
func (e *Executor) SetVisual(c *visual.Comparator) {
	e.visual = c
}

// warnf writes a warning line (the yellow sign the CLI uses) to standard error, where the structured results of the MCP tools
// pick warnings up; a test sets warnOut to read it.
func (e *Executor) warnf(format string, a ...any) {
	w := e.warnOut
	if w == nil {
		w = os.Stderr
	}
	fmt.Fprintf(w, "    \033[33m\u26a0\033[0m  "+format+"\n", a...)
}

// SetAI configures the vision provider for "with ai" assertions from
// probe.yaml's ai: block. Leaves aiProvider nil when AIConfig.Configured()
// is false — probe.RunTests already fails fast on that (plus provider:
// local's endpoint requirement) before any device connects (see
// internal/cli/test.go's validateAIConfig), so reaching here with a "with
// ai" step and no provider means a caller drove the executor directly. An
// unrecognized ai.provider value, or a provider: local missing its
// endpoint/model, is recorded in aiConfigErr and surfaced only if a "with
// ai" step actually runs, rather than failing every test in the run for a
// config that may go unused.
func (e *Executor) SetAI(cfg config.AIConfig) {
	e.aiCfg = cfg
	if !cfg.Configured() {
		return
	}
	provider, err := ai.NewVisionProvider(cfg.Provider, config.ResolveEnvVar(cfg.APIKey), cfg.Model, config.ResolveEnvVar(cfg.Endpoint), cfg.Timeout)
	if err != nil {
		e.aiConfigErr = err
		return
	}
	e.aiProvider = provider
	if !cfg.VisionEnabled() {
		// Text-only model (FP-14): `see "..." with ai` is judged from the
		// screen's visible texts, so a plain text completer is needed too.
		e.aiText, err = ai.NewTextCompleter(cfg.Provider, config.ResolveEnvVar(cfg.APIKey), cfg.Model, config.ResolveEnvVar(cfg.Endpoint), cfg.Timeout)
		if err != nil {
			e.aiConfigErr = err
			e.aiProvider = nil
		}
	}
}

// Artifacts returns the list of screenshot paths collected during execution.
func (e *Executor) Artifacts() []string {
	return e.artifacts
}

// AddArtifact appends a path to the collected artifacts.
func (e *Executor) AddArtifact(path string) {
	e.artifacts = append(e.artifacts, path)
}

// RunBody executes a slice of steps sequentially.
func (e *Executor) RunBody(ctx context.Context, steps []parser.Step) error {
	for _, step := range steps {
		if err := e.runStep(ctx, step); err != nil {
			return err
		}
	}
	return nil
}

// RunStep executes a single step. CompositeRunner uses this to interleave
// device steps with sync barrier coordination.
func (e *Executor) RunStep(ctx context.Context, step parser.Step) error {
	return e.runStep(ctx, step)
}

// dispatchStep routes a step to its verb-specific run method. It is the
// single dispatch point for both the initial attempt and the
// post-reconnect retry in runStep — issue #237 came from these being two
// hand-maintained copies of the same switch that drifted apart (the retry
// copy was missing RecipeCall, ConditionalStep, LoopStep, RetryStep, and
// HTTPCallStep), so a connection error surfacing from any of those step
// kinds could reconnect but never actually re-run the step.
//
// Two contexts, matching the original switch's split: stepCtx carries the
// per-step timeout; block-shaped steps (conditional/loop/retry/recipe/HTTP)
// receive the parent ctx instead because they manage their own per-step
// timeouts internally for each nested step.
func (e *Executor) dispatchStep(ctx, stepCtx context.Context, step parser.Step) error {
	switch s := step.(type) {
	case parser.ActionStep:
		return e.runAction(stepCtx, s)
	case parser.AssertStep:
		return e.runAssert(stepCtx, s)
	case parser.AssertNoDefectsStep:
		return e.runAssertNoDefects(stepCtx, s)
	case parser.AssertValueStep:
		return e.runAssertValue(s)
	case parser.FailStep:
		return e.runFail(s)
	case parser.SystemDialogStep:
		return e.runSystemDialog(stepCtx, s)
	case parser.WaitStep:
		return e.runWait(stepCtx, s)
	case parser.ConditionalStep:
		return e.runConditional(ctx, s) // parent ctx — conditional manages its own timeout
	case parser.LoopStep:
		return e.runLoop(ctx, s)
	case parser.RetryStep:
		return e.runRetry(ctx, s)
	case parser.TravelStep:
		return e.runTravel(ctx, s) // parent ctx — travel manages its own pacing over the whole route
	case parser.DartBlock:
		return e.runDart(stepCtx, s)
	case parser.MockBlock:
		return e.runMock(stepCtx, s)
	case parser.HTTPStep:
		return e.runHTTPStep(stepCtx, s)
	case parser.PerfStep:
		return e.runPerf(stepCtx, s)
	case parser.RecipeCall:
		return e.runRecipeCall(ctx, s)
	case parser.HTTPCallStep:
		return e.runHTTPCall(stepCtx, s)
	}
	return nil
}

func (e *Executor) runStep(ctx context.Context, step parser.Step) error {
	if t, ok := step.(parser.TimedStep); ok {
		// `... within N seconds`: this step gets its own time budget, both as its timeout
		// and as the window an implicit wait keeps retrying a missing target.
		oldTimeout, oldWait, oldState := e.timeout, e.implicitWait, e.stateRetry
		e.timeout, e.implicitWait, e.stateRetry = t.Within, t.Within, true
		defer func() { e.timeout, e.implicitWait, e.stateRetry = oldTimeout, oldWait, oldState }()
		return e.runStep(ctx, t.Inner)
	}
	// Use a longer timeout for restart/clear — they kill the app and reconnect
	stepTimeout := e.timeout
	isLifecycleAction := false
	if a, ok := step.(parser.ActionStep); ok {
		if a.Verb == parser.VerbRestart || a.Verb == parser.VerbClearAppData || (a.Verb == parser.VerbOpen && len(a.Args) > 0) {
			stepTimeout = e.launchTimeoutOrDefault()
		}
		// Don't auto-reconnect for actions that intentionally close the connection
		if a.Verb == parser.VerbRestart || a.Verb == parser.VerbClearAppData || a.Verb == parser.VerbKill || (a.Verb == parser.VerbOpen && len(a.Args) > 0) {
			isLifecycleAction = true
		}
	}
	stepCtx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()

	start := time.Now()
	desc := e.stepDescription(step)
	e.emitStep(step, desc, StepStarted, 0, nil)

	// Real-time feedback: print the step description before it runs.
	if desc != "" {
		if e.verbose {
			PrintStepBefore(e.depth, desc)
		} else {
			PrintCurrentStep(desc)
		}
	}

	// Launch a ticker goroutine that prints progress lines every 5 seconds for
	// slow steps. It also emits a one-time warning at 80% of the step timeout.
	// The goroutine is always started when there's a description — it exits
	// immediately via <-stopTicker if the step finishes fast (< 5s).
	var extraLines atomic.Int32
	stopTicker := make(chan struct{})
	tickerDone := make(chan struct{})
	if desc != "" {
		go runStepTicker(stepCtx, desc, e.depth, 5*time.Second, stopTicker, tickerDone, &extraLines)
	}

	err := e.dispatchStep(ctx, stepCtx, step)
	e.noteAppState(step, err)

	// Implicit wait: the target of a tap/type/see is often not there yet (a sign-in is
	// still in flight, a screen is still animating in). Retry "not found" until the
	// configured time has passed instead of failing at once.
	// FP-180: inside `within`, a state check (`is enabled`, `is checked`, ...) that does not hold yet is retried too.
	retryable := func(err error) bool {
		return isNotFoundError(err) || isTransientAssertion(err) || (e.stateRetry && isStateCheckStep(step) && isStateMismatch(err))
	}
	if err != nil && e.implicitWait > 0 && implicitWaitable(step) && retryable(err) {
		deadline := time.Now().Add(e.implicitWait)
		for err != nil && retryable(err) && time.Now().Before(deadline) && ctx.Err() == nil {
			select {
			case <-time.After(300 * time.Millisecond):
			case <-ctx.Done():
			}
			err = e.dispatchStep(ctx, stepCtx, step)
		}
	}

	// Auto-reconnect: if the step failed due to a connection error and this
	// isn't a lifecycle action (restart/kill/clear), try to reconnect and retry.
	// Uses exponential backoff with jitter — see tryReconnect for the formula.
	// Not when a limit (test_timeout) ended ctx: the call failed because the attempt ran past its limit, and a
	// reconnect would spend the cleanup budget on an adb round trip. A deadline is the limit's only signal; a Ctrl-C
	// (a cancel) still reconnects as it always did, so a run without the limit behaves as before.
	if err != nil && !isLifecycleAction && isConnectionError(err) && e.deviceCtx != nil && e.client != nil && ctx.Err() != context.DeadlineExceeded {
		e.collectCrashOnce(ctx) // before anything reconnects or relaunches; does nothing unless the run asked for crash evidence
		maxAttempts := e.maxReconnectAttempts
		if maxAttempts == 0 {
			maxAttempts = 4
		}
		for attempt := 1; attempt <= maxAttempts; attempt++ {
			// PT-25: the outer ctx passed into runStep has no deadline of its
			// own (only Ctrl-C cancels it) — bound each reconnect attempt to
			// stepTimeout so a hung adb/device call during reconnect can't
			// leave the CLI sitting silent indefinitely, only recoverable by
			// manually interrupting it.
			reconnectCtx, reconnectCancel := context.WithTimeout(ctx, stepTimeout)
			reconnect := e.tryReconnect
			if e.hooks.reconnect != nil { // tests drive the reconnect outcome; nil is the real reconnect
				reconnect = e.hooks.reconnect
			}
			reconnErr := reconnect(reconnectCtx, attempt)
			reconnectCancel()
			if reconnErr != nil {
				err = fmt.Errorf("%w (auto-reconnect attempt %d failed: %v)%s", err, attempt, reconnErr, e.reconnectHint(ctx))
				break
			}
			// Retry the step with a fresh timeout. Issue #237: this used to
			// be a second, hand-duplicated copy of the dispatch switch above
			// that had quietly drifted out of sync — it was missing
			// parser.RecipeCall (among others), so a connection error
			// surfacing from a recipe call (e.g. `goto feed`, or any nested
			// recipe call within it) could never actually be retried here:
			// the switch matched nothing, `err` stayed the stale
			// pre-reconnect error, isConnectionError(err) stayed true, and
			// the loop churned through every remaining attempt calling
			// tryReconnect again — which closes the connection tryReconnect
			// itself *just* established the attempt before — without ever
			// re-running the step, burning the whole retry budget for
			// nothing and leaving the connection in whatever state the last
			// reconnect attempt happened to land in. Calling the exact same
			// dispatchStep helper as the initial attempt makes the two
			// switches structurally the same switch, so they can't drift
			// apart like this again.
			retryCtx, retryCancel := context.WithTimeout(ctx, stepTimeout)
			err = e.dispatchStep(ctx, retryCtx, step)
			retryCancel()
			if err == nil || !isConnectionError(err) {
				break // either succeeded or a non-connection error
			}
		}
	}

	// FP-13: a deadline error names nothing by itself — add the step line, the
	// step and what the screen showed. Skipped for lifecycle actions (restart/
	// kill/clear), where the agent is intentionally gone and can't be asked.
	if !isLifecycleAction {
		// A limit (a deadline on the enclosing context) is not a step timeout: the snapshot the annotation asks the agent for could outlive the
		// grace budget. A cancel (Ctrl-C) is not a deadline, so it is annotated as it always was.
		if ctx.Err() != context.DeadlineExceeded {
			err = annotateStepTimeout(e.client, step, desc, stepTimeout, err)
		}
	}
	err = annotateStepError(step, desc, err)
	err = e.scrubEnv(err)
	e.noteSelectorFailure(step, desc, err)

	// Stop the ticker goroutine and wait for it to fully exit before reading
	// extraLines or printing the result — this eliminates any output race.
	if desc != "" {
		close(stopTicker)
		<-tickerDone
	}

	if desc != "" {
		elapsed := time.Since(start)
		if e.verbose {
			PrintStepAfterN(e.depth, desc, elapsed, err, int(extraLines.Load()))
		} else {
			ClearCurrentStep()
		}
	}

	// "optional": the step already ran (or was retried above) — this only
	// changes what happens after a genuine failure. Connection errors still
	// propagate, since those mean the session itself is broken, not that
	// the target simply wasn't there; that distinction is what separates
	// this from "if visible", which never even attempts the step.
	if err != nil && !isConnectionError(err) && stepIsOptional(step) {
		fmt.Printf("    \033[33m⚠\033[0m  optional step failed, continuing: %v\n", err)
		e.emitStep(step, desc, StepSkipped, time.Since(start), err)
		return nil
	}

	// Crash evidence (opt-in, read-only): a step that failed for any other reason, such as a timeout while the app died during a wait, gets one look at whether the
	// app is dead. It changes nothing about the step's outcome or message; a lost connection was looked at before its reconnect attempts, above.
	if err != nil && !isLifecycleAction && ctx.Err() == nil {
		e.collectCrashOnce(ctx)
	}

	if err != nil {
		e.emitStep(step, desc, StepFailed, time.Since(start), err)
	} else {
		e.emitStep(step, desc, StepPassed, time.Since(start), nil)
	}
	return err
}

// stepIsOptional reports whether step was parsed with a trailing "optional"
// modifier. Only ActionStep and AssertStep currently support it.
func stepIsOptional(step parser.Step) bool {
	switch s := step.(type) {
	case parser.ActionStep:
		return s.Optional
	case parser.AssertStep:
		return s.Optional
	case parser.SystemDialogStep:
		return s.Optional
	case parser.WaitStep:
		return s.Optional
	case parser.HTTPStep:
		return s.Optional
	case parser.AssertNoDefectsStep:
		return s.Optional
	}
	return false
}

// runStepTicker is run in a goroutine by runStep. It emits ⏱ progress lines
// every tickInterval for slow steps and a one-time ⚠ warning at 80% of the
// step's context deadline. It exits when stop is closed or ctx is cancelled.
func runStepTicker(
	ctx context.Context,
	desc string,
	depth int,
	tickInterval time.Duration,
	stop <-chan struct{},
	done chan<- struct{},
	extraLines *atomic.Int32,
) {
	defer close(done)

	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	goroutineStart := time.Now()
	warnPrinted := false

	// Derive the total step timeout from the context deadline so we can emit
	// the 80% warning at the right moment.
	var timeoutDur time.Duration
	if deadline, ok := ctx.Deadline(); ok {
		timeoutDur = deadline.Sub(goroutineStart)
	}

	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			return
		case t := <-ticker.C:
			elapsed := t.Sub(goroutineStart)
			PrintStepTick(depth, desc, elapsed)
			extraLines.Add(1)

			// Emit the 80% warning exactly once, after the threshold is crossed.
			if !warnPrinted && timeoutDur > 0 {
				threshold := time.Duration(float64(timeoutDur) * 0.80)
				if elapsed >= threshold {
					PrintStepWarning(depth, desc, elapsed, timeoutDur)
					extraLines.Add(1)
					warnPrinted = true
				}
			}
		}
	}
}

// stepDescription returns a human-readable description of the step.
func (e *Executor) stepDescription(step parser.Step) string {
	switch s := step.(type) {
	case parser.SystemDialogStep:
		return systemDialogDescription(s)
	case parser.ActionStep:
		switch s.Verb {
		case parser.VerbTap:
			if d := pointDescription(s); d != "" {
				return d + repeatSuffix(s)
			}
			if s.Sel != nil {
				return fmt.Sprintf("tap %q", s.Sel.Text) + repeatSuffix(s)
			}
		case parser.VerbDoubleTap:
			if d := pointDescription(s); d != "" {
				return d
			}
			if s.Sel != nil {
				return fmt.Sprintf("double tap %q", s.Sel.Text)
			}
		case parser.VerbType:
			target := ""
			if s.Sel != nil {
				target = fmt.Sprintf(" into %q", s.Sel.Text)
			}
			// A let variable can hold a value the run expanded from the environment, so the text is masked
			// like any other printed value.
			return fmt.Sprintf("type %q%s", sysdialog.ScrubKnown(e.resolveVars(s.Text)), target)
		case parser.VerbClear:
			if s.Sel != nil {
				return fmt.Sprintf("clear %q", s.Sel.Text)
			}
		case parser.VerbSwipe:
			if d := pointDescription(s); d != "" {
				return d
			}
			return fmt.Sprintf("swipe %s", s.Direction)
		case parser.VerbScroll:
			if s.Until != nil {
				return fmt.Sprintf("scroll %s until %q appears", s.Direction, s.Until.Text)
			}
			return fmt.Sprintf("scroll %s", s.Direction)
		case parser.VerbOpen:
			return openAppShown(s)
		case parser.VerbClose:
			// Campaign finding: `close keyboard` used to print "close the
			// app" in progress output — Name distinguishes the two forms.
			if s.Name == "keyboard" {
				return "close keyboard"
			}
			return "close the app"
		case parser.VerbGoBack:
			return "go back"
		case parser.VerbPressEnter:
			return "press enter"
		case parser.VerbPressKey:
			return "press " + s.Name
		case parser.VerbTakeShot:
			if s.Sel != nil {
				return fmt.Sprintf("screenshot %q of %q", s.Name, s.Sel.Text)
			}
			return fmt.Sprintf("screenshot %q", s.Name)
		case parser.VerbCompareShot:
			label := fmt.Sprintf("compare screenshot %q", s.Name)
			if s.Sel != nil {
				label += fmt.Sprintf(" of %q", s.Sel.Text)
			}
			if s.BaselinePath != "" {
				label += fmt.Sprintf(" against %q", s.BaselinePath)
			}
			if s.MatchPercent > 0 {
				label += fmt.Sprintf(" within %g percent", s.MatchPercent)
			}
			return label
		case parser.VerbDumpTree:
			return "dump tree"
		case parser.VerbLog:
			return fmt.Sprintf("log %q", s.Name)
		case parser.VerbPause:
			return "pause"
		case parser.VerbRestart:
			return "restart the app"
		case parser.VerbClearAppData:
			if s.AppID != "" {
				return fmt.Sprintf("clear app data %q", s.AppID)
			}
			return "clear app data"
		case parser.VerbClearKeychain:
			return "clear keychain"
		case parser.VerbPressHome:
			return "press home"
		case parser.VerbForegroundApp:
			return "bring the app to the foreground"
		case parser.VerbPressDeviceKey:
			return "press " + s.Name
		case parser.VerbBackgroundApp:
			return fmt.Sprintf("background the app for %g seconds", float64(s.DurationMs)/1000)
		case parser.VerbRotate:
			return "rotate " + s.Name
		case parser.VerbAllowPermission:
			return fmt.Sprintf("allow permission %q", s.Name)
		case parser.VerbDenyPermission:
			return fmt.Sprintf("deny permission %q", s.Name)
		case parser.VerbGrantAllPerms:
			return "grant all permissions"
		case parser.VerbRevokeAllPerms:
			return "revoke all permissions"
		case parser.VerbUnsetPermission:
			return fmt.Sprintf("unset permission %q", s.Name)
		case parser.VerbUnsetAllPerms:
			return "unset all permissions"
		case parser.VerbLongPress:
			if d := pointDescription(s); d != "" {
				return d
			}
			if s.Sel != nil {
				return fmt.Sprintf("long press %q", s.Sel.Text)
			}
		case parser.VerbToggle:
			if s.Sel != nil {
				return fmt.Sprintf("toggle %q", s.Sel.Text)
			}
			return fmt.Sprintf("toggle %q", s.Name)
		case parser.VerbKill:
			if s.AppID != "" {
				return fmt.Sprintf("kill the app %q", s.AppID)
			}
			return "kill the app"
		case parser.VerbCopyClipboard:
			return fmt.Sprintf("copy %q to clipboard", s.Text)
		case parser.VerbPasteClipboard:
			return "paste from clipboard"
		case parser.VerbSetLocation:
			return fmt.Sprintf("set location %s", s.Name)
		case parser.VerbSetLanguage:
			return fmt.Sprintf("set language %q", s.Name)
		case parser.VerbSetAppearance:
			return fmt.Sprintf("set appearance %s", s.Name)
		case parser.VerbSetFontScale:
			return fmt.Sprintf("set font scale %s", s.Name)
		case parser.VerbSetAirplaneMode:
			return fmt.Sprintf("set airplane mode %s", s.Name)
		case parser.VerbToggleAppearance:
			return "toggle appearance"
		case parser.VerbToggleAirplaneMode:
			return "toggle airplane mode"
		case parser.VerbStartRecording, parser.VerbStopRecording:
			return stepRecordingText(s)
		case parser.VerbVerifyBrowser:
			return "verify external browser opened"
		case parser.VerbEnrollBiometric:
			return "enroll biometric"
		case parser.VerbBiometricMatch:
			return "biometric match"
		case parser.VerbBiometricNoMatch:
			return "biometric no match"
		case parser.VerbDeliverSignal:
			return fmt.Sprintf("deliver signal %q", s.Name)
		case parser.VerbReadWithAI:
			return fmt.Sprintf("read %q with ai into %s", s.Text, s.Name)
		case parser.VerbAddMedia:
			return fmt.Sprintf("add media %q", s.Name)
		case parser.VerbTapNative:
			return fmt.Sprintf("tap native %q", s.Name)
		case parser.VerbCopyText:
			if s.Sel != nil {
				return fmt.Sprintf("copy text of %q to clipboard", s.Sel.Text)
			}
		case parser.VerbErase:
			return fmt.Sprintf("erase %d characters", s.Count)
		case parser.VerbStoreText:
			if s.Sel != nil {
				return fmt.Sprintf("store text of %q as %q", s.Sel.Text, capShown(s.Name))
			}
		case parser.VerbStoreWebView:
			// the value is read from a page: the line never shows it, only where it goes
			t := e.webViewShown(s.WebView)
			line := "store text of css:" + strconv.Quote(t.Value) + " in webview"
			if t.Page != "" {
				line += " " + strconv.Quote(t.Page)
			}
			return line + " as " + strconv.Quote(capShown(s.Name))
		case parser.VerbTapWebView:
			return "tap " + e.webViewShown(s.WebView).String()
		case parser.VerbTypeWebView:
			// like `type`, the text is masked: a let variable can hold a value the run expanded from the environment
			return fmt.Sprintf("type %q into %s", capShown(sysdialog.ScrubKnown(e.resolveVars(s.Text))), e.webViewShown(s.WebView).String())
		case parser.VerbTypeNative:
			// like `type`, the text is masked: a let variable can hold a value the run expanded from the environment
			return fmt.Sprintf("type native %q into %q", sysdialog.ScrubKnown(e.resolveVars(s.Text)), s.Name)
		default:
			return string(s.Verb)
		}
	case parser.AssertStep:
		neg := ""
		if s.Negated {
			neg = "don't "
		}
		if len(s.Any) > 0 {
			return fmt.Sprintf("%ssee any of %q", neg, s.Any)
		}
		if s.Appearance != "" {
			return fmt.Sprintf("%ssee appearance %s", neg, s.Appearance)
		}
		if s.WebView != nil {
			return fmt.Sprintf("%ssee %s", neg, e.webViewShown(s.WebView).String())
		}
		if s.Native {
			return fmt.Sprintf("%ssee native %q", neg, s.Sel.Text)
		}
		return fmt.Sprintf("%ssee %q", neg, s.Sel.Text)
	case parser.AssertNoDefectsStep:
		return "assert no visual defects with ai"
	case parser.AssertValueStep:
		return describeAssertValue(s)
	case parser.FailStep:
		return "fail"
	case parser.WaitStep:
		switch s.Kind {
		case parser.WaitDuration:
			return fmt.Sprintf("wait %.0f seconds", s.Duration)
		case parser.WaitAppears:
			if s.Pattern != "" {
				return fmt.Sprintf("wait until %q appears matching %q", s.Target, s.Pattern)
			}
			return fmt.Sprintf("wait until %q appears", s.Target)
		case parser.WaitDisappears:
			return fmt.Sprintf("wait until %q disappears", s.Target)
		case parser.WaitAny:
			return fmt.Sprintf("wait until any of %q appears", s.Any)
		case parser.WaitWebView:
			t := e.webViewShown(s.WebView)
			// the target's own string form ends in "in webview": the word "appears" goes before it
			v := strconv.Quote(t.Value)
			if t.Kind == parser.WebViewCSS {
				v = "css:" + v
			}
			d := fmt.Sprintf("wait until %s appears in webview", v)
			if t.Page != "" {
				d += " " + strconv.Quote(t.Page)
			}
			return d
		case parser.WaitPageLoad:
			return "wait for page to load"
		case parser.WaitNetworkIdle:
			return "wait for network idle"
		case parser.WaitAnimations:
			return "wait for animations to end"
		default:
			return "wait"
		}
	case parser.ConditionalStep:
		if s.Response != nil {
			return fmt.Sprintf("if response %s %s", refString(s.Response.Ref), describeCheck(s.Response.Check))
		}
		if s.Platform != "" {
			return "if platform is " + s.Platform
		}
		if s.Value != nil {
			return "if " + describeValueCond(s.Value)
		}
		return fmt.Sprintf("if %q appears", s.Condition)
	case parser.PerfStep:
		switch s.Kind {
		case parser.PerfStart:
			return fmt.Sprintf("start measuring %q", s.Name)
		case parser.PerfStop:
			return "stop measuring"
		}
		return fmt.Sprintf("see %s below %g", strings.ReplaceAll(s.Metric, "_", " "), s.Limit)
	case parser.HTTPStep:
		switch s.Kind {
		case parser.HTTPWaitResponse:
			return "wait for response " + refString(s.Ref)
		case parser.HTTPSeeResponse:
			return fmt.Sprintf("see response %s %s", refString(s.Ref), describeCheck(s.Check))
		case parser.HTTPStoreResponse:
			return fmt.Sprintf("store response %s json %q as %s", refString(s.Ref), s.Path, s.Var)
		case parser.HTTPSeeRequests:
			return fmt.Sprintf("see %s requests %s", countWord(s.Count), refString(s.Ref))
		case parser.HTTPClearRequests:
			return "clear recorded requests"
		}
	case parser.RecipeCall:
		return s.Name
	case parser.LoopStep:
		if s.Condition != "" || s.Value != nil {
			word := "while"
			if s.Until {
				word = "until"
			}
			if s.Value != nil {
				return fmt.Sprintf("repeat %s %s up to %d times", word, describeValueCond(s.Value), s.Max)
			}
			return fmt.Sprintf("repeat %s %q appears up to %d times", word, s.Condition, s.Max)
		}
		return fmt.Sprintf("repeat %d times", s.Count)
	case parser.RetryStep:
		return fmt.Sprintf("retry %d times", s.Count)
	case parser.TravelStep:
		if s.Duration > 0 {
			return fmt.Sprintf("travel through %d waypoints over %.0f seconds", len(s.Waypoints), s.Duration)
		}
		return fmt.Sprintf("travel through %d waypoints", len(s.Waypoints))
	case parser.HTTPCallStep:
		return fmt.Sprintf("call %s %q", s.Method, s.URL)
	}
	return ""
}

// ---- Action execution ----

func (e *Executor) runAction(ctx context.Context, a parser.ActionStep) error {
	// "if visible" suffix: check if the selector is visible before executing.
	// If not visible, skip silently (no error). Connection errors propagate.
	if a.IfVisible && a.Sel != nil {
		checkCtx, cancel := context.WithTimeout(ctx, 1*time.Second)
		err := e.client.See(checkCtx, probelink.SeeParams{
			Selector: toSelectorParam(e.resolveSelector(*a.Sel)),
		})
		cancel()
		if err != nil {
			if isConnectionError(err) {
				return err // propagate connection errors for auto-reconnect
			}
			return nil // not visible — skip silently
		}
	}

	switch a.Verb {
	case parser.VerbOpen:
		if a.AppID != "" || len(a.Args) > 0 {
			if handled, err := e.openAppStep(ctx, a); handled {
				return err
			}
		}
		// FP-256: after `press home` the app is behind the home screen. Launching it again puts it back in front without a restart
		// (the same call `background the app` ends with); the agent's own `open` could not, as it runs inside the backgrounded app.
		if e.deviceCtx != nil && e.deviceCtx.TakeHomePressed() {
			if err := e.deviceCtx.LaunchApp(ctx); err != nil {
				return fmt.Errorf("open the app: %w", err)
			}
		} else if e.deviceCtx != nil && e.deviceCtx.Manager != nil && e.deviceCtx.TakeNeverLaunched() {
			// FP-279: the run attached to an app that was already running, perhaps behind the launcher from an earlier run. Bring it forward
			// without a restart (state and connection stay); a device that cannot is warned about, as before the step passed without it.
			if err := e.deviceCtx.BringToForeground(ctx); err != nil {
				fmt.Printf("    \033[33m⚠\033[0m  open the app: could not bring the app to the front: %v\n", err)
			}
		}
		screen := ""
		if a.Sel != nil {
			screen = a.Sel.Text
		}
		err := e.client.Open(ctx, screen)
		if err == nil || !isConnectionError(err) || e.deviceCtx == nil {
			return err
		}
		// PT-09 (found while documenting cross-test state behavior): `open the
		// app` after `kill the app` closes the connection but never actually
		// relaunches — this just sent an RPC over the now-dead client, which
		// failed, and runStep's generic reconnect-on-error path only re-dials
		// assuming the app process is already running again on its own. It
		// never was (kill force-stopped it), so this used to retry a dial to
		// a genuinely dead process until it gave up. Launch the app for real
		// here, the same way `restart the app` does, before reconnecting.
		e.noteRestart()
		if err := e.deviceCtx.RestartApp(ctx); err != nil {
			return fmt.Errorf("open the app: %w", err)
		}
		newClient, reconnErr := e.deviceCtx.Reconnect(ctx)
		if reconnErr != nil {
			return fmt.Errorf("open the app: %w", reconnErr)
		}
		e.client = newClient
		e.reapplyMocks(ctx)
		e.reapplyPerf(ctx)
		if e.onReconnect != nil {
			e.onReconnect(newClient)
		}
		return nil

	case parser.VerbTap:
		return e.repeatTap(ctx, a, func() error {
			if a.At != nil {
				return e.pointerStep(ctx, a)
			}
			if a.Sel == nil {
				return fmt.Errorf("tap: missing selector at line %d", a.Line)
			}
			return e.client.Tap(ctx, forAction(toSelectorParam(e.resolveSelector(*a.Sel))))
		})

	case parser.VerbDoubleTap:
		if a.At != nil {
			return e.pointerStep(ctx, a)
		}
		if a.Sel == nil {
			return fmt.Errorf("double tap: missing selector at line %d", a.Line)
		}
		return e.client.DoubleTap(ctx, forAction(toSelectorParam(e.resolveSelector(*a.Sel))))

	case parser.VerbLongPress:
		if a.At != nil {
			return e.pointerStep(ctx, a)
		}
		if a.Sel == nil {
			return fmt.Errorf("long press: missing selector at line %d", a.Line)
		}
		return e.client.LongPress(ctx, forAction(toSelectorParam(e.resolveSelector(*a.Sel))))

	case parser.VerbType:
		text := e.resolve(a.Text)
		var sel probelink.SelectorParam
		if a.Sel != nil {
			sel = forAction(toSelectorParam(e.resolveSelector(*a.Sel)))
		}
		return e.client.TypeText(ctx, sel, text)

	case parser.VerbClear:
		if a.Sel == nil {
			// Bare `clear`: the field that has focus (an empty selector; the agent
			// resolves it). This used to be a silent no-op.
			return e.client.Clear(ctx, probelink.SelectorParam{})
		}
		return e.client.Clear(ctx, toSelectorParam(e.resolveSelector(*a.Sel)))

	case parser.VerbSwipe:
		if a.At != nil {
			return e.pointerStep(ctx, a)
		}
		var sel *probelink.SelectorParam
		if a.Sel != nil {
			sp := toSelectorParam(e.resolveSelector(*a.Sel))
			sel = &sp
		}
		return e.client.Swipe(ctx, string(a.Direction), sel, a.StartPercent, a.Percent)

	case parser.VerbScroll:
		var sel *probelink.SelectorParam
		if a.Sel != nil {
			sp := toSelectorParam(e.resolveSelector(*a.Sel))
			sel = &sp
		}
		if a.Until != nil {
			return e.scrollUntilVisible(ctx, a, sel)
		}
		return e.client.Scroll(ctx, string(a.Direction), sel)

	case parser.VerbGoBack:
		return e.client.DeviceAction(ctx, "go_back", "")

	case parser.VerbPressEnter:
		return e.client.DeviceAction(ctx, "press_enter", "")

	case parser.VerbPressKey:
		return e.client.DeviceAction(ctx, "press_key", a.Name)

	case parser.VerbClose:
		return e.client.DeviceAction(ctx, "close", a.Name)

	case parser.VerbDrag:
		if a.Sel == nil || a.To == nil {
			return nil
		}
		type dragParams struct {
			From probelink.SelectorParam `json:"from"`
			To   probelink.SelectorParam `json:"to"`
		}
		_, err := e.client.Call(ctx, probelink.MethodDrag, dragParams{
			From: toSelectorParam(e.resolveSelector(*a.Sel)),
			To:   toSelectorParam(e.resolveSelector(*a.To)),
		})
		return err

	case parser.VerbRotate:
		// FP-179: the step goes through the device layer. FP-248: without a device (cloud mode) there is nothing to turn,
		// and the agent refuses rotate rather than answer ok, so the step fails here with the same reason on any agent version.
		if e.deviceCtx != nil {
			return e.deviceCtx.Rotate(ctx, a.Name)
		}
		return fmt.Errorf("rotate: not supported without a local device (cloud mode): the screen is turned from the host with adb or the Simulator app")

	case parser.VerbPressHome:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping press home (cloud mode)")
			return nil
		}
		return e.deviceCtx.PressHome(ctx)

	case parser.VerbForegroundApp:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping bring the app to the foreground (cloud mode)")
			return nil
		}
		return e.deviceCtx.BringToForeground(ctx)
	case parser.VerbPressDeviceKey:
		// Like rotate and shake (FP-248): without a device there is no button to press, and the step fails rather than pass.
		if e.deviceCtx == nil {
			return fmt.Errorf("press %s: not supported without a local device (cloud mode): the button is pressed from the host with adb or the Simulator app", a.Name)
		}
		return e.deviceCtx.PressDeviceKey(ctx, a.Name)

	case parser.VerbBackgroundApp:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping background the app (cloud mode)")
			return nil
		}
		return e.deviceCtx.BackgroundApp(ctx, time.Duration(a.DurationMs)*time.Millisecond)

	case parser.VerbToggle:
		// Campaign finding: the agent's `toggle` DeviceAction has always
		// been a no-op (`case 'toggle': break;` in executor.dart) — every
		// `toggle` step "passed" without touching the device. A Switch
		// toggles on tap, so dispatch the parsed selector as a real tap.
		// Name is the legacy pre-selector field, kept as a text-selector
		// fallback for any step built programmatically the old way.
		if a.Sel != nil {
			return e.client.Tap(ctx, forAction(toSelectorParam(e.resolveSelector(*a.Sel))))
		}
		if a.Name != "" {
			return e.client.Tap(ctx, forAction(probelink.SelectorParam{Kind: "text", Text: e.resolve(a.Name), Loose: LooseMatching()}))
		}
		return fmt.Errorf("toggle: missing selector at line %d", a.Line)

	case parser.VerbShake:
		// FP-248: the agent cannot shake the device from inside the app (it used to answer ok and do nothing), so the host does.
		if e.deviceCtx != nil {
			return e.deviceCtx.Shake(ctx)
		}
		return fmt.Errorf("shake: not supported without a local device (cloud mode): a shake is sent from the host (emulator sensor, Simulator app)")

	case parser.VerbTakeShot:
		name, err := e.shotName("take screenshot", a.Name, true)
		if err != nil {
			return err
		}
		// FP-278: the device's whole screen on a local simulator or emulator; "of <selector>" crops in the surface's own coordinates, so it takes the surface.
		frame, err := captureFrame(ctx, e.client, e.deviceCtx, name, shotWant{use: useEvidence, surfaceOnly: a.Sel != nil})
		if err != nil {
			return err
		}
		path := frame.Path
		e.AddFrame(frame)
		printFrameNote(frame)
		// FP-263: "of <selector>" also saves the picture cropped to that widget (name_cropped.png), the way `compare screenshot ... of` does.
		if a.Sel != nil && path != "" {
			croppedPath, err := e.cropShotToSelector(ctx, "take screenshot", frame, a.Sel)
			if err != nil {
				return err
			}
			e.artifacts = append(e.artifacts, croppedPath)
		}
		return nil

	case parser.VerbCompareShot:
		name, err := e.shotName("compare screenshot", a.Name, false)
		if err != nil {
			return err
		}
		opts := visual.Options{MatchPercent: a.MatchPercent}
		if a.BaselinePath != "" {
			// The path names a file the first run may write, so it is a sink like the screenshot name: a value read from a page cannot choose it.
			if opts.BaselinePath, err = e.forSink("compare screenshot", a.BaselinePath); err != nil {
				return err
			}
		}
		// FP-278: a baseline is compared with a capture of the kind it was recorded from (see compareShotWant); a first run records one of the kind the setting asks for.
		want, err := e.compareShotWant(a, opts)
		if err != nil {
			return err
		}
		frame, err := captureFrame(ctx, e.client, e.deviceCtx, name, want)
		if err != nil {
			return fmt.Errorf("compare screenshot: take screenshot failed: %w", err)
		}
		if want.pinned && frame.Source != want.source {
			return fmt.Errorf("the baseline was recorded from the %s but this run could only capture the %s (%s); "+
				"run where the %s can be captured, or delete the baseline to record it again", sourceName(want.source), sourceName(frame.Source), frame.Note, sourceName(want.source))
		}
		path := frame.Path
		e.AddFrame(frame)
		printFrameNote(frame)
		opts.Source = frame.Source
		// "of <selector>" scopes the comparison to a single widget: crop
		// the freshly-taken screenshot to its on-screen bounds before
		// handing it to Compare, so both the first-run baseline and every
		// later actual image are the widget's region, not the full screen.
		comparePath := path
		if a.Sel != nil && path != "" {
			croppedPath, err := e.cropShotToSelector(ctx, fmt.Sprintf("compare screenshot %q", a.Name), frame, a.Sel)
			if err != nil {
				return err
			}
			comparePath = croppedPath
			e.artifacts = append(e.artifacts, croppedPath)
		}
		if e.visual == nil && (a.MatchPercent > 0 || a.BaselinePath != "") {
			// Without a comparator the step compares nothing; a script that asked for a threshold or a baseline file must not pass by doing nothing.
			return fmt.Errorf("compare screenshot %q: visual comparison is not set up in this run, so `against` and `within` cannot be checked", a.Name)
		}
		if e.visual != nil && comparePath != "" {
			result, cmpErr := e.visual.CompareWith(a.Name, comparePath, opts)
			if cmpErr != nil {
				return fmt.Errorf("compare screenshot %q: %w", a.Name, cmpErr)
			}
			// The diff image goes to the artifacts of the test whether the comparison passed or failed, so the reports can show it:
			// before, a failed comparison named it only in the error text. DiffPath is empty when no file was written.
			if result.DiffPath != "" {
				e.artifacts = append(e.artifacts, result.DiffPath)
			}
			if result.Created {
				// Nothing was compared: there was no baseline, so this screenshot became it. Say so where it cannot be missed (the
				// step passes); visual.require_baseline makes it a failure instead (FP-280).
				e.warnf("compare screenshot %q: there was no baseline image, so this screenshot was saved as %s and NOTHING WAS COMPARED; "+
					"set visual.require_baseline: true in probe.yaml (or pass --visual-require-baseline) to fail on a missing baseline", a.Name, result.BaselinePath)
			}
			if !result.Passed {
				if a.MatchPercent > 0 {
					return fmt.Errorf("visual regression: %q matches %.2f%% of the pixels, needs at least %g%% (within %g percent), diff: %s%s",
						a.Name, 100-result.DiffPercent, a.MatchPercent, a.MatchPercent, shownDiff(result.DiffPath), sizeNote(result))
				}
				return fmt.Errorf("visual regression: %q differs by %.2f%% (threshold %.2f%%), diff: %s%s",
					a.Name, result.DiffPercent, result.Threshold, shownDiff(result.DiffPath), sizeNote(result))
			}
		}
		return nil

	case parser.VerbDumpTree:
		tree, err := e.client.DumpWidgetTree(ctx)
		if err == nil {
			// The tree is agent text: a text field's value on screen can be a secret, so the dump is masked.
			fmt.Printf("[widget_tree]\n%s\n[/widget_tree]\n", sysdialog.ScrubKnown(tree))
		}
		return err

	case parser.VerbSaveLogs:
		return e.client.SaveLogs(ctx)

	case parser.VerbPause:
		time.Sleep(1 * time.Second)
		return nil

	case parser.VerbLog:
		fmt.Printf("  [log] %s\n", a.Name)
		return nil

	case parser.VerbRestart:
		return e.restartApp(ctx, nil)

	case parser.VerbClearAppData:
		if handled, err := e.otherAppStep(ctx, a); handled {
			return err
		}
		return e.clearAppData(ctx, false)

	case parser.VerbClearKeychain:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping clear keychain (cloud mode)")
			return nil
		}
		return e.deviceCtx.ClearKeychain(ctx)

	case parser.VerbAllowPermission:
		if e.deviceCtx == nil {
			// Cloud mode: permissions auto-granted via Appium capabilities
			return nil
		}
		if err := e.deviceCtx.AllowPermission(ctx, a.Name); err != nil {
			return err
		}
		return e.relaunchAfterIOSPermissionChange(ctx)

	case parser.VerbDenyPermission:
		if e.deviceCtx == nil {
			return nil
		}
		if err := e.deviceCtx.DenyPermission(ctx, a.Name); err != nil {
			return err
		}
		return e.relaunchAfterIOSPermissionChange(ctx)

	case parser.VerbGrantAllPerms:
		if e.deviceCtx == nil {
			return nil
		}
		if err := e.deviceCtx.GrantAllPermissions(ctx); err != nil {
			return err
		}
		return e.relaunchAfterIOSPermissionChange(ctx)

	case parser.VerbRevokeAllPerms:
		if e.deviceCtx == nil {
			return nil
		}
		if err := e.deviceCtx.RevokeAllPermissions(ctx); err != nil {
			return err
		}
		return e.relaunchAfterIOSPermissionChange(ctx)

	case parser.VerbUnsetPermission:
		if e.deviceCtx == nil {
			return nil
		}
		if err := e.deviceCtx.UnsetPermission(ctx, a.Name); err != nil {
			return err
		}
		return e.relaunchAfterIOSPermissionChange(ctx)

	case parser.VerbUnsetAllPerms:
		if e.deviceCtx == nil {
			return nil
		}
		if err := e.deviceCtx.UnsetAllPermissions(ctx); err != nil {
			return err
		}
		return e.relaunchAfterIOSPermissionChange(ctx)

	case parser.VerbKill:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping kill (cloud mode)")
			return nil
		}
		if handled, err := e.otherAppStep(ctx, a); handled {
			return err
		}
		e.client.Close()
		return e.deviceCtx.KillApp(ctx)

	case parser.VerbCopyClipboard:
		// the clipboard carries the taint of what was copied: a later paste hands it on (see VerbPasteClipboard)
		text, by := e.resolveT(a.Text)
		err := e.client.CopyToClipboard(ctx, text)
		e.clipboard().afterCopy(len(by) > 0, err) // after the copy: a copy that failed must not clear what the clipboard still holds
		return err

	case parser.VerbPasteClipboard:
		text, err := e.client.PasteFromClipboard(ctx)
		if err != nil {
			return err
		}
		e.setVar("clipboard", text, e.clipboard().get())
		return nil

	case parser.VerbSetLanguage:
		language, err := e.forSink("set language", a.Name)
		if err != nil {
			return err
		}
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping set language (cloud mode)")
			return nil
		}
		if err := e.deviceCtx.SetLanguage(ctx, language); err != nil {
			return err
		}
		return e.relaunchApp(ctx, "language change")

	case parser.VerbSetAppearance:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping set appearance (cloud mode)")
			return nil
		}
		return e.deviceCtx.SetAppearance(ctx, a.Name)

	case parser.VerbSetFontScale:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping set font scale (cloud mode)")
			return nil
		}
		return e.deviceCtx.SetFontScale(ctx, a.Name)

	case parser.VerbSetAirplaneMode:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping set airplane mode (cloud mode)")
			return nil
		}
		return e.deviceCtx.SetAirplaneMode(ctx, a.Name == "on")

	case parser.VerbToggleAppearance:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping toggle appearance (cloud mode)")
			return nil
		}
		return e.deviceCtx.ToggleAppearance(ctx)

	case parser.VerbToggleAirplaneMode:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping toggle airplane mode (cloud mode)")
			return nil
		}
		return e.deviceCtx.ToggleAirplaneMode(ctx)

	case parser.VerbStartRecording:
		return e.startRecording(ctx, a.Name)

	case parser.VerbStopRecording:
		return e.stopRecording(ctx)

	case parser.VerbSetLocation:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping set location (cloud mode)")
			return nil
		}
		parts := strings.SplitN(a.Name, ",", 2)
		if len(parts) != 2 {
			return fmt.Errorf("set location: expected lat,lng but got %q", a.Name)
		}
		return e.deviceCtx.SetLocation(ctx, strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))

	case parser.VerbVerifyBrowser:
		return e.client.VerifyBrowser(ctx)

	case parser.VerbOpenLink:
		link, err := e.forSink("open link", a.Name)
		if err != nil {
			return err
		}
		if a.DeepLink {
			if e.deviceCtx == nil {
				fmt.Println("    \033[33m⚠\033[0m  Skipping open link into the app (cloud mode)")
				return nil
			}
			return e.deviceCtx.OpenDeepLink(ctx, link)
		}
		return e.client.OpenLink(ctx, link)

	case parser.VerbStore:
		// the stored text keeps the taint of what went into it: a copy of a page value is a page value
		text, by := e.resolveT(a.Text)
		e.setVar(a.Name, text, len(by) > 0)
		return nil

	case parser.VerbReadWithAI:
		return e.runReadWithAI(ctx, a)

	case parser.VerbAddMedia:
		media, err := e.forSink("add media", a.Name)
		if err != nil {
			return err
		}
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping add media (cloud mode)")
			return nil
		}
		return e.deviceCtx.AddMedia(ctx, media)

	case parser.VerbStoreText:
		return e.runStoreText(ctx, a)

	case parser.VerbCopyText:
		// FP-250: the text a widget of the app shows goes on the clipboard and into <clipboard>, the way Maestro's copyTextFrom fills maestro.copiedText.
		text, err := e.readTextToCopy(ctx, a)
		if err != nil {
			return err
		}
		err = e.client.CopyToClipboard(ctx, text)
		e.clipboard().afterCopy(false, err) // after the copy: a copy that failed must not clear what the clipboard still holds
		if err != nil {
			return err
		}
		e.setVar("clipboard", text, false)
		fmt.Printf("    copied %d characters to the clipboard\n", utf8.RuneCountInString(text))
		return nil

	case parser.VerbErase:
		return e.runErase(ctx, a)

	case parser.VerbStoreWebView:
		return e.runStoreWebView(ctx, a)

	case parser.VerbTapWebView:
		return e.runWebViewTap(ctx, a)

	case parser.VerbTypeWebView:
		return e.runWebViewType(ctx, a)

	case parser.VerbTapNative:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping tap native (cloud mode)")
			return nil
		}
		return e.deviceCtx.TapNative(ctx, e.resolve(a.Name))

	case parser.VerbTypeNative:
		nativeQuery, err := e.forSink("type native", a.Name)
		if err != nil {
			return err
		}
		nativeText, err := e.forSink("type native", a.Text)
		if err != nil {
			return err
		}
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping type native (cloud mode)")
			return nil
		}
		return e.deviceCtx.TypeNative(ctx, nativeQuery, nativeText)

	case parser.VerbEnrollBiometric:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping enroll biometric (cloud mode)")
			return nil
		}
		return e.deviceCtx.EnrollBiometric(ctx)

	case parser.VerbBiometricMatch:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping biometric match (cloud mode)")
			return nil
		}
		if err := e.deviceCtx.BiometricMatch(ctx); err != nil {
			return err
		}
		_, err := e.client.Call(ctx, probelink.MethodBiometricSignal, map[string]any{"result": true})
		return err

	case parser.VerbBiometricNoMatch:
		if e.deviceCtx == nil {
			fmt.Println("    \033[33m⚠\033[0m  Skipping biometric no-match (cloud mode)")
			return nil
		}
		if err := e.deviceCtx.BiometricNoMatch(ctx); err != nil {
			return err
		}
		_, err := e.client.Call(ctx, probelink.MethodBiometricSignal, map[string]any{"result": false})
		return err

	case parser.VerbDeliverSignal:
		value := a.Text
		if value == "" {
			value = "true"
		}
		_, err := e.client.Call(ctx, probelink.MethodSignal, map[string]any{
			"name":  a.Name,
			"value": value,
		})
		return err
	}

	return fmt.Errorf("unknown action verb %q at line %d", a.Verb, a.Line)
}

// relaunchAfterIOSPermissionChange restores the session after any of the
// permission verbs runs on an iOS simulator. Campaign finding (full-feature
// run, 2026-08-15): `simctl privacy grant/revoke/reset` silently TERMINATES
// the target app — confirmed live via launchctl after a grant — but the
// CLI's WebSocket can linger half-open with no error, so the *next* RPC
// hangs until its step timeout instead of failing fast enough to trigger
// auto-reconnect. Relaunch and reconnect eagerly instead, mirroring what
// `restart the app` already does. No-op on Android and physical iOS (their
// permission paths don't kill the app).
func (e *Executor) relaunchAfterIOSPermissionChange(ctx context.Context) error {
	dc := e.deviceCtx
	if dc == nil || dc.Platform != device.PlatformIOS || dc.IsPhysical {
		return nil
	}
	return e.relaunchApp(ctx, "permission change")
}

// relaunchApp force-stops and relaunches the app, then reconnects the agent client.
func (e *Executor) relaunchApp(ctx context.Context, why string) error {
	dc := e.deviceCtx
	if dc == nil {
		return nil
	}
	e.client.Close()
	e.noteRestart()
	if err := dc.RestartApp(ctx); err != nil {
		return fmt.Errorf("relaunch after %s: %w", why, err)
	}
	newClient, err := dc.Reconnect(ctx)
	if err != nil {
		return fmt.Errorf("reconnect after %s: %w", why, err)
	}
	e.client = newClient
	e.reapplyMocks(ctx)
	e.reapplyPerf(ctx)
	e.clientGen.Add(1)
	if e.onReconnect != nil {
		e.onReconnect(newClient)
	}
	return nil
}

// runAssertNative handles `see native "..."` / `don't see native "..."`:
// a native (non-Flutter) UI element matched by uiautomator's text or
// resource-id, dispatched through DeviceContext instead of the Dart agent.
func (e *Executor) runAssertNative(ctx context.Context, a parser.AssertStep) error {
	if e.deviceCtx == nil {
		fmt.Println("    \033[33m⚠\033[0m  Skipping see native (cloud mode)")
		return nil
	}
	found, err := e.deviceCtx.SeeNative(ctx, e.resolve(a.Sel.Text))
	if err != nil {
		return err
	}
	if a.Negated {
		if found {
			return fmt.Errorf("expected NOT to see native element matching %q, but it was found", a.Sel.Text)
		}
		return nil
	}
	if !found {
		return fmt.Errorf("expected to see native element matching %q, but it was not found", a.Sel.Text)
	}
	return nil
}

// ---- Assert execution ----

// runAssertAny handles `see any of "A", "B"` (passes when any alternative is on screen) and
// `don't see any of "A", "B"` (passes when none is).
func (e *Executor) runAssertAny(ctx context.Context, a parser.AssertStep) error {
	var present []string
	for _, alt := range a.Any {
		text := e.resolve(alt)
		sel := probelink.SelectorParam{Kind: "text", Text: text, Loose: LooseMatching()}
		if strings.HasPrefix(text, "#") {
			sel = probelink.SelectorParam{Kind: "id", Text: text}
		}
		probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := e.client.See(probeCtx, probelink.SeeParams{Selector: sel})
		cancel()
		if err == nil {
			present = append(present, text)
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isConnectionError(err) {
			return err
		}
	}
	if a.Negated {
		if len(present) > 0 {
			return fmt.Errorf("expected NOT to see any of %q but found %q", a.Any, present)
		}
		return nil
	}
	if len(present) == 0 {
		return fmt.Errorf("expected to see any of %q, but none of them is on screen", a.Any)
	}
	return nil
}

func (e *Executor) runAssert(ctx context.Context, a parser.AssertStep) error {
	if a.WebView != nil {
		return e.runWebViewSee(ctx, a)
	}
	if len(a.Any) > 0 {
		return e.runAssertAny(ctx, a)
	}
	if a.Native {
		return e.runAssertNative(ctx, a)
	}
	if a.WithAI {
		return e.runAssertWithAI(ctx, a)
	}

	if a.Appearance != "" {
		// The platform brightness is a fact about the device, so there is no selector; the agent reads it.
		return e.client.See(ctx, probelink.SeeParams{Negated: a.Negated, Check: "appearance", CheckVal: a.Appearance})
	}

	checkStr := ""
	switch a.Check {
	case parser.StateEnabled:
		checkStr = "enabled"
	case parser.StateDisabled:
		checkStr = "disabled"
	case parser.StateChecked:
		checkStr = "checked"
	case parser.StateContains:
		checkStr = "contains"
	case parser.StateFocused:
		checkStr = "focused"
	case parser.StateFilled:
		checkStr = "filled"
	case parser.StateEmpty:
		checkStr = "empty"
	case parser.StateSelected:
		checkStr = "selected"
	}
	// Resolve variables in selector text (for data-driven tests)
	sel := e.resolveSelector(a.Sel)
	params := probelink.SeeParams{
		Selector: toSelectorParam(sel),
		Negated:  a.Negated,
		Count:    a.Count,
		Check:    checkStr,
		CheckVal: e.resolve(a.CheckVal),
		Pattern:  a.Pattern,
	}
	return e.client.See(ctx, params)
}

// runAssertWithAI handles `see "<assertion>" with ai`: captures a
// screenshot, redacts any widgets configured in ai.redact, and asks the
// configured VisionProvider whether the natural-language assertion holds.
// The (possibly redacted) screenshot is always kept as a report artifact —
// never the pre-redaction original once redaction rules are configured.
func (e *Executor) runAssertWithAI(ctx context.Context, a parser.AssertStep) error {
	if e.aiProvider == nil {
		if e.aiConfigErr != nil {
			return fmt.Errorf("with ai: %w", e.aiConfigErr)
		}
		return fmt.Errorf(`"with ai" used but ai.provider/ai.api_key is not configured in probe.yaml`)
	}
	// Masked before the provider sees it, the same as the text-only path: a resolved env value must not leave the machine.
	assertion := sysdialog.ScrubKnown(e.resolve(a.Sel.Text))

	if !e.aiCfg.VisionEnabled() {
		return e.runAssertWithAIText(ctx, assertion)
	}

	path, imgBytes, err := e.captureRedactedScreenshot(ctx, "with_ai")
	if err != nil {
		return fmt.Errorf("with ai: %w", err)
	}
	e.artifacts = append(e.artifacts, path)

	verdict, err := e.aiProvider.AssertScreen(ctx, imgBytes, assertion)
	if err != nil {
		return fmt.Errorf("with ai: %w", err)
	}
	if !verdict.True {
		return fmt.Errorf("AI assertion failed: %q — %s", assertion, verdict.Reasoning)
	}
	return nil
}

// runAssertNoDefects handles `assert no visual defects with ai` — a fixed
// smoke check (see ai.NoDefectsAssertion), as opposed to runAssertWithAI's
// free-text assertion.
func (e *Executor) runAssertNoDefects(ctx context.Context, a parser.AssertNoDefectsStep) error {
	if e.aiProvider == nil {
		if e.aiConfigErr != nil {
			return fmt.Errorf("assert no visual defects: %w", e.aiConfigErr)
		}
		return fmt.Errorf(`"assert no visual defects with ai" used but ai.provider/ai.api_key is not configured in probe.yaml`)
	}
	if !e.aiCfg.VisionEnabled() {
		return errNeedsVision("assert no visual defects with ai")
	}

	path, imgBytes, err := e.captureRedactedScreenshot(ctx, "no_defects")
	if err != nil {
		return fmt.Errorf("assert no visual defects: %w", err)
	}
	e.artifacts = append(e.artifacts, path)

	verdict, err := e.aiProvider.AssertScreen(ctx, imgBytes, ai.NoDefectsAssertion)
	if err != nil {
		return fmt.Errorf("assert no visual defects: %w", err)
	}
	if !verdict.True {
		return fmt.Errorf("AI found visual defects: %s", verdict.Reasoning)
	}
	return nil
}

// runReadWithAI handles `read "<query>" with ai into <var>`: captures a
// screenshot (redacted per ai.redact, same as the other AI commands) and
// asks the configured VisionProvider to extract the requested text into a
// ProbeScript variable.
func (e *Executor) runReadWithAI(ctx context.Context, a parser.ActionStep) error {
	if e.aiProvider == nil {
		if e.aiConfigErr != nil {
			return fmt.Errorf("read ... with ai: %w", e.aiConfigErr)
		}
		return fmt.Errorf(`"read ... with ai" used but ai.provider/ai.api_key is not configured in probe.yaml`)
	}
	if !e.aiCfg.VisionEnabled() {
		return errNeedsVision("read ... with ai")
	}
	// Masked before the provider sees it, the same as the text-only path: a resolved env value must not leave the machine.
	query := sysdialog.ScrubKnown(e.resolve(a.Text))

	path, imgBytes, err := e.captureRedactedScreenshot(ctx, "read_with_ai")
	if err != nil {
		return fmt.Errorf("read ... with ai: %w", err)
	}
	e.artifacts = append(e.artifacts, path)

	text, err := e.aiProvider.ExtractText(ctx, imgBytes, query)
	if err != nil {
		return fmt.Errorf("read ... with ai: %w", err)
	}
	e.setVar(a.Name, text, false)
	return nil
}

// readPictureIn reads the file the agent reported, through a handle on its folder: the name can only be a name in that folder.
func readPictureIn(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(filepath.Base(path))
}

// captureRedactedScreenshot takes a screenshot and applies any configured
// ai.redact rules to it before any AI provider ever sees the bytes. Shared
// by runAssertWithAI, runAssertNoDefects, and runReadWithAI. Does not touch
// e.artifacts — callers append the returned path themselves once the
// step's outcome is known.
func (e *Executor) captureRedactedScreenshot(ctx context.Context, name string) (string, []byte, error) {
	if len(e.aiCfg.Redact) == 0 {
		path, err := e.client.Screenshot(ctx, name)
		if err != nil {
			return "", nil, fmt.Errorf("capture screenshot: %w", err)
		}
		imgBytes, err := readPictureIn(path)
		if err != nil {
			return "", nil, fmt.Errorf("read screenshot: %w", err)
		}
		return path, imgBytes, nil
	}

	// FP-314: with redact rules the capture is the unredacted picture, so it is taken into a private folder (mode 0700, a 0600 file) outside the
	// report folder and removed on every way out of this function, success or failure. The file this step keeps is the redacted one. (The failure screenshot of a failed
	// test is another capture, taken by the runner for the report: it is not redacted and is not sent to a provider.)
	dir, err := os.MkdirTemp("", "probe-redact-*")
	if err != nil {
		return "", nil, fmt.Errorf("capture screenshot: no private folder for the unredacted picture: %w", err)
	}
	defer os.RemoveAll(dir)
	info, err := probelink.ScreenshotPrivate(ctx, e.client, name, dir)
	if err != nil {
		return "", nil, fmt.Errorf("capture screenshot: %w", err)
	}
	// The picture is read through a handle on the private folder, by its name in it, so what the agent reported as the path cannot lead outside it.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", nil, fmt.Errorf("read screenshot: %w", err)
	}
	defer root.Close()
	imgBytes, err := root.ReadFile(filepath.Base(info.Path))
	if err != nil {
		return "", nil, fmt.Errorf("read screenshot: %w", err)
	}

	// FP-307: the agent's bounds are logical pixels and the picture is physical ones, so each box is scaled onto the picture first. When the scale is
	// not known nothing is redacted reliably, so nothing is sent: the step fails, and no AI provider sees the picture.
	size, err := imageSizeOf(imgBytes)
	if err != nil {
		return "", nil, fmt.Errorf("redact screenshot: %w", err)
	}
	var rects []image.Rectangle
	for _, rule := range e.aiCfg.Redact {
		boxes, err := e.redactBoxes(ctx, rule.Selector)
		if err != nil {
			return "", nil, err
		}
		for _, bounds := range boxes {
			rect, err := visual.PixelRect(logicalBox(bounds, Frame{ViewWidth: info.ViewWidth, ViewHeight: info.ViewHeight}), size)
			switch {
			case errors.Is(err, visual.ErrEmptyBox):
				// A widget the agent measured with no size has nothing on screen to hide, and the picture is still sent; but a match that exists is
				// never skipped without a word (the box of a match is read whole, see BoundsBox, so this is a measured zero, not a missing field).
				fmt.Printf("    \033[33m⚠\033[0m  ai.redact selector %q matched a widget with no size on the screen (%v): there is nothing of it to hide\n", rule.Selector, err)
				continue
			case errors.Is(err, visual.ErrNoScale):
				return "", nil, fmt.Errorf("redact screenshot: %s: the screenshot was not sent to the AI provider", noScaleMessage)
			case err != nil:
				return "", nil, fmt.Errorf("redact screenshot %q: %w: the screenshot was not sent to the AI provider", rule.Selector, err)
			}
			rects = append(rects, rect)
		}
	}
	imgBytes, err = redact.Redact(imgBytes, rects)
	if err != nil {
		return "", nil, fmt.Errorf("redact screenshot: %w", err)
	}
	// The redacted image goes to a new file the run creates.
	out, err := writeRedactedScreenshot(name, imgBytes)
	if err != nil {
		return "", nil, fmt.Errorf("write redacted screenshot: %w", err)
	}
	return out, imgBytes, nil
}

// redactMoreThanOne is what a redaction says when a selector matches several widgets and the agent reports only the first.
const redactMoreThanOne = "this probe_agent reports the box of the first match only, so a selector that matches several widgets cannot be redacted; update probe_agent to 0.35.0 or later to redact several matches"

// redactNotSent ends every refusal of a redaction: the step failed and no provider saw the picture.
const redactNotSent = "the screenshot was not sent to the AI provider"

var foundCountRE = regexp.MustCompile(`but found (\d+)`)

// redactBoxes is the box of every widget the redact selector matches when the agent is asked, in logical pixels. A picture is sent only when the
// host has established that every one of those matches is covered (FP-314):
//   - probe_agent 0.35.0 and later answers probe.selector_bounds with the count and the box of every match: all of them are covered, and when it
//     reports more matches than boxes (a match it could not measure, or more than its cap) the step fails.
//   - An older agent answers with the first match only, so the host asks `see` for exactly one (the agent's own count check, which every released
//     agent has): one match is covered; more than one fails, with the remedy; an answer the host cannot read fails.
//   - "Widget not found" alone is not believed. An agent before 0.35.0 gives that answer for a first match with no box of its own (a sliver),
//     a widget that is on the screen. So the host confirms it with the same count check: only a count of zero is "nothing to hide", and the rule
//     is skipped with a line that says so, because a typo looks the same. Any other count, or an answer it cannot read, fails.
func (e *Executor) redactBoxes(ctx context.Context, selector string) ([]probelink.BoundsResult, error) {
	sel := toSelectorParam(redactSelector(selector))
	res, err := e.client.SelectorBounds(ctx, sel)
	if err != nil {
		var rpcErr *probelink.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != probelink.CodeWidgetNotFound {
			return nil, fmt.Errorf("resolve redact selector %q: %w: %s", selector, err, redactNotSent)
		}
		n, countErr := e.redactMatchCount(ctx, sel)
		switch {
		case countErr != nil:
			return nil, fmt.Errorf("redact screenshot: the agent found no box for the selector %q and the host could not confirm that it matches nothing (%v): %s", selector, countErr, redactNotSent)
		case n > 0:
			return nil, fmt.Errorf("redact screenshot: the selector %q matches %d widget(s) and the agent reported no box for it (a widget with no box of its own, such as a sliver; probe_agent 0.35.0 and later measures it): %s", selector, n, redactNotSent)
		}
		fmt.Printf("    \033[33m⚠\033[0m  ai.redact selector %q matches nothing on this screen: there is nothing to hide (check the selector if the widget should be here)\n", selector)
		return nil, nil
	}
	if res.Count > 0 || len(res.Matches) > 0 { // probe_agent 0.35.0 and later: every match
		if res.Count != len(res.Matches) {
			return nil, fmt.Errorf("redact screenshot: the selector %q matches %d widgets and the agent reported %d boxes: %s", selector, res.Count, len(res.Matches), redactNotSent)
		}
		boxes := make([]probelink.BoundsResult, 0, len(res.Matches))
		for _, m := range res.Matches {
			boxes = append(boxes, probelink.BoundsResult{X: m.X, Y: m.Y, Width: m.Width, Height: m.Height})
		}
		return boxes, nil
	}
	// An older agent: is it exactly one?
	n, countErr := e.redactMatchCount(ctx, sel)
	switch {
	case countErr != nil:
		return nil, fmt.Errorf("redact screenshot: could not tell how many widgets the selector %q matches (%v): %s", selector, countErr, redactNotSent)
	case n > 1:
		return nil, fmt.Errorf("redact screenshot: the selector %q matches %d widgets: %s: %s", selector, n, redactMoreThanOne, redactNotSent)
	case n == 0:
		return nil, fmt.Errorf("redact screenshot: the agent gave a box for the selector %q and then counted no match: %s", selector, redactNotSent)
	}
	return []probelink.BoundsResult{{X: res.X, Y: res.Y, Width: res.Width, Height: res.Height}}, nil
}

// redactMatchCount is how many widgets the selector matches by the agent's own count check, `see` with a count of one: no error is exactly one, and
// its failure names the number it found. Any other answer is an error: the count is not known.
func (e *Executor) redactMatchCount(ctx context.Context, sel probelink.SelectorParam) (int, error) {
	seeErr := e.client.See(ctx, probelink.SeeParams{Selector: sel, Count: 1})
	if seeErr == nil {
		return 1, nil
	}
	m := foundCountRE.FindStringSubmatch(seeErr.Error())
	if m == nil {
		return 0, seeErr
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n == 1 {
		return 0, fmt.Errorf("an answer that cannot be read: %v", seeErr)
	}
	return n, nil
}

// redactedScreenshotDir is where redacted screenshots are written.
var redactedScreenshotDir = filepath.Join("reports", "screenshots")

// writeRedactedScreenshot writes img to a new file (created exclusively, mode 0600) in redactedScreenshotDir and returns its path.
func writeRedactedScreenshot(name string, img []byte) (string, error) {
	if err := os.MkdirAll(redactedScreenshotDir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(redactedScreenshotDir, sanitizeName(name)+"-redacted-*.png")
	if err != nil {
		return "", err
	}
	_, werr := f.Write(img)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(f.Name())
		return "", errors.Join(werr, cerr)
	}
	if abs, err := filepath.Abs(f.Name()); err == nil {
		return abs, nil
	}
	return f.Name(), nil
}

// redactSelector turns a raw ai.redact[].selector string from probe.yaml
// into a Selector, using the same "#id" convention as ProbeScript's own
// selector syntax (see parser.parseSelector's TOKEN_ID handling).
func redactSelector(raw string) parser.Selector {
	if strings.HasPrefix(raw, "#") {
		return parser.Selector{Kind: parser.SelectorID, Text: raw}
	}
	return parser.Selector{Kind: parser.SelectorText, Text: raw}
}

// ---- Wait execution ----

// waitAny polls until any of the alternatives is on screen, or the step timeout
// passes. Each probe is a short `see`, so a flow that shows one of several
// screens (a consent dialog, the login screen, or the home screen) proceeds
// as soon as one appears.
func (e *Executor) waitAny(ctx context.Context, alts []string) error {
	timeout := e.timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.Now().Add(timeout)
	resolved := make([]string, len(alts))
	for i, a := range alts {
		resolved[i] = e.resolve(a)
	}
	for {
		for _, a := range resolved {
			sel := probelink.SelectorParam{Kind: "text", Text: a, Loose: LooseMatching()}
			if strings.HasPrefix(a, "#") {
				sel = probelink.SelectorParam{Kind: "id", Text: a}
			}
			probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			err := e.client.See(probeCtx, probelink.SeeParams{Selector: sel})
			cancel()
			if err == nil {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if isConnectionError(err) {
				return err
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("none of %q appeared within %s", resolved, timeout)
		}
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (e *Executor) runWait(ctx context.Context, w parser.WaitStep) error {
	if w.Kind == parser.WaitWebView {
		return e.runWebViewWait(ctx, w)
	}
	// Campaign finding: a plain `wait N seconds` used to round-trip through
	// the agent as an RPC — so `kill the app` followed by `wait 2 seconds`
	// hit the dead connection, triggered auto-reconnect against an
	// intentionally-killed app, and burned the whole step timeout (through
	// an adb forward, "nothing listening" surfaces as accept-then-EOF, not
	// ECONNREFUSED, so PT-18's relaunch heuristic never fired either).
	// Waiting for wall-clock time needs no device at all — sleep CLI-side.
	if w.Kind == parser.WaitDuration {
		// A wait at or above the test's limit can only end in the limit: the test would be cut before the wait is over, and it would be reported
		// as a timeout at the limit's place. It fails here, at once, with its own message. The limit is zero when it is off.
		if d := time.Duration(w.Duration * float64(time.Second)); e.testLimit > 0 && d >= e.testLimit {
			return fmt.Errorf("wait %s seconds is at or above test_timeout (%s): the test would be cut before the wait ends; wait until the screen shows what the test needs, or raise test_timeout",
				strconv.FormatFloat(w.Duration, 'f', -1, 64), formatLimit(e.testLimit))
		}
		select {
		case <-time.After(time.Duration(w.Duration * float64(time.Second))):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	if w.Kind == parser.WaitAny {
		return e.waitAny(ctx, w.Any)
	}

	kindStr := map[parser.WaitKind]string{
		parser.WaitAppears:     "appears",
		parser.WaitDisappears:  "disappears",
		parser.WaitPageLoad:    "page_load",
		parser.WaitNetworkIdle: "network_idle",
		parser.WaitSelector:    "selector",
		parser.WaitAnimations:  "animations",
		parser.WaitIdle:        "idle",
	}[w.Kind]

	return e.client.Wait(ctx, probelink.WaitParams{
		Kind:     kindStr,
		Target:   e.resolve(w.Target),
		Pattern:  w.Pattern,
		Loose:    LooseMatching(),
		Duration: w.Duration,
		Timeout:  agentWaitTimeout(e.timeout).Seconds(),
	})
}

// ---- Conditional execution ----

// conditionVisible reports whether text (or a #id) is on screen, checked with a short timeout.
func (e *Executor) conditionVisible(ctx context.Context, text string) (bool, error) {
	checkCtx, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()

	sel := probelink.SelectorParam{Kind: "text", Text: text, Loose: LooseMatching()}
	if strings.HasPrefix(text, "#") {
		sel = probelink.SelectorParam{Kind: "id", Text: text}
	}
	err := e.client.See(checkCtx, probelink.SeeParams{
		Selector: sel,
	})
	if err != nil && isConnectionError(err) {
		// Issue #237: "couldn't check" is not "not visible". With a dead
		// connection this used to fall through to the else branch, so a
		// transport drop mid-recipe made every `if X appears` block silently
		// take the wrong branch before anything ever surfaced the connection
		// error to runStep's reconnect machinery. Propagate it instead, so
		// the step is retried after a reconnect and the condition gets
		// evaluated against a live connection.
		return false, err
	}
	return err == nil, nil
}

func (e *Executor) runConditional(ctx context.Context, c parser.ConditionalStep) error {
	if c.Platform != "" {
		if e.deviceCtx == nil || e.deviceCtx.Platform == "" {
			return fmt.Errorf("if platform is %s: no connected device to ask", c.Platform)
		}
		if string(e.deviceCtx.Platform) == c.Platform {
			return e.RunBody(ctx, c.Then)
		}
		return e.RunBody(ctx, c.Else)
	}
	if c.Response != nil {
		ok, err := e.evalResponseCond(ctx, *c.Response)
		if err != nil {
			return err
		}
		if ok {
			return e.RunBody(ctx, c.Then)
		}
		return e.RunBody(ctx, c.Else)
	}
	if c.Value != nil {
		holds, err := e.valueCondHolds(c.Value, c.Line)
		if err != nil {
			return err
		}
		if holds {
			return e.RunBody(ctx, c.Then)
		}
		return e.RunBody(ctx, c.Else)
	}
	visible, err := e.conditionVisible(ctx, c.Condition)
	if err != nil {
		return err
	}
	if visible {
		// condition is visible — run then branch
		return e.RunBody(ctx, c.Then)
	}
	// condition not visible — run else branch
	if len(c.Else) > 0 {
		return e.RunBody(ctx, c.Else)
	}
	return nil
}

// ---- Loop execution ----

func (e *Executor) runLoop(ctx context.Context, l parser.LoopStep) error {
	if l.Condition != "" || l.Value != nil {
		return e.runConditionalLoop(ctx, l)
	}
	for i := 0; i < l.Count; i++ {
		if err := e.RunBody(ctx, l.Body); err != nil {
			return fmt.Errorf("loop iteration %d: %w", i+1, err)
		}
	}
	return nil
}

// runConditionalLoop runs `repeat while "X" appears` / `repeat until "X" appears`.
// The condition is checked before every iteration and the loop never runs more
// than Max iterations (DefaultLoopMax when the bound was not written), so a test
// cannot hang. `until` fails when the condition is still not visible after the
// last allowed iteration; `while` simply ends at the bound.
func (e *Executor) runConditionalLoop(ctx context.Context, l parser.LoopStep) error {
	max := l.Max
	if max < 1 {
		max = parser.DefaultLoopMax
	}
	// holds reads the condition afresh: the text on the screen, or the script's own text with placeholders expanded now.
	holds := func() (bool, error) {
		if l.Value != nil {
			return e.valueCondHolds(l.Value, l.Line)
		}
		return e.conditionVisible(ctx, l.Condition)
	}
	for i := 0; i < max; i++ {
		ok, err := holds()
		if err != nil {
			return err
		}
		if ok == l.Until {
			return nil // while: the condition no longer holds; until: it holds now
		}
		if err := e.RunBody(ctx, l.Body); err != nil {
			return fmt.Errorf("loop iteration %d: %w", i+1, err)
		}
	}
	if l.Until {
		ok, err := holds()
		if err != nil {
			return err
		}
		if !ok {
			if l.Value != nil {
				return fmt.Errorf("repeat until %s: does not hold after %d iterations", describeValueCond(l.Value), max)
			}
			return fmt.Errorf("repeat until %q: not visible after %d iterations", l.Condition, max)
		}
	}
	return nil
}

// ---- Retry execution ----

// runRetry runs a `retry N times` block: on failure, it re-runs the whole
// block from the top, up to Count total attempts, stopping at the first
// success. Only the last attempt's error is propagated — this is why
// `retry` exists as a distinct construct from `repeat`, which runs every
// iteration unconditionally regardless of failure.
func (e *Executor) runRetry(ctx context.Context, r parser.RetryStep) error {
	attempts := r.Count
	if attempts < 1 {
		attempts = 1 // "retry" with no count, or a malformed "retry 0 times", still tries once
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		lastErr = e.RunBody(ctx, r.Body)
		if lastErr == nil {
			return nil
		}
		if attempt < attempts {
			fmt.Printf("    \033[33m⚠\033[0m  retry attempt %d/%d failed: %v — retrying\n", attempt, attempts, lastErr)
		}
	}
	return fmt.Errorf("retry: all %d attempt(s) failed, last error: %w", attempts, lastErr)
}

// ---- Travel execution ----

// runTravel executes a `travel to ... over N seconds` block: parses the
// waypoints' lat/lng strings and hands them to DeviceContext.Travel, which
// does the actual interpolation and repeated SetLocation calls. Validation
// of the waypoint count happens here, before touching the device, so a
// malformed route (fewer than 2 waypoints) fails the same way regardless of
// whether a device is even connected (cloud mode).
func (e *Executor) runTravel(ctx context.Context, t parser.TravelStep) error {
	if len(t.Waypoints) < 2 {
		return fmt.Errorf("travel to: requires at least 2 waypoints, got %d", len(t.Waypoints))
	}
	if e.deviceCtx == nil {
		fmt.Println("    \033[33m⚠\033[0m  Skipping travel (cloud mode)")
		return nil
	}
	waypoints := make([]LatLng, len(t.Waypoints))
	for i, w := range t.Waypoints {
		lat, err := strconv.ParseFloat(strings.TrimSpace(w.Lat), 64)
		if err != nil {
			return fmt.Errorf("travel to: invalid latitude %q: %w", w.Lat, err)
		}
		lng, err := strconv.ParseFloat(strings.TrimSpace(w.Lng), 64)
		if err != nil {
			return fmt.Errorf("travel to: invalid longitude %q: %w", w.Lng, err)
		}
		waypoints[i] = LatLng{Lat: lat, Lng: lng}
	}
	duration := time.Duration(t.Duration * float64(time.Second))
	return e.deviceCtx.Travel(ctx, waypoints, duration)
}

// ---- Dart block execution ----

func (e *Executor) runDart(ctx context.Context, d parser.DartBlock) error {
	return e.client.RunDart(ctx, d.Code)
}

// ---- Mock block execution ----

func (e *Executor) runMock(ctx context.Context, m parser.MockBlock) error {
	mockPath, err := e.forSink("mock", m.Path)
	if err != nil {
		return err
	}
	mockBody, err := e.forSink("mock", m.Body)
	if err != nil {
		return err
	}
	mp := probelink.MockParam{
		Method:  m.Method,
		Path:    mockPath,
		Status:  m.Status,
		Body:    mockBody,
		DelayMs: m.DelayMs,
		Fail:    m.Fail,
	}
	if err := e.client.RegisterMock(ctx, mp); err != nil {
		return err
	}
	// Remember it: a restart of the app starts a new agent that knows nothing of it.
	e.http.mocks = append(e.http.mocks, mp)
	return nil
}

// ---- Recipe call execution ----

// lookupRecipe resolves a recipe call name against the loaded recipes: exactly,
// then with <arg> placeholders and filler words stripped from the call name,
// then with the same normalization applied to the definition names (a recipe
// whose own name contains a filler word, e.g. `recipe "add and verify" (x)`,
// would otherwise be unreachable by its written name). It also returns the
// stripped call name for error messages. Shared by execution and --dry-run.
func lookupRecipe(recipes map[string]parser.RecipeDef, name string) (parser.RecipeDef, string, bool) {
	if r, ok := recipes[name]; ok {
		return r, name, true
	}
	stripped := stripRecipeCallArgs(name)
	if r, ok := recipes[stripped]; ok {
		return r, stripped, true
	}
	for defName, def := range recipes {
		if stripRecipeCallArgs(defName) == stripped {
			return def, stripped, true
		}
	}
	return parser.RecipeDef{}, stripped, false
}

// resolveCall finds the recipe a call refers to and the arguments to bind. A call
// with bare numbers is tried as written first (numbers part of the name), then
// with the numbers as arguments.
func resolveCall(recipes map[string]parser.RecipeDef, rc parser.RecipeCall) (parser.RecipeDef, []string, string, bool) {
	rec, stripped, ok := lookupRecipe(recipes, rc.Name)
	if ok {
		return rec, rc.Args, stripped, true
	}
	if rc.NumName != "" {
		if rec, _, ok := lookupRecipe(recipes, rc.NumName); ok {
			return rec, rc.NumArgs, stripped, true
		}
	}
	return rec, rc.Args, stripped, false
}

func (e *Executor) runRecipeCall(ctx context.Context, rc parser.RecipeCall) error {
	recipe, args, stripped, ok := resolveCall(e.recipes, rc)
	if !ok {
		// PT-02(a): an unrecognized recipe call used to silently no-op ("may
		// be a filler line"), which masked genuine typos and broken recipe
		// references for as long as no test ever surfaced the resulting
		// missing behavior. Every other "no matching case" fallthrough in
		// this executor already errors loudly (see runAction's default
		// case) — this was the sole silent exception.
		if stripped != rc.Name {
			return fmt.Errorf("line %d: unknown recipe call %q (also tried %q with placeholders/fillers stripped) — no recipe with that name is defined; check recipes_folder and 'use' statements for a typo or a missing recipe file%s", rc.Line, rc.Name, stripped, e.useNote)
		}
		return fmt.Errorf("line %d: unknown recipe call %q — no recipe with that name is defined; check recipes_folder and 'use' statements for a typo or a missing recipe file%s", rc.Line, rc.Name, e.useNote)
	}
	// FP-260: the arguments are read in the caller's scope, before any of them is bound, and bound for the length of the call only: a parameter (or a
	// named argument) is put back the way it was when the recipe ends, so two recipes can use the same name, and a recipe never changes a variable of its
	// caller. A value a recipe stores under another name stays, so a recipe can still hand a result back.
	type binding struct {
		name, value string
		taint       bool
	}
	var binds []binding
	named := make(map[string]string, len(rc.Named))
	for _, n := range rc.Named {
		named[n.Name] = n.Value
	}
	for i, param := range recipe.Params {
		if _, byName := named[param]; byName || i >= len(args) {
			continue // a named argument wins over the positional one for the same parameter
		}
		v, tainted := e.bindText(args[i])
		binds = append(binds, binding{param, v, tainted})
	}
	var callEnv map[string]string
	for _, n := range rc.Named {
		v, tainted := e.bindText(n.Value)
		binds = append(binds, binding{n.Name, v, tainted})
		if callEnv == nil {
			callEnv = make(map[string]string, len(rc.Named))
		}
		callEnv[n.Name] = v
	}
	names := make([]string, len(binds))
	for i, b := range binds {
		names[i] = b.name
	}
	saved := e.saveVars(names)
	defer e.restoreVars(saved)
	for _, b := range binds {
		e.setVar(b.name, b.value, b.taint)
	}
	if callEnv != nil {
		// ${NAME} inside the recipe sees a named argument first, the way a Maestro runFlow env value does
		e.callEnv = append(e.callEnv, callEnv)
		defer func() { e.callEnv = e.callEnv[:len(e.callEnv)-1] }()
	}
	e.depth++
	err := e.RunBody(ctx, recipe.Body)
	e.depth--
	return err
}

// ---- Auto-Reconnect ----

// IsConnectionLost says whether err is the kind of failure a lost agent connection gives (a closed socket, a broken pipe, a reset), so a caller
// can tell a test that failed that way from one that failed on a step. It is the check the runner makes before it tries to reconnect.
func IsConnectionLost(err error) bool { return isConnectionError(err) }

// isConnectionError returns true if the error indicates a broken WebSocket connection.
func isConnectionError(err error) bool {
	if err == nil || isWebViewStepError(err) {
		// a WebView step's message holds text from the page and the script's selector; it never means the agent connection broke
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "probelink: write:") ||
		strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "EOF") ||
		strings.Contains(msg, fmt.Sprintf("rpc error %d", probelink.CodeConnectionClosed))
}

// tryReconnect attempts to re-establish the connection to the agent. The app
// is still running — we just lost the TCP connection (e.g., physical device
// via iproxy, USB-C cable mode-flip). It does NOT restart the app.
//
// The attempt parameter (1-indexed) drives the backoff:
//
//	delay = min(reconnectBackoff << (attempt-1), 8s) + jitter (±20%)
//
// Concurrent callers are serialized via reconnectMu. If a newer client was
// already established while this caller waited for the lock, it returns
// immediately without re-dialing — the caller's e.client reference is
// already up-to-date because the previous winner called e.onReconnect.
func (e *Executor) tryReconnect(ctx context.Context, attempt int) error {
	if e.deviceCtx == nil {
		return fmt.Errorf("reconnect: no device context (cloud mode)")
	}
	if e.client == nil {
		return fmt.Errorf("reconnect: there is no agent connection to re-establish")
	}

	// Capture the generation before locking. If somebody else reconnects while
	// we wait for the lock, we'll see a higher gen on the other side and skip.
	gen := e.clientGen.Load()
	e.reconnectMu.Lock()
	defer e.reconnectMu.Unlock()
	if e.clientGen.Load() > gen {
		return nil
	}

	base := e.reconnectBackoff
	if base == 0 {
		base = 1 * time.Second
	}
	delay := reconnectDelay(base, attempt)

	fmt.Printf("    \033[33m⟳\033[0m  Connection lost — attempt %d (waiting %s)...\n", attempt, delay.Round(100*time.Millisecond))
	e.client.Close()

	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return ctx.Err()
	}

	newClient, err := e.deviceCtx.Reconnect(ctx)
	if err != nil && isConnectionRefused(err) {
		// PT-18: a plain re-dial only helps if the app process is still
		// running and the connection merely dropped (e.g. a transient
		// network blip) — Reconnect never relaunches anything. If the
		// process itself is gone (most commonly because a prior
		// `kill the app` step was followed by something other than
		// `open the app`/`restart the app`), nothing is listening at all
		// and re-dialing can never succeed no matter how many attempts are
		// left. A connection-refused dial failure specifically indicates
		// that — a transient drop would show up as a timeout or reset on a
		// socket that's still accepting connections, not "refused" on a
		// fresh dial. Relaunch once and retry immediately instead of
		// wasting the remaining attempts on a doomed re-dial.
		fmt.Printf("    \033[33m⟳\033[0m  Nothing listening — relaunching before retrying...\n")
		if restartErr := e.deviceCtx.RestartApp(ctx); restartErr == nil {
			newClient, err = e.deviceCtx.Reconnect(ctx)
		}
	}
	if err != nil {
		return fmt.Errorf("auto-reconnect failed: %w", err)
	}
	e.client = newClient
	e.reapplyMocks(ctx)
	e.reapplyPerf(ctx)
	e.clientGen.Add(1)
	if e.onReconnect != nil {
		e.onReconnect(newClient)
	}
	fmt.Printf("    \033[32m⟳\033[0m  Reconnected successfully (attempt %d)\n", attempt)
	return nil
}

// isConnectionRefused reports whether err indicates a dial found nothing
// listening at all (ECONNREFUSED), as opposed to a timeout or reset on a
// connection to a process that's still alive.
func isConnectionRefused(err error) bool {
	return strings.Contains(err.Error(), "connection refused")
}

// reconnectDelay returns base << (attempt-1), capped at 8s, plus ±20% jitter.
// Exposed (unexported) so tests can verify the math without invoking reconnect.
func reconnectDelay(base time.Duration, attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	const cap = 8 * time.Second
	d := base << (attempt - 1)
	if d <= 0 || d > cap {
		d = cap
	}
	fifth := int64(d) / 5
	if fifth <= 0 {
		return d
	}
	// Jitter in [-fifth, +fifth) — i.e. [-20%, +20%) of d.
	jitter := time.Duration(mathrand.Int63n(2*fifth) - fifth)
	return d + jitter
}

// ---- Helpers ----

// resolve substitutes <variable> placeholders with values from the vars map
// and expands <random.*> generators.
func (e *Executor) resolve(s string) string {
	out, _ := e.resolveT(s)
	return out
}

// finishResolve is what resolve does to text whose variables are already expanded: it expands ${ENV} values and l10n keys.
func (e *Executor) finishResolve(s string) string {
	s = e.expandEnv(s)
	if strings.Contains(s, "\x1el10n:") {
		lang := ""
		if e.deviceCtx != nil {
			lang = e.deviceCtx.Language
		}
		out, err := l10n.Expand(s, func(key string) (string, error) { return L10nLookup(key, lang) })
		if err != nil {
			if e.envWarned == nil {
				e.envWarned = map[string]bool{}
			}
			if !e.envWarned[err.Error()] {
				e.envWarned[err.Error()] = true
				// The key can carry an environment value, which the lookup error names, so the warning is masked like any printed line.
				fmt.Fprintf(os.Stderr, "  warning: %s\n", sysdialog.ScrubKnown(err.Error()))
			}
		}
		s = out
	}
	return s
}

// expandEnv replaces ${NAME} and ${NAME:-default} with the value of NAME, looked up by lookupEnv
// (the braced form only: a bare $ stays text, so "$5" and "$name" are untouched).
// With :- the default is used when NAME is unset or empty, like the shell's ${NAME:-default}; the default ends at the first }.
// The values are recorded with sysdialog.NoteEnvValue, so every printed line and error that can carry a noted value masks it (a short value from an ordinary name is not noted; see there).
// The step line shows the template (see stepDescription), never the value. An unset
// variable without a default is left as written, with a one-time warning.
func (e *Executor) expandEnv(s string) string {
	if !strings.Contains(s, "${") {
		return s
	}
	return envRef.ReplaceAllStringFunc(s, func(m string) string {
		name, def, hasDef := parseEnvRef(m)
		v, ok := e.lookupEnv(name)
		if hasDef && (!ok || v == "") {
			return def
		}
		if !ok {
			if e.envWarned == nil {
				e.envWarned = map[string]bool{}
			}
			if !e.envWarned[name] {
				e.envWarned[name] = true
				fmt.Fprintf(os.Stderr, "  warning: environment variable %s is not set; ${%s} is used as written\n", name, name)
			}
			return m
		}
		sysdialog.NoteEnvValue(name, v)
		return v
	})
}

// envRef matches ${NAME} and ${NAME:-default} (the default is any text up to the first }).
var envRef = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*(?::-[^}]*)?\}`)

// parseEnvRef splits a match of envRef into the variable name and the default of the :- form.
func parseEnvRef(m string) (name, def string, hasDef bool) {
	inner := m[2 : len(m)-1]
	name, def, hasDef = strings.Cut(inner, ":-")
	return name, def, hasDef
}

// EnvLayers is where ${NAME} values come from besides the process environment. The order, highest first, is
// Flag (probe test -e NAME=VALUE), the process environment, File (the probe.yaml environment: block), then the built-ins
// PROBE_DEVICE_ID, PROBE_SHARD_INDEX and PROBE_SHARD_COUNT.
type EnvLayers struct {
	Flag       map[string]string
	File       map[string]string
	ShardIndex int // 1-based shard of --shard N/M or the device of --shard-split/--shard-all; 0 = not sharded (PROBE_SHARD_INDEX is then unset)
	ShardCount int // M of --shard N/M or N of --shard-split/--shard-all; 0 = not sharded (PROBE_SHARD_COUNT is then unset)
}

// SetEnv sets the layers ${NAME} is looked up in (see EnvLayers).
func (e *Executor) SetEnv(l EnvLayers) { e.envLayers = l }

// lookupEnv resolves a ${NAME} name: a named argument of a running recipe call > flag > process environment > probe.yaml environment: > built-ins.
func (e *Executor) lookupEnv(name string) (string, bool) {
	// the named arguments of the recipe calls that are running, innermost first (FP-260)
	for i := len(e.callEnv) - 1; i >= 0; i-- {
		if v, ok := e.callEnv[i][name]; ok {
			return v, true
		}
	}
	if v, ok := e.envLayers.Flag[name]; ok {
		return v, true
	}
	if v, ok := os.LookupEnv(name); ok {
		return v, true
	}
	if v, ok := e.envLayers.File[name]; ok {
		return v, true
	}
	switch name {
	case "PROBE_DEVICE_ID":
		if e.deviceCtx != nil && e.deviceCtx.Serial != "" {
			return e.deviceCtx.Serial, true
		}
	case "PROBE_SHARD_INDEX":
		if e.envLayers.ShardIndex > 0 {
			return strconv.Itoa(e.envLayers.ShardIndex), true
		}
	case "PROBE_SHARD_COUNT":
		if e.envLayers.ShardCount > 0 {
			return strconv.Itoa(e.envLayers.ShardCount), true
		}
	}
	return "", false
}

// scrubEnv masks the environment values that expanded steps recorded, in an error before it is shown. It is the same
// sysdialog.ScrubKnown every other printed line uses, so a value another executor in this process expanded is masked too.
func (e *Executor) scrubEnv(err error) error {
	if err == nil {
		return err
	}
	msg := err.Error()
	scrubbed := sysdialog.ScrubKnown(msg)
	if scrubbed == msg {
		return err
	}
	return &scrubbedError{msg: scrubbed, err: err}
}

// scrubbedError is err with its message masked. It does not unwrap, so errors.Is sees what it saw before; As finds the types
// inside (the *stepTimeoutError that carries the items the selector proposal reads, a *webViewStepError).
type scrubbedError struct {
	msg string
	err error
}

func (e *scrubbedError) Error() string { return e.msg }

// As looks in the masked error for any type the caller asks for (a *stepTimeoutError, a *webViewStepError, a *device.WebViewError).
// Is is deliberately not delegated: errors.Is sees what it saw before the masking was added.
func (e *scrubbedError) As(target any) bool { return errors.As(e.err, target) }

func (e *Executor) resolveVars(s string) string {
	out, _ := e.expandT(s, false)
	return out
}

// expandVars substitutes variables, except those in skip. With a nil skip it is the expansion every step has always had.
func (e *Executor) expandVars(s string, skip map[string]bool) string {
	// First: expand random data generators
	s = resolveRandomVars(s)
	// Then: substitute data-driven and recipe variables
	for k, v := range e.vars {
		if skip[k] {
			continue
		}
		old := "<" + k + ">"
		// PT-02(c): a variable can end up bound to a value that itself
		// contains its own placeholder marker — e.g. passing the unquoted
		// literal "<email>" as the argument for a recipe param named email
		// (runRecipeCall binds it verbatim). Substituting "<email>" for
		// "<email>" makes no progress and previously looped forever, hanging
		// the CLI with no error. maxSubstitutions bounds the loop so this
		// terminates; the `next == s` check exits immediately for the exact
		// self-reference case (v == old) without waiting out the full cap.
		const maxSubstitutions = 1000
		for i := 0; i < maxSubstitutions && len(s) > 0 && containsSubstr(s, old); i++ {
			next := replaceFirst(s, old, v)
			if next == s {
				break
			}
			s = next
		}
	}
	return s
}

// recipeFillerWords are common filler words stripped from recipe call names
// to enable fuzzy matching against recipe definitions.
var recipeFillerWords = map[string]bool{
	"and": true, "with": true, "the": true, "then": true,
}

// stripRecipeCallArgs removes <arg> placeholders and common filler words
// from a recipe call name so it can match the recipe definition name.
// e.g., "sign in with <arg> and <arg>" → "sign in with"
//
//	"enter credentials <arg> and <arg>" → "enter credentials"
func stripRecipeCallArgs(name string) string {
	words := strings.Fields(name)
	var result []string
	for _, w := range words {
		if w == "<arg>" || recipeFillerWords[w] {
			continue
		}
		result = append(result, w)
	}
	return strings.TrimSpace(strings.Join(result, " "))
}

func containsSubstr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsSubstrInner(s, sub))
}

func containsSubstrInner(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func replaceFirst(s, old, new string) string {
	for i := 0; i <= len(s)-len(old); i++ {
		if s[i:i+len(old)] == old {
			return s[:i] + new + s[i+len(old):]
		}
	}
	return s
}

// ---- HTTP call execution ----

func (e *Executor) runHTTPCall(ctx context.Context, h parser.HTTPCallStep) error {
	url, err := e.forSink("call", h.URL)
	if err != nil {
		return err
	}
	body, err := e.forSink("call", h.Body)
	if err != nil {
		return err
	}
	headers := make([]string, 0, len(h.Headers))
	for _, raw := range h.Headers {
		v, err := e.forSink("call header", raw)
		if err != nil {
			return err
		}
		headers = append(headers, v)
	}
	parts := make([]parser.CallField, 0, len(h.Form))
	for _, f := range h.Form {
		name, err := e.forSink("call field", f.Name)
		if err != nil {
			return err
		}
		val, err := e.forSink("call field", f.Value)
		if err != nil {
			return err
		}
		parts = append(parts, parser.CallField{Name: name, Value: val, File: f.File})
	}
	stores := make([]parser.CallStore, 0, len(h.Stores))
	for _, st := range h.Stores {
		path, err := e.forSink("call store", st.Path)
		if err != nil {
			return err
		}
		stores = append(stores, parser.CallStore{Path: path, Var: st.Var})
	}

	var payload io.Reader
	contentType := ""
	switch {
	case len(parts) > 0:
		buf, ct, err := buildMultipart(parts)
		if err != nil {
			return fmt.Errorf("http call: %w", err)
		}
		payload, contentType = buf, ct
	case body != "":
		payload, contentType = strings.NewReader(body), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, h.Method, url, payload)
	if err != nil {
		return fmt.Errorf("http call: %w", err)
	}
	userContentType := false
	for _, raw := range headers {
		i := strings.Index(raw, ":")
		name, value := strings.TrimSpace(raw[:i]), strings.TrimSpace(raw[i+1:])
		switch {
		case name == "":
			return fmt.Errorf("http call: a header is written \"Name: value\"")
		case strings.EqualFold(name, "Host"):
			req.Host = value
		case strings.EqualFold(name, "Content-Type"):
			if len(parts) > 0 {
				return fmt.Errorf("http call: the Content-Type of a multipart call carries the boundary, so it cannot be set with a header")
			}
			userContentType = true
			req.Header.Set(name, value)
		default:
			req.Header.Add(name, value)
		}
	}
	if contentType != "" && !userContentType {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("http call %s %s: %w", h.Method, url, err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	// Store response in variables accessible as <response.status> and <response.body>
	e.setVar("response.status", strconv.Itoa(resp.StatusCode), false)
	e.setVar("response.body", string(respBody), false)

	for _, st := range stores {
		v, ok := jsonLookup(string(respBody), st.Path)
		if !ok {
			return fmt.Errorf("http call %s %s: json %q not found in the response body (status %d)", h.Method, url, st.Path, resp.StatusCode)
		}
		e.setVar(st.Var, v, false)
	}
	return nil
}

// toSelectorParam converts an AST Selector to a probelink SelectorParam.
// resolveSelector returns a copy of s with <var> placeholders resolved in
// its Text field, the same treatment every other user-supplied string
// argument gets via e.resolve() before dispatch. Every selector-taking verb
// must route through this before toSelectorParam — see the PT-02 addendum
// in IMPROVEMENT_TASKS.md: tap/doubleTap/longPress/clear/swipe/scroll/drag
// selectors were dispatched with their raw, unresolved text, so a selector
// built from a stored variable or example-table column silently matched
// nothing instead of the intended target.
func (e *Executor) resolveSelector(s parser.Selector) parser.Selector {
	written := s
	s.Text = e.resolve(s.Text)
	if s.Container != "" {
		s.Container = e.resolve(s.Container)
	}
	if s.Anchor != "" {
		s.Anchor = e.resolve(s.Anchor)
	}
	// FP-241: the further scopes are text too, so ${NAME} and <var> are put in there as well.
	s.Ancestors = e.resolveScopeRefs(s.Ancestors)
	s.Also = e.resolveScopeRefs(s.Also)
	e.rememberResolved(written, s)
	return s
}

// resolveScopeRefs returns refs with the variables of every text put in.
func (e *Executor) resolveScopeRefs(refs parser.ScopeRefs) parser.ScopeRefs {
	list := refs.List()
	for i := range list {
		list[i].Text = e.resolve(list[i].Text)
	}
	return parser.NewScopeRefs(list)
}

func toSelectorParam(s parser.Selector) probelink.SelectorParam {
	kinds := map[parser.SelectorKind]string{
		parser.SelectorText:       "text",
		parser.SelectorID:         "id",
		parser.SelectorType:       "type",
		parser.SelectorOrdinal:    "ordinal",
		parser.SelectorPositional: "positional",
		parser.SelectorRelational: "relational",
		parser.SelectorContaining: "containing",
	}
	return probelink.SelectorParam{
		Kind:      kinds[s.Kind],
		Text:      s.Text,
		Ordinal:   s.Ordinal,
		Container: s.Container,
		Relation:  s.Relation,
		Anchor:    s.Anchor,
		TextIsID:  s.TargetID,
		RefIsID:   s.RefID,
		Loose:     LooseMatching() && s.Kind != parser.SelectorID,
		Match:     matchMode(s),
		State:     s.State,
		Chain:     probelink.ScopeRefs(s.Ancestors),
		Also:      probelink.ScopeRefs(s.Also),
	}
}

// matchMode is the comparison mode a selector sends to the agent: its own `exact` or `regex`, else the whole-text mode `--match-whole` turns on for the
// plain text selectors. An #id and a widget type are never compared as text, so they carry none.
func matchMode(s parser.Selector) string {
	if s.Match != "" {
		return s.Match
	}
	if WholeMatching() && s.Kind != parser.SelectorID && s.Kind != parser.SelectorType {
		return parser.MatchExact
	}
	return ""
}

// cropShotToSelector crops the screenshot of frame to the on-screen bounds of sel and returns the path of the cropped file (FP-263). step names the step in
// the error text. The agent's bounds are logical pixels and the picture is physical ones: the bounds are scaled onto it by the picture's size over the
// view's logical size (FP-307), which the agent said with the capture. A picture whose scale is not known is not cropped, because a region from the wrong
// scale is another part of the screen: the step fails and says how to fix it.
func (e *Executor) cropShotToSelector(ctx context.Context, step string, frame Frame, sel *parser.Selector) (string, error) {
	bounds, err := e.client.SelectorBounds(ctx, toSelectorParam(e.resolveSelector(*sel)))
	if err != nil {
		return "", fmt.Errorf("%s: resolve %q bounds: %w", step, sel.Text, err)
	}
	cropped, err := visual.CropToLogicalBounds(frame.Path, logicalBox(bounds, frame))
	if err != nil {
		if errors.Is(err, visual.ErrNoScale) {
			return "", fmt.Errorf("%s: crop to %q: %s", step, sel.Text, noScaleMessage)
		}
		return "", fmt.Errorf("%s: crop to %q: %w", step, sel.Text, err)
	}
	return cropped, nil
}

// noScaleMessage is what a step says when the scale between a widget's bounds and the picture is not known: the cause and the remedy.
const noScaleMessage = "this app's probe_agent does not say how big the screen is (probe_agent before 0.26.0 does not), so the widget's region cannot be placed on the picture; " +
	"update the probe_agent package of the app"

// logicalBox is a widget's bounds with the view size the agent reported for the picture they are placed on.
func logicalBox(b probelink.BoundsResult, f Frame) visual.LogicalBox {
	return visual.LogicalBox{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height, ViewWidth: f.ViewWidth, ViewHeight: f.ViewHeight}
}

// shownDiff is the diff image path for an error message, or a plain "none" when no file was written.
func shownDiff(path string) string {
	if path == "" {
		return "none (no pixel differs)"
	}
	return path
}

// clearAppData wipes the app's data and reconnects to the relaunched app. confirmed says the question was already asked and answered yes (the
// "clear data before each test" setting asks once for the run); otherwise the step asks as `clear app data` always has.
func (e *Executor) clearAppData(ctx context.Context, confirmed bool) error {
	if e.deviceCtx == nil {
		// In cloud mode, there's no device context (no ADB/simctl).
		// The app is already fresh since it was just installed on the cloud device.
		fmt.Println("    \033[33m⚠\033[0m  Skipping clear app data (cloud mode — app is already fresh)")
		return nil
	}
	e.client.Close()
	var err error
	if confirmed {
		err = e.deviceCtx.ClearAppDataConfirmed(ctx)
	} else {
		err = e.deviceCtx.ClearAppData(ctx)
	}
	if err != nil {
		return err
	}
	newClient, err := e.deviceCtx.Reconnect(ctx)
	if err != nil {
		return fmt.Errorf("clear app data: %w", err)
	}
	e.client = newClient
	e.reapplyMocks(ctx)
	e.reapplyPerf(ctx)
	if e.onReconnect != nil {
		e.onReconnect(newClient)
	}
	return nil
}

// restartApp force-stops the app and launches it again with args (as well as launch_arguments of probe.yaml), then reconnects the agent. It is
// `restart the app`, and `open the app with ...`.
func (e *Executor) restartApp(ctx context.Context, args []string) error {
	if e.deviceCtx == nil {
		fmt.Println("    \033[33m⚠\033[0m  Skipping restart (cloud mode — not supported without ADB/simctl)")
		return nil
	}
	// Pre-share a token before restart so we can reconnect without
	// reading device logs (critical for WiFi mode where idevicesyslog
	// is unavailable). The agent persists it and uses it after restart.
	nextToken := generateToken()
	if err := e.client.SetNextToken(ctx, nextToken); err != nil {
		// Non-fatal: fall back to normal token reading
		fmt.Printf("    \033[33m⚠\033[0m  pre-share token: %v (will read from logs)\n", err)
		nextToken = ""
	}
	e.client.Close()
	e.noteRestart()
	if err := e.deviceCtx.RestartAppWith(ctx, args); err != nil {
		return err
	}
	var newClient probelink.ProbeClient
	var reconnErr error
	if nextToken != "" {
		newClient, reconnErr = e.deviceCtx.ReconnectWithToken(ctx, nextToken)
	} else {
		newClient, reconnErr = e.deviceCtx.Reconnect(ctx)
	}
	if reconnErr != nil {
		return fmt.Errorf("restart the app: %w", reconnErr)
	}
	e.client = newClient
	e.reapplyMocks(ctx)
	e.reapplyPerf(ctx)
	if e.onReconnect != nil {
		e.onReconnect(newClient)
	}
	return nil
}

// imageSizeOf reads the pixel size of PNG bytes without decoding them.
func imageSizeOf(png []byte) (image.Point, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(png))
	if err != nil {
		return image.Point{}, err
	}
	return image.Point{X: cfg.Width, Y: cfg.Height}, nil
}
