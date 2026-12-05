package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const testUDID = "0A1B2C3D-4E5F-6071-8293-A4B5C6D7E8F9"

// fakeHost records the host commands it is asked to run and answers from a function.
type fakeHost struct {
	calls []string
	reply func(name string, args []string) ([]byte, error)
}

func (f *fakeHost) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if f.reply == nil {
		return nil, nil
	}
	return f.reply(name, args)
}

// resultOf unpacks the text and the error flag of a tool response.
func resultOf(t *testing.T, r *mcpResponse) (string, bool) {
	t.Helper()
	res, ok := r.Result.(map[string]any)
	if !ok {
		t.Fatalf("no result: %+v", r)
	}
	content := res["content"].([]map[string]any)
	isErr, _ := res["isError"].(bool)
	return content[0]["text"].(string), isErr
}

func rawArgs(t *testing.T, m map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDeviceLogsBuildsTheCommand(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"android default", map[string]any{"device": "emulator-5554"}, "adb -s emulator-5554 logcat -d -t 200 -v threadtime"},
		{"android lines and level", map[string]any{"device": "emulator-5554", "lines": 50, "level": "w"}, "adb -s emulator-5554 logcat -d -t 50 -v threadtime *:W"},
		{"android lines as text", map[string]any{"device": "R58M123ABC", "lines": "30"}, "adb -s R58M123ABC logcat -d -t 30 -v threadtime"},
		{"android filter widens the window", map[string]any{"device": "emulator-5554", "lines": 10, "filter": "flutter"}, "adb -s emulator-5554 logcat -d -t 5000 -v threadtime"},
		{"ios default", map[string]any{"device": testUDID}, "xcrun simctl spawn " + testUDID + " log show --last 5m --style compact"},
		{"ios since", map[string]any{"device": testUDID, "since": "30s"}, "xcrun simctl spawn " + testUDID + " log show --last 30s --style compact"},
		{"explicit platform ios", map[string]any{"device": "Pixel_8", "platform": "ios"}, "xcrun simctl spawn Pixel_8 log show --last 5m --style compact"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host := &fakeHost{}
			s := &Server{hostRunner: host}
			text, isErr := resultOf(t, s.deviceLogs(1, rawArgs(t, tt.args)))
			if isErr {
				t.Fatalf("error: %s", text)
			}
			if len(host.calls) != 1 || host.calls[0] != tt.want {
				t.Fatalf("commands = %q, want %q", host.calls, tt.want)
			}
		})
	}
}

func TestDeviceLogsRefusesBadInputBeforeRunningAnything(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"no device", map[string]any{}, "specific device"},
		{"booted", map[string]any{"device": "booted"}, "specific device"},
		{"option-like device", map[string]any{"device": "-e"}, "specific device"},
		{"shell syntax in device", map[string]any{"device": "emu;rm -rf /"}, "specific device"},
		{"lines zero", map[string]any{"device": "emulator-5554", "lines": 0}, "1 to 1000"},
		{"lines too many", map[string]any{"device": "emulator-5554", "lines": 100000}, "1 to 1000"},
		{"lines not a number", map[string]any{"device": "emulator-5554", "lines": "many"}, "1 to 1000"},
		{"bad level", map[string]any{"device": "emulator-5554", "level": "X"}, "level must be"},
		{"level on ios", map[string]any{"device": testUDID, "level": "W"}, "Android only"},
		{"since on android", map[string]any{"device": "emulator-5554", "since": "5m"}, "iOS simulators only"},
		{"bad since", map[string]any{"device": testUDID, "since": "5m; reboot"}, "since must be"},
		{"bad platform", map[string]any{"device": "emulator-5554", "platform": "windows"}, "android or ios"},
		{"physical iphone", map[string]any{"device": "00008110-001234567890401E"}, "physical iOS"},
		{"long filter", map[string]any{"device": "emulator-5554", "filter": strings.Repeat("a", 81)}, "filter is longer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host := &fakeHost{}
			s := &Server{hostRunner: host}
			text, isErr := resultOf(t, s.deviceLogs(1, rawArgs(t, tt.args)))
			if !isErr || !strings.Contains(text, tt.want) {
				t.Fatalf("want an error containing %q, got isError=%v %q", tt.want, isErr, text)
			}
			if len(host.calls) != 0 {
				t.Fatalf("a refused request ran %q", host.calls)
			}
		})
	}
}

