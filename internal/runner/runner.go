package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/alphawavesystems/flutter-probe/internal/pact"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/confined"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/ios"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/perf"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/shellquote"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
)

// TestResult captures the outcome of a single test run.
type TestResult struct {
	TestName    string
	File        string
	Passed      bool
	Skipped     bool
	Duration    time.Duration
	Error       error
	Row         int      // data-driven row index, -1 = not data-driven
	Tags        []string // the test's tags, as the file writes them (the reports clean them: ReportTags)
	Artifacts   []string
	// Frames says where each screenshot in Artifacts came from: the device's whole screen, or the app's Flutter surface only, with a note when the
	// surface is missing something the device showed (FP-278). The reports show it next to the frame.
	Frames      []Frame
	VideoURL    string           // cloud provider video URL (session-level)
	DeviceID    string           // device serial/UDID that ran this test
	DeviceName  string           // human-readable device name
	Shard       int              // 1-based shard (device) of a --shard-all run that ran this test; 0 otherwise
	Perf        []perf.Metrics   // measurements the test took (`start measuring` ... `stop measuring`)
	PerfNew     []string         // measurements with no entry in the baseline (not compared)
	PerfSkipped int              // measurements not compared: the window spans an app restart or has no memory/frame data
	Attempts    int              // how many times the test ran (1 unless defaults.retry_failed_tests re-ran it)
	StartedAt   time.Time        // when the (last) attempt started
	AttemptLog  []AttemptOutcome // every attempt in order, including the failed ones a retry replaced
	// FailedSelector is the selector step the test failed on, nil when it failed elsewhere or passed.
	FailedSelector *FailedSelector
	// Proposal is advisory report text set after the run by `probe test --ai-heal`. It never changes Passed or Error.
	Proposal *SelectorProposal
	// Crash is set on a failed test whose app died during it, when the run asked for crash evidence. It is printed as one line, is the "crash" object of the JSON
	// report and its files (crash text, exit entries, the log of the test) are listed in Artifacts.
	Crash *CrashReport
	// TimedOut is set on a failed test whose attempt ran past defaults.test_timeout (or --test-timeout). TimeLimit is that
	// limit; both are zero when the limit is off, and the reports leave them out then.
	TimedOut  bool
	TimeLimit time.Duration
	// SourceFile and SourceLine are the Dart file and line a generated test comes from, read from the "# Source: file:line"
	// comment flutter_probe_gen writes above the test. Both are empty for a hand-written test.
	SourceFile string
	SourceLine int
	// Steps is the step list of the (last) attempt, in the order the steps started, for the JSON and the detailed HTML report. StepsDropped counts the steps past
	// MaxStepsPerTest that were left out. Both are empty for a test that did not run steps (a skipped or a dry-run test).
	Steps        []StepRecord
	StepsDropped int
	// Analysis is the AI review of the screens of a passing test, set only by `probe test --analyze`. Advisory: it never changes Passed.
	Analysis []ScreenAnalysis
	// Pulled says which kept file each copied path of Artifacts became when PullArtifacts copied it: the path the run recorded (an on-device path, which the
	// steps of the test also record) to the path of the copy. It is nil for a result PullArtifacts did not handle (a cloud run, a result read from a
	// report file or loaded by Studio) and set, empty when nothing was copied, for one it did. A path the run recorded that is neither in it nor
	// in Artifacts was not kept. A file that PullArtifacts leaves in place (a crash file, a video in the run's folders) is in Artifacts as it was and is
	// not recorded here: it is its own path. It is never serialized.
	Pulled map[string]string `json:"-"`
}

// DefName is the test's name as the file writes it. The result of a data-driven row carries " [row N]" after it, and
// DefName drops that suffix, so every row of a test shares one name.
func (r TestResult) DefName() string {
	if r.Row < 0 {
		return r.TestName
	}
	return strings.TrimSuffix(r.TestName, rowName("", r.Row))
}

// rowName is the result name of data-driven row (0-based) of the test called name.
func rowName(name string, row int) string {
	return fmt.Sprintf("%s [row %d]", name, row+1)
}

// AttemptOutcome is what one attempt of a test did. A test that failed and then passed on a retry keeps the
// failed attempt here, so reports can show the flake instead of only the final pass.
type AttemptOutcome struct {
	Passed    bool
	Error     error
	Duration  time.Duration
	StartedAt time.Time
}

// Runner coordinates parsing, connecting, and executing .probe files.
type Runner struct {
	cfg             *config.Config
	client          probelink.ProbeClient
	deviceCtx       *DeviceContext // nil in dry-run mode
	clip            clipboardTaint // the clipboard taint of a run that has no device context
	opts            RunOptions
	recipes         map[string]parser.RecipeDef
	baseRecipes     map[string]parser.RecipeDef // recipes_folder only; dry-run starts every file from it
	missingUses     []string                    // `use` targets that do not exist, for error messages
	confine         *lintConfinement            // set by a lint given LintWithRoot; nil for runs and for the CLI's lint
	visual          *visual.Comparator          // nil if visual regression is not configured
	onResult        func(TestResult)            // optional per-result callback for streaming
	recorder        StepRecorder
	onStep          func(StepEvent)  // optional per-step callback (live highlight)
	compositeRunner *CompositeRunner // nil if composite tests are not configured
	curFile         string           // attribution for StepEvents from newExecutor
	curTest         string
	curAttempt      int
	restartHook     func(context.Context) error // tests only: replaces the restart step after a timed-out attempt
	newVideo        func() videoRecorder        // tests only: replaces the device recorder; nil builds one from the device
	autoClear       autoClearState              // the once-per-run answer to "clear data before each test"
}

