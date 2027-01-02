package device

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/ios"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// Platform indicates the target platform.
type Platform string

const (
	PlatformAndroid Platform = "android"
	PlatformIOS     Platform = "ios"
)

// AppIDIsCaseInsensitive reports whether two application ids that differ only in case name the same app on this platform: they do on iOS (a bundle id), and they do
// not on Android (a package name is case-sensitive). probelink.AppIDMismatchWarning takes it as its ignoreCase argument.
func (p Platform) AppIDIsCaseInsensitive() bool { return p == PlatformIOS }

// Device represents a connected emulator or simulator.
type Device struct {
	ID        string   // ADB serial or iOS UDID
	Name      string   // display name
	Platform  Platform
	State     string // online | offline | booting
	OSVersion string // e.g. "iOS 18.6" or "Android 14"
	// Transport is how a physical iOS device is reachable: "usb" (seen by libimobiledevice, so iproxy can tunnel to it),
	// "network" (paired and reachable over the local network, seen only by devicectl: use WiFi mode) or "".
	Transport string
	Model     string // marketing name of a physical iOS device, such as "iPhone 15"
}

// ToolPaths holds configurable paths to external tools.
// Empty strings mean "use the tool name from PATH".
type ToolPaths struct {
	ADB     string // path to adb binary
	Flutter string // path to flutter binary
}

// Manager handles device discovery and lifecycle.
type Manager struct {
	adb       *ADB
	simctl    *ios.SimCtl
	devicectl *ios.DeviceCtl
	tools     ToolPaths
}

// NewManager creates a Manager using tools found in PATH.
func NewManager() *Manager {
	return &Manager{adb: NewADB(), simctl: ios.New(), devicectl: ios.NewDeviceCtl()}
}

// NewManagerWithPaths creates a Manager with configurable tool paths.
// This is useful for CI/CD environments or when tools are not in PATH.
func NewManagerWithPaths(paths ToolPaths) *Manager {
	return &Manager{
		adb:       NewADBWithPath(paths.ADB),
		simctl:    ios.New(),
		devicectl: ios.NewDeviceCtl(),
		tools:     paths,
	}
}

// List returns all connected Android devices/emulators, iOS simulators, and physical iOS devices.
func (m *Manager) List(ctx context.Context) ([]Device, error) {
	var all []Device

	// Android devices (both emulators and physical)
	androids, err := m.adb.Devices(ctx)
	if err == nil {
		all = append(all, androids...)
	}

	// iOS simulators
	sims, err := m.simctl.List(ctx)
	if err == nil {
		for _, s := range sims {
			all = append(all, Device{
				ID:        s.UDID,
				Name:      s.Name,
				Platform:  PlatformIOS,
				State:     strings.ToLower(s.State),
				OSVersion: s.HumanRuntime(),
			})
		}
	}

	// Physical iOS devices: libimobiledevice sees those attached by USB, devicectl also those paired and
	// reachable over the network (which would otherwise be silently absent).
	simUDIDs := make(map[string]bool)
	for _, s := range sims {
		simUDIDs[s.UDID] = true
	}
	usb, _ := ios.ListPhysicalDevices(ctx)
	core, _ := ios.ListCoreDevices(ctx)
	all = append(all, mergePhysicalIOS(usb, core, simUDIDs)...)

	return all, nil
}

// DeviceCtl returns the DeviceCtl instance for physical iOS device operations.
func (m *Manager) DeviceCtl() *ios.DeviceCtl {
	return m.devicectl
}

// IsPhysicalIOS returns true if the given UDID is a physical iOS device
// (not found in the simulator list).
func (m *Manager) IsPhysicalIOS(ctx context.Context, udid string) bool {
	sims, err := m.simctl.List(ctx)
	if err != nil {
		return true // assume physical if simctl fails
	}
	for _, s := range sims {
		if s.UDID == udid {
			return false
		}
	}
	return true
}

