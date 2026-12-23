package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/alphawavesystems/flutter-probe/internal/ios"
)

// validAppID matches valid bundle identifiers / Android package names.
var validAppID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.]*$`)

// validDeviceSerial matches valid ADB serials (emulator-5554, IP:port) and iOS UDIDs.
var validDeviceSerial = regexp.MustCompile(`^[a-zA-Z0-9._:/-]+$`)

// CompositeConfig holds device alias mappings for composite tests.
// Aliases configured here are used when no --composite-device CLI flags are provided.
type CompositeConfig struct {
	// Devices maps a short alias (e.g. "A", "B") to a device serial, UDID,
	// or "host:port/token" spec for WiFi-connected devices.
	Devices map[string]string `yaml:"devices"`
}

// Config represents probe.yaml at the project root.
type Config struct {
	// Source is the probe.yaml this config was read from (absolute), or "" when there was none. It is never read from the file. A path in
	// the file (tools.adb) is judged against the repository this file belongs to.
	Source string `yaml:"-"`

	Project   ProjectConfig    `yaml:"project"`
	Defaults  DefaultsConfig   `yaml:"defaults"`
	Agent     AgentConfig      `yaml:"agent"`
	Device    DeviceConfig     `yaml:"device"`
	Video     VideoConfig      `yaml:"video"`
	Visual    VisualConfig     `yaml:"visual"`
	Devices   []DeviceEntry    `yaml:"devices"`
	Composite CompositeConfig  `yaml:"composite"`
	Tools     ToolsConfig      `yaml:"tools"`
	Cloud     CloudConfig      `yaml:"cloud"`
	AI        AIConfig         `yaml:"ai"`
	Recipes   string           `yaml:"recipes_folder"`
	Reports   string           `yaml:"reports_folder"`
	L10n      L10nConfig       `yaml:"l10n"`
	Perf      PerfConfig       `yaml:"perf"`
	Hosted    HostedConfig     `yaml:"hosted"`
	Contracts ContractsConfig  `yaml:"contracts"`
	Env       map[string]string `yaml:"environment"`
	Tests     TestsConfig      `yaml:"tests"`
	Web       WebConfig        `yaml:"web"`

	// ProbeVersion pins the FlutterProbe CLI release the project is tested with: an exact release ("0.25.1") or a
	// release line ("0.25.x"). Empty means no pin. probe test refuses to start when the running CLI does not meet it.
	ProbeVersion string `yaml:"probe_version"`

	// CLIVersion is the running probe binary's version (internal/cli.Version).
	// Not a probe.yaml field — populated programmatically by the cli package
	// after loading, so runner/probelink code can include it in the connect
	// handshake without importing internal/cli (which would be a cycle).
	CLIVersion string `yaml:"-"`
}

// HostedConfig is the opt-in report upload of the hosted service (Probe Cloud, preview). It is
// unrelated to the device-farm `cloud:` block above. Nothing is sent unless upload_report is true (or
// --upload-report is given) and a license with the probe_cloud plan is activated.
type HostedConfig struct {
	UploadReport bool          `yaml:"upload_report"` // upload the scrubbed run report after `probe test` (same as --upload-report)
	URL          string        `yaml:"url"`           // service base URL; the default is a placeholder that is not live yet (PROBE_CLOUD_URL overrides)
	Timeout      time.Duration `yaml:"timeout"`       // upload time limit (default 5s); an upload never fails the run
	Audience     string        `yaml:"audience"`     // audience requested for the GitHub Actions identity token (default "probe-cloud"; PROBE_CLOUD_AUDIENCE overrides)
	RetryWindow  time.Duration `yaml:"retry_window"` // how long a busy service (HTTP 429 or 503) is retried (default 5m); a negative value turns retries off
	Label        string        `yaml:"label"`         // optional run label (a suite, shard or matrix leg; sanitized to [0-9A-Za-z._:/-], 64 chars). Two uploads of one CI job must differ in it
}

// PerfConfig holds performance-measuring defaults.
type PerfConfig struct {
	MeasureAll bool `yaml:"measure_all"` // wrap every test in a measuring window named after the test (same as --measure-all)
	// FrameBudgetMs is the build+raster time above which a frame counts as slow (default 16.7, one
	// 60 Hz interval; use 8.3 for 120 Hz, or a looser value for debug builds). Needs agent 0.25+.
	FrameBudgetMs float64 `yaml:"frame_budget_ms"`
}

// ContractsConfig points `probe lint --contract` at the API contracts the mocks are checked against (FP-210).
type ContractsConfig struct {
	// OpenAPI lists OpenAPI 3.x documents (JSON or YAML). A single path or a list is accepted. A relative path is relative to the
	// folder of this probe.yaml.
	OpenAPI StringList `yaml:"openapi"`
}

// TestsConfig is the test discovery and execution order of `probe test` (Maestro's workspace config.yaml: flows,
// executionOrder). Every key is optional; without them `probe test` runs every .probe file under the directory it is
// given, in name order, and goes on after a failure.
type TestsConfig struct {
	// Include lists globs, relative to each directory `probe test` is given, that select the test files: `*` matches inside one
	// folder, `**` crosses folders, and a leading `!` removes the files a glob matches. At least one glob without `!` is needed.
	// Empty means every .probe file under the directory, recursively. A file named on the command line is always run.
	Include StringList `yaml:"include"`
	// ExecutionOrder names the files to run first, in this order: a file name without .probe (login) or a path ending in the
	// file (auth/login). The other files follow in name order.
	ExecutionOrder StringList `yaml:"execution_order"`
	// ContinueOnFailure false skips the files left in ExecutionOrder after one of them has a failed test. nil and true go on.
	ContinueOnFailure *bool `yaml:"continue_on_failure"`
}

// StringList is a YAML value that is either one string or a list of strings.
type StringList []string

// UnmarshalYAML accepts `key: path` as well as `key: [a, b]`.
func (l *StringList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		var s string
		if err := n.Decode(&s); err != nil {
			return err
		}
		*l = StringList{s}
		return nil
	case yaml.SequenceNode:
		var out []string
		if err := n.Decode(&out); err != nil {
			return err
		}
		*l = out
		return nil
	}
	return fmt.Errorf("line %d: expected a path or a list of paths", n.Line)
}

// ContractPaths returns contracts.openapi with each relative path resolved against the folder of the probe.yaml it was read from
// (or the working directory when there is none).
func (c *Config) ContractPaths() []string {
	var out []string
	for _, p := range c.Contracts.OpenAPI {
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) && c.Source != "" {
			p = filepath.Join(filepath.Dir(c.Source), p)
		}
		out = append(out, p)
	}
	return out
}

// L10nConfig points `l10n "key"` at the app's ARB files.
type L10nConfig struct {
	Dir     string `yaml:"dir"`     // folder with the .arb files (e.g. lib/l10n)
	Default string `yaml:"default"` // language used until set language / --locale picks one (e.g. en)
}

// CloudConfig holds settings for FlutterProbe Cloud integration and cloud device farm providers.
type CloudConfig struct {
	URL         string            `yaml:"url"`         // cloud API base URL (must be configured by the user)
	Token       string            `yaml:"token"`       // API key for cloud authentication (supports ${ENV_VAR} syntax)
	Provider    string            `yaml:"provider"`    // cloud device farm provider: browserstack, aws, saucelabs, lambdatest, firebase (deprecated by its vendor); none verified on a live account
	Credentials map[string]string `yaml:"credentials"` // provider-specific credentials (e.g. username, access_key)
	App         string            `yaml:"app"`         // path to .apk/.ipa to upload to the cloud provider
	Devices     []string          `yaml:"devices"`     // target device names for cloud testing
	Relay       RelayConfig       `yaml:"relay"`       // WebSocket relay settings for cloud device farms
}

// RelayConfig controls the ProbeRelay WebSocket relay for cloud device farms.
type RelayConfig struct {
	Enabled        *bool         `yaml:"enabled"`         // auto when using cloud provider (nil = auto)
	TTL            int           `yaml:"ttl"`             // session TTL in seconds (default: 600)
	ConnectTimeout time.Duration `yaml:"connect_timeout"` // max time to wait for agent to connect to relay (default: 60s)
}

// AIConfig holds settings for LLM-powered features (test generation, selector proposals,
// `with ai` visual assertions).
type AIConfig struct {
	APIKey   string        `yaml:"api_key"`  // provider API key (supports ${ENV_VAR} syntax). Not required for provider: local.
	Model    string        `yaml:"model"`    // model name (default: claude-sonnet-4-20250514). Required, no default, for provider: local.
	Provider string        `yaml:"provider"` // "with ai" assertion provider: openai | anthropic | local — no default, must be set explicitly
	Endpoint string        `yaml:"endpoint"` // OpenAI-compatible base URL (e.g. http://localhost:11434/v1) for provider: local; supports ${ENV_VAR}
	Redact   []RedactRule  `yaml:"redact"`   // screenshot regions to black out before any "with ai" call
	Timeout  time.Duration `yaml:"timeout"`  // per-request HTTP timeout for AI provider calls (default: 60s). Raise for slow local models.
	// Vision: set false for a text-only model (many small local models have no
	// image support). `see "..." with ai` is then judged against the screen's
	// visible texts/keys instead of a screenshot; `assert no visual defects` and
	// `read ... with ai` need pixels and report that clearly. Unset = true.
	Vision *bool `yaml:"vision"`
}

// VisionEnabled reports whether the configured model is treated as
// vision-capable (the default).
func (c AIConfig) VisionEnabled() bool { return c.Vision == nil || *c.Vision }

// Configured reports whether enough of the ai: block is set for a "with ai"
// step to actually run. A provider alone isn't enough for the cloud
// providers (they need an api_key); provider: local needs no api_key since
// the request never leaves the host, so it's "configured" with just a
// provider set (an endpoint is required too, but that's checked separately
// since a bad/missing endpoint is a distinct, more specific error).
func (c AIConfig) Configured() bool {
	if c.Provider == "" {
		return false
	}
	if c.Provider == "local" {
		return true
	}
	return c.APIKey != ""
}

// RedactRule identifies a widget whose on-screen bounding box is blacked out
// in the screenshot that the AI steps (`with ai`, the defects check, `read with ai`) and --analyze send to a provider.
type RedactRule struct {
	Selector string `yaml:"selector"` // ProbeScript selector text, e.g. "#credit_card_field" or "Card Number"
}

// ResolveEnvVar expands ${ENV_VAR} syntax in a string value. Used for
// probe.yaml fields that accept secrets (ai.api_key, cloud.token, etc.) so
// they can be supplied via environment rather than committed to the file.
func ResolveEnvVar(s string) string {
	if strings.HasPrefix(s, "${") && strings.HasSuffix(s, "}") {
		envName := s[2 : len(s)-1]
		if v := os.Getenv(envName); v != "" {
			return v
		}
	}
	return s
}

// WebConfig is the Flutter web run (`probe test --web-dir`). Both values are paths, relative to the folder probe runs in; a flag or PROBE_CHROME wins.
type WebConfig struct {
	Dir        string `yaml:"dir"`         // the profile build of the app (flutter build web --profile --dart-define=PROBE_AGENT=true); a run with it set is a web run
	ChromePath string `yaml:"chrome_path"` // Google Chrome to use; empty finds the installed one (nothing is downloaded)
	// WindowSize is the size of the page, "WIDTHxHEIGHT" in CSS pixels (default 1280x800). Pictures have this size. --window-size wins.
	WindowSize string `yaml:"window_size"`
}

// ToolsConfig holds paths to external tools. Empty means "find in PATH".
// Useful for CI/CD pipelines or non-standard installations.
type ToolsConfig struct {
	ADB     string `yaml:"adb"`     // e.g. "/home/ci/android-sdk/platform-tools/adb"
	Flutter string `yaml:"flutter"` // e.g. "/opt/flutter/bin/flutter"
}

type ProjectConfig struct {
	Name string `yaml:"name"`
	App  string `yaml:"app"` // bundle id / package name
	// LaunchArguments are passed to every launch of the app: process arguments on iOS, intent extras on Android ("key=value" is a string extra, a bare "key" a true boolean one).
	LaunchArguments []string `yaml:"launch_arguments"`
}

type DefaultsConfig struct {
	Platform                string        `yaml:"platform"`                   // android | ios | both
	Timeout                 time.Duration `yaml:"timeout"`                    // per-step timeout
	Screenshots             string        `yaml:"screenshots"`                // always | on_failure | never
	VideoEnabled            bool          `yaml:"video"`                      // enable video recording
	RetryFailedTests        int           `yaml:"retry_failed_tests"`         // number of retries for failed tests
	TestTimeout             time.Duration `yaml:"test_timeout"`               // wall-clock limit per test attempt (e.g. 90s); 0 = off. A test that runs past it fails with "test exceeded 90s". Overridden by --test-timeout.
	GrantPermissionsOnClear bool          `yaml:"grant_permissions_on_clear"` // auto-grant all permissions after clear app data
	DisableAnimations       bool          `yaml:"disable_animations"`         // set timeDilation to 0.001 (animations end within a frame); 0 is not a valid Flutter value
	Smooth                  bool          `yaml:"smooth"`                     // make a run nice to watch: a visible tap press, text typed a few characters at a time, animated scrolls. Slower. --smooth turns it on for a run
	Match                   string        `yaml:"match"`                      // text matching: "exact" (default, case-sensitive substring), "loose" (fold case, accents, apostrophes, whitespace) or "whole" (the selector text must equal the whole text of the widget, like Maestro; a step's own `exact`/`regex` wins). Overridden by --match-loose / --match-whole.
	CrashEvidence           bool          `yaml:"crash_evidence"`             // when a step loses its connection and the app died (Android, iOS simulator), keep why: the exit reason and the crash text, masked, as one line for the failed test. --crash-evidence turns it on for a run. Off by default
	ClearDataBeforeEachTest bool          `yaml:"clear_data_before_each_test"` // wipe the app's data and relaunch before every test, so each starts from a clean state (default: off). Asked once per run, like `clear app data`: --yes, or "clear-data-without-asking" on a simulator or emulator (`probe prefs`), answers it. Overridden by --clear-data-before-each-test.
	CloseKeyboard           bool          `yaml:"close_keyboard_before_action"` // tap, long press, double tap and type into close the on-screen keyboard first when the target lies under it, instead of failing the step (default: off, the step fails and says the target is under the keyboard). Overridden by --close-keyboard-before-action.
	ScreenshotSource        string        `yaml:"screenshot_source"`          // what screenshots show: auto (default: the device's whole screen for `take screenshot` and the failure frame on a local simulator or emulator, the Flutter surface elsewhere; `compare screenshot` keeps the surface), device or app (the Flutter surface only). Overridden by --screenshot-source (FP-278)
	RecordKeepPauses        bool          `yaml:"record_keep_pauses"`         // `probe record` and Studio's recorder write the person's idle gaps between actions as `wait N seconds` (default: off: a pause writes nothing, or `wait until "X" appears` before a tap on X). Overridden by `probe record --keep-pauses`.
	ImplicitWait            time.Duration `yaml:"implicit_wait"`              // retry tap/type/see/... on "not found" for up to this long before failing (default: 0 = off). Overridden by --implicit-wait.
	IncludeTags             []string      `yaml:"include_tags"`               // run only tests carrying any of these tags (OR, case and a leading "@" ignored). Replaced as a whole by --include-tags / --tag.
	ExcludeTags             []string      `yaml:"exclude_tags"`               // skip tests carrying any of these tags, applied after include_tags. Replaced as a whole by --exclude-tags.
}

// AgentConfig controls the ProbeAgent WebSocket connection.
type AgentConfig struct {
	Port              int           `yaml:"port"`                // host-side WebSocket port for connecting to the agent (default: 48686)
	PortSet           bool          `yaml:"-"`                  // agent.port was written in probe.yaml with a value other than 0: the person chose it (on a single-device run, an iOS simulator app that does not listen on it is an error)
	DevicePort        int           `yaml:"device_port"`         // on-device port the agent listens on (default: same as port). Set differently for parallel runs with adb forward.
	DialTimeout       time.Duration `yaml:"dial_timeout"`        // max time to establish a WebSocket connection (default: 30s)
	PingInterval      time.Duration `yaml:"ping_interval"`       // interval between WebSocket keepalive pings (default: 5s)
	TokenReadTimeout  time.Duration `yaml:"token_read_timeout"`  // max time to wait for the agent to emit its auth token (default: 30s)
	ReconnectDelay    time.Duration `yaml:"reconnect_delay"`     // delay after app restart before attempting WebSocket reconnect (default: 2s)
	ReconnectAttempts int           `yaml:"reconnect_attempts"`  // max auto-reconnect attempts after a connection drop mid-test (default: 4)
	ReconnectBackoff  time.Duration `yaml:"reconnect_backoff"`   // base delay for exponential reconnect backoff: delay = base << (attempt-1), capped at 8s, ±20% jitter (default: 1s)
	DriverPort        int           `yaml:"driver_port"`         // loopback port of the iOS system-dialog driver, 1024-65535 (default: derived from the simulator UDID, 48790-48989). Pin it when a port range is reserved per test lane. Overridden by --driver-port.
	LaunchTimeout     time.Duration `yaml:"launch_timeout"`      // max time for `restart the app`/`clear app data` to force-stop, relaunch, and reconnect — distinct from dial_timeout/token_read_timeout since a real app's cold-launch path (e.g. Firebase App Check init) can cost far more than a warm reconnect (default: 120s)
}

// DeviceConfig controls emulator/simulator startup and polling.
type DeviceConfig struct {
	EmulatorBootTimeout  time.Duration `yaml:"emulator_boot_timeout"`  // max time to wait for an Android emulator to boot (default: 120s)
	SimulatorBootTimeout time.Duration `yaml:"simulator_boot_timeout"` // max time to wait for an iOS simulator to boot (default: 60s)
	BootPollInterval     time.Duration `yaml:"boot_poll_interval"`     // how often to check if the device is ready (default: 2s)
	TokenFileRetries     int           `yaml:"token_file_retries"`     // number of attempts to read the token from file before falling back to log stream (default: 5)
	RestartDelay         time.Duration `yaml:"restart_delay"`          // delay after force-stopping an app before relaunching (default: 500ms)
	IOSDeviceID          string        `yaml:"ios_device_id"`          // preferred iOS simulator/device UDID (overridden by --device flag)
	AndroidDeviceID      string        `yaml:"android_device_id"`      // preferred Android emulator/device serial (overridden by --device flag)
}

// VideoConfig controls device screen recording.
type VideoConfig struct {
	Resolution         string        `yaml:"resolution"`          // Android screenrecord resolution, e.g. "720x1280" (default: "720x1280")
	Framerate          int           `yaml:"framerate"`           // frames per second for screencap-based video stitching (default: 2)
	ScreenrecordCycle  time.Duration `yaml:"screenrecord_cycle"`  // interval to restart Android screenrecord to avoid the 180s limit (default: 170s)
}

// VisualConfig controls visual regression testing.
type VisualConfig struct {
	Threshold  float64 `yaml:"threshold"`   // max allowed percentage of differing pixels, e.g. 0.5 means 0.5% (default: 0.5)
	PixelDelta int     `yaml:"pixel_delta"` // per-pixel color distance threshold on a 0–255 scale; differences below this are ignored (default: 8)
	// RequireBaseline makes `compare screenshot` fail when its baseline image does not exist, instead of saving the screenshot as the
	// baseline and passing (the default). --visual-require-baseline sets it for one run.
	RequireBaseline bool `yaml:"require_baseline"`
}

type DeviceEntry struct {
	Name   string `yaml:"name"`
	Serial string `yaml:"serial"` // emulator-5554 | auto
}

// Default returns the configuration `probe` runs with when there is no probe.yaml: the built-in defaults, and nothing from any folder.
func Default() *Config {
	cfg := defaultConfig
	return &cfg
}

var defaultConfig = Config{
	Defaults: DefaultsConfig{
		Platform:         "android",
		Timeout:          30 * time.Second,
		Screenshots:      "on_failure",
		VideoEnabled:     false,
		RetryFailedTests: 0,
	},
	Agent: AgentConfig{
		Port:              48686,
		DialTimeout:       30 * time.Second,
		PingInterval:      5 * time.Second,
		TokenReadTimeout:  30 * time.Second,
		ReconnectDelay:    2 * time.Second,
		ReconnectAttempts: 4,
		ReconnectBackoff:  1 * time.Second,
		LaunchTimeout:     120 * time.Second,
	},
	Device: DeviceConfig{
		EmulatorBootTimeout:  120 * time.Second,
		SimulatorBootTimeout: 60 * time.Second,
		BootPollInterval:     2 * time.Second,
		TokenFileRetries:     5,
		RestartDelay:         500 * time.Millisecond,
	},
	Video: VideoConfig{
		Resolution:        "720x1280",
		Framerate:         2,
		ScreenrecordCycle: 170 * time.Second,
	},
	Visual: VisualConfig{
		Threshold:  0.5,
		PixelDelta: 8,
	},
	Recipes: "tests/recipes",
	Reports: "reports",
}

// Load reads probe.yaml from the given directory. Falls back to defaults if missing.
func Load(dir string) (*Config, error) {
	return LoadFile(dir + "/probe.yaml")
}

// LoadFile reads a specific YAML config file. Falls back to defaults if the file doesn't exist.
// This allows platform-specific configs like probe.ios.yaml or probe.android.yaml.
func LoadFile(path string) (*Config, error) {
	cfg, iosErr, err := loadFile(path)
	if err != nil {
		return nil, err
	}
	if iosErr != nil {
		return nil, iosErr
	}
	return cfg, nil
}

// IOSDeviceIDError is the error of a device.ios_device_id that is not a simulator or a device UDID.
type IOSDeviceIDError struct {
	ID   string // the value as written
	Path string // the probe.yaml it is in
}

func (e *IOSDeviceIDError) Error() string {
	return fmt.Sprintf("invalid device.ios_device_id %q in %s: use the UDID of a simulator or of a device, as `probe device list` shows it (or xcrun simctl list devices / xcrun devicectl list devices)", e.ID, e.Path)
}

// LoadForRepair reads probe.yaml from dir like Load, except that a device.ios_device_id that is not a UDID does not fail the load: the
// value is kept in the config and its error is returned on its own (iosErr), every other rule still fails the load. It is for an editor that
// must show the value so it can be fixed (Studio's Settings); a run never uses it.
func LoadForRepair(dir string) (cfg *Config, iosErr *IOSDeviceIDError, err error) {
	return loadFile(dir + "/probe.yaml")
}

func loadFile(path string) (*Config, *IOSDeviceIDError, error) {
	cfg := defaultConfig

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &cfg, nil, nil
		}
		return nil, nil, fmt.Errorf("reading %s: %w", path, err)
	}

	cfg.Agent.Port = 0 // so that a port in the file can be told from the default; applyDefaults puts the default back
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	cfg.Source = path
	if abs, err := filepath.Abs(path); err == nil {
		cfg.Source = abs
	}
	cfg.Agent.PortSet = cfg.Agent.Port != 0

	// Apply defaults for zero-valued fields that were not set in YAML
	applyDefaults(&cfg)

	// Validate security-sensitive fields
	if cfg.Project.App != "" && !validAppID.MatchString(cfg.Project.App) {
		return nil, nil, fmt.Errorf("invalid project.app %q: must be alphanumeric with dots/underscores (e.g. com.example.myapp)", cfg.Project.App)
	}

	// project.launch_arguments end up in device launch commands: none may be empty or hold a control character.
	for i, a := range cfg.Project.LaunchArguments {
		if a == "" || strings.IndexFunc(a, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return nil, nil, fmt.Errorf("invalid project.launch_arguments[%d]: must be non-empty text without control characters", i)
		}
	}

	// device.ios_device_id becomes a simulator or device id, and a simulator id shapes host paths: only a UDID is accepted.
	var iosErr *IOSDeviceIDError
	if id := cfg.Device.IOSDeviceID; id != "" && !ios.ValidSimulatorUDID(id) && !ios.ValidDeviceUDID(id) {
		iosErr = &IOSDeviceIDError{ID: id, Path: path}
	}

	if p := cfg.Agent.DriverPort; p != 0 && (p < 1024 || p > 65535) {
		return nil, nil, fmt.Errorf("invalid agent.driver_port %d: use a value between 1024 and 65535", p)
	}

	if cfg.ProbeVersion != "" {
		if _, err := ParseProbeVersion(cfg.ProbeVersion); err != nil {
			return nil, nil, fmt.Errorf("invalid probe_version in %s: %w", path, err)
		}
	}

	return &cfg, iosErr, nil
}

// AgentDevicePort returns the on-device port the agent listens on.
// Defaults to Port if DevicePort is not explicitly set.
func (a *AgentConfig) AgentDevicePort() int {
	if a.DevicePort != 0 {
		return a.DevicePort
	}
	return a.Port
}

// ValidateDeviceSerial checks that a device serial/UDID is safe to pass to shell commands.
func ValidateDeviceSerial(serial string) error {
	if serial == "" {
		return fmt.Errorf("device serial is empty")
	}
	if !validDeviceSerial.MatchString(serial) {
		return fmt.Errorf("invalid device serial %q: contains unsafe characters", serial)
	}
	return nil
}

// applyDefaults fills in zero-valued fields with sensible defaults so that
// a partial probe.yaml doesn't result in broken zero values.
func applyDefaults(cfg *Config) {
	d := defaultConfig

	if cfg.Defaults.Timeout == 0 {
		cfg.Defaults.Timeout = d.Defaults.Timeout
	}
	if cfg.Defaults.Screenshots == "" {
		cfg.Defaults.Screenshots = d.Defaults.Screenshots
	}
	if cfg.Defaults.Platform == "" {
		cfg.Defaults.Platform = d.Defaults.Platform
	}

	if cfg.Agent.Port == 0 {
		cfg.Agent.Port = d.Agent.Port
	}
	if cfg.Agent.DialTimeout == 0 {
		cfg.Agent.DialTimeout = d.Agent.DialTimeout
	}
	if cfg.Agent.PingInterval == 0 {
		cfg.Agent.PingInterval = d.Agent.PingInterval
	}
	if cfg.Agent.TokenReadTimeout == 0 {
		cfg.Agent.TokenReadTimeout = d.Agent.TokenReadTimeout
	}
	if cfg.Agent.ReconnectDelay == 0 {
		cfg.Agent.ReconnectDelay = d.Agent.ReconnectDelay
	}
	if cfg.Agent.ReconnectAttempts == 0 {
		cfg.Agent.ReconnectAttempts = d.Agent.ReconnectAttempts
	}
	if cfg.Agent.ReconnectBackoff == 0 {
		cfg.Agent.ReconnectBackoff = d.Agent.ReconnectBackoff
	}
	if cfg.Agent.LaunchTimeout == 0 {
		cfg.Agent.LaunchTimeout = d.Agent.LaunchTimeout
	}

	if cfg.Device.EmulatorBootTimeout == 0 {
		cfg.Device.EmulatorBootTimeout = d.Device.EmulatorBootTimeout
	}
	if cfg.Device.SimulatorBootTimeout == 0 {
		cfg.Device.SimulatorBootTimeout = d.Device.SimulatorBootTimeout
	}
	if cfg.Device.BootPollInterval == 0 {
		cfg.Device.BootPollInterval = d.Device.BootPollInterval
	}
	if cfg.Device.TokenFileRetries == 0 {
		cfg.Device.TokenFileRetries = d.Device.TokenFileRetries
	}
	if cfg.Device.RestartDelay == 0 {
		cfg.Device.RestartDelay = d.Device.RestartDelay
	}

	if cfg.Video.Resolution == "" {
		cfg.Video.Resolution = d.Video.Resolution
	}
	if cfg.Video.Framerate == 0 {
		cfg.Video.Framerate = d.Video.Framerate
	}
	if cfg.Video.ScreenrecordCycle == 0 {
		cfg.Video.ScreenrecordCycle = d.Video.ScreenrecordCycle
	}

	if cfg.Visual.Threshold == 0 {
		cfg.Visual.Threshold = d.Visual.Threshold
	}
	if cfg.Visual.PixelDelta == 0 {
		cfg.Visual.PixelDelta = d.Visual.PixelDelta
	}

	if cfg.Recipes == "" {
		cfg.Recipes = d.Recipes
	}
	if cfg.Reports == "" {
		cfg.Reports = d.Reports
	}
}

// RelayTTL returns the relay session TTL in seconds, defaulting to 600 (10 min).
func (r *RelayConfig) RelayTTL() int {
	if r.TTL > 0 {
		return r.TTL
	}
	return 600
}

// RelayConnectTimeout returns the relay agent connect timeout, defaulting to 60s.
func (r *RelayConfig) RelayConnectTimeout() time.Duration {
	if r.ConnectTimeout > 0 {
		return r.ConnectTimeout
	}
	return 60 * time.Second
}

// RelayEnabled returns whether relay mode is enabled. When nil (auto),
// relay is enabled when a cloud provider is configured.
func (r *RelayConfig) RelayEnabled(hasCloudProvider bool) bool {
	if r.Enabled != nil {
		return *r.Enabled
	}
	return hasCloudProvider
}

// DefaultYAML returns the content written by `probe init`.
const DefaultYAML = `project:
  name: "My Flutter App"
  app: com.example.myapp