func TestDeviceLogsRedactsAndBounds(t *testing.T) {
	var raw strings.Builder
	raw.WriteString("12-04 10:00:01.000  100  100 I flutter: login Authorization: Bearer abcdef0123456789abcdef0123456789\n")
	raw.WriteString("12-04 10:00:02.000  100  100 I flutter: password=hunter2hunter2 user=pat\n")
	raw.WriteString("12-04 10:00:03.000  100  100 W flutter: opened /Users/someone/project/lib/main.dart\n")
	raw.WriteString("12-04 10:00:04.000  100  100 E flutter: bad\x1b[31mred\u202etext\n")
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&raw, "12-04 10:01:%02d.000  100  100 D flutter: line %d %s\n", i%60, i, strings.Repeat("x", 300))
	}
	host := &fakeHost{reply: func(string, []string) ([]byte, error) { return []byte(raw.String()), nil }}
	s := &Server{hostRunner: host}

	text, isErr := resultOf(t, s.deviceLogs(1, rawArgs(t, map[string]any{"device": "emulator-5554", "lines": 1000})))
	if isErr {
		t.Fatalf("error: %s", text)
	}
	if len(text) > maxLogBytes+300 {
		t.Errorf("the answer is %d bytes, over the budget", len(text))
	}
	if !strings.Contains(text, "older lines left out") {
		t.Errorf("the head must say lines were left out: %.200s", text)
	}

	// Small request: look at the redaction on the first lines.
	host.reply = func(string, []string) ([]byte, error) { return []byte(raw.String()[:600]), nil }
	text, _ = resultOf(t, s.deviceLogs(1, rawArgs(t, map[string]any{"device": "emulator-5554"})))
	for _, secret := range []string{"abcdef0123456789abcdef0123456789", "hunter2hunter2", "/Users/someone", "\x1b", "\u202e"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q leaked into the log text:\n%s", secret, text)
		}
	}
	if !strings.Contains(text, "user=pat") {
		t.Errorf("harmless text must stay: %s", text)
	}
}

func TestDeviceLogsLinesFilterAndTail(t *testing.T) {
	var raw strings.Builder
	for i := 1; i <= 20; i++ {
		tag := "net"
		if i%2 == 0 {
			tag = "ui"
		}
		fmt.Fprintf(&raw, "line %d %s\n", i, tag)
	}
	host := &fakeHost{reply: func(string, []string) ([]byte, error) { return []byte(raw.String()), nil }}
	s := &Server{hostRunner: host}

	text, _ := resultOf(t, s.deviceLogs(1, rawArgs(t, map[string]any{"device": "emulator-5554", "lines": 3})))
	body := strings.SplitN(text, "\n", 2)
	if body[1] != "line 18 ui\nline 19 net\nline 20 ui" {
		t.Errorf("the newest 3 lines in order, got %q", body[1])
	}
	if !strings.Contains(body[0], "3 of 20 lines") {
		t.Errorf("head = %q", body[0])
	}

	text, _ = resultOf(t, s.deviceLogs(1, rawArgs(t, map[string]any{"device": "emulator-5554", "lines": 100, "filter": "NET"})))
	body = strings.SplitN(text, "\n", 2)
	if strings.Count(body[1], "\n") != 9 || strings.Contains(body[1], " ui") {
		t.Errorf("filter keeps only matching lines (case-insensitive): %q", body[1])
	}
}

