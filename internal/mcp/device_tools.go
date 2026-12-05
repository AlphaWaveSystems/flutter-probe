package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/devsettings"
	"github.com/alphawavesystems/flutter-probe/internal/hosted"
	"github.com/alphawavesystems/flutter-probe/internal/record"
	"github.com/alphawavesystems/flutter-probe/internal/shellquote"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// device_logs and set_permissions: the two device-level tools a client otherwise has to leave the MCP for. Both name one
// specific device, check every value before a command is built, and run host commands without a shell. They are part of the
// free tier: no purchase gate.

const (
	defaultLogLines = 200
	maxLogLines     = 1000
	// With a filter the device is asked for a wider window, so a filter that matches few lines still finds them.
	logFilterWindow = 5000
	maxLogLineRunes = 400
	maxLogBytes     = 48 << 10 // the text handed back, after redaction
	maxLogRawBytes  = 4 << 20  // the tail of the command's output that is kept in memory
	maxFilterRunes  = 80
	logTimeout      = 30 * time.Second
	permTimeout     = 30 * time.Second
	defaultIOSSince = "5m"
)

var (
	iosUDIDRe       = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)
	iosPhysicalIDRe = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{16}$`)
	logSinceRe      = regexp.MustCompile(`^[1-9][0-9]{0,3}[smhd]$`)
	logLevels       = map[string]bool{"V": true, "D": true, "I": true, "W": true, "E": true, "F": true}
)

var deviceTools = []mcpTool{
	{
		Name:        "device_logs",
		Description: `Read the recent system log of one named emulator, simulator or Android device: Android runs adb logcat -d, an iOS simulator runs simctl spawn log show. Bounded and redacted: at most 1000 lines (default 200) and about 48 KB, every line cut, home paths shortened and tokens, keys, passwords and similar secrets replaced by a placeholder before anything is returned. Read-only: the log is not cleared. The device must be named (serial or UDID, never "booted"); use list_devices to find it. Use it to see why a step failed or whether the app crashed; filter narrows the lines to those containing a text.`,
		InputSchema: mcpSchema{Type: "object", Required: []string{"device"}, Properties: map[string]mcpProp{
			"device":   {Type: "string", Description: "Serial (Android) or simulator UDID (iOS) of the device"},
			"lines":    {Type: "integer", Description: "How many of the newest lines to return, 1 to 1000 (default 200)"},
			"filter":   {Type: "string", Description: "Keep only lines that contain this text (case-insensitive, up to 80 characters), matched after redaction"},
			"since":    {Type: "string", Description: "iOS only: how far back to read, a number and s, m, h or d, for example 10m (default 5m)"},
			"level":    {Type: "string", Description: "Android only: the lowest priority to keep, one of V, D, I, W, E, F (for example W for warnings and errors)"},
			"platform": {Type: "string", Description: "android or ios; worked out from the device name when left out (a UDID is an iOS simulator)"},
		}},
	},
	{
		Name:        "set_permissions",
		Description: `Grant, deny or reset a runtime permission of one app on one named emulator or simulator, without a test: Android uses adb shell pm grant and revoke, an iOS simulator uses simctl privacy. permission is one of Maestro's names (bluetooth, calendar, camera, contacts, location, medialibrary, microphone, notifications, phone, sms, storage on Android; calendar, camera, contacts, location, medialibrary, microphone, motion, photos, reminders, siri on an iOS simulator), a full Android id such as android.permission.CAMERA, or all; a name the platform lacks (health, homekit, speech, usertracking, or photos on Android) is refused with the reason. iOS location takes a level: "location always", "location inuse", "location never"; "photos limited" cannot be set by simctl and is refused. action is grant, deny (revoke) or reset (also called unset: back to not asked yet, so the app is asked the next time it requests the permission and never if it does not; Android revokes and clears the user-set and user-fixed flags and, for a named permission, checks the manifest and says when the app does not declare it, iOS runs simctl privacy reset and states the condition because a simulator does not say whether the app uses the service). The device and the app id must be named (use list_devices). An iOS simulator closes the app when a permission changes, so start it again afterwards; iOS cannot grant notifications this way (answer the alert with system_dialog). Physical iOS devices are not supported. Values are checked before anything runs.`,
		InputSchema: mcpSchema{Type: "object", Required: []string{"device", "app", "permission", "action"}, Properties: map[string]mcpProp{
			"device":     {Type: "string", Description: "Serial (Android) or simulator UDID (iOS) of the device"},
			"app":        {Type: "string", Description: "Application id (Android) or bundle id (iOS), such as com.example.app"},
			"permission": {Type: "string", Description: "A Maestro name (camera, location, microphone, storage, medialibrary, contacts, phone, calendar, sms, bluetooth, notifications, photos, motion, reminders, siri), a level (location always|inuse|never, photos limited), a full Android id (android.permission.CAMERA), or all"},
			"action":     {Type: "string", Description: "grant | deny | reset (alias unset: back to not asked yet)"},
			"platform":   {Type: "string", Description: "android or ios; worked out from the device name when left out (a UDID is an iOS simulator)"},
		}},
	},
}