// RunOptions configures a test run.
type RunOptions struct {
	// Analyze is `probe test --analyze`: after a test passes, its final screen is reviewed by the model of the ai: block (spelling, layout, UI defects) and
	// the findings are kept in TestResult.Analysis. AnalyzeSteps also reviews the screen after every step of the test body. Off by default; nothing
	// is sent to a model unless Analyze is set and ai: is configured. The review never changes a result.
	Analyze, AnalyzeSteps bool

	NewRecorder func(device string) StepRecorder // nil = no recording; called once per device

	// OnClient, when set, is called with the new client each time a step reconnects the run after it restarted the app (restart the app,
	// open the app, clear app data). The run uses the new client from then on and the old one is closed, so a caller that holds the
	// connection (Studio's live view) takes the new client here, or it keeps using a connection that no longer exists.
	OnClient func(probelink.ProbeClient)

	// NewCompositeRecorder, when set, builds a composite run's recorders from the whole device, so each recorder can take
	// the device's platform and OS version. It takes precedence over NewRecorder for composite runs.
	NewCompositeRecorder func(d CompositeDevice) StepRecorder

	// ReadFile, when set, reads the .probe files the run parses: the files in Files, recipe files and the targets of `use`. nil reads the disk (os.ReadFile),
	// so the command line is unchanged. A caller that needs the exact bytes a run parsed (Studio keeps them to place an edit by the line number of a failed
	// step) passes a reader that records what it returns. It may be called from several goroutines when the options are shared by the runners of a parallel
	// run, so it must be safe for that.
	ReadFile func(path string) ([]byte, error)

	Files        []string // .probe files to run
	// OrderedFiles is how many of Files, from the start, are the files of tests.execution_order. With StopOrderOnFailure, the first of them
	// that has a failed test skips the ordered files after it (tests.continue_on_failure: false); the other files still run.
	OrderedFiles       int
	StopOrderOnFailure bool
	Tags         []string // filter by tag
	ExcludeTags  []string // skip tests carrying any of these tags
	TestNames    []string // run only the tests with these names (composite tests too); nil runs every test
	Timeout      time.Duration
	DryRun       bool // parse only
	Verbose      bool
	VideoEnabled bool      // record device screen during tests
	VideoDir     string    // directory to store video recordings
	DeviceID     string    // device serial/UDID (for tagging results)
	DeviceName   string    // human-readable device name
	Grant        []string  // permissions to pre-grant before the first test (--grant)
	ClearGate    ClearGate // how `clear app data` is answered on the lanes of a parallel or composite run (see ClearGate)

	Env        map[string]string // probe test -e NAME=VALUE: wins over the process environment and probe.yaml environment: for ${NAME} (FP-246)
	ShardIndex int               // 1-based N of --shard N/M, or the 1-based device of --shard-split/--shard-all: the value of ${PROBE_SHARD_INDEX}; 0 = not sharded
	ShardCount int               // M of --shard N/M, or N of --shard-split/--shard-all: the value of ${PROBE_SHARD_COUNT}; 0 = not sharded
	ShardAll   bool              // the run is --shard-all: every device runs every file, so artifact names and report identities carry the device

	Contracts *pact.Builder // when set, the non-mocked HTTP exchanges of every passed test attempt are added to it (probe test --contracts-out, FP-212)

	MeasureAll    bool           // open a measuring window around every test that does not measure itself
	PerfBaseline  *perf.Baseline // compare measurements with this baseline (nil = off)
	PerfTolerance float64        // percent a metric may exceed its baseline by (default 20)
	PerfGate      []perf.Metric  // metrics the baseline comparison fails on (nil = perf.DefaultGated)
	PerfKeyBase   string         // directory baseline keys are relative to (default: the working directory)
}

// New creates a Runner.
func New(cfg *config.Config, client probelink.ProbeClient, deviceCtx *DeviceContext, opts RunOptions) *Runner {
	if opts.Timeout == 0 {
		opts.Timeout = cfg.Defaults.Timeout
	}
	r := &Runner{
		cfg:       cfg,
		client:    client,
		deviceCtx: deviceCtx,
		opts:      opts,
		recipes:   make(map[string]parser.RecipeDef),
	}
	if opts.NewRecorder != nil {
		r.recorder = opts.NewRecorder(opts.DeviceName)
	}
	return r
}

// SetVisual configures visual regression comparison for this runner.
func (r *Runner) SetVisual(c *visual.Comparator) {
	r.visual = c
}

// OnResult registers a callback fired after each test completes. Used for
// live streaming output (e.g. ndjson via Reporter.StreamResult). Must be
// safe to call from the goroutine that runs tests.
func (r *Runner) OnResult(cb func(TestResult)) {
	r.onResult = cb
}

// SetCompositeRunner attaches a CompositeRunner so that composite tests found
// in .probe files are executed instead of skipped.
func (r *Runner) SetCompositeRunner(cr *CompositeRunner) {
	r.compositeRunner = cr
}

// newAttemptExecutor is newExecutor for one attempt. With a guard, a reconnect that completes after the guard was released is
// dropped (its client is closed), so an attempt that test_timeout cut short cannot replace the runner's client while the next
// test runs. Without a guard it is newExecutor.
func (r *Runner) newAttemptExecutor(guard *cleanupGuard) *Executor {
	exec := r.newExecutor()
	exec.testLimit = r.cfg.Defaults.TestTimeout
	if guard != nil {
		inner := exec.onReconnect
		exec.onReconnect = func(newClient probelink.ProbeClient) {
			if !guard.write(func() {
				if inner != nil {
					inner(newClient)
				}
			}) {
				newClient.Close()
			}
		}
	}
	return exec
}

// newExecutor builds an Executor preconfigured with this Runner's reconnect
// policy from probe.yaml (agent.reconnect_attempts and agent.reconnect_backoff).
func (r *Runner) newExecutor() *Executor {
	exec := NewExecutor(r.client, r.deviceCtx, func(newClient probelink.ProbeClient) {
		r.client = newClient
		if r.opts.OnClient != nil {
			r.opts.OnClient(newClient)
		}
	}, r.opts.Timeout, r.opts.Verbose)
	exec.clip = &r.clip // a cloud run has no device context: the clipboard flag then lives as long as the Runner, not as long as one test attempt
	exec.SetReconnectPolicy(r.cfg.Agent.ReconnectAttempts, r.cfg.Agent.ReconnectBackoff)
	exec.SetLaunchTimeout(r.cfg.Agent.LaunchTimeout)
	exec.SetImplicitWait(r.cfg.Defaults.ImplicitWait)
	exec.SetPerfFrameBudget(r.cfg.Perf.FrameBudgetMs)
	exec.SetAI(r.cfg.AI)
	exec.SetAnalyze(r.opts.Analyze)
	exec.SetContractFiles(r.cfg.ContractPaths())
	exec.SetEnv(r.envLayers())
	exec.useNote = r.missingUsesNote()
	exec.OnStep(r.onStep)
	if r.deviceCtx != nil {
		exec.SetStepRecorder(r.newVideoRecorder, false)
	}
	exec.recorder = r.recorder
	exec.SetStepContext(r.curFile, r.curTest, r.curAttempt)
	exec.startedAt = time.Now()
	return exec
}

// envLayers is where ${NAME} values come from for this run: the -e flags, the probe.yaml environment: block and the shard index.
func (r *Runner) envLayers() EnvLayers {
	return EnvLayers{Flag: r.opts.Env, File: r.cfg.Env, ShardIndex: r.opts.ShardIndex, ShardCount: r.opts.ShardCount}
}