defaults:
  platform: android        # android | ios | both
  timeout: 30s             # per-step timeout
  screenshots: on_failure  # always | on_failure | never
  screenshot_source: auto  # auto | device | app: what a screenshot shows (auto = the device's whole screen on a local simulator or emulator, the Flutter surface elsewhere)
  video: false             # record device screen during test runs
  retry_failed_tests: 0    # re-run a failing test up to this many extra times (0 = off)

# ProbeAgent WebSocket connection settings
agent:
  port: 48686              # port the on-device agent listens on
  dial_timeout: 30s        # max time to establish a WebSocket connection
  ping_interval: 5s        # WebSocket keepalive ping interval
  token_read_timeout: 30s  # max time to wait for the agent auth token
  reconnect_delay: 2s      # delay after app restart before reconnecting
  # driver_port: 48800    # loopback port of the iOS system-dialog driver (1024-65535); default is derived per simulator. --driver-port wins
  launch_timeout: 120s     # max time for restart/clear-data to force-stop, relaunch, and reconnect — raise this if your app has an expensive cold-launch path (e.g. Firebase App Check init)

# Emulator / simulator startup settings
device:
  emulator_boot_timeout: 120s   # max time for an Android emulator to boot
  simulator_boot_timeout: 60s   # max time for an iOS simulator to boot
  boot_poll_interval: 2s        # polling interval while waiting for boot
  token_file_retries: 5         # file-read attempts before falling back to log stream
  restart_delay: 500ms          # delay after force-stop before relaunch
  # ios_device_id: ""           # preferred iOS simulator/device UDID (overridden by --device)
  # android_device_id: ""       # preferred Android emulator/device serial (overridden by --device)

