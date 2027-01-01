package mcp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/devsettings"
	"github.com/alphawavesystems/flutter-probe/internal/ios"
	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/updatecheck"
	"github.com/alphawavesystems/flutter-probe/internal/widgettree"
)

// Version is reported in the MCP `initialize` response. Override at startup
// (e.g. from cli.Version which is set via -ldflags) to surface the binary
// version to MCP clients.
var Version = "dev"

// Server implements a minimal MCP (Model Context Protocol) server over stdio.
// It exposes probe capabilities as tools callable by AI agents (e.g., Claude).
type Server struct {
	in  *bufio.Reader
	out io.Writer

	// inlineRunner runs an inline ProbeScript; nil means runInlineScript. A test replaces it.
	inlineRunner func(script, flags, deviceID string) (string, error)

	// Background test runs (jobs.go). Created on first use.
	jobsOnce sync.Once
	jobs     *jobRegistry

	// Held device sessions (session.go). Created on first use.
	sessionsOnce sync.Once
	sessions     *sessionRegistry

	// Protocol hygiene (protocol.go): the in-flight tools/call table, the write lock of out, and, on the per-call copy that
	// runs one tools/call, the server it came from and the call's context.
	calls         callState
	outMu         sync.Mutex
	base          *Server
	ctx           context.Context
	versionOnce   sync.Once
	versionNotice string
	versionPath   string
	usedProbePath string
	// hostRunner runs the host commands of device_logs and set_permissions; nil runs the real adb and xcrun. A test replaces it.
	hostRunner devsettings.Runner
}

// NewServer creates a Server reading from os.Stdin and writing to os.Stdout.
func NewServer() *Server {
	return &Server{
		in:  bufio.NewReader(os.Stdin),
		out: os.Stdout,
	}
}

// Run reads JSON-RPC 2.0 messages from stdin and writes responses to stdout. A tools/call runs on its own goroutine so a
// notifications/cancelled that follows it can reach it; responses may therefore arrive out of order, which JSON-RPC allows.
func (s *Server) Run() error {
	var wg sync.WaitGroup
	// Never leave a background test run behind when the client goes away.
	defer s.stopJobs()
	defer wg.Wait() // a client that closes stdin after its last request still gets the answers to the calls in flight
	for {
		line, err := s.in.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			s.cancelAllCalls()
			return fmt.Errorf("mcp: read: %w", err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var req mcpRequest
		if json.Unmarshal([]byte(line), &req) == nil && req.Method == "tools/call" && req.ID != nil {
			cs, end := s.beginCall(req.ID)
			wg.Add(1)
			go func() {
				defer wg.Done()
				resp := cs.callTool(req)
				if !end() { // the client cancelled the call: it wants no response
					s.send(resp)
				}
			}()
			continue
		}
		if resp := s.handle(line); resp != nil {
			s.send(resp)
		}
	}
}

// send writes one response line; calls running at the same time never interleave their lines.
func (s *Server) send(resp *mcpResponse) {
	data, _ := json.Marshal(resp)
	s.outMu.Lock()
	defer s.outMu.Unlock()
	fmt.Fprintf(s.out, "%s\n", data)
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   any    `json:"error,omitempty"`
}

type mcpTool struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	InputSchema mcpSchema `json:"inputSchema"`
}

type mcpSchema struct {
	Type       string             `json:"type"`
	Properties map[string]mcpProp `json:"properties,omitempty"`
	Required   []string           `json:"required,omitempty"`
}

type mcpProp struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

