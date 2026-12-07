package main

import (
	"net/url"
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
	// Accept and Accept-Language are structural and say nothing; the custom header is named in the note, and its value is not repeated in it.
	if len(s.Fill) != 0 || len(s.Lines) != 2 || strings.Join(s.Typed, ",") != "X-Request-Source" {
		t.Errorf("a custom header is named in the note, a structural one is not: %+v", s)
	}
	if !strings.HasPrefix(s.Lines[0], "# check before you save the file:") || !strings.HasSuffix(s.Lines[0], ": X-Request-Source") || strings.Contains(s.Lines[0], "send panel") {
		t.Errorf("the note: %q", s.Lines[0])
	}
	line := s.Lines[len(s.Lines)-1]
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
	if strings.Join(s.Typed, ",") != "X-Tag" { // named once
		t.Errorf("typed %v", s.Typed)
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
			if !strings.HasPrefix(s.Lines[0], "# set before running probe test: "+savedPrefix+name) || len(s.Typed) != 0 {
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
		"a default in a value":     {{Name: "X-Q", Value: "${HOME:-fallback}"}},
		"an empty default":         {{Name: "X-Q", Value: "a ${HOME:-} b"}},
		"a default with spaces":    {{Name: "X-Q", Value: "${HOME:-x y}"}},
		"a default in the auth":    {{Name: "Authorization", Value: "Bearer ${TOKEN:-none}"}},
		"a spaced <name>":          {{Name: "X-A", Value: "a < b > c"}},
		"a tag in a value":         {{Name: "X-A", Value: `<a href="x">`}},
		"a Content-Length":         {{Name: "Content-Length", Value: "3"}},
		"a transfer-encoding":      {{Name: " transfer-encoding ", Value: "chunked"}},
		"a Trailer":                {{Name: "TRAILER", Value: "X-T"}},
		"a <name> in a name":       {{Name: "X-<a>", Value: "x"}},
		"too many headers":         many,
		"a credential in the name": {{Name: typed + "A1", Value: "x"}},
	} {
		s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: h})
		if err == nil || len(s.Lines) != 0 {
			t.Errorf("%s: saved %+v", name, s)
			continue
		}
		if strings.Contains(err.Error(), typed) || strings.Contains(err.Error(), "HOME") || strings.Contains(err.Error(), "fallback") {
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

// An address inside a header value is written by the rule of the address box: every query value is a placeholder, the fragment is dropped, and a user
// name or password is refused. A Referer is the usual case; a custom header can hold one too.
func TestSaveStepWritesAnAddressInAHeaderByTheRuleOfTheAddressBox(t *testing.T) {
	save := func(headers ...SendHeader) (SavedStep, error) {
		return buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: headers})
	}
	// The case the reviews found: a secret with no digit in a query value of a Referer.
	s, err := save(SendHeader{Name: "Referer", Value: "https://a.example/reset?code=OnlyLettersSecret"})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(s.Lines, "\n")
	if strings.Contains(all, "OnlyLettersSecret") {
		t.Fatalf("the secret is in the step:\n%s", all)
	}
	if got := stepOf(t, s).Headers; len(got) != 1 || got[0] != "Referer: https://a.example/reset?code=${PROBE_SAVED_CODE}" {
		t.Errorf("%v", got)
	}
	if len(s.Typed) != 0 || len(s.Fill) != 1 || s.Fill[0] != "PROBE_SAVED_CODE" {
		t.Errorf("an address alone is not a value written as typed: %+v", s)
	}
	// Several query values and a fragment: every value is a placeholder, the fragment is gone, the names stay.
	s, err = save(SendHeader{Name: "Referer", Value: "https://A.example:8443/p/q?a=1&b=two&c=Three#frag-secretWord"})
	if err != nil {
		t.Fatal(err)
	}
	if got := stepOf(t, s).Headers[0]; got != "Referer: https://A.example:8443/p/q?a=${PROBE_SAVED_A}&b=${PROBE_SAVED_B}&c=${PROBE_SAVED_C}" {
		t.Errorf("%q", got)
	}
	if strings.Contains(strings.Join(s.Lines, "\n"), "secretWord") {
		t.Error("the fragment is in the step")
	}
	// An address among other text, and two addresses: each by the same rule, and the text around them is written as typed (and named in the note).
	s, err = save(SendHeader{Name: "X-Origin-Trail", Value: "from https://a.example/x?k=Vvvvv then https://b.example/y?m=Wwwww done"})
	if err != nil {
		t.Fatal(err)
	}
	if got := stepOf(t, s).Headers[0]; got != "X-Origin-Trail: from https://a.example/x?k=${PROBE_SAVED_K} then https://b.example/y?m=${PROBE_SAVED_M} done" {
		t.Errorf("%q", got)
	}
	if strings.Join(s.Typed, ",") != "X-Origin-Trail" {
		t.Errorf("text around an address is written as typed: %v", s.Typed)
	}
	// A host with letters and digits is not a credential: an address is read by the address-box rule (query values and path), not word by word.
	s, err = save(SendHeader{Name: "Referer", Value: "https://abc123def456.example.test/page"}, SendHeader{Name: "Accept-Language", Value: "de-DE,de;q=0.9,en;q=0.8"})
	if err != nil || len(s.Typed) != 0 || stepOf(t, s).Headers[0] != "Referer: https://abc123def456.example.test/page" || stepOf(t, s).Headers[1] != "Accept-Language: de-DE,de;q=0.9,en;q=0.8" {
		t.Errorf("%v %+v", err, s)
	}
	// An Origin has no query: it is written, and says nothing.
	s, err = save(SendHeader{Name: "Origin", Value: "https://a.example"})
	if err != nil || len(s.Typed) != 0 || stepOf(t, s).Headers[0] != "Origin: https://a.example" {
		t.Errorf("%v %+v", err, s)
	}
	// A user name or password in an address of a header stops the save, and the reason repeats neither.
	for _, v := range []string{"https://bob:Hunter2pw@a.example/x", "https://tokenOnlyUser@a.example/x", "see https://bob:Hunter2pw@a.example/x"} {
		s, err := save(SendHeader{Name: "Referer", Value: v})
		if err == nil || len(s.Lines) != 0 || strings.Contains(err.Error(), "Hunter2pw") || strings.Contains(err.Error(), "bob") || strings.Contains(err.Error(), "tokenOnlyUser") {
			t.Errorf("%q: %v %+v", v, err, s)
		}
	}
}

