package runner

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/devsettings"
	"github.com/alphawavesystems/flutter-probe/internal/ios"
	"github.com/alphawavesystems/flutter-probe/internal/locale"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// ConfirmFunc is called before destructive operations. It receives a description
// of what will happen and returns true if the user approves. In CI/CD mode,
// this is bypassed by setting AllowClearData.
type ConfirmFunc func(message string) bool

// ClearGate answers `clear app data` on the lanes of a parallel or composite run, which have nobody to ask. Yes is --yes: every lane may
// clear. Lane gives the confirmation of one lane, by platform and serial. It must never prompt, and it returns true only where the person
// has allowed the wipe without a question (the cli builds it from the setting and the device's verification). A nil Lane refuses.
type ClearGate struct {
	Yes  bool
	Lane func(platform device.Platform, serial string) ConfirmFunc
	// GrantOnClear is whether a lane grants the app's permissions again after a clear: GrantAfterClear decides it once per run.
	GrantOnClear bool
}

// GrantAfterClear is whether the app's permissions are granted again after a clear: on when --yes or probe.yaml asks, and never with
// --no-grant-on-clear. It is the one rule every device context follows: a single device, a parallel lane and a composite device.
func GrantAfterClear(allowClearData, cfgGrant, noGrant bool) bool {
	return (allowClearData || cfgGrant) && !noGrant
}

// AnswersWithoutQuestion is the one rule that answers a clear without asking: the person's setting for simulators and emulators is on, and the
// device is verified as one. disposable is called only when the setting is on, so the device is checked only when a question would be asked.
// A physical device, a Wi-Fi connection and a device that cannot be classified are never answered this way.
func AnswersWithoutQuestion(setting bool, disposable func() bool) bool {
	return setting && disposable()
}

// ApplyClearGate sets how this context answers `clear app data` on a lane: --yes, and the lane's confirmation. It never prompts, and a
// refused wipe is the hint. Every lane of a parallel or composite run gets its context from here, so the gate is set in one place.
func (dc *DeviceContext) ApplyClearGate(g ClearGate) {
	dc.AllowClearData = g.Yes
	dc.GrantPermissionsOnClear = g.GrantOnClear
	dc.NoPrompt = true
	dc.Confirm = nil
	if g.Lane != nil {
		dc.Confirm = g.Lane(dc.Platform, dc.Serial)
	}
}

// DeviceContext holds device-level information needed for platform operations
// that bypass the Dart agent (restart, clear data). These operations kill
// the running app, so they handle reconnection transparently.
type DeviceContext struct {
	launched                atomic.Bool // FP-279: this context has started the app (a restart, a launch); until then the app may sit behind another app (see TakeNeverLaunched)
	homePressed             atomic.Bool // FP-256: `press home` sent the app to the background; the next `open the app` brings it back (see TakeHomePressed)
	Manager                 *device.Manager
	Serial                  string // ADB serial or iOS UDID
	Platform                device.Platform
	AppID                   string        // bundle ID / package name
	Port                    int           // host-side agent port (default 48686)
	DevicePort              int           // on-device agent port (default: same as Port)
	IsPhysical              bool          // true for physical devices (vs emulator/simulator)
	UseHTTP                 bool          // if true, use HTTP POST instead of WebSocket for reconnection
	AgentHost               string        // agent host IP (default "127.0.0.1"; set to device IP for WiFi)
	AllowClearData          bool          // if true, skip confirmation for clear app data (CI/CD mode)
	Confirm                 ConfirmFunc   // interactive confirmation callback (nil = deny destructive ops unless AllowClearData)
	NoPrompt                bool          // a lane of a parallel or composite run: nobody is there to ask, so a refused answer is the hint, not "cancelled"
	GrantPermissionsOnClear bool          // if true, auto-grant all permissions after clearing data
	ReconnectDelay          time.Duration // delay after app restart before reconnecting WebSocket (default 2s)
	RestartDelay            time.Duration // delay after force-stop before relaunching (default 500ms)
	TokenReadTimeout        time.Duration // max time to wait for agent token during reconnect (default 30s)
	DialTimeout             time.Duration // max time to establish WebSocket connection (default 30s)
	DriverPort              int           // iOS system-dialog driver port (0 = derived from the simulator UDID)
	CLIVersion              string        // running probe binary's version, sent during the reconnect handshake
	LaunchArgs              []string      // launch_arguments of probe.yaml: passed to every launch of the app (iOS: process arguments; Android: intent extras)
	launchedWith            []string      // FP-262: the launch arguments the OS was last given by startApp, reported to the agent after a connect
	Language                string        // app language set by `set language` / --locale ("" = device default)

	// CrashEvidence turns on crash evidence for this run (defaults.crash_evidence, --crash-evidence): see crash_evidence.go. CrashADB runs its adb commands (nil uses
	// Manager's adb) and CrashPoll is the wait between two looks at a device whose app has no process yet (zero means 300 ms); tests set fakes.
	CrashEvidence bool
	CrashADB      device.AdbRunner
	CrashPoll     time.Duration
	// CrashHost runs the host commands of the simulator's crash look (xcrun; nil runs the real one) and CrashReportsDir is the folder the system writes crash reports to
	// (empty is the user's ~/Library/Logs/DiagnosticReports); tests set fakes. A physical iPhone has no crash evidence.
	CrashHost       device.HostRunner
	CrashReportsDir string
	seenCrashes     seenCrashes // the exit entries this run has already looked at

	clip clipboardTaint // see clipboardTaint: the clipboard of this device holds a tainted value

	// Follower follows the agent to the port the app under test listens on (Android). The connect that made the context sets it, else it is made on first use
	// (portFollower). Guarded by followMu.
	Follower *device.PortFollower
	followMu sync.Mutex

	sysMu     sync.Mutex
	sysDriver sysdialog.Driver // lazily created by SystemDriver, shared by all steps of the run

	// WebViewADB runs the adb commands of the WebView steps; nil uses Manager's adb. WebViewOpen opens the page of one WebView step; nil
	// opens the real one over adb and the DevTools socket. Tests set fakes.
	WebViewADB  device.AdbRunner
	WebViewOpen WebViewOpener

	// SettingsRun runs the host commands of the settings steps (`set appearance`, `set airplane mode`). nil runs the real
	// adb and xcrun; tests set a fake.
	SettingsRun devsettings.Runner
}

// NewDeviceContext builds the device context of one device. Every builder of a DeviceContext calls it, so the physical
// question is asked once, here, and no builder can leave IsPhysical unset. The builder fills in its own fields after it.
// A nil manager cannot answer, so the device counts as physical.
func NewDeviceContext(ctx context.Context, m *device.Manager, platform device.Platform, serial string) *DeviceContext {
	isPhysical := true
	if m != nil {
		isPhysical = m.IsPhysical(ctx, platform, serial)
	}
	return &DeviceContext{
		Manager:    m,
		Serial:     serial,
		Platform:   platform,
		IsPhysical: isPhysical,
	}
}

// ConnFacts is what the caller of NewConfiguredDeviceContext knows about this connection that probe.yaml does not. It carries no
// secret (no token, no key): its String form is safe to log.
type ConnFacts struct {
	AgentHost      string      // device IP for Wi-Fi mode ("" = local)
	Port           int         // host-side agent port; 0 takes cfg.Agent.Port
	DevicePort     int         // on-device agent port; 0 takes cfg.Agent.AgentDevicePort()
	AllowClearData bool        // skip the confirmation for clear app data (--yes)
	NoGrantOnClear bool        // --no-grant-on-clear
	Confirm        ConfirmFunc // asks before a destructive step; nil denies unless AllowClearData
}

// String lists the facts without the callback's identity, so a log line never holds more than the host, the ports and the two flags.
func (f ConnFacts) String() string {
	return fmt.Sprintf("host=%q port=%d devicePort=%d allowClearData=%v noGrantOnClear=%v confirm=%v", f.AgentHost, f.Port, f.DevicePort, f.AllowClearData, f.NoGrantOnClear, f.Confirm != nil)
}

