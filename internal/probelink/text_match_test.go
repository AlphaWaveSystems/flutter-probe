package probelink

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// FP-258: an agent that does not report CapabilityTextMatch would compare `exact "Item 1"` as a substring and find "Item 10" too, so the CLI refuses a selector
// that asks for a match mode before sending, on both clients. A selector that does not ask for one is never gated.
func TestTextMatchOnTheWire(t *testing.T) {
	needs := map[string]SelectorParam{
		"exact":             {Kind: "text", Text: "Item 1", Match: "exact"},
		"regex":             {Kind: "text", Text: `Item \d+`, Match: "regex"},
		"regex ordinal":     {Kind: "ordinal", Text: "Item", Ordinal: 2, Match: "regex"},
		"regex positional":  {Kind: "positional", Text: "Item", Container: "List", Match: "regex"},
		"exact with scoped": {Kind: "relational", Text: "Buy", Relation: "below", Anchor: "Header", Match: "exact"},
	}
	plain := map[string]SelectorParam{
		"text":  {Kind: "text", Text: "Item 1"},
		"id":    {Kind: "id", Text: "buy"},
		"loose": {Kind: "text", Text: "Item", Loose: true},
	}
	for _, wc := range wireClients {
		for name, sel := range needs {
			t.Run(wc.name+" "+name+": a capable agent gets the mode", func(t *testing.T) {
				agent := keyAgent{version: "0.32.0", capabilities: []string{CapabilityTextMatch}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.32.0"); err != nil {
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
				if got.Selector["match"] != sel.Match || got.Selector["text"] != sel.Text {
					t.Errorf("match/text on the wire = %v/%v; want %q/%q (%s)", got.Selector["match"], got.Selector["text"], sel.Match, sel.Text, raw)
				}
			})
			t.Run(wc.name+" "+name+": an agent without the capability is refused before sending", func(t *testing.T) {
				agent := keyAgent{version: "0.32.0", capabilities: []string{CapabilityScopedSelectors}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.32.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				err := client.See(context.Background(), SeeParams{Selector: sel})
				if err == nil || !strings.Contains(err.Error(), "needs a probe_agent") || !strings.Contains(err.Error(), "v0.32.0") {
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
				agent := keyAgent{version: "0.32.0", actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.32.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				if err := client.See(context.Background(), SeeParams{Selector: sel}); err != nil {
					t.Fatalf("See: %v", err)
				}
			})
		}
	}
}
