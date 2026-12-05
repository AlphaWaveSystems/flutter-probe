package probelink

import (
	"bytes"
	"encoding/json"
)

// CapabilitySelectorState is reported by an agent that reads the `state_filter` field of a selector (`tap "Save" enabled`, `tap #agree checked`). An agent
// without it ignores the field and finds every widget the selector names, so a step that asks for the enabled one could tap the disabled twin. The CLI refuses
// such a step before sending it.
const CapabilitySelectorState = "selector_state"

// needsSelectorState reports whether the params of a call carry a selector with a state filter. It looks for the field itself, so every verb that takes a
// selector is covered in one place.
func needsSelectorState(params json.RawMessage) bool {
	return bytes.Contains(params, []byte(`"state_filter":"`))
}

// checkSelectorState returns the refusal for a call whose selector needs CapabilitySelectorState the agent does not report, and nil otherwise.
func checkSelectorState(h *HandshakeResult, params json.RawMessage) error {
	if !needsSelectorState(params) {
		return nil
	}
	return checkCapability(h, CapabilitySelectorState, "a selector with a state (tap \"Save\" enabled, tap #agree checked)", "the release that adds state filters on selectors")
}