// NewConfiguredDeviceContext builds the device context of one connection from probe.yaml and the facts of the connection. It is the one
// place that maps configuration to a DeviceContext: `probe test` and Studio both call it, so a field set for one is set for the other.
func NewConfiguredDeviceContext(ctx context.Context, m *device.Manager, cfg *config.Config, platform device.Platform, serial string, f ConnFacts) *DeviceContext {
	dc := NewDeviceContext(ctx, m, platform, serial)
	dc.UseHTTP = dc.IsPhysical // physical devices use the HTTP fallback
	dc.DriverPort = cfg.Agent.DriverPort
	dc.AppID = cfg.Project.App
	dc.LaunchArgs = cfg.Project.LaunchArguments
	dc.Port = cfg.Agent.Port
	if f.Port != 0 {
		dc.Port = f.Port
	}
	dc.DevicePort = cfg.Agent.AgentDevicePort()
	if f.DevicePort != 0 {
		dc.DevicePort = f.DevicePort
	}
	dc.AgentHost = f.AgentHost
	dc.AllowClearData = f.AllowClearData
	dc.Confirm = f.Confirm
	dc.GrantPermissionsOnClear = GrantAfterClear(f.AllowClearData, cfg.Defaults.GrantPermissionsOnClear, f.NoGrantOnClear)
	dc.CrashEvidence = cfg.Defaults.CrashEvidence
	dc.ReconnectDelay = cfg.Agent.ReconnectDelay
	dc.RestartDelay = cfg.Device.RestartDelay
	dc.TokenReadTimeout = cfg.Agent.TokenReadTimeout
	dc.DialTimeout = cfg.Agent.DialTimeout
	return dc
}

// SystemDriver returns the run's shared system-dialog driver, creating it on
// first use (this starts the iOS runner on a simulator, ~5s). Only steps that
// use system dialogs ever call it, so ordinary runs never pay for it.
func (dc *DeviceContext) SystemDriver(ctx context.Context) (sysdialog.Driver, error) {
	dc.sysMu.Lock()
	defer dc.sysMu.Unlock()
	if dc.sysDriver != nil {
		return dc.sysDriver, nil
	}
	version := dc.CLIVersion
	d, err := sysdialog.ForDevice(ctx, dc.Manager, dc.Serial, dc.Platform, sysdialog.IOSOptions{
		Version:     version,
		AppID:       dc.AppID,
		Port:        dc.DriverPort,
		AutoInstall: true,
		Logf:        func(f string, a ...any) { fmt.Printf("    \033[36mℹ\033[0m  "+f+"\n", a...) },
	})
	if err != nil {
		return nil, err
	}
	dc.sysDriver = d
	return d, nil
}

// CloseSystemDriver stops the system-dialog driver if one was started.
func (dc *DeviceContext) CloseSystemDriver() {
	dc.sysMu.Lock()
	defer dc.sysMu.Unlock()
	if dc.sysDriver != nil {
		_ = dc.sysDriver.Close()
		dc.sysDriver = nil
	}
}

// reconnectDialOptions are the dial options every reconnect starts from: where the agent is, the token, the timeout, the hook that re-creates a vanished `adb forward`
// while dials are refused (another tool on the same adb server clearing forwards, an adb restart), and whether the port is this CLI's own forward.
func (dc *DeviceContext) reconnectDialOptions(token string) probelink.DialOptions {
	return probelink.DialOptions{
		Host:             dc.agentHost(),
		Port:             dc.Port,
		Token:            token,
		DialTimeout:      dc.dialTimeoutVal(),
		OnConnectRefused: dc.reforwardHook(),
		OnPortSuspect:    dc.portSuspectHook(),
		OwnAdbForward:    dc.ownAdbForward(),
	}
}

// portFollower returns the follower of this connection's agent port, made on first use from the configured device port when the connect that made the context did not
// set one. Nil off Android, without a device manager and for an HTTP agent: they have no adb forward to move.
func (dc *DeviceContext) portFollower() *device.PortFollower {
	if dc.Platform != device.PlatformAndroid || dc.Manager == nil || dc.UseHTTP {
		return nil
	}
	dc.followMu.Lock()
	defer dc.followMu.Unlock()
	if dc.Follower == nil {
		base := dc.DevicePort
		if base == 0 {
			base = dc.Port
		}
		dc.Follower = device.NewPortFollower(dc.Manager.ADB(), dc.Manager, dc.Serial, dc.AppID, dc.Port, base,
			func(msg string) { fmt.Printf("  \033[33m⚠\033[0m  [%s] %s\n", dc.serialShown(), msg) }, nil)
	}
	return dc.Follower
}

// portSuspectHook is the dial hook that looks for the app's own agent port after a failed dial (see probelink.DialOptions.OnPortSuspect); nil when there is no follower.
func (dc *DeviceContext) portSuspectHook() func(context.Context) bool {
	if f := dc.portFollower(); f != nil {
		return f.Suspect
	}
	return nil
}

// ownAdbForward reports whether the host side of the agent port is this CLI's own `adb forward`, as it is on every Android run: a dial error then never blames an
// adb forward for holding the port (reconnectHint says so when the forward belongs to another device).
func (dc *DeviceContext) ownAdbForward() bool { return dc.Platform == device.PlatformAndroid }

// agentHost returns the configured agent host or the default.
func (dc *DeviceContext) agentHost() string {
	if dc.AgentHost != "" {
		return dc.AgentHost
	}
	return "127.0.0.1"
}

// reconnectDelay returns the configured reconnect delay or the default.
func (dc *DeviceContext) reconnectDelay() time.Duration {
	if dc.ReconnectDelay > 0 {
		return dc.ReconnectDelay
	}
	// Android emulators need more time to boot the Flutter engine after restart
	if dc.Platform == device.PlatformAndroid {
		return 5 * time.Second
	}
	return 2 * time.Second
}

// restartDelay returns the configured restart delay or the default.
func (dc *DeviceContext) restartDelay() time.Duration {
	if dc.RestartDelay > 0 {
		return dc.RestartDelay
	}
	return 500 * time.Millisecond
}

// tokenReadTimeout returns the configured token read timeout or the default.
func (dc *DeviceContext) tokenTimeout() time.Duration {
	if dc.TokenReadTimeout > 0 {
		return dc.TokenReadTimeout
	}
	return 30 * time.Second
}

// dialTimeoutVal returns the configured dial timeout or the default.
func (dc *DeviceContext) dialTimeoutVal() time.Duration {
	if dc.DialTimeout > 0 {
		return dc.DialTimeout
	}
	return 30 * time.Second
}

// RestartApp force-stops the app and relaunches it. This preserves app data.
func (dc *DeviceContext) RestartApp(ctx context.Context) error {
	return dc.RestartAppWith(ctx, nil)
}

// iosKeychainSentence is said of an iOS simulator's clear. `simctl keychain reset` clears the keychain items of every app on the
// simulator, not only this app's. Measured on a scratch simulator: a container wipe leaves this app's keychain item, and the reset removes it.
const iosKeychainSentence = "It also resets the keychain of ALL apps on this simulator."

// iosKeychainHint is the same fact as a clause of the reason a wipe is refused.
const iosKeychainHint = "; it also resets the keychain of ALL apps on this simulator"

// askWipe is the one gate under every destructive wipe: nil when the wipe may go ahead, otherwise the error to fail with. --yes
// (AllowClearData) lets it through. Otherwise a context with a confirmation asks question, and a refused answer is "cancelled by user",
// or the hint to pass --yes when NoPrompt says nobody is there to ask. A context with no confirmation fails with the hint.
func (dc *DeviceContext) askWipe(what, reason, question string) error {
	if dc.AllowClearData {
		return nil
	}
	hint := fmt.Errorf("%s: this is a destructive operation that %s. "+
		"pass --yes (-y) to `probe test` to permit this (no terminal to ask on), or run interactively", what, reason)
	if dc.Confirm == nil {
		return hint
	}
	if !dc.Confirm(question) {
		if dc.NoPrompt {
			return hint
		}
		return fmt.Errorf("%s: cancelled by user", what)
	}
	return nil
}

// beforeEveryTest is the words that say when a per-test wipe happens, in its question and in every line that says it was answered without one.
const beforeEveryTest = "BEFORE EVERY TEST"

// IsBeforeEachTestQuestion says whether a clear question is the one for "clear data before each test" (as opposed to a `clear app data` step), so
// a line that says it was answered without asking can say when the wipe happens.
func IsBeforeEachTestQuestion(message string) bool { return strings.Contains(message, beforeEveryTest) }

// AskClearData is the gate for a clear: the clear step, or the before-each question (perTest: its text names the package and device cleaned to one line and says it happens before every test). On an iOS
// simulator the question and the hint also say what the keychain reset takes with it.
func (dc *DeviceContext) AskClearData(perTest bool) error {
	what := "clear app data"
	if perTest {
		what = "clear data before each test"
	}
	app, serial := dc.appShown(), dc.serialShown() // text from the project and the device: one clean line in every message
	reason := "wipes all app data for " + app
	note := ""
	if dc.Platform == device.PlatformIOS {
		reason += iosKeychainHint
		note = " " + iosKeychainSentence
	}
	question := fmt.Sprintf("This will permanently delete ALL app data for %s on %s.\n"+
		"  SharedPreferences, databases, and files will be wiped.%s Continue?", app, serial, note)
	if perTest {
		question = fmt.Sprintf("This will permanently delete ALL app data for %s on %s "+beforeEveryTest+" of this run.\n"+
			"  SharedPreferences, databases, and files will be wiped each time.%s Continue?", app, serial, note)
	}
	return dc.askWipe(what, reason, question)
}