// IsPhysicalAndroid returns true if the given serial is a physical Android device
// (not an emulator).
func (m *Manager) IsPhysicalAndroid(ctx context.Context, serial string) bool {
	if strings.HasPrefix(serial, "emulator-") {
		return false
	}
	out, err := m.adb.Shell(ctx, serial, "getprop", "ro.hardware")
	if err != nil {
		return !strings.HasPrefix(serial, "emulator-")
	}
	hw := strings.TrimSpace(string(out))
	return hw != "ranchu" && hw != "goldfish"
}

// IsPhysical is the one question every DeviceContext builder asks: whether the device is physical, decided by the device
// through the same checks a single-device run has always made. A platform it does not know counts as physical, so no
// emulator-only step runs on it.
func (m *Manager) IsPhysical(ctx context.Context, platform Platform, serial string) bool {
	switch platform {
	case PlatformAndroid:
		return m.IsPhysicalAndroid(ctx, serial)
	case PlatformIOS:
		return m.IsPhysicalIOS(ctx, serial)
	}
	return true
}

// EnsureADB checks that the ADB binary is available and can communicate with
// the specified device. It also cleans up any stale port forwards for the given port.
func (m *Manager) EnsureADB(ctx context.Context, serial string, hostPort int) error {
	// Check ADB is installed
	if _, err := exec.LookPath(m.adb.Bin()); err != nil {
		return fmt.Errorf("adb not found at %q — install Android SDK platform-tools or set tools.adb in probe.yaml", m.adb.Bin())
	}

	// Verify the device is reachable
	devices, err := m.adb.Devices(ctx)
	if err != nil {
		return fmt.Errorf("adb devices: %w", err)
	}
	found := false
	for _, d := range devices {
		if d.ID == serial && d.State == "device" {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("adb: device %s not found or not online — check USB connection", CleanOneLine(serial, 80))
	}

	// Clean up stale port forwards for this port to avoid conflicts
	out, err := m.adb.Run(ctx, serial, "forward", "--list")
	if err == nil {
		rule := fmt.Sprintf("tcp:%d", hostPort)
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, serial) && strings.Contains(line, rule) {
				_ = m.adb.RemoveForward(ctx, serial, hostPort)
				break
			}
		}
	}

	return nil
}

// EnsureIProxy checks that iproxy is installed, kills any stale iproxy processes
// for the given UDID, and starts a fresh iproxy forwarding hostPort to devicePort.
// Returns a cleanup function that kills the iproxy process.
func (m *Manager) EnsureIProxy(ctx context.Context, udid string, hostPort, devicePort int) (cleanup func(), err error) {
	// Check iproxy is installed
	if _, lookErr := exec.LookPath("iproxy"); lookErr != nil {
		return nil, fmt.Errorf("iproxy not found — install via: brew install libimobiledevice")
	}

	// Kill stale iproxy processes for this UDID
	KillStaleIProxy(udid)

	// Start a fresh iproxy
	cmd := exec.CommandContext(ctx, "iproxy",
		fmt.Sprintf("%d", hostPort),
		fmt.Sprintf("%d", devicePort),
		"--udid", udid,
	)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("iproxy start: %w", err)
	}

	cleanup = func() {
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
	}

	// Verify the tunnel is actually forwarding TCP. iproxy can be alive as a
	// process while the tunnel is dead (USB stack stuck, port not yet bound,
	// device disconnected mid-spawn). Probe the host port directly so a dead
	// tunnel surfaces here rather than as a 30s WebSocket handshake timeout.
	if err := waitIProxyReady(ctx, hostPort, 3*time.Second); err != nil {
		cleanup()
		return nil, fmt.Errorf("iproxy tunnel not forwarding on 127.0.0.1:%d: %w", hostPort, err)
	}

	return cleanup, nil
}

