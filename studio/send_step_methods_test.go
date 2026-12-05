package main

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/httpcall"
)

// FP-291: the call step has a word for PATCH, HEAD and OPTIONS and a `with header` part, and Save as step now says them. A header under a credential name is
// never written with its value.

const stepURL = "https://a.example.test/v1/items/7"

func TestSaveStepWritesPatchHeadAndOptions(t *testing.T) {
	// PATCH with a body reads back as the same request.
	s, err := buildCallStep(SaveStepInput{Method: "patch", URL: stepURL, Body: `{"name":"new","n":2}`})
	if err != nil {
		t.Fatal(err)
	}
	c := stepOf(t, s)
	if c.Method != "PATCH" || c.URL != stepURL || c.Body != `{"name":"new","n":2}` || len(c.Headers) != 0 {
		t.Fatalf("%+v", c)
	}
	// HEAD and OPTIONS have no body; a body on them is refused with the method named.
	for _, m := range []string{"HEAD", "OPTIONS"} {
		s, err := buildCallStep(SaveStepInput{Method: m, URL: stepURL})
		if err != nil {
			t.Fatalf("%s: %v", m, err)
		}
		if c := stepOf(t, s); c.Method != m || c.URL != stepURL || c.Body != "" {
			t.Errorf("%s: %+v", m, c)
		}
		if _, err := buildCallStep(SaveStepInput{Method: m, URL: stepURL, Body: "x"}); err == nil || !strings.Contains(err.Error(), m) {
			t.Errorf("%s with a body: %v", m, err)
		}
	}
	// The methods the grammar has no word for are still refused, without repeating what was typed.
	_, err = buildCallStep(SaveStepInput{Method: "CONNECT", URL: stepURL})
	if err == nil || strings.Contains(err.Error(), "CONNECT") {
		t.Errorf("%v", err)
	}
}