var tools = []mcpTool{
	// ---- Device lifecycle ----
	{
		Name:        "list_devices",
		Description: "List all connected/booted simulators, emulators, and physical devices. Returns JSON array with id, name, platform (android|ios), state, and OS version. Use this before run_tests to discover which device id to target.",
		InputSchema: mcpSchema{Type: "object"},
	},
	{
		Name:        "list_simulators",
		Description: "List all iOS simulators (booted AND shutdown). Use this to discover a UDID you can pass to start_device. Returns JSON array with udid, name, runtime, and state.",
		InputSchema: mcpSchema{Type: "object"},
	},
	{
		Name:        "list_avds",
		Description: "List Android Virtual Device (AVD) names available on the host. Use the returned name with start_device to boot an Android emulator.",
		InputSchema: mcpSchema{Type: "object"},
	},
	{
		Name:        "start_device",
		Description: "Boot an Android emulator (by AVD name) or iOS simulator (by UDID). Blocks until the device is online. Returns the booted device's id, name, platform, and state. With device_model, device_os, device_locale or force_create it works like `maestro start-device`: a missing AVD or simulator is created (named probe-<model>-<os> unless avd/name is given), an existing one of that name is started as it is, and force_create replaces it. A missing Android system image is not downloaded; the error names the sdkmanager command.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"platform"},
			Properties: map[string]mcpProp{
				"platform": {Type: "string", Description: "Target platform: android or ios"},
				"avd":      {Type: "string", Description: "Android AVD name (required for android; use list_avds to discover)"},
				"udid":     {Type: "string", Description: "iOS simulator UDID (optional for ios; auto-selects if omitted)"},
				"name":     {Type: "string", Description: "iOS simulator name: boots the simulator with this name, creating it when missing. Every simulator probe opens is named so test results are tied to a device"},
				"timeout":  {Type: "string", Description: "Boot timeout as a Go duration, e.g. 90s (default 120s)"},

				"device_model":  {Type: "string", Description: "Model to create when the device is missing: iOS iPhone-11 (see xcrun simctl list devicetypes), Android pixel_6 (an avdmanager device id; default pixel_6)"},
				"device_os":     {Type: "string", Description: "OS version to create: iOS iOS-18-2 (or 18.2), Android android-35 (or 35; default the newest installed phone image)"},
				"device_locale": {Type: "string", Description: "Language and region of the device, such as de_DE or pt-BR, applied while it boots (an already running simulator is refused, not restarted)"},
				"force_create":  {Type: "string", Description: "\"true\" deletes and recreates the AVD or simulator of that name instead of starting it"},
			},
		},
	},
	{
		Name:        "shutdown_device",
		Description: "Shut down an iOS simulator (provide udid) or an Android emulator (provide serial). Provide exactly one of udid or serial.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"udid":   {Type: "string", Description: "iOS simulator UDID to shut down"},
				"serial": {Type: "string", Description: "Android emulator serial to shut down (e.g. emulator-5554)"},
			},
		},
	},
	{
		Name:        "set_device_setting",
		Description: "Change an OS setting of one named emulator or simulator: appearance (dark mode), font_scale, locale (app language, needs app), orientation (Android; on an iOS simulator it turns the Simulator window, which needs the Simulator app open and the macOS Accessibility permission) or open_url (a deep link). The device must be named (serial, UDID or unique name; never \"booted\"). Values are checked before anything runs. iOS simulators and Android emulators only; use list_devices to find the device.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"device", "setting", "value"},
			Properties: map[string]mcpProp{
				"device":  {Type: "string", Description: "Serial, UDID or unique name of the device"},
				"setting": {Type: "string", Description: "appearance | font_scale | locale | orientation | open_url"},
				"value":   {Type: "string", Description: "appearance: light|dark (Android also auto); font_scale: Android factor like 1.3, iOS category like accessibility-large; locale: tag like de-DE; orientation: portrait|landscape|reverse-portrait|reverse-landscape; open_url: a link such as myapp://item/1"},
				"app":     {Type: "string", Description: "Application id (Android) or bundle id (iOS); required for locale, optional for open_url on Android"},
			},
		},
	},
	// ---- Widget tree & file I/O ----
	{
		Name:        "get_widget_tree",
		Description: "Dump the live widget tree from the running Flutter app. Use this to understand the UI structure and discover correct selectors before writing tests. The full tree lists every framework widget and is large; pass compact \"true\" for a much smaller tree of keyed widgets and controls.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"device":  {Type: "string", Description: "Target device id (serial or UDID; default: first available)"},
				"port":    {Type: "string", Description: portPropDescription},
				"format":  {Type: "string", Description: "\"json\" returns the tree as JSON ({\"widgets\":[{\"type\",\"key\",\"children\"}]}, the same as `probe hierarchy --format json`); default \"text\", the agent's one-line-per-widget dump"},
				"compact": {Type: "string", Description: "\"true\" returns only the widgets with a key and the controls and text widgets (Text, TextField, buttons, AppBar, Scaffold, ...), one per line as Type or Type key=<key>, nested by the kept widgets; a widget without a key prints no key. Default: the full tree"},
			},
		},
	},
	{
		Name:        "read_test",
		Description: "Read the contents of a file (a .probe test file). With ai.redact rules in probe.yaml or any probe.<name>.yaml of the working directory, or a config that cannot be read, a picture inside the text (a data:image/... URI) is left out and a picture file is refused, because a picture read as a file is not redacted.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"path"},
			Properties: map[string]mcpProp{
				"path": {Type: "string", Description: "Path to the .probe file"},
			},
		},
	},
	{
		Name: "write_test",
		Description: `Create or overwrite a .probe test file. Content is validated (parsed) before writing — a syntax error is returned without creating the file. A path inside tests/generated is refused: flutter_probe_gen overwrites that folder on every build, so edit the annotated Dart source and call generate_annotated_tests instead (list_annotated_tests shows which source writes which file).

Supports the full ProbeScript syntax:
  Regular tests:   test "name" with tap, see, wait, swipe, type, scroll, etc.
  Swiping:         swipe up on "Card" over 40 percent travels 40 percent of the card or screen instead of the default 50; the number is a whole number from 1 to 100 and ends the line. swipe right on "Menu" from 2 percent starts the swipe 2 percent in from the left edge of "Menu" (an edge swipe for a drawer); from comes after the target and before over, and needs a target. The start is computed in the target's own coordinates, so a target under a scale transform starts at the wrong point; rotated targets are untested.
  Reading text:    store text of #total as amount (or store text of "Balance" as bal); use it later as <amount>. Needs a probe_agent that reports read_text
  Clipboard text:  copy text of #orderId to clipboard (or copy #orderId to clipboard, copy text of "Order id" to clipboard) puts the text a widget shows on the device clipboard and into <clipboard>, like Maestro copyTextFrom; copy "literal" to clipboard still copies a fixed text. Needs a probe_agent that reports read_text
  Erasing:         erase 5 characters backspaces the focused field 5 times (1 to 100); erase characters is 50, like Maestro eraseText. Needs a probe_agent that reports press_key
  Typing:          type "XY" with no target inserts at the caret of the focused field, as Maestro inputText does, so erase 3 characters then type "XY" leaves what is left plus XY; type "XY" into #field sets the whole text of that field. An agent that does not report type_at_caret replaces the whole text and the run warns
  Scoped taps:     tap "Buy" in #card_a (a text or #id inside a container); tap "Buy" below #header (also above, left of, right of; an anchor is a text or #id); tap #card_a containing "Alpha" (the widget whose subtree holds a text or #id). Use them where the same text repeats in a list. Needs a probe_agent that reports scoped_selectors
  Several scopes:  tap "Buy" in #row in #list (a container inside a container, at any depth, nearest first; Maestro's nested childOf); tap #card containing "A" and "B" (a widget that holds every one of them; Maestro's containsDescendants with several items); an #id may carry a variable, tap #card_${N} or tap #${ROW_ID}, and the text of any selector may too, tap "${NAME}" (the value comes from -e, the environment or probe.yaml environment:, or a recipe argument). Needs a probe_agent that reports selector_chains
  App targets:     open the app with "-ui_test" "mode=fast" restarts the app with launch arguments (iOS process arguments; Android "key=value" string extras, a bare key is a true boolean extra; also set project.launch_arguments in probe.yaml for every launch). kill the app "com.other.app", clear app data "com.other.app" and open the app "com.other.app" act on another app on the device (an id is a bundle id or package name). clear keychain resets the keychain of an iOS simulator only and keeps the app data. After a launch with arguments the app reads them through ProbeLaunchArguments of flutter_probe_agent (current, has, value, listenable, waitFor): the agent cannot read process arguments or intent extras itself, so the CLI reports them after it connects
  Conditional loops: repeat while "More" appears up to 5 times, or repeat until "Done" appears (an indented block; the bound is optional and defaults to 10, so a test cannot hang; until fails at the bound, while just ends)
  Platform branch: if platform is ios (or android) then an indented block, optionally followed by otherwise; it follows the connected device, and a run with no device fails the step
  Value conditions: if "<n>" equals "3" (also does not equal, contains, does not contain, is empty, is not empty) with an optional otherwise compares text the test holds, and repeat until "<n>" equals "3" up to 8 times (or repeat while "<n>" does not equal "3") reads it again before every iteration, so end the body with store text of #count as n; until fails at the bound
  Text modes:      tap exact "Item 1" matches a widget whose whole text is Item 1 (a plain "Item 1" also finds "Item 10"); tap regex "Item \\d+" matches a widget whose whole text matches the regular expression, like Maestro's text selector (a backslash is written twice in a ProbeScript string; a leading or trailing .* is a contains); it works on every selector step (tap, long press, double tap, clear, type into, scroll, swipe, see, don't see, see exactly N) and with 2nd, in, below; the container or anchor of a scoped selector stays a substring. Needs a probe_agent that reports text_match; probe test --match-whole makes every plain text selector whole-text
  State filter:    a state word after the selector of tap, long press, double tap, clear, toggle and type ... into keeps only the widgets in that state: tap "Save" enabled taps the enabled one of two "Save" buttons; tap #agree checked; tap "Home" selected; tap 2nd "Item" enabled counts only the enabled ones; the words are enabled, disabled, checked, focused, selected, filled and empty, and see keeps its own is <state> check; a text AND an id is "Save" in #save (the text at or inside the widget with that key). Needs a probe_agent that reports selector_state
  Value checks:    assert "<amount>" equals "42" (also does not equal, contains, does not contain, is empty, is not empty) compares text the test holds, not the screen; fail "message" stops the test, failed
  Points:          tap at 50%,50% (or tap at 120,300 in logical pixels); double tap at 10%,90%; long press at 5%,5%; long press "Item" at 90%,50% (a point inside an element, percent only); swipe from 50%,80% to 50%,20% over 500 ms (both points the same unit). A tap repeats with N times [every M ms]: tap "Item" 3 times every 200 ms; tap "Map" at 80%,20% 2 times; tap at 50%,50% 4 times (2 to 50 taps, 100 ms between two when every is left out; only tap repeats). Needs a probe_agent that reports point_input
  Scrolling:       scroll down until "Text" appears (or until #key_id appears) keeps
                     scrolling until the target is on screen — use it for rows below
                     the fold instead of counting plain "scroll down" steps. Note
                     "scroll down" reveals LATER content, "scroll up" earlier content.
  System dialogs:  OS-level dialogs outside the Flutter app (permission alerts, the
                     StoreKit "Sign in to Apple Account" sheet): tap "Allow" in system
                     dialog | type "$PROBE_SANDBOX_PASSWORD" into system field "Password"
                     (value from an environment variable; always masked in logs) |
                     see system dialog "Title" | wait for system dialog "Title" appears |
                     dismiss system dialog | sign in sandbox tester (idempotent). Append
                     optional to make a step a no-op when no dialog shows. iOS simulators
                     (needs Xcode) and Android emulators/devices only. On iOS the app's
                     share sheet (activity sheet) is detected too when project.app is set:
                     see system dialog "Share sheet", tap "Copy", dismiss system dialog.
  Other steps:     go back (system back; no arguments) | pause (a 1-second pause) | drag "Item" "Target" (drag one widget onto another) |
                     allow permission "camera" / deny permission "camera" | grant all permissions | unset permission "camera" (back to not asked) |
                     enroll biometric, then biometric match (or biometric no match) to answer a fingerprint or face prompt | deliver signal "name" "true" (resolves a pending awaitSignal(name) call in the app; the value defaults to "true") |
                     verify external browser opened "https://example.com" (a link the app handed to the browser). The exact forms are in cheat_sheet.
  Devices:         start_device names every simulator it boots (name arg; created when
                     missing); results carry the device name and id.
  Syntax:          cheat_sheet returns every ProbeScript step form with an example (generated
                     from the grammar page); pass section to get one part.
  Held session:    session_open (host, port, token) -> session_step (one step, answer at once) ->
                     session_close: step-by-step work on one connection, no new process per call.
  Backend traffic: http_log reads the app's recorded HTTP exchanges (a held session's live log or a
                     --record folder; redacted, bounded); contract_check checks them against the OpenAPI
                     contract (contracts.openapi) like see response ... matches contract; contract_export
                     writes them as a Pact v3 file like probe test --contracts-out.
  Studio:          studio_* tools drive a running Probe Studio started with
                     PROBE_STUDIO_AUTOMATION=1: studio_open_workspace -> studio_list_devices ->
                     studio_connect -> studio_run_file (or studio_run_script for inline steps) -> poll studio_run_state (current step) ->
                     studio_results; studio_cancel stops a run; studio_screenshot shows the device;
                     studio_widget_tree and studio_ui_state read what Studio shows (read-only);
                     studio_list_dir and studio_read_file read the workspace; studio_disconnect lets go of the device.
  Device log and permissions: device_logs reads the bounded, redacted system log of one named
                     device (adb logcat / simctl log show); set_permissions grants, denies or
                     resets one runtime permission of an app on a named device (pm / simctl privacy).
  Performance:     start measuring "checkout" ... stop measuring records memory + frames (agent
                     0.23+), CPU (Android, iOS simulator) and the HTTP traffic of those steps; then
                     see memory below 300 MB | see memory growth below 20 MB | see cpu below 60
                     percent | see slow frames below 5 percent | see frame time below 16 ms | see
                     slowest frame below 100 ms | see data transferred below 500 KB | see response
                     "/api/x" below 800 ms. Measure profile builds (debug frames are slow). Gate
                     regressions: probe test --perf-baseline perf.json [--perf-update-baseline]
                     [--perf-tolerance 20] [--perf-metrics LIST] (probe.yaml perf.frame_budget_ms changes the slow-frame budget, default 16.7); read history with the perf_trend / perf_compare tools;
                     get_report includes a perf array per test.
  Waiting:         steps have a timeout (--timeout, default 30s); --implicit-wait 7s retries a
                     missing target; "... within 90 seconds" gives one step its own budget
                     (wait until "X" appears within 90 seconds | wait for response ... within 5
                     seconds); within also retries a state check (see "Save" is enabled within 10 seconds); optional
                     (also on wait until, wait for response, see response, read ... with ai and
                     assert no defects with ai) / if visible / if "X" appears fail gracefully; retry 3
                     times re-runs a block; defaults.retry_failed_tests re-runs a failing test.
  Backend data:    the agent records the app's dart:io HTTP traffic: wait for response GET
                     "/api/orders" status 200 | see response "/api/me" json "data.plan" equals
                     "pro" | see response "/api/me" json "data.items" is array (also is not null; types: number,
                     string, boolean, array, object, null; a missing path fails) | see response GET "/api/orders" matches contract (status, content type
                     and body against contracts.openapi of probe.yaml; a body cut at 64 KiB is "not
                     checked" and fails) | store response ... json "path" as var | if response ... otherwise |
                     see exactly N requests GET "/x" | clear recorded requests. Mocks are real:
                     when the app calls GET "/x" / respond with 503 and body "{}" after 2 seconds |
                     respond with network failure. Agent 0.22+.
  Localized text:  l10n "saveButton" is a string taken from the app's ARB files (probe.yaml
                     l10n.dir / l10n.default) in the language the app currently runs in; keys
                     are validated before the run starts. tap l10n "save", see l10n "title".
  Languages:       set language "de" (or "pt-BR", "ar", "system") relaunches the app in that
                     language; probe test --locale de / --locales de,ja,ar do it per run.
                     prefer #key selectors. Run with --match-loose to fold case, accents and
                     typographic apostrophes in text selectors; use see any of "A", "B" for
                     per-language labels. System-dialog buttons resolve by role (allow, deny,
                     cancel, ...), so tap "Don't Allow" in system dialog works on a device set
                     to any language.
  Appearance:      set appearance dark (or light; auto on Android) sets the device's light or
                     dark mode. The app is not relaunched. A physical iOS device is refused.
                     see appearance dark (or light; don't see appearance dark too) asserts the platform brightness the device is set to, not the theme the
                     app draws with; it needs a probe_agent that reports see_selected.
                     Maestro spellings, the same steps: set dark mode on|off, see dark mode / see light mode, set orientation landscape.
  Font scale:      set font scale 1.3 (an Android factor from 0.5 to 3.0) or set font scale accessibility-large (an iOS simulator content size)
                     sets the device's text size; the app is not relaunched and reads it through MediaQuery. The other platform's kind of value,
                     or one out of range, fails the step before a command runs; a physical iOS device is refused. The size stays until a step sets it back.
  Selected:        see "Home" is selected (or see #tab_home is selected; don't see ... is selected) says whether a tab, a navigation or bottom navigation
                     destination, a choice, filter or input chip, or a list tile is the selected one; it needs a probe_agent that reports see_selected.
  Airplane mode:   set airplane mode on|off turns an Android emulator's airplane mode on or off. Nothing
                     turns it back, so a test that turns it on must turn it off. Only an emulator (serial
                     emulator-NNNN) takes it; iOS simulators, physical and network devices are refused.
                     toggle airplane mode and toggle appearance read the state and set the other one (same devices;
                     an Android night mode of auto has nothing to flip and is refused).
  Recording:       start recording "name" / stop recording record the device screen into the video folder
                     and keep the file as an artifact (Android, iOS simulator; a physical iOS device is refused).
                     The name is the file name without its extension (the test name when omitted).
  Home and rotate: press home presses the Home button (the app goes to the background); background the app for 3 seconds does that, waits (default 1, at most 600) and brings the app back without a restart; bring the app to the foreground brings the app under test to the front without stopping it (the agent connection and the state stay);
                     rotate portrait|landscape|reverse-portrait|reverse-landscape|left|right turns an Android device or an iOS simulator (the simulator turns through the Simulator app, which must be open with that device's window, and needs the macOS Accessibility permission; a physical iOS device skips the Home steps and rotate with a warning);
                     shake shakes an Android emulator (accelerometer swings through the emulator console) or an iOS simulator (Device > Shake in the Simulator app, same permission) and fails on a physical device or without a local device, never a silent pass; the app reacts only if it listens for a shake.
  Hardware keys:   press lock, press power, press volume up, press volume down press a button of the device from the host (Maestro pressKey: Lock, Power, Volume Up, Volume Down). Android (emulator or phone) takes all four through adb input keyevent; an iOS simulator takes press lock through the Simulator app (Device > Lock; same Accessibility permission as rotate) and fails on the other three; a physical iPhone fails on all four. Fails without a local device (cloud mode), never a silent pass.
  Keyboard:        press enter — the keyboard action key on the focused text field.
  Keys:            press tab, escape, backspace, space, up, down, left or right acts on the focused field or moves the focus (press enter stays separate). With nothing focused, tab moves the focus to the first focusable widget and escape does nothing; backspace and space warn; an arrow moves the focus into a field in its direction when one exists. Android and iOS.
  Password fields: the value of an obscured (password) field is never matched by see, wait, tap or any selector; find the field by its id, label or hint and assert
                     what the screen shows about it (e.g. see "Password length: 6"). see #pw is filled / see #pw is empty say whether a text field holds a character
                     without reading it, also on a password field: name the field by its #id (a label or a container is refused); they need a probe_agent that reports
                     see_filled.
  See any of:      see any of "A", "B" — passes when any alternative is on screen (don't see any of: none).
  Any of:          wait until any of "A", "B", "C" appears — whichever text shows first
                     (an optional consent dialog, a login or home screen).
  Idle:            wait for idle — after closing a dialog/sheet, waits for route
                     transitions and pending frames/animations/requests to settle
                     (prefer it to a fixed "wait 2 seconds"). "dont see" is an alias
                     of "don't see".
  AI assertions:   see "<natural-language assertion>" with ai — for checks that are
                     hard to express structurally (e.g. see "checkout total looks
                     correct" with ai). assert no visual defects with ai — a fixed
                     "does this screen look broken" smoke check (cut-off/overlapping/
                     mis-centered elements). read "<query>" with ai into <var> — extract
                     a specific piece of text (e.g. an OTP code) into a variable for
                     later steps, e.g. read "the 6-digit OTP code" with ai into otp then
                     type "<otp>" into the "Code" field. "with ai" is mandatory for both
                     assert no visual defects and read ... into (no non-AI form); only
                     plain see can be used with or without it. All three require
                     ai.provider configured in probe.yaml: openai | anthropic (bring
                     your own api_key — never sent to a FlutterProbe-operated service)
                     or local (endpoint pointing at any OpenAI-compatible local server,
                     e.g. Ollama — nothing leaves the device/host at all). Fail fast
                     with a clear error at parse time if unconfigured. see ... with ai
                     cannot be negated.
  Composite tests: composite test "name" for multi-device coordination:
                     devices
                       A: iPhone 15 Simulator
                       B: Pixel 9 Emulator
                     A:
                       tap "Login"
                     sync "both logged in"
                     B:
                       see "Welcome"
  Resilience:      retry N times — indented block re-runs from the top on failure,
                     up to N attempts, stopping at first success (unlike repeat,
                     which always runs every iteration). Trailing "optional" on
                     tap/type/long press/double tap/clear/see — attempts the step
                     but logs-and-continues on failure instead of failing the test.
  Native UI:       tap native "…" / see native "…" / type native "…" into "…" —
                     drives native (non-Flutter) UI like pickers and share sheets
                     via uiautomator, matched by text or resource-id. Android only.
  WebView:         tap "…" in webview / type "…" into css:"#id" in webview /
                     see "…" in webview / don't see … in webview /
                     wait until "…" appears in webview — act on the page inside the
                     app's own WebView (Android: the app needs WebView debugging on; iOS: a
                     webview_flutter WebView and an agent that reports webview_js (flutter_probe_agent 0.36.0 or newer)).
                     A quoted string is element text, css:"…" a CSS selector; an
                     optional quoted page name after "in webview" picks one page.
                   store text of css:"…" in webview ["page"] as name — reads an
                     element's visible text (max 1000 characters) into a variable;
                     a password field's value is never read.
                     A value read from a page can be typed, looked for and used in
                     selectors, but open link, add media, set language, type native,
                     screenshot names, call, mock, start measuring and system
                     dialog steps refuse it. Android only.
  Device media:    add media "path/to/photo.jpg" — seeds a file into the camera
                     roll/gallery (Android + iOS simulator).
  GPS routes:      travel to — indented "lat, lng" waypoints followed by a sibling
                     "over N seconds" clause, e.g. travel to\n  37.7749, -122.4194\n
                     37.7849, -122.4094\nover 10 seconds. Simulates GPS movement through
                     the waypoints in order (interpolated, ~1s steps) for maps/delivery/
                     rideshare flows. Same emulator/simulator-only limitation as the
                     single-point set location.
  Deep links:      open link "scheme://…" in the app — routes via OS intent/URL
                     handling to the app's own registered scheme, instead of the
                     external browser that plain open link uses.
  Visual:          compare screenshot "name" — baseline-on-first-run comparison;
                     add of "Widget"/#id to crop to one widget's bounds,
                     against "refs/home.png" to name the baseline image (a .png
                     inside the project folder) and within 95 percent for how
                     much of the picture must be unchanged (default: visual.threshold).
                     A baseline that does not exist is created from the screenshot and
                     the step PASSES with a warning that nothing was compared; pass
                     --visual-require-baseline in flags (or visual.require_baseline: true
                     in probe.yaml) to fail instead, like Maestro.
                     take screenshot "card" of "Card" also saves the picture cropped to that widget.
  Recipes:         recipe "name"(params) — reusable step sequences. A call gives
                     arguments by position (sign in as "a@b.co" with "pw") or by
                     name (sign in as with email="a@b.co" password="pw"; no spaces
                     around the =). A parameter or a named argument lasts for the
                     call only: the recipe cannot change a variable of its caller,
                     and ${NAME} inside the recipe reads a named argument first.
  Hooks:           before each / after each / on failure / before all / after all
  Data-driven:     with examples | col1 | col2 |`,
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"path", "content"},
			Properties: map[string]mcpProp{
				"path":    {Type: "string", Description: "Destination path (must end in .probe)"},
				"content": {Type: "string", Description: "Full ProbeScript content to write"},
			},
		},
	},
	{
		Name:        "run_script",
		Description: "Execute an ad-hoc inline ProbeScript without creating a file. Use this to interactively probe the app, check widget visibility, or execute one-off steps. Pass format \"json\" for a structured result (success, counts, one entry per test with its error) instead of terminal text.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"script"},
			Properties: map[string]mcpProp{
				"script": {Type: "string", Description: "Full ProbeScript content to run (e.g. 'test \"check\"\n  see \"Welcome\"')"},
				"flags":  {Type: "string", Description: "Extra probe test flags (e.g. --timeout 10s, or -e USER=ana to set ${USER} for the script; a value has no spaces, use ${NAME:-default} in the script for a default)"},
				"device": {Type: "string", Description: "Target device id (serial or UDID; default: first available)"},
				"port":   {Type: "string", Description: portPropDescription},
				"format": {Type: "string", Description: formatPropDescription},
			},
		},
	},
	// ---- Execution & reporting ----
	{
		Name: "run_tests",
		Description: `Run FlutterProbe .probe test files against the connected Flutter app.

Named parameters cover the most common options. Any probe test flag can be passed via flags.

Key flags for the flags parameter:
  --timeout 60s               per-step timeout (default 30s)
  --launch-timeout 3m         timeout for restart the app/clear app data specifically (default 120s) -
                               raise this if those steps time out on an app with an expensive cold-launch path
  --format json|junit|html|html-detailed  output document (default: terminal). html is ONE self-contained page (a failed test's screenshots are inside it); html-detailed adds every test's step list and all screenshots; write either with -o FILE and read the file (the page is large, so it is not returned as text). json carries a per-step list ("steps": status, duration_ms, error, artifacts) for each test
  --test-suite-name NAME      with --format junit: ONE <testsuite> of this name for the whole run (default: one suite per test file)
  --dry-run                   validate syntax without connecting to a device
  --parallel                  distribute tests across all connected devices
  --shard 1/3                 run 1/3 of test files (for CI matrix builds)
  --shard-split 2             split the suite over 2 running devices: each test file goes to one device (6 files = 3 + 3); like Maestro's --shard-split. ${PROBE_SHARD_INDEX} (1..N) and ${PROBE_SHARD_COUNT} tell a test which device it is on
  --shard-all 2               run the whole suite on each of 2 running devices (like Maestro's --shard-all); results carry a "shard" number. Name the devices with --devices a,b (or the device argument "a,b"), else the first N connected ones are used; fewer running than N is an error. Not combinable with --shard N/M
  -e NAME=VALUE               set ${NAME} for the steps (repeatable, no spaces in the value; wins over the shell and probe.yaml environment:); a step may say ${NAME:-default}
  --shard-root <dir>          directory the shard keys are taken from (the same in every shard job)
  --host <ip> --token <tok>   WiFi mode for physical devices
  --agent-port 48700          agent port (alias of --port); usually not needed: an iOS simulator is dialed on
                               the port its own agent reports and an Android device on the first free host port
                               from 48686, so two devices run at once; an iOS app takes its port when it is built,
                               so on a single-device run a port it does not listen on is an error (with --devices and after a restart the CLI follows the port the app wrote). The port argument is the same value
  --grant notifications,camera  pre-grant OS permissions before the first test
                               (Android: pm grant; iOS simulator: simctl privacy; iOS
                               notifications: a watcher taps Allow when the alert appears)
  --locale de                 run the app in this language (BCP-47; Android 13+, iOS simulator)
  --locales de,ja,ar          run the whole suite once per language (reports get the tag in the name)
  --format junit              JUnit XML (add --junit-attempts to list every attempt of a re-run test, --junit-suffix/--junit-label to tell devices apart; --junit-artifacts to list each test's artifacts as relative "artifact:" lines; --property key=value, repeatable, adds a suite property)
  --crash-evidence            when a test fails because the app died (Android, iOS simulator), keep why: the exit reason or crash report, its text and the log of the test as artifacts
  --measure-all               measure every test (a window per test) with no script edits
  --contracts-out DIR         write a Pact v3 contract per provider (a JSON file each) into DIR from the app's real, non-mocked HTTP exchanges in the tests that passed; credentials are redacted, response values are synthetic examples checked by type (exact only where a test compared them with json "path" equals)
  --record                    record each step locally (screenshots, widget trees and app-client HTTP exchanges); recordings are never uploaded
  --record-dir DIR            recording base directory (default: reports_folder/recordings)
  --test-output-dir DIR       folder for the run's artifacts (screenshots, videos, recordings, crash evidence); overrides reports_folder (also the test_output_dir parameter). The pictures (take screenshot, the failure picture) are saved in DIR/screenshots, and a phone run's copies for the report are there too; without it they are saved in reports/screenshots and a phone run copies them into reports_folder/screenshots (or next to -o)
  --perf-baseline FILE        fail tests whose measurements regress against FILE (--perf-update-baseline writes it, --perf-tolerance 20)
  --perf-metrics LIST         metrics that gate (default memory,cpu,slow_frames,frame_time,data on physical devices, memory,cpu,data on emulators/simulators; all = also memory_growth,cpu_peak,frame_max)
  --perf-ignore LIST          metrics to leave out of the comparison; --perf-key-base DIR makes baseline keys relative to DIR
  --retry-failed N            re-run a failing test up to N extra times
  --ai-heal                   optional: add an advisory selector_proposal to each selector step that ran into its timeout in the JSON report
                               (needs ai: in probe.yaml; not applied, not verified; the step stays failed)
  --test-timeout 5m           wall-clock limit per test attempt (also defaults.test_timeout): a test that runs past it fails with "test exceeded <limit>" and the run goes on; 0 turns it off
  --fail-on-warning           treat agent warnings (a tap that did nothing, press enter with no focus, go back at the root) as step failures
  --clear-data-before-each-test  wipe the app's data and relaunch before every test (also defaults.clear_data_before_each_test); the CLI asks the person once per run, and this tool cannot answer for them (there is no --yes here), so set it in probe.yaml with the person's consent
  --visual-threshold 0.5      max allowed pixel difference in percent for compare screenshot (default 0.5); --visual-pixel-delta 8 is the per-pixel colour distance, 0 to 255 (default 8)
  --perf-history FILE         append this run's measurements to this JSON-lines file for the perf_trend tool (default <reports>/perf-history.jsonl); --no-perf-history records nothing
  --no-video                  turn video recording off for this run (overrides probe.yaml)
  --ai-triage                 after the run, ask the ai: model of probe.yaml to explain failures (advisory; never changes the results or the exit code)
  --analyze                   optional, opt in: after each test that passes, the vision model of probe.yaml's ai: block reviews its final screen for spelling, layout and UI defects and an HTML report is written (reports/analysis.html, or --analyze-report FILE; read the file, it is not returned as text). Needs ai: (provider: local keeps screenshots on the machine; BYOK sends them to that vendor only); ai.redact regions are blacked out before sending. --analyze-steps also reviews the screen after every step (at most 20 screens per test). Advisory: never changes results or the exit code
  --disable-animations       set timeDilation to 0.001 so Flutter animations end within a frame
  --redact-screenshots        the take screenshot step saves its picture with the ai.redact regions of probe.yaml blacked out (the Flutter surface only; --screenshot-source device is refused with rules; a rule that cannot be applied fails the step and saves no picture). The take_screenshot tool sets it itself when rules are set
  --screenshot-source auto|device|app  what screenshots show (the take screenshot step, the failure frame, the HTML report): auto (default) is the device's whole screen on a local simulator or emulator, so the keyboard and system dialogs are in the picture, and the Flutter surface elsewhere; device asks for the device's whole screen wherever a tool can take it; app is the Flutter surface only. A compare screenshot baseline keeps the kind it was recorded from (a baseline without a .meta.json is the surface); asking for the other kind fails and says to delete the baseline. The JSON result has a frames list that says where each picture came from
  --close-keyboard-before-action  close the on-screen keyboard first when the target of a tap, long press, double tap or type into lies under it (without it that step fails with "is under the on-screen keyboard"; a script can also say close keyboard before the step)
  --video                     record device screen during the run
  --smooth                    make the run nice to watch: visible tap press, text typed a few characters at a time, animated scrolls (slower)
  --web-dir DIR               a Flutter WEB run: serve the profile build in DIR (flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn) on 127.0.0.1 and run the tests in a headless Google Chrome; no device is used (also the web_dir parameter, or web.dir in probe.yaml). Chrome is found for you (macOS, Linux, Windows install places); name one with --chrome PATH, the chrome_path parameter, PROBE_CHROME or web.chrome_path. Nothing is downloaded. The page is 1280x800 by default (--window-size WxH, the window_size parameter or web.window_size); take screenshot and the picture on a failure work in a web run and are taken by the browser (compare screenshot and "of <selector>" are not available yet). The report file (--format json -o FILE, or the JSON report get_report reads) records the exact browser build in a "browser" field; the result text of this tool does not. Not combinable with --device, --devices, --parallel, --shard-split, --shard-all, --locale, --locales, a cloud provider, composite devices, --video, --record, --redact-screenshots, --screenshot-source, --port, --agent-port, --driver-port, --host, --token, --app-path, --grant, --no-grant-on-clear, --dial-timeout, --token-timeout, --reconnect-delay, --adb, --flutter, the --relay* flags and --cloud-url, --video-resolution, --video-framerate, --cloud-app, --cloud-device, --cloud-key, --cloud-secret (when given), video recording, and any upload of the report or results.
  --stream                    emit one ndjson line per test as it completes (requires --format json)

For composite multi-device tests use the composite_devices parameter.

Pass format "json" for a structured result instead of terminal text: {success, exit_code, total, passed, failed, skipped, duration_ms, results:[{name, file, status passed|failed|skipped, duration_ms, error, device, attempts, timed_out, source (the Dart file:line a generated test comes from), artifacts, crash (with --crash-evidence, a failed test whose app died: kind, summary, pid, files; the crash text and the log of the test are among the artifacts)}], warnings (the warnings the CLI printed, when there are any: a tests.execution_order name that matches no file, a compare screenshot that created its baseline and compared nothing)}. When the run produced no report (the CLI refused to start, or --output sent it to a file), the result has success, exit_code, error and the last lines of output.

Clearing app data (the clear app data step) in a parallel or composite run needs the consent that the --yes flag gives. This tool does not carry that consent: a run started here (--parallel, composite_devices, several devices) refuses the clear on every device unless that device is one the person has allowed to be wiped without a question in their own settings (probe prefs). A --yes or -y in any argument is refused. The refused step fails with the hint to pass --yes, which the person runs from a terminal.

This call blocks until the run ends. For multi-device runs (--parallel, composite_devices, several devices) or any run that may outlast your tool timeout, use start_tests instead: it returns a job_id at once and you poll test_status.`,
		InputSchema: mcpSchema{
			Type:       "object",
			Properties: testRunProps,
		},
	},
	{
		Name: "start_tests",
		Description: `Start FlutterProbe tests in the background and return a job_id immediately, instead of blocking like run_tests. Use it for multi-device runs (--parallel, composite_devices, several devices), large suites, --retry-failed, or anything that may outlast your tool timeout: a blocking call that times out is reported as failed even though the run continues.

Takes the same arguments as run_tests (see its description for the flags, among them --web-dir for a Flutter web run: the web_dir, chrome_path and window_size parameters work here too), including the rule that a multi-device run refuses to clear app data unless the person's own settings allow it: there is no yes option here. Then poll test_status (state, elapsed time, the last lines of output), call test_result once the state is passed, failed or cancelled, and call cancel_tests to stop a run. Jobs live in this server process: they are killed when it exits and forgotten if it restarts.`,
		InputSchema: mcpSchema{
			Type:       "object",
			Properties: testRunProps,
		},
	},
	{
		Name:        "test_status",
		Description: "Progress of a background run started with start_tests: state (running, passed, failed, cancelled), elapsed seconds, the last lines of output, and the exit code once it has finished. Cheap; poll it every few seconds.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"job_id"},
			Properties: map[string]mcpProp{
				"job_id":     {Type: "string", Description: "The job_id returned by start_tests"},
				"tail_lines": {Type: "string", Description: "How many trailing output lines to return (default 20, max 500)"},
			},
		},
	},
	{
		Name:        "test_result",
		Description: "The full retained output and exit code of a finished background run (the last 1 MB of output; output_dropped_bytes says how much earlier output was cut). Errors while the run is still going: poll test_status first. For machine-readable results start the run with format \"json\" (or --format json in flags) and pass format \"json\" here for a compact structured result instead of the raw output, or call get_report.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"job_id"},
			Properties: map[string]mcpProp{
				"job_id": {Type: "string", Description: "The job_id returned by start_tests"},
				"format": {Type: "string", Description: "\"json\" returns job_id, state, duration_s and the structured run result (as run_tests format json) built from the run's JSON report, without the raw output; needs a run started with format json. Default: text, the full retained output"},
			},
		},
	},
	{
		Name:        "cancel_tests",
		Description: "Stop a background run started with start_tests. The run's whole process group gets SIGTERM and is killed if it has not exited within 5 seconds. A finished job is reported as already finished.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"job_id"},
			Properties: map[string]mcpProp{
				"job_id": {Type: "string", Description: "The job_id returned by start_tests"},
			},
		},
	},
	{
		Name:        "list_files",
		Description: "List the .probe test files under a directory (or one file), one path per line, sorted. Walks the directory itself; hidden directories, node_modules and build are not entered, list_files does not enter them while run_tests does run tests in them; a folder it could not open, or a .probe link it does not list (one that cannot be resolved, such as a missing target or a loop of links; one that points outside the working directory; one that does not point to a file), is named after the list under \"Not listed:\" with the reason of each (up to 10, the rest counted), a path (a directory or a file) that is not under the working directory is refused, and an answer is cut at 5000 files.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"path": {Type: "string", Description: "Directory or .probe file to list, under the working directory (default: tests)"},
			},
		},
	},
	{
		Name:        "migrate_maestro",
		Description: `Convert Maestro YAML flows to ProbeScript .probe files. Walks directories recursively (feature-subdirectory suites are the real-world norm) and mirrors the source layout in the output directory. Supports Maestro 2.x syntax (launchApp with all its options: appId, clearState, clearKeychain, stopApp, permissions and arguments, which become open the app with "..." written once per platform; a plain launchApp becomes restart the app because Maestro stops a running app first; retry maxRetries N becomes retry N+1 times because Maestro counts the repeats after the first run; setPermissions, retry, assertScreenshot (path becomes against, thresholdPercentage becomes within N percent, default 95, cropOn becomes of; takeScreenshot cropOn becomes of), extendedWaitUntil, scrollUntilVisible, eraseText, ...); a selector index becomes an ordinal (index 0 is 1st) and pasteText becomes paste from clipboard plus type \"<clipboard>\"; a Maestro text selector that is a regular expression (tapOn "Item.*", assertVisible "Order #\\d+") becomes the regex form (tap on regex "Item.*"), which compares the whole text like Maestro does, while a tapOn, longPressOn or doubleTapOn selector with enabled, checked, focused or selected becomes a state word after the selector (tap on "Save" enabled; enabled: false is disabled), and a selector with both text and id becomes "Save" in #save; a childOf inside a childOf becomes a chain (tap on "Buy" in #row in #list), containsDescendants with several items becomes tap on #card containing "A" and "B", and an id with a ${NAME} in it stays (tap on #card_${N}); a plain text stays a substring match and a regular expression in extendedWaitUntil stays a TODO; constructs with no ProbeScript equivalent (e.g. relativePoint coordinate taps, an index next to below or a state filter) become clearly-flagged TODO comments plus a warning rather than silently corrupted output. Nothing is dropped silently: every option key of a command that the converter has no ProbeScript form for, and every flow header key it does not read (jsEngine, properties, ...), gets a warning that names it, and the result counts todo_steps and warning_steps (steps lost or approximated); pass strict \"true\" to fail the call when either is above zero. Conversion warnings (unsupported commands, dropped options) are returned in the result as "warning:" lines; nothing is written to stdout besides JSON-RPC. Every output file is linted with the real lint; the result gives a per-file verdict (converted, converted_with_todos, failed), a summary of the TODOs left by category and the same JSON report the CLI writes with --report, with each file's TODO lines. Pass yaml for inline YAML (returns the ProbeScript, writes nothing) or dry_run "true" to write nothing. Pass format "annotations" (experimental) to get annotated Dart for flutter_probe_annotation instead of .probe files: one .dart file per flow with a @ProbeSuite, the tests, recipes and hooks as annotation steps (put the files under lib/ of a package with flutter_probe_annotation and flutter_probe_gen, then run dart run build_runner build to write the .probe); a step the annotations have no form for becomes a TODO(migrate) comment plus a warning and is counted in the report, and with dry_run or yaml each file's dart field holds the Dart. A directory with a config.yaml is a Maestro workspace: its flows globs (and ! exclusions) pick the flows, flow tags become @tags, onFlowStart and onFlowComplete become before each test and after each test hooks, and a probe.yaml is written to the output directory (never over an existing one) with the app id, the flows globs as tests.include, executionOrder as tests.execution_order and tests.continue_on_failure, includeTags and excludeTags as defaults.include_tags and defaults.exclude_tags, and testOutputDir as reports_folder; every config.yaml key without a probe.yaml equivalent (platform, cloud and notification settings, unknown keys) is one note in the result and one comment line in the file, never dropped silently. A runFlow with env becomes a recipe call with the values as named arguments (flow login with USER=\"bob\"), and ${USER} inside the recipe reads the value of the call; runFlow commands with env become a recipe of their own in the same file (recipe \"inline <flow> 1\").`,
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"source":  {Type: "string", Description: "Maestro flow file or directory to convert (directories are walked recursively)"},
				"output":  {Type: "string", Description: "Output directory for .probe files (default: alongside each source file)"},
				"yaml":    {Type: "string", Description: "Inline Maestro YAML to convert instead of a file; nothing is written and the ProbeScript is returned in the result (source is then not needed)"},
				"dry_run": {Type: "string", Description: "\"true\" converts and lints without writing any file; each file's `probe` field holds the ProbeScript (and `dart` the annotated Dart with format annotations)"},
				"strict":  {Type: "string", Description: "\"true\" makes the call fail (isError) when any step was lost or approximated: a TODO step, a conversion warning (an option key ProbeScript has no form for is named in one) or a failed file; the same as probe migrate maestro --strict. The result always reports todo_steps and warning_steps, strict or not."},
				"format":  {Type: "string", Description: "\"probe\" (default) writes .probe files; \"annotations\" (experimental) writes annotated Dart files for flutter_probe_annotation, the same as probe migrate maestro --format annotations"},
			},
		},
	},
	{
		Name:        "lint",
		Description: "Validate .probe files without running them. Fails on a step or recipe call that resolves to nothing and on a selector that can never match; warns on unresolved placeholders, unknown use files, count or zero-state text checks, and a recipe declared with a name that a call cannot reach (it starts with a ProbeScript keyword or a filler word the parser drops, or has capital letters). It also checks hook and composite test bodies, which `probe test --dry-run` does not. With contract \"true\" every `when ... respond` mock is also checked against the OpenAPI 3.x files named by contracts.openapi in probe.yaml: the status and content type must be declared and the JSON body must match the response schema (a mock that drifted from the API fails, with its line; a url the contract does not declare, and a schema part that is not checked such as oneOf, only warn).",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"paths":    {Type: "string", Description: "Space-separated paths to lint (default: tests/)"},
				"contract": {Type: "string", Description: "\"true\" also checks each mock against the OpenAPI files in contracts.openapi of probe.yaml (the same as probe lint --contract); fails when none is configured"},
				"strict":   {Type: "string", Description: "\"true\" makes the call fail when any file has a warning (the same as probe lint --strict); without it only errors fail it. The warnings are reported either way."},
			},
		},
	},
	{
		Name:        "take_screenshot",
		Description: "Capture the current screen of the running Flutter app on a device and return the image. This tool has no web route: a picture of a Flutter web page is taken inside a web run, with run_tests web_dir and a take screenshot step (the browser takes it). When several apps on an iOS simulator have Probe tokens, set project.app in probe.yaml to select the target app. A device picture (on a local simulator or emulator, with source auto or device and without ai.redact rules) is taken after the app has settled and its scheduled frames have run, within about 3 seconds; a surface picture is the agent's own capture. On a local simulator or emulator the picture is the device's whole screen, so the on-screen keyboard, the status bar and a system dialog are in it; on a physical iPhone or in a cloud run it is the Flutter surface only, and the answer says so (and says when the keyboard is up and missing from the picture). The `source` parameter picks: auto (default), device (the device's whole screen where a tool can take it) or app (the Flutter surface only, what every earlier version returned). With ai.redact rules in probe.yaml the picture is redacted before it is returned: it is the Flutter surface only (source device is refused, with the reason), with the widgets of the rules blacked out; if a rule cannot be applied no picture is returned and the answer says why. The capture run reads probe.yaml only: rules, or a file that cannot be read, only in a probe.<platform>.yaml of the folder mean no picture. Without rules in any config file nothing changes.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"name":   {Type: "string", Description: "Screenshot name (default: mcp_capture)"},
				"device": {Type: "string", Description: "Target device id (serial or UDID; default: first available)"},
				"source": {Type: "string", Description: "auto (default: the device's whole screen on a simulator or emulator, the Flutter surface elsewhere) | device | app (the Flutter surface only)"},
				"port":   {Type: "string", Description: portPropDescription},
			},
		},
	},
	{
		Name:        "get_report",
		Description: "Read the most recently modified JSON test run report. Use generate_report to convert it to HTML. An HTML report has its screenshots inside it as data:image/... URIs; with ai.redact rules in probe.yaml, in a probe.<name>.yaml of the working directory or in the config file a JSON report names (or a config that cannot be read) they are left out of the text that is returned.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"path": {Type: "string", Description: "Explicit report file path (default: most recently modified *.json in reports/)"},
			},
		},
	},
	{
		Name:        "perf_trend",
		Description: `Show how a measured performance number changed over past runs (from reports/perf-history.jsonl, written by probe test whenever a test uses start measuring ... stop measuring). Returns one line per measurement with a sparkline, the latest value and the change since the first run. Metrics: memory, memory_growth, cpu, cpu_peak, slow_frames, frame_time, frame_max, data.`,
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"metric":  {Type: "string", Description: "memory (default) | memory_growth | cpu | cpu_peak | slow_frames | frame_time | frame_max | data"},
				"filter":  {Type: "string", Description: "Only measurements whose key (file::test::name) contains this text"},
				"last":    {Type: "string", Description: "How many of the latest runs to include (default 30)"},
				"history": {Type: "string", Description: "History file (default reports/perf-history.jsonl)"},
			},
		},
	},
	{
		Name:        "perf_compare",
		Description: "Compare two performance baseline files (written by probe test --perf-baseline FILE --perf-update-baseline) and list every measurement that got worse by more than the tolerance in the second one. Use it to compare a branch with main.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"baseline", "candidate"},
			Properties: map[string]mcpProp{
				"baseline":  {Type: "string", Description: "The reference baseline file"},
				"candidate": {Type: "string", Description: "The baseline file to check against it"},
				"tolerance": {Type: "string", Description: "Percent a number may exceed the reference by (default 20)"},
				"metrics":   {Type: "string", Description: "Metrics to compare, comma separated, or all (default: memory,cpu,slow_frames,frame_time,data)"},
			},
		},
	},
	{
		Name:        "generate_test",
		Description: "Use AI to generate a .probe test file from a natural language description. It follows the ai: block in probe.yaml (a local OpenAI-compatible model such as Ollama or LM Studio works with no API key); without an ai: block it uses the Anthropic key.",
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"prompt"},
			Properties: map[string]mcpProp{
				"prompt": {Type: "string", Description: "Natural language description of the test to generate"},
				"model":  {Type: "string", Description: "Claude model name when the Anthropic key is used (default: the CLI's own default); ignored with an ai: block that names another provider"},
				"output": {Type: "string", Description: "Output file path (default: tests/<generated_name>.probe)"},
			},
		},
	},
	// ---- Project management ----
	{
		Name:        "init_project",
		Description: "Initialize a new FlutterProbe project in the current working directory. Creates probe.yaml with sensible defaults (set project.app to the app's id) and tests/ with a sample test that only opens the app. Run once when setting up a new Flutter app for testing.",
		InputSchema: mcpSchema{Type: "object"},
	},
	{
		Name:        "validate_project",
		Description: "Check probe.yaml and the probe_version pin without connecting to a device or running tests. Returns a JSON report (schema probe.validate/1) with the checks config, pin and tests. Each check has a status (ok, warn or fail) and a fix for any line that is not ok. Use it before probe test, in CI, or when a run was refused because the installed CLI does not meet probe_version. A failed check is a normal result: read the report and fix what it names.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"config": {Type: "string", Description: "Path to probe.yaml (default: probe.yaml in the working directory)"},
			},
		},
	},
	{
		Name:        "doctor",
		Description: "Check that this project and this machine are ready for probe test: probe.yaml, the tests folder, the Flutter SDK, the platform tools (adb for Android, xcrun for iOS), the visible devices and, in a project with web.dir, web.chrome_path or PROBE_CHROME, the Google Chrome and the web build of a Flutter web run (the version is read with chrome --version, no browser starts); in a project that uses flutter_probe_annotation or flutter_probe_gen it also warns about missing build_runner setup, missing generated tests under tests/generated and a CI that does not run build_runner. Returns a JSON report (schema probe.doctor/1) with ok and one check per line, each with a status (ok, warn or fail) and a fix for any line that is not ok. It changes nothing and lists devices read-only. Use it when a first run fails, or before probe test.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"config": {Type: "string", Description: "Path to probe.yaml (default: probe.yaml in the working directory)"},
			},
		},
	},
	{
		Name:        "cheat_sheet",
		Description: "Return the ProbeScript cheat sheet: the reserved words and a runnable example for every step form (tap, type, see, wait, swipe, scroll, system dialogs, recipes, hooks, composite tests and more). It is generated from the grammar page (the complete EBNF), so it matches what write_test and session_step accept. Call it once before writing a test or a step. Read-only. Pass section (for example Tap, Wait, Assertions, System dialogs) to get only the matching sections; an unknown section lists the section names.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"section": {Type: "string", Description: "Only the sections whose heading contains this text (case-insensitive), e.g. Tap or Wait. Default: the whole sheet"},
			},
		},
	},
	{
		Name:        "update_status",
		Description: "Report whether a newer stable FlutterProbe release exists than this server's version. Read-only: it asks GitHub at most once a day, follows the probe CLI's opt-out (PROBE_NO_UPDATE_CHECK=1, or `probe prefs set update-check off`), and reports the latest version as unknown, without an error, when GitHub cannot be reached. Returns JSON: current, latest (empty when unknown), update_available, source (network, cache, disabled or unknown), release_url and checked_at.",
		InputSchema: mcpSchema{Type: "object"},
	},
	{
		Name:        "generate_report",
		Description: "Generate a standalone, self-contained HTML test report (one file; a failed test's screenshots are inside it) from a JSON results file. Pass format \"html-detailed\" to add every test's step list (status, time, error, the screenshot a step took) and all screenshots. Pass --open in flags to open it in the browser immediately.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"input":  {Type: "string", Description: "JSON report path (default: most recently modified *.json in reports/)"},
				"output": {Type: "string", Description: "HTML output path (default: reports/report.html)"},
				"flags":  {Type: "string", Description: "Extra probe report flags (e.g. --open)"},
				"format": {Type: "string", Description: "\"html\" (default) or \"html-detailed\" (adds the step list of every test and all screenshots)"},
			},
		},
	},
	{
		Name: "triage_failure",
		Description: `OPTIONAL and advisory: explain the failed tests in a JSON results file using the AI model configured in probe.yaml (ai: block — a local OpenAI-compatible model such as Ollama or LM Studio works with no API key).
Returns a short probable cause and next step per failure. It never re-runs tests and never changes results. If no ai: block is configured, or the model is unreachable, it says so and nothing else is affected — tests do not need it. Run ` + "`probe ai doctor`" + ` to check a provider. Failure text from FlutterProbe includes the failing line, the step and the visible texts/keys, which is what the model reasons over.`,
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"input":  {Type: "string", Description: "JSON report path from run_tests --format json (default: most recently modified *.json in reports/)"},
				"output": {Type: "string", Description: "Optional markdown file to also write the advice to"},
			},
		},
	},
	{
		Name: "system_dialog",
		Description: `Inspect and answer OS-level system dialogs that live outside the Flutter app and are invisible to get_widget_tree: iOS permission alerts, the StoreKit "Sign in to Apple Account" sheet, the app's iOS share (activity) sheet, Android permission dialogs. Works on iOS simulators (needs Xcode; the driver downloads on first use) and Android emulators/devices.
Actions: list (titles, buttons, fields of what is showing), see, tap (needs button), dismiss (Cancel / Don't Allow / Not Now / Ask App Not to Track; closes a share sheet via its Close button, a tap outside or a swipe down; no-op if none), wait (appears; set gone=true to wait for it to disappear), sign-in-sandbox (StoreKit sandbox tester from the PROBE_SANDBOX_USER / PROBE_SANDBOX_PASSWORD environment variables; no-op if no sheet shows).
Typing into system fields is intentionally not available here so secrets never pass through an agent: use the ProbeScript step type "$ENV_VAR" into system field "Password" in a test, which reads the environment and masks the value.`,
		InputSchema: mcpSchema{
			Type:     "object",
			Required: []string{"action"},
			Properties: map[string]mcpProp{
				"action": {Type: "string", Description: "list | see | tap | dismiss | wait | sign-in-sandbox"},
				"app":    {Type: "string", Description: "Bundle id of the app under test, whose share sheet is also detected on iOS (default: project.app from probe.yaml)"},
				"button": {Type: "string", Description: "Button label for tap, e.g. Allow"},
				"title":  {Type: "string", Description: "Only match a dialog whose text contains this"},
				"gone":   {Type: "string", Description: "For wait: \"true\" waits for the dialog to disappear"},
				"device": {Type: "string", Description: "Simulator UDID or Android serial (default: the only booted/connected device)"},
			},
		},
	},
	{
		Name:        "record",
		Description: "Record user interactions with the running Flutter app and generate a .probe test file. Records for the specified duration (default 30s), then returns the generated file content (with ai.redact rules in the project, a picture inside it is left out and a picture file is refused). Requires a WebSocket-connected device (simulators/emulators); physical-device WiFi connections are not supported for recording.",
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"output":      {Type: "string", Description: "Output .probe file path (default: tests/recorded.probe)"},
				"device":      {Type: "string", Description: "Target device id (default: first available)"},
				"timeout":     {Type: "string", Description: "Max recording duration as a Go duration (default: 30s)"},
				"keep_pauses": {Type: "string", Description: "\"true\" writes the idle gaps between your actions as wait N seconds (default: a pause writes nothing, or wait until \"X\" appears before a tap on X); same as defaults.record_keep_pauses in probe.yaml"},
			},
		},
	},
}

