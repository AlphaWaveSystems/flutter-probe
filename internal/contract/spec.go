// Package contract checks a response against an OpenAPI 3.x contract.
//
// It exists so a mock in a test (`when the app calls GET "/pets"` / `respond with 200 and body "..."`) cannot drift from the API it
// stands in for without anyone noticing. Load reads one or more OpenAPI documents; Spec.CheckResponse takes what a mock (or, later,
// an observed request) answers with and says where it disagrees with the contract.
//
// The package reads files and strings only. It starts no request, touches no device and has no state beyond the loaded documents,
// so a Spec is safe to share between goroutines.
//
// What is checked: the operation (HTTP method and path template; a server base path is ignored), that the status is declared
// (an exact code, a `2XX` range or `default`), that the content type is declared and, for a JSON body, that the body matches the
// response schema: types, required, enum, nested objects and arrays, string, number and array bounds and a pattern. A `$ref`
// is followed inside the file it is in.
//
// What is not checked, and said so with a Note instead of guessing: oneOf, anyOf, allOf and not; a `$ref` that points into another
// file; a body that still holds a <placeholder> a test fills in at run time. The check never reports a Finding of severity Error for
// something it could not decide.
package contract

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Severity tells a finding the contract disproves (Error) from one that only says a part was not checked (Note).
type Severity int

const (
	// Error is a disagreement between the response and the contract.
	Error Severity = iota
	// Note says something was skipped or could not be matched. It never means the response is wrong.
	Note
)

func (s Severity) String() string {
	if s == Error {
		return "error"
	}
	return "note"
}

// Finding is one result of CheckResponse.
type Finding struct {
	Severity Severity
	// Operation is the contract operation the response was checked against, such as "GET /pets/{id}"; empty when none matched.
	Operation string
	// Spec is the contract file the operation comes from; empty when none matched.
	Spec string
	// Pointer is where in the body the finding is, such as "$.items[2].price"; empty for the status and the content type.
	Pointer string
	// Message is the finding as one sentence. It names the operation and the contract file, and the place in the body, so it reads
	// on its own; a caller adds the test file and line.
	Message string
}

func (f Finding) String() string { return f.Message }

// Spec is the set of operations of the loaded OpenAPI documents.
type Spec struct {
	docs []*document
}

type document struct {
	file  string
	root  map[string]any
	bases []string // server base paths, such as "/v1"; never empty strings
	ops   []operation
}

type operation struct {
	method   string // upper case
	template string // as written, "/pets/{id}"
	segs     []string
	node     map[string]any
}

func (o operation) label() string { return o.method + " " + o.template }

// Empty reports whether the spec declares no operation, which is a document that is not a usable contract.
func (s *Spec) Empty() bool {
	if s == nil {
		return true
	}
	for _, d := range s.docs {
		if len(d.ops) > 0 {
			return false
		}
	}
	return true
}

// Files returns the contract files in the order they were loaded.
func (s *Spec) Files() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.docs))
	for _, d := range s.docs {
		out = append(out, d.file)
	}
	return out
}

// Load reads the OpenAPI 3.x documents at files (JSON or YAML) and returns the contract they make together. An error names the
// file. A document that is not OpenAPI 3.x (Swagger 2.0, say) is an error, because it cannot be checked and silently reading it as
// "no operations" would pass every mock.
func Load(files []string) (*Spec, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("no contract file given")
	}
	s := &Spec{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("contract %s: %w", f, err)
		}
		d, err := parseDocument(f, data)
		if err != nil {
			return nil, err
		}
		s.docs = append(s.docs, d)
	}
	return s, nil
}

// Parse is Load for one document held in memory. name is used in messages.
func Parse(name string, data []byte) (*Spec, error) {
	d, err := parseDocument(name, data)
	if err != nil {
		return nil, err
	}
	return &Spec{docs: []*document{d}}, nil
}

var httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