// AskReinstallForNotifications is the gate for the reinstall that resets an iOS simulator's notification decision. The reinstall deletes
// the app's data container, so it is asked the way a clear is. Its keychain items are kept: measured, they survive an uninstall.
func (dc *DeviceContext) AskReinstallForNotifications() error {
	app, serial := dc.appShown(), dc.serialShown()
	reason := fmt.Sprintf("reinstalls %s to reset its notification decision; this wipes ALL its app data (its keychain items are kept)", app)
	question := fmt.Sprintf("This will reinstall %s on %s to reset its notification decision.\n"+
		"  This wipes ALL its app data. Its keychain items are kept. Continue?", app, serial)
	return dc.askWipe("deny notifications", reason, question)
}

// ClearAppData clears all app storage and relaunches. This is a destructive
// operation that wipes SharedPreferences, databases, and all local files.
// It requires explicit opt-in via --allow-clear-data flag or interactive confirmation.
func (dc *DeviceContext) ClearAppData(ctx context.Context) error {
	// Physical iOS: skip immediately — no filesystem access, and attempting
	// clear would kill the app/agent before we can recover.
	if dc.Platform == device.PlatformIOS && dc.IsPhysical {
		fmt.Println("    \033[33m⚠\033[0m  clear app data is not supported on physical iOS devices — skipping")
		fmt.Println("       Workaround: uninstall and reinstall the app manually")
		return nil
	}

	// The gate for a data wipe: the step and every question asked before a run's wipes answer here.
	if err := dc.AskClearData(false); err != nil {
		return err
	}
	return dc.clearAppData(ctx)
}

// ClearAppDataConfirmed wipes the app's data and relaunches without asking: the caller has already asked (AskClearData). Physical iOS is skipped, as in ClearAppData.
func (dc *DeviceContext) ClearAppDataConfirmed(ctx context.Context) error {
	if dc.Platform == device.PlatformIOS && dc.IsPhysical {
		fmt.Println("    \033[33m⚠\033[0m  clear app data is not supported on physical iOS devices — skipping")
		return nil
	}
	return dc.clearAppData(ctx)
}

func (dc *DeviceContext) clearAppData(ctx context.Context) error {
	fmt.Printf("    \033[31m⚠\033[0m  Clearing all data for %s on %s\n", dc.appShown(), dc.serialShown())

	switch dc.Platform {
	case device.PlatformAndroid:
		// pm clear force-stops and wipes all data — this is the official Android mechanism
		if _, err := dc.Manager.ADB().ShellQ(ctx, dc.Serial,
			"pm", "clear", dc.AppID); err != nil {
			return fmt.Errorf("clear data: %w", err)
		}
		// Auto-grant permissions before relaunch to prevent OS permission dialogs
		if dc.GrantPermissionsOnClear {
			if err := dc.GrantAllPermissions(ctx); err != nil {
				fmt.Printf("    \033[33m⚠\033[0m  auto-grant permissions: %v\n", err)
			}
		}
		time.Sleep(dc.restartDelay())
		fmt.Printf("    \033[33m↻\033[0m  Relaunching %s...\n", dc.appShown())
		if err := dc.startApp(ctx, nil); err != nil {
			return fmt.Errorf("clear data: relaunch: %w", err)
		}

	case device.PlatformIOS:
		// Physical iOS already handled above (early return).
		simctl := dc.Manager.SimCtl()
		_ = simctl.Terminate(ctx, dc.Serial, dc.AppID)

		dataPath := simctl.AppDataPath(ctx, dc.Serial, dc.AppID)
		if err := dc.validateIOSDataPath(dataPath); err != nil {
			return fmt.Errorf("clear data: %w", err)
		}

		if dataPath != "" {
			// The preferences daemon holds NSUserDefaults in memory and writes them back
			// later: drop it before and after deleting the files, or the app relaunches
			// with its old preferences (an "already onboarded" flag survived a clear).
			_ = simctl.ResetPrefsDaemon(ctx, dc.Serial) // best effort: launchd restarts it; the kill reports a benign non-zero status
			if err := wipeIOSContainer(dataPath); err != nil {
				return fmt.Errorf("clear data: %w", err)
			}
			_ = simctl.ResetPrefsDaemon(ctx, dc.Serial) // best effort: launchd restarts it; the kill reports a benign non-zero status
			fmt.Printf("    \033[32m✓\033[0m  Cleared data container: %s\n", dataPath)
		}

		if err := simctl.KeychainReset(ctx, dc.Serial); err != nil {
			fmt.Printf("    \033[33m⚠\033[0m  keychain reset: %v\n", err)
		}

		if dc.GrantPermissionsOnClear {
			if err := dc.GrantAllPermissions(ctx); err != nil {
				fmt.Printf("    \033[33m⚠\033[0m  auto-grant permissions: %v\n", err)
			}
		}
		time.Sleep(dc.restartDelay())
		fmt.Printf("    \033[33m↻\033[0m  Relaunching %s...\n", dc.appShown())
		if err := dc.startApp(ctx, nil); err != nil {
			return fmt.Errorf("clear data: relaunch: %w", err)
		}
	}
	return nil
}

// validateIOSDataPath checks that a path returned by simctl get_app_container
// looks like a legitimate app container path before any deletion occurs.
func (dc *DeviceContext) validateIOSDataPath(dataPath string) error {
	if dataPath == "" {
		// App not installed or simctl failed — nothing to clear
		return nil
	}

	// Must be an absolute path
	if !strings.HasPrefix(dataPath, "/") {
		return fmt.Errorf("invalid data path (not absolute): %q", dataPath)
	}

	// Must contain CoreSimulator/Devices to be a legitimate simulator container
	if !strings.Contains(dataPath, "CoreSimulator/Devices") {
		return fmt.Errorf("data path does not look like a simulator container: %q", dataPath)
	}

	// Must contain the simulator UDID
	if !strings.Contains(dataPath, dc.Serial) {
		return fmt.Errorf("data path does not belong to device %s: %q", dc.serialShown(), dataPath)
	}

	// Must not be a root-level path (defense in depth)
	parts := strings.Split(strings.Trim(dataPath, "/"), "/")
	if len(parts) < 5 {
		return fmt.Errorf("data path is suspiciously short: %s", dataPath)
	}

	return nil
}

// AllowPermission grants a named permission to the app at the OS level: a short name (camera), a full Android id
// (android.permission.CAMERA) or a level (location always, location inuse, location never, photos limited on iOS).
func (dc *DeviceContext) AllowPermission(ctx context.Context, name string) error {
	return dc.applyPermission(ctx, name, device.PermAllow)
}

// UnsetPermission puts a permission back to "not asked yet" so the OS prompts again (FP-257): `pm revoke` plus clearing the user-set
// and user-fixed flags on Android, `simctl privacy reset` on an iOS simulator, a reinstall for iOS notifications.
func (dc *DeviceContext) UnsetPermission(ctx context.Context, name string) error {
	return dc.applyPermission(ctx, name, device.PermUnset)
}

// applyPermission is the one path allow, deny and unset take, so the name tables and the platform rules live in internal/device.
func (dc *DeviceContext) applyPermission(ctx context.Context, name string, action device.PermAction) error {
	switch dc.Platform {
	case device.PlatformAndroid:
		perms, act, err := device.ResolveAndroid(name, action)
		if err != nil {
			return err
		}
		raw := device.IsAndroidPermissionID(strings.TrimSpace(name))
		adb := dc.Manager.ADB()
		for _, perm := range perms {
			var perr error
			verb := "grant"
			switch act {
			case device.PermAllow:
				perr = adb.GrantPermission(ctx, dc.Serial, dc.AppID, perm)
			case device.PermDeny:
				verb = "revoke"
				perr = adb.RevokePermission(ctx, dc.Serial, dc.AppID, perm)
			default:
				verb = "reset"
				perr = adb.ResetPermission(ctx, dc.Serial, dc.AppID, perm)
			}
			if perr == nil {
				continue
			}
			if raw {
				// A full id the user typed: a typo or an id the app never declared must fail the step, not warn.
				return fmt.Errorf("%s %s: %w", verb, perm, perr)
			}
			// Some permissions do not exist on older API levels or are not declared by the app: warn, don't fail
			fmt.Printf("    \033[33m⚠\033[0m  %s %s: %v\n", verb, perm, perr)
		}
	case device.PlatformIOS:
		if dc.IsPhysical {
			fmt.Printf("    \033[33m⚠\033[0m  permission management is not supported on physical iOS devices — skipping\n")
			return nil
		}
		base, level := device.SplitPermissionName(name)
		if base == "notifications" {
			return dc.iosNotificationPermission(ctx, level, action)
		}
		ops, err := device.ResolveIOSPermission(name, action)
		if err != nil {
			return err
		}
		simctl := dc.Manager.SimCtl()
		for _, op := range ops {
			if err := simctl.Privacy(ctx, dc.Serial, op.Verb, op.Service, dc.AppID); err != nil {
				return fmt.Errorf("%s %s: %w", op.Verb, name, err)
			}
		}
	}
	return nil
}

