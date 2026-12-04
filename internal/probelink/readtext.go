package probelink

import (
	"context"
	"encoding/json"
	"fmt"
)

// CapabilityReadText is reported by an agent that answers probe.read_text with the text a widget shows. An agent without it
// has no such method, so the CLI refuses a `store text of` step instead of storing an empty value.
const CapabilityReadText = "read_text"

// MethodReadText reads the text of the first widget a selector matches.
const MethodReadText = "probe.read_text"

// ReadTextParams names the widget whose text is read.
type ReadTextParams struct {
	Selector SelectorParam `json:"selector"`
}

type readTextResult struct {
	Text string `json:"text"`
}

func readText(ctx context.Context, h *HandshakeResult, call func(ctx context.Context, method string, params any) (json.RawMessage, error), sel SelectorParam) (string, error) {
	if err := checkCapability(h, CapabilityReadText, "store text of a widget", "the release that adds reading a widget's text"); err != nil {
		return "", err
	}
	raw, err := call(ctx, MethodReadText, ReadTextParams{Selector: sel})
	if err != nil {
		return "", err
	}
	var res readTextResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("read text: the agent's answer is not readable: %w", err)
	}
	return res.Text, nil
}

// ReadText returns the text the widget sel matches shows.
func (c *Client) ReadText(ctx context.Context, sel SelectorParam) (string, error) {
	c.mu.Lock()
	h := c.handshake
	c.mu.Unlock()
	return readText(ctx, h, c.Call, sel)
}

// ReadText returns the text the widget sel matches shows.
func (c *HTTPClient) ReadText(ctx context.Context, sel SelectorParam) (string, error) {
	c.mu.Lock()
	h := c.handshake
	c.mu.Unlock()
	return readText(ctx, h, c.Call, sel)
}
