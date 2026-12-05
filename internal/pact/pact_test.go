package pact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

func entry(method, url string, status int, ct, body string) probelink.HTTPEntry {
	return probelink.HTTPEntry{
		Seq: 1, Method: method, URL: url, Status: status,
		ResponseHeaders: map[string]string{"Content-Type": ct},
		ResponseBody:    body, ResponseBytes: int64(len(body)),
	}
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, data)
	}
	return doc
}

func only(t *testing.T, b *Builder) map[string]any {
	t.Helper()
	files, err := b.Files()
	if err != nil || len(files) != 1 {
		t.Fatalf("want one file, got %d, err %v", len(files), err)
	}
	return decode(t, files[0].Data)
}

func interactions(t *testing.T, doc map[string]any) []map[string]any {
	t.Helper()
	raw, _ := doc["interactions"].([]any)
	var out []map[string]any
	for _, r := range raw {
		out = append(out, r.(map[string]any))
	}
	return out
}

// TestAddLeavesOutWhatIsNotARealExchange: the pact holds only exchanges that went out and got an answer.
func TestAddLeavesOutWhatIsNotARealExchange(t *testing.T) {
	mocked := entry("GET", "https://api.example.com/a", 200, "application/json", `{}`)
	mocked.Mocked = true
	failed := entry("GET", "https://api.example.com/b", 0, "", "")
	failed.Error = "SocketException"
	cases := []struct {
		name string
		en   probelink.HTTPEntry
		want bool
		skip func(Skipped) int
	}{
		{"real exchange", entry("get", "https://api.example.com/c", 200, "application/json", `{"a":1}`), true, nil},
		{"mocked by the test", mocked, false, func(s Skipped) int { return s.Mocked }},
		{"request failed", failed, false, func(s Skipped) int { return s.NoReply }},
		{"relative url has no provider", entry("GET", "/relative", 200, "application/json", `{}`), false, func(s Skipped) int { return s.BadURL }},
		{"other scheme", entry("GET", "ws://example.com/x", 200, "", ""), false, func(s Skipped) int { return s.BadURL }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := New("app")
			if got := b.Add(c.en, nil); got != c.want {
				t.Fatalf("Add = %v, want %v", got, c.want)
			}
			if c.skip != nil && c.skip(b.Skipped()) != 1 {
				t.Errorf("skipped counters: %+v", b.Skipped())
			}
		})
	}
}

