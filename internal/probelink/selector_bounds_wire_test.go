package probelink

import (
	"context"
	"encoding/json"
	"testing"
)

// FP-314: the CLI asks probe.selector_bounds for every match (`all: true`) in every use of the call, on both clients. A probe_agent from 0.35.0 answers
// a caller that does not ask with an error when a selector matches several widgets, so a call that dropped the field would fail for every selector
// that matches more than one, and the redaction would never see the boxes of the later matches.
func TestSelectorBoundsAsksForEveryMatchOnTheWire(t *testing.T) {
	for _, wc := range wireClients {
		t.Run(wc.name, func(t *testing.T) {
			agent := keyAgent{version: "0.35.0", capabilities: []string{}, actions: make(chan json.RawMessage, 1)}
			client, done := wc.connect(t, agent)
			defer done()
			res, err := client.SelectorBounds(context.Background(), SelectorParam{Kind: "text", Text: "Card"})
			if err != nil {
				t.Fatalf("SelectorBounds: %v", err)
			}
			if res.Count != 1 || len(res.Matches) != 1 || res.Width != 3 {
				t.Errorf("the answer was not read whole: %+v", res)
			}
			var got struct {
				Selector SelectorParam `json:"selector"`
				All      *bool         `json:"all"`
			}
			raw := <-agent.actions
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("params %s: %v", raw, err)
			}
			if got.All == nil || !*got.All || got.Selector.Text != "Card" {
				t.Errorf("params %s: want the selector and all: true", raw)
			}
		})
	}
}

// A box with a missing number would decode to zeros, and a zero size reads as "nothing on screen to hide": a malformed answer must be an error.
func TestABoundsAnswerWithAnIncompleteMatchBoxIsRefused(t *testing.T) {
	for _, c := range []struct {
		name, body string
		ok         bool
	}{
		{"complete", `{"x":1,"y":2,"width":3,"height":4,"count":1,"matches":[{"x":1,"y":2,"width":3,"height":4}]}`, true},
		{"a measured zero size is a real answer", `{"x":0,"y":0,"width":0,"height":0,"count":1,"matches":[{"x":0,"y":0,"width":0,"height":0}]}`, true},
		{"an empty object", `{"x":1,"y":2,"width":3,"height":4,"count":1,"matches":[{}]}`, false},
		{"no width", `{"x":1,"y":2,"width":3,"height":4,"count":1,"matches":[{"x":1,"y":2,"height":4}]}`, false},
		{"a null number", `{"x":1,"y":2,"width":3,"height":4,"count":1,"matches":[{"x":1,"y":2,"width":null,"height":4}]}`, false},
		{"the second box is the incomplete one", `{"x":1,"y":2,"width":3,"height":4,"count":2,"matches":[{"x":1,"y":2,"width":3,"height":4},{"x":5}]}`, false},
	} {
		var res BoundsResult
		err := json.Unmarshal([]byte(c.body), &res)
		if (err == nil) != c.ok {
			t.Errorf("%s: error %v, want ok=%v", c.name, err, c.ok)
		}
	}
}
