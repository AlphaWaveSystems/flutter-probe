package mcp

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

func TestStartDevicePassesCreateOptions(t *testing.T) {
	prev := deviceManager
	defer func() { deviceManager = prev }()
	fm := &fakeManager{}
	deviceManager = func() devManager { return fm }

	cases := []struct {
		name     string
		args     map[string]any
		wantOpts device.StartOptions
		wantAVD  string
	}{
		{"android model os locale", map[string]any{"platform": "android", "device_model": "pixel_6", "device_os": "android-35", "device_locale": "de_DE"},
			device.StartOptions{Model: "pixel_6", OS: "android-35", Locale: "de_DE"}, ""},
		{"android force create with a name", map[string]any{"platform": "android", "avd": "probe-x", "force_create": "true"},
			device.StartOptions{ForceCreate: true}, "probe-x"},
		{"ios model os name", map[string]any{"platform": "ios", "device_model": "iPhone-11", "device_os": "iOS-18-2", "name": "my-sim"},
			device.StartOptions{Model: "iPhone-11", OS: "iOS-18-2", Name: "my-sim"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fm.lastOpts, fm.lastAVD = nil, ""
			resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": "start_device", "arguments": tc.args}})
			result, _ := resp["result"].(map[string]any)
			if result["isError"] == true {
				t.Fatalf("error: %v", result)
			}
			if fm.lastOpts == nil {
				t.Fatal("the create path was not taken")
			}
			got := *fm.lastOpts
			// Name is passed on for Android too (the AVD name); compare what the call set.
			if got.Model != tc.wantOpts.Model || got.OS != tc.wantOpts.OS || got.Locale != tc.wantOpts.Locale ||
				got.ForceCreate != tc.wantOpts.ForceCreate || (tc.args["platform"] == "ios" && got.Name != tc.wantOpts.Name) {
				t.Errorf("opts = %+v, want %+v", got, tc.wantOpts)
			}
			if fm.lastAVD != tc.wantAVD {
				t.Errorf("avd = %q, want %q", fm.lastAVD, tc.wantAVD)
			}
		})
	}
}

func TestStartDeviceWithoutOptionsKeepsOldPath(t *testing.T) {
	prev := deviceManager
	defer func() { deviceManager = prev }()
	fm := &fakeManager{}
	deviceManager = func() devManager { return fm }
	roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "start_device", "arguments": map[string]any{"platform": "android", "avd": "Fixture_AVD"}}})
	if fm.lastOpts != nil {
		t.Error("a plain start_device must not take the create path")
	}
}

func TestStartDeviceSchemaDocumentsCreateOptions(t *testing.T) {
	for _, e := range toolsListForTest(t) {
		if e["name"] != "start_device" {
			continue
		}
		props := e["inputSchema"].(map[string]any)["properties"].(map[string]any)
		for _, k := range []string{"device_model", "device_os", "device_locale", "force_create"} {
			if _, ok := props[k]; !ok {
				t.Errorf("start_device has no %s argument", k)
			}
		}
		if !strings.Contains(e["description"].(string), "maestro start-device") {
			t.Error("start_device description does not mention the create options")
		}
		return
	}
	t.Fatal("no start_device tool")
}

func toolsListForTest(t *testing.T) []map[string]any {
	t.Helper()
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	result, _ := resp["result"].(map[string]any)
	var out []map[string]any
	for _, tool := range result["tools"].([]any) {
		out = append(out, tool.(map[string]any))
	}
	return out
}