// Run executes all specified test files and returns results.
func (r *Runner) Run(ctx context.Context) ([]TestResult, error) {
	// Load recipes
	if err := r.loadRecipes(ctx); err != nil {
		return notRunAll(r.opts.Files, firstFile(r.opts.Files), err), fmt.Errorf("runner: loading recipes: %w", err)
	}
	r.baseRecipes = make(map[string]parser.RecipeDef, len(r.recipes))
	for k, v := range r.recipes {
		r.baseRecipes[k] = v
	}

	stopGrants, err := r.applyGrants(ctx)
	if err != nil {
		return notRunAll(r.opts.Files, firstFile(r.opts.Files), err), err
	}
	defer func() {
		stopGrants()
		if r.deviceCtx != nil {
			r.deviceCtx.CloseSystemDriver() // no-op unless a system-dialog step started it
		}
	}()

	var results []TestResult
	cancelledBy := ""
	for i, file := range r.opts.Files {
		if cancelledBy != "" && i < r.opts.OrderedFiles {
			results = append(results, skippedAfterFailure(file, cancelledBy))
			continue
		}
		fileResults, err := r.runFile(ctx, file)
		// The tests the file completed before the error ran, so they are kept with the file's own failure. The files after it
		// did not run: they are reported as failed, so a run that stopped early cannot look like a run of every file.
		results = append(results, fileResults...)
		if err != nil {
			results = append(results, fileFailure(file, err))
			results = append(results, notRunAll(r.opts.Files[i+1:], file, nil)...)
			return results, fmt.Errorf("runner: %s: %w", file, err)
		}
		if r.opts.StopOrderOnFailure && cancelledBy == "" && i < r.opts.OrderedFiles && failedResults(fileResults) {
			cancelledBy = file // the rest of the execution order is cancelled; the files outside it run as usual
		}
	}
	return results, nil
}

// fileFailure is the failed result of the file an error came from, when the error is not one test's: a file that cannot be read, parsed
// or set up, or a test that cannot load its examples. Every report shows it.
func fileFailure(file string, err error) TestResult {
	return TestResult{TestName: filepath.Base(file), File: file, Passed: false, Row: -1, Error: err}
}

// notRunAll gives each file in files a failed result, not run because the lane stopped at the file stop. The cause, when there is one, is on
// the stop file's result alone, so it is stated once; every other file says only where the lane stopped.
func notRunAll(files []string, stop string, cause error) []TestResult {
	var out []TestResult
	for _, f := range files {
		err := fmt.Errorf("not run: lane stopped at %s", stop)
		if cause != nil && f == stop {
			err = fmt.Errorf("not run: lane stopped at %s: %w", stop, cause)
		}
		out = append(out, TestResult{TestName: filepath.Base(f), File: f, Passed: false, Row: -1, Error: err})
	}
	return out
}

// firstFile is the first file of a run, the file a lane stops at when it stops before any file runs ("" for no files).
func firstFile(files []string) string {
	if len(files) == 0 {
		return ""
	}
	return files[0]
}

// loadFileRecipes makes the recipes that path can call available to its tests: those of the recipes folder, those of
// its `use` statements (followed in turn), and its own. --dry-run resolves a file on its own, like running that file
// alone: the recipes of other files in the same run must not make an unresolved call look fine (a runtime run of this
// one file could not see them).
func (r *Runner) loadFileRecipes(ctx context.Context, path string, prog *parser.Program) error {
	if r.opts.DryRun && r.baseRecipes != nil {
		r.recipes = make(map[string]parser.RecipeDef, len(r.baseRecipes))
		for k, v := range r.baseRecipes {
			r.recipes[k] = v
		}
	}

	// Import additional recipes declared with `use` (nested `use` lines are
	// followed, each relative to the file that contains them).
	r.missingUses = nil
	seen := map[string]bool{}
	if abs, err := filepath.Abs(path); err == nil {
		seen[abs] = true
	}
	for _, u := range prog.Uses {
		if err := r.loadUse(ctx, path, u, seen); err != nil {
			return err
		}
	}

	// Register recipes from this file
	for _, rec := range prog.Recipes {
		r.recipes[rec.Name] = rec
	}
	return nil
}

// readSource reads a .probe file through the run's ReadFile hook, or from the disk.
func (r *Runner) readSource(path string) ([]byte, error) {
	if r.opts.ReadFile != nil {
		return r.opts.ReadFile(path)
	}
	return os.ReadFile(path)
}

