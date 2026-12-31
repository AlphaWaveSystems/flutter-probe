package probelink

import (
	"context"
	"slices"
)

// CapabilitySmooth is reported by an agent that reads the smooth flag of a tap, type or scroll request. An agent without it
// ignores the flag and runs the step as fast as always, so the run is not refused: the CLI says so once.
const CapabilitySmooth = "smooth"

type smoothKey struct{}

// WithSmooth marks every tap, type and scroll sent with ctx (or a context derived from it) as smooth: made to be watched. It
// travels with the context, so it holds for every client a run creates, reconnects included.
func WithSmooth(ctx context.Context) context.Context {
	return context.WithValue(ctx, smoothKey{}, true)
}

func smoothFrom(ctx context.Context) bool {
	on, _ := ctx.Value(smoothKey{}).(bool)
	return on
}

// SmoothWarning is what a smooth run says about an agent that cannot do it, and "" when there is nothing to say.
func SmoothWarning(ctx context.Context, h HandshakeResult) string {
	if !smoothFrom(ctx) || slices.Contains(h.Capabilities, CapabilitySmooth) {
		return ""
	}
	return "smooth: this app's probe_agent predates it, so steps run at the usual speed; update probe_agent and rebuild the app"
}
