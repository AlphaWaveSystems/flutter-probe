package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/contract"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// The contract column of the Network tab: each recorded exchange is checked, here in Studio and offline, against the OpenAPI document(s)
// of contracts.openapi in the workspace's probe.yaml, with the same checker that `see response ... matches contract` runs
// (internal/contract). A row carries a state and a reason and nothing else of the check: a finding's own text quotes values of the
// response body (a rejected value, a property name, a parse error), so it is never sent to the page. The reason is built from fixed
// phrases, the operation of the contract and the body path (read through the redactor).

// The states of NetRow.Contract. They are the vocabulary of the runner's `matches contract` step, in one word each: it prints "matches
// the contract", "does not match the contract" and "not checked". An empty state means the workspace has no contract.
const (
	contractOK         = "ok"
	contractViolation  = "violation"
	contractNotChecked = "not_checked"
)

const (
	netMaxContractReason = 200
	// netAgentBodyLimit is how much of a body the agent keeps (see the runner): a larger one arrives cut and cannot be checked.
	netAgentBodyLimit = 64 * 1024
)

const (
	reasonLoadFailed = "not checked: the contract could not be loaded; check contracts.openapi in probe.yaml"
	reasonNoResponse = "not checked: the exchange has no response to check (the request failed)"
	reasonNoOp       = "not checked: no operation in the contract matches this request"
	reasonCutBody    = "not checked: the body is cut at 64 KiB in the recording, so only the status and the content type were checked"
)

// contractStatus checks one recorded exchange and returns its state and reason. Like the runner, an exchange that could not be checked
// (no response, a body cut at the agent's limit, a url the contract does not declare) is "not checked" and never "ok".
func contractStatus(spec *contract.Spec, e probelink.HTTPEntry) (state, reason string) {
	if spec == nil {
		return contractNotChecked, reasonLoadFailed
	}
	if e.Error != "" || e.Status == 0 {
		return contractNotChecked, reasonNoResponse
	}
	body := e.ResponseBody
	cut := e.ResponseBytes > netAgentBodyLimit || e.ResponseBytes > int64(len(e.ResponseBody))
	if cut {
		body = "" // the status and the content type can still be checked; the body cannot
	}
	findings := spec.CheckResponse(e.Method, e.URL, e.Status, headerValue(e.ResponseHeaders, "content-type"), body)
	var errs []contract.Finding
	unmatched := false
	for _, f := range findings {
		switch {
		case f.Severity == contract.Error:
			errs = append(errs, f)
		case f.Operation == "":
			unmatched = true
		}
	}
	switch {
	case len(errs) > 0:
		reason := violationReason(errs[0])
		if len(errs) > 1 {
			reason += " (and " + strconv.Itoa(len(errs)-1) + " more)"
		}
		return contractViolation, capRunes(reason, netMaxContractReason)
	case unmatched:
		return contractNotChecked, reasonNoOp
	case cut:
		return contractNotChecked, reasonCutBody
	}
	return contractOK, "matches the contract"
}

// pointerSafe is a body path that is only names and indexes. A path with anything else (a key that is an address or a token) is not shown.
var pointerSafe = regexp.MustCompile(`^\$[A-Za-z0-9_.\[\]-]{0,60}$`)

// violationReason says what is wrong without quoting any value of the response: a fixed phrase for the kind of finding, the contract's
// own operation, and the body path.
func violationReason(f contract.Finding) string {
	msg := f.Message
	if f.Operation != "" {
		where := ""
		if f.Pointer != "" {
			where = " at " + f.Pointer
		}
		msg = strings.TrimPrefix(msg, f.Operation+" ("+f.Spec+")"+where+": ")
	}
	var what string
	switch {
	case strings.HasPrefix(msg, "the contract declares no "):
		what = "the contract declares no operation for this method"
	case strings.Contains(msg, "declares no responses"):
		what = "the operation declares no responses"
	case strings.Contains(msg, "declares no response body"):
		what = "the status declares no response body"
	case strings.HasPrefix(msg, "status ") && strings.Contains(msg, "is not declared"):
		what = "the status is not declared"
	case strings.HasPrefix(msg, "content type "):
		what = "the content type is not declared"
	case strings.HasPrefix(msg, "the body is not valid JSON"):
		what = "the body is not valid JSON"
	case strings.HasPrefix(msg, "the body has more problems"):
		what = "the body has more problems than shown"
	case strings.HasPrefix(msg, "expected "):
		what = "a value has the wrong type"
	case strings.HasPrefix(msg, "required property "):
		what = "a required property is missing"
	case strings.HasPrefix(msg, "property ") && strings.HasSuffix(msg, "is not declared in the schema"):
		what = "a property is not declared in the schema"
	case strings.Contains(msg, "is not one of the declared values"), strings.Contains(msg, "is not the declared constant"):
		what = "a value is not one the contract declares"
	case strings.Contains(msg, "does not match the pattern"):
		what = "a value does not match its pattern"
	case strings.Contains(msg, "the minimum"), strings.Contains(msg, "the maximum"), strings.Contains(msg, "must be greater than"), strings.Contains(msg, "must be less than"):
		what = "a number is out of range"
	case strings.HasPrefix(msg, "the array has"):
		what = "the array length is out of range"
	case strings.HasPrefix(msg, "the text has"):
		what = "the text length is out of range"
	default:
		what = "the response does not match the contract"
	}
	out := what
	if f.Pointer != "" && pointerSafe.MatchString(hideLongNames(f.Pointer)) && f.Pointer == hideLongNames(f.Pointer) {
		out += " at " + f.Pointer
	}
	if op := f.Operation; op != "" {
		out += " (" + capRunes(op, 80) + ")"
	}
	return "does not match the contract: " + out
}