func (r *Runner) runFile(ctx context.Context, path string) ([]TestResult, error) {
	src, err := r.readSource(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	prog, err := parser.ParseFile(string(src))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	results, err := r.runParsedFile(ctx, path, prog)
	annotateSource(results, prog, string(src))
	return results, err
}

// runParsedFile runs the tests of a file that is already read and parsed.
func (r *Runner) runParsedFile(ctx context.Context, path string, prog *parser.Program) ([]TestResult, error) {

	if err := r.loadFileRecipes(ctx, path, prog); err != nil {
		return nil, err
	}

	// Filter tests by tag
	tests := r.filterTests(prog.Tests)

	if r.opts.DryRun {
		// Parse and resolve only: a step that is not a built-in is a recipe
		// call, so an unknown one (a typo, a verb that does not exist) is
		// reported here instead of at runtime.
		var results []TestResult
		for _, t := range tests {
			res := TestResult{TestName: t.Name, File: path, Passed: true, Row: -1, Tags: t.Tags}
			if err := r.unresolvedCalls(prog, t); err != nil {
				res.Passed = false
				res.Error = err
			}
			results = append(results, res)
		}
		return results, nil
	}

	var results []TestResult

	// Hooks outside a test are attributed to the file alone.
	r.curFile, r.curTest, r.curAttempt = path, "", 1

	// Run beforeAll hooks (fail-fast: if beforeAll fails, skip all tests in file)
	for _, hook := range prog.Hooks {
		if hook.Kind == parser.HookBeforeAll {
			exec := r.newExecutor()
			if err := exec.RunBody(ctx, hook.Body); err != nil {
				// Mark all tests as failed due to beforeAll failure
				for _, t := range tests {
					results = append(results, TestResult{
						TestName: t.Name,
						File:     path,
						Passed:   false,
						Error:    fmt.Errorf("before all: %w", err),
						Row:      -1,
						Tags:     t.Tags,
					})
				}
				return results, nil
			}
		}
	}

	// Run tests
	for _, t := range tests {
		testResults, err := r.runTest(ctx, prog, t, path)
		if err != nil {
			return results, err
		}
		results = append(results, testResults...)
	}

	// Run afterAll hooks (always, best-effort)
	for _, hook := range prog.Hooks {
		if hook.Kind == parser.HookAfterAll {
			exec := r.newExecutor()
			_ = exec.RunBody(ctx, hook.Body)
		}
	}

	// Run composite tests. If no CompositeRunner is configured, skip them
	// and report each as SKIPPED with a descriptive reason.
	for _, ct := range prog.CompositeTests {
		if !r.selectedName(ct.Name) {
			continue
		}
		var res TestResult
		if r.compositeRunner == nil {
			res = TestResult{
				TestName: ct.Name,
				File:     path,
				Skipped:  true,
				Row:      -1,
				Tags:     ct.Tags,
			}
			fmt.Printf("  \033[33m⟳\033[0m  %s \033[2m(skipped: no composite devices configured — use --composite-device)\033[0m\n", ct.Name)
		} else {
			// Share recipes with the composite runner so recipe files loaded
			// by this .probe file are available to all device goroutines.
			for _, rec := range r.recipes {
				r.compositeRunner.RegisterRecipe(rec)
			}
			r.compositeRunner.OnStep(r.onStep)
			ctr := r.compositeRunner.RunCompositeTest(ctx, ct, path)
			res = ctr.ToTestResult()
			printCompositeResult(ctr)
		}
		if r.onResult != nil {
			r.onResult(res)
		}
		results = append(results, res)
	}

	return results, nil
}

// printCompositeResult prints the composite test outcome with per-device detail.
func printCompositeResult(r CompositeTestResult) {
	if r.Skipped {
		fmt.Printf("  \033[33m⟳\033[0m  %s \033[2m(skipped)\033[0m\n", r.TestName)
		return
	}
	icon := "\033[32m✓\033[0m"
	if !r.Passed {
		icon = "\033[31m✗\033[0m"
	}
	fmt.Printf("  %s  %s \033[2m(%s) [composite]\033[0m\n", icon, r.TestName, r.Duration.Round(time.Millisecond))
	for alias, dr := range r.DeviceResults {
		if dr.Error != nil {
			fmt.Printf("       \033[31m[%s] %v\033[0m\n", alias, dr.Error)
		}
	}
}

func (r *Runner) runTest(ctx context.Context, prog *parser.Program, t parser.TestDef, file string) ([]TestResult, error) {
	// Load CSV examples if Source is set
	if t.Examples != nil && t.Examples.Source != "" && len(t.Examples.Rows) == 0 {
		csvExamples, err := loadCSVExamples(filepath.Dir(file), t.Examples.Source)
		if err != nil {
			return nil, err
		}
		t.Examples.Headers = csvExamples.Headers
		t.Examples.Rows = csvExamples.Rows
	}

	// Data-driven: expand rows
	if t.Examples != nil && len(t.Examples.Rows) > 0 {
		return r.runDataDriven(ctx, prog, t, file)
	}
	res := r.runSingleTest(ctx, prog, t, file, nil, -1)
	if r.onResult != nil {
		r.onResult(res)
	}
	return []TestResult{res}, nil
}

func (r *Runner) runDataDriven(ctx context.Context, prog *parser.Program, t parser.TestDef, file string) ([]TestResult, error) {
	var results []TestResult
	for rowIdx, row := range t.Examples.Rows {
		vars := make(map[string]string)
		for i, header := range t.Examples.Headers {
			if i < len(row) {
				vars[header] = row[i]
			}
		}
		res := r.runSingleTest(ctx, prog, t, file, vars, rowIdx)
		if r.onResult != nil {
			r.onResult(res)
		}
		results = append(results, res)
	}
	return results, nil
}

// runSingleTest runs a test and, when defaults.retry_failed_tests (or --retry-failed) is set,
// runs it again after a failure, up to that many extra times. A test that passes on a retry
// counts as passed and records how many attempts it took, so flakiness stays visible.
func (r *Runner) runSingleTest(ctx context.Context, prog *parser.Program, t parser.TestDef, file string, vars map[string]string, row int) TestResult {
	retries := r.cfg.Defaults.RetryFailedTests
	if retries < 0 {
		retries = 0
	}
	var res TestResult
	var earlier []string
	var log []AttemptOutcome
	for attempt := 1; ; attempt++ {
		r.curFile, r.curTest, r.curAttempt = file, t.Name, attempt
		res = r.runSingleAttempt(ctx, prog, t, file, vars, row)
		r.applyPerfBaseline(&res)
		res.Attempts = attempt
		log = append(log, AttemptOutcome{Passed: res.Passed, Error: res.Error, Duration: res.Duration, StartedAt: res.StartedAt})
		res.AttemptLog = log
		res.Artifacts = append(earlier, res.Artifacts...)
		if res.Passed || attempt > retries || ctx.Err() != nil || r.client == nil {
			return res
		}
		earlier = res.Artifacts
		fmt.Printf("    \033[33m↻\033[0m  %s failed (attempt %d of %d): %v — retrying\n", res.TestName, attempt, retries+1, res.Error)
	}
}

func (r *Runner) runSingleAttempt(ctx context.Context, prog *parser.Program, t parser.TestDef, file string, vars map[string]string, row int) TestResult {
	start := time.Now()
	limit := r.cfg.Defaults.TestTimeout
	guard := newCleanupGuard()
	exec := r.newAttemptExecutor(guard)
	// The step the attempt is on: the last one the executor started. A timeout names it. The observer still reaches r.onStep.
	var current StepEvent
	steps := &stepLog{}
	exec.OnStep(func(ev StepEvent) {
		if ev.Status == StepStarted {
			current = ev
		}
		steps.observe(ev, exec.artifacts)
		if r.onStep != nil {
			r.onStep(ev)
		}
	})
	for name, rec := range r.recipes {
		exec.RegisterRecipe(rec)
		_ = name
	}
	r.seedVars(exec, vars)
	if r.visual != nil {
		exec.SetVisual(r.visual)
	}

	// Start video recording if enabled
	var recorder videoRecorder
	if r.opts.VideoEnabled && r.deviceCtx != nil {
		rec := r.newVideoRecorder()
		if err := rec.Start(ctx, t.Name); err != nil {
			fmt.Printf("    \033[33m⚠\033[0m  video recording failed to start: %v\n", err)
		} else {
			recorder = rec
			exec.SetStepRecorder(r.newVideoRecorder, true) // `start recording` then has nothing to add: the whole test is on video
		}
	}

	var runErr error

	// test_timeout bounds this attempt: its before-each hooks and its body run under attemptCtx, not ctx. The run's own
	// cancellation still reaches them through ctx.
	attemptCtx, cancelAttempt := attemptContext(ctx, limit)

	exec.beginHTTP(ctx) // each test starts with an empty request log and no mocks

	// defaults.clear_data_before_each_test: the app starts every test from a clean state. It is asked once for the run, and a no stops the tests.
	if r.cfg.Defaults.ClearDataBeforeEachTest {
		if r.deviceCtx == nil {
			r.autoClear.noteNoDevice() // cloud mode and dry runs have no local device to clear
		} else if err := r.clearBeforeTest(attemptCtx, exec); err != nil {
			runErr = err
		}
	}

	// Run before-each hooks
	for _, hook := range prog.Hooks {
		if runErr != nil {
			break
		}
		if hook.Kind == parser.HookBeforeEach {
			if err := exec.RunBody(attemptCtx, hook.Body); err != nil {
				runErr = fmt.Errorf("before each: %w", err)
				break
			}
		}
	}

	// --measure-all: a window named after the test, unless the test measures on its own.
	if runErr == nil && r.opts.MeasureAll && !hasMeasuring(t.Body) {
		window := t.Name
		if row >= 0 && t.Examples != nil {
			window = fmt.Sprintf("%s [row %d]", t.Name, row+1)
		}
		if err := exec.startMeasuring(attemptCtx, window); err != nil {
			fmt.Printf("    \033[33m⚠\033[0m  --measure-all: %v\n", err)
		}
	}

	// Run test body
	if runErr == nil {
		runErr = exec.runBodyAnalyzed(attemptCtx, t.Body, r.opts.AnalyzeSteps)
	}
	// --analyze: the final screen of a test that passed. A failed test is not reviewed: it already has its failure.
	if runErr == nil {
		exec.analyzeScreen(attemptCtx, "final screen")
	}
	// The attempt's own deadline ended it while the run was not cancelled: the failure is the limit, named for the step it was on. The
	// step is read now, before the cleanup starts its own steps.
	expired := limit > 0 && runErr != nil && attemptCtx.Err() != nil && ctx.Err() == nil
	cancelAttempt()
	if runErr == nil && r.opts.Contracts != nil {
		exec.collectContracts(ctx, r.opts.Contracts)
	}
	var te *testTimeoutError
	if expired {
		te = &testTimeoutError{limit: limit, step: stepText(current), cause: runErr}
		runErr = te
	}

	// The recording stops at the end of the attempt. On a timeout it stops inside the cleanup's budget, with the other cleanup calls.
	stopVideo := func(c context.Context) (string, error) {
		exec.finishStepRecording(c) // a `start recording` the test never stopped
		if recorder == nil {
			return "", nil
		}
		return recorder.Stop(c)
	}

	name := t.Name
	if row >= 0 && t.Examples != nil {
		name = rowName(t.Name, row)
	}

	if te != nil {
		grace := r.finishTimedOutAttempt(ctx, exec, guard, prog, t, te, stopVideo)
		if grace.abandoned {
			// The cleanup may still be writing into exec, so nothing is read from it: the attempt reports what it had before, and the crash
			// evidence the look found before the cleanup started. The step list is the one the log held when the body ended: the log has its own lock.
			stepList, stepsDropped := steps.snapshot()
			if grace.crash != nil {
				fmt.Printf("    \033[31m💥\033[0m  %s\n", grace.crash.Line())
				r.writeCrashFilesFor(grace.crash, file, name, r.curAttempt)
				grace.artifacts = withCrashArtifacts(grace.artifacts, grace.crash)
			}
			return TestResult{
				TestName:   name,
				File:       file,
				Passed:     false,
				Duration:   time.Since(start),
				Error:      runErr,
				Row:        row,
				Tags:       t.Tags,
				Crash:      grace.crash,
				Artifacts:  grace.artifacts,
				DeviceID:   r.opts.DeviceID,
				DeviceName: r.opts.DeviceName,
				StartedAt:  start,
				TimedOut:   true,
				TimeLimit:  limit,
				Steps:      stepList,
				StepsDropped: stepsDropped,
			}
		}
		reportVideo(grace.video, grace.videoErr, exec.AddArtifact)
	} else {
		r.finishAttempt(ctx, exec, prog, t, runErr, r.client, nil)
		videoPath, videoErr := stopVideo(ctx)
		reportVideo(videoPath, videoErr, exec.AddArtifact)
		exec.closePerf(ctx)
	}

	artifacts := exec.Artifacts()
	stepList, stepsDropped := steps.snapshot()

	crash := failedTestCrash(exec, runErr)
	r.writeCrashFilesFor(crash, file, name, r.curAttempt)
	artifacts = withCrashArtifacts(artifacts, crash)

	return TestResult{
		Crash:          crash,
		Perf:           nameUnnamed(exec.PerfResults()),
		TestName:       name,
		File:           file,
		Passed:         runErr == nil,
		Duration:       time.Since(start),
		Error:          runErr,
		FailedSelector: exec.FailedSelector(runErr),
		Row:            row,
		Tags:           t.Tags,
		Artifacts:      artifacts,
		Frames:         exec.Frames(),
		TimedOut:       te != nil,
		TimeLimit:      limit,
		DeviceID:       r.opts.DeviceID,
		DeviceName:     r.opts.DeviceName,
		StartedAt:      start,
		Steps:          stepList,
		StepsDropped:   stepsDropped,
		Analysis:       passedAnalysis(runErr, exec.Analysis()),
	}
}

// passedAnalysis keeps the AI review of a test only when it passed: a failed test's report is its failure.
func passedAnalysis(runErr error, a []ScreenAnalysis) []ScreenAnalysis {
	if runErr != nil {
		return nil
	}
	return a
}

// videoRecorder is what an attempt needs from a recording: start it, and stop it for the file it wrote.
type videoRecorder interface {
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context) (string, error)
}

