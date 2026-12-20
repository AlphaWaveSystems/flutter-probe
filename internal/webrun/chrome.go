package webrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// TestedChromeMajor is the Chrome major version the web run was last tried with. An older Chrome only gets a warning, never a refusal.
const TestedChromeMajor = 159

// ChromeEnv is everything FindChrome reads from the machine, so a test can give it a fake one.
type ChromeEnv struct {
	GOOS     string
	Getenv   func(string) string
	LookPath func(string) (string, error)
	// IsFile says whether a path is a regular file (the executable bit is not checked: the launch reports a path that cannot run).
	IsFile func(string) bool
}

// DefaultChromeEnv reads the real machine.
func DefaultChromeEnv() ChromeEnv {
	return ChromeEnv{
		GOOS:     runtime.GOOS,
		Getenv:   os.Getenv,
		LookPath: exec.LookPath,
		IsFile: func(p string) bool {
			st, err := os.Stat(p)
			return err == nil && st.Mode().IsRegular()
		},
	}
}

// ChromeSource says where FindChrome got the path from.
type ChromeSource string

const (
	SourceFlag   ChromeSource = "--chrome"
	SourceEnv    ChromeSource = "PROBE_CHROME"
	SourceConfig ChromeSource = "probe.yaml web.chrome_path"
	SourceSystem ChromeSource = "installed Chrome"
)

// NotFoundError is the error of FindChrome when no Chrome was found; its message names what was tried and how to point at one.
type NotFoundError struct{ Tried []string }

func (e *NotFoundError) Error() string {
	return "Google Chrome was not found (tried: " + strings.Join(e.Tried, "; ") + "). Install Google Chrome, or point at it with --chrome <path>, the PROBE_CHROME environment variable or web.chrome_path in probe.yaml. FlutterProbe never downloads a browser."
}

// FindChrome returns the Chrome to run, first hit wins: the flag, then PROBE_CHROME, then the config value, then the usual install places. A path that
// is given explicitly (flag, env, config) is used as it is or refused: it never falls through to another Chrome. It makes no network call and runs nothing.
func FindChrome(flag, config string, env ChromeEnv) (string, ChromeSource, error) {
	explicit := []struct {
		src ChromeSource
		val string
	}{{SourceFlag, flag}, {SourceEnv, env.Getenv("PROBE_CHROME")}, {SourceConfig, config}}
	for _, e := range explicit {
		if e.val == "" {
			continue
		}
		if !env.IsFile(e.val) {
			return "", e.src, fmt.Errorf("the Chrome path from %s is not a file: %q", e.src, e.val)
		}
		return e.val, e.src, nil
	}
	var tried []string
	for _, p := range systemCandidates(env) {
		tried = append(tried, p)
		if strings.ContainsRune(p, '/') || strings.ContainsRune(p, '\\') {
			if env.IsFile(p) {
				return p, SourceSystem, nil
			}
		} else if found, err := env.LookPath(p); err == nil && found != "" {
			return found, SourceSystem, nil
		}
	}
	return "", "", &NotFoundError{Tried: tried}
}

func systemCandidates(env ChromeEnv) []string {
	switch env.GOOS {
	case "darwin":
		return []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
	case "windows":
		var out []string
		for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			if base := env.Getenv(v); base != "" {
				out = append(out, base+`\Google\Chrome\Application\chrome.exe`)
			}
		}
		return out
	default:
		return []string{"google-chrome", "google-chrome-stable"}
	}
}

var versionRE = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\.(\d+)\b`)

// ChromeVersion is what `chrome --version` reported.
type ChromeVersion struct {
	Raw   string // the line as printed, trimmed
	Full  string // "159.0.8154.110", empty when the line holds no version
	Major int    // 159, 0 when unknown
}

// String is the form recorded in every web result: "Chrome/159.0.8154.110", or the raw line when it holds no version.
func (v ChromeVersion) String() string {
	if v.Full == "" {
		return v.Raw
	}
	return "Chrome/" + v.Full
}

// Older reports whether the version is known and older than the one the web run was tried with (the caller prints a warning, nothing is refused).
func (v ChromeVersion) Older() bool { return v.Major > 0 && v.Major < TestedChromeMajor }

// ParseChromeVersion reads the output of `chrome --version`.
func ParseChromeVersion(out string) ChromeVersion {
	raw := strings.TrimSpace(out)
	if i := strings.IndexByte(raw, '\n'); i >= 0 {
		raw = strings.TrimSpace(raw[:i])
	}
	v := ChromeVersion{Raw: raw}
	if m := versionRE.FindStringSubmatch(raw); m != nil {
		v.Full = strings.Join(m[1:], ".")
		fmt.Sscanf(m[1], "%d", &v.Major)
	}
	return v
}

// GetChromeVersion runs `<chrome> --version` and nothing else (no profile, no page), with a short timeout. It is what doctor may run.
func GetChromeVersion(ctx context.Context, chrome string) (ChromeVersion, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, chrome, "--version")
	cmd.Stdout = &limitWriter{w: &out, n: 4096}
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ChromeVersion{}, fmt.Errorf("%s --version failed: %w", filepath.Base(chrome), err)
		}
		return ChromeVersion{}, fmt.Errorf("cannot run %s: %w", chrome, err)
	}
	return ParseChromeVersion(out.String()), nil
}

type limitWriter struct {
	w *bytes.Buffer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if room := l.n - l.w.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		l.w.Write(p[:room])
	}
	return len(p), nil
}
