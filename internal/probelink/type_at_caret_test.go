package probelink

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

// FP-279: a bare `type "text"` inserts at the caret of the focused field on an agent that reports CapabilityTypeAtCaret. An older agent replaces the whole
// text of the field; nothing is refused (the step worked before and a field that starts empty ends up the same) but the CLI warns, on both clients.
// A named field (`type "x" into #f`) sets the whole text on every agent and never warns.
func TestBareTypeWarnsOnAnAgentThatReplacesTheText(t *testing.T) {
	cases := []struct {
		name     string
		sel      SelectorParam
		caps     []string
		wantWarn bool
	}{
		{"bare, old agent", SelectorParam{}, nil, true},
		{"bare with kind text, old agent", SelectorParam{Kind: "text"}, []string{CapabilityPressKey}, true},
		{"bare, agent with the capability", SelectorParam{}, []string{CapabilityTypeAtCaret}, false},
		{"bare, close_keyboard flag only, old agent", SelectorParam{CloseKeyboard: true}, nil, true},
		{"named id, old agent", SelectorParam{Kind: "id", Text: "#field"}, nil, false},
		{"named text, old agent", SelectorParam{Kind: "text", Text: "Email"}, nil, false},
		{"named by type, old agent", SelectorParam{Kind: "type", Text: "TextField"}, nil, false},
	}
	for _, wc := range wireClients {
		for _, tc := range cases {
			t.Run(wc.name+" "+tc.name, func(t *testing.T) {
				var mu sync.Mutex
				var warnings []string
				SetWarningHandler(func(m string) {
					mu.Lock()
					warnings = append(warnings, m)
					mu.Unlock()
				})
				t.Cleanup(func() { SetWarningHandler(nil) })

				agent := keyAgent{version: "0.33.0", capabilities: tc.caps, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.33.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				if err := client.TypeText(context.Background(), tc.sel, "XY"); err != nil {
					t.Fatalf("TypeText: %v (a warning must not fail the step)", err)
				}
				mu.Lock()
				defer mu.Unlock()
				if tc.wantWarn {
					if len(warnings) != 1 || !strings.Contains(warnings[0], "replaces the whole text") || !strings.Contains(warnings[0], "update probe_agent") {
						t.Errorf("warnings = %q, want one that says the text was replaced and to update probe_agent", warnings)
					}
				} else if len(warnings) != 0 {
					t.Errorf("unexpected warnings %q", warnings)
				}
			})
		}
	}
}

// With --fail-on-warning the replacement is an error and nothing reaches the agent, like every agent warning.
func TestBareTypeWarningIsAnErrorInStrictMode(t *testing.T) {
	SetStrictWarnings(true)
	t.Cleanup(func() { SetStrictWarnings(false) })
	for _, wc := range wireClients {
		t.Run(wc.name, func(t *testing.T) {
			agent := keyAgent{version: "0.33.0", actions: make(chan json.RawMessage, 1)}
			client, done := wc.connect(t, agent)
			defer done()
			if _, err := client.Handshake(context.Background(), "0.33.0"); err != nil {
				t.Fatalf("Handshake: %v", err)
			}
			err := client.TypeText(context.Background(), SelectorParam{}, "XY")
			if err == nil || !strings.Contains(err.Error(), "--fail-on-warning") {
				t.Errorf("TypeText: %v, want the strict-warning error", err)
			}
			if err := client.TypeText(context.Background(), SelectorParam{Kind: "id", Text: "#f"}, "XY"); err != nil {
				t.Errorf("a named field never warns, even in strict mode: %v", err)
			}
		})
	}
}

func TestBareTypeSelector(t *testing.T) {
	for sel, want := range map[string]bool{
		"zero":            true,
		"text kind":       true,
		"id":              false,
		"text with value": false,
	} {
		s := map[string]SelectorParam{
			"zero":            {},
			"text kind":       {Kind: "text"},
			"id":              {Kind: "id"},
			"text with value": {Kind: "text", Text: "a"},
		}[sel]
		if got := bareTypeSelector(s); got != want {
			t.Errorf("%s: bareTypeSelector = %v, want %v", sel, got, want)
		}
	}
}