// waitIProxyReady polls 127.0.0.1:port with short TCP connects until either a
// connection succeeds or the deadline expires. It does not exchange any data;
// the connect itself is the readiness signal.
func waitIProxyReady(ctx context.Context, port int, total time.Duration) error {
	deadline := time.Now().Add(total)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s: %w", total, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// KillStaleIProxy kills all iproxy processes that match the given UDID.
// This prevents port conflicts from leftover processes after flutter run crashes.
func KillStaleIProxy(udid string) {
	// Find all iproxy PIDs
	out, err := exec.Command("pgrep", "-f", "iproxy").Output()
	if err != nil {
		return // no iproxy processes
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pid := strings.TrimSpace(line)
		if pid == "" {
			continue
		}
		// Check if this PID's command line contains our UDID
		cmdline, err := exec.Command("ps", "-p", pid, "-o", "args=").Output()
		if err != nil {
			continue
		}
		if strings.Contains(string(cmdline), udid) {
			exec.Command("kill", pid).Run()
		}
	}
	// Brief pause to let ports be released
	time.Sleep(500 * time.Millisecond)
}

// Start boots an Android emulator identified by avdName.
// bootTimeout and pollInterval control startup behavior (0 = use defaults).
func (m *Manager) Start(ctx context.Context, avdName string, bootTimeout, pollInterval time.Duration) (*Device, error) {
	return m.adb.StartEmulator(ctx, avdName, bootTimeout, pollInterval)
}

// StartIOS boots an iOS simulator by UDID. If udid is empty, auto-selects one.
func (m *Manager) StartIOS(ctx context.Context, udid string) (*Device, error) {
	return m.StartIOSNamed(ctx, udid, "")
}

// StartIOSNamed boots an iOS simulator and guarantees it carries a name.
//   - name set, a simulator with that name exists: it is booted (udid ignored
//     unless it disagrees, which is an error).
//   - name set, none exists: a new simulator is created from the udid's (or the
//     auto-selected simulator's) device type and runtime, under that name.
//   - name empty and udid names a simulator: that simulator keeps its own name.
func (m *Manager) StartIOSNamed(ctx context.Context, udid, name string) (*Device, error) {
	name = strings.TrimSpace(name)
	if name != "" {
		sims, err := m.simctl.List(ctx)
		if err != nil {
			return nil, err
		}
		if found := ios.FindByName(sims, name); found != nil {
			if udid != "" && udid != found.UDID {
				return nil, fmt.Errorf("simulator %q is %s, not %s", name, CleanOneLine(found.UDID, 80), CleanOneLine(udid, 80))
			}
			udid = found.UDID
		} else {
			var tmpl *ios.Simulator
			for i := range sims {
				if sims[i].UDID == udid {
					tmpl = &sims[i]
				}
			}
			if tmpl == nil {
				if tmpl, err = m.simctl.AutoSelect(ctx); err != nil {
					return nil, err
				}
			}
			newUDID, err := m.simctl.Create(ctx, name, tmpl.DeviceTypeID, tmpl.Runtime)
			if err != nil {
				return nil, err
			}
			fmt.Printf("  Created simulator %q (%s)\n", name, CleanOneLine(newUDID, 80))
			udid = newUDID
		}
	}
	if udid == "" {
		sim, err := m.simctl.AutoSelect(ctx)
		if err != nil {
			return nil, err
		}
		udid = sim.UDID
	}

	if err := m.simctl.Boot(ctx, udid); err != nil {
		return nil, err
	}
	if err := m.simctl.WaitForBoot(ctx, udid, 60*time.Second, 0); err != nil {
		return nil, err
	}

	// Resolve name
	sims, _ := m.simctl.List(ctx)
	name = udid
	for _, s := range sims {
		if s.UDID == udid {
			name = s.Name
			break
		}
	}

	return &Device{
		ID:       udid,
		Name:     name,
		Platform: PlatformIOS,
		State:    "booted",
	}, nil
}

// SimCtl returns the underlying SimCtl for direct access.
func (m *Manager) SimCtl() *ios.SimCtl {
	return m.simctl
}

// ADB returns the underlying ADB wrapper for direct access.
func (m *Manager) ADB() *ADB {
	return m.adb
}

// InstallAndLaunchApp installs an app and launches it on the specified device.
// For Android: installs APK, optionally grants all permissions, then launches.
// For iOS: installs .app bundle, optionally grants all privacy services, then launches.
func (m *Manager) InstallAndLaunchApp(ctx context.Context, serial string, platform Platform, appPath, appID string, grantPerms bool) error {
	switch platform {
	case PlatformAndroid:
		fmt.Printf("  Installing %s on %s...\n", CleanOneLine(appPath, 80), CleanOneLine(serial, 80))
		if err := m.adb.Install(ctx, serial, appPath); err != nil {
			return fmt.Errorf("install: %w", err)
		}
		if grantPerms {
			fmt.Printf("  Granting all permissions for %s...\n", CleanOneLine(appID, 80))
			for _, perms := range AndroidPermissions {
				for _, perm := range perms {
					_ = m.adb.GrantPermission(ctx, serial, appID, perm)
				}
			}
		}
		fmt.Printf("  Launching %s...\n", CleanOneLine(appID, 80))
		if err := m.adb.LaunchApp(ctx, serial, appID); err != nil {
			return fmt.Errorf("launch: %w", err)
		}

	case PlatformIOS:
		fmt.Printf("  Installing %s on %s...\n", CleanOneLine(appPath, 80), CleanOneLine(serial, 80))
		if err := m.simctl.Install(ctx, serial, appPath); err != nil {
			return fmt.Errorf("install: %w", err)
		}
		if grantPerms {
			fmt.Printf("  Granting all permissions for %s...\n", CleanOneLine(appID, 80))
			for _, svc := range IOSPrivacyServices {
				_ = m.simctl.GrantPrivacy(ctx, serial, appID, svc)
			}
		}
		fmt.Printf("  Launching %s...\n", CleanOneLine(appID, 80))
		if err := m.simctl.Launch(ctx, serial, appID); err != nil {
			return fmt.Errorf("launch: %w", err)
		}

	default:
		return fmt.Errorf("unsupported platform: %s", platform)
	}
	return nil
}

// WaitForBoot polls until a device is online or the context is cancelled.
// pollInterval controls how often to check (0 = default 2s).
func (m *Manager) WaitForBoot(ctx context.Context, serial string, pollInterval time.Duration) error {
	if pollInterval == 0 {
		pollInterval = 2 * time.Second
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			devices, err := m.adb.Devices(ctx)
			if err != nil {
				continue
			}
			for _, d := range devices {
				if d.ID == serial && d.State == "online" {
					return nil
				}
			}
		}
	}
}