// A header value the save cannot classify is never written silently: the step carries a note that names the header (and never repeats the value), and
// the result names it for the status line. The standard headers whose values are structural say nothing.
func TestSaveStepNamesTheHeadersItWroteAsTyped(t *testing.T) {
	s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "X-Trace", Value: "OnlyLettersSecret"}, {Name: "x-batch-note", Value: "another"}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.Typed, ",") != "X-Trace,x-batch-note" || len(s.Lines) != 2 {
		t.Fatalf("%+v", s)
	}
	if note := s.Lines[0]; !strings.HasPrefix(note, "# check before you save the file:") || !strings.HasSuffix(note, ": X-Trace, x-batch-note") || strings.Contains(note, "OnlyLettersSecret") || strings.Contains(note, "another") {
		t.Errorf("the note: %q", note)
	}
	if got := stepOf(t, s).Headers; len(got) != 2 || got[0] != "X-Trace: OnlyLettersSecret" { // written as typed, said so
		t.Errorf("%v", got)
	}
	// The structural headers, in any case, say nothing; neither does an empty value or a credential header (a placeholder).
	for _, h := range []SendHeader{
		{Name: "Accept", Value: "application/json"}, {Name: "accept-language", Value: "de-DE,de;q=0.9"}, {Name: "Accept-Encoding", Value: "gzip"},
		{Name: "Content-Type", Value: "application/json; charset=utf-8"}, {Name: "Cache-Control", Value: "no-cache"}, {Name: "User-Agent", Value: "probe-test/1"},
		{Name: "If-None-Match", Value: `"abc"`}, {Name: "X-Requested-With", Value: "XMLHttpRequest"}, {Name: "X-Trace", Value: ""},
		{Name: "Authorization", Value: "Bearer OnlyLettersSecret"}, {Name: "Cookie", Value: "a=b"},
	} {
		s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{h}})
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		if len(s.Typed) != 0 {
			t.Errorf("%s: named as written as typed: %v", h.Name, s.Typed)
		}
		for _, l := range s.Lines[:len(s.Lines)-1] {
			if strings.Contains(l, "check before you save the file") {
				t.Errorf("%s: a note: %q", h.Name, l)
			}
		}
	}
}

