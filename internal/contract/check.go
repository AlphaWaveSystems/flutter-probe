package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CheckResponse checks what a mock (or an observed response) answers with against the contract.
//
//   - method and url pick the operation. url may be a path, a path with a query, or a full url; a server base path of the contract
//     is ignored, and a `*` or a <placeholder> in a segment matches a path parameter.
//   - status must be declared by the operation: exactly, as a range (`2XX`) or as `default`. A status of 0 is no response at all (a
//     dropped connection) and is not checked.
//   - contentType is the content type of the response, with or without parameters. Empty means it was not stated: the body is then
//     read as JSON and checked against the operation's JSON response, if it declares one.
//   - body is the response body. An empty body is only checked against the status.
//
// A response that matches the contract gives no Finding. A mock for a url the contract does not declare gives one Note (the url
// may belong to another service), and a declared url with an undeclared method gives an Error.
func (s *Spec) CheckResponse(method, url string, status int, contentType, body string) []Finding {
	if s == nil || len(s.docs) == 0 || status == 0 {
		return nil
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	path := requestPath(url)
	best, others := s.find(method, path)
	if best == nil {
		if len(others) > 0 {
			return []Finding{{Severity: Error, Message: fmt.Sprintf("the contract declares no %s operation for %s (it declares %s)", method, path, strings.Join(others, ", "))}}
		}
		return []Finding{{Severity: Note, Message: fmt.Sprintf("no operation in the contract matches %s %s; this mock was not checked", method, path)}}
	}
	c := &checker{doc: best.doc, op: best.op}

	resp, declared := c.response(status)
	if resp == nil {
		if declared == "" {
			c.errorf("", "declares no responses, so status %d cannot be checked", status)
		} else {
			c.errorf("", "status %d is not declared (declared: %s)", status, declared)
		}
		return c.findings
	}
	if strings.TrimSpace(body) == "" {
		return c.findings
	}

	content, _ := resp["content"].(map[string]any)
	if len(content) == 0 {
		c.errorf("", "status %d declares no response body, but the mock returns one", status)
		return c.findings
	}
	sent := mediaType(contentType)
	var schema any
	if sent == "" {
		// Not stated: use the JSON response the operation declares.
		var ok bool
		if schema, ok = jsonMedia(content); !ok {
			return c.findings
		}
	} else {
		key, ok := pickMedia(content, sent)
		if !ok {
			c.errorf("", "content type %s is not declared for status %d (declared: %s)", sent, status, strings.Join(sortedKeys(content), ", "))
			return c.findings
		}
		entry, _ := content[key].(map[string]any)
		schema = entry["schema"]
	}
	if sent != "" && !isJSON(sent) {
		// A body that is not JSON is not read; the content type was declared, which is what could be checked.
		return c.findings
	}
	if schema == nil {
		return c.findings
	}

	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	var inst any
	err := dec.Decode(&inst)
	if err == nil {
		// Anything after the first value (a second object) is not JSON either.
		if dec.More() {
			err = fmt.Errorf("unexpected data after the JSON value")
		}
	}
	if err != nil {
		if placeholder.MatchString(body) || strings.Contains(body, "${") {
			c.notef("", "the body holds a <placeholder> and is not JSON before it is filled in; it was not checked")
			return c.findings
		}
		c.errorf("$", "the body is not valid JSON: %v", err)
		return c.findings
	}
	c.validate(schema, inst, "$", 0)
	if c.truncated {
		c.errorf("", "the body has more problems than the first %d shown; the check stopped there", maxBodyFindings)
	}
	return c.findings
}

const maxBodyFindings = 20

type checker struct {
	doc       *document
	op        operation
	findings  []Finding
	bodyErrs  int
	truncated bool
	noted     map[string]bool
}

func (c *checker) add(sev Severity, pointer, msg string) {
	where := ""
	if pointer != "" {
		where = " at " + pointer
	}
	c.findings = append(c.findings, Finding{
		Severity:  sev,
		Operation: c.op.label(),
		Spec:      c.doc.file,
		Pointer:   pointer,
		Message:   fmt.Sprintf("%s (%s)%s: %s", c.op.label(), c.doc.file, where, msg),
	})
}

func (c *checker) errorf(pointer, format string, args ...any) {
	if strings.HasPrefix(pointer, "$") {
		if c.bodyErrs >= maxBodyFindings {
			c.truncated = true
			return
		}
		c.bodyErrs++
	}
	c.add(Error, pointer, fmt.Sprintf(format, args...))
}

// notef records a note once per message.
func (c *checker) notef(pointer, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if c.noted == nil {
		c.noted = map[string]bool{}
	}
	if c.noted[msg] {
		return
	}
	c.noted[msg] = true
	c.add(Note, pointer, msg)
}

// full reports whether the body already has as many problems as are shown.
func (c *checker) full() bool { return c.bodyErrs >= maxBodyFindings }

// response finds the operation's response for status: the exact code, then the range, then default. When none is declared it
// returns nil and the declared codes as text.
func (c *checker) response(status int) (map[string]any, string) {
	responses, _ := c.op.node["responses"].(map[string]any)
	if len(responses) == 0 {
		return nil, ""
	}
	keys := []string{strconv.Itoa(status), fmt.Sprintf("%dXX", status/100), "default"}
	for _, k := range keys {
		for rk, v := range responses {
			if strings.EqualFold(rk, k) {
				if m, ok := c.doc.deref(v).(map[string]any); ok {
					return m, ""
				}
				// A response that cannot be followed is not a reason to fail the mock.
				return map[string]any{}, ""
			}
		}
	}
	declared := sortedKeys(responses)
	return nil, strings.Join(declared, ", ")
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// mediaType is a content type without its parameters, in lower case.
func mediaType(ct string) string {
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

func isJSON(mt string) bool {
	return mt == "application/json" || strings.HasSuffix(mt, "+json") || mt == "text/json"
}

// pickMedia finds the declared media type for the content type sent: the same type, then `type/*`, then `*/*`.
func pickMedia(content map[string]any, sent string) (string, bool) {
	for k := range content {
		if mediaType(k) == sent {
			return k, true
		}
	}
	if i := strings.Index(sent, "/"); i > 0 {
		for k := range content {
			if mediaType(k) == sent[:i]+"/*" {
				return k, true
			}
		}
	}
	for k := range content {
		if mediaType(k) == "*/*" {
			return k, true
		}
	}
	return "", false
}

// jsonMedia returns the schema of the JSON media type of a response, when it declares one.
func jsonMedia(content map[string]any) (any, bool) {
	for _, k := range sortedKeys(content) {
		if isJSON(mediaType(k)) || mediaType(k) == "*/*" || mediaType(k) == "application/*" {
			entry, _ := content[k].(map[string]any)
			return entry["schema"], true
		}
	}
	return nil, false
}

// valueText shows a value in a message, cut to a readable length.
func valueText(v any) string {
	var s string
	switch t := v.(type) {
	case string:
		s = strconv.Quote(t)
	case nil:
		s = "null"
	case json.Number:
		s = t.String()
	default:
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			s = fmt.Sprint(v)
		} else {
			s = strings.TrimSpace(buf.String())
		}
	}
	if r := []rune(s); len(r) > 40 {
		s = string(r[:37]) + "..."
	}
	return s
}
