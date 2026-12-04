package main

import (
	"github.com/alphawavesystems/flutter-probe/internal/netredact"
)

// The redactor for recorded backend traffic lives in internal/netredact, where the CLI, the recorder, the contract export and the MCP
// server use the same rules. This file is Studio's seam to it: the wire types the page reads (their names and JSON shape are part of
// the Wails bindings, so they stay here) and the calls that convert to them. Everything Studio shows of an exchange passes through it,
// in Go, before it reaches the page.

// NetHeader is one header as it is shown: the name, and the value unless the name is in a secret family.
type NetHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// NetBody is a body as it is shown. Kind is "empty", "text", "binary" (the size only) or "large" (over 1 MB: the size only).
type NetBody struct {
	Kind      string `json:"kind"`
	Text      string `json:"text,omitempty"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated,omitempty"`
}

const (
	netMaxError   = netredact.MaxError
	netMaxMethod  = netredact.MaxMethod
	netMaxHeaders = netredact.MaxHeaders
	netMaxURL     = netredact.MaxURL
	netNotShown   = netredact.NotShown
	netBodyShown  = netredact.BodyShown
)

type netBudget = netredact.Budget

func newNetBudget() *netBudget { return netredact.NewBudget() }

func netHeaders(in []netredact.Header) []NetHeader {
	out := make([]NetHeader, len(in)) // never nil: the page reads it as a list
	for i, h := range in {
		out[i] = NetHeader(h)
	}
	return out
}

// redactHeaders returns the headers sorted by name, at most 100 of them, with the number that were not shown.
func redactHeaders(h map[string]string) ([]NetHeader, int) {
	out, more := netredact.RedactHeaders(h)
	return netHeaders(out), more
}

// redactHeadersBudget is redactHeaders with the budget of one exchange.
func redactHeadersBudget(h map[string]string, b *netBudget) ([]NetHeader, int) {
	out, more := netredact.RedactHeadersBudget(h, b)
	return netHeaders(out), more
}

// redactBodyBudget is redactBody with the budget of one exchange.
func redactBodyBudget(body string, reported int64, contentType string, b *netBudget) NetBody {
	return NetBody(netredact.RedactBodyBudget(body, reported, contentType, b))
}

func redactURL(raw string) string                      { return netredact.RedactURL(raw) }
func redactErrorText(s string, max int) string         { return netredact.RedactErrorText(s, max) }
func shortText(s string, max int) string               { return netredact.ShortText(s, max) }
func headerValue(h map[string]string, n string) string { return netredact.HeaderValue(h, n) }
func hideLongNames(s string) string                    { return netredact.HideLongNames(s) }
func isSecretName(name string) bool                    { return netredact.IsSecretName(name) }
func luhn(digits string) bool                          { return netredact.Luhn(digits) }
