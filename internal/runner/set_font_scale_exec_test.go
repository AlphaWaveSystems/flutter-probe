package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-255: `set font scale` runs the value it was written with on the device the run targets, and refuses what the
// platform cannot do before a host command runs.
func TestSetFontScaleStep(t *testing.T) {
	tests := []struct {
		name     string
		platform device.Platform
		serial   string
		physical bool
		value    string
		wantCmds []string
		wantErr  string
	}{
		{
			name:     "android factor",
			platform: device.PlatformAndroid, serial: "emulator-5554",
			value:    "1.3",
			wantCmds: []string{"adb -s emulator-5554 shell settings put system font_scale 1.3"},
		},
		{
			name:     "android whole number",
			platform: device.PlatformAndroid, serial: "emulator-5554",
			value:    "2",
			wantCmds: []string{"adb -s emulator-5554 shell settings put system font_scale 2"},
		},
		{
			name:     "android factor out of range",
			platform: device.PlatformAndroid, serial: "emulator-5554",
			value:   "4.0",
			wantErr: "between 0.5 and 3.0",
		},
		{
			name:     "android category is not a factor",
			platform: device.PlatformAndroid, serial: "emulator-5554",
			value:   "accessibility-large",
			wantErr: "a factor such as 1.3",
		},
		{
			name:     "ios simulator category",
			platform: device.PlatformIOS, serial: "UDID-1",
			value:    "accessibility-large",
			wantCmds: []string{"xcrun simctl ui UDID-1 content_size accessibility-large"},
		},
		{
			name:     "ios simulator factor is not a category",
			platform: device.PlatformIOS, serial: "UDID-1",
			value:   "1.3",
			wantErr: "content size categories",
		},
		{
			name:     "physical ios is refused",
			platform: device.PlatformIOS, serial: "UDID-2", physical: true,
			value:   "accessibility-large",
			wantErr: "not supported on physical iOS",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &commandRecorder{}
			dc := &DeviceContext{Platform: tc.platform, Serial: tc.serial, IsPhysical: tc.physical, SettingsRun: rec}
			e := NewExecutor(nil, dc, nil, time.Second, false)
			step := parser.ActionStep{Verb: parser.VerbSetFontScale, Name: tc.value}
			err := e.dispatchStep(context.Background(), context.Background(), step)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tc.wantErr)
				}
				if len(rec.cmds) != 0 {
					t.Errorf("a refused step ran %q", rec.cmds)
				}
				return
			}
			if err != nil {
				t.Fatalf("dispatchStep: %v", err)
			}
			if strings.Join(rec.cmds, "|") != strings.Join(tc.wantCmds, "|") {
				t.Errorf("commands = %q, want %q", rec.cmds, tc.wantCmds)
			}
		})
	}
}

// With no device (cloud mode) the step is skipped and nothing runs, as set appearance is.
func TestSetFontScaleStepWithoutADeviceRunsNothing(t *testing.T) {
	e := NewExecutor(nil, nil, nil, time.Second, false)
	if err := e.dispatchStep(context.Background(), context.Background(), parser.ActionStep{Verb: parser.VerbSetFontScale, Name: "1.3"}); err != nil {
		t.Fatalf("dispatchStep: %v", err)
	}
}

func TestSetFontScaleStepDescription(t *testing.T) {
	e := NewExecutor(nil, nil, nil, time.Second, false)
	if got := e.stepDescription(parser.ActionStep{Verb: parser.VerbSetFontScale, Name: "1.3"}); got != "set font scale 1.3" {
		t.Errorf("description = %q", got)
	}
}
