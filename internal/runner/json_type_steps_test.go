package runner

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

const typesBody = `{"data":{"n":42,"f":1.5,"s":"pro","empty":"","b":false,"items":[{"id":7}],"none":null,"obj":{"a":1}}}`

func TestJSONTypeAt(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"data.n", "number"}, {"data.f", "number"}, {"data.s", "string"}, {"data.empty", "string"},
		{"data.b", "boolean"}, {"data.items", "array"}, {"data.items[0]", "object"},
		{"data.obj", "object"}, {"data.none", "null"}, {"$.data.n", "number"},
	}
	for _, c := range cases {
		if got, ok := jsonTypeAt(typesBody, c.path); !ok || got != c.want {
			t.Errorf("jsonTypeAt(%q) = %q, %v; want %q", c.path, got, ok, c.want)
		}
	}
	for _, path := range []string{"data.missing", "data.items[3]", "data.s.x"} {
		if _, ok := jsonTypeAt(typesBody, path); ok {
			t.Errorf("jsonTypeAt(%q) should not resolve", path)
		}
	}
	if _, ok := jsonTypeAt("not json", "a"); ok {
		t.Error("a non-JSON body must not resolve")
	}
}

func TestSeeResponseJSONType(t *testing.T) {
	f := &httpFake{epoch: "e1", entries: []probelink.HTTPEntry{
		{Seq: 1, Method: "GET", URL: "https://x/api/me", Status: 200, ResponseBody: typesBody},
	}}
	pass := []string{
		`json "data.n" is number`, `json "data.f" is number`, `json "data.s" is string`,
		`json "data.b" is boolean`, `json "data.items" is array`, `json "data.obj" is object`,
		`json "data.none" is null`, `json "data.n" is not string`, `json "data.s" is not null`,
		`json "data.none" is not number`, `json "data.items" is not object`,
		`json "data.n" number`, `json "data.s" is NOT Null`,
	}
	for _, check := range pass {
		if _, err := run(t, f, "  see response \"/api/me\" "+check+"\n"); err != nil {
			t.Errorf("%s should pass: %v", check, err)
		}
	}
	fail := []struct{ check, want string }{
		{`json "data.n" is string`, "type number"},
		{`json "data.none" is not null`, "type null"},
		{`json "data.items" is object`, "type array"},
		{`json "data.s" is boolean`, "type string"},
		{`json "data.missing" is number`, "no such path"},
		{`json "data.missing" is not null`, "no such path"},
	}
	for _, c := range fail {
		_, err := run(t, f, "  see response \"/api/me\" "+c.check+"\n")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want a failure mentioning %q, got %v", c.check, c.want, err)
		}
	}
}

func TestIfResponseJSONType(t *testing.T) {
	f := &httpFake{entries: []probelink.HTTPEntry{{Seq: 1, Method: "GET", URL: "https://x/api/me", Status: 200, ResponseBody: typesBody}}}
	e, err := run(t, f, `  if response "/api/me" json "data.items" is array
    store response "/api/me" json "data.s" as branch_a
  otherwise
    store response "/api/me" json "data.s" as skipped_a
  if response "/api/me" json "data.none" is not null
    store response "/api/me" json "data.s" as wrong
  otherwise
    store response "/api/me" json "data.s" as branch_b
`)
	if err != nil {
		t.Fatal(err)
	}
	if e.vars["branch_a"] != "pro" || e.vars["skipped_a"] != "" || e.vars["wrong"] != "" || e.vars["branch_b"] != "pro" {
		t.Errorf("branches taken wrongly: %v", e.vars)
	}
}

func TestParseResponseJSONType(t *testing.T) {
	good := []struct {
		src  string
		typ  string
		not  bool
		path string
	}{
		{`json "a.b" is number`, "number", false, "a.b"},
		{`json "a" is not null`, "null", true, "a"},
		{`json "a" is an array`, "array", false, "a"},
		{`json "a" is not an object`, "object", true, "a"},
		{`json "a" boolean`, "boolean", false, "a"},
	}
	for _, c := range good {
		prog, err := parser.ParseFile("test \"t\"\n  see response \"/x\" " + c.src + "\n")
		if err != nil {
			t.Errorf("%s: %v", c.src, err)
			continue
		}
		step, ok := prog.Tests[0].Body[0].(parser.HTTPStep)
		if !ok {
			t.Errorf("%s: not an HTTPStep: %T", c.src, prog.Tests[0].Body[0])
			continue
		}
		ck := step.Check
		if ck.Kind != parser.CheckJSONType || ck.Equals != c.typ || ck.Not != c.not || ck.Text != c.path {
			t.Errorf("%s parsed as %+v", c.src, ck)
		}
	}
	bad := []string{
		`json "a" is`, `json "a" is not`, `json "a" is not "null"`, `json "a" is "number"`,
		`json "a" is integer`, `json "a" is not equals "x"`, `json "a" is numbers`,
	}
	for _, src := range bad {
		if _, err := parser.ParseFile("test \"t\"\n  see response \"/x\" " + src + "\n"); err == nil {
			t.Errorf("%s must be a parse error, not a silent no-op", src)
		}
	}
}