// iosNotificationPermission handles the notifications permission on a simulator, which simctl cannot set: allow answers the system alert
// with Allow, deny answers it with Don't Allow, and both deny (app not running) and unset reinstall the app, the only way back to "not asked yet".
func (dc *DeviceContext) iosNotificationPermission(ctx context.Context, level string, action device.PermAction) error {
	if level != "" {
		return fmt.Errorf("notifications has no level %q", level)
	}
	switch action {
	case device.PermAllow:
		return dc.answerNotificationAlert(ctx, "Allow")
	case device.PermDeny, device.PermUnset:
		simctl := dc.Manager.SimCtl()
		if action == device.PermDeny && (dc.AppID == "" || simctl.IsAppRunning(ctx, dc.Serial, dc.AppID)) {
			return dc.answerNotificationAlert(ctx, "Don't Allow")
		}
		// The app is not running (or the step is an unset), so there is no alert to answer, and iOS keeps an earlier
		// decision (a previous Allow, or --grant) for good: the only way back to "not asked yet" is a reinstall.
		if err := dc.AskReinstallForNotifications(); err != nil {
			return err
		}
		fmt.Printf("    \033[33m↻\033[0m  iOS cannot revoke notifications: reinstalling %s to reset the decision\n", dc.appShown())
		if err := simctl.Reinstall(ctx, dc.Serial, dc.AppID); err != nil {
			return fmt.Errorf("%s notifications: %w", action, err)
		}
	}
	return nil
}

// SetLanguage sets the app's own language (not the device's): "de", "pt-BR", or
// "system" to remove the override. The caller relaunches the app afterwards.
// Android 13+ uses per-app locales; an iOS simulator gets language launch
// arguments for every later launch. Right-to-left languages flip the layout on
// their own, because Flutter follows the locale.
func (dc *DeviceContext) SetLanguage(ctx context.Context, tag string) error {
	t, err := locale.Parse(tag)
	if err != nil {
		return fmt.Errorf("set language: %w", err)
	}
	switch dc.Platform {
	case device.PlatformAndroid:
		if err := dc.Manager.ADB().SetAppLocale(ctx, dc.Serial, dc.AppID, t.BCP47); err != nil {
			return fmt.Errorf("set language: %w", err)
		}
	case device.PlatformIOS:
		if dc.IsPhysical {
			return fmt.Errorf("set language is not supported on physical iOS devices: change the language in Settings > Apps > %s", dc.appShown())
		}
		dc.Manager.SimCtl().SetAppLanguage(dc.Serial, dc.AppID, t.BCP47, t.POSIX)
	}
	dc.Language = t.BCP47
	return nil
}

// SetAppearance sets the device's light or dark mode: "light", "dark", or "auto" (Android only). The app follows the
// change while it runs, so it is not relaunched. The change stays on the device until a later step sets it back.
func (dc *DeviceContext) SetAppearance(ctx context.Context, mode string) error {
	req, err := appearanceRequest(dc.Platform, dc.Serial, dc.IsPhysical, mode)
	if err != nil {
		return fmt.Errorf("set appearance: %w", err)
	}
	if err := devsettings.Apply(ctx, dc.SettingsRun, req); err != nil {
		return fmt.Errorf("set appearance: %w", err)
	}
	return nil
}

// appearanceRequest turns a `set appearance` step into the request devsettings checks and runs. A physical iOS device
// is refused: its appearance is changed in Settings, and the command line only reaches simulators.
func appearanceRequest(p device.Platform, serial string, physical bool, mode string) (devsettings.Request, error) {
	switch p {
	case device.PlatformAndroid:
		return devsettings.Request{Platform: devsettings.Android, Device: serial, Setting: devsettings.Appearance, Value: mode}, nil
	case device.PlatformIOS:
		if physical {
			return devsettings.Request{}, fmt.Errorf("set appearance is not supported on physical iOS devices: change the appearance in Settings > Display & Brightness")
		}
		return devsettings.Request{Platform: devsettings.IOS, Device: serial, Setting: devsettings.Appearance, Value: mode}, nil
	}
	return devsettings.Request{}, fmt.Errorf("the platform %q has no appearance setting", p)
}

// SetAirplaneMode turns the airplane mode of the device on or off, through adb on an Android emulator. It is refused on a
// physical device (not verified on one), on an iOS simulator (it has no such command) and on a network adb address. The
// state is not restored afterwards: a test that turns it on must turn it off.
func (dc *DeviceContext) SetAirplaneMode(ctx context.Context, on bool) error {
	if dc.IsPhysical {
		return fmt.Errorf("set airplane mode: runs on an emulator only; a physical device is not supported, so change its airplane mode in the device's settings")
	}
	p, err := settingsPlatform(dc.Platform)
	if err != nil {
		return fmt.Errorf("set airplane mode: %w", err)
	}
	cmds, err := devsettings.PlanAirplaneMode(p, dc.Serial, on)
	if err != nil {
		return fmt.Errorf("set airplane mode: %w", err)
	}
	if err := devsettings.ApplyCommands(ctx, dc.SettingsRun, p, cmds); err != nil {
		return fmt.Errorf("set airplane mode: %w", err)
	}
	return nil
}

// SetFontScale sets the device's font scale: a factor from 0.5 to 3.0 on Android ("1.3"), an iOS content size category on a
// simulator ("accessibility-large"). The factor or category is checked by devsettings before a command runs. A physical iOS device
// is refused, as `set appearance` is: simctl reaches simulators only. A running Flutter app picks the change up through
// MediaQuery without a restart.
func (dc *DeviceContext) SetFontScale(ctx context.Context, value string) error {
	req, err := fontScaleRequest(dc.Platform, dc.Serial, dc.IsPhysical, value)
	if err != nil {
		return fmt.Errorf("set font scale: %w", err)
	}
	if err := devsettings.Apply(ctx, dc.SettingsRun, req); err != nil {
		return fmt.Errorf("set font scale: %w", err)
	}
	return nil
}

// fontScaleRequest turns a `set font scale` step into the request devsettings checks and runs.
func fontScaleRequest(p device.Platform, serial string, physical bool, value string) (devsettings.Request, error) {
	switch p {
	case device.PlatformAndroid:
		return devsettings.Request{Platform: devsettings.Android, Device: serial, Setting: devsettings.FontScale, Value: value}, nil
	case device.PlatformIOS:
		if physical {
			return devsettings.Request{}, fmt.Errorf("not supported on physical iOS devices: change the text size in Settings > Display & Brightness > Text Size")
		}
		return devsettings.Request{Platform: devsettings.IOS, Device: serial, Setting: devsettings.FontScale, Value: value}, nil
	}
	return devsettings.Request{}, fmt.Errorf("the platform %q has no font scale setting", p)
}

// ToggleAppearance flips the device's light or dark mode: it reads the current appearance and sets the other one. It is
// refused where `set appearance` is (a physical iOS device), and on an Android device whose night mode is auto, which has
// no current state to flip.
func (dc *DeviceContext) ToggleAppearance(ctx context.Context) error {
	// The request of the change is checked first, so a refusal does not depend on what the device prints.
	if _, err := appearanceRequest(dc.Platform, dc.Serial, dc.IsPhysical, "light"); err != nil {
		return fmt.Errorf("toggle appearance: %w", err)
	}
	p, err := settingsPlatform(dc.Platform)
	if err != nil {
		return fmt.Errorf("toggle appearance: %w", err)
	}
	read, err := devsettings.PlanReadAppearance(p, dc.Serial)
	if err != nil {
		return fmt.Errorf("toggle appearance: %w", err)
	}
	out, err := devsettings.Read(ctx, dc.SettingsRun, read)
	if err != nil {
		return fmt.Errorf("toggle appearance: %w", err)
	}
	current, err := devsettings.ParseAppearance(p, out)
	if err != nil {
		return fmt.Errorf("toggle appearance: %w", err)
	}
	return dc.SetAppearance(ctx, devsettings.OppositeAppearance(current))
}

