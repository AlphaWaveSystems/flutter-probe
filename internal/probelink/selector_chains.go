package probelink

import (
	"bytes"
	"encoding/json"
)

// CapabilitySelectorChains is reported by an agent that reads the `chain` and `also` fields of a selector (FP-241): `"Buy" in #row in #list` (a container inside
// a container, at any depth) and `#card containing "A" and "B"` (a widget that holds several things). An agent without it ignores the fields and finds the
// widget by the first container or the first operand alone, so a step could act on a widget outside the list or on a card that holds only one of the two. The
// CLI refuses such a step before sending it.
const CapabilitySelectorChains = "selector_chains"

// needsSelectorChains reports whether the params of a call carry a selector with further scopes. It looks for the fields themselves, so every verb that takes a
// selector is covered in one place.
func needsSelectorChains(params json.RawMessage) bool {
	return bytes.Contains(params, []byte(`"chain":[`)) || bytes.Contains(params, []byte(`"also":[`))
}

// checkSelectorChains returns the refusal for a call whose selector needs CapabilitySelectorChains the agent does not report, and nil otherwise.
func checkSelectorChains(h *HandshakeResult, params json.RawMessage) error {
	if !needsSelectorChains(params) {
		return nil
	}
	return checkCapability(h, CapabilitySelectorChains, "a selector with several scopes (\"Buy\" in \"Row\" in #list, #card containing \"A\" and \"B\")", "the release that adds chained scoped selectors")
}
