package webrun

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
)

func fakeEnv(goos string, env map[string]string, files []string, onPath map[string]string) (ChromeEnv, *[]string) {
	var lookups []string
	set := map[string]bool{}
	for _, f := range files {
		set[f] = true
	}
	return ChromeEnv{
		GOOS:   goos,
		Getenv: func(k string) string { return env[k] },
		LookPath: func(n string) (string, error) {
			lookups = append(lookups, n)
			if p, ok := onPath[n]; ok {
				return p, nil
			}
			return "", errors.New("not found")
		},
		IsFile: func(p string) bool { return set[p] },
	}, &lookups
}

const macChrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

func TestFindChromeOrder(t *testing.T) {
	all := []string{"/flag/chrome", "/env/chrome", "/cfg/chrome", macChrome}
	env := map[string]string{"PROBE_CHROME": "/env/chrome"}

	e, _ := fakeEnv("darwin", env, all, nil)
	if p, src, err := FindChrome("/flag/chrome", "/cfg/chrome", e); err != nil || p != "/flag/chrome" || src != SourceFlag {
		t.Fatalf("flag first: %q %v %v", p, src, err)
	}
	if p, src, err := FindChrome("", "/cfg/chrome", e); err != nil || p != "/env/chrome" || src != SourceEnv {
		t.Fatalf("env second: %q %v %v", p, src, err)
	}
	e, _ = fakeEnv("darwin", nil, all, nil)
	if p, src, err := FindChrome("", "/cfg/chrome", e); err != nil || p != "/cfg/chrome" || src != SourceConfig {
		t.Fatalf("config third: %q %v %v", p, src, err)
	}
	if p, src, err := FindChrome("", "", e); err != nil || p != macChrome || src != SourceSystem {
		t.Fatalf("install place last: %q %v %v", p, src, err)
	}
}

func TestExplicitPathNeverFallsThrough(t *testing.T) {
	e, _ := fakeEnv("darwin", nil, []string{macChrome}, nil)
	_, src, err := FindChrome("/nope/chrome", "", e)
	if err == nil || src != SourceFlag || !strings.Contains(err.Error(), "--chrome") {
		t.Fatalf("a bad --chrome must be an error naming the flag, not another Chrome: %v", err)
	}
	e, _ = fakeEnv("darwin", map[string]string{"PROBE_CHROME": "/nope"}, []string{macChrome}, nil)
	if _, src, err := FindChrome("", "", e); err == nil || src != SourceEnv {
		t.Fatalf("a bad PROBE_CHROME: %v", err)
	}
	e, _ = fakeEnv("darwin", nil, []string{macChrome}, nil)
	if _, src, err := FindChrome("", "/nope", e); err == nil || src != SourceConfig {
		t.Fatalf("a bad config path: %v", err)
	}
}

func TestSystemPlaces(t *testing.T) {
	// Linux: google-chrome, then google-chrome-stable; no Chromium
	e, looked := fakeEnv("linux", nil, nil, map[string]string{"google-chrome-stable": "/usr/bin/google-chrome-stable", "chromium": "/usr/bin/chromium"})
	p, _, err := FindChrome("", "", e)
	if err != nil || p != "/usr/bin/google-chrome-stable" {
		t.Fatalf("linux: %q %v", p, err)
	}
	if strings.Join(*looked, ",") != "google-chrome,google-chrome-stable" {
		t.Fatalf("looked up %v", *looked)
	}
	e, looked = fakeEnv("linux", nil, nil, map[string]string{"chromium": "/usr/bin/chromium", "chromium-browser": "/x", "microsoft-edge": "/y"})
	_, _, err = FindChrome("", "", e)
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("only Chromium or Edge present must be not found, got %v", err)
	}
	for _, n := range *looked {
		if strings.Contains(n, "chromium") || strings.Contains(n, "edge") {
			t.Fatalf("looked for %s", n)
		}
	}
	// macOS: only the Google Chrome app
	e, _ = fakeEnv("darwin", nil, []string{"/Applications/Chromium.app/Contents/MacOS/Chromium"}, nil)
	if _, _, err := FindChrome("", "", e); !errors.As(err, &nf) {
		t.Fatalf("macOS Chromium must not count: %v", err)
	}
	// Windows: the three Program Files places, only when the variables are set
	e, _ = fakeEnv("windows", map[string]string{"ProgramFiles": `C:\Program Files`}, []string{`C:\Program Files\Google\Chrome\Application\chrome.exe`}, nil)
	if p, _, err := FindChrome("", "", e); err != nil || p != `C:\Program Files\Google\Chrome\Application\chrome.exe` {
		t.Fatalf("windows: %q %v", p, err)
	}
}

func TestNotFoundMessage(t *testing.T) {
	e, _ := fakeEnv("linux", nil, nil, nil)
	_, _, err := FindChrome("", "", e)
	if err == nil {
		t.Fatal("expected not found")
	}
	msg := err.Error()
	for _, want := range []string{"google-chrome", "--chrome", "PROBE_CHROME", "web.chrome_path", "never downloads"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message lacks %q: %s", want, msg)
		}
	}
}

func TestParseChromeVersion(t *testing.T) {
	for in, want := range map[string]struct {
		str   string
		major int
		older bool
	}{
		"Google Chrome 159.0.8154.110 \n":    {"Chrome/159.0.8154.110", 159, false},
		"Google Chrome 158.0.1.2":            {"Chrome/158.0.1.2", 158, true},
		"Chromium 120.0.6099.109 built on X": {"Chrome/120.0.6099.109", 120, true},
		"Google Chrome 200.1.2.3\nsecond":    {"Chrome/200.1.2.3", 200, false},
		"something unexpected":               {"something unexpected", 0, false},
		"":                                   {"", 0, false},
	} {
		v := ParseChromeVersion(in)
		if v.String() != want.str || v.Major != want.major || v.Older() != want.older {
			t.Errorf("%q: got %q major %d older %v", in, v.String(), v.Major, v.Older())
		}
	}
}

func TestGetChromeVersionRunsOnlyVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	dir := t.TempDir()
	script := dir + "/chrome"
	log := dir + "/args"
	body := "#!/bin/sh\necho \"$@\" > " + log + "\necho 'Google Chrome 159.0.8154.110'\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	v, err := GetChromeVersion(context.Background(), script)
	if err != nil || v.String() != "Chrome/159.0.8154.110" {
		t.Fatalf("%v %v", v, err)
	}
	got, _ := os.ReadFile(log)
	if strings.TrimSpace(string(got)) != "--version" {
		t.Fatalf("Chrome was run with %q, want only --version", got)
	}
	if _, err := GetChromeVersion(context.Background(), dir+"/missing"); err == nil {
		t.Fatal("a missing binary must be an error")
	}
	bad := dir + "/bad"
	_ = os.WriteFile(bad, []byte("#!/bin/sh\nexit 3\n"), 0o700)
	if _, err := GetChromeVersion(context.Background(), bad); err == nil {
		t.Fatal("a failing binary must be an error")
	}
}