func TestSaveStepWritesHeaders(t *testing.T) {
	s, err := buildCallStep(SaveStepInput{
		Method: "PATCH", URL: stepURL, Body: `{"a":1}`,
		Headers: []SendHeader{{Name: "Accept", Value: "application/json"}, {Name: "X-Request-Source", Value: "studio: send panel"}, {Name: "Accept-Language", Value: ""}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := stepOf(t, s)
	want := []string{"Accept: application/json", "X-Request-Source: studio: send panel", "Accept-Language: "}
	if c.Method != "PATCH" || c.Body != `{"a":1}` || strings.Join(c.Headers, "|") != strings.Join(want, "|") {
		t.Fatalf("%+v", c)
	}
	if len(s.Fill) != 0 || len(s.Lines) != 1 {
		t.Errorf("a step with plain headers has nothing to fill: %+v", s)
	}
	line := s.Lines[0]
	if !strings.Contains(line, ` with header "Accept: application/json" and header "X-Request-Source: studio: send panel" and header "Accept-Language: " with body `) {
		t.Errorf("the line says headers in the order typed, then the body: %s", line)
	}
	// Two headers of one name are both kept, in order.
	s, err = buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "X-Tag", Value: "a"}, {Name: "X-Tag", Value: "b"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := stepOf(t, s).Headers; strings.Join(got, "|") != "X-Tag: a|X-Tag: b" {
		t.Errorf("%v", got)
	}
}

// A credential header is a variable, never its value, and the whole value is the variable (the scheme word is part of what the variable holds).
func TestSaveStepNeverWritesACredentialHeaderValue(t *testing.T) {
	secrets := []string{"Zk9qLm2Xp7RtQw", "sk-live-abc123def456", "hunter2-Xk9pq"}
	for _, sec := range secrets {
		for _, h := range []SendHeader{
			{Name: "Authorization", Value: "Bearer " + sec},
			{Name: "authorization", Value: "Basic " + sec},
			{Name: "Proxy-Authorization", Value: sec},
			{Name: "Cookie", Value: "session=" + sec + "; theme=dark"},
			{Name: "X-Api-Key", Value: sec},
			{Name: "X-Auth-Token", Value: sec},
		} {
			s, err := buildCallStep(SaveStepInput{Method: "PATCH", URL: stepURL, Body: "{}", Headers: []SendHeader{{Name: "Accept", Value: "application/json"}, h}})
			if err != nil {
				t.Fatalf("%s: %v", h.Name, err)
			}
			all := strings.Join(s.Lines, "\n") + "\n" + strings.Join(s.Fill, ",")
			if strings.Contains(all, sec) || strings.Contains(strings.ToLower(all), "bearer") || strings.Contains(strings.ToLower(all), "basic ") {
				t.Errorf("%s: the value or its scheme is in the step:\n%s", h.Name, all)
			}
			c := stepOf(t, s)
			if len(c.Headers) != 2 || c.Headers[0] != "Accept: application/json" {
				t.Fatalf("%s: %v", h.Name, c.Headers)
			}
			name := strings.ToUpper(strings.ReplaceAll(h.Name, "-", "_"))
			if c.Headers[1] != h.Name+": ${"+savedPrefix+name+"}" {
				t.Errorf("%s: written as %q", h.Name, c.Headers[1])
			}
			if len(s.Fill) != 1 || s.Fill[0] != savedPrefix+name {
				t.Errorf("%s: fill %v", h.Name, s.Fill)
			}
			if !strings.HasPrefix(s.Lines[0], "# set before running probe test: "+savedPrefix+name) {
				t.Errorf("%s: the comment does not name the variable: %q", h.Name, s.Lines[0])
			}
		}
	}
	// A neutral header that carries a credential-looking token, an email address or a card number has that part replaced and the rest kept.
	s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{
		{Name: "X-Note", Value: "from jane.doe@example.com"},
		{Name: "X-Ref", Value: "see 4111 1111 1111 1111 now"},
		{Name: "X-Trace", Value: "run Zk9qLm2Xp7RtQw9fA"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(s.Lines, "\n")
	for _, bad := range []string{"jane.doe", "4111", "Zk9qLm2Xp7RtQw9fA"} {
		if strings.Contains(all, bad) {
			t.Errorf("%q is in the step: %s", bad, all)
		}
	}
	c := stepOf(t, s)
	if len(c.Headers) != 3 || !strings.HasPrefix(c.Headers[0], "X-Note: from ${") || !strings.HasPrefix(c.Headers[1], "X-Ref: see ${") || !strings.HasSuffix(c.Headers[1], "} now") {
		t.Errorf("%v", c.Headers)
	}
}

// What a header cannot say exactly is not saved, and the reason has nothing typed in it.
func TestSaveStepRefusesWhatAHeaderCannotSay(t *testing.T) {
	typed := "tok-valueXYZ9"
	var many []SendHeader
	for i := 0; i <= httpcall.MaxHeaders; i++ {
		many = append(many, SendHeader{Name: "X-H" + strings.Repeat("a", i%7), Value: "v"})
	}
	for name, h := range map[string][]SendHeader{
		"no name":                  {{Name: " ", Value: "x"}},
		"a name with a space":      {{Name: "X Bad", Value: "x"}},
		"a name with a colon":      {{Name: "X:Bad", Value: "x"}},
		"a name that is a token":   {{Name: "9f86d081884c7d659a2feaa0c55ad015", Value: "x"}},
		"a name that is an email":  {{Name: "jane@example.com", Value: "x"}},
		"a line break in a value":  {{Name: "X-A", Value: "a\nb"}},
		"a CRLF in a value":        {{Name: "X-A", Value: "a\r\nX-B: c"}},
		"a tab in a value":         {{Name: "X-A", Value: "a\tb"}},
		"a NUL in a value":         {{Name: "X-A", Value: "a\x00b"}},
		"a hidden character":       {{Name: "X-A", Value: "a\u202eb"}},
		"a ${NAME} in a value":     {{Name: "X-A", Value: "${HOME}"}},
		"a <name> in a value":      {{Name: "X-A", Value: "<random.email>"}},
		"a ${NAME} in the auth":    {{Name: "Authorization", Value: "Bearer ${TOKEN}"}},
		"a <name> in a name":       {{Name: "X-<a>", Value: "x"}},
		"too many headers":         many,
		"a credential in the name": {{Name: typed + "A1", Value: "x"}},
	} {
		s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: h})
		if err == nil || len(s.Lines) != 0 {
			t.Errorf("%s: saved %+v", name, s)
			continue
		}
		if strings.Contains(err.Error(), typed) || strings.Contains(err.Error(), "HOME") && name != "a ${NAME} in a value" {
			t.Errorf("%s: the reason repeats what was typed: %v", name, err)
		}
	}
}

// Planted secrets, in every header position and on every method, are never in the step, the names to fill or an error.
func TestSaveStepNeverHoldsASecretPlantedInAHeader(t *testing.T) {
	for _, secret := range plantedSecrets {
		for _, method := range []string{"GET", "POST", "PATCH", "HEAD", "OPTIONS", "DELETE", "PUT"} {
			for pos, h := range []SendHeader{
				{Name: "Authorization", Value: "Bearer " + secret},
				{Name: "Cookie", Value: "a=1; sid=" + secret},
				{Name: "X-Api-Key", Value: secret},
				{Name: "X-Neutral", Value: secret},
				{Name: "X-Neutral", Value: "before " + secret + " after"},
				{Name: "X-Neutral", Value: "token=" + secret},
				{Name: secret, Value: "x"},
				{Name: "X-" + secret, Value: "x"},
			} {
				in := SaveStepInput{Method: method, URL: stepURL, Headers: []SendHeader{h}}
				if bodyMethods[method] {
					in.Body = "{}"
				}
				s, err := buildCallStep(in)
				var all string
				if err != nil {
					all = err.Error()
				} else {
					all = strings.Join(s.Lines, "\n") + "\n" + strings.Join(s.Fill, ",")
					stepOf(t, s) // it reads back
				}
				low := strings.ToLower(all)
				if strings.Contains(low, strings.ToLower(secret)) || strings.Contains(low, strings.ToLower(strings.TrimRight(secret, "="))) {
					t.Errorf("%s, header position %d: the planted secret %q is in the step or the error:\n%s", method, pos, secret, all)
				}
				if d := digitsOf(secret); len(d) >= 13 && strings.Trim(secret, "0123456789 -/_.") == "" && strings.Contains(digitsOf(all), d) {
					t.Errorf("%s, header position %d: the digits of %q are in the step:\n%s", method, pos, secret, all)
				}
			}
		}
	}
}

// The read-back compares the headers: a line that says other headers than were meant is not accepted.
func TestVerifyCallComparesHeaders(t *testing.T) {
	line := `call GET "https://a.example.test/x" with header "A: 1" and header "B: 2"`
	if err := verifyCall(line, "GET", "https://a.example.test/x", []string{"A: 1", "B: 2"}, ""); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"fewer": {"A: 1"}, "more": {"A: 1", "B: 2", "C: 3"}, "other value": {"A: 1", "B: 3"}, "other order": {"B: 2", "A: 1"}, "none": nil,
	} {
		if err := verifyCall(line, "GET", "https://a.example.test/x", want, ""); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