# Video recording settings
video:
  resolution: "720x1280"        # Android screenrecord resolution (WxH)
  framerate: 2                  # FPS for screencap-based video stitching
  screenrecord_cycle: 170s      # restart interval to avoid Android's 180s limit

# Visual regression testing
visual:
  threshold: 0.5                # max allowed pixel diff percentage (0.5 = 0.5%)
  pixel_delta: 8                # per-pixel color distance threshold (0–255)
  require_baseline: false       # true: a missing baseline image fails the step instead of being created from the screenshot

devices:
  - name: Pixel 7 Emulator
    serial: emulator-5554
  - name: iPhone 15 Sim
    serial: auto

tools:
  adb: ""                  # absolute path to adb outside this repository (empty = find in PATH)
  flutter: ""              # absolute path to flutter outside this repository (empty = find in PATH)

# AI-powered visual assertions (optional — bring your own provider key).
# "see "<assertion>" with ai" only works once this is configured; there is
# no default provider and nothing is sent anywhere unless you set this AND
# use "with ai" explicitly in a test. Direct calls to the provider you pick
# below — never relayed through a FlutterProbe-operated service.
# ai:
#   provider: anthropic                # openai | anthropic | local — required, no default
#   api_key: ${ANTHROPIC_API_KEY}      # or OPENAI_API_KEY for provider: openai; not used for provider: local
#   redact:                            # black out these widgets in the screenshot the AI steps and --analyze send to the provider
#     - selector: "#credit_card_field"
#
# provider: local — nothing leaves the device/host at all. Points at any OpenAI-compatible
# local server (e.g. Ollama, LM Studio):
# ai:
#   provider: local
#   endpoint: http://localhost:11434/v1  # OpenAI-compatible base URL — required for provider: local
#   model: llava                         # required — no default; must be a vision-capable model your server has loaded
#   timeout: 90s                         # default: 60s. Large local reasoning models can take longer than that per call.

recipes_folder: tests/recipes
reports_folder: reports

environment:
  API_BASE: "http://localhost:8080"
  TEST_USER: "admin@test.com"
`