func init() { tools = append(tools, deviceTools...) }

// tailRunner runs a host command and keeps the last maxLogRawBytes of its output, so a long `log show` cannot fill memory. It
// stops the command when the context ends.
type tailRunner struct{}

func (tailRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out tailBuffer
	out.max = maxLogRawBytes
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.bytes(), err
}

// tailBuffer is a writer that keeps the last max bytes written to it.
type tailBuffer struct {
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2*t.max {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) bytes() []byte {
	if len(t.buf) > t.max {
		return t.buf[len(t.buf)-t.max:]
	}
	return t.buf
}

// devicePlatform works out the platform of a device from an explicit platform or, failing that, the shape of its name.
func devicePlatform(device, platform string) (devsettings.Platform, error) {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "android":
		return devsettings.Android, nil
	case "ios":
		return devsettings.IOS, nil
	case "":
		if iosUDIDRe.MatchString(device) {
			return devsettings.IOS, nil
		}
		if iosPhysicalIDRe.MatchString(device) {
			return "", fmt.Errorf("%q looks like a physical iOS device, which this tool does not support: it reaches iOS simulators and Android devices only", device)
		}
		return devsettings.Android, nil
	}
	return "", fmt.Errorf("platform must be android or ios, not %q", platform)
}

// logArgs is what device_logs reads from its arguments. lines and the strings are decoded together from the raw arguments,
// because the string map the other tools read cannot hold a number.
type logArgs struct {
	Device   string          `json:"device"`
	Lines    json.RawMessage `json:"lines"`
	Filter   string          `json:"filter"`
	Since    string          `json:"since"`
	Level    string          `json:"level"`
	Platform string          `json:"platform"`
}

func parseLogLines(raw json.RawMessage) (int, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return defaultLogLines, nil
	}
	s = strings.Trim(s, `"`) // a client may send the number as text
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > maxLogLines {
		return 0, fmt.Errorf("lines must be a whole number from 1 to %d", maxLogLines)
	}
	return n, nil
}