// ForwardPort sets up adb forward so the host can reach localhost:agentPort on the device.
func (m *Manager) ForwardPort(ctx context.Context, serial string, hostPort, devicePort int) error {
	err := m.adb.Forward(ctx, serial, hostPort, devicePort)
	if err != nil && strings.Contains(err.Error(), "Address already in use") {
		// Something other than this forward owns the host port — typically an iOS
		// simulator app from an earlier run. Say what (FP-19).
		return fmt.Errorf("%w%s", err, probelink.PortHolderHint("127.0.0.1", hostPort))
	}
	return err
}

// RemoveForward cleans up an adb port forward.
func (m *Manager) RemoveForward(ctx context.Context, serial string, hostPort int) error {
	return m.adb.RemoveForward(ctx, serial, hostPort)
}

// SimulatorAgentPort returns the port to dial for the app in an iOS simulator: the one its agent wrote next to its token (FP-281, see ios.SimCtl.ReadAgentPort), else
// configured. Several simulators share the Mac's loopback, so the agent of the second one listens on a port above the configured one. A physical device, an agent that
// writes no port file and an unreadable file all give configured back.
func (m *Manager) SimulatorAgentPort(ctx context.Context, udid, bundleID string, configured int) int {
	if p := m.simctl.ReadAgentPort(ctx, udid, bundleID); p != 0 {
		return p
	}
	return configured
}

