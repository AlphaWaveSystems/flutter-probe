package main

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// runLines runs the steps of a test body, written as ProbeScript lines, on one runner.
func runLines(t *testing.T, lines ...string) {
	t.Helper()
	prog, err := parser.ParseFile("test \"x\"\n  " + strings.Join(lines, "\n  ") + "\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(lines, "\n"))
	}
	e := runner.NewExecutor(nil, nil, nil, 30*time.Second, false)
	for _, st := range prog.Tests[0].Body {
		if err := e.RunStep(context.Background(), st); err != nil {
			t.Fatalf("the runner: %v\n%s", err, strings.Join(lines, "\n"))
		}
	}
}

// The save's pattern for an environment form is the runner's: each form in the table is run by the real runner, and the pattern matches
// exactly the forms the runner changed. The runner's pattern is not exported, so its behaviour is what is compared.
func TestEnvFormIsWhatTheRunnerExpands(t *testing.T) {
	srv := fakeServer(t)
	t.Setenv("A", "zz-env")
	t.Setenv("ZZ_EMPTY", "")
	for _, c := range []struct{ form, want string }{
		{"${A}", "zz-env"},
		{"${A:-}", "zz-env"},
		{"${A:-x y}", "zz-env"},
		{"${A:-x}y}", "zz-envy}"},
		{"${A:-${A}}", "zz-env}"},
		{"${ZZ_EMPTY:-x y}", "x y"},
		{"${ZZ_NOT_SET_ANYWHERE:-d}", "d"},
		{"${_a1:-}", ""},
		{"${1A}", "${1A}"},
		{"${1A:-x}", "${1A:-x}"},
		{"${A-b}", "${A-b}"},
		{"${A:b}", "${A:b}"},
		{"${A:+b}", "${A:+b}"},
		{"${A b}", "${A b}"},
		{"${}", "${}"},
		{"${:-x}", "${:-x}"},
		{"$A", "$A"},
		{"$ {A}", "$ {A}"},
		{"{A}", "{A}"},
	} {
		runLines(t, `call POST "`+srv.URL+`/x" with body `+probeString("pre "+c.form+" post"))
		if got := gotBody(); got != "pre "+c.want+" post" {
			t.Errorf("%s: the runner sent %q, want %q", c.form, got, "pre "+c.want+" post")
			continue
		}
		changed := c.want != c.form
		if envForm.MatchString(c.form) != changed {
			t.Errorf("%s: the runner changed it: %v, the save's pattern matches it: %v", c.form, changed, envForm.MatchString(c.form))
		}
		// What the runner changes is refused in a body and in a header; what it leaves alone is saved.
		_, bodyErr := buildCallStep(SaveStepInput{Method: "POST", URL: stepURL, Body: "pre " + c.form + " post"})
		_, headErr := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "X-Q", Value: c.form}}})
		if (bodyErr != nil) != changed || (headErr != nil) != changed {
			t.Errorf("%s: the runner changed it: %v, the body save said %v, the header save said %v", c.form, changed, bodyErr, headErr)
		}
	}
}

// A test file can give a variable any name (a quoted name after `as`), and the runner replaces <that name> wherever it is: so every <
// with a > after it is text some variable would fill, and none of it is saved. A < or a > that cannot be the two ends of a name is
// saved, and the runner sends it as typed whatever the variables are.
func TestAnyAnglePairIsOneTheRunnerCouldFill(t *testing.T) {
	srv := fakeServer(t)
	for _, c := range []struct{ name, text, want string }{
		{"name", "a <name> b", "a zz-var b"},
		{" b ", "a < b > c", "a zz-var c"},
		{"first name", "<first name>", "zz-var"},
		{"1", "<1>", "zz-var"},
		{"é", "x<é>", "xzz-var"},
		{`a href="x"`, `<a href="x">y</a>`, "zz-vary</a>"},
		{"/a", "y</a>", "yzz-var"},
		{"", "a <> b", "a zz-var b"},
		{"b\nc", "a <b\nc> d", "a zz-var d"},
		{"a.b-c", "<a.b-c>", "zz-var"},
		{"b > c", "a <b > c> d", "a zz-var d"},
	} {
		runLines(t, `store "zz-var" as `+probeString(c.name), `call POST "`+srv.URL+`/x" with body `+probeString(c.text))
		if got := gotBody(); got != c.want {
			t.Errorf("a variable named %q: the runner sent %q for %q, want %q", c.name, got, c.text, c.want)
		}
		if !varForm(c.text) {
			t.Errorf("%q is not seen as a form the runner fills", c.text)
		}
		if s, err := buildCallStep(SaveStepInput{Method: "POST", URL: stepURL, Body: c.text}); err == nil {
			t.Errorf("%q was saved: %v", c.text, s.Lines)
		} else if !strings.Contains(err.Error(), "fills in") {
			t.Errorf("%q: %v", c.text, err)
		}
		if s, err := buildCallStep(SaveStepInput{Method: "GET", URL: stepURL, Headers: []SendHeader{{Name: "X-A", Value: strings.ReplaceAll(c.text, "\n", " ")}}}); err == nil {
			t.Errorf("the header value %q was saved: %v", c.text, s.Lines)
		}
	}
	// No variable name can match these, so they are saved, and they run as typed with variables named after every piece of them.
	for _, text := range []string{"a < b", "a > b", "b > a < c", "> <", ">>a<<", "3 >= 2 and 1 <= 2"} {
		if varForm(text) {
			t.Errorf("%q is seen as a form the runner fills", text)
		}
		s, err := buildCallStep(SaveStepInput{Method: "POST", URL: stepURL, Body: text})
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		line := strings.ReplaceAll(s.Lines[len(s.Lines)-1], stepURL, srv.URL+"/x")
		runLines(t, `store "zz-var" as "a"`, `store "zz-var" as "b"`, `store "zz-var" as " b "`, `store "zz-var" as ""`, `store "zz-var" as "<"`, `store "zz-var" as ">"`, line)
		if got := gotBody(); got != text {
			t.Errorf("typed %q, the runner sent %q", text, got)
		}
	}
}

