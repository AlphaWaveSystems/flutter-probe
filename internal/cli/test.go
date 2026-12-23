package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/alphawavesystems/flutter-probe/internal/perf"
	"github.com/alphawavesystems/flutter-probe/internal/userprefs"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/cloud"
	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/ios"
	"github.com/alphawavesystems/flutter-probe/internal/l10n"
	"github.com/alphawavesystems/flutter-probe/internal/locale"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	htmlreport "github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
	"github.com/alphawavesystems/flutter-probe/internal/visual"
	"github.com/spf13/cobra"
)

// errTestFailed signals to cobra that one or more tests failed. The runner
// has already printed the failures; this just causes a non-zero exit code
// while letting deferred cleanup (iproxy, ADB forward, idevicesyslog) run.
var errTestFailed = errors.New("one or more tests failed")

var testCmd = &cobra.Command{
	Use:   "test [file|dir]...",
	Short: "Run .probe test files against the connected Flutter app",
	Long: `Run ProbeScript (.probe) test files against a running Flutter app.

Tests are executed via WebSocket connection to the on-device ProbeAgent. The CLI
handles device discovery, port forwarding, token authentication, and test
orchestration automatically.

Connection settings, timeouts, and recording options can be configured via CLI
flags (override everything), probe.yaml (project defaults), or built-in defaults.
Resolution order: CLI flag > probe.yaml > built-in default.`,
	Example: `  probe test                                # run all tests in ./tests/
  probe test tests/login.probe              # run one file
  probe test --include-tags smoke           # run tests tagged @smoke (--tag is the same)
  probe test --exclude-tags wip,slow        # skip tests tagged @wip or @slow
  probe test --format junit -o results.xml  # JUnit output
  probe test --port 9999                    # custom agent port
  probe test --token-timeout 60s            # longer token wait (slow CI)
  probe test --dial-timeout 45s             # longer connection timeout`,
	// errTestFailed (returned on failed tests) carries no useful message — the
	// runner already printed per-test failures. Silence cobra's default "Error: ..."
	// output to avoid a duplicate trailing line for that one case — but every
	// other error runTests can return (token read, connect, handshake, etc.)
	// carries a real, otherwise-unreported message, so runTestsAndReportError
	// explicitly prints anything that isn't errTestFailed. Without this,
	// SilenceErrors:true suppressed those messages entirely: `probe test`
	// could fail with zero diagnostic output beyond whatever progress lines
	// were printed before the failure (found while verifying PT-01/PT-07).
	SilenceErrors: true,
	RunE:          runTestsAndReportError,
}

// runTestsAndReportError wraps runTests so that any error other than
// errTestFailed (which the runner has already reported in detail) is printed
// before being returned — see the SilenceErrors comment above.
func runTestsAndReportError(cmd *cobra.Command, args []string) error {
	var err error
	if refused := refuseWatch(cmd); refused != nil {
		err = refused
	} else {
		err = runTests(cmd, args)
	}
	reportIfNotTestFailure(cmd.ErrOrStderr(), err)
	return err
}

// errWatchNotImplemented is what `probe test --watch` ends with. The flag was registered and documented ("re-run
// tests automatically on file changes") but nothing ever read it, so a run with it behaved as a plain single run.
var errWatchNotImplemented = errors.New("--watch is not implemented: probe test runs once and exits. " +
	"Start the command again from a file watcher of your own, or run the file from Studio")

// refuseWatch returns errWatchNotImplemented when --watch (-w) was given, before anything touches a device.
func refuseWatch(cmd *cobra.Command) error {
	if w, _ := cmd.Flags().GetBool("watch"); w {
		return errWatchNotImplemented
	}
	return nil
}

// reportIfNotTestFailure prints err to w, unless it's nil or errTestFailed
// (whose message is a placeholder — the runner already reported the actual
// per-test failures in detail, so printing it again would just add a
// redundant, uninformative trailing line).
func reportIfNotTestFailure(w io.Writer, err error) {
	if err != nil && !errors.Is(err, errTestFailed) {
		fmt.Fprintln(w, "Error:", err)
	}
}

func init() {
	f := testCmd.Flags()

	// Test selection & output
	registerTagFlags(f)
	f.BoolP("watch", "w", false, "not implemented: probe test refuses it (it used to be accepted and ignored)")
	_ = f.MarkHidden("watch")
	registerTestOutputDirFlag(f)
	f.String("shard", "", `run a subset of test files, format: N/M (e.g. "1/3" runs shard 1 of 3)`)
	f.Int("shard-split", 0, "split the suite over N running devices: each test FILE goes to exactly one device (round-robin in collection order, so 6 files over 2 devices are 3 and 3); ${PROBE_SHARD_INDEX} is the device's number 1..N. Like Maestro's --shard-split. Name the devices with --devices a,b (or --device a,b); otherwise the first N connected ones are used")
	f.Int("shard-all", 0, "run the whole suite on each of N running devices (same file order on every device; ${PROBE_SHARD_INDEX} is the device's number 1..N; report entries carry a \"shard\" number and a -shardN classname suffix in JUnit). Like Maestro's --shard-all. Devices are chosen as for --shard-split")
	f.String("shard-root", "", "directory a shard's file keys are taken relative to (default: the --config directory, or PROBE_SHARD_ROOT); give the same one in every shard job")
	f.String("format", "terminal", "output format: terminal | junit | json | html | html-detailed (html is one self-contained file with the screenshots of failed tests inside it; html-detailed adds every test's step list and all screenshots; write it with -o)")
	f.String("test-suite-name", "", "with --format junit: put every test into ONE <testsuite> of this name (and name the <testsuites> root the same), like Maestro's --test-suite-name; each testcase keeps its file in classname and file. Default: one suite per test file")
	f.Bool("junit-attempts", false, "with --format junit: write one testcase per attempt of a test that was re-run (retry_failed_tests), failed attempts as failure/error, so flaky tests are visible to tools that track them; off by default because it adds failed cases to a run that finally passed")
	f.Bool("junit-artifacts", false, "with --format junit: list the artifacts of each test (screenshots, the diff image of a failed compare screenshot, videos) as \"artifact: <path>\" lines in its <system-out>, relative to the report file's directory when it is written with -o, otherwise to the working directory; a path outside that directory is written as its file name only; at most 50 per test")
	f.String("junit-suffix", "", "with --format junit: text appended to every classname (for example -ios), so the same test on several devices has distinct identities")
	f.String("junit-label", "", "with --format junit: written as the run_label property of every suite")
	f.StringArray("property", nil, "key=value written to the report of the run: a suite property in --format junit, \"properties\" in --format json (repeatable; key of letters, digits, _ . -; at most 32 properties, value up to 1 KB; values are masked like other printed text)")
	f.StringP("output", "o", "", "write report to file instead of stdout")
	f.Bool("stream", false, "with --format json, emit one ndjson event per test as it completes (in addition to the final report)")
	f.String("screenshot-source", "", "what screenshots show: auto (default; the device's whole screen on a local simulator or emulator, the Flutter surface elsewhere), device, or app (the Flutter surface only); also defaults.screenshot_source")
	f.Bool("redact-screenshots", false, "the take screenshot step saves its picture with the ai.redact regions of probe.yaml blacked out, for a picture that is handed to an AI session (the MCP take_screenshot tool uses it): the picture is then the Flutter surface only, whatever --screenshot-source says (device is refused), and a rule that cannot be resolved fails the step and saves no picture. Without ai.redact rules it changes nothing")
	f.Bool("close-keyboard-before-action", false, "close the on-screen keyboard first when a tap, long press, double tap or type-into target lies under it (also defaults.close_keyboard_before_action in probe.yaml); off, such a step fails and says the target is under the keyboard")
	f.Bool("match-whole", false, "match text selectors against the whole text of a widget instead of part of it, like Maestro (also defaults.match: whole in probe.yaml); a step can say `exact \"...\"` or `regex \"...\"` itself")
	f.Bool("match-loose", false, "match text selectors loosely: fold case, accents, typographic apostrophes/dashes and whitespace (also defaults.match: loose in probe.yaml)")
	f.Duration("implicit-wait", 0, "retry tap/type/see steps whose target is not on screen yet for up to this long before failing (Maestro-style implicit waiting); 0 uses probe.yaml defaults.implicit_wait, default off")
	f.String("locale", "", `run the app in this language (BCP-47, e.g. "de", "pt-BR", "ar"; "system" = device default). Android 13+ and iOS simulators; the device language itself is unchanged`)
	f.String("locales", "", `run the whole suite once per language (comma-separated, e.g. "de,ja,ar"), each in its own run; -o report files get the tag in their name`)
	f.StringArrayP("env", "e", nil, "set NAME=VALUE for ${NAME} in steps (repeatable); wins over the shell's environment and probe.yaml environment:. Note: a value on the command line is visible in the process list, so pass a secret through the shell environment instead")
	f.Duration("test-timeout", 0, "wall-clock limit per test attempt (also defaults.test_timeout): a test that runs past it fails with \"test exceeded <limit>\" and the run goes on. 0 turns it off. Each retry and each data-driven row gets its own limit")
	f.Bool("clear-data-before-each-test", false, "wipe the app's data and relaunch before every test, so each starts from a clean state (also defaults.clear_data_before_each_test). Asked once per run: --yes, or \"probe prefs set clear-data-without-asking on\" on a simulator or emulator, answers it")
	f.Int("retry-failed", 0, "re-run a failing test up to N extra times before reporting it failed (also defaults.retry_failed_tests); a pass on a retry is reported with its attempt count")
	f.String("perf-baseline", "", "compare every `start measuring` window with this baseline file; a test whose memory/CPU/frames/data got worse than the tolerance fails (create it with --perf-update-baseline)")
	f.Float64("perf-tolerance", 20, "percent a measured number may exceed its baseline by before it counts as a regression (small absolute changes are ignored)")
	f.String("perf-metrics", "", "metrics a baseline comparison fails on, comma separated, or `all` (default: memory,cpu,slow_frames,frame_time,data on physical devices and memory,cpu,data on emulators and simulators; cpu only for windows of 5 s or more). memory_growth, cpu_peak and frame_max are single-sample extremes that differ a lot between runs of the same build, so they are recorded but not gated unless listed here")
	f.String("perf-ignore", "", "metrics to leave out of the baseline comparison, comma separated (applied after --perf-metrics)")
	f.String("perf-key-base", "", "directory the baseline keys' file paths are relative to (default: the current directory), so the same tests give the same keys from another checkout")
	f.Bool("perf-update-baseline", false, "write this run's measurements of passing tests to the --perf-baseline file (default perf-baseline.json) instead of comparing")
	f.String("perf-history", "", "append this run's measurements to this JSON-lines file for `probe perf trend` (default <reports>/perf-history.jsonl)")
	f.Bool("no-perf-history", false, "do not record measurements in the history file")
	f.Bool("upload-report", false, "upload the scrubbed JSON report to the hosted service (Probe Cloud, preview) after the run; needs a license with the probe_cloud plan (also hosted.upload_report in probe.yaml). Never fails the run")
	f.String("upload-label", "", "label for this upload (also hosted.label): a suite, shard or matrix leg such as shard-2-of-4; two uploads of one CI job must differ in it")
	f.Bool("upload-dry-run", false, "print the exact payload --upload-report would send (after scrubbing) and send nothing; needs no license")
	f.Bool("record", false, "record each test step by step (screenshots, widget trees and HTTP exchanges through the app client); recordings stay on this machine and are never uploaded")
	f.String("record-dir", "", "recording base directory (default: recordings under reports_folder, usually reports/recordings)")
	f.Bool("upload-local", false, "upload this run as a local run (Probe Cloud, preview): git facts instead of CI facts; unverified evidence, shown beside the CI result, that never counts toward a pull request's verdict. Opt-in: needs a probe_cloud license and a team that enabled local uploads. Never implied by --upload-report, and hosted.upload_report does not apply to it")
	f.Bool("measure-all", false, "measure every test: open a performance window named after the test around its body (memory, CPU, frames, network), so an existing suite gets baselines with no script edits; also perf.measure_all in probe.yaml. Tests that use `start measuring` themselves are left alone")
	f.String("contracts-out", "", "write a Pact v3 contract per provider (one JSON file each) into DIR from the app's non-mocked HTTP exchanges in the tests that passed; credentials are redacted, response values are synthetic examples checked by type (exact only where a test compared them with json \"path\" equals). Feed the files to the pact-broker CLI or a provider verifier")
	f.Bool("crash-evidence", false, "when a step loses its connection and the app died (Android, iOS simulator), print why (exit reason and crash text, masked) for the failed test; also defaults.crash_evidence")
	f.Bool("no-grant-on-clear", false, "after `clear app data`, keep runtime permissions revoked even with --yes (to test first-run permission dialogs); applies to parallel and composite runs too")
	f.Bool("fail-on-warning", false, "treat agent warnings (a tap that did nothing, press enter with no focus, go back at the root) as step failures")
	f.Bool("dry-run", false, "parse and validate .probe files without executing against a device")

	// Device selection
	f.String("device", "", "target device serial or UDID (default: first available)")
	f.Bool("parallel", false, "run tests in parallel across all connected devices")
	f.String("devices", "", "comma-separated device serials for parallel execution")

	// Per-step timeout
	f.Duration("timeout", 0, "per-step timeout; 0 uses probe.yaml or default 30s")

	// Agent connection
	f.String("host", "", "ProbeAgent host IP (default: 127.0.0.1; use device IP for WiFi testing)")
	f.Int("port", 0, "ProbeAgent WebSocket port (default: 48686)")
	f.Int("agent-port", 0, "alias for --port (same name probe studio uses); on Android it is the host port of the forward. An iOS app takes its port when it is built (--dart-define=PROBE_PORT=<n>; else it starts at 48686 and moves up when that is taken): on a single-device run a port set here that the app does not listen on is an error (the flag cannot move the app); with --devices and after a restart of the app the CLI follows the port the app wrote")
	f.Duration("dial-timeout", 0, "max time to establish WebSocket connection (default: 30s)")
	f.String("token", "", "ProbeAgent auth token (skip auto-detection; use with --host for WiFi testing)")
	f.Duration("token-timeout", 0, "max time to wait for agent auth token on startup (default: 30s)")
	f.Duration("reconnect-delay", 0, "delay after app restart before reconnecting WebSocket (default: 2s)")
	f.Int("driver-port", 0, "loopback port of the iOS system-dialog driver, 1024-65535 (default: derived from the simulator UDID; or agent.driver_port in probe.yaml)")
	f.Duration("launch-timeout", 0, "max time for `restart the app`/`clear app data` to force-stop, relaunch, and reconnect — raise this for apps with an expensive cold-launch path (default: 120s)")

	// Tool paths
	f.String("adb", "", "path to adb binary (overrides probe.yaml and PATH)")
	f.String("flutter", "", "path to flutter binary (overrides probe.yaml and PATH)")

	// Flutter web run
	f.String("web-dir", "", "run the tests in a headless Chrome against this Flutter web build (flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn); the CLI serves it on 127.0.0.1 and no device is used (also web.dir in probe.yaml)")
	f.String("window-size", "", "with --web-dir: the size of the page, WIDTHxHEIGHT in pixels (default 1280x800; overrides web.window_size in probe.yaml). Screenshots have this size")
	f.String("chrome", "", "with --web-dir: the Google Chrome to run (overrides PROBE_CHROME, web.chrome_path in probe.yaml and the installed Chrome; nothing is downloaded)")

	// Destructive operations
	f.BoolP("yes", "y", false, "auto-confirm destructive operations (clear app data, permissions)")

	registerAnalyzeFlags(testCmd)

	// Optional AI triage (advisory, after results are final; never affects the run)
	f.Bool("ai-triage", false, "after the run, ask the configured ai: model to explain failures (advisory; needs ai: in probe.yaml; never changes results or the exit code)")
	f.Bool("ai-heal", false, "after the run, ask the configured ai: model to propose a replacement selector for each selector step that ran into its timeout, in the JSON report (advisory; needs ai: in probe.yaml; never applied; never changes results or the exit code)")

	// Permission pre-grant
	f.StringSlice("grant", nil, "pre-grant OS permissions before the first test, e.g. --grant notifications,camera,location (Android: adb pm grant; iOS simulator: simctl privacy; iOS notifications: taps Allow on the system alert, needs Xcode)")

	// App installation
	f.String("app-path", "", "path to .apk or .app bundle to install before testing")

	// Video recording
	f.Bool("video", false, "enable video recording (overrides probe.yaml)")
	f.Bool("no-video", false, "disable video recording (overrides probe.yaml)")
	f.String("video-resolution", "", `Android screenrecord resolution, e.g. "720x1280" (default: "720x1280")`)
	f.Int("video-framerate", 0, "FPS for screencap-based video stitching (default: 2)")

	// Visual regression
	f.Float64("visual-threshold", 0, "max allowed pixel diff percentage, e.g. 0.5 (default: 0.5)")
	f.Int("visual-pixel-delta", 0, "per-pixel color distance threshold 0–255 (default: 8)")
	f.Bool("visual-require-baseline", false, "fail a `compare screenshot` whose baseline image does not exist, instead of saving the screenshot as the baseline and passing (also visual.require_baseline in probe.yaml)")

	// Cloud integration
	f.Bool("cloud", false, "not implemented: probe test refuses it (it used to be accepted and ignored; a configured cloud token and URL upload the results)")
	_ = f.MarkHidden("cloud")
	f.String("cloud-token", "", "API key for FlutterProbe Cloud authentication")
	f.String("cloud-url", "", "cloud API base URL (must be set via this flag or cloud.url in probe.yaml)")

	// Cloud device farm providers
	f.String("cloud-provider", "", "cloud device farm provider (browserstack, aws, saucelabs, lambdatest, firebase [deprecated by its vendor]); all are implemented but not yet verified on a live account, and every one needs a relay service (see https://flutterprobe.dev/tools/cloud-farms/)")
	f.String("cloud-app", "", "path to app binary (.apk/.ipa) to upload to cloud provider")
	f.String("cloud-device", "", "target device name on the cloud provider")
	f.String("cloud-key", "", "cloud provider API key or username (or set PROBE_CLOUD_KEY, which keeps it out of the process list and shell history)")
	f.String("cloud-secret", "", "cloud provider API secret or access key (or set PROBE_CLOUD_SECRET, which keeps it out of the process list and shell history)")

	// x402 pay-per-use
	f.String("pay", "", `experimental: payment method for uploads to a cloud endpoint you configure (no hosted service is provided yet)`)
	_ = f.MarkHidden("pay")

	// Relay mode
	f.Bool("relay", false, "force enable relay mode for cloud device farm testing")
	f.Bool("no-relay", false, "force disable relay mode (use direct port forwarding)")
	f.String("relay-url", "", "reuse an existing relay session (WebSocket URL) — skips relay creation")
	f.String("relay-token", "", "CLI auth token for the existing relay session (used with --relay-url; or set PROBE_RELAY_CLI_TOKEN, which keeps it out of the process list and shell history)")
	f.String("relay-session-id", "", "existing relay session ID for status polling and cleanup")

	// Animation control
	f.Bool("smooth", false, "make the run nice to watch: a visible tap press, text typed a few characters at a time, animated scrolls (slower; also defaults.smooth)")
	f.Bool("disable-animations", false, "disable Flutter animations by setting a tiny timeDilation (0.001; speeds up tests)")

	// Composite test device aliases
	f.StringArray("composite-device", nil, compositeDeviceUsage())
}

