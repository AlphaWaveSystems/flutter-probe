// Package maestro converts Maestro YAML flows to ProbeScript.
package maestro

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/alphawavesystems/probe-convert/convert"
	"gopkg.in/yaml.v3"
)

// Converter handles Maestro YAML → ProbeScript conversion.
type Converter struct{}

// New creates a new Maestro converter.
func New() *Converter { return &Converter{} }

func (c *Converter) Format() convert.Format    { return convert.FormatMaestro }
func (c *Converter) Extensions() []string       { return []string{".yaml", ".yml"} }

func (c *Converter) Convert(source []byte, path string) (*convert.Result, error) {
	probe, warnings, err := convertYAML(string(source), path)
	if err != nil {
		return nil, err
	}
	return &convert.Result{
		InputPath: path,
		ProbeCode: probe,
		Warnings:  warnings,
	}, nil
}

func convertYAML(yamlSrc, path string) (string, []convert.Warning, error) {
	docs := strings.Split(yamlSrc, "---")

	var appID string
	var steps []map[string]interface{}
	var warnings []convert.Warning

	for _, doc := range docs {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}

		var raw interface{}
		if err := yaml.Unmarshal([]byte(doc), &raw); err != nil {
			return "", nil, fmt.Errorf("YAML parse error: %w", err)
		}

		switch v := raw.(type) {
		case map[string]interface{}:
			if id, ok := v["appId"].(string); ok {
				appID = id
			}
		case []interface{}:
			for _, item := range v {
				switch s := item.(type) {
				case map[string]interface{}:
					steps = append(steps, s)
				case string:
					steps = append(steps, map[string]interface{}{"_cmd": s})
				}
			}
		}
	}

	w := convert.NewProbeWriter()

	if appID != "" {
		w.Comment(fmt.Sprintf("Converted from Maestro — app: %s", appID))
		w.BlankLine()
	}

	// Derive test name from filename.
	testName := "migrated flow"
	if path != "" {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		testName = strings.ReplaceAll(base, "_", " ")
		testName = strings.ReplaceAll(testName, "-", " ")
	}
	w.Test(testName)

	for i, step := range steps {
		line, warn := convertStep(step)
		if warn != "" {
			warnings = append(warnings, convert.Warning{
				Line:     i + 1,
				Severity: convert.Warn,
				Message:  warn,
			})
		}
		if line != "" {
			// Handle multi-line output (repeat blocks, dart blocks, etc.).
			if strings.Contains(line, "\n") {
				for _, l := range strings.Split(line, "\n") {
					w.Step(l)
				}
			} else {
				w.Step(line)
			}
		}
	}

	return w.String(), warnings, nil
}