func parseDocument(name string, data []byte) (*document, error) {
	var raw any
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "{") || strings.EqualFold(filepath.Ext(name), ".json") {
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, fmt.Errorf("contract %s: not valid JSON: %w", name, err)
		}
	} else if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("contract %s: not valid YAML: %w", name, err)
	}
	root, ok := normalize(raw).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("contract %s: not an OpenAPI document (the top level is not an object)", name)
	}
	version, _ := root["openapi"].(string)
	if version == "" {
		if _, swagger := root["swagger"]; swagger {
			return nil, fmt.Errorf("contract %s: Swagger 2.0 is not supported; convert it to OpenAPI 3.x", name)
		}
		return nil, fmt.Errorf("contract %s: not an OpenAPI document (no `openapi` version)", name)
	}
	if !strings.HasPrefix(version, "3.") {
		return nil, fmt.Errorf("contract %s: OpenAPI %s is not supported; only 3.x is", name, version)
	}
	d := &document{file: name, root: root, bases: serverBases(root)}
	paths, _ := root["paths"].(map[string]any)
	templates := make([]string, 0, len(paths))
	for t := range paths {
		templates = append(templates, t)
	}
	sort.Strings(templates)
	for _, t := range templates {
		item, ok := d.deref(paths[t]).(map[string]any)
		if !ok {
			continue
		}
		for _, m := range httpMethods {
			if node, ok := item[m].(map[string]any); ok {
				d.ops = append(d.ops, operation{method: strings.ToUpper(m), template: t, segs: splitPath(t), node: node})
			}
		}
	}
	return d, nil
}

// normalize turns a decoded document into maps with string keys: YAML reads `200:` as an integer key.
func normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = normalize(x)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[fmt.Sprint(k)] = normalize(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = normalize(x)
		}
		return out
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case uint64:
		return float64(t)
	}
	return v
}

var serverVar = regexp.MustCompile(`\{([^}]+)\}`)

// serverBases returns the path parts of the servers' urls: "https://api.example.com/v1" gives "/v1".
func serverBases(root map[string]any) []string {
	servers, _ := root["servers"].([]any)
	var out []string
	for _, s := range servers {
		m, _ := s.(map[string]any)
		raw, _ := m["url"].(string)
		vars, _ := m["variables"].(map[string]any)
		raw = serverVar.ReplaceAllStringFunc(raw, func(tok string) string {
			name := tok[1 : len(tok)-1]
			if v, ok := vars[name].(map[string]any); ok {
				if def, ok := v["default"].(string); ok {
					return def
				}
			}
			return tok
		})
		p := raw
		if i := strings.Index(p, "://"); i >= 0 {
			rest := p[i+3:]
			if j := strings.Index(rest, "/"); j >= 0 {
				p = rest[j:]
			} else {
				p = ""
			}
		}
		p = strings.TrimRight(p, "/")
		if p != "" && strings.HasPrefix(p, "/") {
			out = append(out, p)
		}
	}
	return out
}

// deref follows a `$ref` that points inside the document. It returns v unchanged when it is not a reference, and nil when the
// reference cannot be followed.
func (d *document) deref(v any) any {
	for i := 0; i < 32; i++ {
		m, ok := v.(map[string]any)
		if !ok {
			return v
		}
		ref, ok := m["$ref"].(string)
		if !ok {
			return v
		}
		target, ok := d.resolve(ref)
		if !ok {
			return nil
		}
		v = target
	}
	return nil
}

