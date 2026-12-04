package probelink

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// `see ... is selected` and `see appearance dark` need an agent that knows the two checks: one that does not answers ok for every element, so the
// CLI sends them only to an agent that reports CapabilitySeeSelected, on both clients, and refuses them before sending to any other.
func TestSeeSelectedAndAppearanceOnTheWire(t *testing.T) {
	selector := SelectorParam{Kind: "text", Text: "Home"}
	for _, wc := range wireClients {
		for _, check := range []string{"selected", "appearance"} {
			params := SeeParams{Selector: selector, Check: check}
			if check == "appearance" {
				params = SeeParams{Check: check, CheckVal: "dark"}
			}
			t.Run(wc.name+" "+check+": a capable agent gets the step", func(t *testing.T) {
				agent := keyAgent{version: "0.32.0", capabilities: []string{CapabilitySeeSelected}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.32.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				if err := client.See(context.Background(), params); err != nil {
					t.Fatalf("See: %v", err)
				}
				var got map[string]any
				if err := json.Unmarshal(<-agent.actions, &got); err != nil {
					t.Fatal(err)
				}
				if got["check"] != check {
					t.Errorf("check on the wire = %v; want %q", got["check"], check)
				}
				if check == "appearance" && got["check_val"] != "dark" {
					t.Errorf("check_val on the wire = %v; want dark", got["check_val"])
				}
			})

			t.Run(wc.name+" "+check+": an agent without the capability is refused before sending", func(t *testing.T) {
				agent := keyAgent{version: "0.32.0", capabilities: []string{CapabilitySeeFilled}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if _, err := client.Handshake(context.Background(), "0.32.0"); err != nil {
					t.Fatalf("Handshake: %v", err)
				}
				err := client.See(context.Background(), params)
				if err == nil || !strings.Contains(err.Error(), "see ... is selected / see appearance needs a probe_agent") {
					t.Errorf("See: %v; want a refusal that names the step", err)
				}
				select {
				case raw := <-agent.actions:
					t.Errorf("the agent received %s; want nothing sent", raw)
				default:
				}
			})

			t.Run(wc.name+" "+check+": without a handshake it is refused", func(t *testing.T) {
				agent := keyAgent{version: "0.32.0", capabilities: []string{CapabilitySeeSelected}, actions: make(chan json.RawMessage, 1)}
				client, done := wc.connect(t, agent)
				defer done()
				if err := client.See(context.Background(), params); err == nil {
					t.Error("See without a handshake: want a refusal")
				}
				select {
				case raw := <-agent.actions:
					t.Errorf("the agent received %s; want nothing sent", raw)
				default:
				}
			})
		}
	}
}
