package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// A WebView reached through the app's agent (probe.webview): the session on top is the one the Android route uses, so these tests check the part that is new,
// the driver: what it sends, how it reads the answers, how it turns the agent's errors into step errors, and that the checks of the shared session hold for it too.

// fakeAppAgent answers probe.webview from a handler and records every call's params as JSON.
type fakeAppAgent struct {
	calls   []string
	handler func(params map[string]any) (json.RawMessage, error)
}

func (f *fakeAppAgent) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if method != probelink.MethodWebView {
		return nil, fmt.Errorf("unexpected method %q", method)
	}
	b, _ := json.Marshal(params)
	f.calls = append(f.calls, string(b))
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return f.handler(m)
}

func agentValue(v any) json.RawMessage { b, _ := json.Marshal(map[string]any{"value": v}); return b }

func agentPages(titles ...string) json.RawMessage {
	var p []map[string]any
	for i, t := range titles {
		p = append(p, map[string]any{"index": i, "title": t, "url": "https://example.test/" + strings.ToLower(strings.ReplaceAll(t, " ", "-"))})
	}
	b, _ := json.Marshal(map[string]any{"pages": p})
	return b
}

func agentIdent(s string) string { return s }

func agentOpen(t *testing.T, f *fakeAppAgent, page string) *WebViewSession {
	t.Helper()
	s, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Page: page, Redact: agentIdent})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return s
}

// agentOnePage is an agent with one WebView titled "Checkout" whose lookups are answered by find.
func agentOnePage(find func(args map[string]any) any) *fakeAppAgent {
	return &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) {
		if p["op"] == "pages" {
			return agentPages("Checkout"), nil
		}
		switch p["fn"] {
		case "find":
			return agentValue(find(p["args"].(map[string]any))), nil
		case "click":
			return agentValue(map[string]any{"clicked": true}), nil
		case "insert":
			return agentValue(map[string]any{"inserted": true}), nil
		}
		return nil, fmt.Errorf("unexpected call %v", p)
	}}
}

func agentVisible(tag string) func(map[string]any) any {
	return func(args map[string]any) any {
		return map[string]any{"count": 1, "visible": true, "focused": args["mode"] == "focus", "tag": tag, "inputType": "text", "x": 66.5, "y": 402.0, "w": 100.0, "h": 30.0,
			"vw": 402.0, "vh": 592.0, "text": "Pay now", "textLength": 7}
	}
}

func TestAgentWebViewOpenPicksThePageLikeTheAndroidRoute(t *testing.T) {
	multi := func(titles ...string) *fakeAppAgent {
		return &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) { return agentPages(titles...), nil }}
	}
	// the only page
	s := agentOpen(t, multi("Checkout"), "")
	if s.Title() != "Checkout" {
		t.Errorf("title = %q", s.Title())
	}
	// several: one is named by a part of its title or address, in any case, and the calls then carry its index
	f := agentOnePage(agentVisible("button"))
	f.handler = func(p map[string]any) (json.RawMessage, error) {
		if p["op"] == "pages" {
			return agentPages("Checkout", "Help centre", "Terms"), nil
		}
		return agentValue(agentVisible("button")(p["args"].(map[string]any))), nil
	}
	s = agentOpen(t, f, "help")
	if s.Title() != "Help centre" {
		t.Errorf("title = %q", s.Title())
	}
	if _, err := s.Find(context.Background(), Text("Pay")); err != nil {
		t.Fatal(err)
	}
	if last := f.calls[len(f.calls)-1]; !strings.Contains(last, `"page":1`) {
		t.Errorf("the lookup did not name page 1: %s", last)
	}
	// by address
	if s = agentOpen(t, f, "EXAMPLE.TEST/terms"); s.Title() != "Terms" {
		t.Errorf("by address: %q", s.Title())
	}
	for _, c := range []struct {
		name  string
		agent *fakeAppAgent
		page  string
		kind  string
		text  string
	}{
		{"no WebView on screen", multi(), "", "no webview", "No WebView page is open"},
		{"several and none named", multi("A", "B"), "", "several pages", "Found 2 WebView pages"},
		{"a name that matches none", multi("A", "B"), "zzz", "no match", `No WebView page matches "zzz"`},
		{"a name that matches several", multi("Pay one", "Pay two"), "pay", "several pages", `"pay" matches 2 WebView pages`},
	} {
		_, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: c.agent.call, Page: c.page, Redact: agentIdent})
		var we *WebViewError
		if !errors.As(err, &we) || we.Kind != c.kind || !strings.Contains(we.Message, c.text) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestAgentWebViewOpenRefusesALyingList(t *testing.T) {
	long := make([]map[string]any, maxAgentPages+1)
	for i := range long {
		long[i] = map[string]any{"index": i, "title": "t", "url": "u"}
	}
	tooMany, _ := json.Marshal(map[string]any{"pages": long})
	for name, raw := range map[string]json.RawMessage{
		"an index out of order":   json.RawMessage(`{"pages":[{"index":1,"title":"A","url":"u"}]}`),
		"too many pages":          tooMany,
		"not JSON":                json.RawMessage(`nope`),
		"pages of the wrong type": json.RawMessage(`{"pages":"x"}`),
	} {
		f := &fakeAppAgent{handler: func(map[string]any) (json.RawMessage, error) { return raw, nil }}
		_, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Redact: agentIdent})
		var we *WebViewError
		if !errors.As(err, &we) || we.Kind != "page error" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Redact: agentIdent}); err == nil {
		t.Error("no agent client was accepted")
	}
	if _, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: (&fakeAppAgent{}).call}); err == nil {
		t.Error("no Redact was accepted")
	}
}