// newVideoRecorder returns the recorder an attempt uses: the device's, unless a test has replaced it.
func (r *Runner) newVideoRecorder() videoRecorder {
	if r.newVideo != nil {
		return r.newVideo()
	}
	videoDir := r.opts.VideoDir
	if videoDir == "" {
		videoDir = "reports/videos"
	}
	return NewVideoRecorder(r.deviceCtx.Manager, r.deviceCtx.Serial, r.deviceCtx.Platform, videoDir, r.cfg.Video)
}

// reportVideo prints the outcome of a recording's stop, and records the file it wrote as an artifact through add.
func reportVideo(path string, err error, add func(string)) {
	if err != nil {
		fmt.Printf("    \033[33m⚠\033[0m  video recording stop: %v\n", err)
		return
	}
	if path == "" {
		return
	}
	abs, _ := filepath.Abs(path)
	if abs == "" {
		abs = path
	}
	add(abs)
	fmt.Printf("    \033[36m🎬\033[0m  video saved: %s\n", path)
}

// loadRecipes reads all .probe files from the recipes folder.
func (r *Runner) loadRecipes(_ context.Context) error {
	if r.cfg.Recipes == "" {
		return nil
	}
	dir, ok := r.confine.open(r.cfg.Recipes, 0, refuseRecipesFolder)
	if !ok {
		r.confine.skipRecipes = true
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		if r.confine != nil {
			r.confine.unreadable(dir, 0)
			return nil
		}
		return err
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".probe") {
			continue
		}
		path, ok := r.confine.open(filepath.Join(dir, e.Name()), 0, refuseRecipeFile)
		if !ok {
			r.confine.skipRecipes = true
			continue
		}
		if err := r.loadRecipeFile(context.TODO(), path); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) loadRecipeFile(_ context.Context, path string) error {
	src, err := r.readSource(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		if r.confine != nil {
			r.confine.unreadable(path, 0)
			return nil
		}
		return err
	}
	prog, err := parser.ParseFile(string(src))
	if err != nil {
		if r.confine != nil {
			r.confine.broken(path, err, 0)
			return nil
		}
		return fmt.Errorf("parse recipe file %s: %w", path, err)
	}
	for _, rec := range prog.Recipes {
		r.recipes[rec.Name] = rec
	}
	return nil
}