// ReadTokenIOS reads the ProbeAgent token from an iOS device.
// For simulators, reads the token file via simctl.
// For physical devices, reads from idevicesyslog.
// bundleID is optional — if provided, it checks the app container's token file first.
// A simulator whose app wrote no token gets an error about the simulator: the device log tool reads only physical devices (#424).
func (m *Manager) ReadTokenIOS(ctx context.Context, udid string, timeout time.Duration, bundleID ...string) (string, error) {
	// Try simulator path first (fast, file-based)
	token, err := m.simctl.ReadToken(ctx, udid, timeout, bundleID...)
	if err == nil {
		return token, nil
	}
	if errors.Is(err, ios.ErrAmbiguousToken) {
		return "", err // a simulator with two tokens is not a physical device: do not look for one in the device log
	}

	// A cancelled call says so, and a simulator is not looked for among the physical devices. An id that simctl does not list (a physical device, or a Mac
	// whose simctl fails) goes on to the device log as before.
	if ctx.Err() != nil {
		return "", fmt.Errorf("reading the agent token: %w", ctx.Err())
	}
	if !m.IsPhysicalIOS(ctx, udid) {
		return "", fmt.Errorf("%w on the simulator: the app may have crashed or quit, or was built without --dart-define=PROBE_AGENT=true; its log is in `xcrun simctl spawn %s log show --last 2m`", err, udid)
	}

	// Fallback: physical device via idevicesyslog
	return m.readTokenPhysicalIOS(ctx, udid, timeout)
}

// readTokenPhysicalIOS reads the token from a physical iOS device using idevicesyslog.
func (m *Manager) readTokenPhysicalIOS(ctx context.Context, udid string, timeout time.Duration) (string, error) {
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(tCtx, "idevicesyslog", "-u", udid, "--match", "PROBE_TOKEN")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("ios physical: syslog pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("ios physical: idevicesyslog not found — install via: brew install libimobiledevice")
	}
	defer cmd.Process.Kill()

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		if idx := strings.Index(line, "PROBE_TOKEN="); idx >= 0 {
			token := strings.TrimSpace(line[idx+len("PROBE_TOKEN="):])
			if len(token) >= 16 {
				return token, nil
			}
		}
	}
	// No "— is the app running with probe_agent?" suffix here: every caller
	// (internal/cli/test.go) already appends that suggestion when wrapping
	// this error, and PT-14 made these messages actually visible to users —
	// duplicating the suffix on both sides reads as a copy-paste bug.
	return "", fmt.Errorf("ios physical: token not found within %s", timeout)
}

// Tracer receives structured diagnostic messages during device connect
// operations. A nil Tracer disables tracing — every call site below is
// nil-safe via the Tracer.log method, so passing nil (the common case) costs
// nothing. See PT-01 in IMPROVEMENT_TASKS.md: Android connect failures were
// previously a total black box, with no visibility into which token source
// was tried, whether it hit, or where in the handshake things actually broke.
type Tracer func(format string, args ...any)

// log calls t with the given message, or does nothing if t is nil.
func (t Tracer) log(format string, args ...any) {
	if t != nil {
		t(format, args...)
	}
}

// ReadToken reads the ProbeAgent token from the Android device.
// It tries multiple sources: app cache file (via run-as), /data/local/tmp,
// and logcat streaming as fallback.
func (m *Manager) ReadToken(ctx context.Context, serial string, timeout time.Duration) (string, error) {
	return m.ReadTokenAndroid(ctx, serial, timeout, "", nil)
}

// TokenSource says where on the device an Android token was read. Only a token read through run-as proves which app it belongs to: the other sources are
// shared files and a log that every app with the probe agent writes to.
type TokenSource int

const (
	// TokenSourceNone is the source of no token (an error).
	TokenSourceNone TokenSource = iota
	// TokenSourceRunAs is the app's own cache file, read as the app (run-as <appID>): the token of that app.
	TokenSourceRunAs
	// TokenSourceTmpFile is /data/local/tmp/probe/token, one file for every app on the device.
	TokenSourceTmpFile
	// TokenSourceLogcat is the newest PROBE_TOKEN= line of the log, written by whichever app printed last.
	TokenSourceLogcat
)

// ReadTokenAndroid reads the token with an optional app ID for run-as access
// and an optional Tracer for step-by-step diagnostic logging (nil disables it).
func (m *Manager) ReadTokenAndroid(ctx context.Context, serial string, timeout time.Duration, appID string, trace Tracer) (string, error) {
	token, _, err := m.ReadTokenAndroidSource(ctx, serial, timeout, appID, trace)
	return token, err
}

