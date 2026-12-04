package runner

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/contract"
)

// CheckExchange is the check of the `matches contract` step and of the MCP tool contract_check: each state, with the step's text.
func TestCheckExchangeStates(t *testing.T) {
	spec, err := contract.Load(writeContract(t))
	if err != nil {
		t.Fatal(err)
	}
	good := orders(200, "application/json", `{"items":[{"id":1,"total":2.5}]}`)
	bad := orders(200, "application/json", `{"items":[{"id":"x","total":2.5}]}`)
	failed := orders(0, "", "")
	failed.Error = "boom"
	cut := good
	cut.ResponseBytes = agentBodyLimit + 1
	other := orders(200, "application/json", "{}")
	other.URL = "https://api.example.com/other"

	cases := []struct {
		name  string
		v     ExchangeVerdict
		state string
		text  string
		prob  int
		unch  int
	}{
		{"match", CheckExchange(spec, good), VerdictMatch, "matches the contract", 0, 0},
		{"mismatch", CheckExchange(spec, bad), VerdictMismatch, "does not match the contract:", 1, 0},
		{"failed request", CheckExchange(spec, failed), VerdictNotChecked, "not checked: the exchange has no response", 0, 1},
		{"body cut", CheckExchange(spec, cut), VerdictNotChecked, "not checked: the body is cut at 64 KiB", 0, 1},
		{"url not declared", CheckExchange(spec, other), VerdictNotChecked, "not checked: no operation in the contract matches", 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.v.State != tc.state || !strings.HasPrefix(tc.v.Text, tc.text) || len(tc.v.Problems) != tc.prob || len(tc.v.Unchecked) != tc.unch {
				t.Errorf("verdict = %+v, want state %s, text %q, %d problem(s), %d unchecked", tc.v, tc.state, tc.text, tc.prob, tc.unch)
			}
		})
	}
	if p := CheckExchange(spec, bad).Problems[0]; p.Pointer != "$.items[0].id" || p.Operation == "" {
		t.Errorf("problem = %+v", p)
	}
}