// loadUse loads the file named by a `use` statement found in `from`, then the
// `use` statements of that file in turn (relative to it). A target that does not
// exist is remembered (see missingUsesNote) instead of silently ignored.
func (r *Runner) loadUse(ctx context.Context, from string, u parser.UseStmt, seen map[string]bool) error {
	target := filepath.Join(filepath.Dir(from), u.Path)
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = target
	}
	if seen[abs] {
		return nil
	}
	seen[abs] = true
	read, ok := r.confine.open(target, r.confine.lineOf(from, u.Line), refuseUseTarget)
	if !ok {
		r.confine.skipRecipes = true
		return nil
	}
	src, err := r.readSource(read)
	if err != nil {
		if os.IsNotExist(err) {
			r.missingUses = append(r.missingUses, fmt.Sprintf("%s:%d `use %q` -> %s", from, u.Line, u.Path, target))
			return nil
		}
		if r.confine != nil {
			r.confine.unreadable(read, r.confine.lineOf(from, u.Line))
			return nil
		}
		return err
	}
	prog, err := parser.ParseFile(string(src))
	if err != nil {
		if r.confine != nil {
			r.confine.broken(read, err, r.confine.lineOf(from, u.Line))
			return nil
		}
		return fmt.Errorf("parse recipe file %s: %w", target, err)
	}
	for _, rec := range prog.Recipes {
		r.recipes[rec.Name] = rec
	}
	for _, nested := range prog.Uses {
		if err := r.loadUse(ctx, target, nested, seen); err != nil {
			return err
		}
	}
	return nil
}

// missingUsesNote explains an unresolved call when some `use` target was missing.
func (r *Runner) missingUsesNote() string {
	if len(r.missingUses) == 0 {
		return ""
	}
	return " — note: these `use` targets do not exist: " + strings.Join(r.missingUses, "; ")
}

func normalizeTag(s string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "@"))
}

func hasAnyTag(testTags, wanted []string) bool {
	for _, t := range testTags {
		for _, w := range wanted {
			if normalizeTag(t) == normalizeTag(w) {
				return true
			}
		}
	}
	return false
}

// filterTests keeps the tests the run selects: those named in TestNames when it is set, then those carrying a tag from Tags.
func (r *Runner) filterTests(tests []parser.TestDef) []parser.TestDef {
	if r.opts.TestNames != nil {
		var named []parser.TestDef
		for _, t := range tests {
			if r.selectedName(t.Name) {
				named = append(named, t)
			}
		}
		tests = named
	}
	if len(r.opts.Tags) == 0 && len(r.opts.ExcludeTags) == 0 {
		return tests
	}
	var filtered []parser.TestDef
	for _, t := range tests {
		keep := (len(r.opts.Tags) == 0 || hasAnyTag(t.Tags, r.opts.Tags)) && !hasAnyTag(t.Tags, r.opts.ExcludeTags)
		if keep {
			filtered = append(filtered, t)
		}
	}
	return filtered
}

// selectedName reports whether the run selects a test called name: every test is selected unless TestNames is set.
func (r *Runner) selectedName(name string) bool {
	return r.opts.TestNames == nil || slices.Contains(r.opts.TestNames, name)
}

// CollectFiles finds all .probe files under the given paths.
func CollectFiles(paths []string) ([]string, error) {
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			err = filepath.Walk(p, func(path string, fi os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				if !fi.IsDir() && strings.HasSuffix(path, ".probe") {
					files = append(files, path)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		} else {
			files = append(files, p)
		}
	}
	return files, nil
}

// PullArtifacts copies on-device screenshot paths to localDir and rewrites
// TestResult.Artifacts to local paths. For Android, uses `run-as` + cat to read
// from the app's private cache. For iOS simulators, files are already on the host.
func PullArtifacts(ctx context.Context, results []TestResult, dc *DeviceContext, localDir string, extraRoots ...string) {
	if dc == nil || dc.Manager == nil {
		return
	}
	// A host file is copied only from the folders the run writes to (localDir and the folders the caller adds: never a parent of them, which
	// can be the working or the home folder) or a simulator's data folder, and a video is kept in place only in the run's folders. An
	// artifact path can come from the agent, so it is never trusted to name another host file: the file is opened once, checked on the open
	// file and read from it (internal/confined), so a link swapped in after the check is never followed. The roots are checked too
	// (artifactRoot): a root that is a link, or as wide as a filesystem root, the working folder or the home folder, is not one.
	if err := os.MkdirAll(localDir, 0755); err != nil {
		return
	}
	local, checked, ok := checkedArtifactRoot(localDir, true)
	var out *os.Root
	if ok {
		out, ok = openArtifactDir(local, checked)
	}
	if !ok {
		// The folder the copies would go to is a link, too wide, or changed while it was opened: nothing is copied into it, and no path
		// the agent named is kept.
		for i := range results {
			results[i].Artifacts = withCrashArtifacts(nil, results[i].Crash) // the crash files are the runner's own, written on the host
			results[i].Pulled = map[string]string{}
		}
		return
	}
	defer out.Close()
	roots := []string{local}
	for _, r := range extraRoots {
		if rr, ok := artifactRoot(r, false); ok {
			roots = append(roots, rr)
		}
	}
	for i := range results {
		var localPaths []string
		pulled := map[string]string{}
		for _, remotePath := range results[i].Artifacts {
			// The crash files of a failed test are written by the runner on the host (never named by the agent): they are listed as they are
			if isCrashFile(results[i].Crash, remotePath) {
				localPaths = append(localPaths, remotePath)
				continue
			}
			// Skip video files that are already in the output directory
			if filepath.IsAbs(remotePath) {
				if _, err := os.Stat(remotePath); err == nil {
					if isVideo(remotePath) {
						// Kept as the path it was given (the report shows it as before), once the open file is checked: not a link, a single
						// name, really in the run's folders. A simulator's data folder is not one: an app controls it.
						if _, err := confined.Check(remotePath, func(r string) bool { return underAnyRoot(roots, r) }); err == nil {
							localPaths = append(localPaths, remotePath)
						}
						continue
					}
				}
			}
			// Copy screenshots to the local reports directory: by name only, into the folder opened once (out)
			name := filepath.Base(remotePath)
			if name == "." || name == ".." || name == string(filepath.Separator) {
				continue
			}
			localPath := filepath.Join(localDir, name)
			var pullErr error
			// Android screenshots arrive as base64 in the RPC reply and are
			// already saved on the host by the probelink client; such a path is
			// that host path, not a device path. Re-reading it through
			// `adb exec-out run-as ... cat` printed "No such file" on stdout
			// and that text overwrote the good PNG (FP-19). A host path that is
			// not one the run wrote goes on to the device branch, which reads
			// only the app's private storage.
			hostCopied := dc.Platform != device.PlatformIOS && filepath.IsAbs(remotePath) && fileExists(remotePath) &&
				copyHostArtifact(remotePath, out, local, name, roots) == nil
			switch {
			case dc.Platform == device.PlatformIOS:
				// iOS simulator: the file is already on the host; it is copied only from a folder the run writes to or a simulator's data folder
				pullErr = copyHostArtifact(remotePath, out, local, name, roots)
			case hostCopied:
			default:
				// Android: screenshots are in the app's private cache dir,
				// use run-as to read them since adb pull can't access private dirs
				var data []byte
				var err error
				if !appPrivateFile(dc.AppID, remotePath) {
					err = fmt.Errorf("pulling %q: not a file in the private storage of %s", remotePath, dc.appShown())
				} else {
					data, err = dc.Manager.ADB().Run(ctx, dc.Serial,
						"exec-out", "run-as", shellquote.Arg(dc.AppID), "cat", shellquote.Arg(remotePath))
				}
				switch {
				case err != nil:
					pullErr = err
				case !looksLikeImage(data):
					// exec-out reports failures (missing file, "package not
					// debuggable") as text on stdout with exit 0: never write that
					// out as an image.
					pullErr = fmt.Errorf("pulling %s: not an image (%s)", remotePath, strings.TrimSpace(string(data[:min(len(data), 120)])))
				default:
					pullErr = writeInDir(out, name, data)
				}
			}
			if pullErr == nil {
				kept := localPath
				if absPath, _ := filepath.Abs(localPath); absPath != "" {
					kept = absPath
				}
				localPaths = append(localPaths, kept)
				pulled[remotePath] = kept
			}
		}
		results[i].Artifacts = localPaths
		results[i].Pulled = pulled
	}
}

// LocalizeArtifacts ensures artifact paths are valid for cloud mode where
// screenshots were saved locally by the probelink client (base64 in RPC response).
// It creates the screenshot directory and converts paths to absolute.
func LocalizeArtifacts(results []TestResult, localDir string) {
	_ = os.MkdirAll(localDir, 0755)
	for i := range results {
		var localPaths []string
		for _, p := range results[i].Artifacts {
			// If the file already exists on disk (saved by probelink client), use as-is
			if _, err := os.Stat(p); err == nil {
				absPath, _ := filepath.Abs(p)
				if absPath != "" {
					localPaths = append(localPaths, absPath)
				} else {
					localPaths = append(localPaths, p)
				}
			}
		}
		results[i].Artifacts = localPaths
	}
}

// fileExists reports whether path exists on the host.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// looksLikeImage reports whether data starts with a PNG or JPEG signature.
func looksLikeImage(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}) || bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
}