func (s *Server) handle(line string) *mcpResponse {
	var req mcpRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		return &mcpResponse{
			JSONRPC: "2.0",
			Error:   map[string]any{"code": -32700, "message": "Parse error: " + err.Error()},
		}
	}

	switch req.Method {
	case "initialize":
		return &mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "probe-mcp", "version": Version},
				"instructions":    serverInstructions,
			},
		}

	case "tools/list":
		return &mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": tools},
		}

	case "tools/call":
		cs, end := s.beginCall(req.ID)
		resp := cs.callTool(req)
		if end() {
			return toolErrResp(req.ID, "cancelled by the client")
		}
		if cs.usedProbePath != "" && resp != nil && resp.Error == nil {
			notice := s.cliVersionNotice(cs.usedProbePath)
			if notice == "" {
				return resp
			}
			if result, ok := resp.Result.(map[string]any); ok {
				if content, ok := result["content"].([]map[string]any); ok {
					result["content"] = append(content, map[string]any{"type": "text", "text": notice})
				}
			}
		}
		return resp

	case "notifications/initialized":
		return nil

	case "notifications/cancelled":
		s.handleCancelled(req.Params)
		return nil

	default:
		return &mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   map[string]any{"code": -32601, "message": "Method not found: " + req.Method},
		}
	}
}

