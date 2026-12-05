package device

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAVDConfigPathStaysInsideTheAVDFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ANDROID_AVD_HOME", home)
	cases := []struct{ in, wantDir string }{
		{"Pixel_6", "Pixel_6.avd"},
		{"../../etc/passwd", "passwd.avd"},
		{"a/b", "b.avd"},
		{"..", "...avd"},
	}
	for _, c := range cases {
		got := avdConfigPath(c.in)
		want := filepath.Join(home, c.wantDir, "config.ini")
		if got != want {
			t.Errorf("avdConfigPath(%q) = %q, want %q", c.in, got, want)
		}
		if !strings.HasPrefix(got, home+string(filepath.Separator)) {
			t.Errorf("avdConfigPath(%q) = %q leaves %q", c.in, got, home)
		}
	}
}
