// Package pact writes Pact v3 consumer contracts from the HTTP exchanges an app made during a test run (`probe test --contracts-out DIR`).
//
// A pact is plain JSON, so there is nothing to link: the official pact-broker CLI and the provider verifiers read the files this package
// writes. One file is written per provider (the host the app called). Only exchanges that really went out are used: a mocked exchange
// (the test answered it itself), an exchange without a response and an exchange from a failed test attempt are left out.
//
// What a pact holds, and what it never holds:
//   - the request: method, path, query, the content type and accept headers and the body, run through the same redactor as the
//     recordings and Studio (internal/netredact). No other request header is written, so an Authorization header, a cookie or an
//     API key never reaches the file; a credential in the URL or in a body is replaced by netredact.Placeholder ("<redacted>").
//   - the response: the status, the media type, and for a JSON body its shape only. Each value is a synthetic example (the string
//     "string", the number 1, true) checked by type. A value is exact only where the test asserted it with `json "path" equals "..."`.
//     A body that is not JSON, or that the agent cut at its limit, is left out and not checked.
//
// The package reads and writes strings and files. It starts no request and touches no device.
package pact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/alphawavesystems/flutter-probe/internal/netredact"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// SpecVersion is the Pact specification the files follow. v3 is what every verifier and the broker read; v4 adds plugins and message
// types a plain HTTP consumer does not use.
const SpecVersion = "3.0.0"

// agentBodyLimit is how much of a body the agent keeps per exchange; a larger response arrives cut and cannot give a shape.
const agentBodyLimit = 64 * 1024

// Builder collects the exchanges of a run. It is safe for concurrent use (the lanes of a parallel run share one).
type Builder struct {
	consumer string

	mu        sync.Mutex
	providers map[string]*provider
	skipped   Skipped
}

// Skipped counts what a run recorded but the pact leaves out.
type Skipped struct {
	Mocked    int // answered by the test's own mock
	NoReply   int // no response (the request failed)
	BadURL    int // not an absolute http(s) URL, so there is no provider to name
	BodyCut   int // JSON-shaped response body cut at the agent's limit: written without a body
	NotJSON   int // response body that is not JSON: written without a body
	KeyUnsafe int // JSON members whose name a Pact path cannot write (a quote or an empty name): left out of the example body
	Duplicate int // the same request and status already in the pact
}

