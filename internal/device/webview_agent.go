package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// AgentCaller sends one call to the agent inside the app and answers its result: the agent client's Call.
type AgentCaller func(ctx context.Context, method string, params any) (json.RawMessage, error)

// AgentWebViewOptions says which WebView page to reach through the app's agent. The page is one of the webview_flutter WebViews on screen; Page is an optional
// part of its title or address to choose among several.
type AgentWebViewOptions struct {
	Call AgentCaller
	Page string
	// CallTimeout ends a call whose context has no deadline; zero means 30 s.
	CallTimeout time.Duration
	// Redact is applied to every piece of text that came from the page or the script before it is put in a message. It is REQUIRED, as for OpenWebView.
	Redact func(string) string
}

const (
	// maxAgentPages is the most pages the agent may list; a page that lists more is lying.
	maxAgentPages = 50
	// maxAgentText is the longest piece of the agent's own text a message repeats.
	maxAgentText = 300
	// maxPageField is the longest title or address kept from a page listing.
	maxPageField = 1000
)

// OpenWebViewViaAgent reaches a page of the app's WebView through the agent (probe.webview). It lists the WebViews on screen, picks one by the rule OpenWebView uses
// (the only one, or the one whose title or address contains the page name) and returns a session on it. There is no adb forward and nothing to remove: Close only ends the session.
func OpenWebViewViaAgent(ctx context.Context, o AgentWebViewOptions) (*WebViewSession, error) {
	if o.Call == nil {
		return nil, fmt.Errorf("webview: an agent client is required")
	}
	if o.Redact == nil {
		return nil, fmt.Errorf("webview: a Redact function is required")
	}
	d := &agentDriver{call: o.Call, timeout: o.CallTimeout, redact: o.Redact}
	raw, err := d.send(ctx, map[string]any{"op": "pages"}, literal{})
	if err != nil {
		return nil, err
	}
	var listing struct {
		Pages []struct {
			Index int    `json:"index"`
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"pages"`
	}
	if json.Unmarshal(raw, &listing) != nil || len(listing.Pages) > maxAgentPages {
		return nil, &WebViewError{Kind: "page error", Message: "the app's agent gave a list of WebViews that cannot be read"}
	}
	targets := make([]Target, len(listing.Pages))
	for i, p := range listing.Pages {
		if p.Index != i {
			return nil, &WebViewError{Kind: "page error", Message: "the app's agent gave a list of WebViews that cannot be read"}
		}
		targets[i] = Target{ID: strconv.Itoa(i), Type: "page", Title: capRunes(p.Title, maxPageField), URL: capRunes(p.URL, maxPageField)}
	}
	target, err := pickPage(targets, o.Page, o.Redact)
	if err != nil {
		return nil, err
	}
	d.page, _ = strconv.Atoi(target.ID)
	return &WebViewSession{d: d, title: shown(o.Redact(target.Title)), redact: o.Redact}, nil
}

// WithAgentWebView opens a session through the agent, runs fn with it and always closes it.
func WithAgentWebView(ctx context.Context, o AgentWebViewOptions, fn func(*WebViewSession) error) (err error) {
	s, err := OpenWebViewViaAgent(ctx, o)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := s.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	return fn(s)
}

// agentDriver reaches one page through the agent's probe.webview call.
type agentDriver struct {
	call    AgentCaller
	timeout time.Duration
	redact  func(string) string
	page    int
}

func (d *agentDriver) close() error { return nil }

// send makes one probe.webview call and answers the `value` of the result (or the whole result for the page list), turning every failure into the error a step reports.
func (d *agentDriver) send(ctx context.Context, params map[string]any, lit literal) (json.RawMessage, error) {
	if _, ok := ctx.Deadline(); !ok {
		t := d.timeout
		if t <= 0 {
			t = 30 * time.Second
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t)
		defer cancel()
	}
	raw, err := d.call(ctx, probelink.MethodWebView, params)
	if err != nil {
		return nil, d.callError(ctx, err, lit)
	}
	return raw, nil
}

// literal is a text of the caller that an error of the agent must not repeat: the text of a type step or the selector of a lookup. A message of the agent or of the
// connection that quotes it has it replaced (see redactLiteral).
type literal struct{ text, label string }

// minLiteral is the shortest literal that is replaced: a shorter one would mask every occurrence of its characters in a message. The Android route has the same rule
// for the text of a type step (redactText).
const minLiteral = 4

// redactLiteral returns s with the literal text replaced by its label, when the text is at least minLiteral bytes long.
func redactLiteral(s string, l literal) string {
	if len(l.text) < minLiteral {
		return s
	}
	return strings.ReplaceAll(s, l.text, l.label)
}

// callError turns a failed call into the error a step reports. Most failures have a fixed message. Two repeat words the agent or the connection supplied: the message
// of an internal error of the agent (it names the package versions the agent was tested against when it cannot reach the WebView, and may say more) and the text of
// a transport error. Both are first stripped of the literal text of the call (a typed text, a selector), then masked with the run's secrets, made printable and cut at
// maxAgentText characters, in that order, so that a text with a line break or a control character is replaced before it is cleaned.
func (d *agentDriver) callError(ctx context.Context, err error, lit literal) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var needs *probelink.CapabilityError
	if errors.As(err, &needs) {
		// the agent of this app is too old for the call: its message says what to update
		return &WebViewError{Kind: "agent too old", Message: capRunes(printable(needs.Message), maxAgentText)}
	}
	var rpc *probelink.RPCError
	if !errors.As(err, &rpc) {
		return &WebViewError{Kind: "connection lost", Message: "the WebView page could not be reached through the app's agent: " + d.repeat(err.Error(), lit)}
	}
	switch rpc.Code {
	case probelink.CodeWidgetNotFound:
		return &WebViewError{Kind: "connection lost", Message: "the WebView page changed or closed while the step ran"}
	case probelink.CodeTimeout:
		return &WebViewError{Kind: "page error", Message: "the WebView page did not answer in time"}
	case probelink.CodeAssertFailed:
		return &WebViewError{Kind: "page error", Message: "the WebView page could not run the lookup"}
	case probelink.CodeInternalError:
		return &WebViewError{Kind: "page error", Message: d.repeat(rpc.Message, lit)}
	}
	return &WebViewError{Kind: "page error", Message: "the app's agent refused the WebView call"}
}

// repeat makes a text the agent or the connection supplied fit to be repeated in a message: the literal of the call replaced, the run's secrets masked, unprintable
// characters replaced, at most maxAgentText characters.
func (d *agentDriver) repeat(s string, lit literal) string {
	return capRunes(printable(d.redact(redactLiteral(s, lit))), maxAgentText)
}

// value sends a template call and answers the object the page returned. lit is the caller's text that an error must not repeat.
func (d *agentDriver) value(ctx context.Context, fn string, args map[string]any, lit literal) (json.RawMessage, error) {
	raw, err := d.send(ctx, map[string]any{"op": "call", "fn": fn, "args": args, "page": d.page}, lit)
	if err != nil {
		return nil, err
	}
	var out struct {
		Value json.RawMessage `json:"value"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Value) == 0 {
		return nil, &WebViewError{Kind: "page error", Message: "the app's agent gave an answer that cannot be read"}
	}
	return out.Value, nil
}

func (d *agentDriver) lookup(ctx context.Context, sel Selector, mode string, maxText int) (lookupValue, error) {
	v, err := d.value(ctx, "find", map[string]any{"kind": string(sel.Kind), "query": sel.Value, "maxText": maxText, "mode": mode}, literal{sel.Value, "<selector>"})
	if err != nil {
		return lookupValue{}, err
	}
	var out lookupValue
	if json.Unmarshal(v, &out) != nil {
		return lookupValue{}, &WebViewError{Kind: "page error", Message: "the WebView page could not run the lookup"}
	}
	return out, nil
}

func (d *agentDriver) click(ctx context.Context, x, y float64) error {
	v, err := d.value(ctx, "click", map[string]any{"x": x, "y": y}, literal{})
	if err != nil {
		return err
	}
	var out struct {
		Clicked bool `json:"clicked"`
	}
	if json.Unmarshal(v, &out) != nil {
		return &WebViewError{Kind: "page error", Message: "the app's agent gave an answer that cannot be read"}
	}
	if !out.Clicked {
		return &WebViewError{Kind: "page error", Message: "the WebView page has no element at the point to tap, so nothing was tapped"}
	}
	return nil
}

func (d *agentDriver) insert(ctx context.Context, text string) error {
	v, err := d.value(ctx, "insert", map[string]any{"text": text}, literal{text, "<typed text>"})
	if err != nil {
		return err
	}
	var out struct {
		Inserted bool `json:"inserted"`
	}
	if json.Unmarshal(v, &out) != nil {
		return &WebViewError{Kind: "page error", Message: "the app's agent gave an answer that cannot be read"}
	}
	if !out.Inserted {
		return &WebViewError{Kind: "not editable", Message: "The WebView page did not take the text (the element that holds the focus is not a text field), so nothing was typed"}
	}
	return nil
}

// printable replaces every character that is not printable with a space, so a text can be repeated in a message.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s)
}

// capRunes cuts s to at most n characters, marking the cut.
func capRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
