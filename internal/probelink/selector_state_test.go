package probelink

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// FP-259: an agent that does not report CapabilitySelectorState would find every widget the selector names and tap the disabled twin of `tap "Save" enabled`,
// so the CLI refuses a selector with a state filter before sending, on both clients. A selector without one is never gated.
func TestSelectorStateOnTheWire(t *testing.T) {
	needs := map[string]SelectorParam{
		"enabled":           {Kind: "text", Text: "Save", State: "enabled"},
		"checked id":        {Kind: "id", Text: "#agree", State: "checked"},
		"ordinal":           {Kind: "ordinal", Text: "Item", Ordinal: 2, State: "disabled"},
		"scoped with match": {Kind: "positional", Text: "Buy", Container: "card", RefIsID: true, Match: "exact", State: "selected"},
	}
	plain := map[string]SelectorParam{
		"text": {Kind: "text", Text: "Save"},
		"id":   {Kind: "id", Text: "agree"},
	}
	for _, wc := range wireClients {
		for name, sel := range needs {
			t.Run(wc.name+" "+name+": a capable agent gets the state", func(t *testing.T) {
				agent := keyAgent{version: "0.33.0", capabilities: []string{CapabilitySelectorState, CapabilityTextMatch, CapabilityScopedSelectors}, actions: make(chan json.RawMessage, 1)}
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
				if got.Selector["state_filter"] != sel.State || got.Selector["text"] != sel.Text {
					t.Errorf("state_filter/text on the wire = %v/%v; want %q/%q (%s)", got.Selector["state_filter"], got.Selector["text"], sel.State, sel.Text, raw)
				}
			})
			t.Run(wc.name+" "+name+": an agent without the capability is refused before sending", func(t *testing.T) {
				agent := keyAgent{version: "0.33.0", capabilities: []string{CapabilityTextMatch, CapabilityScopedSelectors}, actions: make(chan json.RawMessage, 1)}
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
				agent := keyAgent{version: "0.33.0", actions: make(chan json.RawMessage, 1)}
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
