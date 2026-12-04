package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadPantry(t *testing.T) *Spec {
	t.Helper()
	s, err := Load([]string{filepath.Join("testdata", "pantry.yaml"), filepath.Join("testdata", "pantry.json")})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return s
}

const goodItem = `{"id": 7, "name": "Flour", "quantity": 2, "unit": "kg", "price": 1.5, "tags": ["baking"], "shelf": {"row": 3}, "sku": "ABC-1234"}`

func TestCheckResponse(t *testing.T) {
	s := loadPantry(t)
	tests := []struct {
		name    string
		method  string
		url     string
		status  int
		ct      string
		body    string
		errs    []string // each must appear in a distinct Error finding, and no other Error may exist
		notes   []string
		allowed int // extra Error findings allowed beyond errs (0 = exact)
	}{
		{name: "a good item list", method: "GET", url: "/items", status: 200, ct: "application/json",
			body: `{"total": 1, "items": [` + goodItem + `]}`},
		{name: "the server base path is ignored", method: "GET", url: "/v1/items", status: 200, ct: "application/json",
			body: `{"total": 0, "items": []}`},
		{name: "a full url and a query", method: "GET", url: "https://pantry.example.test/v1/items?limit=5", status: 200, ct: "application/json",
			body: `{"total": 0, "items": []}`},
		{name: "a path parameter", method: "GET", url: "/items/7", status: 200, ct: "application/json", body: goodItem},
		{name: "a mock glob stands for the parameter", method: "GET", url: "/items/*", status: 200, ct: "application/json", body: goodItem},
		{name: "a mock placeholder stands for the parameter", method: "GET", url: "/items/<id>", status: 200, ct: "application/json", body: goodItem},
		{name: "a trailing slash", method: "GET", url: "/items/7/", status: 200, ct: "application/json", body: goodItem},
		{name: "the literal path wins over the template", method: "GET", url: "/items/search", status: 200, ct: "application/json", body: `[` + goodItem + `]`},
		{name: "a 2XX range covers 206", method: "GET", url: "/items/search", status: 206, ct: "application/json", body: `[]`},
		{name: "default covers an undeclared status", method: "GET", url: "/items", status: 500, ct: "application/json",
			body: `{"code": "invalid", "message": "boom"}`},
		{name: "a ref to a response", method: "GET", url: "/items/9", status: 404, ct: "application/json",
			body: `{"code": "not_found", "message": "no such item"}`},
		{name: "no body for a 204", method: "DELETE", url: "/items/7", status: 204},
		{name: "content type with parameters", method: "GET", url: "/items/7", status: 200, ct: "Application/JSON; charset=utf-8", body: goodItem},
		{name: "content type not stated reads the body as JSON", method: "GET", url: "/items/7", status: 200, body: goodItem},
		{name: "a dropped connection has nothing to check", method: "GET", url: "/items", status: 0},
		{name: "integers written with a fraction of zero", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body: `{"id": 7.0, "name": "Flour", "quantity": 2}`},
		{name: "null where the schema is nullable", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body: `{"id": 7, "name": "Flour", "quantity": 2, "shelf": null}`},
		{name: "a placeholder in a value", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body: `{"id": "<id>", "name": "<name>", "quantity": "<qty>"}`},
		{name: "a placeholder that makes the body invalid JSON", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body:  `{"id": <id>, "name": "Flour", "quantity": 2}`,
			notes: []string{"holds a <placeholder>"}},
		{name: "JSON 3.1 type list and exclusiveMinimum", method: "GET", url: "/ping", status: 200, ct: "application/json",
			body: `{"ok": true, "note": null, "ratio": 0.5}`},

		{name: "status not declared", method: "GET", url: "/items/7", status: 418, ct: "application/json", body: `{}`,
			errs: []string{"status 418 is not declared (declared: 200, 404)"}},
		{name: "wrong method", method: "PUT", url: "/items/7", status: 200, ct: "application/json", body: `{}`,
			errs: []string{"declares no PUT operation for /items/7 (it declares DELETE, GET)"}},
		{name: "content type not declared", method: "GET", url: "/items/7", status: 200, ct: "text/plain", body: "hi",
			errs: []string{"content type text/plain is not declared for status 200 (declared: application/json)"}},
		{name: "a body for a status with none", method: "DELETE", url: "/items/7", status: 204, ct: "application/json", body: `{"x": 1}`,
			errs: []string{"status 204 declares no response body"}},
		{name: "a url the contract does not know", method: "GET", url: "/elsewhere", status: 200, ct: "application/json", body: `{}`,
			notes: []string{"no operation in the contract matches GET /elsewhere"}},
		{name: "a required property missing", method: "GET", url: "/items/7", status: 200, ct: "application/json", body: `{"id": 7, "name": "Flour"}`,
			errs: []string{`at $: required property "quantity" is missing`}},
		{name: "wrong types", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body: `{"id": "7", "name": 5, "quantity": 2.5}`,
			errs: []string{`at $.id: expected integer, got string "7"`, "at $.name: expected string, got integer 5", "at $.quantity: expected integer, got number 2.5"}},
		{name: "null where it is not allowed", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body: `{"id": 7, "name": null, "quantity": 1}`,
			errs: []string{"at $.name: expected string, got null"}},
		{name: "an enum value", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body: `{"id": 7, "name": "Flour", "quantity": 1, "unit": "stone"}`,
			errs: []string{`at $.unit: value "stone" is not one of the declared values: "piece", "kg", "liter"`}},
		{name: "a nested object and an array", method: "GET", url: "/items", status: 200, ct: "application/json",
			body: `{"total": -1, "items": [` + goodItem + `, {"id": 1, "name": "Salt", "quantity": 1, "tags": ["a", 2], "shelf": {}}]}`,
			errs: []string{"at $.total: value -1 is below the minimum 0", "at $.items[1].tags[1]: expected string, got integer 2", `at $.items[1].shelf: required property "row" is missing`}},
		{name: "a root of the wrong type", method: "GET", url: "/items", status: 200, ct: "application/json", body: `[]`,
			errs: []string{"at $: expected object, got an array"}},
		{name: "a text length and a pattern", method: "GET", url: "/items/7", status: 200, ct: "application/json",
			body: `{"id": 7, "name": "", "quantity": 1, "sku": "abc"}`,
			errs: []string{"at $.name: the text has 0 character(s), at least 1 expected", `at $.sku: value "abc" does not match the pattern ^[A-Z]{3}-[0-9]{4}$`}},
		{name: "array size", method: "GET", url: "/items/7", status: 200, ct: "application/json", body: `not json`,
			errs: []string{"the body is not valid JSON"}},
		{name: "two JSON values", method: "GET", url: "/items/7", status: 200, ct: "application/json", body: `{"id":1,"name":"a","quantity":1} {}`,
			errs: []string{"the body is not valid JSON"}},
		{name: "the enum of a referenced response", method: "GET", url: "/items/9", status: 404, ct: "application/json",
			body: `{"code": "gone", "message": "x"}`,
			errs: []string{`at $.code: value "gone" is not one of the declared values: "not_found", "invalid", "conflict"`}},
		{name: "oneOf is skipped with a note, and the rest is checked", method: "GET", url: "/status", status: 200, ct: "application/json",
			body:  `{"state": true, "note": "x", "extra": 1}`,
			errs:  []string{`at $.extra: property "extra" is not declared in the schema`},
			notes: []string{"at $.state: the schema uses oneOf, which is not checked"}},
		{name: "oneOf value of any kind passes", method: "GET", url: "/status", status: 200, ct: "application/json",
			body: `{"state": 3, "note": null}`, notes: []string{"uses oneOf"}},
		{name: "JSON 3.1 required property", method: "GET", url: "/ping", status: 200, ct: "application/json", body: `{"ratio": 0}`,
			errs: []string{`required property "ok" is missing`, "at $.ratio: value 0 must be greater than 0"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := s.CheckResponse(tc.method, tc.url, tc.status, tc.ct, tc.body)
			var errs, notes []Finding
			for _, f := range got {
				if f.Severity == Error {
					errs = append(errs, f)
				} else {
					notes = append(notes, f)
				}
			}
			expect(t, "error", errs, tc.errs)
			expect(t, "note", notes, tc.notes)
			for _, f := range got {
				if f.Message == "" {
					t.Errorf("empty message in %+v", f)
				}
			}
		})
	}
}