// TestDocumentFollowsPactV3 checks the shape the verifiers read: the top level, the interaction members, array-valued query, the
// matching rules by their paths and that every body rule points into the example body.
func TestDocumentFollowsPactV3(t *testing.T) {
	b := New("my app")
	post := entry("POST", "https://api.example.com/v1/orders?expand=items&expand=user", 201, "application/json; charset=utf-8",
		`{"id":7,"total":9.5,"paid":false,"note":null,"customer":{"name":"Ann","tags":["a","b"]},"lines":[{"sku":"x","qty":2},{"sku":"y","qty":3}],"weird key":"v"}`)
	post.RequestHeaders = map[string]string{"content-type": "application/json", "Authorization": "Bearer abc", "X-Trace": "1"}
	post.RequestBody = `{"sku":"x","qty":2}`
	b.Add(post, nil)
	b.Add(entry("GET", "https://api.example.com/v1/orders/7", 200, "application/json", `[]`), nil)
	doc := only(t, b)

	if c := doc["consumer"].(map[string]any)["name"]; c != "my app" {
		t.Errorf("consumer = %v", c)
	}
	if p := doc["provider"].(map[string]any)["name"]; p != "api.example.com" {
		t.Errorf("provider = %v", p)
	}
	if v := doc["metadata"].(map[string]any)["pactSpecification"].(map[string]any)["version"]; v != "3.0.0" {
		t.Errorf("spec version = %v", v)
	}
	ints := interactions(t, doc)
	if len(ints) != 2 {
		t.Fatalf("interactions = %d", len(ints))
	}
	allowed := map[string]bool{"type": true, "integer": true, "decimal": true, "null": true, "regex": true}
	for _, it := range ints {
		if it["description"] == "" {
			t.Error("description is empty")
		}
		req := it["request"].(map[string]any)
		if m := req["method"].(string); m != strings.ToUpper(m) || m == "" {
			t.Errorf("method %q is not upper case", m)
		}
		if p := req["path"].(string); !strings.HasPrefix(p, "/") || strings.Contains(p, "?") || strings.Contains(p, "://") {
			t.Errorf("path %q must be a bare path", p)
		}
		if q, ok := req["query"].(map[string]any); ok {
			for k, v := range q {
				if _, isArr := v.([]any); !isArr {
					t.Errorf("query %s must be an array in v3, got %T", k, v)
				}
			}
		}
		resp := it["response"].(map[string]any)
		if _, isNum := resp["status"].(float64); !isNum {
			t.Errorf("status must be a number: %v", resp["status"])
		}
		rules, _ := resp["matchingRules"].(map[string]any)
		for section, set := range rules {
			if section != "body" && section != "header" {
				t.Errorf("unexpected matchingRules section %q", section)
			}
			for path, r := range set.(map[string]any) {
				for _, m := range r.(map[string]any)["matchers"].([]any) {
					if kind := m.(map[string]any)["match"].(string); !allowed[kind] {
						t.Errorf("matcher %q at %s is not one the exporter should emit", kind, path)
					}
				}
				if section == "body" && !bodyPathResolves(resp["body"], path) {
					t.Errorf("body rule %q does not point into the example body %v", path, resp["body"])
				}
			}
		}
	}

	// The POST (sorted after the GET: by path) in detail.
	var postIt map[string]any
	for _, it := range ints {
		if it["request"].(map[string]any)["method"] == "POST" {
			postIt = it
		}
	}
	req := postIt["request"].(map[string]any)
	if req["path"] != "/v1/orders" {
		t.Errorf("path = %v", req["path"])
	}
	if q := req["query"].(map[string]any)["expand"].([]any); len(q) != 2 || q[0] != "items" || q[1] != "user" {
		t.Errorf("query expand = %v", q)
	}
	hdrs := req["headers"].(map[string]any)
	if len(hdrs) != 1 || hdrs["Content-Type"] != "application/json" {
		t.Errorf("request headers must be the content type only: %v", hdrs)
	}
	if body := req["body"].(map[string]any); body["sku"] != "x" || body["qty"] != float64(2) {
		t.Errorf("request body = %v", body)
	}
	resp := postIt["response"].(map[string]any)
	if resp["status"] != float64(201) || resp["headers"].(map[string]any)["Content-Type"] != "application/json" {
		t.Errorf("response head = %v", resp)
	}
	body := resp["body"].(map[string]any)
	if body["id"] != float64(1) || body["total"] != 1.5 || body["paid"] != true || body["note"] != nil {
		t.Errorf("synthetic example values wrong: %v", body)
	}
	if body["customer"].(map[string]any)["name"] != "string" || body["weird key"] != "string" {
		t.Errorf("strings must be synthetic: %v", body)
	}
	if len(body["lines"].([]any)) != 1 {
		t.Errorf("an array keeps one example element: %v", body["lines"])
	}
	body2 := resp["matchingRules"].(map[string]any)["body"].(map[string]any)
	wantKinds := map[string]string{
		"$.id": "integer", "$.total": "decimal", "$.paid": "type", "$.note": "null", "$.customer.name": "type",
		"$.customer.tags": "type", "$.customer.tags[*]": "type", "$.lines": "type", "$.lines[*].qty": "integer",
		"$.lines[*].sku": "type", "$['weird key']": "type",
	}
	for path, kind := range wantKinds {
		r, ok := body2[path]
		if !ok {
			t.Errorf("no rule at %s; rules: %v", path, keys(body2))
			continue
		}
		if got := r.(map[string]any)["matchers"].([]any)[0].(map[string]any)["match"]; got != kind {
			t.Errorf("%s matches by %v, want %v", path, got, kind)
		}
	}
	if min := body2["$.lines"].(map[string]any)["matchers"].([]any)[0].(map[string]any)["min"]; min != float64(1) {
		t.Errorf("a non-empty array needs min 1, got %v", min)
	}
	hr := resp["matchingRules"].(map[string]any)["header"].(map[string]any)["Content-Type"].(map[string]any)["matchers"].([]any)[0].(map[string]any)
	if hr["match"] != "regex" || !regexp.MustCompile("^"+hr["regex"].(string)+"$").MatchString("application/json; charset=utf-8") {
		t.Errorf("content type rule must accept parameters: %v", hr)
	}
}

func keys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

var stepRe = regexp.MustCompile(`\.([A-Za-z_][A-Za-z0-9_]*)|\['((?:[^'\\]|\\.)*)'\]|\[\*\]`)