// resolveDeviceAppID returns the application ID a single-device run uses on the device. Flutter's camelCase bundle ID
// has a snake_case Android form (see runner.ResolveAppID), and the converted form is used only when it is the installed
// one. The ID as written is kept when it is installed, and when neither form is, so a run that works today keeps its ID.
// iOS keeps the bundle ID as written, and installed is not asked about it.
// applyTestTimeout sets the per-test limit from --test-timeout when the flag is given, which wins over defaults.test_timeout from the
// file. Either way the value is checked before the run starts, so a bad limit is an error, not a run that ignores it.
func applyTestTimeout(cmd *cobra.Command, cfg *config.Config) error {
	if cmd.Flags().Changed("test-timeout") {
		d, _ := cmd.Flags().GetDuration("test-timeout")
		cfg.Defaults.TestTimeout = d
	}
	return runner.ValidateTestTimeout(cfg.Defaults.TestTimeout)
}

func resolveDeviceAppID(written string, platform device.Platform, installed func(id string) bool) string {
	converted := runner.ResolveAppID(written, platform)
	if converted == written || installed(written) {
		return written
	}
	if installed(converted) {
		return converted
	}
	return written
}

// singleDeviceContext builds the device context of a single-device run, which the platform-level operations (restart,
// clear data, permissions) and the settings steps read. NewDeviceContext asks whether the device is physical, and a physical
// device takes the HTTP fallback. A platform the run does not know counts as physical, so no emulator-only step runs on it.
func singleDeviceContext(ctx context.Context, dm *device.Manager, cfg *config.Config, platform device.Platform, serial, agentHost string, autoYes, noGrantOnClear bool, confirm runner.ConfirmFunc) *runner.DeviceContext {
	return runner.NewConfiguredDeviceContext(ctx, dm, cfg, platform, serial, runner.ConnFacts{
		AgentHost: agentHost, AllowClearData: autoYes, NoGrantOnClear: noGrantOnClear, Confirm: confirm,
	})
}

// localeDeviceContext builds the device context of the --locale step: the app's language is set through it, and the app is
// relaunched through it. NewDeviceContext asks whether the device is physical, so SetLanguage refuses a physical iPhone.
func localeDeviceContext(ctx context.Context, dm *device.Manager, cfg *config.Config, platform device.Platform, serial string) *runner.DeviceContext {
	lc := runner.NewDeviceContext(ctx, dm, platform, serial)
	lc.AppID = cfg.Project.App
	lc.LaunchArgs = cfg.Project.LaunchArguments
	lc.RestartDelay = cfg.Device.RestartDelay
	return lc
}

// buildCompositeRunnerFn is buildCompositeRunner. It is a variable so a test can see the clear gate a composite run is given.
var buildCompositeRunnerFn = buildCompositeRunner

// errCloudNotImplemented is what `probe test --cloud` ends with. The flag was registered with the help text "upload
// test results to FlutterProbe Cloud after run" but nothing read it: the upload is decided by a configured cloud token
// and URL (--cloud-token, --cloud-url or cloud.token, cloud.url), never by this flag.
var errCloudNotImplemented = errors.New("--cloud is not implemented: it never started an upload. " +
	"Results are uploaded when a cloud token and URL are configured (--cloud-token and --cloud-url, or cloud.token and cloud.url in probe.yaml)")

// refuseCloudFlag returns errCloudNotImplemented when --cloud was given, before anything touches a device.
func refuseCloudFlag(cmd *cobra.Command) error {
	if on, _ := cmd.Flags().GetBool("cloud"); on {
		return errCloudNotImplemented
	}
	return nil
}

// smoothContext marks ctx smooth for --smooth or defaults.smooth: the mark travels with the run's context, so every client of
// the run sends it (see probelink.WithSmooth).
func smoothContext(ctx context.Context, cmd *cobra.Command, cfg *config.Config) context.Context {
	if flag, _ := cmd.Flags().GetBool("smooth"); flag || cfg.Defaults.Smooth {
		return probelink.WithSmooth(ctx)
	}
	return ctx
}