// logCommand validates the request and returns the host command that reads the log.
func logCommand(a logArgs, lines int) (devsettings.Platform, devsettings.Command, error) {
	if err := devsettings.CheckDevice(a.Device); err != nil {
		return "", devsettings.Command{}, err
	}
	p, err := devicePlatform(a.Device, a.Platform)
	if err != nil {
		return "", devsettings.Command{}, err
	}
	switch p {
	case devsettings.Android:
		if a.Since != "" {
			return "", devsettings.Command{}, fmt.Errorf("since applies to iOS simulators only; on Android use lines")
		}
		n := lines
		if a.Filter != "" {
			n = logFilterWindow
		}
		args := []string{"-s", a.Device, "logcat", "-d", "-t", strconv.Itoa(n), "-v", "threadtime"}
		if a.Level != "" {
			lv := strings.ToUpper(a.Level)
			if !logLevels[lv] {
				return "", devsettings.Command{}, fmt.Errorf("level must be one of V, D, I, W, E, F, not %q", a.Level)
			}
			args = append(args, "*:"+lv)
		}
		return p, devsettings.Command{Name: "adb", Args: args}, nil
	default:
		if a.Level != "" {
			return "", devsettings.Command{}, fmt.Errorf("level applies to Android only; on iOS use since and filter")
		}
		since := a.Since
		if since == "" {
			since = defaultIOSSince
		}
		if !logSinceRe.MatchString(since) {
			return "", devsettings.Command{}, fmt.Errorf("since must be a number and s, m, h or d, such as 10m, not %q", since)
		}
		return p, devsettings.Command{Name: "xcrun", Args: []string{"simctl", "spawn", a.Device, "log", "show", "--last", since, "--style", "compact"}}, nil
	}
}

func (s *Server) deviceLogs(id any, rawArgs json.RawMessage) *mcpResponse {
	var a logArgs
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return textResp(id, "device_logs takes device (text), lines (number), filter, since, level and platform (text): "+err.Error(), err)
		}
	}
	lines, err := parseLogLines(a.Lines)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	if utf8.RuneCountInString(a.Filter) > maxFilterRunes {
		err := fmt.Errorf("filter is longer than %d characters", maxFilterRunes)
		return textResp(id, err.Error(), err)
	}
	p, cmd, err := logCommand(a, lines)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	run := s.hostRunner
	if run == nil {
		run = tailRunner{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), logTimeout)
	defer cancel()
	out, runErr := run.Run(ctx, cmd.Name, cmd.Args...)
	if runErr != nil && len(bytes.TrimSpace(out)) == 0 {
		return textResp(id, "cannot read the log of "+a.Device+": "+runErr.Error(), runErr)
	}
	text, shown, total, truncated := boundLog(string(out), a.Filter, lines)
	head := fmt.Sprintf("device_logs %s (%s): %d of %d lines", a.Device, p, shown, total)
	if a.Filter != "" {
		head += fmt.Sprintf(" containing %q", a.Filter)
	}
	if truncated {
		head += " (older lines left out)"
	}
	// A command that failed after printing something (adb killed by the time limit, say) still returns what it printed.
	return textResp(id, head+"\n"+text, nil)
}

// redactLogLine removes what must not leave the machine from one line: control characters, home paths, credential shapes and
// secret assignments. It is the same masking the recorder and the crash evidence use.
func redactLogLine(scr *hosted.Scrubber, line string) string {
	line = strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == 0x2028 || r == 0x2029 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0xfeff || (r >= 0x200b && r <= 0x200f) {
			return -1
		}
		return r
	}, line)
	line = scr.ScrubText(sysdialog.ScrubKnown(record.RedactBody(line)))
	if utf8.RuneCountInString(line) > maxLogLineRunes {
		r := []rune(line)
		line = string(r[:maxLogLineRunes]) + "…"
	}
	return line
}

// boundLog redacts every line, keeps those that contain filter, and returns the newest `lines` of them within the byte budget.
// total is how many lines matched; shown is how many are returned.
func boundLog(raw, filter string, lines int) (text string, shown, total int, truncated bool) {
	scr := hosted.NewScrubber()
	needle := strings.ToLower(filter)
	var kept []string
	for _, l := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		l = redactLogLine(scr, l)
		if needle != "" && !strings.Contains(strings.ToLower(l), needle) {
			continue
		}
		kept = append(kept, l)
	}
	total = len(kept)
	if len(kept) > lines {
		kept = kept[len(kept)-lines:]
		truncated = true
	}
	size := 0
	start := len(kept)
	for start > 0 && size+len(kept[start-1])+1 <= maxLogBytes {
		start--
		size += len(kept[start]) + 1
	}
	if start > 0 {
		truncated = true
	}
	kept = kept[start:]
	return strings.Join(kept, "\n"), len(kept), total, truncated
}

