package devsettings

import (
	"reflect"
	"strings"
	"testing"
)

func TestPlanHome(t *testing.T) {
	tests := []struct {
		name    string
		p       Platform
		device  string
		want    []Command
		wantErr string
	}{
		{"android", Android, "emulator-5554", []Command{{Name: "adb", Args: []string{"-s", "emulator-5554", "shell", "input", "keyevent", "KEYCODE_HOME"}}}, ""},
		{"ios", IOS, "ABCD-1234", []Command{{Name: "xcrun", Args: []string{"simctl", "launch", "ABCD-1234", "com.apple.springboard"}}}, ""},
		{"booted refused", IOS, "booted", nil, "one specific device"},
		{"empty refused", Android, "", nil, "one specific device"},
		{"injection refused", Android, "x; rm -rf /", nil, "one specific device"},
		{"unknown platform", Platform("web"), "d1", nil, "unknown platform"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := PlanHome(tt.p, tt.device)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestPlanRotate(t *testing.T) {
	rot := func(n string) []Command {
		return []Command{
			{Name: "adb", Args: []string{"-s", "emulator-5554", "shell", "settings", "put", "system", "accelerometer_rotation", "0"}},
			{Name: "adb", Args: []string{"-s", "emulator-5554", "shell", "settings", "put", "system", "user_rotation", n}},
		}
	}
	tests := []struct {
		name, orientation string
		p                 Platform
		want              []Command
		wantErr           string
	}{
		{"portrait", "portrait", Android, rot("0"), ""},
		{"default portrait", "", Android, rot("0"), ""},
		{"landscape", "Landscape", Android, rot("1"), ""},
		{"left is landscape", "left", Android, rot("1"), ""},
		{"right is reverse landscape", "right", Android, rot("3"), ""},
		{"reverse portrait", "reverse-portrait", Android, rot("2"), ""},
		{"bad value", "diagonal", Android, nil, "orientation must be one of"},
		{"ios has no command", "landscape", IOS, nil, "simctl has no rotate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dev := "emulator-5554"
			got, err := PlanRotate(tt.p, dev, tt.orientation)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}
	if _, err := PlanRotate(Android, "booted", "portrait"); err == nil {
		t.Fatal("booted must be refused")
	}
}
