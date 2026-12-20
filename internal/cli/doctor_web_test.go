package cli

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/webrun"
)

func webDoctorEnv(info webChromeInfo, err error, hasIndex bool, getenv map[string]string) doctorEnv {
	return doctorEnv{
		stat: func(string) (os.FileInfo, error) {
			if hasIndex {
				return nil, nil
			}
			return nil, os.ErrNotExist
		},
		chrome: func(context.Context, string) (webChromeInfo, error) { return info, err },
		getenv: func(k string) string { return getenv[k] },
	}
}

func byName(checks []doctorCheck) map[string]doctorCheck {
	m := map[string]doctorCheck{}
	for _, c := range checks {
		m[c.name] = c
	}
	return m
}

var okChrome = webChromeInfo{Path: "/Applications/Google Chrome.app/x", Source: webrun.SourceSystem, Version: webrun.ParseChromeVersion("Google Chrome 159.0.8154.110")}

func TestDoctorWebLinesOnlyForAWebProject(t *testing.T) {
	// not a web project: no web line, whatever the machine has
	if got := checkWeb(context.Background(), webDoctorEnv(okChrome, nil, true, nil), &config.Config{}); len(got) != 0 {
		t.Errorf("a phone-only project got web lines: %+v", got)
	}
	// a nil env.chrome (the other doctor tests) skips it too
	if got := checkWeb(context.Background(), doctorEnv{}, &config.Config{Web: config.WebConfig{Dir: "build/web"}}); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
	for name, cfg := range map[string]*config.Config{
		"web.dir":         {Web: config.WebConfig{Dir: "build/web"}},
		"web.chrome_path": {Web: config.WebConfig{ChromePath: "/x/chrome"}},
	} {
		if got := checkWeb(context.Background(), webDoctorEnv(okChrome, nil, true, nil), cfg); len(got) == 0 {
			t.Errorf("%s: no web line", name)
		}
	}
	if got := checkWeb(context.Background(), webDoctorEnv(okChrome, nil, true, map[string]string{"PROBE_CHROME": "/x/chrome"}), &config.Config{}); len(got) == 0 {
		t.Error("PROBE_CHROME: no web line")
	}
}

func TestDoctorWebLinesSayWhatIsWrong(t *testing.T) {
	cfg := &config.Config{Web: config.WebConfig{Dir: "build/web"}}
	ctx := context.Background()

	got := byName(checkWeb(ctx, webDoctorEnv(okChrome, nil, true, nil), cfg))
	if got["chrome"].status != "ok" || !strings.Contains(got["chrome"].detail, "Chrome/159.0.8154.110") || got["web build"].status != "ok" {
		t.Errorf("healthy: %+v", got)
	}

	got = byName(checkWeb(ctx, webDoctorEnv(webChromeInfo{}, &webrun.NotFoundError{Tried: []string{"google-chrome"}}, true, nil), cfg))
	if got["chrome"].status != "warn" || got["chrome"].hint == "" {
		t.Errorf("no chrome: %+v", got["chrome"])
	}

	old := okChrome
	old.Version = webrun.ParseChromeVersion("Google Chrome 120.0.6099.71")
	if got = byName(checkWeb(ctx, webDoctorEnv(old, nil, true, nil), cfg)); got["chrome"].status != "warn" {
		t.Errorf("older chrome: %+v", got["chrome"])
	}

	got = byName(checkWeb(ctx, webDoctorEnv(okChrome, nil, false, nil), cfg))
	if got["web build"].status != "warn" || !strings.Contains(got["web build"].hint, "PROBE_AGENT=true") {
		t.Errorf("no build: %+v", got["web build"])
	}

	// the version could not be read
	got = byName(checkWeb(ctx, webDoctorEnv(webChromeInfo{Path: "/x"}, errors.New("exit 1"), true, nil), cfg))
	if got["chrome"].status != "warn" {
		t.Errorf("unreadable version: %+v", got["chrome"])
	}
}

// Neither line is a failure: a project can test on phones without a browser.
func TestDoctorWebLinesNeverFailTheReport(t *testing.T) {
	cfg := &config.Config{Web: config.WebConfig{Dir: "build/web"}}
	checks := checkWeb(context.Background(), webDoctorEnv(webChromeInfo{}, errors.New("x"), false, nil), cfg)
	if doctorFailures(checks) != 0 {
		t.Errorf("a web line failed the report: %+v", checks)
	}
}