// expect checks that the findings are exactly the wanted texts, one finding for each, in any order.
func expect(t *testing.T, kind string, got []Finding, want []string) {
	t.Helper()
	used := make([]bool, len(got))
	for _, w := range want {
		found := false
		for i, f := range got {
			if !used[i] && strings.Contains(f.Message, w) {
				used[i], found = true, true
				break
			}
		}
		if !found {
			t.Errorf("no %s containing %q in:\n%s", kind, w, dump(got))
		}
	}
	for i, f := range got {
		if !used[i] {
			t.Errorf("unexpected %s: %s", kind, f.Message)
		}
	}
}

func dump(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString("  " + f.Severity.String() + ": " + f.Message + "\n")
	}
	return b.String()
}

// A message names the operation, the contract file and the place in the body, so it reads on its own.
func TestFindingNamesOperationFileAndPlace(t *testing.T) {
	s := loadPantry(t)
	got := s.CheckResponse("GET", "/items/7", 200, "application/json", `{"id": "x", "name": "a", "quantity": 1}`)
	if len(got) != 1 {
		t.Fatalf("want one finding, got:\n%s", dump(got))
	}
	f := got[0]
	if f.Operation != "GET /items/{id}" || f.Spec != filepath.Join("testdata", "pantry.yaml") || f.Pointer != "$.id" {
		t.Errorf("finding fields: %+v", f)
	}
	for _, part := range []string{"GET /items/{id}", "pantry.yaml", "at $.id", `expected integer, got string "x"`} {
		if !strings.Contains(f.Message, part) {
			t.Errorf("message %q lacks %q", f.Message, part)
		}
	}
}