func TestDeviceLogsReportsAFailedCommand(t *testing.T) {
	s := &Server{hostRunner: &fakeHost{reply: func(string, []string) ([]byte, error) {
		return []byte("adb: device 'emulator-5554' not found"), errors.New("exit status 1")
	}}}
	// The command printed something before it failed: that text comes back, not an error with nothing.
	text, _ := resultOf(t, s.deviceLogs(1, rawArgs(t, map[string]any{"device": "emulator-5554"})))
	if !strings.Contains(text, "not found") {
		t.Errorf("text = %q", text)
	}
	s = &Server{hostRunner: &fakeHost{reply: func(string, []string) ([]byte, error) { return nil, errors.New("exec: adb: not found") }}}
	text, isErr := resultOf(t, s.deviceLogs(1, rawArgs(t, map[string]any{"device": "emulator-5554"})))
	if !isErr || !strings.Contains(text, "cannot read the log") {
		t.Errorf("isError=%v text=%q", isErr, text)
	}
}

func TestTailBufferKeepsTheEnd(t *testing.T) {
	b := tailBuffer{max: 10}
	for i := 0; i < 50; i++ {
		_, _ = b.Write([]byte(fmt.Sprintf("%d", i%10)))
	}
	if got := string(b.bytes()); got != "0123456789" || len(b.buf) > 20 {
		t.Errorf("kept %q (held %d bytes)", got, len(b.buf))
	}
}

func TestSetPermissionsBuildsTheCommands(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want []string
	}{
		{"android grant", map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "camera", "action": "grant"},
			[]string{"adb -s emulator-5554 shell pm grant com.example.app android.permission.CAMERA"}},
		{"android deny two permissions", map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "location", "action": "deny"},
			[]string{
				"adb -s emulator-5554 shell pm revoke com.example.app android.permission.ACCESS_FINE_LOCATION",
				"adb -s emulator-5554 shell pm revoke com.example.app android.permission.ACCESS_COARSE_LOCATION"}},
		{"android reset revokes and clears the flags", map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "microphone", "action": "reset"},
			[]string{"adb -s emulator-5554 shell pm revoke com.example.app android.permission.RECORD_AUDIO && pm clear-permission-flags com.example.app android.permission.RECORD_AUDIO user-set user-fixed",
				"adb -s emulator-5554 shell dumpsys package com.example.app"}}, // after a reset: which of the permissions the manifest declares
		{"android unset is reset", map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "microphone", "action": "unset"},
			[]string{"adb -s emulator-5554 shell pm revoke com.example.app android.permission.RECORD_AUDIO && pm clear-permission-flags com.example.app android.permission.RECORD_AUDIO user-set user-fixed",
				"adb -s emulator-5554 shell dumpsys package com.example.app"}}, // after a reset: which of the permissions the manifest declares
		{"android raw id", map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "android.permission.READ_CONTACTS", "action": "grant"},
			[]string{"adb -s emulator-5554 shell pm grant com.example.app android.permission.READ_CONTACTS"}},
		{"android location never denies", map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "location never", "action": "grant"},
			[]string{"adb -s emulator-5554 shell pm revoke com.example.app android.permission.ACCESS_FINE_LOCATION",
				"adb -s emulator-5554 shell pm revoke com.example.app android.permission.ACCESS_COARSE_LOCATION"}},
		{"ios location always", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "location always", "action": "grant"},
			[]string{"xcrun simctl privacy " + testUDID + " grant location com.example.app", "xcrun simctl privacy " + testUDID + " grant location-always com.example.app"}},
		{"ios location inuse", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "location inuse", "action": "grant"},
			[]string{"xcrun simctl privacy " + testUDID + " grant location com.example.app"}},
		{"ios location unset resets both", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "location", "action": "unset"},
			[]string{"xcrun simctl privacy " + testUDID + " reset location com.example.app", "xcrun simctl privacy " + testUDID + " reset location-always com.example.app"}},
		{"ios medialibrary", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "medialibrary", "action": "deny"},
			[]string{"xcrun simctl privacy " + testUDID + " revoke media-library com.example.app"}},
		{"ios grant", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "photos", "action": "grant"},
			[]string{"xcrun simctl privacy " + testUDID + " grant photos com.example.app"}},
		{"ios deny", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "contacts", "action": "deny"},
			[]string{"xcrun simctl privacy " + testUDID + " revoke contacts-limited com.example.app"}},
		{"ios reset all", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "all", "action": "reset"},
			[]string{"xcrun simctl privacy " + testUDID + " reset all com.example.app"}},
		{"case is forgiven", map[string]any{"device": testUDID, "app": "com.example.app", "permission": "Camera", "action": "GRANT"},
			[]string{"xcrun simctl privacy " + testUDID + " grant camera com.example.app"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host := &fakeHost{}
			s := &Server{hostRunner: host}
			text, isErr := resultOf(t, s.setPermissions(1, rawArgs(t, tt.args)))
			if isErr {
				t.Fatalf("error: %s", text)
			}
			if strings.Join(host.calls, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("commands = %q, want %q", host.calls, tt.want)
			}
		})
	}
}