// ToggleAirplaneMode flips the airplane mode of an Android emulator: it reads the current state and sets the other one.
// It is refused wherever `set airplane mode` is.
func (dc *DeviceContext) ToggleAirplaneMode(ctx context.Context) error {
	if dc.IsPhysical {
		return fmt.Errorf("toggle airplane mode: runs on an emulator only; a physical device is not supported, so change its airplane mode in the device's settings")
	}
	p, err := settingsPlatform(dc.Platform)
	if err != nil {
		return fmt.Errorf("toggle airplane mode: %w", err)
	}
	read, err := devsettings.PlanReadAirplaneMode(p, dc.Serial)
	if err != nil {
		return fmt.Errorf("toggle airplane mode: %w", err)
	}
	out, err := devsettings.Read(ctx, dc.SettingsRun, read)
	if err != nil {
		return fmt.Errorf("toggle airplane mode: %w", err)
	}
	on, err := devsettings.ParseAirplaneMode(out)
	if err != nil {
		return fmt.Errorf("toggle airplane mode: %w", err)
	}
	return dc.SetAirplaneMode(ctx, !on)
}

// settingsPlatform maps a device platform to the one devsettings names.
func settingsPlatform(p device.Platform) (devsettings.Platform, error) {
	switch p {
	case device.PlatformAndroid:
		return devsettings.Android, nil
	case device.PlatformIOS:
		return devsettings.IOS, nil
	}
	return "", fmt.Errorf("the platform %q has no settings", p)
}

// DenyPermission revokes a named permission from the app at the OS level.
func (dc *DeviceContext) DenyPermission(ctx context.Context, name string) error {
	return dc.applyPermission(ctx, name, device.PermDeny)
}

// GrantAllPermissions grants all known runtime permissions to the app.
func (dc *DeviceContext) GrantAllPermissions(ctx context.Context) error {
	fmt.Printf("    \033[36m🔓\033[0m  Granting all permissions for %s\n", dc.appShown())
	switch dc.Platform {
	case device.PlatformAndroid:
		for _, perms := range device.AndroidPermissions {
			for _, perm := range perms {
				_ = dc.Manager.ADB().GrantPermission(ctx, dc.Serial, dc.AppID, perm)
			}
		}
	case device.PlatformIOS:
		if dc.IsPhysical {
			fmt.Printf("    \033[33m⚠\033[0m  permission management is not supported on physical iOS devices — skipping\n")
			return nil
		}
		for _, svc := range device.IOSAllServices() {
			_ = dc.Manager.SimCtl().GrantPrivacy(ctx, dc.Serial, dc.AppID, svc)
		}
	}
	return nil
}

// UnsetAllPermissions puts every permission of the app back to "not asked yet" (FP-257), so the OS prompts again.
func (dc *DeviceContext) UnsetAllPermissions(ctx context.Context) error {
	switch dc.Platform {
	case device.PlatformAndroid:
		for _, perms := range device.AndroidPermissions {
			for _, perm := range perms {
				_ = dc.Manager.ADB().ResetPermission(ctx, dc.Serial, dc.AppID, perm)
			}
		}
		_ = dc.Manager.ADB().ResetPermission(ctx, dc.Serial, dc.AppID, "android.permission.ACCESS_BACKGROUND_LOCATION")
	case device.PlatformIOS:
		if dc.IsPhysical {
			fmt.Printf("    \033[33m⚠\033[0m  permission management is not supported on physical iOS devices — skipping\n")
			return nil
		}
		_ = dc.Manager.SimCtl().ResetPrivacy(ctx, dc.Serial, dc.AppID)
	}
	return nil
}

// RevokeAllPermissions revokes all runtime permissions from the app.
func (dc *DeviceContext) RevokeAllPermissions(ctx context.Context) error {
	switch dc.Platform {
	case device.PlatformAndroid:
		for _, perms := range device.AndroidPermissions {
			for _, perm := range perms {
				_ = dc.Manager.ADB().RevokePermission(ctx, dc.Serial, dc.AppID, perm)
			}
		}
	case device.PlatformIOS:
		if dc.IsPhysical {
			fmt.Printf("    \033[33m⚠\033[0m  permission management is not supported on physical iOS devices — skipping\n")
			return nil
		}
		_ = dc.Manager.SimCtl().ResetPrivacy(ctx, dc.Serial, dc.AppID)
	}
	return nil
}

