package config

import (
	"os"
	"path/filepath"
	"testing"
)

// FP-277: defaults.close_keyboard_before_action is read from probe.yaml; a file without it leaves the step failing when the keyboard covers its target.
func TestCloseKeyboardBeforeActionIsReadFromTheFile(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want bool
	}{
		{"on", "defaults:\n  close_keyboard_before_action: true\n", true},
		{"off", "defaults:\n  close_keyboard_before_action: false\n", false},
		{"absent", "defaults:\n  timeout: 30s\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "probe.yaml")
			if err := os.WriteFile(path, []byte(c.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Defaults.CloseKeyboard != c.want {
				t.Errorf("close_keyboard_before_action = %v; want %v", cfg.Defaults.CloseKeyboard, c.want)
			}
		})
	}
}

// FP-278: defaults.screenshot_source is read from probe.yaml.
func TestScreenshotSourceIsReadFromTheFile(t *testing.T) {
	for _, c := range []struct{ name, yaml, want string }{
		{"device", "defaults:\n  screenshot_source: device\n", "device"},
		{"app", "defaults:\n  screenshot_source: app\n", "app"},
		{"absent", "defaults:\n  timeout: 30s\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "probe.yaml")
			if err := os.WriteFile(path, []byte(c.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Defaults.ScreenshotSource != c.want {
				t.Errorf("screenshot_source = %q; want %q", cfg.Defaults.ScreenshotSource, c.want)
			}
		})
	}
}

// FP-318: defaults.record_keep_pauses is read from probe.yaml, and is off unless it is set.
func TestRecordKeepPausesIsReadFromTheFile(t *testing.T) {
	for _, c := range []struct {
		name, yaml string
		want       bool
	}{
		{"on", "defaults:\n  record_keep_pauses: true\n", true},
		{"off", "defaults:\n  record_keep_pauses: false\n", false},
		{"absent", "defaults:\n  timeout: 30s\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "probe.yaml")
			if err := os.WriteFile(path, []byte(c.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Defaults.RecordKeepPauses != c.want {
				t.Errorf("record_keep_pauses = %v; want %v", cfg.Defaults.RecordKeepPauses, c.want)
			}
		})
	}
}
