package ios

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestWithinDir(t *testing.T) {
	cases := []struct {
		path, dir string
		want      bool
	}{
		{"/a/b/c", "/a/b", true},
		{"/a/b", "/a/b", true},
		{"/a/b/../c", "/a/b", false},
		{"/a/bc", "/a/b", false},
		{"/a/b/../../etc/x", "/a/b", false},
	}
	for _, c := range cases {
		if got := withinDir(c.path, c.dir); got != c.want {
			t.Errorf("withinDir(%q, %q) = %v, want %v", c.path, c.dir, got, c.want)
		}
	}
}

// SetLanguageShutdown must only ever write inside the simulator's own data folder, never the Mac's preferences.
func TestSetLanguageShutdownRefusesANameThatIsNotASimulator(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := &SimCtl{}
	for _, bad := range []string{"", "booted", "../../..", "not-a-udid", "/etc"} {
		if err := s.SetLanguageShutdown(context.Background(), bad, "fr-FR", "fr_FR"); err == nil {
			t.Errorf("udid %q: want an error", bad)
		}
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("a refused call wrote into the home folder: %v", entries)
	}
}

func TestSetLanguageShutdownWritesOnlyInsideTheSimulatorFolder(t *testing.T) {
	if _, err := exec.LookPath("plutil"); err != nil {
		t.Skip("plutil is a macOS tool")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	const udid = "A1B2C3D4-0000-4000-8000-0123456789AB"
	s := &SimCtl{}
	if err := s.SetLanguageShutdown(context.Background(), udid, "fr-FR", "fr_FR"); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "Library", "Developer", "CoreSimulator", "Devices", udid, "data", "Library", "Preferences", ".GlobalPreferences.plist")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("expected the plist at %s: %v", want, err)
	}
	// Nothing else was created: no host preferences file in the (temporary) home folder.
	if _, err := os.Stat(filepath.Join(home, "Library", "Preferences", ".GlobalPreferences.plist")); err == nil {
		t.Error("the host-level preferences file was written")
	}
}
