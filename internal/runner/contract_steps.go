package runner

import (
	"fmt"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/contract"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// agentBodyLimit is how much of a body the agent keeps per exchange (ProbeHttpLog.maxBodyBytes in the agent). A larger body arrives cut,
// so its schema cannot be checked.
const agentBodyLimit = 64 * 1024

// maxContractFindings is how many findings a failed `matches contract` step prints.
const maxContractFindings = 5

// SetContractFiles names the OpenAPI documents of contracts.openapi (already resolved against probe.yaml). They are read the first time a
// `matches contract` step runs, so a test without one never touches them.
func (e *Executor) SetContractFiles(paths []string) {
	e.contractFiles = paths
	e.contractSpec, e.contractErr = nil, nil
}

// contractSpecFor returns the loaded contract or says why there is none.
func (e *Executor) contractSpecFor() (*contract.Spec, error) {
	if e.contractSpec != nil || e.contractErr != nil {
		return e.contractSpec, e.contractErr
	}
	if len(e.contractFiles) == 0 {
		e.contractErr = fmt.Errorf("matches contract needs contracts.openapi in probe.yaml: one OpenAPI 3.x file or a list of them")
		return nil, e.contractErr
	}
	spec, err := contract.Load(e.contractFiles)
	switch {
	case err != nil:
		e.contractErr = err
	case spec.Empty():
		e.contractErr = fmt.Errorf("contracts.openapi: %s declares no operations, so there is nothing to check a response against", strings.Join(spec.Files(), ", "))
	default:
		e.contractSpec = spec
	}
	return e.contractSpec, e.contractErr
}

// headerValue reads a recorded header whatever case the app's client wrote it in.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// bodyCut reports whether the agent kept only the first part of the response body.
func bodyCut(en probelink.HTTPEntry) bool {
	return en.ResponseBytes > agentBodyLimit || en.ResponseBytes > int64(len(en.ResponseBody))
}

// contractVerdict checks one recorded exchange against the contract. ok is true only when the exchange was checked and matches. A
// response that could not be checked (no response at all, a body cut at the agent's limit, a url the contract does not declare) is
// not ok either, and the text says "not checked": it must never pass without anyone having looked.
func (e *Executor) contractVerdict(en probelink.HTTPEntry) (ok bool, text string) {
	spec, err := e.contractSpecFor()
	if err != nil {
		return false, err.Error()
	}
	if en.Error != "" || en.Status == 0 {
		return false, "not checked: the exchange has no response to check (the request failed)"
	}
	body := en.ResponseBody
	cut := bodyCut(en)
	if cut {
		// The status and the content type can still be checked; the body cannot.
		body = ""
	}
	findings := spec.CheckResponse(en.Method, en.URL, en.Status, headerValue(en.ResponseHeaders, "content-type"), body)
	var problems, unchecked []string
	for _, f := range findings {
		switch {
		case f.Severity == contract.Error:
			problems = append(problems, f.Message)
		case f.Operation == "":
			unchecked = append(unchecked, f.Message)
		}
	}
	switch {
	case len(problems) > 0:
		if len(problems) > maxContractFindings {
			more := len(problems) - maxContractFindings
			problems = append(problems[:maxContractFindings], fmt.Sprintf("and %d more", more))
		}
		return false, "does not match the contract:\n      " + sysdialog.ScrubKnown(strings.Join(problems, "\n      "))
	case len(unchecked) > 0:
		return false, "not checked: " + sysdialog.ScrubKnown(strings.Join(unchecked, "; "))
	case cut:
		return false, fmt.Sprintf("not checked: the body is cut at %d KiB in the recording (%d bytes were sent), so only the status and the content type match the contract", agentBodyLimit/1024, en.ResponseBytes)
	}
	return true, "matches the contract"
}