func runTests(cmd *cobra.Command, args []string) (retErr error) {
	if err := refuseCloudFlag(cmd); err != nil {
		return err
	}
	// probe_version in probe.yaml must be met by the running CLI before anything starts (see checkProbeVersion).
	pinCfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	if err := checkProbeVersion(pinCfg, Version); err != nil {
		return err
	}
	// A web run has one browser and no device: the options that mean a device, several devices or a farm are refused before anything starts.
	webDir := webRunDir(cmd, pinCfg)
	if err := refuseWebCombinations(cmd, pinCfg, webDir); err != nil {
		return err
	}
	// A bad --property is refused before anything starts; the message never repeats the value.
	if _, err := runPropertiesFromFlags(cmd); err != nil {
		return UsageError{err}
	}
	// The run line names the agent that answered the handshake, so it is printed once, after the first success.
	var runAgentVersion string
	var announced sync.Once
	announceRun := func(agentVersion string) {
		announced.Do(func() {
			runAgentVersion = agentVersion
			fmt.Fprintln(os.Stderr, probeLine(Version, agentVersion))
		})
	}
	if multi, _ := cmd.Flags().GetString("locales"); strings.TrimSpace(multi) != "" {
		return runLocaleMatrix(cmd, multi)
	}
	// Cancel the run on Ctrl-C / SIGTERM so deferred cleanup (iproxy, ADB
	// forwards, idevicesyslog) actually runs. A second signal force-exits in
	// case shutdown stalls; the user shouldn't have to wait for a hung test.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	// Read the channel now: ctx is assigned again below (smoothContext), and the goroutine must not read the variable while it is.
	interrupted := ctx.Done()
	go func() {
		select {
		case <-interrupted:
			return
		case <-sigCh:
			fmt.Fprintln(os.Stderr, "\n  ⚠  interrupt received — shutting down (press Ctrl-C again to force exit)")
			cancel()
		}
		// Second signal — force exit. Defers won't run on os.Exit, but at
		// this point the user has explicitly asked us to bail immediately.
		<-sigCh
		fmt.Fprintln(os.Stderr, "  ⚠  forced exit")
		runForcedExitCleanup() // os.Exit skips the defers: a web run's browser and temporary profile are ended here
		os.Exit(130)
	}()

	// Load config (respects --config flag for platform-specific configs)
	cfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	ctx = smoothContext(ctx, cmd, cfg)

	// A local run and a CI upload are different uploads: refuse the two together before any test runs.
	if err := uploadFlagsError(cmd); err != nil {
		return err
	}

	if err := applyTestOutputDir(cmd, cfg); err != nil {
		return err
	}

	verbose, _ := cmd.Flags().GetBool("verbose")
	format, _ := cmd.Flags().GetString("format")
	outFile, _ := cmd.Flags().GetString("output")

	// Validate --format value early
	if _, err := runner.ParseFormat(format); err != nil {
		return err
	}

	// When structured output (json, junit) goes to stdout (no -o file),
	// route all status messages to stderr so the output stays parseable.
	statusW := os.Stdout
	if outFile == "" && runner.Format(format).IsStructured() {
		statusW = os.Stderr
	}
	reportsBase := cfg.Reports // from probe.yaml reports_folder (default: "reports")
	var recording *runRecording
	var newRecorder func(string) runner.StepRecorder
	if enabled, _ := cmd.Flags().GetBool("record"); enabled {
		base, _ := cmd.Flags().GetString("record-dir")
		if base == "" {
			base = filepath.Join(reportsBase, "recordings")
		}
		recording = newRunRecording(base)
		newRecorder = recording.NewDevice
		defer recording.printFinish(statusW)
	}
	timeout, _ := cmd.Flags().GetDuration("timeout")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	deviceSerial, _ := cmd.Flags().GetString("device")
	adbPath, _ := cmd.Flags().GetString("adb")
	flutterPath, _ := cmd.Flags().GetString("flutter")
	autoYes, _ := cmd.Flags().GetBool("yes")
	noGrantOnClear, _ := cmd.Flags().GetBool("no-grant-on-clear")
	grantPerms, _ := cmd.Flags().GetStringSlice("grant")
	for i, g := range grantPerms {
		grantPerms[i] = strings.ToLower(strings.TrimSpace(g))
		if !device.ValidPermissionName(grantPerms[i]) {
			return fmt.Errorf("--grant: unknown permission %q — known: notifications, camera, location, microphone, photos, storage, contacts, phone, calendar, sms, bluetooth", g)
		}
	}
	appPath, _ := cmd.Flags().GetString("app-path")
	videoFlag, _ := cmd.Flags().GetBool("video")
	noVideoFlag, _ := cmd.Flags().GetBool("no-video")

	// Agent connection overrides: CLI flag > probe.yaml (already loaded)
	agentHost, _ := cmd.Flags().GetString("host")
	agentToken, _ := cmd.Flags().GetString("token")
	agentPort, agentPortExplicit := agentPortFromFlags(cmd, cfg.Agent.PortSet)
	dialTimeout, _ := cmd.Flags().GetDuration("dial-timeout")
	tokenTimeout, _ := cmd.Flags().GetDuration("token-timeout")
	reconnectDelay, _ := cmd.Flags().GetDuration("reconnect-delay")
	launchTimeout, _ := cmd.Flags().GetDuration("launch-timeout")
	driverPort, _ := cmd.Flags().GetInt("driver-port")

	// Video overrides
	videoResolution, _ := cmd.Flags().GetString("video-resolution")
	videoFramerate, _ := cmd.Flags().GetInt("video-framerate")

	// Visual regression overrides
	visualThreshold, _ := cmd.Flags().GetFloat64("visual-threshold")
	visualPixelDelta, _ := cmd.Flags().GetInt("visual-pixel-delta")

	// Agent warnings (e.g. a tap whose target is covered by another widget) are
	// successful calls the user should still hear about (FP-19).
	probelink.SetWarningHandler(agentWarningHandler(statusW))
	failOnWarning, _ := cmd.Flags().GetBool("fail-on-warning")
	probelink.SetStrictWarnings(failOnWarning)

	// Apply CLI overrides to config
	if agentPort != 0 {
		cfg.Agent.Port = agentPort
	}
	if dialTimeout != 0 {
		cfg.Agent.DialTimeout = dialTimeout
	}
	if tokenTimeout != 0 {
		cfg.Agent.TokenReadTimeout = tokenTimeout
	}
	if reconnectDelay != 0 {
		cfg.Agent.ReconnectDelay = reconnectDelay
	}
	if launchTimeout != 0 {
		cfg.Agent.LaunchTimeout = launchTimeout
	}
	if driverPort != 0 {
		cfg.Agent.DriverPort = driverPort
	}
	if err := sysdialog.ValidatePort(cfg.Agent.DriverPort); err != nil {
		return err
	}
	if videoResolution != "" {
		cfg.Video.Resolution = videoResolution
	}
	if videoFramerate != 0 {
		cfg.Video.Framerate = videoFramerate
	}
	if visualThreshold != 0 {
		cfg.Visual.Threshold = visualThreshold
	}
	if visualPixelDelta != 0 {
		cfg.Visual.PixelDelta = visualPixelDelta
	}
	if v, _ := cmd.Flags().GetBool("visual-require-baseline"); v {
		cfg.Visual.RequireBaseline = true
	}

	if err := applyTestTimeout(cmd, cfg); err != nil {
		return err
	}
	if cmd.Flags().Changed("clear-data-before-each-test") {
		cfg.Defaults.ClearDataBeforeEachTest, _ = cmd.Flags().GetBool("clear-data-before-each-test")
	}
	if n, _ := cmd.Flags().GetInt("retry-failed"); n > 0 {
		cfg.Defaults.RetryFailedTests = n
	}
	if err := applyRunSettings(cmd, cfg); err != nil {
		return err
	}
	if ce, _ := cmd.Flags().GetBool("crash-evidence"); ce {
		cfg.Defaults.CrashEvidence = true
	}
	if iw, _ := cmd.Flags().GetDuration("implicit-wait"); iw > 0 {
		cfg.Defaults.ImplicitWait = iw
	}

	// Per-step timeout: CLI flag > probe.yaml
	if timeout == 0 {
		timeout = cfg.Defaults.Timeout
	}

	runEnv, shardIndex, err := testEnvOptions(cmd)
	if err != nil {
		return err
	}
	plan, err := shardPlanFromFlags(cmd)
	if err != nil {
		return err
	}
	shardCount := 0
	if s, _ := cmd.Flags().GetString("shard"); s != "" {
		_, shardCount, _ = runner.ParseShard(s) // the error, if any, is reported by testEnvOptions above
	}

	// Collect test files
	searchPaths := args
	if len(searchPaths) == 0 {
		searchPaths = []string{"tests"}
	}
	filePlan, err := planTestFiles(cfg, searchPaths)
	if err != nil {
		return fmt.Errorf("collecting test files: %w", err)
	}
	files := filePlan.Files
	for _, w := range filePlan.Warnings {
		statusWarn(statusW, "%s", w)
	}
	if len(files) == 0 {
		fmt.Fprintln(statusW, msgNoProbeFiles)
		return nil
	}

	// A JUnit run whose local agent connection fails at startup still writes its report (one <error> per
	// planned file, carrying the connect error), so CI has a file to publish. The exit status is unchanged.
	var connectFailed bool
	defer func() {
		if retErr == nil || !connectFailed || format != string(runner.FormatJUnit) {
			return
		}
		if err := writeConnectFailureReport(cmd, files, outFile, verbose, retErr); err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "Error: writing JUnit report:", err)
		}
	}()

	// Fail fast, before any device connection, if a test uses "with ai" but
	// no AI provider is configured. Never a silent no-op or implicit cloud call.
	if err := validateAIConfig(files, cfg); err != nil {
		return err
	}
	analyze, analyzeSteps, err := analyzeRequested(cmd)
	if err != nil {
		return err
	}
	if analyze && !dryRun {
		if err := validateAnalyzeConfig(cfg); err != nil {
			return err
		}
	}

	// l10n "key": load the ARB catalog and fail before any device work when a key
	// does not resolve for the languages this run uses.
	if cfg.L10n.Dir != "" {
		cat, lerr := l10n.Load(cfg.L10n.Dir)
		if lerr != nil {
			return fmt.Errorf("l10n.dir %s: %w", cfg.L10n.Dir, lerr)
		}
		runner.SetL10n(cat, cfg.L10n.Default)
	}
	runLang, _ := cmd.Flags().GetString("locale")
	if strings.TrimSpace(runLang) != "" {
		if t, perr := locale.Parse(runLang); perr == nil && !t.System {
			runner.SetL10nLanguage(t.BCP47)
		}
	}
	if err := runner.ValidateL10n(files, strings.TrimSpace(runLang)); err != nil {
		return err
	}

	// Shard filtering: --shard "1/3" runs a deterministic subset of files
	shardStr, _ := cmd.Flags().GetString("shard")
	if shardStr != "" {
		shardIdx, shardTotal, err := runner.ParseShard(shardStr)
		if err != nil {
			return err
		}
		base, err := shardBase(cmd)
		if err != nil {
			return err
		}
		files = runner.ShardFiles(files, base, shardIdx, shardTotal)
		if filePlan.Ordered > 0 {
			statusWarn(statusW, "tests.execution_order is not kept with --shard: a shard runs its files in name order")
			filePlan.Ordered = 0
		}
		if len(files) == 0 {
			fmt.Fprintf(statusW, "  Shard %s: no files assigned to this shard\n", shardStr)
			return nil
		}
		fmt.Fprintf(statusW, "  Shard %s: running %d files\n", shardStr, len(files))
		if verbose {
			for _, f := range files {
				_, outside := runner.ShardKey(f, base)
				fmt.Fprintf(statusW, "    %s\n", f)
				if outside {
					fmt.Fprintf(statusW, "      note: outside the repository and the shard root, so its shard uses its absolute path: %s\n", filepath.Base(f))
				}
			}
		}
	}

	// Parallel mode: --parallel [--devices serial1,serial2]
	parallelMode, _ := cmd.Flags().GetBool("parallel")
	devicesStr, _ := cmd.Flags().GetString("devices")
	if devicesStr != "" {
		parallelMode = true // --devices implies --parallel
	}
	if plan.active() {
		parallelMode = true // --shard-split/--shard-all run on N devices through the parallel machinery
	}

	// Cloud device farm provider flags
	cloudProvider, _ := cmd.Flags().GetString("cloud-provider")
	cloudApp, _ := cmd.Flags().GetString("cloud-app")
	cloudDevice, _ := cmd.Flags().GetString("cloud-device")
	cloudKey := secretFlag(cmd, "cloud-key")
	cloudSecret := secretFlag(cmd, "cloud-secret")

	// Apply CLI overrides for cloud provider config
	if cloudProvider == "" {
		cloudProvider = cfg.Cloud.Provider
	}
	if cloudApp == "" {
		cloudApp = cfg.Cloud.App
	}

	// ── Parallel mode: distribute files across multiple devices ──
	if parallelMode && !dryRun && cloudProvider == "" {
		if filePlan.Ordered > 0 {
			statusWarn(statusW, "tests.execution_order is not kept with --parallel: the files are spread over the devices")
		}
		toolPaths, err := runToolPaths(cfg, adbPath, flutterPath, true)
		if err != nil {
			return err
		}
		dm := device.NewManagerWithPaths(toolPaths)

		// Discover or parse devices
		var deviceRuns []runner.DeviceRun
		connected, err := listDevices(ctx, dm)
		if err != nil {
			return fmt.Errorf("list devices: %w", err)
		}
		deviceFlag, _ := cmd.Flags().GetString("device")
		if plan.active() {
			lanes, idle, err := shardLanes(plan, connected, devicesStr, deviceFlag, cfg.Project.App, files)
			if err != nil {
				return err
			}
			for _, id := range idle {
				fmt.Fprintf(statusW, "  %s %d: %d files for %d devices, so %s gets none and is not used\n", plan.Mode, plan.N, len(files), plan.N, id)
			}
			deviceRuns = lanes
		} else if devicesStr != "" {
			runs, err := devicesFlagRuns(devicesStr, cfg.Project.App, connected)
			if err != nil {
				return err
			}
			deviceRuns = runs
		} else {
			// Auto-discover all connected devices
			if len(connected) < 2 {
				return fmt.Errorf("parallel mode requires 2+ connected devices (found %d)", len(connected))
			}
			for _, d := range connected {
				deviceRuns = append(deviceRuns, runner.DeviceRun{
					DeviceID:   d.ID,
					DeviceName: d.Name,
					Platform:   d.Platform,
					AppID:      runner.ResolveAppID(cfg.Project.App, d.Platform),
				})
			}
		}

		if err := onePlatformError(deviceRuns, devicesStr != ""); err != nil {
			return err
		}

		// Distribute files across devices
		portBase := cfg.Agent.Port
		if portBase == 0 {
			portBase = 48686
		}
		fileBuckets := runner.DistributeFiles(files, len(deviceRuns))
		if plan.active() {
			fileBuckets = nil // the lanes already hold their files (shardLanes)
		}
		// Assign host ports: Android devices get unique ports via adb forward,
		// iOS simulators connect directly on portBase (each sim has its own loopback)
		androidIdx := 0
		takenPorts := map[int]bool{}
		autoPort := agentPortIsDefault(portBase)
		for i := range deviceRuns {
			if fileBuckets != nil {
				deviceRuns[i].Files = fileBuckets[i]
			}
			if deviceRuns[i].Platform == device.PlatformAndroid {
				if autoPort {
					// FP-281: a free host port per device (a simulator or another session may hold the next numbers), claimed now so no two lanes pick the same one.
					p, err := dm.ClaimAndroidHostPort(ctx, deviceRuns[i].DeviceID, portBase, cfg.Agent.AgentDevicePort(), true, takenPorts)
					if err != nil {
						return fmt.Errorf("device %s: %w", device.CleanOneLine(deviceRuns[i].DeviceID, 80), err)
					}
					takenPorts[p] = true
					deviceRuns[i].Port = p
				} else {
					deviceRuns[i].Port = portBase + androidIdx + 1 // 48687, 48688, ...
				}
				androidIdx++
			} else {
				deviceRuns[i].Port = portBase // iOS: direct localhost:48686, unless the simulator's agent says another port (FP-281)
			}
		}

		tags, excludeTags := resolveTagFilters(cmd, cfg)

		pactOut := newContractsOut(cmd, cfg)
		opts := runner.RunOptions{
			Contracts:    pactOut.Builder(),
			NewRecorder:  newRecorder,
			Files:        files,
			Tags:         tags,
			ExcludeTags:  excludeTags,
			Timeout:      timeout,
			Verbose:      verbose,
			Grant:        grantPerms,
			Analyze:      analyze && !dryRun,
			AnalyzeSteps: analyzeSteps && !dryRun,
		}
		opts.Env, opts.ShardIndex, opts.ShardCount = runEnv, shardIndex, shardCount
		opts.ShardAll = plan.Mode == runner.ShardAll

		// The person's setting is read once for the run, and every lane answers `clear app data` from that one reading.
		clearPrefs, clearPrefsWarning := userprefs.Check()
		if clearPrefsWarning != "" {
			fmt.Fprintf(statusW, "  \033[33m⚠\033[0m  %s\n", clearPrefsWarning)
		}
		opts.ClearGate = clearGateFor(ctx, dm, autoYes, clearPrefs.ClearDataWithoutAsking,
			runner.GrantAfterClear(autoYes, cfg.Defaults.GrantPermissionsOnClear, noGrantOnClear), cfg.Project.App)

		orch := runner.NewParallelOrchestrator(cfg, dm, deviceRuns, opts, portBase)
		results, orchErr := orch.Run(ctx)

		orch.PrintSummary()
		if err := pactOut.Write(statusW); err != nil {
			statusWarn(statusW, "%v", err)
		}

		if orchErr != nil {
			fmt.Fprintf(statusW, "  \033[33m⚠\033[0m  %v\n", orchErr)
		}

		// Report results
		report, err := newTestReporter(cmd, cfg, format, outFile, verbose)
		if err != nil {
			return err
		}
		if props, err := runPropertiesFromFlags(cmd); err == nil {
			report.SetProperties(props)
		}
		aiHeal, _ := cmd.Flags().GetBool("ai-heal")
		healIfAsked(ctx, statusW, cfg, results, aiHeal)
		if err := report.Report(results); err != nil {
			return err
		}

		if aiTriage, _ := cmd.Flags().GetBool("ai-triage"); aiTriage {
			maybeAITriage(ctx, statusW, cfg, results, cfg.Reports)
		}
		if analyze && !dryRun {
			writeAnalysisReport(statusW, cfg, results, analysisReportPath(cmd, cfg))
		}

		return parallelRunError(results, orchErr)
	}

	// ── Single-device mode (default) ──
	// Connect to ProbeAgent (skip if dry-run)
	var client probelink.ProbeClient
	var portFollower *device.PortFollower // Android: the follower of the agent port, kept for the device context's reconnects
	var dm *device.Manager
	var platform device.Platform
	var cloudSession *cloud.Session           // non-nil when using a cloud provider
	var cloudProviderImpl cloud.CloudProvider // saved for artifact collection
	var sessionStopped bool                   // prevents double-stop in defer
	var webSess *webSession                   // non-nil on a web run (--web-dir): a browser instead of a device
	if webDir != "" && !dryRun {
		view, _ := webViewport(cmd, cfg) // checked by refuseWebCombinations
		sess, err := startWebSessionAt(ctx, realWebStack(), webDir, webChromeFlag(cmd), cfg.Web.ChromePath, view, cfg.Agent.LaunchTimeout, statusW)
		if err != nil {
			connectFailed = true
			return fmt.Errorf("web run: %w", err)
		}
		webSess = sess
		defer webSess.Close()
		defer setForcedExitCleanup(nil) // startWebSession registered the stop at its first step
		client = webSess.Client
		if pc, ok := webSess.Client.(*webPageClient); ok {
			pc.trace = traceFunc(verbose, statusW)
		}
		handshake, warning, err := probelink.CheckHandshakeResult(ctx, client, cfg.CLIVersion)
		if err != nil {
			return fmt.Errorf("agent handshake failed: %w", err)
		}
		announceRun(handshake.AgentVersion)
		if warning != "" {
			printAgentWarning(statusW, warning)
		}
		if w := probelink.SmoothWarning(ctx, handshake); w != "" {
			printAgentWarning(statusW, w)
		}
		statusOK(statusW, "Connected to ProbeAgent in %s (page %s)", webSess.Browser, webSess.Viewport)
	}
	if !dryRun && webSess == nil {
		if cloudProvider != "" {
			// ── Cloud device farm path ──────────────────────────────────────
			// Build credentials map from CLI flags and probe.yaml
			creds := make(map[string]string)
			for k, v := range cfg.Cloud.Credentials {
				creds[k] = v
			}
			// CLI flags override probe.yaml credentials
			if cloudKey != "" {
				creds["username"] = cloudKey
				creds["access_key_id"] = cloudKey // AWS uses different key name
			}
			if cloudSecret != "" {
				creds["access_key"] = cloudSecret
				creds["secret_access_key"] = cloudSecret // AWS uses different key name
			}

			provider, err := cloud.NewProvider(cloudProvider, creds)
			if err != nil {
				return fmt.Errorf("cloud provider: %w", err)
			}
			cloudProviderImpl = provider
			if notice := cloud.DeprecationNotice(cloudProvider); notice != "" {
				statusWarn(statusW, "%s", notice)
			}

			// Validate required cloud flags
			if cloudApp == "" {
				return fmt.Errorf("--cloud-app is required when using --cloud-provider (path to .apk/.ipa)")
			}
			if _, err := os.Stat(cloudApp); err != nil {
				return fmt.Errorf("cloud-app: %w", err)
			}

			// Determine target device
			targetDevice := cloudDevice
			if targetDevice == "" && len(cfg.Cloud.Devices) > 0 {
				targetDevice = cfg.Cloud.Devices[0]
			}
			if targetDevice == "" {
				return fmt.Errorf("--cloud-device is required when using --cloud-provider (target device name)")
			}

			// Determine relay mode: --relay/--no-relay flags > probe.yaml > auto
			relayFlag, _ := cmd.Flags().GetBool("relay")
			noRelayFlag, _ := cmd.Flags().GetBool("no-relay")
			useRelay := cfg.Cloud.Relay.RelayEnabled(true) // auto-enabled for cloud providers
			if relayFlag {
				useRelay = true
			}
			if noRelayFlag {
				useRelay = false
			}

			if useRelay {
				// ── Relay path: connect via ProbeRelay server ──────────────

				// Resolve cloud API client
				cloudToken, _ := cmd.Flags().GetString("cloud-token")
				cloudURL, _ := cmd.Flags().GetString("cloud-url")
				if cloudToken == "" {
					cloudToken = cfg.Cloud.Token
				}
				if cloudURL == "" {
					cloudURL = cfg.Cloud.URL
				}

				// Check if an existing relay session was provided (pre-created
				// in CI so the relay URL can be baked into the APK at build time)
				existingRelayURL, _ := cmd.Flags().GetString("relay-url")
				existingRelayToken := secretFlag(cmd, "relay-token")
				existingRelaySessionID, _ := cmd.Flags().GetString("relay-session-id")

				var relayURL, cliToken, relaySessionID string

				if existingRelayURL != "" && existingRelayToken != "" {
					// Reuse existing relay session (relay URL already baked into APK)
					relayURL = existingRelayURL
					cliToken = existingRelayToken
					relaySessionID = existingRelaySessionID
					statusOK(statusW, "Reusing relay session: %s", relaySessionID)
				} else {
					// Create a new relay session
					if cloudToken == "" {
						return fmt.Errorf("--cloud-token is required for relay mode (API key for relay session creation)")
					}
					if cloudURL == "" {
						return fmt.Errorf("--cloud-url or cloud.url in probe.yaml is required for relay mode")
					}
					cc := cloud.NewClient(cloudURL, cloudToken)

					fmt.Fprintln(statusW, msgCreatingRelaySession)
					relaySess, err := cc.CreateRelaySession(ctx, cloudProvider, targetDevice, cfg.Cloud.Relay.RelayTTL())
					if err != nil {
						return fmt.Errorf("relay session: %w", err)
					}
					defer func() {
						if delErr := cc.DeleteRelaySession(ctx, relaySess.SessionID); delErr != nil {
							statusWarn(statusW, "Failed to close relay session: %s", delErr)
						}
					}()
					relayURL = relaySess.RelayURL
					cliToken = relaySess.CLIToken
					relaySessionID = relaySess.SessionID
					statusOK(statusW, "Relay session: %s", relaySessionID)
				}

				// Upload the app and start the cloud session (the app launches on the device)
				sess, err := uploadAndStartCloudSession(ctx, provider, cloudApp, targetDevice, statusW)
				if err != nil {
					return err
				}
				sess.RelayURL = relayURL
				sess.CLIToken = cliToken
				cloudSession = &sess
				defer func() {
					if sessionStopped {
						return
					}
					statusInfo(statusW, "Stopping cloud session %s...", sess.ID)
					if stopErr := provider.StopSession(ctx, sess); stopErr != nil {
						statusWarn(statusW, "Failed to stop cloud session: %s", stopErr)
					} else {
						statusOK(statusW, msgCloudSessionStopped)
					}
				}()
				statusOK(statusW, "Session started: %s", sess.ID)

				// Wait for agent to connect to relay.
				// Firebase Test Lab takes longer (device allocation + app install),
				// so use a longer timeout for Firebase.
				if relaySessionID != "" && cloudToken != "" {
					cc := cloud.NewClient(cloudURL, cloudToken)
					fmt.Fprintln(statusW, msgWaitingForAgentRelay)
					connectTimeout := cfg.Cloud.Relay.RelayConnectTimeout()
					if cloudProvider == "firebase" && connectTimeout < 5*time.Minute {
						connectTimeout = 5 * time.Minute
					}
					status, err := cc.PollRelayStatus(ctx, relaySessionID, connectTimeout)
					if err != nil {
						return fmt.Errorf("relay wait: %w", err)
					}
					statusOK(statusW, "Agent connected (status: %s)", status.Status)
				} else {
					// No session ID to poll — wait a fixed duration for agent boot
					fmt.Fprintln(statusW, msgWaitingForAgentRelay)
					time.Sleep(15 * time.Second)
				}

				// CLI connects to relay
				client, err = probelink.DialRelay(ctx, relayURL, cliToken, cfg.Agent.DialTimeout)
				if err != nil {
					return fmt.Errorf("connecting via relay: %w", err)
				}
				defer client.Close()

				handshake, warning, err := probelink.CheckHandshakeResult(ctx, client, cfg.CLIVersion)
				if err != nil {
					return fmt.Errorf("relay agent handshake failed: %w", err)
				}
				announceRun(handshake.AgentVersion)
				if warning != "" {
					printAgentWarning(statusW, warning)
				}
				if w := probelink.SmoothWarning(ctx, handshake); w != "" {
					printAgentWarning(statusW, w)
				}
				statusOK(statusW, "Connected to ProbeAgent via relay on %s (%s)", device.CleanOneLine(targetDevice, 80), provider.Name())
			} else {
				// ── Direct path: port forwarding (existing behavior) ──────

				// Upload the app and start the session
				sess, err := uploadAndStartCloudSession(ctx, provider, cloudApp, targetDevice, statusW)
				if err != nil {
					return err
				}
				cloudSession = &sess
				defer func() {
					if sessionStopped {
						return
					}
					statusInfo(statusW, "Stopping cloud session %s...", sess.ID)
					if stopErr := provider.StopSession(ctx, sess); stopErr != nil {
						statusWarn(statusW, "Failed to stop cloud session: %s", stopErr)
					} else {
						statusOK(statusW, msgCloudSessionStopped)
					}
				}()
				statusOK(statusW, "Session started: %s", sess.ID)

				// Step 3: Forward port
				devicePort := cfg.Agent.AgentDevicePort()
				localPort, err := provider.ForwardPort(ctx, sess, devicePort)
				if err != nil {
					return fmt.Errorf("cloud port forward: %w", err)
				}
				sess.LocalPort = localPort
				statusOK(statusW, "Port forwarded: localhost:%d -> device:%d", localPort, devicePort)

				// Step 4: Connect to ProbeAgent via the tunneled port
				dialOpts := probelink.DialOptions{
					Host:        "127.0.0.1",
					Port:        localPort,
					DialTimeout: cfg.Agent.DialTimeout,
				}
				client, err = probelink.DialWithOptions(ctx, dialOpts)
				if err != nil {
					return fmt.Errorf("connecting to cloud ProbeAgent: %w", err)
				}
				defer client.Close()

				handshake, warning, err := probelink.CheckHandshakeResult(ctx, client, cfg.CLIVersion)
				if err != nil {
					return fmt.Errorf("cloud agent handshake failed: %w", err)
				}
				announceRun(handshake.AgentVersion)
				if warning != "" {
					printAgentWarning(statusW, warning)
				}
				if w := probelink.SmoothWarning(ctx, handshake); w != "" {
					printAgentWarning(statusW, w)
				}
				statusOK(statusW, "Connected to ProbeAgent on %s (%s)", device.CleanOneLine(targetDevice, 80), provider.Name())
			}

			// Use cloud device info as the "serial" for reporting
			deviceSerial = fmt.Sprintf("%s:%s", provider.Name(), targetDevice)

		} else {
			// ── Local device path (existing behavior) ───────────────────────
			// Resolve tool paths: CLI flags > probe.yaml (when it passes the tool path rule) > PATH
			toolPaths, err := runToolPaths(cfg, adbPath, flutterPath, true)
			if err != nil {
				return err
			}
			dm = device.NewManagerWithPaths(toolPaths)
			// Validate device serial if provided
			if deviceSerial != "" {
				if err := config.ValidateDeviceSerial(deviceSerial); err != nil {
					return err
				}
			}

			// Pick device and detect platform
			deviceSerial, platform, err = pickLocalDevice(deviceSerial, device.Platform(cfg.Defaults.Platform), cfg.Device.IOSDeviceID,
				cfg.Device.AndroidDeviceID, func() ([]device.Device, error) { return listDevices(ctx, dm) })
			if err != nil {
				return err
			}

			// Use the application ID this device has installed (see resolveDeviceAppID).
			cfg.Project.App = resolveDeviceAppID(cfg.Project.App, platform, func(id string) bool {
				installed, err := dm.ADB().PackageInstalled(ctx, deviceSerial, id)
				return err == nil && installed
			})

			// Install app if --app-path provided
			if appPath != "" {
				// Validate file exists
				info, err := os.Stat(appPath)
				if err != nil {
					return fmt.Errorf("app-path: %w", err)
				}
				if info.IsDir() && !strings.HasSuffix(appPath, ".app") {
					return fmt.Errorf("app-path: %s is a directory (expected .apk file or .app bundle)", appPath)
				}
				// Validate extension matches platform
				if platform == device.PlatformAndroid && !strings.HasSuffix(appPath, ".apk") {
					return fmt.Errorf("app-path: Android requires .apk file, got %s", filepath.Base(appPath))
				}
				if platform == device.PlatformIOS && !strings.HasSuffix(appPath, ".app") {
					return fmt.Errorf("app-path: iOS requires .app bundle, got %s", filepath.Base(appPath))
				}
				// Require app ID
				if cfg.Project.App == "" {
					return fmt.Errorf("app-path: project.app must be set in probe.yaml to install and launch")
				}
				// Clear logcat on Android so we catch the fresh token
				if platform == device.PlatformAndroid {
					_ = dm.ADB().ClearLogcat(ctx, deviceSerial)
				}
				if err := dm.InstallAndLaunchApp(ctx, deviceSerial, platform, appPath, cfg.Project.App, autoYes); err != nil {
					return fmt.Errorf("app install: %w", err)
				}
				statusOK(statusW, msgAppInstalledAndLaunched)
			}

			// --locale: set the app language and relaunch before the agent connects.
			if lang, _ := cmd.Flags().GetString("locale"); strings.TrimSpace(lang) != "" {
				if cfg.Project.App == "" {
					return fmt.Errorf("--locale: project.app must be set in probe.yaml")
				}
				lc := localeDeviceContext(ctx, dm, cfg, platform, deviceSerial)
				if err := lc.SetLanguage(ctx, lang); err != nil {
					return fmt.Errorf("--locale: %w", err)
				}
				if platform == device.PlatformAndroid {
					_ = dm.ADB().ClearLogcat(ctx, deviceSerial) // so the relaunch prints a fresh token
				}
				if err := lc.RestartApp(ctx); err != nil {
					return fmt.Errorf("--locale: relaunch: %w", err)
				}
				statusOK(statusW, "App language set to %s", lang)
			}

			host := "127.0.0.1"
			if agentHost != "" {
				host = agentHost
			}

			// trace prints step-by-step connect diagnostics when -v is set —
			// dial attempts, port-forward setup/teardown, token-read attempts
			// per source, and handshake accept/reject. See PT-01 in
			// IMPROVEMENT_TASKS.md: connect failures (especially Android) were
			// previously a total black box with no visibility into where
			// things actually broke.
			trace := traceFunc(verbose, statusW) // no-op unless -v is set

			dialOpts := probelink.DialOptions{
				Host:        host,
				Port:        cfg.Agent.Port,
				DialTimeout: cfg.Agent.DialTimeout,
				Trace:       trace,
			}

			if platform == device.PlatformIOS {
				// Detect physical vs simulator early for connection setup
				isPhysicalIOS := dm.IsPhysicalIOS(ctx, deviceSerial)

				if isPhysicalIOS && agentHost == "" {
					// Physical iOS via USB: set up iproxy for port forwarding
					cleanupIProxy, iproxyErr := dm.EnsureIProxy(ctx, deviceSerial, cfg.Agent.Port, cfg.Agent.AgentDevicePort())
					if iproxyErr != nil {
						return fmt.Errorf("iproxy setup: %w", iproxyErr)
					}
					defer cleanupIProxy()
				} else if isPhysicalIOS && agentHost != "" {
					// Physical iOS via WiFi: connect directly, no iproxy needed
					fmt.Fprintf(statusW, "  \033[36mℹ\033[0m  WiFi mode: connecting to %s:%d\n", agentHost, cfg.Agent.Port)
				} else {
					// iOS simulator: grant privacy permissions and relaunch the app.
					// simctl privacy grant terminates the running app, so we must
					// grant first, then relaunch. This prevents native OS dialogs
					// (camera, location, etc.) from blocking the Flutter UI.
					if autoYes && cfg.Project.App != "" {
						for _, svc := range []string{"camera", "microphone", "location", "photos", "contacts-limited", "calendar"} {
							_ = dm.SimCtl().GrantPrivacy(ctx, deviceSerial, cfg.Project.App, svc)
						}
						// Relaunch the app — simctl privacy grant terminates it
						_ = dm.SimCtl().Launch(ctx, deviceSerial, cfg.Project.App)
						time.Sleep(3 * time.Second) // give agent time to start
					}
				}
				// Read token: use --token flag if provided, otherwise auto-detect
				var token string
				if agentToken != "" {
					token = agentToken
				} else {
					fmt.Fprintln(statusW, msgWaitingForTokenIOS)
					var tokenErr error
					token, tokenErr = dm.ReadTokenIOS(ctx, deviceSerial, cfg.Agent.TokenReadTimeout, cfg.Project.App)
					if tokenErr != nil {
						return fmt.Errorf("agent token: %w — is the app running with probe_agent?", tokenErr)
					}
					// Auto-detected only: an explicit --token must fail fast on a 401 (FP-19).
					dialOpts.RefreshToken = func(c context.Context) (string, error) {
						return dm.ReadTokenIOS(c, deviceSerial, 5*time.Second, cfg.Project.App)
					}
				}
				dialOpts.Token = token
				if !isPhysicalIOS && agentHost == "" {
					// Simulators share the Mac's loopback: the agent of a second one listens above the configured port and writes where (FP-281).
					p, note, portErr := simulatorPort(cfg.Agent.Port, agentPortExplicit, dm.SimulatorAgentPort(ctx, deviceSerial, cfg.Project.App, 0))
					if portErr != nil {
						return portErr
					}
					if note != "" {
						statusInfo(statusW, "simulator %s: %s", device.CleanOneLine(deviceSerial, 80), note)
						cfg.Agent.Port = p
						dialOpts.Port = p
					}
				}
				if isPhysicalIOS {
					// Physical iOS: use HTTP POST fallback (no persistent connection to drop)
					client, err = probelink.DialHTTP(ctx, dialOpts)
				} else {
					client, err = probelink.DialWithOptions(ctx, dialOpts)
				}
				if err != nil {
					connectFailed = true
					return fmt.Errorf("connecting to ProbeAgent%s: %w", simulatorDialHint(isPhysicalIOS, agentPortExplicit, cfg.Agent.Port), err)
				}
				defer client.Close()
			} else {
				// Android: verify ADB is available and device is reachable,
				// clean up stale port forwards
				trace("android: ensuring adb + device %s reachable", device.CleanOneLine(deviceSerial, 80))
				if err := dm.EnsureADB(ctx, deviceSerial, cfg.Agent.Port); err != nil {
					trace("android: EnsureADB failed: %v", err)
					return fmt.Errorf("android setup: %w", err)
				}
				// The host side of the forward is shared with every simulator and every other device on this Mac: with the default agent port, take the first free one (FP-281).
				if hostPort, err := claimHostPort(ctx, dm, cfg, deviceSerial, statusW); err != nil {
					return fmt.Errorf("port forward: %w", err)
				} else if hostPort != cfg.Agent.Port {
					cfg.Agent.DevicePort = cfg.Agent.AgentDevicePort() // the agent in the app keeps listening on the configured port
					cfg.Agent.Port = hostPort
					dialOpts.Port = hostPort
				}

				// Android: grant permissions BEFORE reading token when -y is used.
				// This prevents OS permission dialogs from blocking the app on
				// first launch (especially POST_NOTIFICATIONS on Android 13+).
				if autoYes && cfg.Project.App != "" {
					for _, perms := range device.AndroidPermissions {
						for _, perm := range perms {
							_ = dm.ADB().GrantPermission(ctx, deviceSerial, cfg.Project.App, perm)
						}
					}
				}

				// Android: forward port via ADB. The follower keeps the device port: the configured one until a failed dial shows that the app under test
				// listens on another (two apps with the agent on one device), see device.PortFollower.
				follower := device.NewPortFollower(dm.ADB(), dm, deviceSerial, cfg.Project.App, cfg.Agent.Port, cfg.Agent.AgentDevicePort(),
					func(msg string) { statusWarn(statusW, "%s", msg) }, nil)
				portFollower = follower
				trace("android: forwarding host:%d -> device:%d", cfg.Agent.Port, follower.DevicePort())
				if err := dm.ForwardPort(ctx, deviceSerial, cfg.Agent.Port, follower.DevicePort()); err != nil {
					trace("android: ForwardPort failed: %v", err)
					return fmt.Errorf("port forward: %w", err)
				}
				dialOpts.OnConnectRefused = func(c context.Context) {
					if err := dm.ForwardPort(c, deviceSerial, cfg.Agent.Port, follower.DevicePort()); err != nil {
						trace("android: re-forward failed: %v", err)
					}
				}
				dialOpts.OnPortSuspect = follower.Suspect
				defer func() {
					trace("android: removing port forward for host:%d", cfg.Agent.Port)
					_ = dm.RemoveForward(ctx, deviceSerial, cfg.Agent.Port)
				}()

				fmt.Fprintln(statusW, msgWaitingForToken)
				token, tokenSource, err := dm.ReadTokenAndroidSource(ctx, deviceSerial, cfg.Agent.TokenReadTimeout, cfg.Project.App, trace)
				if err != nil {
					return fmt.Errorf("agent token: %w — is the app running with probe_agent?", err)
				}
				dialOpts.Token = token
				// A token that did not come from run-as does not prove which app it belongs to: do not stay on a port another app holds.
				follower.NoteTokenSource(tokenSource)
				moved, holdErr := follower.Preflight(ctx, cfg.Agent.DialTimeout)
				if holdErr != nil {
					// Another app holds the agent port and the app under test has none: dialing could reach the other app, so the run does not connect.
					connectFailed = true
					return fmt.Errorf("agent port: %w", holdErr)
				}
				if moved {
					trace("android: moved the forward to device port %d before the first dial", follower.DevicePort())
				}
				// Right after a cold launch the token read above can still be the
				// previous app instance's: re-read it on a 401 instead of failing (FP-19).
				dialOpts.OwnAdbForward = true
				// A token file in the app cache can outlive its app process (the agent
				// could not rewrite it): when a re-read returns the token that was
				// just rejected, fall back to the newest one in logcat.
				lastToken := token
				dialOpts.RefreshToken = func(c context.Context) (string, error) {
					t, src, err := dm.ReadTokenAndroidSource(c, deviceSerial, 5*time.Second, cfg.Project.App, trace)
					if err == nil && t == lastToken {
						if lt := dm.ReadTokenAndroidLogcat(c, deviceSerial); lt != "" && lt != t {
							trace("android: token file is stale (rejected), using the newest token from logcat")
							t = lt
							src = device.TokenSourceLogcat
						}
					}
					if err == nil {
						lastToken = t
						// A refreshed token that is not from run-as may be the other app's: check the holder again before the redial (see PortFollower.CheckRefreshedToken).
						if holdErr := follower.CheckRefreshedToken(c, src, cfg.Agent.DialTimeout); holdErr != nil {
							return "", holdErr
						}
					}
					return t, err
				}
				client, err = probelink.DialWithOptions(ctx, dialOpts)
				if err != nil {
					connectFailed = true
					return fmt.Errorf("connecting to ProbeAgent: %w%s", err, device.ConnectHint(ctx, dm.ADB(), deviceSerial, cfg.Agent.Port, cfg.Agent.AgentDevicePort(), cfg.Project.App))
				}
				defer client.Close()
			}

			trace("handshake: comparing CLI v%s against agent", cfg.CLIVersion)
			handshake, warning, err := probelink.CheckHandshakeResult(ctx, client, cfg.CLIVersion)
			if err != nil {
				trace("handshake: rejected: %v", err)
				return fmt.Errorf("agent handshake failed: %w", err)
			}
			trace("handshake: accepted (agent app %q)", handshake.AppID)
			announceRun(handshake.AgentVersion)
			if warning != "" {
				printAgentWarning(statusW, warning)
			}
			if w := probelink.SmoothWarning(ctx, handshake); w != "" {
				printAgentWarning(statusW, w)
			}
			printAppIDWarning(statusW, handshake, cfg.Project.App, platform)
			statusOK(statusW, "Connected to ProbeAgent on %s", device.CleanOneLine(deviceSerial, 80)) // an auto-picked id is the device's own
		}
	}
	_ = cloudSession // used by deferred StopSession above

	// Build reporter
	report, err := newTestReporter(cmd, cfg, format, outFile, verbose)
	if err != nil {
		return err
	}
	if props, err := runPropertiesFromFlags(cmd); err == nil {
		report.SetProperties(props)
	}

	// Streaming ndjson output during the run (JSON format only).
	stream, _ := cmd.Flags().GetBool("stream")
	if stream {
		if format != string(runner.FormatJSON) {
			return fmt.Errorf("--stream requires --format json")
		}
		report.SetStreaming(true)
	}

	// Attach run metadata for JSON/HTML reports (also used for cloud upload)
	var runMeta runner.RunMetadata
	if !dryRun && dm != nil { //nolint:nestif
		meta := runner.RunMetadata{
			ProbeVersion: Version,
			Locale:       func() string { l, _ := cmd.Flags().GetString("locale"); return strings.TrimSpace(l) }(),
			DeviceID:     deviceSerial,
			Platform:     string(platform),
			Provider:     "local",
			AppID:        cfg.Project.App,
		}
		// Resolve config file path
		cfgPath, _ := cmd.Flags().GetString("config")
		if cfgPath != "" {
			meta.ConfigFile = cfgPath
		} else {
			meta.ConfigFile = "probe.yaml"
		}
		// Get device name and OS version from device list
		devices, _ := dm.List(ctx)
		for _, d := range devices {
			if d.ID == deviceSerial {
				meta.DeviceName = d.Name
				meta.OSVersion = d.OSVersion
				break
			}
		}
		if meta.DeviceName == "" {
			meta.DeviceName = deviceSerial // never leave a run unassociated with a device
		}
		// Android-specific: query OS version and app version via ADB
		if platform == device.PlatformAndroid {
			if meta.OSVersion == "" {
				if v, err := dm.ADB().GetProp(ctx, deviceSerial, "ro.build.version.release"); err == nil && v != "" {
					meta.OSVersion = "Android " + v
				}
			}
			if cfg.Project.App != "" {
				if v, err := dm.ADB().GetAppVersion(ctx, deviceSerial, cfg.Project.App); err == nil {
					meta.AppVersion = v
				}
			}
		}
		runMeta = meta
		report.SetMetadata(meta)
	} else if !dryRun && webSess != nil {
		// Web run: the browser build stands where a device would; there is no device id or OS version.
		cfgPath, _ := cmd.Flags().GetString("config")
		if cfgPath == "" {
			cfgPath = "probe.yaml"
		}
		runMeta = runner.RunMetadata{
			ProbeVersion: Version,
			DeviceName:   "Chrome (headless)",
			Platform:     "web",
			Browser:      webSess.Browser,
			Provider:     "local",
			AppID:        cfg.Project.App,
			ConfigFile:   cfgPath,
		}
		report.SetMetadata(runMeta)
	} else if !dryRun && cloudSession != nil {
		// Cloud mode: metadata from cloud session info
		detectedPlatform := cloud.DetectPlatform(cloudSession.DeviceName)
		_, osVer := cloud.ParseDeviceString(cloudSession.DeviceName)
		meta := runner.RunMetadata{
			ProbeVersion: Version,
			DeviceID:     deviceSerial,
			DeviceName:   cloudSession.DeviceName,
			Platform:     detectedPlatform,
			OSVersion:    osVer,
			Provider:     cloudSession.Provider,
			AppID:        cfg.Project.App,
		}
		cfgPath, _ := cmd.Flags().GetString("config")
		if cfgPath != "" {
			meta.ConfigFile = cfgPath
		} else {
			meta.ConfigFile = "probe.yaml"
		}
		runMeta = meta
		report.SetMetadata(meta)
	}

	// Tags
	tags, excludeTags := resolveTagFilters(cmd, cfg)

	// Build device context for platform-level operations (restart, clear data).
	// Only available for local devices — cloud mode has no ADB/simctl access.
	var devCtx *runner.DeviceContext
	if !dryRun && client != nil && dm != nil {
		prefs, prefsWarning := userprefs.Check()
		if prefsWarning != "" {
			fmt.Fprintf(statusW, "  \033[33m⚠\033[0m  %s\n", prefsWarning)
		}
		devCtx = singleDeviceContext(ctx, dm, cfg, platform, deviceSerial, agentHost, autoYes, noGrantOnClear,
			confirmWithPrefs(confirmFunc(), prefs.ClearDataWithoutAsking, func() bool { return dm.IsVerifiedDisposable(ctx, platform, deviceSerial) }, os.Stderr, cfg.Project.App, deviceSerial))
		if portFollower != nil {
			devCtx.Follower = portFollower
		}
		if devCtx.IsPhysical {
			fmt.Fprintf(statusW, "  \033[36mℹ\033[0m  Physical device detected: %s\n", device.CleanOneLine(deviceSerial, 80))
		}
	}

	// The device class (emulator, simulator, physical, cloud) is only known now; add it to the report metadata.
	if runMeta.Platform != "" || runMeta.DeviceName != "" {
		runMeta.DeviceClass = deviceClass(devCtx, platform, cloudSession != nil)
		runMeta.AgentVersion = runAgentVersion
		report.SetMetadata(runMeta)
	}

	// Resolve video setting: CLI flags > probe.yaml
	videoEnabled := cfg.Defaults.VideoEnabled
	if videoFlag {
		videoEnabled = true
	}
	if noVideoFlag {
		videoEnabled = false
	}
	videoDir := filepath.Join(reportsBase, "videos")
	if outFile != "" {
		videoDir = filepath.Join(filepath.Dir(outFile), "videos")
	}

	// Performance baseline: compare measurements with it, unless this run writes it.
	perfBaselinePath, _ := cmd.Flags().GetString("perf-baseline")
	perfUpdate, _ := cmd.Flags().GetBool("perf-update-baseline")
	perfTolerance, _ := cmd.Flags().GetFloat64("perf-tolerance")
	perfGate, gerr := perfGateFromFlags(cmd)
	if gerr != nil {
		return gerr
	}
	perfKeyBase, _ := cmd.Flags().GetString("perf-key-base")
	var perfBaseline *perf.Baseline
	if perfBaselinePath != "" && !perfUpdate {
		b, berr := perf.LoadBaseline(perfBaselinePath)
		if berr != nil {
			return fmt.Errorf("--perf-baseline: %w (create it with --perf-update-baseline)", berr)
		}
		perfBaseline = b
	}

	measureAll, _ := cmd.Flags().GetBool("measure-all")

	// Build and run
	pactOut := newContractsOut(cmd, cfg)
	if dryRun {
		pactOut = nil // nothing runs, so nothing is recorded
	}
	opts := runner.RunOptions{
		Contracts:          pactOut.Builder(),
		NewRecorder:        newRecorder,
		MeasureAll:         measureAll || cfg.Perf.MeasureAll,
		PerfBaseline:       perfBaseline,
		PerfTolerance:      perfTolerance,
		PerfGate:           perfGate,
		PerfKeyBase:        perfKeyBase,
		Files:              files,
		OrderedFiles:       filePlan.Ordered,
		StopOrderOnFailure: filePlan.StopOnFailed,
		Tags:               tags,
		ExcludeTags:        excludeTags,
		Timeout:            timeout,
		DryRun:             dryRun,
		Verbose:            verbose,
		Grant:              grantPerms,
		VideoEnabled:       videoEnabled,
		VideoDir:           videoDir,
		Analyze:            analyze && !dryRun,
		AnalyzeSteps:       analyzeSteps && !dryRun,
	}
	opts.Env, opts.ShardIndex = runEnv, shardIndex

	if recording != nil {
		opts.NewRecorder = func(string) runner.StepRecorder {
			// Local runs do not fill RunMetadata.DeviceName, so fall back to the serial the user passed.
			name := runMeta.DeviceName
			if name == "" {
				name = deviceSerial
			}
			return recording.NewDeviceInfo(name, runMeta.Platform, runMeta.OSVersion)
		}
	}
	r := runner.New(cfg, client, devCtx, opts)

	// Set up composite runner if --composite-device flags or probe.yaml composite.devices are present.
	compositeDeviceFlags, _ := cmd.Flags().GetStringArray("composite-device")
	if len(compositeDeviceFlags) > 0 || len(cfg.Composite.Devices) > 0 {
		// The composite devices have nobody to ask either: the same clear gate as a parallel run, with the setting read once here.
		clearPrefs, clearPrefsWarning := userprefs.Check()
		if clearPrefsWarning != "" {
			fmt.Fprintf(statusW, "  \033[33m⚠\033[0m  %s\n", clearPrefsWarning)
		}
		clearGate := clearGateFor(ctx, dm, autoYes, clearPrefs.ClearDataWithoutAsking,
			runner.GrantAfterClear(autoYes, cfg.Defaults.GrantPermissionsOnClear, noGrantOnClear), cfg.Project.App)
		cr, compositeCleanup, crErr := buildCompositeRunnerFn(ctx, cfg, dm, compositeDeviceFlags, durationFromTimeout(timeout), verbose, clearGate)
		if crErr != nil {
			fmt.Fprintf(statusW, "  \033[33m⚠\033[0m  composite devices unavailable: %v\n", crErr)
			fmt.Fprintf(statusW, "  \033[33m⚠\033[0m  composite tests will be skipped\n")
		} else if cr != nil {
			defer compositeCleanup()
			if recording != nil {
				cr = runner.NewCompositeRunner(cfg, cr.Devices(), runner.RunOptions{Timeout: durationFromTimeout(timeout), Verbose: verbose, NewRecorder: newRecorder, NewCompositeRecorder: recording.compositeRecorder()})
			}
			r.SetCompositeRunner(cr)
		}
	}

	// Wire ndjson streaming if --stream was passed.
	if stream {
		r.OnResult(report.StreamResult)
	}

	// Configure visual regression if threshold is set.
	if !dryRun {
		vc := visual.NewComparatorWithConfig(".", cfg.Visual.Threshold, cfg.Visual.PixelDelta)
		vc.RequireBaseline = cfg.Visual.RequireBaseline
		r.SetVisual(vc)
	}

	// Disable animations if requested (--disable-animations flag or probe.yaml)
	disableAnimationsFlag, _ := cmd.Flags().GetBool("disable-animations")
	if (disableAnimationsFlag || cfg.Defaults.DisableAnimations) && client != nil && !dryRun {
		if err := client.SetTimeDilation(ctx, 0.001); err != nil {
			fmt.Fprintf(statusW, "  ⚠  disable-animations: %v\n", err)
		}
	}

	statusInfo(statusW, "Running %d test file(s)...", len(files))
	results, err := r.Run(ctx)
	if werr := pactOut.Write(statusW); werr != nil {
		statusWarn(statusW, "%v", werr)
	}
	if err != nil {
		return err
	}
	perfPostProcess(cmd, statusW, results, reportsBase, perfBaselinePath, perfUpdate, runMeta)

	// Pull screenshots from device to local reports/screenshots/ folder.
	// In cloud mode (devCtx is nil), screenshots are taken via the ProbeAgent
	// RPC and returned as on-device paths. Since we can't pull files from cloud
	// devices, the artifacts are already base64-encoded in the RPC response and
	// saved locally by the probelink client. We just ensure the paths are correct.
	screenshotDir := screenshotCopyDir(reportsBase, outFile, cmd.Flags().Changed("test-output-dir"))
	if devCtx != nil {
		// The folders this run writes artifacts to, and no other: screenshotDir (PullArtifacts' own), the video folder, the folder the
		// probelink client saves the agent's screenshots in (probelink.ScreenshotDir(): ./reports/screenshots, or the screenshots folder of --test-output-dir, see probelink.savedScreenshot; a crop and a redacted
		// copy go next to them) and the folder of the compare screenshot diffs (./reports/visual-diff). Never the folder of the -o file: that can
		// be the working folder or the home folder.
		clientShots, _ := filepath.Abs(probelink.ScreenshotDir())
		visualDiffs, _ := filepath.Abs(filepath.Join("reports", "visual-diff"))
		runner.PullArtifacts(ctx, results, devCtx, screenshotDir, videoDir, clientShots, visualDiffs)
	} else if cloudSession != nil {
		// In cloud mode, screenshots are saved locally by the probelink client
		// via the probe.screenshot RPC (base64 data in response). Ensure the
		// screenshot directory exists and relativize paths.
		runner.LocalizeArtifacts(results, screenshotDir)

		// Stop the cloud session BEFORE collecting artifacts — some providers
		// (e.g. SauceLabs) only make video available after the session ends.
		if cloudProviderImpl != nil && cloudSession != nil && !sessionStopped {
			statusInfo(statusW, "Stopping cloud session %s...", cloudSession.ID)
			if stopErr := cloudProviderImpl.StopSession(ctx, *cloudSession); stopErr != nil {
				statusWarn(statusW, "Failed to stop cloud session: %s", stopErr)
			} else {
				statusOK(statusW, msgCloudSessionStopped)
			}
			sessionStopped = true

			// Brief wait for provider to finalize artifacts (video encoding).
			time.Sleep(3 * time.Second)
		}

		// Collect artifacts from cloud provider (video, screenshots).
		if cloudProviderImpl != nil {
			if ac, ok := cloudProviderImpl.(cloud.ArtifactCollector); ok {
				fmt.Fprintln(statusW, msgCollectingArtifacts)
				arts, artErr := ac.GetSessionArtifacts(ctx, cloudSession.ID)
				if artErr != nil {
					statusWarn(statusW, "Artifact collection: %s", artErr)
				} else {
					if arts.VideoURL != "" {
						for i := range results {
							results[i].VideoURL = arts.VideoURL
						}
						statusOK(statusW, "Video: %s", arts.VideoURL)
					}
					if len(arts.ScreenshotURLs) > 0 {
						for i := range results {
							results[i].Artifacts = append(results[i].Artifacts, arts.ScreenshotURLs...)
						}
						statusOK(statusW, "Screenshots: %d collected", len(arts.ScreenshotURLs))
					}
				}
			}
		}
	}

	// Optional and advisory: only sets the proposal text of failed results, before the report is written. Cannot fail.
	aiHeal, _ := cmd.Flags().GetBool("ai-heal")
	healIfAsked(ctx, statusW, cfg, results, aiHeal)
	if err := report.Report(results); err != nil {
		return err
	}

	// Opt-in hosted report upload (Probe Cloud, preview): scrubbed, one attempt, warnings only.
	hostedUpload(cmd, statusW, cfg, results, runMeta, deviceClass(devCtx, platform, cloudSession != nil))

	// Cloud upload (after report is written)
	payMethod, _ := cmd.Flags().GetString("pay")
	cloudToken, _ := cmd.Flags().GetString("cloud-token")
	cloudURL, _ := cmd.Flags().GetString("cloud-url")

	// Resolution order: CLI flag > probe.yaml > default
	if cloudToken == "" {
		cloudToken = cfg.Cloud.Token
	}
	if cloudURL == "" {
		cloudURL = cfg.Cloud.URL
	}

	// Upload when token is available or x402 payment is requested.
	if cloudToken != "" || payMethod == "x402" {
		if cloudURL == "" {
			statusFail(statusW, "Cloud upload skipped: no cloud URL configured. Set cloud.url in probe.yaml or pass --cloud-url.")
		}

		// Prepare JSON data for upload. Always use generateCloudJSON which
		// produces the format the Cloud API expects (flat fields, status strings).
		// The reporter's JSON format (--format json) is different (nested metadata,
		// boolean passed/skipped fields) and must not be sent directly.
		jsonData, err := generateCloudJSON(results, runMeta)
		if err != nil {
			statusFail(statusW, "Cloud upload: could not serialize results: %s", err)
		}

		if len(jsonData) > 0 && cloudURL != "" && payMethod == "x402" {
			// x402 pay-per-use upload — no subscription token needed.
			configDir, cfgErr := cloud.ConfigDir()
			if cfgErr != nil {
				statusFail(statusW, "x402: could not locate config dir: %s", cfgErr)
			} else {
				wallet, walletErr := cloud.LoadWallet(configDir)
				if walletErr != nil {
					statusFail(statusW, "x402: %s", walletErr)
				} else {
					statusInfo(statusW, "Uploading results via x402 (wallet %s)...", wallet.Address)
					cc := cloud.NewClient(cloudURL, "")
					runID, dashURL, uploadErr := cc.UploadResultsWithPayment(ctx, jsonData, wallet)
					if uploadErr != nil {
						statusFail(statusW, "x402 upload failed: %s", uploadErr)
					} else {
						statusOK(statusW, "Paid & uploaded (run %s)", runID)
						statusNav(statusW, "%s", dashURL)
					}
				}
			}
		} else if len(jsonData) > 0 && cloudURL != "" && cloudToken != "" {
			// Subscription-based upload.
			fmt.Fprintln(statusW, msgUploadingToCloud)
			cc := cloud.NewClient(cloudURL, cloudToken)
			runID, dashURL, uploadErr := cc.UploadResults(ctx, jsonData)
			if uploadErr != nil {
				statusFail(statusW, "Cloud upload failed: %s", uploadErr)
			} else {
				statusOK(statusW, "Uploaded (run %s)", runID)
				statusNav(statusW, "%s", dashURL)
			}
		} else if cloudToken == "" && payMethod != "x402" {
			fmt.Fprintln(statusW, msgCloudTokenMissing)
		}
	}

	// FP-14: optional, advisory, after everything else is done. Cannot fail.
	if aiTriage, _ := cmd.Flags().GetBool("ai-triage"); aiTriage {
		maybeAITriage(ctx, statusW, cfg, results, cfg.Reports)
	}
	if analyze && !dryRun {
		writeAnalysisReport(statusW, cfg, results, analysisReportPath(cmd, cfg))
	}

	return failedRunError(results, errTestFailed)
}