// bodyPathResolves walks a Pact path ($.a[*].b) through the example body.
func bodyPathResolves(body any, path string) bool {
	if path == "$" {
		return true
	}
	rest := strings.TrimPrefix(path, "$")
	cur := body
	for rest != "" {
		loc := stepRe.FindStringSubmatchIndex(rest)
		if loc == nil || loc[0] != 0 {
			return false
		}
		step := rest[loc[0]:loc[1]]
		switch {
		case step == "[*]":
			arr, ok := cur.([]any)
			if !ok || len(arr) == 0 {
				return false
			}
			cur = arr[0]
		default:
			obj, ok := cur.(map[string]any)
			if !ok {
				return false
			}
			var name string
			if loc[2] >= 0 {
				name = rest[loc[2]:loc[3]]
			} else {
				name = strings.ReplaceAll(rest[loc[4]:loc[5]], `\'`, `'`)
			}
			if cur, ok = obj[name]; !ok {
				return false
			}
		}
		rest = rest[loc[1]:]
	}
	return true
}

// TestExactOnlyWhereTheTestAsserted: a value a test compared stays exact (no matcher); everything else is checked by type.
func TestExactOnlyWhereTheTestAsserted(t *testing.T) {
	cases := []struct {
		name      string
		asserted  []string
		wantExact map[string]any // path in the example -> value, no matcher
		wantRule  []string       // paths that keep a matcher
	}{
		{"nothing asserted", nil, nil, []string{"$.data.plan", "$.data.id", "$.items[*].id"}},
		{"a member", []string{"data.plan"}, map[string]any{"plan": "pro"}, []string{"$.data.id"}},
		{"with the dollar prefix", []string{"$.data.id"}, nil, []string{"$.data.plan"}},
		{"inside an array stays by type (one example stands for every element)", []string{"items[0].id"}, nil, []string{"$.items[*].id"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := New("app")
			b.Add(entry("GET", "https://api.example.com/x", 200, "application/json", `{"data":{"plan":"pro","id":7},"items":[{"id":1}]}`), c.asserted)
			resp := interactions(t, only(t, b))[0]["response"].(map[string]any)
			rules := resp["matchingRules"].(map[string]any)["body"].(map[string]any)
			data := resp["body"].(map[string]any)["data"].(map[string]any)
			if c.name == "with the dollar prefix" {
				if data["id"] != float64(7) || rules["$.data.id"] != nil {
					t.Errorf("data.id must be exact: %v / %v", data, rules["$.data.id"])
				}
			}
			for k, v := range c.wantExact {
				if data[k] != v {
					t.Errorf("%s = %v, want exact %v", k, data[k], v)
				}
				if _, has := rules["$.data."+k]; has {
					t.Errorf("an exact value must carry no matcher")
				}
			}
			for _, p := range c.wantRule {
				if _, has := rules[p]; !has {
					t.Errorf("want a matcher at %s, rules: %v", p, keys(rules))
				}
			}
		})
	}
}