type permArgs struct {
	Device     string `json:"device"`
	App        string `json:"app"`
	Permission string `json:"permission"`
	Action     string `json:"action"`
	Platform   string `json:"platform"`
}

// permCmd is one host command of set_permissions and the name it is reported under.
type permCmd struct {
	devsettings.Command
	Label string
}

// permissionActions are the actions set_permissions takes and the permission action each is; allow and unset are the names the
// ProbeScript steps use for grant and reset.
var permissionActions = map[string]device.PermAction{
	"grant": device.PermAllow, "allow": device.PermAllow,
	"deny":  device.PermDeny,
	"reset": device.PermUnset, "unset": device.PermUnset,
}

// permissionCommands validates the request and returns the host commands that apply it, one per permission string (Android) or
// one per simctl call (iOS). Android reset is `pm revoke` plus clearing the user-set and user-fixed flags (back to not asked yet).
func permissionCommands(a permArgs) (devsettings.Platform, []permCmd, error) {
	if err := devsettings.CheckDevice(a.Device); err != nil {
		return "", nil, err
	}
	if err := devsettings.CheckApp(a.App); err != nil {
		return "", nil, err
	}
	action, ok := permissionActions[strings.ToLower(strings.TrimSpace(a.Action))]
	if !ok {
		return "", nil, fmt.Errorf("action must be grant, deny or reset, not %q", a.Action)
	}
	name := strings.TrimSpace(a.Permission)
	if name == "" {
		return "", nil, fmt.Errorf("permission is required: one of %s, a full Android id such as android.permission.CAMERA, or all", strings.Join(permissionNames(), ", "))
	}
	p, err := devicePlatform(a.Device, a.Platform)
	if err != nil {
		return "", nil, err
	}
	switch p {
	case devsettings.Android:
		var perms []string
		act := action
		if strings.EqualFold(name, "all") {
			for _, list := range device.AndroidPermissions {
				perms = append(perms, list...)
			}
			perms = append(perms, "android.permission.ACCESS_BACKGROUND_LOCATION")
			sort.Strings(perms)
		} else if perms, act, err = device.ResolveAndroid(name, action); err != nil {
			return "", nil, err
		}
		app := shellquote.Arg(a.App)
		cmds := make([]permCmd, 0, len(perms))
		for _, perm := range perms {
			var shell string
			switch act {
			case device.PermAllow:
				shell = "pm grant " + app + " " + perm
			case device.PermDeny:
				shell = "pm revoke " + app + " " + perm
			default:
				shell = "pm revoke " + app + " " + perm + " && pm clear-permission-flags " + app + " " + perm + " user-set user-fixed"
			}
			cmds = append(cmds, permCmd{Command: devsettings.Command{Name: "adb", Args: []string{"-s", a.Device, "shell", shell}}, Label: strings.TrimPrefix(perm, "android.permission.")})
		}
		return p, cmds, nil
	default:
		if strings.EqualFold(name, "all") {
			verb := map[device.PermAction]string{device.PermAllow: "grant", device.PermDeny: "revoke", device.PermUnset: "reset"}[action]
			return p, []permCmd{{Command: devsettings.Command{Name: "xcrun", Args: []string{"simctl", "privacy", a.Device, verb, "all", a.App}}, Label: "all"}}, nil
		}
		ops, err := device.ResolveIOSPermission(name, action)
		if err != nil {
			return "", nil, err
		}
		cmds := make([]permCmd, 0, len(ops))
		for _, op := range ops {
			cmds = append(cmds, permCmd{Command: devsettings.Command{Name: "xcrun", Args: []string{"simctl", "privacy", a.Device, op.Verb, op.Service, a.App}}, Label: op.Service})
		}
		return p, cmds, nil
	}
}

