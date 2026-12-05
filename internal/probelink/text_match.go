package probelink

import (
	"bytes"
	"encoding/json"
)

// CapabilityTextMatch is reported by an agent that reads the `match` field of a selector (`exact "Item 1"`, `regex "Item \\d+"`, `--match-whole`). An agent
// without it ignores the field and compares the text as a substring, so a step that asks for a whole-text or a regular-expression match could tap or pass on
// the wrong widget ("Item 1" also finds "Item 10"). The CLI refuses such a step before sending it.
const CapabilityTextMatch = "text_match"

// needsTextMatch reports whether the params of a call carry a selector only an agent with CapabilityTextMatch reads. It looks for the field itself, so every
// verb that takes a selector is covered in one place.
func needsTextMatch(params json.RawMessage) bool {
	for _, marker := range [][]byte{[]byte(`"match":"exact"`), []byte(`"match":"regex"`)} {
		if bytes.Contains(params, marker) {
			return true
		}
	}
	return false
}

// checkTextMatch returns the refusal for a call whose selector needs CapabilityTextMatch the agent does not report, and nil otherwise.
func checkTextMatch(h *HandshakeResult, params json.RawMessage) error {
	if !needsTextMatch(params) {
		return nil
	}
	return checkCapability(h, CapabilityTextMatch, "a selector with exact \"...\" or regex \"...\" (or --match-whole)", "the release that adds exact and regex text selectors")
}