func convertStep(step map[string]interface{}) (string, string) {
	if cmd, ok := step["_cmd"].(string); ok {
		return convertStringStep(cmd)
	}

	for key, val := range step {
		switch key {
		case "launchApp":
			return "open the app", ""
		case "stopApp", "killApp":
			// `close the app` backs out of the route in the agent; it does not stop the app.
			return "kill the app", ""
		case "tapOn":
			return selectorStep(key, "tap on", "tap at", val)
		case "longPressOn":
			return selectorStep(key, "long press on", "long press at", val)
		case "doubleTapOn":
			return selectorStep(key, "double tap on", "double tap at", val)
		case "inputText":
			return fmt.Sprintf("type %s", quoteVal(val)), ""
		case "clearState":
			return "clear app data", ""
		case "assertVisible":
			return selectorStep(key, "see", "", val)
		case "assertNotVisible":
			return selectorStep(key, "don't see", "", val)
		case "scroll", "scrollDown":
			return "scroll down", ""
		case "scrollUp":
			return "scroll up", ""
		case "swipe":
			if m, ok := val.(map[string]interface{}); ok {
				dir, _ := m["direction"].(string)
				return fmt.Sprintf("swipe %s", strings.ToLower(dir)), ""
			}
			return "swipe down", ""
		case "back":
			return "go back", ""
		case "pressKey":
			k, _ := val.(string)
			switch strings.ToLower(k) {
			case "back":
				return "go back", ""
			case "enter", "return":
				return "press enter", ""
			case "home", "lock", "power", "tab", "backspace":
				return "press " + strings.ToLower(k), ""
			case "volume up", "volume_up", "volume-up", "volumeup":
				return "press volume up", ""
			case "volume down", "volume_down", "volume-down", "volumedown":
				return "press volume down", ""
			default:
				// no other key steps exist in ProbeScript (the Android TV remote keys among them)
				return fmt.Sprintf("# TODO: pressKey %s has no ProbeScript equivalent", k), ""
			}
		case "hideKeyboard", "closeKeyboard":
			return "close keyboard", ""
		case "waitForAnimationToEnd":
			return "wait for idle", ""
		case "wait":
			if m, ok := val.(map[string]interface{}); ok {
				if ms, ok := m["for"].(int); ok {
					secs := float64(ms) / 1000.0
					return fmt.Sprintf("wait %.1f seconds", secs), ""
				}
			}
			return "wait 1 seconds", ""
		case "runFlow":
			if p, ok := val.(string); ok {
				return fmt.Sprintf("use %q", p), ""
			}
		case "takeScreenshot":
			name, _ := val.(string)
			if name == "" {
				name = "screenshot"
			}
			return fmt.Sprintf("take screenshot %q", name), ""
		case "evalScript":
			src, _ := val.(string)
			if strings.Contains(src, "${") || strings.Contains(src, "output.") {
				// Maestro expressions (`${...}`, `output.x`) are not Dart: a line of them
				// would not compile, so leave the original as a comment to port by hand.
				return fmt.Sprintf("# TODO: evalScript uses Maestro expressions with no Dart form — port by hand: %s", oneLine(src)),
					"evalScript uses Maestro expressions; left as a comment"
			}
			dartCode := transpileJSToDart(src)
			lines := []string{
				"run dart:",
				"  // Migrated from Maestro evalScript — review and adapt JS → Dart",
				fmt.Sprintf("  // Original: %s", src),
				fmt.Sprintf("  %s", dartCode),
			}
			return strings.Join(lines, "\n"), "evalScript was converted by text substitution only (JS to Dart); review the run dart: block"
		case "setAirplaneMode":
			enabled, _ := val.(bool)
			// ProbeScript has no network/airplane-mode step: leave a comment, not a step
			// that would fail as an unknown recipe call.
			if enabled {
				return "# TODO: setAirplaneMode true — no ProbeScript equivalent; run `adb shell cmd connectivity airplane-mode enable` (Android) from the harness", ""
			}
			return "# TODO: setAirplaneMode false — no ProbeScript equivalent; run `adb shell cmd connectivity airplane-mode disable` (Android) from the harness", ""
		case "repeat":
			if m, ok := val.(map[string]interface{}); ok {
				times := 1
				if t, ok := m["times"].(int); ok && t > 0 {
					times = t
				}
				// Convert nested steps if present.
				if cmds, ok := m["commands"].([]interface{}); ok {
					var lines []string
					lines = append(lines, fmt.Sprintf("repeat %d times", times))
					for _, item := range cmds {
						if s, ok := item.(map[string]interface{}); ok {
							line, _ := convertStep(s)
							if line != "" {
								lines = append(lines, "  "+line)
							}
						}
					}
					return strings.Join(lines, "\n"), ""
				}
				return fmt.Sprintf("repeat %d times", times),
					"nested steps in 'repeat' require manual migration"
			}
		case "ifdef", "skipOn", "onlyOn":
			platform := extractPlatform(val)
			var guard string
			switch key {
			case "skipOn":
				guard = fmt.Sprintf("  // if (Platform.is%s) throw Exception('Skip: %s');", titleCase(platform), platform)
			default: // ifdef, onlyOn
				guard = fmt.Sprintf("  // if (!Platform.is%s) throw Exception('Skip: not %s');", titleCase(platform), platform)
			}
			lines := []string{
				fmt.Sprintf("# Platform conditional (migrated from Maestro %s: %s)", key, platform),
				"run dart:",
				"  // Platform guard — adapt to your needs",
				guard,
			}
			return strings.Join(lines, "\n"), fmt.Sprintf("%s is a commented platform guard, not a runtime condition; uncomment and adapt it", key)
		case "openLink":
			link, _ := val.(string)
			return fmt.Sprintf("open link %q", link), ""
		case "setLocation":
			if m, ok := val.(map[string]interface{}); ok {
				lat, _ := m["latitude"].(float64)
				lng, _ := m["longitude"].(float64)
				lines := []string{
					fmt.Sprintf("# Location: %.4f, %.4f (migrated from Maestro setLocation)", lat, lng),
					fmt.Sprintf("# Android: adb shell cmd location set-location %.4f %.4f", lat, lng),
					fmt.Sprintf("# iOS sim: xcrun simctl location set <UDID> %.4f %.4f", lat, lng),
					"run dart:",
					"  // Set mock location — requires platform-level GPS mocking",
					fmt.Sprintf("  // Coordinates: %.4f, %.4f", lat, lng),
				}
				return strings.Join(lines, "\n"), "setLocation has no ProbeScript step; only the adb/simctl commands are left as comments"
			}
			return "# setLocation — missing coordinates", "setLocation missing coordinates"
		default:
			return fmt.Sprintf("# TODO: migrate '%s' — not automatically convertible", key),
				fmt.Sprintf("unknown Maestro command: %s", key)
		}
	}
	return "", ""
}

