package probelink

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// TestWebViewCapabilityAndMethodNames pins the names probe_agent uses: it lists 'webview_js' in probeAgentCapabilities and answers 'probe.webview'. The wire tests
// use the constants on both sides, so only this test catches a rename that would make every agent look too old.
func TestWebViewCapabilityAndMethodNames(t *testing.T) {
	if CapabilityWebViewJS != "webview_js" {
		t.Errorf("CapabilityWebViewJS = %q; want %q, the name probe_agent reports", CapabilityWebViewJS, "webview_js")
	}
	if MethodWebView != "probe.webview" {
		t.Errorf("MethodWebView = %q; want %q, the method probe_agent answers", MethodWebView, "probe.webview")
	}
	for name, got := range map[string]int{"timeout": CodeTimeout, "widget not found": CodeWidgetNotFound, "assert failed": CodeAssertFailed, "invalid params": CodeInvalidParams, "internal error": CodeInternalError} {
		want := map[string]int{"timeout": -32000, "widget not found": -32001, "assert failed": -32002, "invalid params": -32602, "internal error": -32603}[name]
		if got != want {
			t.Errorf("the %s code is %d; want %d, the code probe_agent sends", name, got, want)
		}
	}
}

// TestWebViewCallNeedsTheCapability: a probe.webview call goes to an agent that reports webview_js and is refused before anything is sent to one that does not,
// or to one that did no handshake. Every other call is sent as before. Both clients.
// secondCall makes an allowed call after a refused one and answers every set of params the agent recorded. The agent answers its calls in the order they arrive on the
// connection and records a call before it answers it, so when the second call has returned, everything that was sent before it has been recorded: the result does not
// depend on how fast the agent runs. A refused call that was sent anyway shows up in front of the second one.
func secondCall(t *testing.T, client ProbeClient, actions chan json.RawMessage) []string {
	t.Helper()
	if _, err := client.Call(context.Background(), MethodSelectorBounds, map[string]any{"marker": "second"}); err != nil {
		t.Fatalf("the allowed call after the refused one: %v", err)
	}
	var got []string
	for {
		select {
		case raw := <-actions:
			got = append(got, string(raw))
		default:
			return got
		}
	}
}

func requireOnlySecond(t *testing.T, got []string) {
	t.Helper()
	if len(got) != 1 || got[0] != `{"marker":"second"}` {
		t.Errorf("the agent recorded %v; want only the allowed call, so the refused one was not sent", got)
	}
}

func TestWebViewCallNeedsTheCapability(t *testing.T) {
	params := map[string]any{"op": "pages"}
	for _, wc := range wireClients {
		t.Run(wc.name+" a capable agent gets the call", func(t *testing.T) {
			agent := keyAgent{version: "0.36.0", capabilities: []string{CapabilityWebViewJS}, actions: make(chan json.RawMessage, 4)}
			client, done := wc.connect(t, agent)
			defer done()
			if _, err := client.Handshake(context.Background(), "0.36.0"); err != nil {
				t.Fatalf("Handshake: %v", err)
			}
			if _, err := client.Call(context.Background(), MethodWebView, params); err != nil {
				t.Fatalf("Call: %v", err)
			}
			got := secondCall(t, client, agent.actions)
			if len(got) != 2 || got[0] != `{"op":"pages"}` || got[1] != `{"marker":"second"}` {
				t.Errorf("the agent recorded %v; want the call and then the second one", got)
			}
		})
		t.Run(wc.name+" an agent without the capability is refused before sending", func(t *testing.T) {
			agent := keyAgent{version: "0.35.0", capabilities: []string{"field_checks"}, actions: make(chan json.RawMessage, 4)}
			client, done := wc.connect(t, agent)
			defer done()
			if _, err := client.Handshake(context.Background(), "0.35.0"); err != nil {
				t.Fatalf("Handshake: %v", err)
			}
			_, err := client.Call(context.Background(), MethodWebView, params)
			if err == nil || !strings.Contains(err.Error(), "a WebView step on iOS needs a probe_agent that supports it") || !strings.Contains(err.Error(), "v0.35.0") {
				t.Errorf("Call: %v; want a refusal that names the agent version", err)
			}
			var ce *CapabilityError
			if !errors.As(err, &ce) {
				t.Errorf("the refusal is %T; want a *CapabilityError, so that a caller can tell it from a broken connection", err)
			}
			requireOnlySecond(t, secondCall(t, client, agent.actions))
		})
		t.Run(wc.name+" no handshake is a refusal too", func(t *testing.T) {
			agent := keyAgent{version: "0.36.0", capabilities: []string{CapabilityWebViewJS}, actions: make(chan json.RawMessage, 4)}
			client, done := wc.connect(t, agent)
			defer done()
			if _, err := client.Call(context.Background(), MethodWebView, params); err == nil {
				t.Error("Call without a handshake: want a refusal")
			}
			requireOnlySecond(t, secondCall(t, client, agent.actions))
		})
		t.Run(wc.name+" other calls go to an agent without the capability", func(t *testing.T) {
			agent := keyAgent{version: "0.35.0", capabilities: []string{"field_checks"}, actions: make(chan json.RawMessage, 4)}
			client, done := wc.connect(t, agent)
			defer done()
			if _, err := client.Handshake(context.Background(), "0.35.0"); err != nil {
				t.Fatalf("Handshake: %v", err)
			}
			if _, err := client.Call(context.Background(), MethodClear, map[string]any{}); err != nil {
				t.Errorf("a call that is not probe.webview: %v", err)
			}
		})
	}
}
