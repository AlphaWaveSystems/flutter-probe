package migrate

import (
	"fmt"
	"regexp"
	"strconv"
)

var maestroPointRe = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*(%?)\s*,\s*(\d+(?:\.\d+)?)\s*(%?)\s*$`)

// probePoint turns a Maestro point ("47%,83%" or "120,300") into the ProbeScript point text ("47%,83%" or "120,300").
// It reports false for anything that is not two numbers of one unit, with a percent from 0 to 100.
func probePoint(s string) (string, bool) {
	m := maestroPointRe.FindStringSubmatch(s)
	if m == nil || m[2] != m[4] {
		return "", false
	}
	if m[2] == "%" {
		x, _ := strconv.ParseFloat(m[1], 64)
		y, _ := strconv.ParseFloat(m[3], 64)
		if x > 100 || y > 100 {
			return "", false
		}
	}
	return m[1] + m[2] + "," + m[3] + m[4], true
}

// onlyKey reports whether v is a map whose only key is key: a point with a selector next to it is not a plain point tap.
func onlyKey(v interface{}, key string) bool {
	m, ok := v.(map[string]interface{})
	if !ok || len(m) != 1 {
		return false
	}
	_, has := m[key]
	return has
}

// pointSwipe converts a Maestro swipe with start and end points (and an optional duration in ms) to `swipe from P to P [over N ms]`.
// It reports false when either point is missing or invalid, or the duration is not a whole number from 1 to 10000.
func pointSwipe(m map[string]interface{}) (string, bool) {
	start, ok1 := m["start"].(string)
	end, ok2 := m["end"].(string)
	if !ok1 || !ok2 {
		return "", false
	}
	a, okA := probePoint(start)
	b, okB := probePoint(end)
	if !okA || !okB || (a[len(a)-1] == '%') != (b[len(b)-1] == '%') {
		return "", false
	}
	out := fmt.Sprintf("swipe from %s to %s", a, b)
	if d, has := m["duration"]; has {
		var n int
		switch v := d.(type) {
		case int:
			n = v
		case int64:
			n = int(v)
		case uint64:
			n = int(v)
		case float64:
			if v != float64(int(v)) {
				return "", false
			}
			n = int(v)
		default:
			return "", false
		}
		if n < 1 || n > 10000 {
			return "", false
		}
		out += fmt.Sprintf(" over %d ms", n)
	}
	return out, true
}