// ReadTokenAndroidSource is ReadTokenAndroid that also says where the token was read (see TokenSource).
func (m *Manager) ReadTokenAndroidSource(ctx context.Context, serial string, timeout time.Duration, appID string, trace Tracer) (string, TokenSource, error) {
	deadline := time.Now().Add(timeout)
	trace.log("android: reading token on %s (appID=%q, timeout=%s)", serial, appID, timeout)

	attempt := 0
	for time.Now().Before(deadline) {
		attempt++

		// Try 1: read from app cache via run-as (most reliable)
		if appID != "" {
			out, err := m.adb.ShellQ(ctx, serial, "run-as", appID, "cat", "cache/probe/token")
			if err != nil {
				trace.log("android: [attempt %d] run-as read failed: %v", attempt, err)
			} else {
				token := strings.TrimSpace(string(out))
				if len(token) >= 16 {
					trace.log("android: [attempt %d] run-as token accepted (len=%d)", attempt, len(token))
					return token, TokenSourceRunAs, nil
				}
				trace.log("android: [attempt %d] run-as returned no usable token (len=%d)", attempt, len(token))
			}
		} else {
			trace.log("android: [attempt %d] skipping run-as source — no appID configured (project.app not set)", attempt)
		}

		// Try 2: read from /data/local/tmp (world-readable, works on some devices)
		out, err := m.adb.Shell(ctx, serial, "cat", "/data/local/tmp/probe/token")
		if err != nil {
			trace.log("android: [attempt %d] /data/local/tmp read failed: %v", attempt, err)
		} else {
			token := strings.TrimSpace(string(out))
			if len(token) >= 16 {
				trace.log("android: [attempt %d] /data/local/tmp token accepted (len=%d)", attempt, len(token))
				return token, TokenSourceTmpFile, nil
			}
			trace.log("android: [attempt %d] /data/local/tmp returned no usable token (len=%d)", attempt, len(token))
		}

		// Try 3: scan logcat dump for PROBE_TOKEN=. `logcat -d` dumps the
		// entire ring buffer since it was last cleared/the device booted, so
		// on any device that's run more than one probe session it can
		// contain tokens from multiple app-process generations — including
		// dead ones. Taking the *first* match (as this used to) can return a
		// stale token belonging to an already-exited process, causing the WS
		// handshake to fail immediately with a non-retryable "bad handshake"
		// (401 from the *current*, different-token agent) — a real,
		// confirmed trigger for PT-01's "fails almost instantly" symptom,
		// reproduced against a real Android emulator with a leftover process
		// from an earlier run still in the log buffer. The agent reprints
		// its token every ~3s, so the *last* match in the dump is always the
		// most recent — and therefore the live process's token, if one exists.
		logOut, err := m.adb.Shell(ctx, serial, "logcat", "-d", "-s", "flutter:I")
		if err != nil {
			trace.log("android: [attempt %d] logcat read failed: %v", attempt, err)
		} else {
			lastToken, matches := latestProbeToken(string(logOut))
			if lastToken != "" {
				trace.log("android: [attempt %d] logcat token accepted (len=%d, %d total token line(s) in buffer, using most recent)", attempt, len(lastToken), matches)
				return lastToken, TokenSourceLogcat, nil
			}
			trace.log("android: [attempt %d] logcat dump had no PROBE_TOKEN= line", attempt)
		}

		select {
		case <-ctx.Done():
			trace.log("android: context cancelled after %d attempt(s): %v", attempt, ctx.Err())
			return "", TokenSourceNone, ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}

	trace.log("android: giving up after %d attempt(s), %s elapsed — no source produced a token", attempt, timeout)
	// No "— is the app running with probe_agent?" suffix here: the caller in
	// internal/cli/test.go already appends this suggestion when wrapping.
	if appID != "" {
		if out, err := m.adb.ShellQ(ctx, serial, "pidof", appID); err == nil && strings.TrimSpace(string(out)) == "" {
			return "", TokenSourceNone, TokenAppNotRunningError(timeout, appID)
		}
	}
	return "", TokenSourceNone, fmt.Errorf("android: probe token not found within %s", timeout)
}

// AppNotRunningMarker is the text a failed token read carries when the app has no process. Callers that must tell that case from a token that is simply
// missing (runner's token-read hint) look for this marker, so the text lives in one place with the error that carries it.
const AppNotRunningMarker = "is not running"

// TokenAppNotRunningError is the error of a token read that timed out while the app had no process.
func TokenAppNotRunningError(timeout time.Duration, appID string) error {
	return fmt.Errorf("android: probe token not found within %s: the app process %s "+AppNotRunningMarker+" (it exited or crashed — a `go back` at the root route used to do this; check `adb logcat` for a crash)", timeout, CleanOneLine(appID, 80))
}

// latestProbeToken scans a `logcat -d` dump for PROBE_TOKEN= lines and
// returns the last (i.e. most recent — logcat -d outputs chronologically,
// oldest first) valid match, plus the total number of matching lines found.
// Returns ("", 0) if none are found.
//
// Taking the *last* match instead of the first matters: `logcat -d` dumps
// the entire ring buffer since it was last cleared or the device booted, so
// on any device that's run more than one probe session it can contain
// tokens from multiple app-process generations, including already-dead
// ones. The agent reprints its token every ~3s, so the most recent matching
// line is always the live process's token, if one is currently running.
// ReadTokenAndroidLogcat returns the newest PROBE_TOKEN= line in the device's
// logcat, or "" when there is none. The agent reprints its token every few
// seconds, so this is the live process's token even when the token file in the
// app's cache is stale (e.g. the agent could not rewrite it after a restart).
func (m *Manager) ReadTokenAndroidLogcat(ctx context.Context, serial string) string {
	out, err := m.adb.Shell(ctx, serial, "logcat", "-d", "-s", "flutter:I")
	if err != nil {
		return ""
	}
	t, _ := latestProbeToken(string(out))
	return t
}

func latestProbeToken(logOutput string) (token string, matches int) {
	const marker = "PROBE_TOKEN="
	for _, line := range strings.Split(logOutput, "\n") {
		idx := strings.Index(line, marker)
		if idx < 0 {
			continue
		}
		candidate := strings.TrimSpace(line[idx+len(marker):])
		if len(candidate) >= 16 {
			token = candidate
			matches++
		}
	}
	return token, matches
}

// RunFlutter launches flutter run with ProbeAgent in debug mode.
func (m *Manager) RunFlutter(ctx context.Context, projectDir, serial string) (*exec.Cmd, error) {
	flutterBin := "flutter"
	if m.tools.Flutter != "" {
		flutterBin = m.tools.Flutter
	}
	args := []string{
		"run",
		"--debug",
		"-d", serial,
		"--dart-define=PROBE_AGENT=true",
	}
	cmd := exec.CommandContext(ctx, flutterBin, args...)
	cmd.Dir = projectDir
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("device: flutter run: %w", err)
	}
	return cmd, nil
}

