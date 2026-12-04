package probelink

import (
	"context"
	"encoding/json"
	"fmt"
)

// CapabilityPointInput is reported by an agent that takes the pointer methods (tap_at, long_press_at, swipe_at) with
// `unit: "percent"`, a share of the view's size, and that settles after them. An agent without it would read a percent as pixels,
// so the CLI refuses a point step rather than touch the wrong place.
const CapabilityPointInput = "point_input"

// Method names of the pointer methods, also used by the device view.
const (
	MethodTapAt       = "probe.tap_at"
	MethodLongPressAt = "probe.long_press_at"
	MethodSwipeAt     = "probe.swipe_at"
)

// PointKind says which pointer gesture a PointerParams describes.
type PointKind string

const (
	PointTap       PointKind = "tap"
	PointDoubleTap PointKind = "double_tap"
	PointLongPress PointKind = "long_press"
	PointSwipe     PointKind = "swipe"
)

// PointerParams is a gesture at a point (FP-169). X, Y (and X2, Y2 for a swipe) are logical pixels from the top-left of the
// screen, or a share from 0 to 100 when Percent is set. With Selector set, X and Y are a percent of that element (a tap,
// double tap or long press only): the element's bounds are read first and the point is worked out from them.
type PointerParams struct {
	Kind       PointKind
	X, Y       float64
	X2, Y2     float64
	Percent    bool
	DurationMs int
	Selector   *SelectorParam
}

func checkPointInput(h *HandshakeResult) error {
	return checkCapability(h, CapabilityPointInput, "a tap, long press or swipe at a point", "the release that adds point input")
}

// pointerAt sends the gesture p through call. bounds reads an element's box for the element-relative form.
func pointerAt(ctx context.Context, h *HandshakeResult, call func(ctx context.Context, method string, params any) (json.RawMessage, error),
	bounds func(ctx context.Context, sel SelectorParam) (BoundsResult, error), p PointerParams) error {
	if err := checkPointInput(h); err != nil {
		return err
	}
	x, y, percent := p.X, p.Y, p.Percent
	if p.Selector != nil {
		if !percent {
			return fmt.Errorf("a point inside an element is a percent of it")
		}
		b, err := bounds(ctx, *p.Selector)
		if err != nil {
			return err
		}
		x = b.X + b.Width*p.X/100
		y = b.Y + b.Height*p.Y/100
		percent = false
	}
	unit := "px"
	if percent {
		unit = "percent"
	}
	switch p.Kind {
	case PointTap:
		_, err := call(ctx, MethodTapAt, map[string]any{"x": x, "y": y, "unit": unit})
		return err
	case PointDoubleTap:
		for i := 0; i < 2; i++ {
			if _, err := call(ctx, MethodTapAt, map[string]any{"x": x, "y": y, "unit": unit}); err != nil {
				return err
			}
		}
		return nil
	case PointLongPress:
		_, err := call(ctx, MethodLongPressAt, map[string]any{"x": x, "y": y, "unit": unit})
		return err
	case PointSwipe:
		params := map[string]any{"x1": x, "y1": y, "x2": p.X2, "y2": p.Y2, "unit": unit}
		if p.DurationMs > 0 {
			params["durationMs"] = p.DurationMs
		}
		_, err := call(ctx, MethodSwipeAt, params)
		return err
	}
	return fmt.Errorf("unknown pointer gesture %q", p.Kind)
}

// PointerAt runs a gesture at a point; see PointerParams.
func (c *Client) PointerAt(ctx context.Context, p PointerParams) error {
	c.mu.Lock()
	h := c.handshake
	c.mu.Unlock()
	return pointerAt(ctx, h, c.Call, c.SelectorBounds, p)
}

// PointerAt runs a gesture at a point; see PointerParams.
func (c *HTTPClient) PointerAt(ctx context.Context, p PointerParams) error {
	c.mu.Lock()
	h := c.handshake
	c.mu.Unlock()
	return pointerAt(ctx, h, c.Call, c.SelectorBounds, p)
}
