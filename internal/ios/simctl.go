// Package ios wraps Xcode's xcrun simctl for iOS simulator management.
package ios

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/oneline"
)

// Simulator represents an iOS simulator.
type Simulator struct {
	UDID         string
	Name         string
	State        string // Booted | Shutdown
	Runtime      string // com.apple.CoreSimulator.SimRuntime.iOS-17-5
	DeviceTypeID string
}

// HumanRuntime converts the raw runtime string (e.g.
// "com.apple.CoreSimulator.SimRuntime.iOS-18-6") to a human-readable form
// like "iOS 18.6".
func (s Simulator) HumanRuntime() string {
	// e.g. "com.apple.CoreSimulator.SimRuntime.iOS-18-6"
	r := s.Runtime
	if idx := strings.LastIndex(r, "."); idx >= 0 {
		r = r[idx+1:] // "iOS-18-6"
	}
	// Split on first dash to separate platform from version numbers
	parts := strings.SplitN(r, "-", 2) // ["iOS", "18-6"]
	if len(parts) == 2 {
		ver := strings.ReplaceAll(parts[1], "-", ".")
		return parts[0] + " " + ver // "iOS 18.6"
	}
	return r
}

// SimCtl wraps xcrun simctl.
type SimCtl struct {
	mu         sync.Mutex
	launchArgs map[string][]string // udid+"/"+bundle -> extra `simctl launch` arguments
	// containerOf resolves the data container of an app; nil means `simctl get_app_container`. A test sets it.
	containerOf func(ctx context.Context, udid, bundleID string) string
}

// ErrAmbiguousToken is returned by ReadToken when no app id was given and more than one app container on the simulator holds a Probe
// token: which one to use cannot be told, and the first one is not a safe guess (it is as likely another app's).
var ErrAmbiguousToken = errors.New("ios: more than one app on this simulator has a Probe token")

func New() *SimCtl { return &SimCtl{} }

