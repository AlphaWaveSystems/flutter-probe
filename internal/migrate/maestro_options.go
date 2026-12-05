package migrate

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Never drop silently (FP-245). Maestro commands take option maps (`tapOn: {text: X, longPress: true}`) and the converter reads only the
// keys it has a ProbeScript form for. A key it does not read used to vanish without a word. unconsumedOptions finds them with one rule,
// the same for every command and with no table to keep in step with the converter: an option key is consumed when removing it from the
// step changes what the converter produces (the line or its warning). A key whose removal changes nothing was ignored, and the step
// gets a warning that names it. A warning counts as a lost or approximated step for `probe migrate maestro --strict`.
//
// Limits: only the keys directly under the command are checked, not keys inside a selector (`below: {id: x, bogus: 1}`) or a
// `permissions` map, and a step that holds several commands is not probed (the converter's pick among them is not stable).

// convertedHeaderKeys are the flow header keys the converter reads. Any other header key (jsEngine, properties, ...) is warned about.
var convertedHeaderKeys = map[string]bool{
	"appId": true, "name": true, "tags": true, "env": true, "onFlowStart": true, "onFlowComplete": true,
}

// cosmeticOptionKeys are option keys that name a step for the report and change nothing it does, so ignoring them loses no behaviour.
var cosmeticOptionKeys = map[string]bool{"label": true}

// defaultOptionValues are option values that are Maestro's own default for a command, so writing them changes nothing.
var defaultOptionValues = map[string]map[string]string{
	"scrollUntilVisible": {"direction": "DOWN"},
}

// defaultScreenshotThreshold is the percentage of equal pixels assertScreenshot needs when thresholdPercentage is not given.
const defaultScreenshotThreshold = 95.0

// noOpOption reports whether an option key with this value is Maestro's own default, so ignoring it changes nothing: `longPress: false`,
// `optional: false`, `appId` naming the flow's own app, `direction: DOWN` on scrollUntilVisible, and `stopApp: true` on launchApp (stopApp
// defaults to true; false is the non-default and must be consumed).
func (c *converter) noOpOption(cmd, key string, val interface{}) bool {
	if cosmeticOptionKeys[key] {
		return true
	}
	if s, ok := val.(string); ok {
		if key == "appId" && c.appID != "" && s == c.appID {
			return true
		}
		if d, ok := defaultOptionValues[cmd][key]; ok && strings.EqualFold(s, d) {
			return true
		}
	}
	if cmd == "assertScreenshot" && (key == "thresholdPercentage" || key == "threshold") {
		// 95 is Maestro's default and the converter writes `within 95 percent` for it: the value is read, not ignored (FP-280).
		f, ok := toFloat64(val)
		return ok && f == defaultScreenshotThreshold
	}
	b, isBool := val.(bool)
	if !isBool {
		return false
	}
	if cmd == "launchApp" && key == "stopApp" {
		return b
	}
	return !b
}

// tapRepeatIsDefault reports whether a tap's `repeat` or `delay` is Maestro's own default, so the converter writes one plain tap and ignoring the key
// loses nothing: `repeat: 1` is one tap, and `delay` only spaces out the taps of a `repeat` above 1.
func tapRepeatIsDefault(cmd, key string, opts map[string]interface{}) bool {
	if cmd != "tapOn" && cmd != "doubleTapOn" && cmd != "longPressOn" {
		return false
	}
	n, ok := optNumber(opts["repeat"])
	switch key {
	case "repeat":
		return ok && n == 1
	case "delay":
		return !ok || n <= 1
	}
	return false
}

// optNumber reads a YAML number (int, float or a numeric string) from an option value.
func optNumber(v interface{}) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// unconsumedOptions returns one warning per option key of the step's command that the converter did not read.
func (c *converter) unconsumedOptions(step MaestroStep) []string {
	if c.probing {
		return nil
	}
	var cmds []string
	for k := range step {
		cmds = append(cmds, k)
	}
	if len(cmds) != 1 || cmds[0] == "_cmd" {
		return nil
	}
	cmd := cmds[0]
	opts, ok := step[cmd].(map[string]interface{})
	if !ok || len(opts) == 0 {
		return nil
	}
	keys := make([]string, 0, len(opts))
	for k := range opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	c.probing = true
	usesBefore := append([]string(nil), c.uses...)
	defer func() { c.probing = false; c.uses = usesBefore }()

	baseLine, baseWarn := c.convertStep(MaestroStep(deepCopyMap(step)))
	if wholeStepTODO(baseLine) {
		return nil // the whole step is a TODO with its own warning: nothing of it was converted to compare against
	}
	var warns []string
	for _, k := range keys {
		if c.noOpOption(cmd, k, opts[k]) || tapRepeatIsDefault(cmd, k, opts) {
			continue
		}
		clone := deepCopyMap(step)
		delete(clone[cmd].(map[string]interface{}), k)
		line, warn := c.convertStep(MaestroStep(clone))
		c.uses = append([]string(nil), usesBefore...)
		if line == baseLine && warn == baseWarn {
			warns = append(warns, fmt.Sprintf("%s: option %q is not supported by ProbeScript and was ignored", cmd, k))
		}
	}
	return warns
}

// headerWarnings names the flow header keys the converter does not read.
func headerWarnings(header map[string]interface{}) []string {
	var keys []string
	for k := range header {
		if !convertedHeaderKeys[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var warns []string
	for _, k := range keys {
		warns = append(warns, fmt.Sprintf("flow header: key %q is not supported by ProbeScript and was ignored", k))
	}
	return warns
}

// deepCopyMap copies a decoded YAML map, its nested maps and lists, so a probe conversion cannot change the step the real one reads.
func deepCopyMap(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = deepCopyValue(v)
	}
	return out
}

func deepCopyValue(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		return deepCopyMap(t)
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, e := range t {
			out[i] = deepCopyValue(e)
		}
		return out
	default:
		return v
	}
}

// informationalWarning reports whether a converter warning only tells the user something to do (export the variables the flow reads) and
// says no step was lost or approximated. Everything else a converter warning says is a lost or approximated step.
func informationalWarning(w string) bool {
	return strings.HasPrefix(w, "uses Maestro env variables")
}

// stepWarnings counts the warnings that mean a lost or approximated step (lint findings and the informational ones are not).
func stepWarnings(warns []string) int {
	n := 0
	for _, w := range warns {
		if !informationalWarning(w) && !strings.HasPrefix(w, "lint: ") {
			n++
		}
	}
	return n
}

// wholeStepTODO reports whether every line of a converted step is a TODO comment, that is, the step was not converted at all and says so.
func wholeStepTODO(line string) bool {
	for _, l := range strings.Split(line, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), todoPrefix) {
			return false
		}
	}
	return true
}