// Secrets of every shape (with a digit and a letter, letters only, digits only, short) in every header position. A credential header and an address in a
// header never carry one. A custom header carries what the save cannot recognise only when the step says so, naming the header and not the value. A
// structural header is the one position that can pass silently, by the list (see structuralHeaders), and is not in this sweep.
func TestSaveStepSweepOfSecretShapesInHeaders(t *testing.T) {
	shapes := append([]string{"OnlyLettersSecret", "20481", "123456789012", "ab1", "Zq", "x"}, plantedSecrets...)
	// leaks says whether the written value of the header holds the secret as typed, looked at where it was put (a short secret such as "x" is
	// in every address, so the whole step is not searched).
	type position struct {
		name   string
		header func(secret string) SendHeader
		leaks  func(value, secret string) bool
		silent bool // the step must not hold the secret at all; false: it may, when the note names the header
		strong bool // only for a secret with a recognisable shape (an address path is written by the address-box rule)
	}
	notPlaceholder := func(value, _ string) bool { return !strings.HasPrefix(value, "${"+savedPrefix) }
	query := func(key string) func(string, string) bool {
		return func(value, secret string) bool {
			e := url.QueryEscape(secret)
			return strings.Contains(value, key+"="+e+"&") || strings.HasSuffix(value, key+"="+e)
		}
	}
	positions := []position{
		{"credential header", func(s string) SendHeader { return SendHeader{Name: "Authorization", Value: "Bearer " + s} }, notPlaceholder, true, false},
		{"cookie", func(s string) SendHeader { return SendHeader{Name: "Cookie", Value: "sid=" + s} }, notPlaceholder, true, false},
		{"api key", func(s string) SendHeader { return SendHeader{Name: "X-Api-Key", Value: s} }, notPlaceholder, true, false},
		{"referer query value", func(s string) SendHeader {
			return SendHeader{Name: "Referer", Value: "https://a.example/p?code=" + url.QueryEscape(s)}
		}, query("code"), true, false},
		{"custom header query", func(s string) SendHeader {
			return SendHeader{Name: "X-Came-From", Value: "https://a.example/p?k=" + url.QueryEscape(s) + "&z=1"}
		}, query("k"), true, false},
		{"referer path segment", func(s string) SendHeader {
			return SendHeader{Name: "Referer", Value: "https://a.example/" + url.PathEscape(s) + "/x"}
		}, func(v, sec string) bool { return strings.Contains(v, "/"+url.PathEscape(sec)+"/") }, true, true},
		{"custom header value", func(s string) SendHeader { return SendHeader{Name: "X-Trace", Value: s} },
			func(v, sec string) bool { return v == sec }, false, false},
		{"custom header, words around", func(s string) SendHeader { return SendHeader{Name: "X-Trace", Value: "before " + s + " after"} },
			func(v, sec string) bool { return strings.Contains(v, " "+sec+" ") }, false, false},
	}
	for _, shape := range shapes {
		for _, pos := range positions {
			if pos.strong {
				if _, ok := strongShape(shape); !ok {
					continue // a path segment is written by the address-box rule: only a shape that rule recognises is tested here
				}
			}
			h := pos.header(shape)
			s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{h}})
			if err != nil {
				if len(shape) > 3 && strings.Contains(strings.ToLower(err.Error()), strings.ToLower(shape)) {
					t.Errorf("%s, shape %q: the error repeats the secret: %v", pos.name, shape, err)
				}
				continue // refused: nothing was written
			}
			c := stepOf(t, s) // reads back
			if len(c.Headers) != 1 {
				t.Fatalf("%s, shape %q: %v", pos.name, shape, c.Headers)
			}
			value := strings.TrimPrefix(c.Headers[0], h.Name+": ")
			notes := strings.Join(s.Lines[:len(s.Lines)-1], "\n")
			if len(shape) > 3 && strings.Contains(strings.ToLower(notes), strings.ToLower(shape)) {
				t.Errorf("%s, shape %q: a note repeats the value:\n%s", pos.name, shape, notes)
			}
			held := pos.leaks(value, shape)
			if pos.silent && held {
				t.Errorf("%s, shape %q: the secret is in the step: %s", pos.name, shape, c.Headers[0])
			}
			if !pos.silent && held && !(len(s.Typed) == 1 && s.Typed[0] == h.Name && strings.Contains(notes, ": "+h.Name)) {
				t.Errorf("%s, shape %q: the step holds the value as typed with no note naming the header:\n%s", pos.name, shape, strings.Join(s.Lines, "\n"))
			}
		}
	}
}