func TestAgentWebViewTapLooksUpThenClicksAtThePointTheLookupGave(t *testing.T) {
	f := agentOnePage(agentVisible("button"))
	s := agentOpen(t, f, "")
	if err := s.Tap(context.Background(), Text("Pay now")); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"op":"pages"}`,
		`{"args":{"kind":"text","maxText":80,"mode":"find","query":"Pay now"},"fn":"find","op":"call","page":0}`,
		`{"args":{"x":66.5,"y":402},"fn":"click","op":"call","page":0}`,
	}
	if strings.Join(f.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(f.calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestAgentWebViewTapSaysWhenNothingWasHit(t *testing.T) {
	f := agentOnePage(agentVisible("button"))
	inner := f.handler
	f.handler = func(p map[string]any) (json.RawMessage, error) {
		if p["fn"] == "click" {
			return agentValue(map[string]any{"clicked": false}), nil
		}
		return inner(p)
	}
	err := agentOpen(t, f, "").Tap(context.Background(), Text("Pay now"))
	var we *WebViewError
	if !errors.As(err, &we) || we.Kind != "page error" || !strings.Contains(we.Message, "no element at the point") {
		t.Errorf("err = %v", err)
	}
}

func TestAgentWebViewTypeFindsThenFocusesThenInserts(t *testing.T) {
	f := agentOnePage(func(args map[string]any) any {
		v := agentVisible("input")(args).(map[string]any)
		v["inputType"] = "text"
		return v
	})
	s := agentOpen(t, f, "")
	if err := s.Type(context.Background(), CSS("#message"), "hello zq-secret"); err != nil {
		t.Fatal(err)
	}
	var fns []string
	for _, c := range f.calls[1:] {
		var m map[string]any
		_ = json.Unmarshal([]byte(c), &m)
		fn := m["fn"].(string)
		if fn == "find" {
			fn += ":" + m["args"].(map[string]any)["mode"].(string)
		}
		fns = append(fns, fn)
	}
	if strings.Join(fns, ",") != "find:find,find:focus,insert" {
		t.Errorf("order = %v", fns)
	}
	if last := f.calls[len(f.calls)-1]; last != `{"args":{"text":"hello zq-secret"},"fn":"insert","op":"call","page":0}` {
		t.Errorf("insert call = %s", last)
	}
}

func TestAgentWebViewTypeRefusesWhatCannotTakeTextBeforeFocusingOrInserting(t *testing.T) {
	for name, c := range map[string]struct {
		reply map[string]any
		why   string
	}{
		"a disabled input":  {map[string]any{"tag": "input", "inputType": "text", "disabled": true}, "disabled"},
		"a read-only input": {map[string]any{"tag": "input", "inputType": "text", "readOnly": true}, "read-only"},
		"a checkbox":        {map[string]any{"tag": "input", "inputType": "checkbox"}, `an input of type "checkbox"`},
		"a button":          {map[string]any{"tag": "button"}, "not a text field: button"},
	} {
		f := agentOnePage(func(args map[string]any) any {
			v := agentVisible("")(args).(map[string]any)
			for k, x := range c.reply {
				v[k] = x
			}
			return v
		})
		err := agentOpen(t, f, "").Type(context.Background(), CSS("#x"), "text")
		var we *WebViewError
		if !errors.As(err, &we) || we.Kind != "not editable" || !strings.Contains(we.Message, c.why) {
			t.Errorf("%s: %v", name, err)
		}
		for _, call := range f.calls {
			if strings.Contains(call, `"mode":"focus"`) || strings.Contains(call, `"fn":"insert"`) {
				t.Errorf("%s: a refused element was focused or typed into: %s", name, call)
			}
		}
	}
}

func TestAgentWebViewTypeStopsWhenTheElementDoesNotTakeTheFocus(t *testing.T) {
	f := agentOnePage(func(args map[string]any) any {
		v := agentVisible("input")(args).(map[string]any)
		v["focused"] = false
		return v
	})
	err := agentOpen(t, f, "").Type(context.Background(), CSS("#x"), "text")
	var we *WebViewError
	if !errors.As(err, &we) || we.Kind != "not focusable" {
		t.Errorf("err = %v", err)
	}
	for _, call := range f.calls {
		if strings.Contains(call, `"fn":"insert"`) {
			t.Errorf("text was inserted into an element that does not hold the focus")
		}
	}
}

func TestAgentWebViewTypeSaysWhenThePageTookNothingAndNeverRepeatsTheText(t *testing.T) {
	f := agentOnePage(agentVisible("input"))
	inner := f.handler
	f.handler = func(p map[string]any) (json.RawMessage, error) {
		if p["fn"] == "insert" {
			return agentValue(map[string]any{"inserted": false}), nil
		}
		return inner(p)
	}
	err := agentOpen(t, f, "").Type(context.Background(), CSS("#x"), "zq-typed-secret-91")
	var we *WebViewError
	if !errors.As(err, &we) || we.Kind != "not editable" || strings.Contains(err.Error(), "zq-typed-secret-91") {
		t.Errorf("err = %v", err)
	}
	// too long, checked before anything is sent
	f2 := agentOnePage(agentVisible("input"))
	err = agentOpen(t, f2, "").Type(context.Background(), CSS("#x"), strings.Repeat("a", maxTypedChars+1))
	if !errors.As(err, &we) || we.Kind != "too long" || len(f2.calls) != 1 {
		t.Errorf("too long: err = %v, calls = %d", err, len(f2.calls))
	}
}

func TestAgentWebViewSeeAndWaitUseTheSameWordsAsTheAndroidRoute(t *testing.T) {
	var answers = []map[string]any{{"count": 0, "visible": false}, {"count": 1, "visible": false}, {"count": 1, "visible": true, "x": 1.0, "y": 1.0, "w": 2.0, "h": 2.0, "vw": 10.0, "vh": 10.0}}
	i := 0
	f := agentOnePage(func(map[string]any) any {
		a := answers[min(i, len(answers)-1)]
		i++
		return a
	})
	s := agentOpen(t, f, "")
	var we *WebViewError
	if err := s.See(context.Background(), Text("Pay")); !errors.As(err, &we) || we.Kind != "not found" || !strings.Contains(we.Message, `No element in the WebView page "Checkout" matches "Pay"`) {
		t.Errorf("see, none: %v", err)
	}
	if err := s.See(context.Background(), Text("Pay")); !errors.As(err, &we) || we.Kind != "not visible" {
		t.Errorf("see, hidden: %v", err)
	}
	if err := s.See(context.Background(), Text("Pay")); err != nil {
		t.Errorf("see, visible: %v", err)
	}
	// wait: the element appears on the third look
	i = 0
	start := time.Now()
	if err := s.WaitFor(context.Background(), Text("Pay"), 5*time.Second); err != nil {
		t.Errorf("wait: %v", err)
	}
	if d := time.Since(start); d < 400*time.Millisecond {
		t.Errorf("the wait did not poll (%v)", d)
	}
	// wait: it never appears
	i = 0
	answers = answers[:1]
	err := s.WaitFor(context.Background(), Text("Pay"), 600*time.Millisecond)
	if !errors.As(err, &we) || we.Kind != "not found" || !strings.Contains(we.Message, `Timed out waiting for "Pay" in the WebView page "Checkout"`) {
		t.Errorf("wait, never: %v", err)
	}
}

func TestAgentWebViewReadTextCleansAndCuts(t *testing.T) {
	long := strings.Repeat("0123456789", 150) // 1500 characters
	f := agentOnePage(func(args map[string]any) any {
		if args["maxText"] != float64(readFetchChars) || args["mode"] != "read" {
			t.Errorf("read lookup args = %v", args)
		}
		return map[string]any{"count": 1, "visible": true, "x": 1.0, "y": 1.0, "w": 2.0, "h": 2.0, "vw": 10.0, "vh": 10.0, "text": "a\u200bb\u202ec\ufeffd" + long, "textLength": 1600}
	})
	res, err := agentOpen(t, f, "").ReadText(context.Background(), CSS("#total"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Text, "abcd0123") || len([]rune(res.Text)) != MaxReadChars || !res.Cut || res.Length != 1600 {
		t.Errorf("result = %q (%d chars), cut %v, length %d", res.Text[:12], len([]rune(res.Text)), res.Cut, res.Length)
	}
}

func TestAgentWebViewChecksWhatThePageSaysLikeTheAndroidRoute(t *testing.T) {
	for name, reply := range map[string]map[string]any{
		"an impossible count":       {"count": 1_000_000, "visible": true},
		"a position outside":        {"count": 1, "visible": true, "x": 500.0, "y": 1.0, "w": 2.0, "h": 2.0, "vw": 10.0, "vh": 10.0},
		"an impossible text length": {"count": 1, "visible": true, "x": 1.0, "y": 1.0, "w": 2.0, "h": 2.0, "vw": 10.0, "vh": 10.0, "textLength": -5},
	} {
		f := agentOnePage(func(map[string]any) any { return reply })
		_, err := agentOpen(t, f, "").Find(context.Background(), Text("Pay"))
		var we *WebViewError
		if !errors.As(err, &we) || we.Kind != "page error" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// an invalid CSS selector is the page's word, and the message masks the selector
	f := agentOnePage(func(map[string]any) any { return map[string]any{"invalid": true} })
	s, _ := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Redact: func(s string) string { return strings.ReplaceAll(s, "zq-secret", "***") }})
	_, err := s.Find(context.Background(), CSS("[x=zq-secret"))
	var we *WebViewError
	if !errors.As(err, &we) || we.Kind != "invalid selector" || strings.Contains(err.Error(), "zq-secret") {
		t.Errorf("invalid selector: %v", err)
	}
}

func TestAgentWebViewChecksTheSelectorBeforeAnythingIsSent(t *testing.T) {
	f := agentOnePage(agentVisible("button"))
	s := agentOpen(t, f, "")
	before := len(f.calls)
	for name, sel := range map[string]Selector{"empty": Text(""), "too long": Text(strings.Repeat("a", maxQueryChars+1)), "no kind": {Value: "x"}} {
		if _, err := s.Find(context.Background(), sel); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(f.calls) != before {
		t.Errorf("a refused selector reached the agent: %v", f.calls[before:])
	}
}

func TestAgentWebViewErrorsFromTheAgent(t *testing.T) {
	rpc := func(code int, msg string) error { return &probelink.RPCError{Code: code, Message: msg} }
	for name, c := range map[string]struct {
		err  error
		kind string
		text string
	}{
		"the WebView went away":     {rpc(probelink.CodeWidgetNotFound, "No WebView (a webview_flutter WebViewWidget) is on screen"), "connection lost", "changed or closed while the step ran"},
		"the page did not answer":   {rpc(probelink.CodeTimeout, "The WebView page did not answer in time"), "page error", "did not answer in time"},
		"the page could not run it": {rpc(probelink.CodeAssertFailed, "The WebView page could not run the lookup: zq-page-text"), "page error", "could not run the lookup"},
		"the call was malformed":    {rpc(probelink.CodeInvalidParams, "expected object args zq-page-text"), "page error", "refused the WebView call"},
		"an unknown code":           {rpc(-1, "zq-page-text"), "page error", "refused the WebView call"},
		"the agent cannot reach it": {rpc(probelink.CodeInternalError, "The WebView of this app cannot be reached: the WebViewWidget is not built the way the agent reads it (it has no platform.params.controller). The agent was read against webview_flutter 4.14.1 with webview_flutter_wkwebview 3.26.2"), "page error", "webview_flutter 4.14.1 with webview_flutter_wkwebview 3.26.2"},
		"the connection closed":     {errors.New("probelink: connection closed"), "connection lost", "through the app's agent: probelink: connection closed"},
	} {
		f := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) {
			if p["op"] == "pages" {
				return agentPages("Checkout"), nil
			}
			return nil, c.err
		}}
		_, err := agentOpen(t, f, "").Find(context.Background(), Text("Pay"))
		var we *WebViewError
		if !errors.As(err, &we) || we.Kind != c.kind || !strings.Contains(we.Message, c.text) {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(err.Error(), "zq-page-text") {
			t.Errorf("%s: the agent's text was repeated: %v", name, err)
		}
	}
}

func TestAgentWebViewMessagesFromTheAgentAreMaskedCleanedAndCut(t *testing.T) {
	msg := "The WebView of this app cannot be reached: zq-secret-value\x1b[2J\nsecond line " + strings.Repeat("x", 600)
	f := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) {
		if p["op"] == "pages" {
			return agentPages("Checkout"), nil
		}
		return nil, &probelink.RPCError{Code: probelink.CodeInternalError, Message: msg}
	}}
	s, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Redact: func(s string) string { return strings.ReplaceAll(s, "zq-secret-value", "<masked>") }})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Find(context.Background(), Text("Pay"))
	m := err.Error()
	if strings.Contains(m, "zq-secret-value") || !strings.Contains(m, "<masked>") || strings.ContainsAny(m, "\n\x1b") || len([]rune(m)) > maxAgentText+5 {
		t.Errorf("message = %q (%d characters)", m, len([]rune(m)))
	}
}

func TestAgentWebViewAnAnswerThatCannotBeReadIsAPageError(t *testing.T) {
	for name, raw := range map[string]json.RawMessage{
		"no value":                      json.RawMessage(`{}`),
		"not JSON":                      json.RawMessage(`zzz`),
		"a value that is not an object": json.RawMessage(`{"value":"x"}`),
	} {
		f := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) {
			if p["op"] == "pages" {
				return agentPages("Checkout"), nil
			}
			return raw, nil
		}}
		s := agentOpen(t, f, "")
		_, err := s.Find(context.Background(), Text("Pay"))
		var we *WebViewError
		if !errors.As(err, &we) || we.Kind != "page error" {
			t.Errorf("find, %s: %v", name, err)
		}
		if err := s.Tap(context.Background(), Text("Pay")); err == nil {
			t.Errorf("tap, %s: no error", name)
		}
	}
}

func TestAgentWebViewContextEndsTheCall(t *testing.T) {
	f := agentOnePage(agentVisible("button"))
	s := agentOpen(t, f, "")
	ctx, cancel := context.WithCancel(context.Background())
	inner := f.handler
	f.handler = func(p map[string]any) (json.RawMessage, error) {
		cancel()
		return nil, errors.New("canceled underneath")
	}
	_, err := s.Find(ctx, Text("Pay"))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the context's own error", err)
	}
	f.handler = inner
}

func TestAgentWebViewCallTimeoutOnlyWhenTheContextHasNoDeadline(t *testing.T) {
	var got []time.Duration
	f := &fakeAppAgent{}
	f.handler = func(p map[string]any) (json.RawMessage, error) { return agentPages("Checkout"), nil }
	call := func(ctx context.Context, method string, params any) (json.RawMessage, error) {
		if d, ok := ctx.Deadline(); ok {
			got = append(got, time.Until(d))
		} else {
			got = append(got, -1)
		}
		return f.call(ctx, method, params)
	}
	// a configured timeout is applied when the context has none
	if _, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: call, Redact: agentIdent, CallTimeout: 7 * time.Second}); err != nil {
		t.Fatal(err)
	}
	// the default is 30 s
	if _, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: call, Redact: agentIdent}); err != nil {
		t.Fatal(err)
	}
	// the caller's own deadline is left alone
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if _, err := OpenWebViewViaAgent(ctx, AgentWebViewOptions{Call: call, Redact: agentIdent, CallTimeout: time.Second}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] < 5*time.Second || got[0] > 7*time.Second || got[1] < 25*time.Second || got[1] > 30*time.Second || got[2] < 80*time.Second {
		t.Errorf("deadlines = %v", got)
	}
}

func TestAgentWebViewCloseIsHarmlessAndRepeatable(t *testing.T) {
	s := agentOpen(t, agentOnePage(agentVisible("button")), "")
	for i := 0; i < 3; i++ {
		if err := s.Close(); err != nil {
			t.Errorf("close %d: %v", i, err)
		}
	}
	// WithAgentWebView closes after the function, and keeps its error
	boom := errors.New("boom")
	err := WithAgentWebView(context.Background(), AgentWebViewOptions{Call: agentOnePage(agentVisible("button")).call, Redact: agentIdent}, func(*WebViewSession) error { return boom })
	if !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}

func TestAgentWebViewTheCapabilityRefusalIsKeptWholeAndIsNotAConnectionError(t *testing.T) {
	refusal := &probelink.CapabilityError{Message: "a WebView step on iOS needs a probe_agent that supports it, and this app runs probe_agent v0.35.0, which does not: update probe_agent to the release that adds WebView steps on iOS and rebuild the app"}
	f := &fakeAppAgent{handler: func(map[string]any) (json.RawMessage, error) { return nil, refusal }}
	_, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Redact: agentIdent})
	var we *WebViewError
	if !errors.As(err, &we) || we.Kind != "agent too old" || we.Message != refusal.Message {
		t.Errorf("err = %v", err)
	}
}

func TestAgentWebViewATextFromTheConnectionIsCleanedAndCut(t *testing.T) {
	f := &fakeAppAgent{handler: func(map[string]any) (json.RawMessage, error) {
		return nil, errors.New("write: boom\x1b[2J\nsecond line zq-secret " + strings.Repeat("y", 600))
	}}
	_, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Redact: func(s string) string { return strings.ReplaceAll(s, "zq-secret", "***") }})
	var we *WebViewError
	if !errors.As(err, &we) || we.Kind != "connection lost" {
		t.Fatalf("err = %v", err)
	}
	if strings.ContainsAny(we.Message, "\n\x1b") || strings.Contains(we.Message, "zq-secret") || len([]rune(we.Message)) > 150+maxAgentText {
		t.Errorf("message = %q (%d characters)", we.Message, len([]rune(we.Message)))
	}
}

// typeWithInsertFailing runs a type step whose insertion fails with err, on a page whose lookups work, and answers the step's error.
func typeWithInsertFailing(t *testing.T, text string, err error, redact func(string) string) error {
	t.Helper()
	f := agentOnePage(agentVisible("input"))
	inner := f.handler
	f.handler = func(p map[string]any) (json.RawMessage, error) {
		if p["fn"] == "insert" {
			return nil, err
		}
		return inner(p)
	}
	s, oerr := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Redact: redact})
	if oerr != nil {
		t.Fatal(oerr)
	}
	return s.Type(context.Background(), CSS("#x"), text)
}

// echoesOf is a text and the ways an error message can quote it that a replacement of the exact text does not find: another case, percent-encoded, decomposed
// (NFD for an NFC text), JSON-encoded twice, with a control character where a space was.
func echoesOf(text string) []string {
	twice, _ := json.Marshal(text)
	twice, _ = json.Marshal(string(twice))
	return []string{
		text,
		strings.ToUpper(text),
		strings.ToLower(text),
		url.QueryEscape(text),
		strings.ReplaceAll(text, "\u00e9", "e\u0301"),
		string(twice),
		strings.ReplaceAll(text, " ", "\x01"),
	}
}

const (
	insertAgentFailure = "the app's agent could not insert the <typed text> into the page (an internal error of the agent, code -32603); its message is not shown, because it could quote the text"
	insertConnFailure  = "the <typed text> could not be inserted: the connection to the app's agent failed (%s); the error's text is not shown, because it could quote the text"
)

// An error of an insertion carries no word of the agent or of the connection: whatever they say, in whatever form the typed text is quoted, the step's error is the
// same fixed message. A replacement of the text in their message cannot be complete, so none is attempted.
func TestAgentWebViewAnInsertErrorCarriesNoWordsFromTheAgentOrTheConnection(t *testing.T) {
	for _, text := range []string{"Zq typed \u00e9 secret 9", "zq-literal-typed-9", "123", "ab cd", "ab\x01cd"} {
		for _, echo := range echoesOf(text) {
			agentErr := &probelink.RPCError{Code: probelink.CodeInternalError, Message: "insert failed for " + echo + "\nsecond line " + echo}
			got := typeWithInsertFailing(t, text, agentErr, agentIdent)
			var we *WebViewError
			if !errors.As(got, &we) || we.Kind != "page error" || we.Message != insertAgentFailure {
				t.Errorf("agent error quoting %q for the text %q: %v", echo, text, got)
			}
			connErr := fmt.Errorf("write: failed after sending %s", echo)
			got = typeWithInsertFailing(t, text, connErr, agentIdent)
			if !errors.As(got, &we) || we.Kind != "connection lost" || we.Message != fmt.Sprintf(insertConnFailure, "another error") {
				t.Errorf("connection error quoting %q for the text %q: %v", echo, text, got)
			}
		}
	}
}

// fakeNetError is a network error that says whether it was a timeout.
type fakeNetError struct{ timeout bool }

func (e fakeNetError) Error() string   { return "zq-never-shown network text" }
func (e fakeNetError) Timeout() bool   { return e.timeout }
func (e fakeNetError) Temporary() bool { return false }

// The kind of a connection failure is named by its type, never by its text.
func TestAgentWebViewAnInsertErrorNamesTheKindOfTheConnectionFailure(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		kind string
	}{
		"end of stream":            {io.EOF, "the connection closed"},
		"an unexpected end":        {fmt.Errorf("read: %w", io.ErrUnexpectedEOF), "the connection closed"},
		"a closed connection":      {fmt.Errorf("write: %w", net.ErrClosed), "the connection closed"},
		"a timeout":                {fmt.Errorf("read: %w", fakeNetError{timeout: true}), "a timeout"},
		"another network error":    {fakeNetError{}, "a network error"},
		"an error of another kind": {errors.New("zq-never-shown text"), "another error"},
	} {
		got := typeWithInsertFailing(t, "hello world", c.err, agentIdent)
		if got == nil || got.Error() != fmt.Sprintf(insertConnFailure, c.kind) || strings.Contains(got.Error(), "zq-never-shown") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A lookup repeats the agent's words after the listed steps. A control character can stand for a space, so the run's secrets are masked again after the message is
// made printable: a secret rebuilt that way does not come back.
func TestAgentWebViewASecretRebuiltByCleaningDoesNotComeBackInALookupError(t *testing.T) {
	mask := func(s string) string { return strings.ReplaceAll(s, "zq secret 77", "***") }
	for name, err := range map[string]error{
		"agent":      &probelink.RPCError{Code: probelink.CodeInternalError, Message: "failed near zq\x01secret\x0177"},
		"connection": errors.New("failed near zq\x01secret\x0177"),
	} {
		f := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) {
			if p["op"] == "pages" {
				return agentPages("Checkout"), nil
			}
			return nil, err
		}}
		s, oerr := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: f.call, Redact: mask})
		if oerr != nil {
			t.Fatal(oerr)
		}
		_, got := s.Find(context.Background(), CSS("#x"))
		if got == nil || strings.Contains(got.Error(), "zq secret 77") || strings.Contains(got.Error(), "zq\x01secret") || !strings.Contains(got.Error(), "***") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A selector the agent quotes in an error of a lookup is replaced when it appears exactly as sent, and only from 4 bytes on. A selector is not a secret: it stands in the
// test file. The Android route does not replace it at all (it shows at most 60 characters of the page's message, masked with the run's secrets).
func TestAgentWebViewASelectorIsReplacedInALookupErrorWhenItAppearsAsSent(t *testing.T) {
	for name, c := range map[string]struct {
		sel      string
		replaced bool
	}{"a selector of 4 bytes or more": {"[data-token=zq-selector-text-5]", true}, "a short selector": {"ab", false}} {
		for kind, err := range map[string]error{
			"agent":      &probelink.RPCError{Code: probelink.CodeInternalError, Message: "no luck with " + c.sel},
			"connection": errors.New("write failed for " + c.sel),
		} {
			f := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) {
				if p["op"] == "pages" {
					return agentPages("Checkout"), nil
				}
				return nil, err
			}}
			_, got := agentOpen(t, f, "").Find(context.Background(), CSS(c.sel))
			if got == nil || strings.Contains(got.Error(), "<selector>") != c.replaced || (c.replaced && strings.Contains(got.Error(), "zq-selector-text-5")) {
				t.Errorf("%s, %s: %v", name, kind, got)
			}
		}
	}
}

// The title of the page the session reaches, and the titles listed in a message, are masked again after they are made printable: a control character stands for a
// space, which can rebuild a registered secret that the first mask did not see.
func TestAgentWebViewASecretRebuiltInATitleDoesNotComeBack(t *testing.T) {
	mask := func(s string) string { return strings.ReplaceAll(s, "zq secret 77", "***") }
	rebuiltTitle := "Account zq\x01secret\x0177"
	one := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) { return agentPages(rebuiltTitle), nil }}
	s, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: one.call, Redact: mask})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.Title(), "zq secret 77") || !strings.Contains(s.Title(), "***") {
		t.Errorf("title = %q", s.Title())
	}
	two := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) { return agentPages(rebuiltTitle, "Other"), nil }}
	_, err = OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: two.call, Redact: mask})
	if err == nil || strings.Contains(err.Error(), "zq secret 77") || !strings.Contains(err.Error(), "***") {
		t.Errorf("the list of titles: %v", err)
	}
}

// KNOWN LIMIT, pinned so that a change is deliberate: the lookup that runs before an insertion repeats the page's or the agent's message with the run's registered secrets
// masked (and the selector), made printable and cut. A typed text that is not a registered secret comes back there if the message quotes it. A page can quote a typed text
// it already shows (for example a value the app displays before the test types it), and a replacement of the exact text would be incomplete anyway.
func TestKnownLimitAgentWebViewLookupErrorRepeatsATypedTextThatIsNotASecret(t *testing.T) {
	for _, typed := range []string{"zq-literal-typed-9", "123"} {
		f := &fakeAppAgent{handler: func(p map[string]any) (json.RawMessage, error) {
			if p["op"] == "pages" {
				return agentPages("Checkout"), nil
			}
			return nil, &probelink.RPCError{Code: probelink.CodeInternalError, Message: "field shows " + typed}
		}}
		got := agentOpen(t, f, "").Type(context.Background(), CSS("#f"), typed)
		if got == nil || !strings.Contains(got.Error(), "field shows "+typed) {
			t.Errorf("the known limit no longer holds for %q (a change must be deliberate): %v", typed, got)
		}
		// a registered secret is masked there
		secret := &fakeAppAgent{handler: f.handler}
		s, err := OpenWebViewViaAgent(context.Background(), AgentWebViewOptions{Call: secret.call, Redact: func(s string) string { return strings.ReplaceAll(s, typed, "***") }})
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Type(context.Background(), CSS("#f"), typed); got == nil || strings.Contains(got.Error(), "field shows "+typed) || !strings.Contains(got.Error(), "field shows ***") {
			t.Errorf("a registered secret is not masked in the lookup error: %v", got)
		}
	}
}
