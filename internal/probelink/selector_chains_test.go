package probelink

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// FP-241: an agent that does not report CapabilitySelectorChains would find every widget the selector names and tap the disabled twin of `tap "Save" enabled`,
// so the CLI refuses a selector with a state filter before sending, on both clients. A selector without one is never gated.
func TestSelectorChainsOnTheWire(t *testing.T) {
	needs := map[string]SelectorParam{
		"chain":     {Kind: "positional", Text: "Buy", Container: "Row", Chain: `[{"text":"list","is_id":true}]`},
		"also":      {Kind: "containing", Text: "card", TextIsID: true, Anchor: "A", Also: `[{"text":"B"}]`},
		"chain+id":  {Kind: "positional", Text: "buy", TextIsID: true, Container: "row", RefIsID: true, Chain: `[{"text":"List"},{"text":"page","is_id":true}]`},
		"with mode": {Kind: "positional", Text: "Buy", Container: "Row", Match: "exact", Chain: `[{"text":"List"}]`},
	}
	plain := map[string]SelectorParam{
		"text":       {Kind: "text", Text: "Save"},
		"positional": {Kind: "positional", Text: "Buy", Container: "Row"},
		"containing": {Kind: "containing", Text: "card", TextIsID: true, Anchor: "A"},
	}
	for _, wc := range wireClients {
		for name, sel := range needs {
			t.Run(wc.name+" "+name+": a capable agent gets the state", func(t *testing.T) {
				agent := keyAgent{version: "0.33.0", capabilities: []string{CapabilitySelectorChains, CapabilityTextMatch, CapabilityScopedSelectors}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.33.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				if err := client.See(context.Background(), SeeParams{Selector: sel}); err != nil {
					t.Fatalf("See: %v", err)
				}
				var got struct{ Selector map[string]any }
				raw := <-agent.actions
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Fatal(err)
				}
				// the lists arrive as arrays of {text, is_id}, not as text
				for field, sent := range map[string]ScopeRefs{"chain": sel.Chain, "also": sel.Also} {
					if sent == "" {
						continue
					}
					list, isList := got.Selector[field].([]any)
					if !isList || len(list) == 0 {
						t.Errorf("%s on the wire = %v; want a JSON array (%s)", field, got.Selector[field], raw)
					}
				}
			})
			t.Run(wc.name+" "+name+": an agent without the capability is refused before sending", func(t *testing.T) {
				agent := keyAgent{version: "0.33.0", capabilities: []string{CapabilityTextMatch, CapabilityScopedSelectors, CapabilitySelectorState}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.33.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				err := client.See(context.Background(), SeeParams{Selector: sel})
				if err == nil || !strings.Contains(err.Error(), "needs a probe_agent") || !strings.Contains(err.Error(), "v0.33.0") {
					t.Errorf("See: %v; want a refusal that names the agent version", err)
				}
				select {
				case raw := <-agent.actions:
					t.Errorf("the agent received %s; want nothing sent", raw)
				default:
				}
			})
		}
		for name, sel := range plain {
			t.Run(wc.name+" "+name+": not gated", func(t *testing.T) {
				agent := keyAgent{version: "0.33.0", capabilities: []string{CapabilityScopedSelectors}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.33.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				if err := client.See(context.Background(), SeeParams{Selector: sel}); err != nil {
					t.Fatalf("See: %v", err)
				}
			})
		}
	}
}