// strongShape says whether the address-box rule recognises s in a path segment (it has a letter and a digit and eight characters or more, is an email,
// or is a card number).
func strongShape(s string) (string, bool) {
	var ph placeholders
	u, _, _, err := splitTarget("https://a.example/" + url.PathEscape(s) + "/x")
	if err != nil {
		return "", false
	}
	out, err := safeURL(u, &ph)
	return out, err == nil && len(ph.order) > 0
}

// A structural header is silent only when its value looks like what the header holds. These three were written with no note by the first version.
func TestSaveStepStructuralHeadersAreSilentOnlyForStructuralValues(t *testing.T) {
	long := "probe/1 " + strings.Repeat("a", 4200)
	for name, h := range map[string]SendHeader{
		"a user agent with a long word":    {Name: "User-Agent", Value: "MyApp/2.1 QWERTYUIOPASDFGHJKLMNOP"},
		"a cache control with a number":    {Name: "Cache-Control", Value: "no-cache, 7364829105647382910"},
		"a 4200 character user agent":      {Name: "User-Agent", Value: long},
		"an accept with a long word":       {Name: "Accept", Value: "application/json, OnlyLettersSecretXYZ"},
		"many short words, 300 characters": {Name: "Accept", Value: strings.Repeat("ab, ", 75)},
		"five 16 letter words":             {Name: "User-Agent", Value: "aaaaaaaaaaaaaaaa,bbbbbbbbbbbbbbbb,cccccccccccccccc,dddddddddddddddd,eeeeeeeeeeeeeeee"},
		"two 16 letter words around a /":   {Name: "User-Agent", Value: "QWERTYUIOPASDFGH/JKLMNOPQRSTUVWXY"},
		"a build id":                       {Name: "User-Agent", Value: "Dalvik/2.1.0 (Linux; U; Android 14; Pixel 8 Build/UQ1A.240205.004)"},
		"a 201 character content type":     {Name: "Content-Type", Value: "text/" + strings.Repeat("a", 200)},
		"a language with a digit run":      {Name: "Accept-Language", Value: "de-DE, 12345678901"},
		"an if-none-match with a secret":   {Name: "If-None-Match", Value: `"abc" qwertyuiopasdfghjklzxcvb`},
	} {
		s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{h}})
		if err != nil {
			t.Errorf("%s: refused: %v", name, err)
			continue
		}
		if len(s.Typed) != 1 || s.Typed[0] != h.Name || len(s.Lines) < 2 || !strings.Contains(strings.Join(s.Lines[:len(s.Lines)-1], "\n"), "there: "+h.Name) {
			t.Errorf("%s: not named: %+v", name, s.Typed)
		}
		for _, l := range s.Lines[:len(s.Lines)-1] {
			if strings.Contains(l, "QWERTYUIOP") || strings.Contains(l, "7364829105647382910") || strings.Contains(l, "aaaaaaaa") {
				t.Errorf("%s: a note repeats the value: %q", name, l)
			}
		}
	}
	// What a real value of these headers looks like stays silent.
	for _, h := range []SendHeader{
		{Name: "User-Agent", Value: "probe-test/1.2.3"}, {Name: "User-Agent", Value: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36"},
		{Name: "User-Agent", Value: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"},
		{Name: "User-Agent", Value: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"},
		{Name: "User-Agent", Value: "okhttp/4.12.0"},
		{Name: "Cache-Control", Value: "no-cache, max-age=3600, must-revalidate"}, {Name: "Accept", Value: "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8"},
		{Name: "Accept-Language", Value: "de-DE,de;q=0.9,en-US;q=0.8"}, {Name: "If-None-Match", Value: `"abc"`},
		{Name: "Content-Type", Value: "multipart/form-data; boundary=----abc"}, {Name: "Accept-Encoding", Value: "gzip, deflate, br"},
	} {
		s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{h}})
		if err != nil || len(s.Typed) != 0 {
			t.Errorf("%s %q: err %v, named %v", h.Name, h.Value, err, s.Typed)
		}
	}
}

