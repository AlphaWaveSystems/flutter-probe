package probelink

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// FP-173: an agent that does not report CapabilityScopedSelectors would read `"Buy" in #card` with the id as plain text, so the CLI refuses a selector that
// needs it before sending, on both clients. A selector that does not need it is never gated.
func TestScopedSelectorsOnTheWire(t *testing.T) {
	needs := map[string]SelectorParam{
		"an id container":  {Kind: "positional", Text: "Buy", Container: "card", RefIsID: true},
		"an id target":     {Kind: "positional", Text: "buy", TextIsID: true, Container: "Alpha"},
		"an id anchor":     {Kind: "relational", Text: "Buy", Relation: "below", Anchor: "header", RefIsID: true},
		"a containing":     {Kind: "containing", Text: "Row", Anchor: "Alpha"},
		"an id containing": {Kind: "containing", Text: "card", TextIsID: true, Anchor: "badge", RefIsID: true},
	}
	plain := map[string]SelectorParam{
		"text":            {Kind: "text", Text: "Buy"},
		"id":              {Kind: "id", Text: "buy"},
		"positional text": {Kind: "positional", Text: "Buy", Container: "Alpha"},
		"relational text": {Kind: "relational", Text: "Buy", Relation: "below", Anchor: "Header"},
	}
	for _, wc := range wireClients {
		for name, sel := range needs {
			t.Run(wc.name+" "+name+": a capable agent gets the step", func(t *testing.T) {
				agent := keyAgent{version: "0.31.0", capabilities: []string{CapabilityScopedSelectors}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.31.0"); err != nil {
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
				if got.Selector["kind"] != sel.Kind {
					t.Errorf("kind on the wire = %v; want %q (%s)", got.Selector["kind"], sel.Kind, raw)
				}
				if sel.RefIsID && got.Selector["ref_is_id"] != true || sel.TextIsID && got.Selector["text_is_id"] != true {
					t.Errorf("the id flags are not on the wire: %s", raw)
				}
			})
			t.Run(wc.name+" "+name+": an agent without the capability is refused before sending", func(t *testing.T) {
				agent := keyAgent{version: "0.31.0", capabilities: []string{CapabilityReadText}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.31.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				err := client.See(context.Background(), SeeParams{Selector: sel})
				if err == nil || !strings.Contains(err.Error(), "needs a probe_agent") || !strings.Contains(err.Error(), "v0.31.0") {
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
				agent := keyAgent{version: "0.31.0", actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.31.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				if err := client.See(context.Background(), SeeParams{Selector: sel}); err != nil {
					t.Fatalf("See: %v", err)
				}
			})
		}
	}
}
