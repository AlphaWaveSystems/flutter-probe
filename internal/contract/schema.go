package contract

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxDepth = 48

// compositionKeywords are the schema keywords whose meaning needs a full validator. A schema that uses one is checked for the rest of
// its keywords, and the composition itself is skipped with a Note: a mock is never failed for something the check cannot decide.
var compositionKeywords = []string{"oneOf", "anyOf", "allOf", "not"}

// validate checks inst against schema. pointer is where inst is in the body ("$.items[0]").
func (c *checker) validate(schema, inst any, pointer string, depth int) {
	if c.full() {
		c.truncated = true
		return
	}
	sch, ok := schema.(map[string]any)
	if !ok {
		return // `true`, `false` or nothing: not checked
	}
	if depth > maxDepth {
		c.notef(pointer, "the schema nests too deeply to follow; the rest was not checked")
		return
	}
	// A value a test fills in at run time is not checked against a type.
	if s, ok := inst.(string); ok && placeholder.MatchString(s) {
		return
	}
	if ref, ok := sch["$ref"].(string); ok {
		target, found := c.doc.resolve(ref)
		if !found {
			if strings.HasPrefix(ref, "#") {
				c.notef(pointer, "the schema reference %s does not exist in %s; it was not checked", ref, c.doc.file)
			} else {
				c.notef(pointer, "the schema reference %s points to another file; it was not checked", ref)
			}
		} else {
			c.validate(target, inst, pointer, depth+1)
		}
	}
	composed := false
	for _, k := range compositionKeywords {
		if _, ok := sch[k]; ok {
			composed = true
			c.notef(pointer, "the schema uses %s, which is not checked", k)
		}
	}

	if !c.checkType(sch, inst, pointer) {
		return
	}
	if enum, ok := sch["enum"].([]any); ok && len(enum) > 0 {
		found := false
		for _, e := range enum {
			if equalJSON(e, inst) {
				found = true
				break
			}
		}
		if !found {
			parts := make([]string, 0, len(enum))
			for i, e := range enum {
				if i == 8 {
					parts = append(parts, "...")
					break
				}
				parts = append(parts, valueText(e))
			}
			c.errorf(pointer, "value %s is not one of the declared values: %s", valueText(inst), strings.Join(parts, ", "))
		}
	}
	if cv, ok := sch["const"]; ok && !equalJSON(cv, inst) {
		c.errorf(pointer, "value %s is not the declared constant %s", valueText(inst), valueText(cv))
	}

	switch v := inst.(type) {
	case map[string]any:
		c.checkObject(sch, v, pointer, depth, composed)
	case []any:
		c.checkArray(sch, v, pointer, depth)
	case string:
		c.checkString(sch, v, pointer)
	case json.Number:
		c.checkNumber(sch, v, pointer)
	}
}

// checkType reports a value of the wrong type and returns false when it is wrong, so the checks that follow are not run on it.
func (c *checker) checkType(sch map[string]any, inst any, pointer string) bool {
	var types []string
	switch t := sch["type"].(type) {
	case string:
		types = []string{t}
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				types = append(types, s)
			}
		}
	}
	if len(types) == 0 {
		return true
	}
	allowed := types
	if nullable, _ := sch["nullable"].(bool); nullable {
		allowed = append(append([]string{}, types...), "null")
	}
	for _, t := range allowed {
		if typeMatches(t, inst) {
			return true
		}
	}
	declared := types
	c.errorf(pointer, "expected %s, got %s", strings.Join(declared, " or "), describe(inst))
	return false
}

func typeMatches(t string, inst any) bool {
	switch t {
	case "string":
		_, ok := inst.(string)
		return ok
	case "boolean":
		_, ok := inst.(bool)
		return ok
	case "null":
		return inst == nil
	case "object":
		_, ok := inst.(map[string]any)
		return ok
	case "array":
		_, ok := inst.([]any)
		return ok
	case "number":
		_, ok := inst.(json.Number)
		return ok
	case "integer":
		n, ok := inst.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && f == math.Trunc(f) && !math.IsInf(f, 0)
	}
	return true // a type name this check does not know is not a reason to fail
}

func describe(inst any) string {
	switch t := inst.(type) {
	case nil:
		return "null"
	case string:
		return "string " + valueText(t)
	case bool:
		return "boolean " + valueText(t)
	case json.Number:
		if _, err := t.Int64(); err == nil {
			return "integer " + t.String()
		}
		return "number " + t.String()
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	}
	return fmt.Sprintf("%T", inst)
}