// Reconnect waits for the app to boot its agent, reads the new token,
// and establishes a fresh WebSocket connection.
func (dc *DeviceContext) Reconnect(ctx context.Context) (probelink.ProbeClient, error) {
	tokenTimeout := dc.tokenTimeout()

	switch dc.Platform {
	case device.PlatformAndroid:
		// Delete stale token files so we pick up the fresh one after relaunch
		if dc.AppID != "" {
			dc.Manager.ADB().ShellQ(ctx, dc.Serial, "run-as", dc.AppID, "rm", "-f", "cache/probe/token")
		}
		dc.Manager.ADB().Shell(ctx, dc.Serial, "rm", "-f", "/data/local/tmp/probe/token")
		// Also clear logcat as fallback
		dc.Manager.ADB().Run(ctx, dc.Serial, "logcat", "-c") //nolint:errcheck
		// Re-establish port forward (force-stop may have dropped it), to the port the agent was last found on
		_ = dc.Manager.ForwardPort(ctx, dc.Serial, dc.Port, dc.devicePort())
	case device.PlatformIOS:
		if dc.IsPhysical {
			// Physical iOS: no token file to delete — idevicesyslog reads live stream
			// Just wait for the app to restart
		} else {
			// Simulator: delete stale token file so ReadTokenIOS picks up the fresh one
			simctl := dc.Manager.SimCtl()
			tokenPath := dc.iosTokenPath()
			if tokenPath != "" {
				_ = os.Remove(tokenPath) // a host path; a missing file is fine
				// The port file beside it goes too: the restarted agent may bind another port, and a stale one must not be dialed (FP-281).
				_ = os.Remove(filepath.Join(filepath.Dir(tokenPath), "port"))
			}
			// The connection often drops because the app went to the background (a link
			// that opens Safari, a system sheet): iOS suspends it and its socket. If its
			// process is alive, bring it back to the foreground before redialing; a
			// crashed app is not relaunched here (that stays a clear failure).
			if dc.AppID != "" && simctl.IsAppRunning(ctx, dc.Serial, dc.AppID) {
				_ = simctl.Launch(ctx, dc.Serial, dc.AppID)
			}
		}
	}

	// Wait for the app to start and the agent to initialize
	time.Sleep(dc.reconnectDelay())

	var token string
	var err error

	follower := dc.portFollower()
	switch dc.Platform {
	case device.PlatformAndroid:
		var src device.TokenSource
		token, src, err = dc.Manager.ReadTokenAndroidSource(ctx, dc.Serial, tokenTimeout, dc.AppID, nil)
		if err == nil && follower != nil {
			// A token that did not come from run-as does not prove the app: do not dial a port another app holds, and say so.
			follower.NoteTokenSource(src)
			if _, holdErr := follower.Preflight(ctx, dc.dialTimeoutVal()); holdErr != nil {
				return nil, fmt.Errorf("reconnect: %w", holdErr)
			}
		}
	case device.PlatformIOS:
		token, err = dc.Manager.ReadTokenIOS(ctx, dc.Serial, tokenTimeout, dc.AppID)
		if err == nil && !dc.IsPhysical {
			// The restarted app may listen on another port than before (another simulator took its old one meanwhile): follow the port it wrote (FP-281).
			dc.Port = dc.Manager.SimulatorAgentPort(ctx, dc.Serial, dc.AppID, dc.Port)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("reconnect: read token: %w%s", err, dc.tokenReadHint(ctx, err))
	}

	dialOpts := dc.reconnectDialOptions(token)
	// The token was read from the device a moment ago, possibly before the new app instance rewrote it: re-read on a 401 (FP-19).
	dialOpts.RefreshToken = func(c context.Context) (string, error) {
		switch dc.Platform {
		case device.PlatformAndroid:
			t, src, err := dc.Manager.ReadTokenAndroidSource(c, dc.Serial, 5*time.Second, dc.AppID, nil)
			if err == nil && follower != nil {
				// A refreshed token that is not from run-as may be the other app's: check the holder again before the redial.
				if holdErr := follower.CheckRefreshedToken(c, src, dc.dialTimeoutVal()); holdErr != nil {
					return "", holdErr
				}
			}
			return t, err
		case device.PlatformIOS:
			return dc.Manager.ReadTokenIOS(c, dc.Serial, 5*time.Second, dc.AppID)
		}
		return "", fmt.Errorf("no token source for %s", dc.Platform)
	}

	return dc.dialReconnect(ctx, dialOpts)
}

// dialReconnect dials the agent after a reconnect, over HTTP or the websocket, and runs the connect-time version handshake
// on the new client as the first connect does. A client without the handshake does not know what the agent supports, so a
// press_key step on it is refused.
func (dc *DeviceContext) dialReconnect(ctx context.Context, dialOpts probelink.DialOptions) (probelink.ProbeClient, error) {
	if dc.UseHTTP {
		client, err := probelink.DialHTTP(ctx, dialOpts)
		if err != nil {
			return nil, fmt.Errorf("reconnect: http dial: %w", err)
		}
		if err := dc.handshakeNewClient(ctx, client); err != nil {
			return nil, fmt.Errorf("reconnect: handshake: %w", err)
		}
		return client, nil
	}

	client, err := probelink.DialWithOptions(ctx, dialOpts)
	if err != nil {
		return nil, fmt.Errorf("reconnect: dial: %w", err)
	}
	if err := dc.handshakeNewClient(ctx, client); err != nil {
		return nil, fmt.Errorf("reconnect: handshake: %w", err)
	}
	return client, nil
}

// handshakeNewClient runs the connect-time version handshake on a client dialed after a reconnect, prints the version
// warning, and closes the client when the handshake fails.
func (dc *DeviceContext) handshakeNewClient(ctx context.Context, client probelink.ProbeClient) error {
	handshake, warning, err := probelink.CheckHandshakeResult(ctx, client, dc.CLIVersion)
	if err != nil {
		client.Close()
		return err
	}
	if warning != "" {
		fmt.Printf("  \033[33m⚠\033[0m  %s\n", sysdialog.ScrubKnown(warning))
	}
	if w := probelink.AppIDMismatchWarning(handshake, dc.AppID, dc.Platform.AppIDIsCaseInsensitive()); w != "" {
		fmt.Printf("  \033[33m⚠\033[0m  %s\n", sysdialog.ScrubKnown(w))
	}
	dc.ReportLaunchArgs(ctx, client) // FP-262: after a relaunch with arguments, the app can read them
	return nil
}

// reforwardHook returns a probelink.DialOptions.OnConnectRefused that re-creates
// the Android `adb forward` for the agent port; nil on other platforms or without
// a device manager.
func (dc *DeviceContext) reforwardHook() func(context.Context) {
	if dc.Platform != device.PlatformAndroid || dc.Manager == nil || dc.UseHTTP {
		return nil
	}
	return func(c context.Context) {
		_ = dc.Manager.ForwardPort(c, dc.Serial, dc.Port, dc.devicePort())
	}
}

// ReconnectWithToken reconnects using a pre-shared token (set via set_next_token
// before restart). This skips token reading from device logs — critical for WiFi
// mode where idevicesyslog is unavailable.
func (dc *DeviceContext) ReconnectWithToken(ctx context.Context, token string) (probelink.ProbeClient, error) {
	// Wait for the app to restart and the agent to initialize
	time.Sleep(dc.reconnectDelay())

	dialOpts := dc.reconnectDialOptions(token)

	// For WiFi: use the original host (not 127.0.0.1)
	// The host is embedded in the HTTPClient's baseURL, but for reconnect
	// we need to try multiple times as the app is still booting
	deadline := time.Now().Add(dc.tokenTimeout())
	var lastErr error // why the last dial failed: a refused connection and a refused token have different causes
	for time.Now().Before(deadline) {
		var client probelink.ProbeClient
		var err error
		if dc.Platform == device.PlatformIOS && !dc.IsPhysical {
			// The restarted app may listen on another port than before (another simulator took its old one, or let go of a lower one): follow the port it
			// writes, on every attempt, because the file is rewritten only once the new agent is up (FP-281). The pre-shared token is the guard: only the
			// right agent knows it, so a stale port that now belongs to another agent is refused, not connected to.
			if p := dc.Manager.SimulatorAgentPort(ctx, dc.Serial, dc.AppID, dc.Port); p != dc.Port {
				dc.Port, dialOpts.Port = p, p
			}
		}
		if dc.UseHTTP {
			client, err = probelink.DialHTTP(ctx, dialOpts)
		} else {
			client, err = probelink.DialWithOptions(ctx, dialOpts)
		}
		if err == nil {
			// A handshake failure is not a dial failure: retrying will not change the agent's version, so it returns now.
			if err := dc.handshakeNewClient(ctx, client); err != nil {
				return nil, fmt.Errorf("reconnect with pre-shared token: handshake: %w", err)
			}
			return client, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if lastErr == nil {
		return nil, fmt.Errorf("reconnect with pre-shared token: agent not reachable within %s", dc.tokenTimeout())
	}
	var rejected *probelink.TokenRejectedError
	if errors.As(lastErr, &rejected) {
		// The agent answered, so "not reachable" would send the reader the wrong way.
		return nil, fmt.Errorf("reconnect with pre-shared token: an agent answers, but it refused the token for %s: %w", dc.tokenTimeout(), lastErr)
	}
	return nil, fmt.Errorf("reconnect with pre-shared token: agent not reachable within %s: %w", dc.tokenTimeout(), lastErr)
}

// iosTokenPath returns the path to the agent's token file on the simulator.
// It checks the app container first (where the agent actually writes), then
// falls back to the device-level tmp path.
func (dc *DeviceContext) iosTokenPath() string {
	if dc.Platform != device.PlatformIOS {
		return ""
	}
	// Primary: app container path (where Dart agent writes)
	if dc.AppID != "" {
		simctl := dc.Manager.SimCtl()
		if cp := simctl.AppDataPath(context.Background(), dc.Serial, dc.AppID); cp != "" {
			return cp + "/tmp/probe/token"
		}
	}
	// Fallback: device-level tmp, only for a simulator UDID: the serial shapes the path.
	if !ios.ValidSimulatorUDID(dc.Serial) {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home + "/Library/Developer/CoreSimulator/Devices/" + dc.Serial + "/data/tmp/probe/token"
}

// KillApp force-stops the app without relaunching it.
func (dc *DeviceContext) KillApp(ctx context.Context) error {
	fmt.Printf("    \033[31m⏹\033[0m  Killing %s on %s\n", dc.appShown(), dc.serialShown())
	switch dc.Platform {
	case device.PlatformAndroid:
		if _, err := dc.Manager.ADB().ShellQ(ctx, dc.Serial, "am", "force-stop", dc.AppID); err != nil {
			return fmt.Errorf("kill app: %w", err)
		}
	case device.PlatformIOS:
		if dc.IsPhysical {
			// A failure here leaves the app running: say so in one line (the error quotes the device id with %q).
			if err := dc.Manager.DeviceCtl().Terminate(ctx, dc.Serial, dc.AppID); err != nil {
				fmt.Printf("    \033[33m⚠\033[0m  the app was not stopped: %v\n", err)
			}
		} else {
			_ = dc.Manager.SimCtl().Terminate(ctx, dc.Serial, dc.AppID)
		}
	}
	return nil
}

// LaunchApp launches the app without force-stopping first.
func (dc *DeviceContext) LaunchApp(ctx context.Context) error {
	return dc.LaunchAppWith(ctx, nil)
}

// SetLocation sets the device's GPS location.
// Not supported on physical devices — skips with a warning.
func (dc *DeviceContext) SetLocation(ctx context.Context, lat, lng string) error {
	if dc.IsPhysical {
		fmt.Printf("    \033[33m⚠\033[0m  set location is not supported on physical devices — skipping\n")
		return nil
	}
	fmt.Printf("    \033[36m📍\033[0m  Setting location to %s, %s\n", lat, lng)
	switch dc.Platform {
	case device.PlatformAndroid:
		// Campaign finding: this used to run `adb shell emu geo fix ...` —
		// but `emu` is an *emulator console* command (`adb emu ...`, no
		// shell), not a binary that exists in the device shell, so Android
		// set-location had never actually worked: every call failed with
		// "/system/bin/sh: emu: inaccessible or not found".
		if _, err := dc.Manager.ADB().Run(ctx, dc.Serial, "emu", "geo", "fix", lng, lat); err != nil {
			return fmt.Errorf("set location: %w", err)
		}
	case device.PlatformIOS:
		simctl := dc.Manager.SimCtl()
		if err := simctl.SetLocation(ctx, dc.Serial, lat, lng); err != nil {
			return fmt.Errorf("set location: %w", err)
		}
	}
	return nil
}

// LatLng is a single GPS coordinate, used by Travel.
type LatLng struct {
	Lat float64
	Lng float64
}

// travelInterval is the target spacing between SetLocation calls while
// walking a route — frequent enough to look like continuous movement,
// nowhere near tight enough to hammer adb/simctl.
const travelInterval = 1 * time.Second

// travelFrame is one point along an interpolated route, plus how long to
// wait after setting it before moving to the next frame (0 for the last).
type travelFrame struct {
	lat, lng float64
}

// buildTravelRoute interpolates waypoints into a sequence of frames spaced
// roughly travelInterval apart, plus the wait to sleep after each frame
// (len(gaps) == len(frames)-1; the last frame has nothing to wait for).
// Total route time is split evenly across legs (each consecutive waypoint
// pair); within a leg, position is linearly interpolated. If duration is
// unspecified (<=0), each leg defaults to exactly one travelInterval, so a
// bare `travel to` with no "over" clause still moves at a sane pace instead
// of jumping instantly.
//
// This is a pure function (no device I/O) specifically so the interpolation
// math can be unit-tested without needing a real or faked adb/simctl.
func buildTravelRoute(waypoints []LatLng, duration time.Duration) (frames []travelFrame, gaps []time.Duration) {
	legs := len(waypoints) - 1
	if legs < 1 {
		return nil, nil
	}
	if duration <= 0 {
		duration = time.Duration(legs) * travelInterval
	}
	legDuration := duration / time.Duration(legs)

	frames = append(frames, travelFrame{lat: waypoints[0].Lat, lng: waypoints[0].Lng})
	for i := 0; i < legs; i++ {
		from, to := waypoints[i], waypoints[i+1]
		steps := int(legDuration / travelInterval)
		if steps < 1 {
			steps = 1
		}
		gap := legDuration / time.Duration(steps)
		for s := 1; s <= steps; s++ {
			frac := float64(s) / float64(steps)
			frames = append(frames, travelFrame{
				lat: from.Lat + (to.Lat-from.Lat)*frac,
				lng: from.Lng + (to.Lng-from.Lng)*frac,
			})
			gaps = append(gaps, gap)
		}
	}
	return frames, gaps
}

// Travel walks the device's GPS location through an ordered list of
// waypoints, simulating movement over duration by calling SetLocation
// repeatedly at ~travelInterval spacing along linearly-interpolated points
// between each pair of waypoints (see buildTravelRoute). This is pure
// orchestration on top of the existing single-point SetLocation primitive —
// no new device-level GPS integration.
//
// Not supported on physical devices — skips with a single warning, matching
// the existing pattern (see SetLocation, OpenDeepLink, AddMedia above).
// SetLocation itself also checks IsPhysical, but Travel checks it first so a
// route with many interpolated frames prints exactly one warning, not one
// per frame.
func (dc *DeviceContext) Travel(ctx context.Context, waypoints []LatLng, duration time.Duration) error {
	if dc.IsPhysical {
		fmt.Printf("    \033[33m⚠\033[0m  travel is not supported on physical devices — skipping\n")
		return nil
	}
	if len(waypoints) < 2 {
		return fmt.Errorf("travel: requires at least 2 waypoints, got %d", len(waypoints))
	}

	frames, gaps := buildTravelRoute(waypoints, duration)
	fmt.Printf("    \033[36m🧭\033[0m  Traveling through %d waypoints (%d frames)\n", len(waypoints), len(frames))

	for i, f := range frames {
		lat := strconv.FormatFloat(f.lat, 'f', -1, 64)
		lng := strconv.FormatFloat(f.lng, 'f', -1, 64)
		if err := dc.SetLocation(ctx, lat, lng); err != nil {
			return fmt.Errorf("travel: %w", err)
		}
		if i < len(gaps) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(gaps[i]):
			}
		}
	}
	return nil
}

// OpenDeepLink opens url through the OS's own URL/intent handling — the
// same path a user tapping a link or push notification would trigger.
// Unlike `open link` (the Dart agent's probe.open_link, which calls
// url_launcher from inside the running app and always opens an external
// browser/app), this is dispatched entirely CLI-side and lets the OS route
// the URL to whichever app actually owns it — including the app under
// test, if it's registered for that custom scheme or App/Universal Link.
//
// Not supported on physical iOS devices (no devicectl equivalent to
// simctl's `openurl` at time of writing) — skips with a warning, matching
// the existing pattern other physical-device-unsupported operations use
// (see SetLocation above).
func (dc *DeviceContext) OpenDeepLink(ctx context.Context, url string) error {
	if dc.Platform == device.PlatformIOS && dc.IsPhysical {
		fmt.Printf("    \033[33m⚠\033[0m  open link into the app is not supported on physical iOS devices — skipping\n")
		return nil
	}
	fmt.Printf("    \033[36m🔗\033[0m  Opening %s via the OS (not the app's own url_launcher)\n", sysdialog.ScrubKnown(url))
	switch dc.Platform {
	case device.PlatformAndroid:
		if err := dc.Manager.ADB().OpenURLIn(ctx, dc.Serial, url, dc.AppID); err != nil {
			return fmt.Errorf("open link into the app: %w", err)
		}
	case device.PlatformIOS:
		if err := dc.Manager.SimCtl().OpenURL(ctx, dc.Serial, url); err != nil {
			return fmt.Errorf("open link into the app: %w", err)
		}
	}
	return nil
}

// AddMedia seeds a local photo/video file into the device's camera
// roll/gallery — unblocks image-picker-adjacent flows that need an existing
// photo to select. Not supported on physical iOS devices (no devicectl
// equivalent to simctl's `addmedia` at time of writing) — skips with a
// warning, matching the existing pattern (see SetLocation, OpenDeepLink).
func (dc *DeviceContext) AddMedia(ctx context.Context, localPath string) error {
	if dc.Platform == device.PlatformIOS && dc.IsPhysical {
		fmt.Printf("    \033[33m⚠\033[0m  add media is not supported on physical iOS devices — skipping\n")
		return nil
	}
	fmt.Printf("    \033[36m🖼\033[0m  Adding %s to the camera roll/gallery\n", sysdialog.ScrubKnown(localPath))
	switch dc.Platform {
	case device.PlatformAndroid:
		if err := dc.Manager.ADB().AddMedia(ctx, dc.Serial, localPath); err != nil {
			return fmt.Errorf("add media: %w", err)
		}
	case device.PlatformIOS:
		if err := dc.Manager.SimCtl().AddMedia(ctx, dc.Serial, localPath); err != nil {
			return fmt.Errorf("add media: %w", err)
		}
	}
	return nil
}

// findNative dumps the current native (non-Flutter) UI hierarchy and
// resolves query to its on-screen bounds, for the tap/see/type native verbs.
func (dc *DeviceContext) findNative(ctx context.Context, query string) (image.Rectangle, bool, error) {
	dump, err := dc.Manager.ADB().UIAutomatorDump(ctx, dc.Serial)
	if err != nil {
		return image.Rectangle{}, false, err
	}
	return device.FindNativeElement(dump, query)
}

// TapNative taps a native (non-Flutter) UI element — pickers, share sheets,
// and other OS-owned surfaces the Dart agent can never see — matched by
// uiautomator's text or resource-id. Android only: there's no simulator- or
// device-side equivalent of uiautomator on iOS (see
// docs/proposals/pt13-native-ui-bridging.md, which deferred that to its own
// proposal, N-2) — errors clearly rather than silently no-op'ing, since a
// native-UI tap is typically load-bearing mid-flow and a silent skip would
// just surface as a confusing failure several steps later.
func (dc *DeviceContext) TapNative(ctx context.Context, query string) error {
	if dc.Platform != device.PlatformAndroid {
		return fmt.Errorf("tap native: only supported on Android (see docs/proposals/pt13-native-ui-bridging.md — iOS is proposed in N-2, not yet implemented)")
	}
	rect, found, err := dc.findNative(ctx, query)
	if err != nil {
		return fmt.Errorf("tap native: %w", err)
	}
	if !found {
		return fmt.Errorf("tap native: no element matching %q in the current native UI", query)
	}
	center := rect.Min.Add(rect.Max).Div(2)
	if err := dc.Manager.ADB().Tap(ctx, dc.Serial, center.X, center.Y); err != nil {
		return fmt.Errorf("tap native: %w", err)
	}
	return nil
}

// SeeNative reports whether a native UI element matching query is currently
// present, for `see native "..."` / `don't see native "..."`. Unlike
// TapNative, non-Android platforms return (false, nil) rather than an
// error: "not seen" is the honest, correct answer when there's no way it
// could ever be seen, and it lets `don't see native "..."` pass cleanly
// there instead of erroring on an assertion that's actually satisfied.
func (dc *DeviceContext) SeeNative(ctx context.Context, query string) (bool, error) {
	if dc.Platform != device.PlatformAndroid {
		fmt.Printf("    \033[33m⚠\033[0m  native UI selectors are only supported on Android — treating as not found\n")
		return false, nil
	}
	_, found, err := dc.findNative(ctx, query)
	if err != nil {
		return false, fmt.Errorf("see native: %w", err)
	}
	return found, nil
}

// TypeNative taps a native element matched by query to focus it, then types
// text into it. Android only — see TapNative.
//
// Found during N-1's real-device evidence gathering: firing `input text`
// immediately after the focus tap can lose the keystrokes entirely — the
// tap lands and the field visibly focuses (cursor shown), but the IME
// hasn't finished attaching yet, so the text never arrives. A brief settle
// delay between the two fixes it reliably; 500ms matches this codebase's
// existing default for other tap-then-settle sequences (see restartDelay).
func (dc *DeviceContext) TypeNative(ctx context.Context, query, text string) error {
	// refuse text that cannot be typed before the tap changes the screen
	if err := device.ValidateInputText(text); err != nil {
		return err
	}
	if err := dc.TapNative(ctx, query); err != nil {
		return fmt.Errorf("type native: %w", err)
	}
	time.Sleep(500 * time.Millisecond)
	if err := dc.Manager.ADB().InputText(ctx, dc.Serial, text); err != nil {
		// the text can be a password: the error is masked like any printed line
		return fmt.Errorf("type native: %s", sysdialog.ScrubKnown(err.Error()))
	}
	return nil
}

// EnrollBiometric sets the simulator/emulator's biometric enrollment state
// to "enrolled" so the app under test sees a registered Face ID / Touch ID /
// fingerprint when it requests biometric authentication.
//
//   - iOS Simulator: sends the Darwin notification
//     `com.apple.BiometricKit.enrollmentChanged` (toggles state).
//   - Android emulator: no-op — fingerprints are enrolled in Settings before
//     the test runs (typically via a CI bootstrap script).
//   - Physical devices: skipped with a warning.
func (dc *DeviceContext) EnrollBiometric(ctx context.Context) error {
	if dc.IsPhysical {
		fmt.Println("    \033[33m⚠\033[0m  enroll biometric is not supported on physical devices — skipping")
		return nil
	}
	fmt.Println("    \033[36m🔐\033[0m  Enrolling biometric")
	switch dc.Platform {
	case device.PlatformIOS:
		if _, err := dc.Manager.SimCtl().Spawn(ctx, dc.Serial,
			"notifyutil", "-s", "com.apple.BiometricKit.enrollmentChanged", "1"); err != nil {
			return fmt.Errorf("enroll biometric: set enrollment flag: %w", err)
		}
		if _, err := dc.Manager.SimCtl().Spawn(ctx, dc.Serial,
			"notifyutil", "-p", "com.apple.BiometricKit.enrollmentChanged"); err != nil {
			return fmt.Errorf("enroll biometric: post enrollment notification: %w", err)
		}
	case device.PlatformAndroid:
		// Android fingerprints are enrolled in Settings, not via adb. We
		// document the requirement in the .probe error message rather than
		// failing here — the user's CI script should pre-enroll.
		fmt.Println("       (Android: ensure fingerprint ID 1 is pre-enrolled in Settings)")
	}
	return nil
}

// BiometricMatch simulates a successful biometric capture, satisfying a
// pending Face ID / Touch ID / fingerprint prompt.
//
//   - iOS Simulator: posts `com.apple.BiometricKit_Sim.fingerTouch.match`
//     and `.faceCapture.match` so the same step works regardless of the
//     simulator's biometric kind.
//   - Android emulator: `adb -s <serial> emu finger touch 1` (matches the
//     fingerprint enrolled with ID 1).
//   - Physical devices: skipped with a warning.
func (dc *DeviceContext) BiometricMatch(ctx context.Context) error {
	return dc.biometricCapture(ctx, true)
}

// BiometricNoMatch simulates a failed biometric capture so the app's
// "authentication failed" path can be tested.
//
//   - iOS Simulator: posts `*_Sim.fingerTouch.no-match` and `.faceCapture.no-match`.
//   - Android emulator: `adb emu finger touch 9999` (an unregistered id).
//   - Physical devices: skipped with a warning.
func (dc *DeviceContext) BiometricNoMatch(ctx context.Context) error {
	return dc.biometricCapture(ctx, false)
}

func (dc *DeviceContext) biometricCapture(ctx context.Context, match bool) error {
	if dc.IsPhysical {
		fmt.Println("    \033[33m⚠\033[0m  biometric capture is not supported on physical devices — skipping")
		return nil
	}
	verb := "match"
	icon := "✓"
	if !match {
		verb = "no-match"
		icon = "✗"
	}
	fmt.Printf("    \033[36m🔐\033[0m  Biometric capture: %s %s\n", icon, verb)
	switch dc.Platform {
	case device.PlatformIOS:
		// Post both fingerprint and face notifications so the same step
		// works on Touch ID devices and Face ID devices alike — the simulator
		// ignores the one that doesn't match its hardware profile.
		// Note: on iOS 26+ simulator, no-match notifications no longer resolve
		// LAContext.evaluatePolicy. Apps using flutter_probe_agent should call
		// awaitBiometricResult() instead of local_auth.authenticate() when
		// PROBE_AGENT=true; the CLI sends probe.biometric_signal to resolve it.
		notifications := []string{
			fmt.Sprintf("com.apple.BiometricKit_Sim.fingerTouch.%s", verb),
			fmt.Sprintf("com.apple.BiometricKit_Sim.faceCapture.%s", verb),
		}
		for _, n := range notifications {
			if _, err := dc.Manager.SimCtl().Spawn(ctx, dc.Serial, "notifyutil", "-p", n); err != nil {
				return fmt.Errorf("biometric %s: post %s: %w", verb, n, err)
			}
		}
	case device.PlatformAndroid:
		// Fingerprint ID 1 is matching by convention; any unregistered ID
		// (we use 9999) returns no-match. The user's CI bootstrap script
		// enrolls fingerprint ID 1 before tests run.
		fingerID := "1"
		if !match {
			fingerID = "9999"
		}
		if _, err := dc.Manager.ADB().Run(ctx, dc.Serial, "emu", "finger", "touch", fingerID); err != nil {
			return fmt.Errorf("biometric %s: adb emu finger touch %s: %w", verb, fingerID, err)
		}
	}
	return nil
}

// isNotificationAlert reports whether dialogs show the iOS notification-permission alert: Allow and Don't Allow, and no
// allow-once button (that is the location alert). While an App Tracking Transparency alert is on screen it reports
// false. Its decline button has the deny role too, and a tap by label for "Allow" could land on that alert's Allow.
func isNotificationAlert(dialogs []sysdialog.Dialog) bool {
	if isTrackingPromptShowing(dialogs) {
		return false
	}
	for _, dlg := range dialogs {
		if dlg.HasRoles(sysdialog.RoleAllow, sysdialog.RoleDeny) && !dlg.HasRoles(sysdialog.RoleAllowOnce) {
			return true
		}
	}
	return false
}

// isTrackingPromptShowing reports whether one of dialogs is the App Tracking Transparency alert.
func isTrackingPromptShowing(dialogs []sysdialog.Dialog) bool {
	for _, dlg := range dialogs {
		if dlg.IsTrackingPrompt() {
			return true
		}
	}
	return false
}

// answerNotificationAlert taps button on the iOS notification-permission
// alert, if one is showing within a few seconds. There is no simctl service
// for notifications, so this is the only way to answer the prompt (FP-16).
// No alert is not an error: the permission may already have been decided, and
// that keeps `allow permission "notifications"` idempotent. Needs the iOS
// system-dialog driver (Xcode).
func (dc *DeviceContext) answerNotificationAlert(ctx context.Context, button string) error {
	return dc.answerNotificationAlertWithin(ctx, button, 5*time.Second)
}

// answerNotificationAlertWithin is answerNotificationAlert with the given wait for the alert.
func (dc *DeviceContext) answerNotificationAlertWithin(ctx context.Context, button string, wait time.Duration) error {
	d, err := dc.SystemDriver(ctx)
	if err != nil {
		return fmt.Errorf("notifications: %w", err)
	}
	// The notification alert is recognised by its buttons (Allow + Don't Allow),
	// not by its English title. Its labels come from labels_table.go, so a device language
	// missing from that table is not recognised.
	deadline := time.Now().Add(wait)
	for {
		dialogs, err := d.Dialogs(ctx)
		if err != nil {
			return fmt.Errorf("notifications: %w", err)
		}
		if isNotificationAlert(dialogs) {
			if _, err := d.Tap(ctx, button, ""); err != nil {
				return fmt.Errorf("notifications: %w", err)
			}
			return nil
		}
		if time.Now().After(deadline) {
			if isTrackingPromptShowing(dialogs) {
				fmt.Printf("    \033[33m⚠\033[0m  an App Tracking Transparency alert is showing, so the notification alert was not answered\n")
			}
			return nil // no alert: nothing to answer
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// appShown is the app id as plain text on one line, for a printed line or a message. The value itself, the one given to adb and simctl, is
// never changed: this is for display only.
func (dc *DeviceContext) appShown() string { return device.CleanOneLine(dc.AppID, 80) }

// serialShown is the device's serial or UDID as plain text on one line (it comes from adb or simctl), for display only.
func (dc *DeviceContext) serialShown() string { return device.CleanOneLine(dc.Serial, 80) }