func (s *Server) callTool(req mcpRequest) *mcpResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errResp(req.ID, -32602, "Invalid params: "+err.Error())
	}

	var args map[string]string
	_ = json.Unmarshal(params.Arguments, &args)
	if args == nil {
		args = map[string]string{}
	}

	// FP-281: the port argument of the tools that talk to the agent becomes --agent-port of the probe test they run.
	if portTools[params.Name] {
		merged, err := mergePortArg(args["flags"], args["port"])
		if err != nil {
			return errResp(req.ID, -32602, err.Error())
		}
		args["flags"] = merged
	}

	switch params.Name {
	case "list_devices":
		return s.listDevices(req.ID)
	case "list_simulators":
		return s.listSimulators(req.ID)
	case "list_avds":
		return s.listAVDs(req.ID)
	case "start_device":
		return s.startDevice(req.ID, params.Arguments)
	case "shutdown_device":
		return s.shutdownDevice(req.ID, args["udid"], args["serial"])
	case "set_device_setting":
		return s.runProbeArgs(req.ID, setDeviceSettingArgs(args)...)
	case "device_logs":
		return s.deviceLogs(req.ID, params.Arguments)
	case "set_permissions":
		return s.setPermissions(req.ID, params.Arguments)
	case "get_widget_tree":
		return s.getWidgetTree(req.ID, args["device"], args["compact"] == "true", args["format"], portOnlyFlags(args["port"]))
	case "read_test":
		return s.readTest(req.ID, args["path"])
	case "write_test":
		return s.writeTest(req.ID, args["path"], args["content"])
	case "list_annotated_tests":
		return s.listAnnotatedTests(req.ID, args)
	case "generate_annotated_tests":
		return s.generateAnnotatedTests(req.ID, args)
	case "run_script":
		format, err := resultFormat(args["format"])
		if err != nil {
			return errResp(req.ID, -32602, err.Error())
		}
		if format == formatJSON {
			return s.runScriptStructured(req.ID, args["script"], args["flags"], args["device"])
		}
		return s.runScript(req.ID, args["script"], args["flags"], args["device"])
	case "run_tests":
		return s.runTests(req.ID, args)
	case "start_tests":
		return s.startTests(req.ID, args)
	case "session_open":
		return s.sessionOpen(req.ID, args)
	case "session_step":
		return s.sessionStep(req.ID, args)
	case "session_close":
		return s.sessionClose(req.ID, args)
	case "http_log":
		return s.httpLog(req.ID, args)
	case "contract_check":
		return s.contractCheck(req.ID, args)
	case "contract_export":
		return s.contractExport(req.ID, args)
	case "test_status":
		return s.testStatus(req.ID, args)
	case "test_result":
		return s.testResult(req.ID, args)
	case "cancel_tests":
		return s.cancelTests(req.ID, args)
	case "list_files":
		return s.listFiles(req.ID, args["path"])
	case "migrate_maestro":
		return s.migrateMaestro(req.ID, args["source"], args["output"], args["yaml"], args["format"], args["dry_run"] == "true", args["strict"] == "true")
	case "lint":
		var extra []string
		if args["contract"] == "true" {
			extra = append(extra, "--contract")
		}
		if args["strict"] == "true" {
			extra = append(extra, "--strict")
		}
		out, err := s.runProbe("lint", args["paths"], "", strings.Join(extra, " "), "")
		return textResp(req.ID, out, err)
	case "take_screenshot":
		return s.takeScreenshot(req.ID, args["name"], args["device"], args["source"], portOnlyFlags(args["port"]))
	case "studio_open_workspace", "studio_list_devices", "studio_connect", "studio_run_file", "studio_run_script", "studio_cancel",
		"studio_run_state", "studio_results", "studio_screenshot", "studio_widget_tree", "studio_ui_state",
		"studio_list_dir", "studio_read_file", "studio_disconnect":
		return s.studioTool(req.ID, params.Name, args, params.Arguments)
	case "get_report":
		return s.getReport(req.ID, args["path"])
	case "perf_trend":
		cmdArgs := []string{"perf", "trend"}
		if args["metric"] != "" {
			cmdArgs = append(cmdArgs, "--metric", args["metric"])
		}
		if args["filter"] != "" {
			cmdArgs = append(cmdArgs, "--filter", args["filter"])
		}
		if args["last"] != "" {
			cmdArgs = append(cmdArgs, "--last", args["last"])
		}
		if args["history"] != "" {
			cmdArgs = append(cmdArgs, "--history", args["history"])
		}
		return s.runProbeArgs(req.ID, cmdArgs...)
	case "perf_compare":
		if args["baseline"] == "" || args["candidate"] == "" {
			return errResp(req.ID, -32602, "baseline and candidate are required")
		}
		cmdArgs := []string{"perf", "compare", args["baseline"], args["candidate"]}
		if args["tolerance"] != "" {
			cmdArgs = append(cmdArgs, "--tolerance", args["tolerance"])
		}
		if args["metrics"] != "" {
			cmdArgs = append(cmdArgs, "--metrics", args["metrics"])
		}
		return s.runProbeArgs(req.ID, cmdArgs...)
	case "generate_test":
		return s.generateTest(req.ID, args["prompt"], args["output"], args["model"])
	case "init_project":
		return s.initProject(req.ID)
	case "doctor":
		return s.doctorProject(req.ID, args["config"])
	case "update_status":
		return s.updateStatus(req.ID)
	case "cheat_sheet":
		return s.cheatSheet(req.ID, args["section"])
	case "validate_project":
		return s.validateProject(req.ID, args["config"])
	case "generate_report":
		return s.generateReport(req.ID, args["input"], args["output"], args["flags"], args["format"])
	case "triage_failure":
		return s.triageFailure(req.ID, args["input"], args["output"])
	case "system_dialog":
		return s.systemDialog(req.ID, args)
	case "record":
		return s.record(req.ID, args["output"], args["device"], args["timeout"], args["keep_pauses"] == "true")
	default:
		return errResp(req.ID, -32602, "Unknown tool: "+params.Name)
	}
}