// Text that looks like a user name and password in front of a host is refused whatever its spelling, not saved with a note. An email-like value with no
// colon in front of the @ is not that.
func TestSaveStepRefusesUserinfoShapedTextInAHeader(t *testing.T) {
	for _, v := range []string{
		"//user:pass@host/x", "user:pass@localhost", "https:user:pass@host/x", "https://user name:pass@host", "see user:OnlyLetters@host",
		"ftp://bob:OnlyLetters@host/x", "HTTPS://bob:OnlyLetters@host/x", "a:b@c",
	} {
		s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "X-Where", Value: v}}})
		if err == nil || len(s.Lines) != 0 {
			t.Errorf("%q: saved %+v", v, s)
			continue
		}
		if strings.Contains(err.Error(), "OnlyLetters") || strings.Contains(err.Error(), "bob") || strings.Contains(err.Error(), "user") && !strings.Contains(err.Error(), "user name and password") && !strings.Contains(err.Error(), "user name or password") {
			t.Errorf("%q: the reason repeats the text: %v", v, err)
		}
	}
	s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "Accept", Value: "a@b"}, {Name: "X-Who", Value: "a@b"}, {Name: "From", Value: "jane.doe@example.com"}}})
	if err != nil {
		t.Fatal(err)
	}
	// `a@b` has no domain dot, so it is not an email address and is written as typed: silently in a structural header (it is short, like the words such a
	// header holds), with the note in a custom one. An email address in From is a placeholder and needs no note.
	if strings.Join(s.Typed, ",") != "X-Who" || strings.Contains(strings.Join(s.Lines, "\n"), "jane.doe") {
		t.Errorf("%+v", s)
	}
}

// The documented limit of the structural list: what passes without a note, so the docs and the code say the same sentence. A base64 string of 12 characters
// (`user:pass`) in a User-Agent is one word of 16 characters or fewer with no other long word.
func TestSaveStepStructuralListKnownLimit(t *testing.T) {
	for _, v := range []string{"dXNlcjpwYXNz", "abcdefghijklmnop", "probe/1 ABCDEFGHIJKL", "123456 654321"} {
		s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "User-Agent", Value: v}}})
		if err != nil || len(s.Typed) != 0 {
			t.Errorf("%q: the documented limit says this passes without a note: err %v, named %v", v, err, s.Typed)
		}
	}
	for _, v := range []string{"abcdefghijklmnopq", "1234567", "probe/1 ABCDEFGHIJKL MNOPQRSTUVWXYZ"} { // 17 characters, 7 digits, long words over 24 characters in all
		s, _ := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "User-Agent", Value: v}}})
		if len(s.Typed) != 1 {
			t.Errorf("%q: the documented limit says this gets the note: %v", v, s.Typed)
		}
	}
}