func TestSetPermissionsAllOnAndroidCoversEveryKnownPermission(t *testing.T) {
	host := &fakeHost{}
	s := &Server{hostRunner: host}
	text, isErr := resultOf(t, s.setPermissions(1, rawArgs(t, map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "all", "action": "grant"})))
	if isErr {
		t.Fatalf("error: %s", text)
	}
	if len(host.calls) < 10 {
		t.Errorf("all must grant every known Android permission, ran %d commands", len(host.calls))
	}
}

func TestSetPermissionsRefusesBadInputBeforeRunningAnything(t *testing.T) {
	good := func(over map[string]any) map[string]any {
		m := map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "camera", "action": "grant"}
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"no device", good(map[string]any{"device": ""}), "specific device"},
		{"booted", good(map[string]any{"device": "booted"}), "specific device"},
		{"no app", good(map[string]any{"app": ""}), "application id"},
		{"shell in app", good(map[string]any{"app": "com.example.app; reboot"}), "application id"},
		{"no permission", good(map[string]any{"permission": ""}), "permission is required"},
		{"unknown permission", good(map[string]any{"permission": "teleport"}), "unknown permission"},
		{"raw id on ios", good(map[string]any{"device": testUDID, "permission": "android.permission.CAMERA"}), "Android permission id"},
		{"bad raw id", good(map[string]any{"permission": "android.permission.CAMERA; reboot"}), "unknown permission"},
		{"bad action", good(map[string]any{"action": "revoke"}), "grant, deny or reset"},
		{"ios photos limited", good(map[string]any{"device": testUDID, "permission": "photos limited"}), "limited"},
		{"android photos", good(map[string]any{"permission": "photos"}), "iOS permission"},
		{"health", good(map[string]any{"permission": "health"}), "cannot be set"},
		{"level on deny", good(map[string]any{"permission": "location always", "action": "deny"}), "only applies to allow"},
		{"ios notifications", good(map[string]any{"device": testUDID, "permission": "notifications"}), "notifications"},
		{"ios storage", good(map[string]any{"device": testUDID, "permission": "storage"}), "Android permission"},
		{"physical iphone", good(map[string]any{"device": "00008110-001234567890401E"}), "physical iOS"},
		{"bad platform", good(map[string]any{"platform": "tv"}), "android or ios"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host := &fakeHost{}
			s := &Server{hostRunner: host}
			text, isErr := resultOf(t, s.setPermissions(1, rawArgs(t, tt.args)))
			if !isErr || !strings.Contains(text, tt.want) {
				t.Fatalf("want an error containing %q, got isError=%v %q", tt.want, isErr, text)
			}
			if len(host.calls) != 0 {
				t.Fatalf("a refused request ran %q", host.calls)
			}
		})
	}
}

func TestSetPermissionsReportsFailures(t *testing.T) {
	args := map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": "location", "action": "grant"}

	// One of two permissions is refused (an old Android exits 0 and prints the exception): the other is reported as done.
	n := 0
	s := &Server{hostRunner: &fakeHost{reply: func(string, []string) ([]byte, error) {
		n++
		if n == 2 {
			return []byte("Exception occurred while executing 'grant':\njava.lang.SecurityException: Package com.example.app has not requested permission"), nil
		}
		return nil, nil
	}}}
	text, isErr := resultOf(t, s.setPermissions(1, rawArgs(t, args)))
	if isErr || !strings.Contains(text, "granted: ACCESS_FINE_LOCATION") || !strings.Contains(text, "not applied: ACCESS_COARSE_LOCATION") {
		t.Errorf("isError=%v text=%q", isErr, text)
	}

	// Every command fails: an error result.
	s = &Server{hostRunner: &fakeHost{reply: func(string, []string) ([]byte, error) { return nil, errors.New("exec: adb: not found") }}}
	text, isErr = resultOf(t, s.setPermissions(1, rawArgs(t, args)))
	if !isErr || !strings.Contains(text, "not applied") {
		t.Errorf("isError=%v text=%q", isErr, text)
	}
}

