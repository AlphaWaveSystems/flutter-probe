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

// tapRepeat reads the `repeat` and `delay` of a Maestro tapOn (FP-249). times is 0 when there is no repeat or it is 1 (a single tap needs no
// count; a delay then has no effect, as in Maestro). ok is false when a value is not a whole number or is outside what `tap ... N times every M ms`
// takes (2 to 50 taps, 1 to 10000 ms).
func tapRepeat(m map[string]interface{}) (times, everyMs int, ok bool) {
	var hasRepeat bool
	if v, has := m["repeat"]; has {
		n, good := wholeNumber(v)
		if !good || n < 1 || n > 50 {
			return 0, 0, false
		}
		hasRepeat = true
		times = n
	}
	if v, has := m["delay"]; has {
		n, good := wholeNumber(v)
		if !good || n < 0 || n > 10000 {
			return 0, 0, false
		}
		everyMs = max(n, 1) // Maestro's 0 is "no wait"; the least `every` takes is 1 ms
	}
	if !hasRepeat || times == 1 {
		return 0, 0, true
	}
	return times, everyMs, true
}

func wholeNumber(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case uint64:
		return int(n), true
	case float64:
		return int(n), n == float64(int(n))
	}
	return 0, false
}

// repeatText is ` 3 times every 200 ms`, ` 3 times` or "".
func repeatText(times, everyMs int) string {
	switch {
	case times < 2:
		return ""
	case everyMs == 0:
		return fmt.Sprintf(" %d times", times)
	}
	return fmt.Sprintf(" %d times every %d ms", times, everyMs)
}

// pointTapKeys are the keys a point tap may carry besides the selector: the others (index, enabled, ...) are dropped by the caller's own report.
var pointTapKeys = map[string]bool{"id": true, "text": true, "point": true, "repeat": true, "delay": true, "optional": true, "label": true}

// tapPointOrRepeat converts a Maestro tapOn / longPressOn / doubleTapOn that carries a point next to a selector, or a repeat (FP-249). handled is false
// when the step has neither, or has a point form that the caller reports as a TODO (a point with a relational selector, a bad point). verb is the
// ProbeScript step word ("tap", "long press", "double tap"); only tap takes a repeat.
func tapPointOrRepeat(key, verb string, val interface{}) (line, warn string, handled bool) {
	m, isMap := val.(map[string]interface{})
	if !isMap {
		return "", "", false
	}
	pointText, hasPoint := m["point"].(string)
	_, hasRepeat := m["repeat"]
	_, hasDelay := m["delay"]
	if !hasPoint && !hasRepeat && !hasDelay {
		return "", "", false
	}
	times, every, ok := tapRepeat(m)
	if !ok {
		return fmt.Sprintf("# TODO: %s repeat must be a whole number from 1 to 50 and delay from 0 to 10000 ms", key),
			key + " repeat/delay out of range was not converted", true
	}
	if verb != "tap" && times > 1 {
		warn = key + " repeat was not preserved (only tap takes `N times`)"
		times, every = 0, 0
	}
	_, hasID := m["id"].(string)
	_, hasText := m["text"].(string)
	var base string
	switch {
	case !hasPoint:
		base = verb + " on " + selectorVal(val)
	case !hasID && !hasText:
		for k := range m {
			if !pointTapKeys[k] {
				return "", "", false
			}
		}
		pt, valid := probePoint(pointText)
		if !valid {
			return "", "", false
		}
		base = verb + " at " + pt
	default:
		for k := range m {
			if !pointTapKeys[k] {
				return "", "", false
			}
		}
		pt, valid := probePoint(pointText)
		if !valid {
			return "", "", false
		}
		if pt[len(pt)-1] != '%' {
			return fmt.Sprintf("# TODO: %s used a pixel point inside an element (%s) — ProbeScript writes a point inside an element in percent only", key, pt),
				key + " with a pixel point inside an element was not converted", true
		}
		base = fmt.Sprintf("%s on %s at %s", verb, quoteVal(val), pt)
	}
	return base + repeatText(times, every), warn, true
}
