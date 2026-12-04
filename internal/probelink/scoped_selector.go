package probelink

import (
	"bytes"
	"encoding/json"
)

// CapabilityScopedSelectors is reported by an agent that reads an #id as the operand of a scoped selector (`"Buy" in #card`, `"Row" below #header`) and
// resolves the `containing` selector (`#card containing "Sale"`). An agent without it ignores the fields that say so and would match the id as plain text, or
// act on the wrong widget, so the CLI refuses a step that needs it before sending.
const CapabilityScopedSelectors = "scoped_selectors"

// needsScopedSelectors reports whether the params of a call carry a selector only an agent with CapabilityScopedSelectors reads. It looks for the fields
// themselves, so every verb that takes a selector is covered in one place.
func needsScopedSelectors(params json.RawMessage) bool {
	for _, marker := range [][]byte{[]byte(`"text_is_id":true`), []byte(`"ref_is_id":true`), []byte(`"kind":"containing"`)} {
		if bytes.Contains(params, marker) {
			return true
		}
	}
	return false
}

// checkScopedSelectors returns the refusal for a call whose selector needs CapabilityScopedSelectors the agent does not report, and nil otherwise.
func checkScopedSelectors(h *HandshakeResult, params json.RawMessage) error {
	if !needsScopedSelectors(params) {
		return nil
	}
	return checkCapability(h, CapabilityScopedSelectors, "a selector with an #id inside \"in\", below/above/left of/right of or containing", "the release that adds scoped selectors")
}