// generateCloudJSON serializes test results in the format expected by the
// FlutterProbe Cloud API (POST /api/v1/results).
func generateCloudJSON(results []runner.TestResult, meta runner.RunMetadata) ([]byte, error) {
	type cloudTest struct {
		Name          string  `json:"name"`
		File          string  `json:"file"`
		Status        string  `json:"status"` // "passed", "failed", "skipped"
		Duration      float64 `json:"duration"`
		Error         string  `json:"error,omitempty"`
		ScreenshotURL string  `json:"screenshot_url,omitempty"`
		VideoURL      string  `json:"video_url,omitempty"`
	}
	type cloudReport struct {
		Project    string      `json:"project"`
		Platform   string      `json:"platform,omitempty"`
		Device     string      `json:"device,omitempty"`
		OSVersion  string      `json:"os_version,omitempty"`
		Provider   string      `json:"provider,omitempty"`
		Duration   float64     `json:"duration"`
		GitSHA     string      `json:"git_sha,omitempty"`
		GitBranch  string      `json:"git_branch,omitempty"`
		TotalTests int         `json:"total_tests"`
		Passed     int         `json:"passed"`
		Failed     int         `json:"failed"`
		Skipped    int         `json:"skipped"`
		Tests      []cloudTest `json:"tests"`
	}

	rpt := cloudReport{
		Project:    meta.AppID,
		Platform:   meta.Platform,
		Device:     meta.DeviceName,
		OSVersion:  meta.OSVersion,
		Provider:   meta.Provider,
		TotalTests: len(results),
		Tests:      make([]cloudTest, 0, len(results)),
	}
	if rpt.Project == "" {
		rpt.Project = meta.DeviceID
	}

	// Resolve git info from local repo
	if sha, err := exec.Command("git", "rev-parse", "HEAD").Output(); err == nil {
		rpt.GitSHA = strings.TrimSpace(string(sha))
	}
	if branch, err := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		rpt.GitBranch = strings.TrimSpace(string(branch))
	}

	var totalDuration float64
	for _, res := range results {
		status := "passed"
		if res.Skipped {
			status = "skipped"
			rpt.Skipped++
		} else if !res.Passed {
			status = "failed"
			rpt.Failed++
		} else {
			rpt.Passed++
		}

		dur := res.Duration.Seconds()
		totalDuration += dur

		ct := cloudTest{
			Name:     res.TestName,
			File:     res.File,
			Status:   status,
			Duration: dur,
			VideoURL: res.VideoURL,
		}
		if res.Error != nil {
			ct.Error = res.Error.Error()
		}
		// Include all artifacts as comma-separated screenshot_url
		if len(res.Artifacts) > 0 {
			ct.ScreenshotURL = strings.Join(res.Artifacts, ",")
		}
		rpt.Tests = append(rpt.Tests, ct)
	}
	rpt.Duration = totalDuration

	return json.Marshal(rpt)
}