// Text says what was left out, such as "2 mocked, 1 without a response"; it is empty when nothing was.
func (s Skipped) Text() string {
	var parts []string
	add := func(n int, what string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(s.Mocked, "mocked")
	add(s.NoReply, "without a response")
	add(s.BadURL, "without an http(s) host")
	add(s.Duplicate, "repeated")
	add(s.BodyCut, "with a cut response body (written without a body)")
	add(s.NotJSON, "with a response body that is not JSON (written without a body)")
	add(s.KeyUnsafe, "JSON members whose name a Pact path cannot write (left out of the body)")
	return strings.Join(parts, ", ")
}

type provider struct {
	name  string
	items []item
}

// item is an interaction with what tells it from another: the request and status (key), and the request body.
type item struct {
	it   Interaction
	key  string
	body string
}

// New returns a Builder for the named consumer (the app under test).
func New(consumer string) *Builder {
	consumer = strings.TrimSpace(consumer)
	if consumer == "" {
		consumer = "app"
	}
	return &Builder{consumer: consumer, providers: map[string]*provider{}}
}

// File is one pact, ready to write.
type File struct {
	Name         string // file name, for example "my-app-api.example.com.json"
	Provider     string
	Interactions int
	Data         []byte
}

// Pact is the document of one file.
type Pact struct {
	Consumer     Party         `json:"consumer"`
	Provider     Party         `json:"provider"`
	Interactions []Interaction `json:"interactions"`
	Metadata     Metadata      `json:"metadata"`
}

// Party names a side of the pact.
type Party struct {
	Name string `json:"name"`
}

// Metadata carries the specification version.
type Metadata struct {
	PactSpecification struct {
		Version string `json:"version"`
	} `json:"pactSpecification"`
}

// Interaction is one request and the response the provider must give.
type Interaction struct {
	Description string   `json:"description"`
	Request     Request  `json:"request"`
	Response    Response `json:"response"`
}

// Request is the consumer's request (Pact v3: query values are arrays).
type Request struct {
	Method  string              `json:"method"`
	Path    string              `json:"path"`
	Query   map[string][]string `json:"query,omitempty"`
	Headers map[string]string   `json:"headers,omitempty"`
	Body    any                 `json:"body,omitempty"`
}

// Response is what the consumer relies on.
type Response struct {
	Status        int                `json:"status"`
	Headers       map[string]string  `json:"headers,omitempty"`
	Body          any                `json:"body,omitempty"`
	MatchingRules map[string]RuleSet `json:"matchingRules,omitempty"`
}

// RuleSet maps a body path ($.a.b) or a header name to its matchers.
type RuleSet map[string]Rule

// Rule is the matchers of one path.
type Rule struct {
	Matchers []Matcher `json:"matchers"`
	Combine  string    `json:"combine,omitempty"`
}

// Matcher is one Pact v3 matching rule.
type Matcher struct {
	Match string `json:"match"`
	Min   *int   `json:"min,omitempty"`
	Regex string `json:"regex,omitempty"`
}

// Add records one exchange of a test that passed. asserted lists the JSON paths of the response body the test compared with
// `json "path" equals "..."`; those values stay exact. It reports whether the exchange went into the pact.
func (b *Builder) Add(en probelink.HTTPEntry, asserted []string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case en.Mocked:
		b.skipped.Mocked++
		return false
	case en.Error != "" || en.Status == 0:
		b.skipped.NoReply++
		return false
	}
	redacted := userinfoPattern.ReplaceAllString(netredact.ExportURL(en.URL), "$1") // a pact names no user: the verifier sends its own credentials
	u, err := url.Parse(redacted)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		b.skipped.BadURL++
		return false
	}
	method := strings.ToUpper(en.Method)
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	var query map[string][]string
	if q := u.Query(); len(q) > 0 {
		query = q
	}

	req := Request{Method: method, Path: path, Query: query, Headers: requestHeaders(en.RequestHeaders)}
	if strings.TrimSpace(en.RequestBody) != "" {
		req.Body = bodyValue(netredact.ExportBody(en.RequestBody, headerValue(en.RequestHeaders, "content-type")), headerValue(en.RequestHeaders, "content-type"))
	}

	resp := Response{Status: en.Status}
	ct := headerValue(en.ResponseHeaders, "content-type")
	if mt := mediaType(ct); mt != "" {
		resp.Headers = map[string]string{"Content-Type": mt}
		resp.MatchingRules = map[string]RuleSet{"header": {"Content-Type": {Matchers: []Matcher{{Match: "regex", Regex: regexp.QuoteMeta(mt) + `(;.*)?`}}}}}
	}
	if strings.TrimSpace(en.ResponseBody) != "" {
		switch {
		case en.ResponseBytes > agentBodyLimit || en.ResponseBytes > int64(len(en.ResponseBody)):
			b.skipped.BodyCut++
		default:
			if shape, rules, dropped, ok := responseShape(en.ResponseBody, asserted); ok {
				b.skipped.KeyUnsafe += dropped
				resp.Body = shape
				if len(rules) > 0 {
					if resp.MatchingRules == nil {
						resp.MatchingRules = map[string]RuleSet{}
					}
					resp.MatchingRules["body"] = rules
				}
			} else {
				b.skipped.NotJSON++
			}
		}
	}

	host := u.Host
	p := b.providers[host]
	if p == nil {
		p = &provider{name: host}
		b.providers[host] = p
	}
	key := method + " " + path + "?" + url.Values(query).Encode() + " " + strconv.Itoa(en.Status)
	bodyJSON, _ := json.Marshal(req.Body)
	for _, x := range p.items {
		if x.key == key && x.body == string(bodyJSON) {
			b.skipped.Duplicate++
			return false
		}
	}
	desc := method + " " + path
	if u.RawQuery != "" {
		desc += "?" + u.RawQuery
	}
	desc += " returns " + strconv.Itoa(en.Status)
	p.items = append(p.items, item{it: Interaction{Description: desc, Request: req, Response: resp}, key: key, body: string(bodyJSON)})
	return true
}

