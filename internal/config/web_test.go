package config

import (
	"os"
	"path/filepath"
	"testing"
)

// web: { dir, chrome_path } is one section of probe.yaml; a file without it is not a web project.
func TestWebSectionIsReadFromTheFile(t *testing.T) {
	cases := []struct {
		name, yaml, dir, chrome string
	}{
		{"both", "web:\n  dir: build/web\n  chrome_path: /opt/chrome/chrome\n", "build/web", "/opt/chrome/chrome"},
		{"dir only", "web:\n  dir: build/web\n", "build/web", ""},
		{"absent", "defaults:\n  timeout: 30s\n", "", ""},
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
			if cfg.Web.Dir != c.dir || cfg.Web.ChromePath != c.chrome {
				t.Errorf("web = %+v, want dir %q chrome %q", cfg.Web, c.dir, c.chrome)
			}
		})
	}
}

func TestWebWindowSizeIsReadFromTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe.yaml")
	if err := os.WriteFile(path, []byte("web:\n  dir: build/web\n  window_size: 1024x600\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Web.WindowSize != "1024x600" {
		t.Errorf("window_size = %q", cfg.Web.WindowSize)
	}
}