// A body with many problems is cut, with one finding that says so.
func TestBodyFindingsAreCapped(t *testing.T) {
	s := loadPantry(t)
	var items []string
	for i := 0; i < 40; i++ {
		items = append(items, `{"id": "x", "name": "a", "quantity": 1}`)
	}
	got := s.CheckResponse("GET", "/items", 200, "application/json", `{"total": 1, "items": [`+strings.Join(items, ",")+`]}`)
	if len(got) != maxBodyFindings+1 {
		t.Fatalf("want %d findings, got %d", maxBodyFindings+1, len(got))
	}
	if !strings.Contains(got[len(got)-1].Message, "the check stopped there") {
		t.Errorf("last finding: %s", got[len(got)-1].Message)
	}
}

func TestSchemaKeywordsThatAreNotCheckedNeverFail(t *testing.T) {
	doc := `openapi: 3.0.0
info: {title: t, version: "1"}
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                allOf:
                  - $ref: '#/components/schemas/Base'
                  - type: object
                    properties: {extra: {type: string}}
                additionalProperties: false
  /b:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  other: {$ref: 'other.yaml#/components/schemas/X'}
                  gone: {$ref: '#/components/schemas/Missing'}
                  loop: {$ref: '#/components/schemas/Loop'}
                  odd: {type: string, pattern: '(?=x)x'}
components:
  schemas:
    Base: {type: object, properties: {id: {type: integer}}}
    Loop: {$ref: '#/components/schemas/Loop'}
`
	s, err := Parse("inline.yaml", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		url, body string
		notes     []string
	}{
		{"/a", `{"id": "not checked", "extra": 1, "more": true}`, []string{"uses allOf"}},
		{"/b", `{"other": 1, "gone": 2, "loop": 3, "odd": "y"}`, []string{"points to another file", "does not exist in inline.yaml", "nests too deeply"}},
	} {
		got := s.CheckResponse("GET", tc.url, 200, "application/json", tc.body)
		var notes []Finding
		for _, f := range got {
			if f.Severity == Error {
				t.Errorf("%s: unexpected error: %s", tc.url, f.Message)
			} else {
				notes = append(notes, f)
			}
		}
		expect(t, "note", notes, tc.notes)
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tests := []struct {
		name  string
		files []string
		want  string
	}{
		{"no file", nil, "no contract file given"},
		{"missing file", []string{filepath.Join(dir, "none.yaml")}, "none.yaml"},
		{"swagger", []string{write("sw.yaml", "swagger: '2.0'\ninfo: {title: t, version: '1'}\npaths: {}\n")}, "Swagger 2.0 is not supported"},
		{"not openapi", []string{write("x.yaml", "name: value\n")}, "no `openapi` version"},
		{"future major", []string{write("v4.yaml", "openapi: 4.0.0\n")}, "OpenAPI 4.0.0 is not supported"},
		{"bad yaml", []string{write("bad.yaml", "openapi: [3.0\n")}, "not valid YAML"},
		{"bad json", []string{write("bad.json", "{\"openapi\": ")}, "not valid JSON"},
		{"a list on top", []string{write("list.yaml", "- a\n- b\n")}, "the top level is not an object"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(tc.files)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want it to contain %q", err, tc.want)
			}
			if err != nil && len(tc.files) > 0 && !strings.Contains(err.Error(), filepath.Base(tc.files[0])) {
				t.Errorf("error %q does not name the file", err)
			}
		})
	}
}

func TestLoadReadsYAMLAndJSONAndReportsFiles(t *testing.T) {
	s := loadPantry(t)
	if s.Empty() {
		t.Fatal("the pantry contract has operations")
	}
	if got := s.Files(); len(got) != 2 || !strings.HasSuffix(got[1], "pantry.json") {
		t.Errorf("Files() = %v", got)
	}
	var nilSpec *Spec
	if !nilSpec.Empty() || nilSpec.CheckResponse("GET", "/x", 200, "", "") != nil {
		t.Error("a nil Spec is empty and checks nothing")
	}
}

func TestServerBasesWithVariables(t *testing.T) {
	root := map[string]any{"servers": []any{
		map[string]any{"url": "https://{region}.example.test/api/{version}/", "variables": map[string]any{
			"region": map[string]any{"default": "eu"}, "version": map[string]any{"default": "v2"}}},
		map[string]any{"url": "/relative"},
		map[string]any{"url": "https://host-only.example.test"},
	}}
	got := serverBases(root)
	if len(got) != 2 || got[0] != "/api/v2" || got[1] != "/relative" {
		t.Errorf("serverBases = %v", got)
	}
}