func convertStringStep(cmd string) (string, string) {
	switch cmd {
	case "launchApp":
		return "open the app", ""
	case "stopApp", "killApp":
		return "kill the app", ""
	case "clearState":
		return "clear app data", ""
	case "scroll", "scrollDown":
		return "scroll down", ""
	case "scrollUp":
		return "scroll up", ""
	case "back":
		return "go back", ""
	case "hideKeyboard":
		return "close keyboard", ""
	case "waitForAnimationToEnd":
		return "wait for idle", ""
	default:
		return "# " + cmd, "unknown string command: " + cmd
	}
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// transpileJSToDart applies simple JS → Dart text transforms.
func transpileJSToDart(js string) string {
	dart := js
	dart = strings.ReplaceAll(dart, "console.log(", "print(")
	dart = strings.ReplaceAll(dart, "===", "==")
	dart = strings.ReplaceAll(dart, "!==", "!=")
	dart = strings.ReplaceAll(dart, "const ", "final ")
	dart = strings.ReplaceAll(dart, "let ", "var ")
	return dart
}

// extractPlatform pulls the platform string from an ifdef/skipOn/onlyOn value.
func extractPlatform(val interface{}) string {
	if m, ok := val.(map[string]interface{}); ok {
		if p, ok := m["platform"].(string); ok {
			return strings.ToLower(p)
		}
	}
	if s, ok := val.(string); ok {
		return strings.ToLower(s)
	}
	return "unknown"
}

// quoteVal renders a scalar Maestro value as a quoted ProbeScript string.
// A map or list is never formatted with %v (that printed "map[...]" into the
// output): callers split selectors with selectorStep, and anything else is
// reduced to an empty string the caller turns into a TODO.
func quoteVal(v interface{}) string {
	switch s := v.(type) {
	case string:
		if strings.HasPrefix(s, "#") {
			return s
		}
		return fmt.Sprintf("%q", s)
	case map[string]interface{}:
		if id, ok := s["id"].(string); ok {
			return "#" + id
		}
		if text, ok := s["text"].(string); ok {
			return fmt.Sprintf("%q", text)
		}
		return ""
	case []interface{}:
		return ""
	case nil:
		return `""`
	}
	return fmt.Sprintf("%q", fmt.Sprintf("%v", v))
}

var pointRe = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*(%?)\s*,\s*(\d+(?:\.\d+)?)\s*(%?)\s*$`)

// probePoint turns a Maestro point ("47%,83%" or "120,300") into the ProbeScript
// point text. It reports false unless both numbers share one unit and a percent
// is from 0 to 100.
func probePoint(s string) (string, bool) {
	m := pointRe.FindStringSubmatch(s)
	if m == nil || m[2] != m[4] {
		return "", false
	}
	if m[2] == "%" {
		var x, y float64
		fmt.Sscanf(m[1], "%f", &x)
		fmt.Sscanf(m[3], "%f", &y)
		if x > 100 || y > 100 {
			return "", false
		}
	}
	return m[1] + m[2] + "," + m[3] + m[4], true
}

// selectorStep converts a Maestro selector step (tapOn, assertVisible, ...)
// without ever printing a Go map. Text and id selectors convert; a lone point
// converts for the tap family; selector keys the converter cannot express are
// named in a TODO comment and a warning instead of being dropped silently.
func selectorStep(cmd, verb, pointVerb string, val interface{}) (string, string) {
	m, isMap := val.(map[string]interface{})
	if !isMap {
		if q := quoteVal(val); q != "" {
			return fmt.Sprintf("%s %s", verb, q), ""
		}
		return unconvertedSelector(cmd, nil)
	}
	_, hasID := m["id"].(string)
	_, hasText := m["text"].(string)
	if !hasID && !hasText {
		if pt, ok := m["point"].(string); ok && pointVerb != "" && len(m) == 1 {
			if p, ok := probePoint(pt); ok {
				return fmt.Sprintf("%s %s", pointVerb, p), ""
			}
		}
		return unconvertedSelector(cmd, m)
	}
	line := fmt.Sprintf("%s %s", verb, quoteVal(m))
	var dropped []string
	for k := range m {
		if k != "id" && k != "text" {
			dropped = append(dropped, k)
		}
	}
	if len(dropped) == 0 {
		return line, ""
	}
	sort.Strings(dropped)
	list := strings.Join(dropped, ", ")
	return fmt.Sprintf("# TODO: %s selector key(s) %s not converted: the step uses only its text or id\n%s", cmd, list, line),
		fmt.Sprintf("%s selector key(s) dropped: %s", cmd, list)
}

func unconvertedSelector(cmd string, m map[string]interface{}) (string, string) {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	what := "a selector ProbeScript cannot express"
	if len(keys) > 0 {
		what += " (" + strings.Join(keys, ", ") + ")"
	}
	return fmt.Sprintf("# TODO: %s with %s — pick an id or text selector", cmd, what),
		fmt.Sprintf("%s selector not converted: %s", cmd, strings.Join(keys, ", "))
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
