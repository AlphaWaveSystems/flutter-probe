package main

import (
	"strings"
	"testing"
)

func TestGateShapesReachEveryOutboundPath(t *testing.T) {
	in := "pay with 4111 1111 1111 1111 using eyJhbGci.eyJzdWIi.abc123"
	out := outbound(in)
	if strings.Contains(out, "4111") || strings.Contains(out, "eyJhbGci") {
		t.Fatalf("outbound leaked: %q", out)
	}
}