// Skipped reports what was left out so far.
func (b *Builder) Skipped() Skipped {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.skipped
}

// Files renders one pact per provider, in a stable order: the providers by name, the interactions by path, method and status.
func (b *Builder) Files() ([]File, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := make([]string, 0, len(b.providers))
	for n := range b.providers {
		names = append(names, n)
	}
	sort.Strings(names)
	used := map[string]bool{}
	var out []File
	for _, n := range names {
		p := b.providers[n]
		items := append([]item(nil), p.items...)
		sort.SliceStable(items, func(i, j int) bool {
			a, c := items[i], items[j]
			switch {
			case a.it.Request.Path != c.it.Request.Path:
				return a.it.Request.Path < c.it.Request.Path
			case a.it.Request.Method != c.it.Request.Method:
				return a.it.Request.Method < c.it.Request.Method
			case a.it.Response.Status != c.it.Response.Status:
				return a.it.Response.Status < c.it.Response.Status
			case a.it.Description != c.it.Description:
				return a.it.Description < c.it.Description
			}
			return a.body < c.body
		})
		// The same request answered the same way with another request body: the description stays unique, in an order that does not
		// depend on when the exchanges arrived.
		count := map[string]int{}
		ints := make([]Interaction, 0, len(items))
		for _, x := range items {
			it := x.it
			if count[x.key]++; count[x.key] > 1 {
				it.Description += " (" + strconv.Itoa(count[x.key]) + ")"
			}
			ints = append(ints, it)
		}
		doc := Pact{Consumer: Party{Name: b.consumer}, Provider: Party{Name: p.name}, Interactions: ints}
		doc.Metadata.PactSpecification.Version = SpecVersion
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(doc); err != nil {
			return nil, err
		}
		// Whatever the run noted as a secret (an environment value) is masked in the file too.
		data := []byte(sysdialog.ScrubKnown(buf.String()))
		name := fileName(b.consumer, p.name)
		for i := 2; used[name]; i++ {
			name = fileName(b.consumer, p.name+"-"+strconv.Itoa(i))
		}
		used[name] = true
		out = append(out, File{Name: name, Provider: p.name, Interactions: len(ints), Data: data})
	}
	return out, nil
}

// Write creates dir when needed and writes every pact into it. It returns the paths written; with nothing recorded it writes nothing.
func (b *Builder) Write(dir string) ([]string, error) {
	files, err := b.Files()
	if err != nil || len(files) == 0 {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("contracts-out: %w", err)
	}
	var paths []string
	for _, f := range files {
		p := filepath.Join(dir, f.Name)
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return paths, fmt.Errorf("contracts-out: %w", err)
		}
		paths = append(paths, p)
	}
	return paths, nil
}

var userinfoPattern = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*://)[^/?#]*@`)

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func fileName(consumer, provider string) string {
	n := unsafeName.ReplaceAllString(consumer+"-"+provider, "-")
	n = strings.Trim(n, "-.")
	if n == "" {
		n = "pact"
	}
	return n + ".json"
}