func (c *checker) checkObject(sch map[string]any, obj map[string]any, pointer string, depth int, composed bool) {
	props, _ := sch["properties"].(map[string]any)
	if req, ok := sch["required"].([]any); ok {
		for _, r := range req {
			name, ok := r.(string)
			if !ok {
				continue
			}
			if _, present := obj[name]; !present {
				c.errorf(pointer, "required property %q is missing", name)
			}
		}
	}
	names := make([]string, 0, len(obj))
	for k := range obj {
		names = append(names, k)
	}
	sort.Strings(names)
	_, hasPatterns := sch["patternProperties"]
	for _, name := range names {
		child := pointer + "." + name
		if sub, ok := props[name]; ok {
			c.validate(sub, obj[name], child, depth+1)
			continue
		}
		switch ap := sch["additionalProperties"].(type) {
		case bool:
			// With a composition keyword the other branches may declare the property, so `false` proves nothing.
			if !ap && !composed && !hasPatterns {
				c.errorf(child, "property %q is not declared in the schema", name)
			}
		case map[string]any:
			c.validate(ap, obj[name], child, depth+1)
		}
	}
}

func (c *checker) checkArray(sch map[string]any, arr []any, pointer string, depth int) {
	if n, ok := number(sch["minItems"]); ok && float64(len(arr)) < n {
		c.errorf(pointer, "the array has %d item(s), at least %s expected", len(arr), formatNumber(n))
	}
	if n, ok := number(sch["maxItems"]); ok && float64(len(arr)) > n {
		c.errorf(pointer, "the array has %d item(s), at most %s expected", len(arr), formatNumber(n))
	}
	items, ok := sch["items"].(map[string]any)
	if !ok {
		return
	}
	for i, el := range arr {
		if c.full() {
			return
		}
		c.validate(items, el, pointer+"["+strconv.Itoa(i)+"]", depth+1)
	}
}

func (c *checker) checkString(sch map[string]any, s, pointer string) {
	n := utf8.RuneCountInString(s)
	if m, ok := number(sch["minLength"]); ok && float64(n) < m {
		c.errorf(pointer, "the text has %d character(s), at least %s expected", n, formatNumber(m))
	}
	if m, ok := number(sch["maxLength"]); ok && float64(n) > m {
		c.errorf(pointer, "the text has %d character(s), at most %s expected", n, formatNumber(m))
	}
	if p, ok := sch["pattern"].(string); ok {
		// OpenAPI patterns are ECMA-262; a pattern Go's engine cannot compile is skipped, never failed.
		if re, err := regexp.Compile(p); err == nil && !re.MatchString(s) {
			c.errorf(pointer, "value %s does not match the pattern %s", valueText(s), p)
		}
	}
}

func (c *checker) checkNumber(sch map[string]any, n json.Number, pointer string) {
	f, err := n.Float64()
	if err != nil {
		return
	}
	if m, ok := number(sch["minimum"]); ok {
		// OpenAPI 3.0 writes exclusiveMinimum as a flag next to minimum; 3.1 as a number of its own.
		if ex, _ := sch["exclusiveMinimum"].(bool); ex {
			if f <= m {
				c.errorf(pointer, "value %s must be greater than %s", n, formatNumber(m))
			}
		} else if f < m {
			c.errorf(pointer, "value %s is below the minimum %s", n, formatNumber(m))
		}
	}
	if m, ok := number(sch["maximum"]); ok {
		if ex, _ := sch["exclusiveMaximum"].(bool); ex {
			if f >= m {
				c.errorf(pointer, "value %s must be less than %s", n, formatNumber(m))
			}
		} else if f > m {
			c.errorf(pointer, "value %s is above the maximum %s", n, formatNumber(m))
		}
	}
	if m, ok := sch["exclusiveMinimum"].(float64); ok && f <= m {
		c.errorf(pointer, "value %s must be greater than %s", n, formatNumber(m))
	}
	if m, ok := sch["exclusiveMaximum"].(float64); ok && f >= m {
		c.errorf(pointer, "value %s must be less than %s", n, formatNumber(m))
	}
}

func number(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

func formatNumber(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// equalJSON compares a value of the contract (numbers are float64) with a value of the body (numbers are json.Number).
func equalJSON(spec, inst any) bool {
	switch s := spec.(type) {
	case nil:
		return inst == nil
	case bool:
		b, ok := inst.(bool)
		return ok && b == s
	case string:
		t, ok := inst.(string)
		return ok && t == s
	case float64:
		n, ok := inst.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && f == s
	case []any:
		t, ok := inst.([]any)
		if !ok || len(t) != len(s) {
			return false
		}
		for i := range s {
			if !equalJSON(s[i], t[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		t, ok := inst.(map[string]any)
		if !ok || len(t) != len(s) {
			return false
		}
		for k, v := range s {
			w, present := t[k]
			if !present || !equalJSON(v, w) {
				return false
			}
		}
		return true
	}
	return false
}