// List returns all available iOS simulators.
func (s *SimCtl) List(ctx context.Context) ([]Simulator, error) {
	out, err := s.run(ctx, "list", "devices", "--json")
	if err != nil {
		return nil, fmt.Errorf("simctl list: %w", err)
	}

	var result struct {
		Devices map[string][]struct {
			UDID         string `json:"udid"`
			Name         string `json:"name"`
			State        string `json:"state"`
			DeviceTypeID string `json:"deviceTypeIdentifier"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return nil, fmt.Errorf("simctl parse: %w", err)
	}

	var sims []Simulator
	for runtime, devices := range result.Devices {
		for _, d := range devices {
			sims = append(sims, Simulator{
				UDID:         d.UDID,
				Name:         d.Name,
				State:        d.State,
				Runtime:      runtime,
				DeviceTypeID: d.DeviceTypeID,
			})
		}
	}
	return sims, nil
}

// Create creates a simulator with the given name, device type and runtime and
// returns its UDID. Every simulator probe creates is named: a nameless one
// could not be tied to the test results it produced.
func (s *SimCtl) Create(ctx context.Context, name, deviceType, runtime string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("simctl create: a simulator name is required")
	}
	out, err := s.run(ctx, "create", name, deviceType, runtime)
	if err != nil {
		return "", fmt.Errorf("simctl create: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Rename gives an existing simulator a new name.
func (s *SimCtl) Rename(ctx context.Context, udid, name string) error {
	if _, err := s.run(ctx, "rename", udid, name); err != nil {
		return fmt.Errorf("simctl rename: %w", err)
	}
	return nil
}

// FindByName returns the simulator called name (exact match), or nil.
func FindByName(sims []Simulator, name string) *Simulator {
	for i := range sims {
		if sims[i].Name == name {
			return &sims[i]
		}
	}
	return nil
}

// Boot boots a simulator by UDID.
func (s *SimCtl) Boot(ctx context.Context, udid string) error {
	_, err := s.run(ctx, "boot", udid)
	if err != nil && !isAlreadyBooted(err.Error()) {
		return fmt.Errorf("simctl boot: %w", err)
	}
	return nil
}

// isAlreadyBooted recognises simctl's answer to booting a simulator that is up already; the wording
// differs between Xcode versions ("already booted", "Unable to boot device in current state: Booted").
func isAlreadyBooted(msg string) bool {
	return strings.Contains(msg, "already booted") || strings.Contains(msg, "current state: Booted")
}

// Shutdown shuts down a simulator.
func (s *SimCtl) Shutdown(ctx context.Context, udid string) error {
	_, err := s.run(ctx, "shutdown", udid)
	return err
}

// WaitForBoot polls until the simulator is booted or timeout elapses.
// pollInterval controls how often to check (0 = default 2s).
func (s *SimCtl) WaitForBoot(ctx context.Context, udid string, timeout, pollInterval time.Duration) error {
	if pollInterval == 0 {
		pollInterval = 2 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sims, err := s.List(ctx)
		if err == nil {
			for _, sim := range sims {
				if sim.UDID == udid && sim.State == "Booted" {
					return nil
				}
			}
		}
		time.Sleep(pollInterval)
	}
	return fmt.Errorf("simctl: simulator %s did not boot within %s", oneline.Clean(udid, 80), timeout)
}

// Install installs an .app bundle on the simulator.
func (s *SimCtl) Install(ctx context.Context, udid, appPath string) error {
	_, err := s.run(ctx, "install", udid, appPath)
	return err
}

// Launch launches an installed app by bundle ID.
func (s *SimCtl) Launch(ctx context.Context, udid, bundleID string) error {
	args := append([]string{"launch", udid, bundleID}, s.extraLaunchArgs(udid, bundleID)...)
	_, err := s.run(ctx, args...)
	return err
}

// SetAppLanguage makes every later Launch of bundleID on the simulator start
// with the given language and region (-AppleLanguages / -AppleLocale launch
// arguments, which Flutter's PlatformDispatcher.locale follows; writing the
// preferences with `defaults` is refused for apps on a simulator). The running
// app is not affected until it is relaunched. Empty bcp47 removes the override.
// System dialogs keep the device language: it is a device setting, not an app one.
func (s *SimCtl) SetAppLanguage(udid, bundleID, bcp47, posix string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := udid + "/" + bundleID
	if bcp47 == "" {
		delete(s.launchArgs, key)
		return
	}
	if s.launchArgs == nil {
		s.launchArgs = map[string][]string{}
	}
	s.launchArgs[key] = []string{"-AppleLanguages", "(" + bcp47 + ")", "-AppleLocale", posix}
}

// LaunchWithArgs launches an installed app and passes args to it as process arguments, after the language override (if any).
func (s *SimCtl) LaunchWithArgs(ctx context.Context, udid, bundleID string, args ...string) error {
	all := append([]string{"launch", udid, bundleID}, s.extraLaunchArgs(udid, bundleID)...)
	_, err := s.run(ctx, append(all, args...)...)
	return err
}

func (s *SimCtl) extraLaunchArgs(udid, bundleID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.launchArgs[udid+"/"+bundleID]
}

// Terminate kills a running app.
func (s *SimCtl) Terminate(ctx context.Context, udid, bundleID string) error {
	_, err := s.run(ctx, "terminate", udid, bundleID)
	return err
}

// IO exposes screenshot and video capture.
func (s *SimCtl) Screenshot(ctx context.Context, udid, outPath string) error {
	_, err := s.run(ctx, "io", udid, "screenshot", outPath)
	return err
}

// Spawn runs a binary inside the simulator.
func (s *SimCtl) Spawn(ctx context.Context, udid string, args ...string) ([]byte, error) {
	cmdArgs := append([]string{"spawn", udid}, args...)
	return s.run(ctx, cmdArgs...)
}

// IsAppRunning reports whether the app has a live process in the simulator.
func (s *SimCtl) IsAppRunning(ctx context.Context, udid, bundleID string) bool {
	out, err := s.Spawn(ctx, udid, "/bin/launchctl", "list")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "UIKitApplication:"+bundleID) {
			fields := strings.Fields(line)
			return len(fields) > 0 && fields[0] != "-" // a PID in the first column
		}
	}
	return false
}

// ResetPrefsDaemon kills the simulator's preferences daemon (cfprefsd). It keeps every app's
// NSUserDefaults (shared_preferences on iOS) in memory and writes them back to the app
// container on its own schedule, so deleting the files alone does not reset an app: the daemon
// serves the old values to the relaunched app and can even re-create the plist. launchd restarts
// it on demand with an empty cache. Best effort; the error is returned for logging only.
func (s *SimCtl) ResetPrefsDaemon(ctx context.Context, udid string) error {
	_, err := s.Spawn(ctx, udid, "/bin/launchctl", "kill", "SIGKILL", "system/com.apple.cfprefsd.xpc.daemon")
	return err
}

// ReadToken reads the ProbeAgent token. It first tries the token file written
// by the agent (checking both the app container path and the legacy device-level
// path), then falls back to polling the simulator's system log via `log show`.
// bundleID is optional — if provided, the app container path is checked first
// for faster token pickup.
func (s *SimCtl) ReadToken(ctx context.Context, udid string, timeout time.Duration, bundleID ...string) (string, error) {
	// Only a simulator has a token file on the host: any other id (a physical device's, or one that is not an id) fails at once instead of
	// polling until the timeout.
	if !ValidSimulatorUDID(udid) {
		return "", fmt.Errorf("ios: %q is not a simulator UDID, so there is no token file to read", udid)
	}
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	app := ""
	if len(bundleID) > 0 {
		app = bundleID[0]
	}
	tokenPaths, globbed := s.tokenFileCandidates(tCtx, udid, app)
	noApp := app == ""

	// Poll token file until timeout. Re-resolve the app container path
	// periodically in case the container changed (e.g. after clear app data).
	fileAttempt := 0
	for {
		// Re-resolve container path every 5 attempts (container ID may change)
		if fileAttempt > 0 && fileAttempt%5 == 0 && len(bundleID) > 0 && bundleID[0] != "" {
			if cp := s.appContainerDataPath(tCtx, udid, bundleID[0]); cp != "" {
				newPath := cp + "/tmp/probe/token"
				if len(tokenPaths) == 0 || tokenPaths[0] != newPath {
					tokenPaths = append([]string{newPath}, tokenPaths...)
				}
			}
		}

		// With no app id, the containers on the simulator are all candidates, and more than one is not a choice Studio or the CLI can
		// make: the first match is as likely another app's token, which the agent then refuses (HTTP 401). Say so instead.
		if noApp {
			if n := countValidTokens(globbed); n > 1 {
				return "", fmt.Errorf("%w (%d): set app.id in probe.yaml so the right one is read, or remove the other app's token", ErrAmbiguousToken, n)
			}
		}

		for _, tp := range tokenPaths {
			if data, err := os.ReadFile(tp); err == nil {
				token := strings.TrimSpace(string(data))
				if len(token) >= 16 {
					return token, nil
				}
			}
		}

		fileAttempt++
		select {
		case <-tCtx.Done():
			return "", fmt.Errorf("ios: probe token not found within %s", timeout)
		case <-time.After(1 * time.Second):
		}
	}
}

// ReadAgentPort returns the port the agent in the simulator says it listens on (FP-281), or 0 when it says nothing. Every simulator shares the Mac's loopback, so
// the agent of a second simulator moves to the next free port and writes it into a `port` file next to its token; the CLI then dials the port of ITS simulator
// instead of the configured one, which belongs to another simulator. The file read is the one beside the token ReadToken would return (same candidate order), so
// the port and the token come from the same app. An agent that writes no port file (an older one), a file that holds anything but a port number, or a simulator
// that is not one returns 0 and the caller keeps the configured port.
func (s *SimCtl) ReadAgentPort(ctx context.Context, udid string, bundleID ...string) int {
	if !ValidSimulatorUDID(udid) {
		return 0
	}
	app := ""
	if len(bundleID) > 0 {
		app = bundleID[0]
	}
	tokenPaths, _ := s.tokenFileCandidates(ctx, udid, app)
	for _, tp := range tokenPaths {
		data, err := os.ReadFile(tp)
		if err != nil || len(strings.TrimSpace(string(data))) < 16 {
			continue
		}
		return freshAgentPort(tp)
	}
	return 0
}

// agentPortFreshness is how long before its token an agent's port file may have been written and still be of the same launch. The agent writes the port first and the
// token right after (writeSimulatorFiles), so the two differ by milliseconds; a port file older than that beside a newer token (an older agent rewrites the token and
// leaves the port file), or newer than the token, does not match it and is not followed. The check does not prove the pair is from this launch: a pair left by an earlier
// launch has equal ages and is still read.
const agentPortFreshness = 10 * time.Second

// freshAgentPort reads the port file beside the token file tokenPath and returns its port, or 0 when it is not there, is no port, or was not written by the launch
// that wrote the token (its modification time is later than the token's, or earlier by more than agentPortFreshness).
func freshAgentPort(tokenPath string) int {
	portPath := filepath.Join(filepath.Dir(tokenPath), "port")
	pi, err := os.Stat(portPath)
	if err != nil {
		return 0
	}
	ti, err := os.Stat(tokenPath)
	if err != nil {
		return 0
	}
	if age := ti.ModTime().Sub(pi.ModTime()); age < -time.Second || age > agentPortFreshness {
		return 0
	}
	return parseAgentPort(portPath)
}

// parseAgentPort reads a port file: one decimal number from 1 to 65535, nothing else. A larger file, a number with other text, zero or a negative number is no port.
func parseAgentPort(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	buf := make([]byte, 16)
	n, _ := f.Read(buf)
	text := strings.TrimSpace(string(buf[:n]))
	if text == "" || len(text) > 5 {
		return 0
	}
	p, err := strconv.Atoi(text)
	if err != nil || p < 1 || p > 65535 || strconv.Itoa(p) != text {
		return 0
	}
	return p
}

// tokenFileCandidates returns the token files to read for a simulator, in order: the app's container, every data container (globbed, also
// returned on its own), and the legacy device-level file. Every path is built on the simulator's data folder, so with an id that is not a
// simulator UDID there is none: nothing relative to the working directory, nothing in the shared /tmp.
func (s *SimCtl) tokenFileCandidates(ctx context.Context, udid, app string) (paths, globbed []string) {
	if app != "" {
		if containerPath := s.appContainerDataPath(ctx, udid, app); containerPath != "" {
			paths = append(paths, containerPath+"/tmp/probe/token")
		}
	}
	dataPath := s.simDataPath(udid)
	if dataPath == "" {
		return paths, nil
	}
	allContainerGlob := filepath.Join(dataPath, "Containers", "Data", "Application", "*", "tmp", "probe", "token")
	if matches, err := filepath.Glob(allContainerGlob); err == nil {
		globbed = matches
		paths = append(paths, matches...)
	}
	paths = append(paths, dataPath+"/tmp/probe/token")
	return paths, globbed
}

// countValidTokens counts the files that hold a token (at least 16 characters).
func countValidTokens(paths []string) int {
	n := 0
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(data))) >= 16 {
			n++
		}
	}
	return n
}

// appContainerDataPath returns the data container path for an app on the simulator.
func (s *SimCtl) appContainerDataPath(ctx context.Context, udid, bundleID string) string {
	if s.containerOf != nil {
		return s.containerOf(ctx, udid, bundleID)
	}
	out, err := s.run(ctx, "get_app_container", udid, bundleID, "data")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// GrantPrivacy grants a privacy service permission to an app on the simulator.
func (s *SimCtl) GrantPrivacy(ctx context.Context, udid, bundleID, service string) error {
	_, err := s.run(ctx, "privacy", udid, "grant", service, bundleID)
	return err
}

// RevokePrivacy revokes a privacy service permission from an app on the simulator.
func (s *SimCtl) RevokePrivacy(ctx context.Context, udid, bundleID, service string) error {
	_, err := s.run(ctx, "privacy", udid, "revoke", service, bundleID)
	return err
}

// Privacy runs `simctl privacy <udid> <verb> <service> <bundle>`: verb is grant, revoke or reset (back to not asked yet).
func (s *SimCtl) Privacy(ctx context.Context, udid, verb, service, bundleID string) error {
	_, err := s.run(ctx, "privacy", udid, verb, service, bundleID)
	return err
}

// ResetPrivacy resets all privacy permissions for an app on the simulator.
func (s *SimCtl) ResetPrivacy(ctx context.Context, udid, bundleID string) error {
	_, err := s.run(ctx, "privacy", udid, "reset", "all", bundleID)
	return err
}

// KeychainReset resets the simulator's keychain, clearing all stored passwords,
// tokens, and certificates. This is necessary because the Keychain persists
// outside the app's data container and survives app data clearing.
func (s *SimCtl) KeychainReset(ctx context.Context, udid string) error {
	_, err := s.run(ctx, "keychain", udid, "reset")
	return err
}

// Uninstall removes an app from the simulator.
func (s *SimCtl) Uninstall(ctx context.Context, udid, bundleID string) error {
	_, err := s.run(ctx, "uninstall", udid, bundleID)
	return err
}

// AppDataPath returns the data container path for an app on the simulator.
func (s *SimCtl) AppDataPath(ctx context.Context, udid, bundleID string) string {
	out, err := s.run(ctx, "get_app_container", udid, bundleID, "data")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// AppBundlePath returns the installed .app bundle of an app (empty when it is not installed).
func (s *SimCtl) AppBundlePath(ctx context.Context, udid, bundleID string) string {
	out, err := s.run(ctx, "get_app_container", udid, bundleID, "app")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Reinstall uninstalls the app and installs it again from a copy of its own bundle, which
// resets everything the system keeps per app that has no reset command: the notification
// permission decision above all (simctl privacy has no notifications service). The data
// container is new and empty afterwards. The app is left not running.
func (s *SimCtl) Reinstall(ctx context.Context, udid, bundleID string) error {
	app := s.AppBundlePath(ctx, udid, bundleID)
	if app == "" {
		return fmt.Errorf("reinstall: %s is not installed on %s", oneline.Clean(bundleID, 80), oneline.Clean(udid, 80))
	}
	tmp, err := os.MkdirTemp("", "probe-reinstall-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, filepath.Base(app))
	if out, err := exec.CommandContext(ctx, "cp", "-R", app, copyPath).CombinedOutput(); err != nil {
		return fmt.Errorf("reinstall: copy bundle: %v: %s", err, out)
	}
	_ = s.Terminate(ctx, udid, bundleID)
	if err := s.Uninstall(ctx, udid, bundleID); err != nil {
		return fmt.Errorf("reinstall: uninstall: %w", err)
	}
	if err := s.Install(ctx, udid, copyPath); err != nil {
		return fmt.Errorf("reinstall: install: %w", err)
	}
	return nil
}

// simDataPath returns the data directory for a simulator UDID.
// It is "" for anything but a simulator UDID: the path is read from (and globbed), so an id with "..", a separator or a glob character
// must not shape it.
func (s *SimCtl) simDataPath(udid string) string {
	if !ValidSimulatorUDID(udid) {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home + "/Library/Developer/CoreSimulator/Devices/" + udid + "/data"
}

// ForwardPort uses idb or socat to forward a port from simulator to host.
// Falls back to direct connection since simulator shares the host network.
func (s *SimCtl) ForwardPort(_ context.Context, _, _ int) error {
	// iOS simulators share the host's loopback — no forwarding needed.
	return nil
}

// run executes xcrun simctl with the given arguments.
func (s *SimCtl) run(ctx context.Context, args ...string) ([]byte, error) {
	full := append([]string{"simctl"}, args...)
	cmd := exec.CommandContext(ctx, "xcrun", full...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("xcrun simctl %s: %s", strings.Join(args, " "), stderr.String())
	}
	return out, nil
}

// AutoSelect picks the best available booted simulator, or the first available.
func (s *SimCtl) AutoSelect(ctx context.Context) (*Simulator, error) {
	sims, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	// Prefer booted
	for i := range sims {
		if sims[i].State == "Booted" {
			return &sims[i], nil
		}
	}
	if len(sims) > 0 {
		return &sims[0], nil
	}
	return nil, fmt.Errorf("no iOS simulators available — create one with Xcode")
}

// SetLocation sets the simulator's GPS location.
func (s *SimCtl) SetLocation(ctx context.Context, udid, lat, lng string) error {
	cmd := exec.CommandContext(ctx, "xcrun", "simctl", "location", udid, "set", lat+","+lng)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("simctl location set: %s: %w", string(out), err)
	}
	return nil
}

// OpenURL opens url via the simulator's OS-level URL handler — the same
// mechanism a user tapping a link or notification would trigger. Unlike
// the Dart agent's `probe.open_link` (which calls url_launcher from inside
// the running app and always opens an external browser/app), this routes
// through iOS itself, so a custom-scheme or universal link registered by
// the app under test is delivered to *that app*, not launched externally.
func (s *SimCtl) OpenURL(ctx context.Context, udid, url string) error {
	cmd := exec.CommandContext(ctx, "xcrun", "simctl", "openurl", udid, url)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("simctl openurl: %s: %w", string(out), err)
	}
	return nil
}

// AddMedia adds a local photo/video file to the simulator's Photos library
// (camera roll) via simctl's own addmedia command — no push-plus-scan
// workaround needed, unlike Android.
func (s *SimCtl) AddMedia(ctx context.Context, udid, localPath string) error {
	cmd := exec.CommandContext(ctx, "xcrun", "simctl", "addmedia", udid, localPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("simctl addmedia: %s: %w", string(out), err)
	}
	return nil
}
