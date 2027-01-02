package buildversion

import (
	"archive/zip"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	module := func(path, version string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Path: path, Version: version}}
	}
	replaced := module(modulePath, "v0.36.0")
	replaced.Main.Replace = &debug.Module{Path: "../local"}
	checkout := module(modulePath, "v0.36.1-0.20270101215713-c2994c27ff25+dirty")
	checkout.Settings = []debug.BuildSetting{{Key: "vcs.revision", Value: "c2994c27"}, {Key: "vcs.modified", Value: "true"}}
	for _, tc := range []struct {
		name, injected string
		info           *debug.BuildInfo
		want           string
	}{
		{"tagged go install", "dev", module(modulePath, "v0.36.0"), "0.36.0"},
		{"prerelease", "dev", module(modulePath, "v0.37.0-rc.1"), "0.37.0-rc.1"},
		{"linker wins", "0.38.1", module(modulePath, "v0.36.0"), "0.38.1"},
		{"local build", "dev", module(modulePath, "(devel)"), "dev"},
		{"local vcs pseudo-version", "dev", checkout, "dev"},
		{"replaced module", "dev", replaced, "dev"},
		{"another module", "dev", module("example.org/other", "v0.36.0"), "dev"},
		{"malformed", "dev", module(modulePath, "v0.36"), "dev"},
		{"no build info", "dev", nil, "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Resolve(tc.injected, tc.info); got != tc.want {
				t.Fatalf("Resolve() = %q, want %q", got, tc.want)
			}
		})
	}
}

// Exercise Go's actual @version install path, not just a constructed BuildInfo.
func TestGoInstallTaggedModuleReportsVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	dir := t.TempDir()
	versionDir := filepath.Join(dir, "proxy", filepath.FromSlash(modulePath), "@v")
	if err := os.MkdirAll(versionDir, 0755); err != nil {
		t.Fatal(err)
	}
	const version = "v0.0.987"
	mod := "module " + modulePath + "\n\ngo 1.27.0\n"
	for name, body := range map[string]string{
		version + ".mod":  mod,
		version + ".info": `{"Version":"v0.0.987","Time":"2026-01-01T00:00:00Z"}`,
		"list":            version + "\n",
	} {
		if err := os.WriteFile(filepath.Join(versionDir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	implementation, err := os.ReadFile("version.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(versionDir, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	files := map[string]string{
		"go.mod":                           mod,
		"internal/buildversion/version.go": string(implementation),
		"cmd/probe/main.go": `package main
import ("fmt"; "github.com/alphawavesystems/flutter-probe/internal/buildversion")
func main() { fmt.Println(buildversion.Current("dev")) }
`,
	}
	for name, body := range files {
		w, err := z.Create(modulePath + "@" + version + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprint(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	proxyPath := "/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(dir, "proxy")), "/")
	proxy := (&url.URL{Scheme: "file", Path: proxyPath}).String()
	binDir := filepath.Join(dir, "bin")
	cmd := exec.Command("go", "install", modulePath+"/cmd/probe@"+version)
	cmd.Env = append(os.Environ(), "GOPROXY="+proxy, "GOSUMDB=off", "GOWORK=off", "GOBIN="+binDir, "GOTOOLCHAIN=local", "GOMODCACHE="+filepath.Join(dir, "modcache"), "GOPRIVATE=", "GONOPROXY=", "GOFLAGS=-modcacherw", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go install: %v\n%s", err, out)
	}
	bin := filepath.Join(binDir, "probe")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	out, err := exec.Command(bin).CombinedOutput()
	if err != nil || string(out) != "0.0.987\n" {
		t.Fatalf("installed binary: output %q, error %v", out, err)
	}
}
