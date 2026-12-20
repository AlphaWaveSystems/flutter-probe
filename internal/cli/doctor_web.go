package cli

import (
	"context"
	"path/filepath"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/webrun"
)

// webChromeInfo is the Chrome a web run would use.
type webChromeInfo struct {
	Path    string
	Source  webrun.ChromeSource
	Version webrun.ChromeVersion
}

// realWebChrome finds Chrome the way a web run does (nothing is downloaded) and reads its version with `chrome --version`; it starts no browser.
func realWebChrome(ctx context.Context, cfgPath string) (webChromeInfo, error) {
	path, src, err := webrun.FindChrome("", cfgPath, webrun.DefaultChromeEnv())
	if err != nil {
		return webChromeInfo{}, err
	}
	ver, err := webrun.GetChromeVersion(ctx, path)
	if err != nil {
		return webChromeInfo{Path: path, Source: src}, err
	}
	return webChromeInfo{Path: path, Source: src, Version: ver}, nil
}

// checkWeb is the Flutter web part of the report. It is there only for a project that uses it: web.dir or web.chrome_path in probe.yaml, or
// PROBE_CHROME in the environment. Both lines are warnings: a project can test on phones without them.
func checkWeb(ctx context.Context, env doctorEnv, cfg *config.Config) []doctorCheck {
	if env.chrome == nil || cfg == nil {
		return nil
	}
	if cfg.Web.Dir == "" && cfg.Web.ChromePath == "" && (env.getenv == nil || env.getenv("PROBE_CHROME") == "") {
		return nil
	}
	var checks []doctorCheck

	c := doctorCheck{name: "chrome"}
	info, err := env.chrome(ctx, cfg.Web.ChromePath)
	switch {
	case err != nil:
		c.status, c.detail = "warn", err.Error()
		c.hint = "install Google Chrome, or point at it with --chrome, PROBE_CHROME or web.chrome_path in probe.yaml; FlutterProbe never downloads a browser"
	case info.Version.Older():
		c.status = "warn"
		c.detail = info.Version.String() + " at " + info.Path + " (from " + string(info.Source) + ")"
		c.hint = "the web run was tried with a newer Chrome; it still runs, but update Chrome if a web test fails oddly"
	default:
		c.status = "ok"
		c.detail = info.Version.String() + " at " + info.Path + " (from " + string(info.Source) + ")"
	}
	checks = append(checks, c)

	if cfg.Web.Dir != "" {
		b := doctorCheck{name: "web build"}
		if _, err := env.stat(filepath.Join(cfg.Web.Dir, "index.html")); err != nil {
			b.status, b.detail = "warn", cfg.Web.Dir+" has no index.html"
			b.hint = "build the app: flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn, then set web.dir to build/web"
		} else {
			b.status, b.detail = "ok", cfg.Web.Dir+" has a build"
		}
		checks = append(checks, b)
	}
	return checks
}
