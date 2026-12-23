package probelink

import (
	"context"
	"encoding/json"
	"testing"
)

// scrollUntiler is the part of the clients that ProbeClient leaves out.
type scrollUntiler interface {
	ScrollUntil(ctx context.Context, direction string, sel, until *SelectorParam) error
}

func TestSmoothFlagGoesOnTapTypeAndScrollOnly(t *testing.T) {
	sel := SelectorParam{Kind: "id", Text: "#a"}
	steps := map[string]struct {
		send func(context.Context, ProbeClient) error
		want bool
	}{
		"tap":    {func(ctx context.Context, c ProbeClient) error { return c.Tap(ctx, sel) }, true},
		"type":   {func(ctx context.Context, c ProbeClient) error { return c.TypeText(ctx, sel, "x") }, true},
		"scroll": {func(ctx context.Context, c ProbeClient) error { return c.Scroll(ctx, "down", nil) }, true},
		"scroll until": {func(ctx context.Context, c ProbeClient) error {
			return c.(scrollUntiler).ScrollUntil(ctx, "down", nil, &sel)
		}, true},
		"double tap": {func(ctx context.Context, c ProbeClient) error { return c.DoubleTap(ctx, sel) }, false},
		"long press": {func(ctx context.Context, c ProbeClient) error { return c.LongPress(ctx, sel) }, false},
	}
	for _, wc := range wireClients {
		for name, step := range steps {
			for _, smooth := range []bool{false, true} {
				ctx := context.Background()
				if smooth {
					ctx = WithSmooth(ctx)
				}
				params := sentParams(t, wc, func(c ProbeClient) error { return step.send(ctx, c) })
				if got := params["smooth"] == true; got != (smooth && step.want) {
					t.Errorf("%s, %s, smooth=%v: sent %v", wc.name, name, smooth, params)
				}
			}
		}
	}
}

func TestSmoothWarning(t *testing.T) {
	old := HandshakeResult{Capabilities: []string{"press_key"}}
	current := HandshakeResult{Capabilities: []string{CapabilitySmooth}}
	on := WithSmooth(context.Background())
	if w := SmoothWarning(context.Background(), old); w != "" {
		t.Errorf("not smooth: %q", w)
	}
	if w := SmoothWarning(on, current); w != "" {
		t.Errorf("capable agent: %q", w)
	}
	if w := SmoothWarning(on, old); w == "" {
		t.Error("old agent: no warning")
	}
}

// sentParams runs send against a fake agent and returns the params of the request it received.
func sentParams(t *testing.T, wc wireClient, send func(ProbeClient) error) map[string]any {
	t.Helper()
	agent := keyAgent{version: "0.35.0", actions: make(chan json.RawMessage, 1)}
	client, done := wc.connect(t, agent)
	defer done()
	if err := send(client); err != nil {
		t.Fatalf("%s: %v", wc.name, err)
	}
	var params map[string]any
	select {
	case raw := <-agent.actions:
		if err := json.Unmarshal(raw, &params); err != nil {
			t.Fatalf("%s: %v", wc.name, err)
		}
	default:
		t.Fatalf("%s: the agent received no request", wc.name)
	}
	return params
}