// validateAIConfig fails fast, before any device connection, if a test file
// uses "with ai" but ai.provider/ai.api_key aren't set in probe.yaml. Read
// and parse errors are ignored here — the normal run below will hit and
// report the same error when it parses these files for execution.
func validateAIConfig(files []string, cfg *config.Config) error {
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		prog, err := parser.ParseFile(string(src))
		if err != nil {
			continue
		}
		if !prog.UsesAI() {
			continue
		}
		if !cfg.AI.Configured() {
			return fmt.Errorf("%s: uses \"with ai\" but ai.provider/ai.api_key is not configured in probe.yaml", f)
		}
		if cfg.AI.Provider == "local" && cfg.AI.Endpoint == "" {
			return fmt.Errorf("%s: uses \"with ai\" with ai.provider: local, but ai.endpoint is not configured in probe.yaml", f)
		}
	}
	return nil
}

// confirmFunc returns the interactive confirmation prompt, or nil when stdin is not
// a terminal (CI, a script, an agent): there is nobody to answer, so the step fails
// at once with a hint to pass --yes instead of blocking on a prompt.
func confirmFunc() func(string) bool {
	if !stdinIsTerminal() {
		return nil
	}
	return promptUserConfirm
}

// confirmWithPrefs is the confirmation a run uses: the terminal prompt (or none), except that when the person has turned on "clear app data without
// asking" (`probe prefs`, or Studio's settings; a setting on this computer, never in a project) and the device is verified to be a simulator or an
// emulator (disposable is asked only now, when a step is about to ask), the question is answered yes and a line names what was wiped and where. A
// physical device, and a device that cannot be told, still ask.
func confirmWithPrefs(ask func(string) bool, allowOnDisposable bool, disposable func() bool, w io.Writer, appID, serial string) func(string) bool {
	if !allowOnDisposable {
		return ask
	}
	return func(message string) bool {
		if !runner.AnswersWithoutQuestion(allowOnDisposable, disposable) {
			if ask == nil {
				return false
			}
			return ask(message)
		}
		fmt.Fprintf(w, "  \033[36mℹ\033[0m  no question for %s on %s (your setting for simulators and emulators, probe prefs): %s\n",
			device.CleanOneLine(appID, 80), device.CleanOneLine(serial, 80), device.CleanOneLine(answeredLine(message), 400))
		return true
	}
}