// mergePhysicalIOS combines the UDIDs libimobiledevice lists (USB) with the devices devicectl lists. A device in both
// keeps the USB transport and gets devicectl's name and model; a device only devicectl sees is "network" (the app can be
// reached in WiFi mode, not through an iproxy tunnel). Simulators are never listed here.
func mergePhysicalIOS(usb []string, core []ios.CoreDevice, simUDIDs map[string]bool) []Device {
	byUDID := map[string]ios.CoreDevice{}
	for _, c := range core {
		byUDID[c.UDID] = c
	}
	var out []Device
	seen := map[string]bool{}
	add := func(udid, transport string) {
		if simUDIDs[udid] || seen[udid] {
			return
		}
		seen[udid] = true
		d := Device{ID: udid, Name: "Physical iOS Device", Platform: PlatformIOS, State: "online", Transport: transport}
		if c, ok := byUDID[udid]; ok {
			if c.Name != "" {
				d.Name = c.Name
			}
			d.Model, d.OSVersion = c.Model, c.OSVersion
			if transport == "network" {
				d.State = "paired"
			}
		}
		out = append(out, d)
	}
	for _, udid := range usb {
		add(udid, "usb")
	}
	for _, c := range core {
		if c.Paired || c.Transport == "wired" {
			add(c.UDID, "network")
		}
	}
	return out
}
