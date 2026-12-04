package probelink

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCapabilityReadTextName(t *testing.T) {
	if CapabilityReadText != "read_text" || MethodReadText != "probe.read_text" {
		t.Errorf("capability %q, method %q; want the names probe_agent uses", CapabilityReadText, MethodReadText)
	}
}

func TestReadText(t *testing.T) {
	sel := SelectorParam{Kind: "id", Text: "total"}
	for _, tc := range []struct {
		name    string
		h       *HandshakeResult
		reply   string
		want    string
		wantErr string
		calls   int
	}{
		{"agent with the capability", &HandshakeResult{AgentVersion: "0.31.0", Capabilities: []string{CapabilityReadText}}, `{"text":"Total: 42"}`, "Total: 42", "", 1},
		{"empty text", &HandshakeResult{Capabilities: []string{CapabilityReadText}}, `{"text":""}`, "", "", 1},
		{"agent without it is refused before any call", &HandshakeResult{AgentVersion: "0.30.0", Capabilities: []string{CapabilityPointInput}}, `{}`, "", "update probe_agent", 0},
		{"no handshake is refused", nil, `{}`, "", "store text of a widget", 0},
		{"unreadable answer", &HandshakeResult{Capabilities: []string{CapabilityReadText}}, `"x"`, "", "not readable", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			call := func(_ context.Context, method string, params any) (json.RawMessage, error) {
				calls++
				if method != MethodReadText {
					t.Errorf("method %q", method)
				}
				if p, ok := params.(ReadTextParams); !ok || p.Selector != sel {
					t.Errorf("params %+v", params)
				}
				return json.RawMessage(tc.reply), nil
			}
			got, err := readText(context.Background(), tc.h, call, sel)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v; want it to contain %q", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || calls != tc.calls {
				t.Errorf("got %q after %d calls; want %q after %d", got, calls, tc.want, tc.calls)
			}
		})
	}
}