// answeredLine is a question as one line, for the line that says a clear was answered without asking.
func answeredLine(message string) string {
	return strings.Join(strings.Fields(strings.TrimSuffix(strings.TrimSpace(message), "Continue?")), " ")
}

// promptUserConfirm asks the user for confirmation before destructive operations.
func promptUserConfirm(message string) bool {
	fmt.Printf("\n  \033[33m⚠  %s\033[0m [y/N] ", message)
	reader := bufio.NewReader(os.Stdin)
	answer, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	answer = strings.TrimSpace(strings.ToLower(answer))
	return answer == "y" || answer == "yes"
}

// runPropertiesFromFlags reads the --property flags of `probe test`.
func runPropertiesFromFlags(cmd *cobra.Command) (map[string]string, error) {
	pairs, _ := cmd.Flags().GetStringArray("property")
	return runner.ParseProperties(pairs)
}

// junitOptionsFromFlags reads the --junit-* flags of `probe test`.
// writeConnectFailureReport writes the JUnit file of a run whose local agent connection failed at startup,
// to outFile or to stdout when outFile is empty.
func writeConnectFailureReport(cmd *cobra.Command, files []string, outFile string, verbose bool, cause error) error {
	out := io.Writer(os.Stdout)
	if outFile != "" {
		if err := os.MkdirAll(filepath.Dir(outFile), 0755); err != nil {
			return err
		}
		f, err := os.Create(outFile)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	report := runner.NewReporter(runner.FormatJUnit, out, verbose)
	report.SetJUnitOptions(junitOptionsFromFlags(cmd))
	return report.ReportConnectFailure(files, cause)
}

// newTestReporter builds the reporter of `probe test` for --format and -o: a file or stdout, the JUnit options, and the HTML renderer
// the html formats need.
func newTestReporter(cmd *cobra.Command, cfg *config.Config, format, outFile string, verbose bool) (*runner.Reporter, error) {
	f, err := runner.ParseFormat(format)
	if err != nil {
		return nil, err
	}
	var report *runner.Reporter
	if outFile != "" {
		report, err = runner.NewFileReporter(f, outFile, verbose)
		if err != nil {
			return nil, err
		}
	} else {
		report = runner.NewReporter(f, os.Stdout, verbose)
	}
	report.SetJUnitOptions(junitOptionsFromFlags(cmd))
	project := "FlutterProbe"
	if cfg != nil && cfg.Project.Name != "" {
		project = cfg.Project.Name
	}
	report.SetHTMLRenderer(htmlreport.RenderRun(project))
	return report, nil
}

func junitOptionsFromFlags(cmd *cobra.Command) runner.JUnitOptions {
	attempts, _ := cmd.Flags().GetBool("junit-attempts")
	suffix, _ := cmd.Flags().GetString("junit-suffix")
	label, _ := cmd.Flags().GetString("junit-label")
	artifacts, _ := cmd.Flags().GetBool("junit-artifacts")
	suiteName, _ := cmd.Flags().GetString("test-suite-name")
	o := runner.JUnitOptions{Attempts: attempts, ClassSuffix: suffix, Label: label, Artifacts: artifacts, SuiteName: suiteName}
	if out, _ := cmd.Flags().GetString("output"); out != "" {
		if abs, err := filepath.Abs(out); err == nil {
			o.ArtifactBase = filepath.Dir(abs)
		}
	}
	return o
}

// uploadAndStartCloudSession uploads the app to the cloud provider and starts a session on targetDevice. The printed lines show the id the
// provider returned and the device as plain text on one line; the provider gets the values as they are.
func uploadAndStartCloudSession(ctx context.Context, provider cloud.CloudProvider, appPath, targetDevice string, statusW io.Writer) (cloud.Session, error) {
	statusInfo(statusW, "Uploading app to %s...", provider.Name())
	appID, err := provider.UploadApp(ctx, appPath)
	if err != nil {
		return cloud.Session{}, fmt.Errorf("cloud upload: %w", err)
	}
	statusOK(statusW, "App uploaded: %s", device.CleanOneLine(appID, 80)) // the id the provider returned
	statusInfo(statusW, "Starting cloud session on %s (%s)...", device.CleanOneLine(targetDevice, 80), provider.Name())
	sess, err := provider.StartSession(ctx, appID, targetDevice)
	if err != nil {
		return cloud.Session{}, fmt.Errorf("cloud session: %w", err)
	}
	return sess, nil
}

// pickLocalDevice chooses the device of a local run and its platform. A serial given (--device) is used, else probe.yaml's preferred device
// for the default platform, else the first device listed. A given serial takes the platform the device list shows for it; one the list does
// not show keeps the default platform, and for iOS it must be a simulator or a device UDID (the rule of device.ios_device_id): an iOS id
// shapes host paths (a simulator's data folder) and devicectl arguments.
func pickLocalDevice(serial string, platform device.Platform, iosPref, androidPref string, list func() ([]device.Device, error)) (string, device.Platform, error) {
	if serial == "" {
		if platform == device.PlatformIOS && iosPref != "" {
			serial = iosPref
		} else if platform == device.PlatformAndroid && androidPref != "" {
			serial = androidPref
		}
	}
	if serial == "" {
		devices, err := list()
		first, ok := defaultDevice(devices)
		if err != nil || !ok {
			return "", platform, noDeviceError(err)
		}
		return first.ID, first.Platform, nil
	}
	devices, _ := list()
	listed := false
	for _, d := range devices {
		if d.ID == serial {
			platform, listed = d.Platform, true
			break
		}
	}
	if platform == device.PlatformIOS && !ios.ValidSimulatorUDID(serial) && !ios.ValidDeviceUDID(serial) {
		if !listed {
			return "", platform, fmt.Errorf("--device %q is not in the device list (see `probe device list`); for an iOS device, use its UDID", serial)
		}
		return "", platform, fmt.Errorf("invalid --device %q for an iOS device: use the UDID of a simulator or of a device, as `probe device list` shows it", serial)
	}
	return serial, platform, nil
}

// applyRunSettings sets the text matching mode, the keyboard rule and the screenshot source from the flags and probe.yaml, through the function
// a Studio run uses too (runner.ApplyRunSettings). --screenshot-source wins over defaults.screenshot_source (FP-278), and a value that is not auto,
// device or app is an error before any device is touched.
func applyRunSettings(cmd *cobra.Command, cfg *config.Config) error {
	var f runner.RunSettingFlags
	f.MatchLoose, _ = cmd.Flags().GetBool("match-loose")
	f.MatchWhole, _ = cmd.Flags().GetBool("match-whole")
	f.CloseKeyboard, _ = cmd.Flags().GetBool("close-keyboard-before-action")
	f.ScreenshotSrc, _ = cmd.Flags().GetString("screenshot-source")
	f.RedactShots, _ = cmd.Flags().GetBool("redact-screenshots")
	return runner.ApplyRunSettings(cfg.Defaults, f)
}

// agentPortIsDefault reports whether the agent port is the default one, which a run may move away from when it is taken. On Android a port the person set (agent.port,
// --agent-port) is not moved: a busy one is an error that names the holder (FP-281).
func agentPortIsDefault(port int) bool { return port == probelink.DefaultPort() }

// claimHostPort claims the host side of the adb forward for an Android device (device.ClaimAndroidHostPort) when the agent port is the default, and says so when it
// is not the default's first one. With a port the person set it returns that port and creates nothing.
func claimHostPort(ctx context.Context, dm *device.Manager, cfg *config.Config, serial string, statusW io.Writer) (int, error) {
	base := cfg.Agent.Port
	p, err := dm.ClaimAndroidHostPort(ctx, serial, base, cfg.Agent.AgentDevicePort(), agentPortIsDefault(base), nil)
	if err != nil {
		return 0, err
	}
	if p != base {
		statusInfo(statusW, "host port %d is taken (another simulator, device or session): forwarding %s on port %d instead", base, device.CleanOneLine(serial, 80), p)
	}
	return p, nil
}