func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// requestHeaders keeps the two headers that say what the request carries and wants back. Every other header (credentials, cookies,
// tracing ids, the client's user agent) stays out of the file.
func requestHeaders(h map[string]string) map[string]string {
	out := map[string]string{}
	for _, name := range []string{"Content-Type", "Accept"} {
		if v := strings.TrimSpace(headerValue(h, name)); v != "" {
			out[name] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mediaType is a content type without its parameters ("application/json; charset=utf-8" -> "application/json").
func mediaType(ct string) string {
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

// bodyValue embeds a JSON request body as JSON and keeps any other body as a string.
func bodyValue(body, contentType string) any {
	if strings.Contains(strings.ToLower(contentType), "json") || strings.HasPrefix(strings.TrimSpace(body), "{") || strings.HasPrefix(strings.TrimSpace(body), "[") {
		dec := json.NewDecoder(strings.NewReader(body))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err == nil && !dec.More() {
			return v
		}
	}
	return body
}

// responseShape turns a JSON body into synthetic example values and the matchers that check them by type. ok is false for a body that is
// not JSON.
func responseShape(body string, asserted []string) (shape any, rules RuleSet, dropped int, ok bool) {
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return nil, nil, 0, false
	}
	exact := map[string]bool{}
	for _, a := range asserted {
		exact[strings.Join(splitPath(a), "\x00")] = true
	}
	rules = RuleSet{}
	shape = synth(v, "$", nil, false, exact, rules, &dropped)
	return shape, rules, dropped, true
}

// synth returns the example of v and adds the matchers for it. path is the Pact path; segs the plain segments, to compare with an
// asserted path; inArray is true under an array, where one example stands for every element and so cannot be exact.
func synth(v any, path string, segs []string, inArray bool, exact map[string]bool, rules RuleSet, dropped *int) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			if !pathSafe(k) {
				*dropped++
				continue
			}
			out[k] = synth(child, path+memberPath(k), append(append([]string(nil), segs...), k), inArray, exact, rules, dropped)
		}
		return out
	case []any:
		if len(t) == 0 {
			rules[path] = Rule{Matchers: []Matcher{{Match: "type"}}}
			return []any{}
		}
		one := 1
		rules[path] = Rule{Matchers: []Matcher{{Match: "type", Min: &one}}}
		return []any{synth(t[0], path+"[*]", append(append([]string(nil), segs...), "0"), true, exact, rules, dropped)}
	case string:
		if !inArray && exact[strings.Join(segs, "\x00")] {
			return netredact.ExportValue(t)
		}
		rules[path] = Rule{Matchers: []Matcher{{Match: "type"}}}
		return "string"
	case bool:
		if !inArray && exact[strings.Join(segs, "\x00")] {
			return t
		}
		rules[path] = Rule{Matchers: []Matcher{{Match: "type"}}}
		return true
	case json.Number:
		if !inArray && exact[strings.Join(segs, "\x00")] {
			return t
		}
		if strings.ContainsAny(t.String(), ".eE") {
			rules[path] = Rule{Matchers: []Matcher{{Match: "decimal"}}}
			return json.Number("1.5")
		}
		rules[path] = Rule{Matchers: []Matcher{{Match: "integer"}}}
		return json.Number("1")
	default: // null
		rules[path] = Rule{Matchers: []Matcher{{Match: "null"}}}
		return nil
	}
}

var plainMember = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// pathSafe says whether a member name can be written in a Pact path the official parser reads. Its bracket form `['name']` ends at the
// first quote and takes no escape, and an empty name is an error, so a name with a quote (or none) cannot be addressed: the member is
// left out of the example, which a verifier does not miss (a provider may send more members than the pact lists).
func pathSafe(k string) bool { return k != "" && !strings.Contains(k, "'") }

// memberPath is the Pact path step into an object member.
func memberPath(k string) string {
	if plainMember.MatchString(k) {
		return "." + k
	}
	return "['" + k + "']"
}

// splitPath splits the path of `json "a.b[0].c"` into its segments, as the json steps read it.
func splitPath(p string) []string {
	p = strings.TrimSpace(p)
	if p == "" || p == "$" {
		return nil
	}
	p = strings.TrimPrefix(p, "$.")
	var segs []string
	for _, part := range strings.Split(p, ".") {
		for part != "" {
			i := strings.Index(part, "[")
			if i < 0 {
				segs = append(segs, part)
				break
			}
			if i > 0 {
				segs = append(segs, part[:i])
			}
			j := strings.Index(part[i:], "]")
			if j < 0 {
				segs = append(segs, part[i+1:])
				break
			}
			segs = append(segs, part[i+1:i+j])
			part = part[i+j+1:]
		}
	}
	return segs
}