// resolve follows a JSON pointer reference such as "#/components/schemas/Pet".
func (d *document) resolve(ref string) (any, bool) {
	if ref == "#" {
		return d.root, true
	}
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	var cur any = d.root
	for _, part := range strings.Split(ref[2:], "/") {
		if dec, err := url.PathUnescape(part); err == nil {
			part = dec
		}
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch c := cur.(type) {
		case map[string]any:
			next, ok := c[part]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(c) {
				return nil, false
			}
			cur = c[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// requestPath is the path of a mock or request url: the query and the fragment are dropped, and so are a scheme and host.
func requestPath(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	if i := strings.Index(u, "://"); i >= 0 {
		rest := u[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			u = rest[j:]
		} else {
			u = "/"
		}
	}
	if !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	return u
}

var (
	placeholder    = regexp.MustCompile(`<[A-Za-z_][A-Za-z0-9_.]*>`)
	templateParam  = regexp.MustCompile(`\{[^}/]+\}`)
	globOrTemplate = regexp.MustCompile(`\*|<[A-Za-z_][A-Za-z0-9_.]*>`)
)

// segmentMatches reports whether one segment of a path template matches one segment of a request path, and whether that match is
// the closer one: an exact literal match for a literal request segment (which makes a template more specific than one that matches
// through a parameter), and a parameter for a `*` or <placeholder> in the mock (which stands for a parameter).
func segmentMatches(tseg, rseg string) (ok, literal bool) {
	tParam := templateParam.MatchString(tseg)
	if globOrTemplate.MatchString(rseg) {
		// A mock path may hold `*` (any run of characters) or a <placeholder> a test fills in.
		if tParam {
			return true, true
		}
		m, err := regexp.MatchString("^"+quoteWithWildcards(rseg)+"$", tseg)
		return err == nil && m, false
	}
	if !tParam {
		return tseg == rseg, tseg == rseg
	}
	re := "^"
	last := 0
	for _, loc := range templateParam.FindAllStringIndex(tseg, -1) {
		re += regexp.QuoteMeta(tseg[last:loc[0]]) + `[^/]+`
		last = loc[1]
	}
	re += regexp.QuoteMeta(tseg[last:]) + "$"
	m, err := regexp.MatchString(re, rseg)
	return err == nil && m, false
}

func quoteWithWildcards(seg string) string {
	var b strings.Builder
	last := 0
	for _, loc := range globOrTemplate.FindAllStringIndex(seg, -1) {
		b.WriteString(regexp.QuoteMeta(seg[last:loc[0]]))
		b.WriteString(".*")
		last = loc[1]
	}
	b.WriteString(regexp.QuoteMeta(seg[last:]))
	return b.String()
}

// matchSegments returns whether the template matches the request segments and how many segments matched as literals.
func matchSegments(tsegs, rsegs []string) (bool, int) {
	if len(tsegs) != len(rsegs) {
		return false, 0
	}
	score := 0
	for i := range tsegs {
		ok, lit := segmentMatches(tsegs[i], rsegs[i])
		if !ok {
			return false, 0
		}
		if lit {
			score++
		}
	}
	return true, score
}

// candidatePaths is the request path, and the same path with each server base path taken off the front.
func (d *document) candidatePaths(path string) [][]string {
	out := [][]string{splitPath(path)}
	for _, b := range d.bases {
		if path == b {
			out = append(out, nil)
		} else if strings.HasPrefix(path, b+"/") {
			out = append(out, splitPath(path[len(b):]))
		}
	}
	return out
}

type match struct {
	doc   *document
	op    operation
	score int
}

// find returns the best operation for the method and path, and, when there is none, the methods the contract declares for the
// same path (so a wrong method can be told from an unknown path).
func (s *Spec) find(method, path string) (best *match, otherMethods []string) {
	method = strings.ToUpper(method)
	seen := map[string]bool{}
	for _, d := range s.docs {
		cands := d.candidatePaths(path)
		for _, op := range d.ops {
			for _, c := range cands {
				ok, score := matchSegments(op.segs, c)
				if !ok {
					continue
				}
				if op.method == method {
					if best == nil || score > best.score {
						best = &match{doc: d, op: op, score: score}
					}
				} else if !seen[op.method] {
					seen[op.method] = true
					otherMethods = append(otherMethods, op.method)
				}
				break
			}
		}
	}
	sort.Strings(otherMethods)
	return best, otherMethods
}