// copyHostArtifact copies the host file p into out (the folder opened once, whose real path is outPath) as name, when p is a regular file
// with a single name in one of roots or in a simulator's data folder: it is opened once, checked on the open file and read from it
// (confined.ReadFile), and the bytes are written with writeInDir. When p already is that file (an artifact saved into the destination
// folder), nothing is written.
func copyHostArtifact(p string, out *os.Root, outPath, name string, roots []string) error {
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	data, real, err := confined.ReadFile(abs, func(r string) bool { return allowedHostArtifact(r, roots) })
	if errors.Is(err, confined.ErrTooLarge) {
		return fmt.Errorf("pulling %q: %w", p, confined.ErrTooLarge)
	}
	if err != nil {
		return fmt.Errorf("pulling %q: not a file this run wrote or a simulator's", p)
	}
	if real == filepath.Join(outPath, name) {
		return nil
	}
	return writeInDir(out, name, data)
}

// openArtifactDir opens dir (a real path checkedArtifactRoot returned) once, and only when what was opened is the folder that was checked
// (checked, what Lstat said of it before its real path was read): dir's last part is a folder, not a link, and both it and the opened
// folder are that same folder. Every write goes through the returned root, so a
// swap of the path after this (a link put in the folder's place) cannot redirect a write.
func openArtifactDir(dir string, checked os.FileInfo) (*os.Root, bool) {
	before, err := os.Lstat(dir) // a link is not a directory to Lstat
	if err != nil || !before.IsDir() {
		return nil, false
	}
	beforeOpenArtifactDir(dir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(checked, opened) {
		_ = root.Close()
		return nil, false
	}
	return root, true
}

// beforeResolveArtifactRoot runs between the Lstat of a root and the reading of its real path; a test swaps the folder there.
var beforeResolveArtifactRoot = func(string) {}

// beforeOpenArtifactDir runs between the check of the folder and its opening; a test swaps the folder there.
var beforeOpenArtifactDir = func(string) {}

// writeInDir writes data to a new file in dir and renames it to name, so a link (or any file) already named name is replaced, never
// written through; both steps go through dir, the folder opened once.
func writeInDir(dir *os.Root, name string, data []byte) error {
	var tmp string
	var f *os.File
	var err error
	for i := 0; i < 10; i++ {
		tmp = fmt.Sprintf(".probe-artifact-%d-%d", os.Getpid(), rand.Int64())
		f, err = dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if !errors.Is(err, os.ErrExist) {
			break
		}
	}
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = dir.Remove(tmp)
		return werr
	}
	if err := dir.Rename(tmp, name); err != nil {
		_ = dir.Remove(tmp)
		return err
	}
	return nil
}

// simulatorDataRoot is the folder that holds every simulator's data. A test replaces it.
var simulatorDataRoot = func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Developer", "CoreSimulator", "Devices"), nil
}

// isVideo reports whether p names a video by its extension (.mov, .mp4, .webm, in any case).
func isVideo(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mov", ".mp4", ".webm":
		return true
	}
	return false
}

// artifactRoot returns dir absolute and with links resolved when it may hold artifacts: it exists, its last part is not a link (a folder
// planted as a link to a host folder would make that folder allowed), it is absolute unless relativeOK (localDir may be given relative to
// the working folder; a caller's extra folder may not), and it is not as wide as a filesystem root, the working folder, the home folder or
// a folder above either of them.
func artifactRoot(dir string, relativeOK bool) (string, bool) {
	real, _, ok := checkedArtifactRoot(dir, relativeOK)
	return real, ok
}

// checkedArtifactRoot is artifactRoot, and also returns what Lstat said of dir: the folder that was checked. Its real path is read after
// that, so a swap in between can make the real path name another folder; openArtifactDir compares the folder it opens with this one.
func checkedArtifactRoot(dir string, relativeOK bool) (string, os.FileInfo, bool) {
	if dir == "" || (!relativeOK && !filepath.IsAbs(dir)) {
		return "", nil, false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, false
	}
	// Lstat does not follow a link: a link is not a directory to it, so a folder planted as a link is refused here.
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() {
		return "", nil, false
	}
	beforeResolveArtifactRoot(abs)
	real, err := filepath.EvalSymlinks(abs)
	if err != nil || filepath.Dir(real) == real {
		return "", nil, false
	}
	for _, wide := range wideFolders() {
		if isUnderDir(real, wide) { // real is wide itself or a folder above it
			return "", nil, false
		}
	}
	return real, info, true
}

// wideFolders are the working folder and the home folder, resolved: no artifact root may be one of them or a folder above them.
var wideFolders = func() []string {
	var out []string
	if wd, err := os.Getwd(); err == nil {
		out = append(out, wd)
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, home)
	}
	for i, p := range out {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			out[i] = r
		}
	}
	return out
}

// underAnyRoot reports whether real (a real path) is inside one of roots (resolved).
func underAnyRoot(roots []string, real string) bool {
	for _, r := range roots {
		if isUnderDir(r, real) {
			return true
		}
	}
	return false
}