// ---- Tool implementations ----

// migrateMaestro converts Maestro YAML flows to ProbeScript, sharing the
// exact discovery + conversion code the CLI's `probe migrate maestro` uses.
func (s *Server) migrateMaestro(id any, source, output, inlineYAML, format string, dryRun, strict bool) *mcpResponse {
	if !migrate.ValidFormat(format) {
		return errResp(id, -32602, fmt.Sprintf("migrate_maestro: unknown format %q: use probe (the default) or annotations (experimental)", format))
	}
	if source == "" && inlineYAML == "" {
		return errResp(id, -32602, "migrate_maestro: source is required (or pass yaml)")
	}
	if inlineYAML != "" {
		// Inline YAML is converted from a scratch file and never written next to anything: the result
		// carries the ProbeScript, as for a dry run.
		dir, err := os.MkdirTemp("", "probe-migrate-")
		if err != nil {
			return toolErrResp(id, err.Error())
		}
		defer os.RemoveAll(dir)
		if err := os.WriteFile(filepath.Join(dir, "flow.yaml"), []byte(inlineYAML), 0o600); err != nil {
			return toolErrResp(id, err.Error())
		}
		source, dryRun = dir, true
	}
	files, err := migrate.DiscoverYAMLFiles([]string{source})
	if err != nil {
		return toolErrResp(id, err.Error())
	}
	if len(files) == 0 {
		return textResp(id, "No Maestro YAML files found under "+source, nil)
	}
	cfg, err := config.LoadFile("probe.yaml")
	if err != nil {
		cfg = config.Default()
	}
	// The same report the CLI prints; nothing is written to stdout, which carries the JSON-RPC stream.
	rep := migrate.MigrateFormat(files, output, cfg, dryRun, format)
	data, _ := json.MarshalIndent(rep, "", "  ")
	text := rep.Summary() + "\nReport (JSON):\n" + string(data)
	var strictErr error
	if strict {
		if msg := rep.StrictError(); msg != "" {
			text = msg + "\n\n" + text
			strictErr = errors.New(msg)
		}
	}
	return textResp(id, text, strictErr)
}

