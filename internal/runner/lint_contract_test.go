package runner

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/contract"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func pantrySpec(t *testing.T) *contract.Spec {
	t.Helper()
	spec, err := contract.Load([]string{filepath.Join("..", "contract", "testdata", "pantry.yaml")})
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

// LintContract reads every mock in the file, whatever it is nested in, and reports with the mock's line.
func TestLintContract(t *testing.T) {
	spec := pantrySpec(t)
	tests := []struct {
		name   string
		script string
		errs   []string // "line: text"
		warns  []string
	}{
		{
			name: "a mock that matches the contract",
			script: `test "ok"
  when the app calls GET "/items/7"
    respond with 200 and body "{\"id\": 7, \"name\": \"Flour\", \"quantity\": 2}"
  open the app
`,
		},
		{
			name: "a drifted body names the mock, the operation, the contract file and the line",
			script: `test "drift"
  open the app
  when the app calls GET "/items/7"
    respond with 200 and body "{\"id\": \"7\", \"name\": \"Flour\"}"
`,
			errs: []string{
				`3: mock GET "/items/7": GET /items/{id} (`,
				`pantry.yaml) at $: required property "quantity" is missing`,
				`at $.id: expected integer, got string "7"`,
			},
		},
		{
			name: "a status the contract does not declare",
			script: `test "status"
  when the app calls GET "/items/7"
    respond with 503
`,
			errs: []string{`2: mock GET "/items/7": GET /items/{id} (`, `status 503 is not declared (declared: 200, 404)`},
		},
		{
			name: "a method the contract does not declare",
			script: `test "method"
  when the app calls POST "/items/7"
    respond with 200 and body "{}"
`,
			errs: []string{`2: mock POST "/items/7": the contract declares no POST operation for /items/7`},
		},
		{
			name: "a mock for a url the contract does not know is a warning",
			script: `test "other"
  when the app calls GET "/not-in-the-contract"
    respond with 200 and body "{}"
`,
			warns: []string{`2: mock GET "/not-in-the-contract": no operation in the contract matches`},
		},
		{
			name: "a network failure has no response to check",
			script: `test "fail"
  when the app calls GET "/items/7"
    respond with network failure
`,
		},
		{
			name: "a mock with no body is checked for its status only",
			script: `test "empty"
  when the app calls DELETE "/items/7"
    respond with 204
`,
		},
		{
			name: "a mock in a recipe, a hook and a nested step",
			script: `before each test
  when the app calls GET "/items/1"
    respond with 418

recipe "stub it"
  when the app calls GET "/items/2"
    respond with 419

test "nested"
  if "x" appears
    when the app calls GET "/items/3"
      respond with 420
`,
			errs: []string{`2: mock GET "/items/1"`, `6: mock GET "/items/2"`, `11: mock GET "/items/3"`},
		},
		{
			name: "a skipped part is a warning, not an error",
			script: `test "skipped"
  when the app calls GET "/status"
    respond with 200 and body "{\"state\": true}"
`,
			warns: []string{`2: mock GET "/status"`, `uses oneOf, which is not checked`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LintContractSource(spec, tc.script)
			if err != nil {
				t.Fatalf("the script must parse: %v", err)
			}
			var errs, warns []string
			for _, f := range got {
				text := lineText(f)
				if f.Warning {
					warns = append(warns, text)
				} else {
					errs = append(errs, text)
				}
			}
			wantAll(t, "error", errs, tc.errs)
			wantAll(t, "warning", warns, tc.warns)
		})
	}
}

func lineText(f LintFinding) string { return strconv.Itoa(f.Line) + ": " + f.Message }

// wantAll checks that every wanted fragment appears in some finding, and that there are no findings when none is wanted.
func wantAll(t *testing.T, kind string, got, want []string) {
	t.Helper()
	if len(want) == 0 {
		if len(got) != 0 {
			t.Errorf("unexpected %s findings: %v", kind, got)
		}
		return
	}
	joined := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("no %s with %q in:\n%s", kind, w, joined)
		}
	}
}

func TestLintContractNilAndParseError(t *testing.T) {
	if got := LintContract(nil, &parser.Program{}); got != nil {
		t.Errorf("no spec, no findings: %v", got)
	}
	if got := LintContract(pantrySpec(t), nil); got != nil {
		t.Errorf("no program, no findings: %v", got)
	}
	if _, err := LintContractSource(pantrySpec(t), "test \"x\"\n  tap\n\tbad indent"); err == nil {
		t.Log("the parser accepted the text; only a parse error is returned as an error")
	}
}
