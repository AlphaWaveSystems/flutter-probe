package runner

import (
	"fmt"

	"github.com/alphawavesystems/flutter-probe/internal/contract"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// LintContract checks every `when ... respond` mock of prog against the OpenAPI contract spec (FP-210): that the operation exists,
// that the status and the content type are declared and that the JSON body has the shape of the response schema. It reads the
// bodies of the tests, the hooks, the recipes and the composite tests, and the steps nested in them.
//
// A disagreement is a LintFinding with Warning false; a skipped part (a schema keyword that is not checked, a url the contract does
// not declare) is a finding with Warning true, so it never fails a lint. A mock that answers with a network failure has no response
// and is not checked. Findings are in line order. The Message starts with the mock, such as `mock GET "/items/7": ...`, and names
// the contract operation and file; the Line is the mock's.
//
// A mock without a body has no content type (the agent sets `application/json` only when there is a body), so it is checked for its
// status only.
func LintContract(spec *contract.Spec, prog *parser.Program) []LintFinding {
	if spec == nil || prog == nil {
		return nil
	}
	var bodies [][]parser.Step
	for _, t := range prog.Tests {
		bodies = append(bodies, t.Body)
	}
	for _, h := range prog.Hooks {
		bodies = append(bodies, h.Body)
	}
	for _, r := range prog.Recipes {
		bodies = append(bodies, r.Body)
	}
	for _, c := range prog.CompositeTests {
		bodies = append(bodies, c.Body)
	}
	var out []LintFinding
	for _, body := range bodies {
		walkSteps(body, func(s parser.Step) {
			m, ok := s.(parser.MockBlock)
			if !ok || m.Fail {
				return
			}
			ct := ""
			if m.Body != "" {
				ct = "application/json"
			}
			for _, f := range spec.CheckResponse(m.Method, m.Path, m.Status, ct, m.Body) {
				out = append(out, LintFinding{
					Line:    m.Line,
					Warning: f.Severity != contract.Error,
					Message: fmt.Sprintf("mock %s %q: %s", m.Method, m.Path, f.Message),
				})
			}
		})
	}
	return dedupeFindings(out)
}

// LintContractSource is LintContract over ProbeScript text. The error is the parse error.
func LintContractSource(spec *contract.Spec, content string) ([]LintFinding, error) {
	prog, err := parser.ParseFile(content)
	if err != nil {
		return nil, err
	}
	return LintContract(spec, prog), nil
}