// getWidgetTree is get_widget_tree; compact reduces the dump to keyed widgets and controls (compactWidgetTree).
func (s *Server) getWidgetTree(id any, deviceID string, compact bool, format, portFlags string) *mcpResponse {
	if format != "" && format != "text" && format != "json" {
		return errResp(id, -32602, "format must be \"text\" or \"json\"")
	}
	script := "test \"mcp_widget_tree\"\n  dump widget tree\n"
	out, err := s.runInlineScript(script, portFlags, deviceID)
	if err != nil {
		return textResp(id, out, err)
	}
	tree := extractBlock(out, "[widget_tree]", "[/widget_tree]")
	if tree == "" {
		return textResp(id, "Widget tree not available. Ensure the app is running and connected.\n"+out, fmt.Errorf("no tree"))
	}
	if compact {
		tree = compactWidgetTree(tree)
	}
	if format == "json" {
		j, err := widgettree.JSON(tree)
		if err != nil {
			return textResp(id, "widget tree to JSON: "+err.Error(), err)
		}
		tree = j
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": tree}},
	}}
}

func (s *Server) readTest(id any, path string) *mcpResponse {
	if path == "" {
		return errResp(id, -32602, "path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return textResp(id, "Cannot read file: "+err.Error(), err)
	}
	text, err := fileTextForAI(path, data) // FP-322: no picture that was not redacted
	if err != nil {
		return textResp(id, "Cannot return file: "+err.Error(), err)
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
	}}
}

func (s *Server) writeTest(id any, path, content string) *mcpResponse {
	if path == "" {
		return errResp(id, -32602, "path is required")
	}
	if !strings.HasSuffix(path, ".probe") {
		return errResp(id, -32602, "path must end in .probe")
	}
	if content == "" {
		return errResp(id, -32602, "content is required")
	}
	if isGeneratedPath(path) {
		msg := generatedRefusal(path)
		return textResp(id, msg, errors.New(msg))
	}
	// Validate ProbeScript syntax before touching the filesystem. A parse error
	// is returned without creating the file so agents get immediate feedback.
	if _, err := parser.ParseFile(content); err != nil {
		return textResp(id, fmt.Sprintf("ProbeScript syntax error (file not written): %v", err), err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return textResp(id, "Cannot create directory: "+err.Error(), err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return textResp(id, "Cannot write file: "+err.Error(), err)
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("Written: %s (%d bytes)", path, len(content))}},
	}}
}

// hostedUploadPrefix names the probe test flags that send a report or a run to the hosted service. The MCP keeps to the
// local tool surface, so run_tests and run_script refuse these flags before the CLI runs.
const hostedUploadPrefix = "--upload-"

// refusedHostedFlag returns an error when a flags string names a hosted upload flag.
func refusedHostedFlag(flags string) error {
	for _, f := range strings.Fields(flags) {
		name, _, _ := strings.Cut(f, "=")
		if strings.HasPrefix(name, hostedUploadPrefix) {
			return fmt.Errorf("hosted upload is not available through MCP (%s): run the CLI from a terminal to upload", name)
		}
	}
	return nil
}

// refusedConsentFlag refuses a --yes that would reach the CLI through any argument: -y, --yes, and a short-flag cluster that holds a y. --yes
// is the person's consent to a destructive step (clear app data), and an AI-driven tool must not be able to carry it. Every value that becomes
// a CLI argument is checked, so a -y in paths, tag, device or composite_devices is refused as well as one in flags.
func refusedConsentFlag(values ...string) error {
	for _, v := range values {
		for _, f := range strings.Fields(v) {
			if isConsentFlag(f) {
				return fmt.Errorf("--yes is not available through MCP (%s): it is the person's consent to a destructive step; a run that needs it is started from a terminal with probe test --yes", f)
			}
		}
	}
	return nil
}

func isConsentFlag(tok string) bool {
	if tok == "--yes" || strings.HasPrefix(tok, "--yes=") {
		return true
	}
	if strings.HasPrefix(tok, "--") || !strings.HasPrefix(tok, "-") {
		return false
	}
	return strings.ContainsRune(tok[1:], 'y')
}

func (s *Server) runScript(id any, script, flags, deviceID string) *mcpResponse {
	if script == "" {
		return errResp(id, -32602, "script is required")
	}
	if err := refusedHostedFlag(flags); err != nil {
		return textResp(id, err.Error(), err)
	}
	if err := refusedConsentFlag(flags, deviceID); err != nil {
		return textResp(id, err.Error(), err)
	}
	out, err := s.runInlineScript(script, flags, deviceID)
	return textResp(id, out, err)
}

// formatPropDescription documents the format argument of the run tools.
const formatPropDescription = "\"json\" returns a structured result: success, exit_code, total, passed, failed, skipped, duration_ms and one entry per test (name, file, status, duration_ms, error, device) and warnings when the CLI printed any. The run gets --format json; a --format other than json in flags is refused. Default: text, the CLI's terminal output"

// testRunProps are the arguments shared by run_tests and start_tests.
var testRunProps = map[string]mcpProp{
	"paths":             {Type: "string", Description: "Space-separated .probe file paths or directories (default: tests/)"},
	"tag":               {Type: "string", Description: "Only run tests with this tag (e.g. smoke); several tags separated by commas; case and a leading @ are ignored. Same as include_tags"},
	"include_tags":      {Type: "string", Description: "Only run tests carrying any of these tags (comma-separated = OR, e.g. smoke,critical); case and a leading @ are ignored; overrides defaults.include_tags of probe.yaml"},
	"exclude_tags":      {Type: "string", Description: "Skip tests carrying any of these tags (comma-separated, e.g. wip,slow); applied after the include tags; overrides defaults.exclude_tags of probe.yaml"},
	"test_output_dir":   {Type: "string", Description: "Folder the run writes its artifacts to (screenshots, videos, recordings, crash evidence, performance history): probe test --test-output-dir, like Maestro's. Overrides reports_folder of probe.yaml (default: reports). The pictures (take screenshot, the picture of a failed test) are saved in <dir>/screenshots and the report links point there, also on a phone run; without this parameter they are saved in reports/screenshots, and a phone run copies them into reports_folder/screenshots (or next to -o) where the report links to them. Which files run, and in which order, is set by tests.include and tests.execution_order in probe.yaml"},
	"flags":             {Type: "string", Description: "Additional probe test flags (see description for key options)"},
	"port":              {Type: "string", Description: portPropDescription},
	"device":            {Type: "string", Description: "Primary device id (serial or UDID; default: first available). With --shard-split/--shard-all in flags: a comma-separated list of the N devices to use (a,b)"},
	"format":            {Type: "string", Description: formatPropDescription},
	"web_dir":           {Type: "string", Description: "A Flutter web run: the folder of the profile web build (flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn). The tests run in a headless Google Chrome the CLI starts and serves the build on 127.0.0.1; no device is used, so device, composite_devices, --parallel, --locale(s) and a cloud provider cannot be combined with it. probe test --web-dir; also web.dir in probe.yaml"},
	"chrome_path":       {Type: "string", Description: "With web_dir: the Google Chrome to run (probe test --chrome). Default: PROBE_CHROME, web.chrome_path of probe.yaml, then the installed Chrome. Nothing is downloaded. The report's \"browser\" field holds the exact build that ran"},
	"window_size":       {Type: "string", Description: "With web_dir: the size of the page, WIDTHxHEIGHT in pixels (probe test --window-size; default 1280x800, 200 to 4096 each way; overrides web.window_size of probe.yaml). Screenshots of a web run have this size."},
	"composite_devices": {Type: "string", Description: "Space-separated ALIAS=SPEC pairs for composite multi-device tests. Formats: host:port/token (WiFi), iOS UDID, or Android serial. Example: \"A=192.168.1.10:48686/tok B=emulator-5556\""},
}

// buildTestArgs turns run_tests/start_tests arguments into a `probe test`
// command line. Both tools go through it, so the hosted-upload refusal applies
// to a background run exactly as it does to a blocking one.
func buildTestArgs(args map[string]string) ([]string, error) {
	format, err := resultFormat(args["format"])
	if err != nil {
		return nil, err
	}
	if err := refusedHostedFlag(args["flags"]); err != nil {
		return nil, err
	}
	if err := refusedConsentFlag(args["paths"], args["tag"], args["include_tags"], args["exclude_tags"], args["test_output_dir"], args["flags"], args["device"], args["composite_devices"], args["web_dir"], args["chrome_path"], args["window_size"]); err != nil {
		return nil, err
	}
	cmdArgs := []string{"test"}
	if args["paths"] != "" {
		cmdArgs = append(cmdArgs, strings.Fields(args["paths"])...)
	}
	if args["tag"] != "" {
		cmdArgs = append(cmdArgs, "--tag", args["tag"])
	}
	if args["include_tags"] != "" {
		cmdArgs = append(cmdArgs, "--include-tags", args["include_tags"])
	}
	if args["exclude_tags"] != "" {
		cmdArgs = append(cmdArgs, "--exclude-tags", args["exclude_tags"])
	}
	if args["test_output_dir"] != "" {
		cmdArgs = append(cmdArgs, "--test-output-dir", args["test_output_dir"])
	}
	if args["web_dir"] != "" {
		cmdArgs = append(cmdArgs, "--web-dir", args["web_dir"])
	}
	if args["chrome_path"] != "" {
		cmdArgs = append(cmdArgs, "--chrome", args["chrome_path"])
	}
	if args["window_size"] != "" {
		cmdArgs = append(cmdArgs, "--window-size", args["window_size"])
	}
	if args["flags"] != "" {
		cmdArgs = append(cmdArgs, strings.Fields(args["flags"])...)
	}
	if args["device"] != "" {
		cmdArgs = append(cmdArgs, "--device", args["device"])
	}
	// Each space-separated ALIAS=SPEC in composite_devices becomes its own
	// --composite-device flag so the runner can coordinate multi-device tests.
	for _, spec := range strings.Fields(args["composite_devices"]) {
		cmdArgs = append(cmdArgs, "--composite-device", spec)
	}
	if format == formatJSON {
		return withJSONFormat(cmdArgs)
	}
	return cmdArgs, nil
}