func TestSetPermissionsIOSTellsToRestartTheApp(t *testing.T) {
	s := &Server{hostRunner: &fakeHost{}}
	text, isErr := resultOf(t, s.setPermissions(1, rawArgs(t, map[string]any{"device": testUDID, "app": "com.example.app", "permission": "camera", "action": "grant"})))
	if isErr || !strings.Contains(text, "start it again") {
		t.Errorf("isError=%v text=%q", isErr, text)
	}
}

// Through tools/call (the real server, so the real runner): arguments that are refused or missing never start a process, and
// the answer is an error result, not a protocol error. A protocol test that calls every tool with empty arguments relies on it.
func TestDeviceToolsAreSafeWithoutArguments(t *testing.T) {
	for _, name := range []string{"device_logs", "set_permissions"} {
		for _, args := range []map[string]any{nil, {}, {"device": "booted"}} {
			res := callTool(t, name, args)
			if res["isError"] != true {
				t.Errorf("%s %v: want an error result, got %v", name, args, res)
			}
		}
	}
}

func TestDeviceToolsAreListedWithoutAPurchaseGate(t *testing.T) {
	listed := map[string]mcpTool{}
	for _, tl := range tools {
		listed[tl.Name] = tl
	}
	for name, required := range map[string][]string{
		"device_logs":     {"device"},
		"set_permissions": {"device", "app", "permission", "action"},
		"studio_list_dir": {"dir"}, "studio_read_file": {"path"}, "studio_disconnect": nil,
	} {
		tl, ok := listed[name]
		if !ok {
			t.Errorf("%s is not in the tool list", name)
			continue
		}
		if strings.Join(tl.InputSchema.Required, ",") != strings.Join(required, ",") {
			t.Errorf("%s required = %v, want %v", name, tl.InputSchema.Required, required)
		}
		d := strings.ToLower(tl.Description)
		for _, gate := range []string{"premium", "pro plan", "license", "purchase", "paid"} {
			if strings.Contains(d, gate) {
				t.Errorf("%s: a free tool must not mention %q", name, gate)
			}
		}
	}
}

func TestStudioFileAndDisconnectToolsCallTheAutomationEndpoint(t *testing.T) {
	calls := fakeStudio(t, map[string]any{
		"list_dir":   []any{map[string]any{"name": "a.probe"}},
		"read_file":  "test \"x\"\n  tap on \"Go\"\n",
		"disconnect": map[string]any{"ok": true},
	})
	if txt := textOf(callTool(t, "studio_list_dir", map[string]any{"dir": "/w"})); !strings.Contains(txt, "a.probe") {
		t.Errorf("list_dir: %s", txt)
	}
	if txt := textOf(callTool(t, "studio_read_file", map[string]any{"path": "/w/a.probe"})); !strings.Contains(txt, "tap on") {
		t.Errorf("read_file: %s", txt)
	}
	if txt := textOf(callTool(t, "studio_disconnect", nil)); !strings.Contains(txt, `"ok":true`) {
		t.Errorf("disconnect: %s", txt)
	}
	want := []string{"list_dir", "read_file", "disconnect"}
	if len(*calls) != 3 {
		t.Fatalf("calls = %v", *calls)
	}
	for i, m := range want {
		if (*calls)[i]["method"] != m {
			t.Errorf("call %d = %v, want %s", i, (*calls)[i]["method"], m)
		}
	}
	if p := (*calls)[0]["params"].(map[string]any); p["dir"] != "/w" {
		t.Errorf("list_dir params = %v", p)
	}
	if p := (*calls)[1]["params"].(map[string]any); p["path"] != "/w/a.probe" {
		t.Errorf("read_file params = %v", p)
	}
}