// allowedHostArtifact reports whether real, the real path of an opened file, is inside one of roots (resolved) or inside a simulator's
// data folder (<simulators>/<UUID>/data/...).
func allowedHostArtifact(real string, roots []string) bool {
	if underAnyRoot(roots, real) {
		return true
	}
	sims, err := simulatorDataRoot()
	if err != nil {
		return false
	}
	if rr, err := filepath.EvalSymlinks(sims); err == nil {
		sims = rr
	}
	rel, err := filepath.Rel(sims, real)
	if err != nil {
		return false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	return len(parts) >= 3 && ios.ValidSimulatorUDID(parts[0]) && parts[1] == "data"
}

// isUnderDir reports whether p is dir or inside it.
func isUnderDir(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var nonAlphaNum = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// sanitizeName converts a test name into a safe filename component.
func sanitizeName(name string) string {
	s := nonAlphaNum.ReplaceAllString(name, "_")
	s = strings.Trim(s, "_")
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// unresolvedCalls reports the first recipe call reachable from the test (its
// body, the hooks and every recipe body it can call) that matches no loaded
// recipe. Used by --dry-run.
func (r *Runner) unresolvedCalls(prog *parser.Program, t parser.TestDef) error {
	seen := map[string]bool{}
	var check func(steps []parser.Step) error
	check = func(steps []parser.Step) error {
		for _, s := range steps {
			switch st := s.(type) {
			case parser.RecipeCall:
				rec, _, stripped, ok := resolveCall(r.recipes, st)
				if !ok {
					if stripped != st.Name {
						return fmt.Errorf("line %d: unknown step %q (also tried %q) — not a built-in step and no recipe with that name is defined%s", st.Line, st.Name, stripped, r.missingUsesNote())
					}
					return fmt.Errorf("line %d: unknown step %q — not a built-in step and no recipe with that name is defined%s", st.Line, st.Name, r.missingUsesNote())
				}
				if !seen[rec.Name] {
					seen[rec.Name] = true
					if err := check(rec.Body); err != nil {
						return fmt.Errorf("in recipe %q: %w", rec.Name, err)
					}
				}
			case parser.ConditionalStep:
				if err := check(st.Then); err != nil {
					return err
				}
				if err := check(st.Else); err != nil {
					return err
				}
			case parser.LoopStep:
				if err := check(st.Body); err != nil {
					return err
				}
			case parser.RetryStep:
				if err := check(st.Body); err != nil {
					return err
				}
			case parser.DeviceStep:
				if err := check([]parser.Step{st.Step}); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, h := range prog.Hooks {
		if err := check(h.Body); err != nil {
			return err
		}
	}
	return check(t.Body)
}

// applyPerfBaseline fails a passing test whose measurements are clearly worse than the baseline.
func (r *Runner) applyPerfBaseline(res *TestResult) {
	b := r.opts.PerfBaseline
	if b == nil || !res.Passed || len(res.Perf) == 0 {
		return
	}
	tol := r.opts.PerfTolerance
	if tol <= 0 {
		tol = 20
	}
	gate := r.opts.PerfGate
	if gate == nil && r.deviceCtx != nil && !r.deviceCtx.IsPhysical {
		gate = perf.DefaultGatedVirtual // emulator or simulator: frame metrics are noise there
	}
	var problems []string
	for _, m := range res.Perf {
		if m.SpansRestart || (m.MemPeakMB == 0 && m.Frames == 0) {
			res.PerfSkipped++
			fmt.Printf("    \033[33m⚠\033[0m  %s: skipped, the window spans an app restart or has no memory/frame data\n", measurementLabel(m.Name))
			continue
		}
		base, ok := b.Lookup(r.opts.PerfKeyBase, res.File, res.TestName, m.Name)
		if !ok {
			res.PerfNew = append(res.PerfNew, perf.RelKey(r.opts.PerfKeyBase, res.File, res.TestName, m.Name))
			continue // a new measurement: nothing to compare with yet
		}
		for _, reg := range perf.CompareWith(base, m, perf.CompareOptions{TolerancePct: tol, Metrics: gate}) {
			problems = append(problems, fmt.Sprintf("%s: %s", measurementLabel(m.Name), reg))
		}
	}
	if len(problems) > 0 {
		res.Passed = false
		res.Error = fmt.Errorf("performance regression (tolerance %.0f%%): %s", tol, strings.Join(problems, "; "))
	}
}

// hasMeasuring reports whether a test body opens its own measuring window.
func hasMeasuring(steps []parser.Step) bool {
	for _, st := range steps {
		switch s := st.(type) {
		case parser.PerfStep:
			if s.Kind == parser.PerfStart {
				return true
			}
		case parser.TimedStep:
			if hasMeasuring([]parser.Step{s.Inner}) {
				return true
			}
		case parser.ConditionalStep:
			if hasMeasuring(s.Then) || hasMeasuring(s.Else) {
				return true
			}
		case parser.LoopStep:
			if hasMeasuring(s.Body) {
				return true
			}
		case parser.RetryStep:
			if hasMeasuring(s.Body) {
				return true
			}
		}
	}
	return false
}

// nameUnnamed gives a `start measuring` without a name the label "measurement", so its baseline key
// does not end in an empty name.
func nameUnnamed(ms []perf.Metrics) []perf.Metrics {
	for i := range ms {
		if ms[i].Name == "" {
			ms[i].Name = "measurement"
		}
	}
	return ms
}

// appPrivateFile reports whether remotePath is a file inside the private storage of the app: an absolute path under /data/user/<n>/<appID>/ or /data/data/<appID>/, with no "." or ".." part and no repeated separator.
// The path comes from the agent's reply and is read with run-as, so anything else is refused.
func appPrivateFile(appID, remotePath string) bool {
	if appID == "" || !strings.HasPrefix(remotePath, "/") || path.Clean(remotePath) != remotePath {
		return false
	}
	// path.Clean has removed any trailing separator, so a path that is a prefix plus nothing cannot get here
	if strings.HasPrefix(remotePath, "/data/data/"+appID+"/") {
		return true
	}
	rest, ok := strings.CutPrefix(remotePath, "/data/user/")
	if !ok {
		return false
	}
	user, rest, ok := strings.Cut(rest, "/")
	if !ok || user == "" || strings.Trim(user, "0123456789") != "" {
		return false
	}
	return strings.HasPrefix(rest, appID+"/")
}

// seedVars sets the variables a test starts with. The probe.yaml environment: entries come first, then the -e flags (which
// win over them, as they do for ${NAME}), so a data-driven row of the same name wins over both. A value that looks like a
// credential is masked in output like a ${ENV} value (FP-181).
func (r *Runner) seedVars(exec *Executor, rowVars map[string]string) {
	for _, layer := range []map[string]string{r.cfg.Env, r.opts.Env} {
		for k, v := range layer {
			exec.SetVar(k, v)
			sysdialog.NoteEnvValue(k, v)
		}
	}
	for k, v := range rowVars {
		exec.SetVar(k, v)
	}
}