func (s *Server) runTests(id any, args map[string]string) *mcpResponse {
	cmdArgs, err := buildTestArgs(args)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	if f, _ := resultFormat(args["format"]); f == formatJSON {
		return s.runTestsStructured(id, cmdArgs)
	}
	cmd := s.command(cmdArgs...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return textResp(id, string(out), err)
}

// runProbeArgs runs the probe binary with exactly these arguments and returns its output.
// setDeviceSettingArgs builds the `probe device set` command line. "--" ends flag parsing, so a value that starts with
// "-" is data and never a flag.
func setDeviceSettingArgs(args map[string]string) []string {
	cmdArgs := []string{"device", "set", "--device", args["device"]}
	if args["app"] != "" {
		cmdArgs = append(cmdArgs, "--app", args["app"])
	}
	return append(cmdArgs, "--", args["setting"], args["value"])
}

func (s *Server) runProbeArgs(id any, args ...string) *mcpResponse {
	cmd := s.command(args...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return textResp(id, string(out), err)
}

func (s *Server) getReport(id any, path string) *mcpResponse {
	if path == "" {
		// Use modification time, not alphabetical order, to find the latest report.
		matches, _ := filepath.Glob(filepath.Join("reports", "*.json"))
		if len(matches) == 0 {
			return textResp(id, "No JSON reports found in reports/. Run tests first with --format json.", fmt.Errorf("no reports"))
		}
		var newest string
		var newestMod time.Time
		for _, m := range matches {
			info, err := os.Stat(m)
			if err != nil {
				continue
			}
			if newest == "" || info.ModTime().After(newestMod) {
				newest = m
				newestMod = info.ModTime()
			}
		}
		path = newest
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return textResp(id, "Cannot read report: "+err.Error(), err)
	}
	text, err := fileTextForAI(path, data) // FP-322: the pictures of a report (an HTML report embeds them) are not redacted
	if err != nil {
		return textResp(id, "Cannot return report: "+err.Error(), err)
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
	}}
}

func (s *Server) generateTest(id any, prompt, output, model string) *mcpResponse {
	if prompt == "" {
		return errResp(id, -32602, "prompt is required")
	}
	cmdArgs := []string{"generate", "prompt", "--prompt", prompt}
	if output != "" {
		cmdArgs = append(cmdArgs, "--output", output)
	}
	if model != "" {
		cmdArgs = append(cmdArgs, "--model", model)
	}
	cmd := s.command(cmdArgs...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return textResp(id, string(out), err)
}

func (s *Server) takeScreenshot(id any, rawName, deviceID, source, portFlags string) *mcpResponse {
	name := mcpShotName(rawName)
	flags, err := screenshotSourceFlag(source)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	// FP-322: the picture goes to the AI session that called this tool. The capture run reads probe.yaml of the working directory (no --config is passed),
	// so with ai.redact rules there, or a probe.yaml that cannot be read, the run is asked to redact (--redact-screenshots) or to fail and save none; with no
	// rules the run is started as before, so any probe binary takes the picture. Rules in another config file of the folder would not be applied by the run, so
	// no picture is taken then. The tool returns a picture only from a run that succeeded and, when it asked for redaction, only the file that run says it
	// saved: a failed run leaves a failure frame, and another run in the same folder may leave a picture of the same name, and neither is redacted.
	redact, refuse := screenshotPlan()
	if refuse != "" {
		return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": refuse}},
			"isError": true,
		}}
	}
	if redact {
		if strings.EqualFold(strings.TrimSpace(source), "device") {
			msg := "Screenshot not returned: source \"device\" takes the device's whole screen, which has native layers (the keyboard, system dialogs) that the ai.redact rules cannot select, so it cannot be redacted; use source \"auto\" or \"app\". " + redactRefusal
			return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": msg}},
				"isError": true,
			}}
		}
		flags += " --redact-screenshots"
	}
	flags = strings.Join(strings.Fields(portFlags+" "+flags), " ")
	run := s.inlineRunner
	if run == nil {
		run = s.runInlineScript
	}
	started := time.Now()
	cmdOut, runErr := run(mcpShotScript(name), flags, deviceID)

	notFound := func(why string) *mcpResponse {
		return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": why + cmdOut}},
			"isError": true,
		}}
	}
	if strings.Contains(cmdOut, redactRefusal) {
		return notFound("Screenshot not returned: the capture run could not redact the picture with the ai.redact rules of probe.yaml (the reason is below), so no picture is returned.\n")
	}
	if runErr != nil {
		return notFound("Screenshot not found: the capture run failed (" + runErr.Error() + ").\n")
	}
	f, latestPath, err := findMCPScreenshot(filepath.Join("reports", "screenshots"), name, started)
	if err == nil {
		// A redacting run says which file it saved, and only that file is returned; a run that printed no such line (an older probe, or a probe that did not
		// redact) is not believed. Without redaction there is nothing to be wrong about, and the newest file is taken as it always was.
		if want := screenshotFrameFile(cmdOut); redact && want == "" {
			f.Close()
			err = fmt.Errorf("the run did not say which file it saved")
		} else if want != "" && want != filepath.Base(latestPath) {
			f.Close()
			err = fmt.Errorf("the run saved %s, not %s", want, filepath.Base(latestPath))
		}
	}
	if err != nil {
		return notFound("Screenshot not found.\n")
	}
	defer f.Close()
	imgData, note, err := boundedScreenshot(f)
	if err != nil {
		return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": "Screenshot captured but not sent: " + err.Error()}},
			"isError": true,
		}}
	}
	b64 := base64.StdEncoding.EncodeToString(imgData)
	caption := fmt.Sprintf("Screenshot captured: %s", filepath.Base(latestPath))
	if note != "" {
		caption += " (" + note + ")"
	}
	// FP-278: what the picture shows is part of the answer: a surface-only picture says what it leaves out (a keyboard that is up).
	caption += screenshotSourceCaption(cmdOut)
	return &mcpResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": caption},
				{"type": "image", "data": b64, "mimeType": "image/png"},
			},
		},
	}
}

// doctorProject runs probe doctor and returns its JSON report. A required check that fails still prints the report, and
// the report is the result, so it is not an MCP error. Only a run that printed no report is an error.
func (s *Server) doctorProject(id any, cfgPath string) *mcpResponse {
	return s.runJSONReport(id, cfgPath, "doctor")
}

// updateStatus reports whether a newer stable release exists than this server's version. It is read-only and follows the probe CLI's
// opt-out. When GitHub cannot be reached the latest version is reported as unknown: that is a result, not an MCP error, and nothing
// is written to stdout beyond the JSON.
func (s *Server) updateStatus(id any) *mcpResponse {
	st := updatecheck.Start(Version, os.Getenv, time.Now()).Status(updatecheck.Budget)
	out := map[string]any{
		"current":          st.Current,
		"latest":           st.Latest,
		"update_available": st.UpdateAvailable,
		"source":           st.Source,
		"release_url":      st.URL,
	}
	if !st.CheckedAt.IsZero() {
		out["checked_at"] = st.CheckedAt.UTC().Format(time.RFC3339)
	}
	body, err := json.Marshal(out)
	return textResp(id, string(body), err)
}

// validateProject runs probe validate and returns its JSON report. A failed check still prints the report, and the report
// is the result, so it is not an MCP error. Only a run that printed no report is an error.
func (s *Server) validateProject(id any, cfgPath string) *mcpResponse {
	return s.runJSONReport(id, cfgPath, "validate")
}

// runJSONReport runs a probe subcommand that prints a JSON report for --format json. A report printed with a failing exit
// status is the result; only a run that printed no report is an error.
func (s *Server) runJSONReport(id any, cfgPath, subcommand string) *mcpResponse {
	args := []string{subcommand, "--format", "json"}
	if cfgPath != "" {
		args = append(args, "--config", cfgPath)
	}
	cmd := s.command(args...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if _, exited := err.(*exec.ExitError); exited && strings.HasPrefix(strings.TrimSpace(string(out)), "{") {
		return textResp(id, string(out), nil)
	}
	return textResp(id, string(out), err)
}

func (s *Server) initProject(id any) *mcpResponse {
	cmd := s.command("init")
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return textResp(id, string(out), err)
}

func (s *Server) generateReport(id any, input, output, flags, format string) *mcpResponse {
	switch format {
	case "", "html", "html-detailed":
	default:
		err := fmt.Errorf("format must be \"html\" (default) or \"html-detailed\", got %q", format)
		return textResp(id, err.Error(), err)
	}
	if input == "" {
		// Same mod-time logic as getReport.
		matches, _ := filepath.Glob(filepath.Join("reports", "*.json"))
		if len(matches) == 0 {
			return textResp(id, "No JSON reports found in reports/. Run tests with --format json first.", fmt.Errorf("no reports"))
		}
		var newest string
		var newestMod time.Time
		for _, m := range matches {
			info, err := os.Stat(m)
			if err != nil {
				continue
			}
			if newest == "" || info.ModTime().After(newestMod) {
				newest = m
				newestMod = info.ModTime()
			}
		}
		input = newest
	}
	if output == "" {
		output = filepath.Join("reports", "report.html")
	}
	cmdArgs := []string{"report", "--input", input, "-o", output}
	if format != "" {
		cmdArgs = append(cmdArgs, "--format", format)
	}
	if flags != "" {
		cmdArgs = append(cmdArgs, strings.Fields(flags)...)
	}
	cmd := s.command(cmdArgs...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return textResp(id, string(out), err)
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("Report generated: %s\n%s", output, string(out))}},
	}}
}

// systemDialog wraps `probe system-dialog` (FP-16). Typing is deliberately not
// exposed: secrets must not pass through an agent.
func (s *Server) systemDialog(id any, args map[string]string) *mcpResponse {
	action := args["action"]
	var cmdArgs []string
	switch action {
	case "list", "see", "dismiss", "sign-in-sandbox":
		cmdArgs = []string{"system-dialog", action}
	case "tap":
		if args["button"] == "" {
			return errResp(id, -32602, "tap needs a button, e.g. \"Allow\"")
		}
		cmdArgs = []string{"system-dialog", "tap", args["button"]}
	case "wait":
		cmdArgs = []string{"system-dialog", "wait"}
		if args["gone"] == "true" {
			cmdArgs = append(cmdArgs, "--gone")
		}
	default:
		return errResp(id, -32602, "unknown action "+strconv.Quote(action)+": use list, see, tap, dismiss, wait or sign-in-sandbox")
	}
	if args["title"] != "" {
		cmdArgs = append(cmdArgs, "--title", args["title"])
	}
	if args["app"] != "" {
		cmdArgs = append(cmdArgs, "--app", args["app"])
	}
	if args["device"] != "" {
		cmdArgs = append(cmdArgs, "--device", args["device"])
	}
	cmd := s.command(cmdArgs...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return textResp(id, string(out), err)
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(out)}},
	}}
}

// triageFailure wraps `probe triage` (FP-14). Advisory only: any failure is
// returned as text for the agent to read; it affects nothing else.
func (s *Server) triageFailure(id any, input, output string) *mcpResponse {
	if input == "" {
		matches, _ := filepath.Glob(filepath.Join("reports", "*.json"))
		var newestMod time.Time
		for _, m := range matches {
			if info, err := os.Stat(m); err == nil && (input == "" || info.ModTime().After(newestMod)) {
				input, newestMod = m, info.ModTime()
			}
		}
		if input == "" {
			return textResp(id, "No JSON reports found in reports/. Run tests with --format json first.", fmt.Errorf("no reports"))
		}
	}
	cmdArgs := []string{"triage", "--input", input}
	if output != "" {
		cmdArgs = append(cmdArgs, "--output", output)
	}
	cmd := s.command(cmdArgs...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return textResp(id, string(out), err)
	}
	return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(out)}},
	}}
}

