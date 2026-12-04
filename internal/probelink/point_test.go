package probelink

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type sentCall struct {
	method string
	params map[string]any
}

func pointerHarness(sent *[]sentCall) (func(context.Context, string, any) (json.RawMessage, error), func(context.Context, SelectorParam) (BoundsResult, error)) {
	call := func(_ context.Context, method string, params any) (json.RawMessage, error) {
		*sent = append(*sent, sentCall{method, params.(map[string]any)})
		return nil, nil
	}
	bounds := func(context.Context, SelectorParam) (BoundsResult, error) {
		return BoundsResult{X: 100, Y: 200, Width: 200, Height: 100}, nil
	}
	return call, bounds
}

func TestCapabilityPointInputName(t *testing.T) {
	if CapabilityPointInput != "point_input" {
		t.Errorf("CapabilityPointInput = %q; want point_input, the name probe_agent reports", CapabilityPointInput)
	}
}

func TestPointerAt(t *testing.T) {
	h := &HandshakeResult{AgentVersion: "0.31.0", Capabilities: []string{CapabilityPointInput}}
	sel := &SelectorParam{Kind: "text", Text: "Item"}
	for _, tc := range []struct {
		name string
		p    PointerParams
		want []sentCall
	}{
		{"tap percent", PointerParams{Kind: PointTap, X: 50, Y: 25, Percent: true},
			[]sentCall{{MethodTapAt, map[string]any{"x": 50.0, "y": 25.0, "unit": "percent"}}}},
		{"tap pixels", PointerParams{Kind: PointTap, X: 120, Y: 300},
			[]sentCall{{MethodTapAt, map[string]any{"x": 120.0, "y": 300.0, "unit": "px"}}}},
		{"double tap is two taps", PointerParams{Kind: PointDoubleTap, X: 1, Y: 2},
			[]sentCall{{MethodTapAt, map[string]any{"x": 1.0, "y": 2.0, "unit": "px"}}, {MethodTapAt, map[string]any{"x": 1.0, "y": 2.0, "unit": "px"}}}},
		{"long press", PointerParams{Kind: PointLongPress, X: 10, Y: 90, Percent: true},
			[]sentCall{{MethodLongPressAt, map[string]any{"x": 10.0, "y": 90.0, "unit": "percent"}}}},
		{"swipe with a duration", PointerParams{Kind: PointSwipe, X: 50, Y: 80, X2: 50, Y2: 20, Percent: true, DurationMs: 500},
			[]sentCall{{MethodSwipeAt, map[string]any{"x1": 50.0, "y1": 80.0, "x2": 50.0, "y2": 20.0, "unit": "percent", "durationMs": 500}}}},
		{"swipe without a duration leaves it out", PointerParams{Kind: PointSwipe, X: 1, Y: 2, X2: 3, Y2: 4},
			[]sentCall{{MethodSwipeAt, map[string]any{"x1": 1.0, "y1": 2.0, "x2": 3.0, "y2": 4.0, "unit": "px"}}}},
		// the element is at (100,200) size 200x100: 90%,50% is (280, 250) in pixels
		{"a point inside an element is worked out from its bounds", PointerParams{Kind: PointLongPress, X: 90, Y: 50, Percent: true, Selector: sel},
			[]sentCall{{MethodLongPressAt, map[string]any{"x": 280.0, "y": 250.0, "unit": "px"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []sentCall
			call, bounds := pointerHarness(&sent)
			if err := pointerAt(context.Background(), h, call, bounds, tc.p); err != nil {
				t.Fatal(err)
			}
			// numbers in the fake are not round-tripped through JSON, so compare through it
			if !reflect.DeepEqual(normalize(t, sent), normalize(t, tc.want)) {
				t.Errorf("sent %v; want %v", sent, tc.want)
			}
		})
	}
}

func normalize(t *testing.T, calls []sentCall) string {
	t.Helper()
	b, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPointerAtRefusals(t *testing.T) {
	var sent []sentCall
	call, bounds := pointerHarness(&sent)
	for name, h := range map[string]*HandshakeResult{
		"no handshake":       nil,
		"no capability":      {AgentVersion: "0.30.0"},
		"other capabilities": {AgentVersion: "0.30.0", Capabilities: []string{CapabilitySwipeFrom}},
	} {
		err := pointerAt(context.Background(), h, call, bounds, PointerParams{Kind: PointTap, X: 1, Y: 1})
		if err == nil || !strings.Contains(err.Error(), "needs a probe_agent") {
			t.Errorf("%s: %v; want the update refusal", name, err)
		}
	}
	h := &HandshakeResult{Capabilities: []string{CapabilityPointInput}}
	if err := pointerAt(context.Background(), h, call, bounds, PointerParams{Kind: PointTap, X: 1, Y: 1, Selector: &SelectorParam{}}); err == nil {
		t.Error("a pixel point inside an element: want an error")
	}
	if err := pointerAt(context.Background(), h, call, bounds, PointerParams{Kind: "wave"}); err == nil {
		t.Error("an unknown gesture: want an error")
	}
	if len(sent) != 0 {
		t.Errorf("sent %v; want nothing sent for a refused step", sent)
	}
}