func permissionNames() []string {
	names := make([]string, 0, len(device.AndroidPermissions)+1)
	seen := map[string]bool{}
	for n := range device.AndroidPermissions {
		names = append(names, n)
		seen[n] = true
	}
	for n := range device.IOSPrivacyServices {
		if !seen[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// adbOutputFailed reports whether the text `adb shell pm` printed says the command did not work: older Android versions exit
// with 0 and print the exception.
func adbOutputFailed(out string) bool {
	return strings.Contains(out, "Exception") || strings.Contains(out, "Error:") || strings.Contains(out, "Unknown permission")
}

func (s *Server) setPermissions(id any, rawArgs json.RawMessage) *mcpResponse {
	var a permArgs
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return textResp(id, "set_permissions takes device, app, permission, action and platform, all text: "+err.Error(), err)
		}
	}
	p, cmds, err := permissionCommands(a)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	run := s.hostRunner
	if run == nil {
		run = devsettings.DefaultRunner
	}
	ctx, cancel := context.WithTimeout(context.Background(), permTimeout)
	defer cancel()
	action := strings.ToLower(strings.TrimSpace(a.Action))
	var done, failed []string
	for _, c := range cmds {
		out, runErr := run.Run(ctx, c.Name, c.Args...)
		what := c.Label
		if p == devsettings.IOS {
			what = strings.TrimSpace(a.Permission)
		}
		switch {
		case runErr != nil:
			failed = append(failed, what+": "+firstLine(runErr.Error(), string(out)))
		case p == devsettings.Android && adbOutputFailed(string(out)):
			failed = append(failed, what+": "+firstLine("", string(out)))
		default:
			if len(done) == 0 || done[len(done)-1] != what {
				done = append(done, what) // one simctl call per service: "location always" is two, reported once
			}
		}
	}
	verb := map[device.PermAction]string{device.PermAllow: "granted", device.PermDeny: "revoked", device.PermUnset: "reset"}[permissionActions[action]]
	var b strings.Builder
	fmt.Fprintf(&b, "set_permissions %s (%s) %s: ", a.Device, p, a.App)
	if len(done) > 0 {
		fmt.Fprintf(&b, "%s: %s", verb, strings.Join(done, ", "))
	}
	if len(failed) > 0 {
		if len(done) > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "not applied: %s", strings.Join(failed, "; "))
	}
	if p == devsettings.IOS && len(done) > 0 {
		b.WriteString("\nThe simulator closed the app when the permission changed: start it again.")
	}
	if permissionActions[action] == device.PermUnset && len(done) > 0 {
		b.WriteString("\n")
		if p == devsettings.IOS {
			b.WriteString(iosResetNote(a.App))
		} else {
			// `all` covers every known permission, most of which no app declares: a list of those would say nothing, so only a named one is checked.
			var dump string
			if !strings.EqualFold(strings.TrimSpace(a.Permission), "all") {
				if out, err := run.Run(ctx, "adb", "-s", a.Device, "shell", "dumpsys", "package", a.App); err == nil {
					dump = string(out)
				}
			}
			b.WriteString(androidResetNote(a.App, done, dump))
		}
	}
	var resultErr error
	if len(done) == 0 {
		resultErr = fmt.Errorf("no permission was changed")
	}
	return textResp(id, b.String(), resultErr)
}

// firstLine returns the first non-empty line of the output, or of the error text when the output has none, cut to 200 runes.
func firstLine(errText, out string) string {
	for _, src := range []string{out, errText} {
		for _, l := range strings.Split(src, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				if r := []rune(l); len(r) > 200 {
					l = string(r[:200]) + "…"
				}
				return l
			}
		}
	}
	return "failed"
}