func (s *Server) record(id any, output, deviceID, timeout string, keepPauses bool) *mcpResponse {
	d := 30 * time.Second
	if timeout != "" {
		parsed, err := time.ParseDuration(timeout)
		if err != nil {
			return errResp(id, -32602, "invalid timeout: "+err.Error())
		}
		d = parsed
	}
	if output == "" {
		output = filepath.Join("tests", "recorded.probe")
	}
	cmdArgs := []string{"record", "--output", output}
	if deviceID != "" {
		cmdArgs = append(cmdArgs, "--device", deviceID)
	}
	if keepPauses {
		cmdArgs = append(cmdArgs, "--keep-pauses")
	}
	ctx, cancel := context.WithTimeout(s.context(), d)
	defer cancel()
	s.usedProbePath = probeBin()
	cmd := exec.CommandContext(ctx, s.usedProbePath, cmdArgs...)
	cmd.Env = os.Environ()
	out, _ := cmd.CombinedOutput()

	// Whether the CLI exited cleanly or was killed by the timeout, return the
	// generated file if it was written.
	if data, err := os.ReadFile(output); err == nil && len(data) > 0 {
		text, err := fileTextForAI(output, data) // FP-322: the output path is the client's, and may name any file
		if err != nil {
			return textResp(id, "Cannot return the recording: "+err.Error(), err)
		}
		return &mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": fmt.Sprintf(
				"Recording complete (%s) → %s\n\n%s", d, output, text,
			)}},
		}}
	}
	return textResp(id, string(out), fmt.Errorf("recording produced no output file"))
}

// ---- Device lifecycle ----

// deviceManager is the function used to construct the device manager. Tests
// override it to inject fakes.
var deviceManager func() devManager = func() devManager { return device.NewManager() }

// devManager is the subset of device.Manager that the MCP server uses.
// Defined as an interface so tests can substitute fakes without spinning
// up real adb/simctl.
type devManager interface {
	List(ctx context.Context) ([]device.Device, error)
	Start(ctx context.Context, avdName string, bootTimeout, pollInterval time.Duration) (*device.Device, error)
	StartIOS(ctx context.Context, udid string) (*device.Device, error)
	StartIOSNamed(ctx context.Context, udid, name string) (*device.Device, error)
	StartAndroidWith(ctx context.Context, avd string, o device.StartOptions, bootTimeout time.Duration) (*device.Device, error)
	StartIOSWith(ctx context.Context, udid string, o device.StartOptions) (*device.Device, error)
	SimCtl() *ios.SimCtl
	ADB() *device.ADB
}

func (s *Server) listDevices(id any) *mcpResponse {
	ctx := s.context()
	dm := deviceManager()
	devices, err := dm.List(ctx)
	if err != nil {
		return textResp(id, "list devices: "+err.Error(), err)
	}
	type entry struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Platform  string `json:"platform"`
		State     string `json:"state"`
		OSVersion string `json:"osVersion,omitempty"`
	}
	out := make([]entry, 0, len(devices))
	for _, d := range devices {
		out = append(out, entry{
			ID:        d.ID,
			Name:      d.Name,
			Platform:  string(d.Platform),
			State:     d.State,
			OSVersion: d.OSVersion,
		})
	}
	return jsonResp(id, out)
}

func (s *Server) listSimulators(id any) *mcpResponse {
	ctx := s.context()
	sims, err := deviceManager().SimCtl().List(ctx)
	if err != nil {
		return textResp(id, "list simulators: "+err.Error(), err)
	}
	type entry struct {
		UDID    string `json:"udid"`
		Name    string `json:"name"`
		Runtime string `json:"runtime"`
		State   string `json:"state"`
	}
	out := make([]entry, 0, len(sims))
	for _, sim := range sims {
		out = append(out, entry{
			UDID:    sim.UDID,
			Name:    sim.Name,
			Runtime: sim.HumanRuntime(),
			State:   sim.State,
		})
	}
	return jsonResp(id, out)
}

func (s *Server) listAVDs(id any) *mcpResponse {
	ctx := s.context()
	avds, err := deviceManager().ADB().ListAVDs(ctx)
	if err != nil {
		return textResp(id, "list avds: "+err.Error(), err)
	}
	if avds == nil {
		avds = []string{}
	}
	return jsonResp(id, avds)
}

func (s *Server) startDevice(id any, raw json.RawMessage) *mcpResponse {
	var args struct {
		Platform string `json:"platform"`
		AVD      string `json:"avd"`
		UDID     string `json:"udid"`
		Name     string `json:"name"`
		Timeout  string `json:"timeout"`

		DeviceModel  string `json:"device_model"`
		DeviceOS     string `json:"device_os"`
		DeviceLocale string `json:"device_locale"`
		ForceCreate  string `json:"force_create"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return errResp(id, -32602, "invalid arguments: "+err.Error())
		}
	}
	platform := strings.ToLower(args.Platform)
	if platform != "android" && platform != "ios" {
		return errResp(id, -32602, "platform must be \"android\" or \"ios\"")
	}

	timeout := 120 * time.Second
	if args.Timeout != "" {
		d, err := time.ParseDuration(args.Timeout)
		if err != nil {
			return errResp(id, -32602, "invalid timeout: "+err.Error())
		}
		timeout = d
	}

	ctx, cancel := context.WithTimeout(s.context(), timeout)
	defer cancel()

	dm := deviceManager()
	var booted *device.Device
	var err error
	opts := device.StartOptions{Model: args.DeviceModel, OS: args.DeviceOS, Locale: args.DeviceLocale, ForceCreate: args.ForceCreate == "true", Name: args.Name}
	if opts.Requested() {
		if platform == "android" {
			booted, err = dm.StartAndroidWith(ctx, args.AVD, opts, timeout)
		} else {
			booted, err = dm.StartIOSWith(ctx, args.UDID, opts)
		}
		if err != nil {
			return textResp(id, "start device: "+err.Error(), err)
		}
		return jsonResp(id, map[string]any{
			"id":       booted.ID,
			"name":     booted.Name,
			"platform": string(booted.Platform),
			"state":    booted.State,
		})
	}
	switch platform {
	case "android":
		if args.AVD == "" {
			return errResp(id, -32602, "avd is required for android (use list_avds)")
		}
		booted, err = dm.Start(ctx, args.AVD, timeout, 0)
	case "ios":
		booted, err = dm.StartIOSNamed(ctx, args.UDID, args.Name)
	}
	if err != nil {
		return textResp(id, "start device: "+err.Error(), err)
	}
	return jsonResp(id, map[string]any{
		"id":       booted.ID,
		"name":     booted.Name,
		"platform": string(booted.Platform),
		"state":    booted.State,
	})
}

func (s *Server) shutdownDevice(id any, udid, serial string) *mcpResponse {
	if udid == "" && serial == "" {
		return errResp(id, -32602, "udid (iOS) or serial (Android) is required")
	}
	ctx := s.context()
	if udid != "" {
		if err := deviceManager().SimCtl().Shutdown(ctx, udid); err != nil {
			return textResp(id, "shutdown simulator: "+err.Error(), err)
		}
		return jsonResp(id, map[string]any{"ok": true, "udid": udid})
	}
	// Android emulator: adb -s <serial> emu kill
	if _, err := deviceManager().ADB().Run(ctx, serial, "emu", "kill"); err != nil {
		return textResp(id, "shutdown emulator: "+err.Error(), err)
	}
	return jsonResp(id, map[string]any{"ok": true, "serial": serial})
}

// ---- Helpers ----

func (s *Server) runProbe(subcommand, paths, tag, extra, deviceID string) (string, error) {
	cmdArgs := []string{subcommand}
	if paths != "" {
		cmdArgs = append(cmdArgs, strings.Fields(paths)...)
	}
	if tag != "" {
		cmdArgs = append(cmdArgs, "--tag", tag)
	}
	if extra != "" {
		cmdArgs = append(cmdArgs, strings.Fields(extra)...)
	}
	if deviceID != "" {
		cmdArgs = append(cmdArgs, "--device", deviceID)
	}
	cmd := s.command(cmdArgs...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// inlineScriptArgs is the `probe test` command line that runs a script file written for one inline step (run_script, get_widget_tree,
// take_screenshot). A test replaces the runner of the screenshot tool and records this line, so the line has one builder.
func inlineScriptArgs(file, flags, deviceID string) []string {
	cmdArgs := []string{"test", file}
	if flags != "" {
		cmdArgs = append(cmdArgs, strings.Fields(flags)...)
	}
	if deviceID != "" {
		cmdArgs = append(cmdArgs, "--device", deviceID)
	}
	return cmdArgs
}

func (s *Server) runInlineScript(script, flags, deviceID string) (string, error) {
	tmp, err := os.CreateTemp("", "probe-mcp-*.probe")
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(script); err != nil {
		return "", fmt.Errorf("write temp file: %w", err)
	}
	tmp.Close()

	cmdArgs := inlineScriptArgs(tmp.Name(), flags, deviceID)
	cmd := s.command(cmdArgs...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func extractBlock(s, open, close string) string {
	start := strings.Index(s, open)
	if start == -1 {
		return ""
	}
	start += len(open)
	end := strings.Index(s[start:], close)
	if end == -1 {
		return strings.TrimSpace(s[start:])
	}
	return strings.TrimSpace(s[start : start+end])
}

// probeBin finds the probe CLI the tools run. The .mcpb bundle ships it next
// to probe-mcp, so that copy wins (Claude Desktop does not inherit the shell
// PATH); otherwise PATH is used. When neither exists it returns the bare name,
// and runProbeError explains where probe was looked for.
func probeBin() string {
	if p := probeBinNextTo(os.Executable); p != "" {
		return p
	}
	if p, err := exec.LookPath("probe"); err == nil {
		return p
	}
	return "probe"
}

// probeBinNextTo returns the probe binary in the directory of the running
// probe-mcp, or "" when there is none.
func probeBinNextTo(executable func() (string, error)) string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	name := "probe"
	if runtime.GOOS == "windows" {
		name = "probe.exe"
	}
	p := filepath.Join(filepath.Dir(exe), name)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// probeNotFoundHint is appended to an error when the probe CLI cannot be started.
const probeNotFoundHint = "the probe CLI was not found next to probe-mcp or on PATH; install it (brew install AlphaWaveSystems/tap/probe, or the release archive) or use the .mcpb bundle, which ships it"

func textResp(id any, text string, err error) *mcpResponse {
	isError := err != nil
	if errors.Is(err, exec.ErrNotFound) {
		text = strings.TrimRight(text+"\n"+err.Error(), "\n") + "\n" + probeNotFoundHint
	}
	return &mcpResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isError,
		},
	}
}

func errResp(id any, code int, msg string) *mcpResponse {
	return &mcpResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   map[string]any{"code": code, "message": msg},
	}
}

// jsonResp returns the value JSON-encoded inside a text content block. MCP
// clients parse the text themselves; this is the convention for structured
// data over a protocol that only ships text/image content blocks.
func jsonResp(id any, value any) *mcpResponse {
	data, err := json.Marshal(value)
	if err != nil {
		return toolErrResp(id, "encode result: "+err.Error())
	}
	return &mcpResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(data)}},
		},
	}
}

// portPropDescription documents the port argument of the tools that talk to the agent (FP-281).
const portPropDescription = "Agent port as a number in text (--agent-port of the CLI). Leave it out: an iOS simulator is dialed on the port its own agent reports (the agent of a second simulator moves up from 48686), and an Android device is forwarded on the first free host port from 48686, so two devices run at once without a port. Pass it only to pin one (the app built with --dart-define=PROBE_PORT=<n>); a pinned port that is busy is an error that names the holder, and on an iOS simulator, on a single-device run, a port the app was not built with is an error that names both ports (the port is fixed when the app is built; with --devices and after a restart the CLI follows the port the app wrote). Not combinable with --agent-port or --port in flags"

// portTools are the tools whose port argument is turned into --agent-port.
var portTools = map[string]bool{"get_widget_tree": true, "take_screenshot": true, "run_script": true, "run_tests": true, "start_tests": true}

// parsePortArg checks the port argument: a whole number from 1 to 65535 (an empty one is none). The error text is what the client sees.
func parsePortArg(port string) (int, error) {
	port = strings.TrimSpace(port)
	if port == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return 0, fmt.Errorf("port must be a whole number from 1 to 65535, got %q", boundedArg(port))
	}
	return n, nil
}

// boundedArg shortens a client-supplied value before it goes into an error text.
func boundedArg(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}

// portOnlyFlags is the --agent-port flag for a port argument, or "" for none or an invalid one (the dispatcher has refused an invalid one already).
func portOnlyFlags(port string) string {
	n, err := parsePortArg(port)
	if err != nil || n == 0 {
		return ""
	}
	return "--agent-port " + strconv.Itoa(n)
}

// mergePortArg adds --agent-port for the port argument to the flags string. A flags string that already names the port (--agent-port or --port, with or without
// =) is refused with the port argument: two answers to one question.
func mergePortArg(flags, port string) (string, error) {
	n, err := parsePortArg(port)
	if err != nil || n == 0 {
		return flags, err
	}
	for _, f := range strings.Fields(flags) {
		name, _, _ := strings.Cut(f, "=")
		if name == "--agent-port" || name == "--port" {
			return "", fmt.Errorf("the port argument and %s in flags both set the agent port: use one", name)
		}
	}
	return strings.TrimSpace(flags + " --agent-port " + strconv.Itoa(n)), nil
}