// requestHead runs one call step against a listener that reads raw bytes, and returns the request line and headers as they were sent.
func requestHead(t *testing.T, method, header, body string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		r := bufio.NewReader(c)
		var head strings.Builder
		for {
			l, err := r.ReadString('\n')
			head.WriteString(l)
			if err != nil || l == "\r\n" {
				break
			}
		}
		got <- head.String()
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
	}()
	line := "call " + method + ` "http://` + ln.Addr().String() + `/p" with header ` + probeString(header)
	if body != "" {
		line += " with body " + probeString(body)
	}
	runLines(t, line)
	select {
	case head := <-got:
		return head
	case <-time.After(6 * time.Second):
		t.Fatalf("no request for %s", line)
		return ""
	}
}

// A header the runner does not send as typed is not saved, and every other transport header is saved because the runner does send it
// as typed: each one is run by the real runner against a listener that reads the raw request, with and without a body.
func TestSaveStepRefusesHeadersTheRunnerDoesNotSend(t *testing.T) {
	for _, h := range []SendHeader{
		{Name: "Content-Length", Value: "999"},
		{Name: "Transfer-Encoding", Value: "chunked"},
		{Name: "Transfer-Encoding", Value: "gzip"},
		{Name: "Trailer", Value: "X-T"},
		{Name: "Host", Value: "other.example.test"},
		{Name: "Connection", Value: "close"},
		{Name: "Upgrade", Value: "h2c"},
		{Name: "TE", Value: "trailers"},
		{Name: "Keep-Alive", Value: "timeout=5"},
		{Name: "User-Agent", Value: "zz/1"},
		{Name: "Accept-Encoding", Value: "br"},
		{Name: "Content-Type", Value: "text/plain"},
		{Name: "X-Plain", Value: "v"},
	} {
		typed := strings.ToLower(h.Name + ": " + h.Value + "\r\n")
		sent := true
		for _, body := range []string{"", "abc"} {
			method := "GET"
			if body != "" {
				method = "POST"
			}
			head := strings.ToLower(requestHead(t, method, h.Name+": "+h.Value, body))
			if strings.Count(head, "\r\n"+typed) != 1 || strings.Count(head, "\r\n"+strings.ToLower(h.Name)+":") != 1 {
				sent = false
			}
		}
		for _, in := range []SaveStepInput{{Method: "GET", URL: stepURL, Headers: []SendHeader{h}}, {Method: "POST", URL: stepURL, Headers: []SendHeader{h}, Body: "abc"}} {
			s, err := buildCallStep(in)
			if sent && err != nil {
				t.Errorf("%s: the runner sends it as typed and the %s save said: %v", h.Name, in.Method, err)
			}
			if !sent && (err == nil || len(s.Lines) != 0 || !strings.Contains(err.Error(), "does not send") || strings.Contains(err.Error(), h.Value)) {
				t.Errorf("%s: %s: the runner does not send it as typed (%q) and the %s save gave %v, %v", h.Name, h.Value, typed, in.Method, s.Lines, err)
			}
		}
	}
}

// A body is sent as application/json unless a Content-Type header is saved with it, which is then the one sent.
func TestASavedContentTypeIsTheOneSent(t *testing.T) {
	if head := strings.ToLower(requestHead(t, "POST", "X-Plain: v", "abc")); !strings.Contains(head, "\r\ncontent-type: application/json\r\n") {
		t.Errorf("no application/json for a body alone:\n%s", head)
	}
	s, err := buildCallStep(SaveStepInput{Method: "POST", URL: stepURL, Headers: []SendHeader{{Name: "Content-Type", Value: "text/plain"}}, Body: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	c := stepOf(t, s)
	if len(c.Headers) != 1 {
		t.Fatalf("%v", c.Headers)
	}
	head := strings.ToLower(requestHead(t, "POST", c.Headers[0], c.Body))
	if !strings.Contains(head, "\r\ncontent-type: text/plain\r\n") || strings.Contains(head, "application/json") {
		t.Errorf("the saved Content-Type is not the one sent:\n%s", head)
	}
}

// A CRLF in the body is saved as one line break, and that is what the runner sends.
func TestSavedCRLFRunsAsOneLineBreak(t *testing.T) {
	srv := fakeServer(t)
	s, err := buildCallStep(SaveStepInput{Method: "POST", URL: "https://api.example.test/x", Body: "a\r\nb\r\n\r\nc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, got := runSaved(t, s, srv.URL); got != "a\nb\n\nc" {
		t.Errorf("the runner sent %q", got)
	}
}

// The reason for a body that cannot be saved reads as a sentence for every method without a body.
func TestNoBodyReasonHasTheRightArticle(t *testing.T) {
	for method, want := range map[string]string{"GET": "a GET request has no body to save", "HEAD": "a HEAD request has no body to save", "OPTIONS": "an OPTIONS request has no body to save", "options": "an OPTIONS request has no body to save"} {
		_, err := buildCallStep(SaveStepInput{Method: method, URL: stepURL, Body: "x"})
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", method, err, want)
		}
	}
}