// TestNothingSecretReachesTheFile: the redactor of the recordings runs over the request, and the response keeps no real values.
func TestNothingSecretReachesTheFile(t *testing.T) {
	en := entry("POST", "https://user:hunter2pw@api.example.com/login?token=tok-SECRET1&page=2&api_key=KEY-SECRET2", 200, "application/json",
		`{"session":"SESSION-SECRET3","email":"real.person@corp.example","profile":{"name":"Real Name"}}`)
	en.RequestHeaders = map[string]string{
		"Authorization": "Bearer abcdef0123456789abcdef", "Cookie": "sid=COOKIE-SECRET4", "X-Api-Key": "KEY-SECRET5", "Content-Type": "application/json",
	}
	en.ResponseHeaders["Set-Cookie"] = "sid=SETCOOKIE-SECRET6"
	en.RequestBody = `{"email":"a@b.example","password":"PW-SECRET7","refresh_token":"RT-SECRET8"}`
	b := New("app")
	b.Add(en, nil)
	files, _ := b.Files()
	out := string(files[0].Data)
	for _, secret := range []string{"hunter2pw", "tok-SECRET1", "KEY-SECRET2", "SESSION-SECRET3", "COOKIE-SECRET4", "KEY-SECRET5", "SETCOOKIE-SECRET6", "PW-SECRET7", "RT-SECRET8",
		"abcdef0123456789abcdef", "real.person@corp.example", "Real Name", "Authorization", "Set-Cookie", "Cookie"} {
		if strings.Contains(out, secret) {
			t.Errorf("%q leaked into the pact:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "<redacted>") {
		t.Errorf("redacted values must be visible as the placeholder:\n%s", out)
	}
	req := interactions(t, decode(t, files[0].Data))[0]["request"].(map[string]any)
	if q := req["query"].(map[string]any); q["page"].([]any)[0] != "2" {
		t.Errorf("an ordinary parameter stays: %v", q)
	}
}

// TestBodiesTheShapeCannotCover: a cut or non-JSON response is written without a body, and the exchange still counts.
func TestBodiesTheShapeCannotCover(t *testing.T) {
	cut := entry("GET", "https://api.example.com/big", 200, "application/json", `{"items":[{"id":1}`)
	cut.ResponseBytes = 200 * 1024
	text := entry("GET", "https://api.example.com/page", 200, "text/html", "<html></html>")
	noHeaders := probelink.HTTPEntry{Method: "GET", URL: "https://api.example.com/nh", Status: 200, ResponseBody: `{"a":1}`, ResponseBytes: 7}
	empty := entry("DELETE", "https://api.example.com/x/1", 204, "", "")
	cases := []struct {
		name string
		en   probelink.HTTPEntry
		cnt  func(Skipped) int
	}{
		{"cut body", cut, func(s Skipped) int { return s.BodyCut }},
		{"html body", text, func(s Skipped) int { return s.NotJSON }},
		{"json body with no headers recorded", noHeaders, func(s Skipped) int { return -1 }},
		{"no body at all", empty, func(s Skipped) int { return s.BodyCut + s.NotJSON }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := New("app")
			if !b.Add(c.en, nil) {
				t.Fatal("the exchange must be kept")
			}
			resp := interactions(t, only(t, b))[0]["response"].(map[string]any)
			if c.name == "json body with no headers recorded" {
				if _, has := resp["body"]; !has {
					t.Errorf("the body shape must still be written without a content type: %v", resp)
				}
				return
			}
			if _, has := resp["body"]; has {
				t.Errorf("no body expected: %v", resp["body"])
			}
			want := 1
			if c.name == "no body at all" {
				want = 0
			}
			if got := c.cnt(b.Skipped()); got != want {
				t.Errorf("counter = %d, want %d", got, want)
			}
		})
	}
}

// TestRepeatsAndOrder: the same request and status is written once; a different request body gets its own interaction with its own
// description; the file does not depend on the order the exchanges arrived in.
func TestRepeatsAndOrder(t *testing.T) {
	get := entry("GET", "https://api.example.com/b", 200, "application/json", `{"a":1}`)
	other := entry("GET", "https://api.example.com/a", 404, "application/json", `{"e":"x"}`)
	p1 := entry("POST", "https://api.example.com/c", 200, "application/json", `{}`)
	p1.RequestBody = `{"n":1}`
	p2 := p1
	p2.RequestBody = `{"n":2}`
	render := func(order ...probelink.HTTPEntry) string {
		b := New("app")
		for _, e := range order {
			b.Add(e, nil)
		}
		files, _ := b.Files()
		return string(files[0].Data)
	}
	a := render(get, get, other, p1, p1, p2)
	if b := render(p2, p1, other, get); a != b {
		t.Errorf("output depends on arrival order:\n%s\n---\n%s", a, b)
	}
	b := New("app")
	for _, e := range []probelink.HTTPEntry{get, get, other, p1, p1, p2} {
		b.Add(e, nil)
	}
	if b.Skipped().Duplicate != 2 {
		t.Errorf("duplicates = %d, want 2", b.Skipped().Duplicate)
	}
	ints := interactions(t, only(t, b))
	if len(ints) != 4 {
		t.Fatalf("interactions = %d", len(ints))
	}
	seen := map[string]bool{}
	var order []string
	for _, it := range ints {
		d := it["description"].(string)
		if seen[d] {
			t.Errorf("description %q is not unique", d)
		}
		seen[d] = true
		order = append(order, it["request"].(map[string]any)["path"].(string))
	}
	if strings.Join(order, ",") != "/a,/b,/c,/c" {
		t.Errorf("order = %v", order)
	}
}

// TestWritesOneFilePerProvider: two hosts give two files; nothing recorded writes nothing.
func TestWritesOneFilePerProvider(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "pacts")
	b := New("Shop App/1")
	if paths, err := b.Write(dir); err != nil || len(paths) != 0 {
		t.Fatalf("nothing recorded: %v %v", paths, err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("no directory expected when there is nothing to write")
	}
	b.Add(entry("GET", "https://api.example.com/a", 200, "application/json", `{}`), nil)
	b.Add(entry("GET", "http://localhost:8080/b", 200, "application/json", `{}`), nil)
	paths, err := b.Write(dir)
	if err != nil || len(paths) != 2 {
		t.Fatalf("Write = %v, %v", paths, err)
	}
	want := map[string]string{"Shop-App-1-api.example.com.json": "api.example.com", "Shop-App-1-localhost-8080.json": "localhost:8080"}
	for _, p := range paths {
		prov, ok := want[filepath.Base(p)]
		if !ok {
			t.Errorf("unexpected file %s", p)
			continue
		}
		data, _ := os.ReadFile(p)
		if got := decode(t, data)["provider"].(map[string]any)["name"]; got != prov {
			t.Errorf("%s provider = %v, want %v", filepath.Base(p), got, prov)
		}
	}
}

func TestSkippedText(t *testing.T) {
	for _, tc := range []struct {
		in   Skipped
		want string
	}{
		{Skipped{}, ""},
		{Skipped{Mocked: 2, NoReply: 1}, "2 mocked, 1 without a response"},
		{Skipped{KeyUnsafe: 2}, "2 JSON members whose name a Pact path cannot write (left out of the body)"},
		{Skipped{BadURL: 1, Duplicate: 3, BodyCut: 1, NotJSON: 2}, "1 without an http(s) host, 3 repeated, 1 with a cut response body (written without a body), 2 with a response body that is not JSON (written without a body)"},
	} {
		if got := tc.in.Text(); got != tc.want {
			t.Errorf("Text(%+v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestMemberNamesThePactPathCannotWrite: the official parser reads `['name']` up to the first quote and has no escape, and refuses an
// empty name, so such a member is left out of the example (and counted) instead of writing a pact the verifier cannot load (FP-243).
func TestMemberNamesThePactPathCannotWrite(t *testing.T) {
	b := New("app")
	b.Add(entry("GET", "https://api.example.test/m", 200, "application/json", `{"ok":1,"it's":2,"":3,"a-b":4,"back\\slash":5,"list":[{"x'y":1,"z":2}]}`), nil)
	doc := only(t, b)
	resp := interactions(t, doc)[0]["response"].(map[string]any)
	body := resp["body"].(map[string]any)
	for _, k := range []string{"it's", ""} {
		if _, has := body[k]; has {
			t.Errorf("member %q is in the example body", k)
		}
	}
	for _, k := range []string{"ok", "a-b", `back\slash`, "list"} {
		if _, has := body[k]; !has {
			t.Errorf("member %q is missing from the example body", k)
		}
	}
	rules := resp["matchingRules"].(map[string]any)["body"].(map[string]any)
	for _, p := range []string{"$['a-b']", `$['back\slash']`, "$.list[*].z"} {
		if _, has := rules[p]; !has {
			t.Errorf("no matching rule at %s; rules: %v", p, rules)
		}
	}
	for p := range rules {
		if strings.Contains(p, `\'`) || strings.Contains(p, "x'y") {
			t.Errorf("a path the official parser cannot read: %s", p)
		}
	}
	if got := b.Skipped().KeyUnsafe; got != 3 {
		t.Errorf("KeyUnsafe = %d, want 3", got)
	}
}

// TestRouteLikeHomeFolderStaysInTheProvider: /users/42/profile is an endpoint. The home-folder scrub once turned it into
// "https://api.example.test~/profile", so the provider was a host that does not exist and the path lost a segment (FP-243).
func TestRouteLikeHomeFolderStaysInTheProvider(t *testing.T) {
	b := New("app")
	b.Add(entry("GET", "https://api.example.test/users/42/profile", 200, "application/json", `{"id":42}`), nil)
	files, err := b.Files()
	if err != nil || len(files) != 1 {
		t.Fatalf("files: %v %v", files, err)
	}
	if files[0].Provider != "api.example.test" {
		t.Errorf("provider = %q, want api.example.test", files[0].Provider)
	}
	req := interactions(t, decode(t, files[0].Data))[0]["request"].(map[string]any)
	if req["path"] != "/users/42/profile" {
		t.Errorf("path = %v, want /users/42/profile", req["path"])
	}
}
