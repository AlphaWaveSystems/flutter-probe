package scripts

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// FlutterProbe sets a SIMULATOR's language by editing that simulator's own preferences file. It must never change the
// language, region or any setting of the Mac it runs on: on 2026-12-04 a write made through the host's preferences
// daemon while testing `--device-locale fr_FR` switched a developer's laptop to French. This test reads the repo's
// own source and scripts and fails on any command that can do that again.

type hostPrefsRule struct {
	name string
	re   *regexp.Regexp
}

var hostPrefsRules = []hostPrefsRule{
	{"defaults write/delete/import/remove (host preferences daemon)", regexp.MustCompile(`\bdefaults\s+(?:-currentHost\s+)?(write|delete|import|remove|rename)\b`)},
	{"defaults called as separate arguments with a write verb", regexp.MustCompile(`"defaults"\s*,\s*(?:"-currentHost"\s*,\s*)?"(write|delete|import|remove|rename)"`)},
	{"simctl spawn ... defaults", regexp.MustCompile(`\bspawn\b[^\n]*\bdefaults\b`)},
	{"system-wide macOS settings", regexp.MustCompile(`\b(systemsetup|networksetup|languagesetup|nvram|pmset|csrutil)\b`)},
	{"scutil --set", regexp.MustCompile(`\bscutil\s+--set\b`)},
	{"System Settings scripted through osascript", regexp.MustCompile(`osascript[^\n]*(System Settings|System Preferences)`)},
}

// hostPrefsViolations returns one message per line of text that a rule matches. A comment may explain what is
// forbidden. A plutil edit of a preferences file is allowed only when the same line names a CoreSimulator device
// folder (or the simDataPath helper that builds one).
func hostPrefsViolations(path, text string) []string {
	var out []string
	for i, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "//") || strings.HasPrefix(trim, "#") {
			continue
		}
		where := path + ":" + strconv.Itoa(i+1) + ": "
		for _, r := range hostPrefsRules {
			if r.re.MatchString(line) {
				out = append(out, where+r.name+": "+trim)
			}
		}
		if strings.Contains(line, "plutil") && (strings.Contains(line, "GlobalPreferences") || strings.Contains(line, "Library/Preferences")) &&
			!strings.Contains(line, "CoreSimulator") && !strings.Contains(line, "simDataPath") {
			out = append(out, where+"plutil on a preferences file outside a simulator folder: "+trim)
		}
	}
	return out
}

func TestHostPrefsRulesCatchTheCommandsThatSwitchedALaptopToFrench(t *testing.T) {
	bad := []string{
		`xcrun simctl spawn $U defaults ` + `write -g AppleLanguages "(fr)"`,
		`defaults ` + `write NSGlobalDomain AppleLocale fr_FR`,
		`exec.Command("defaults", "` + `write", "-g", "AppleLanguages")`,
		`plutil -replace AppleLocale -string fr_FR ~/Library/Preferences/.GlobalPreferences.plist`,
		`systemsetup -settimezone Europe/Paris`,
		`osascript -e 'tell application "System Settings" to quit'`,
	}
	for _, b := range bad {
		if len(hostPrefsViolations("x", b)) == 0 {
			t.Errorf("not caught: %s", b)
		}
	}
	good := []string{
		`defaults read -g AppleLocale`,
		`exec.Command("defaults", "read", simulatorPrefs)`,
		`plutil -replace AppleLocale -string de_DE ~/Library/Developer/CoreSimulator/Devices/ABC/data/Library/Preferences/.GlobalPreferences.plist`,
		`// never run defaults ` + `write -g here`,
		`# defaults ` + `write is forbidden`,
	}
	for _, g := range good {
		if v := hostPrefsViolations("x", g); len(v) != 0 {
			t.Errorf("wrongly caught %q: %v", g, v)
		}
	}
}

func TestRepoNeverWritesTheHostsPreferences(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	skipDirs := map[string]bool{".git": true, "node_modules": true, ".worktrees": true, ".claude": true, "dist": true, "build": true, ".dart_tool": true, "vendor": true}
	exts := map[string]bool{".go": true, ".sh": true, ".yml": true, ".yaml": true, ".mjs": true, ".js": true, ".ts": true, ".dart": true, ".py": true, ".rb": true}
	var all []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if rel == filepath.Join("scripts", "host_prefs_guard_test.go") || !exts[filepath.Ext(p)] || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		all = append(all, hostPrefsViolations(rel, string(b))...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) > 0 {
		t.Fatalf("code that can change the host Mac's own settings (a simulator's language is set by editing its own plist with plutil inside ~/Library/Developer/CoreSimulator/Devices/<UDID>/data):\n  %s", strings.Join(all, "\n  "))
	}
}
