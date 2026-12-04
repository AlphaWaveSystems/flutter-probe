//go:build !windows

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/pact"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/record"
)

// httpFakeClient answers probe.http_log from a list, the way the agent does (entries after Since).
type httpFakeClient struct {
	probelink.ProbeClient
	mu      sync.Mutex
	entries []probelink.HTTPEntry
	since   []int
	closed  bool
}

func (f *httpFakeClient) HTTPLog(_ context.Context, p probelink.HTTPLogParams) (probelink.HTTPLogResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.since = append(f.since, p.Since)
	res := probelink.HTTPLogResult{Epoch: "e1"}
	for _, en := range f.entries {
		res.Latest = en.Seq
		if en.Seq > p.Since {
			res.Entries = append(res.Entries, en)
		}
	}
	res.Count = len(res.Entries)
	return res, nil
}
func (f *httpFakeClient) Close() error { f.mu.Lock(); defer f.mu.Unlock(); f.closed = true; return nil }
func (f *httpFakeClient) Connected() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.closed
}

const petsSpec = `openapi: 3.0.0
info: {title: pets, version: "1"}
paths:
  /pets/{id}:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                required: [id, name]
                properties:
                  id: {type: integer}
                  name: {type: string}
`

func jsonHeaders() map[string]string { return map[string]string{"Content-Type": "application/json"} }

// pet is a real GET /pets/<n> exchange.
func pet(seq int, body string) probelink.HTTPEntry {
	return probelink.HTTPEntry{Seq: seq, Method: "GET", URL: fmt.Sprintf("https://api.example.com/pets/%d", seq), Status: 200,
		RequestHeaders: map[string]string{"Authorization": "Bearer s3cr3t-token", "X-Api-Key": "key-9f8e7d6c", "Accept": "application/json"}, ResponseHeaders: jsonHeaders(),
		ResponseBody: body, ResponseBytes: int64(len(body))}
}

// openHTTPSession opens a held session on a fake agent that holds entries and returns the server and the session id.
func openHTTPSession(t *testing.T, entries ...probelink.HTTPEntry) (*Server, string, *httpFakeClient) {
	t.Helper()
	fc := &httpFakeClient{entries: entries}
	s := &Server{}
	s.sessionReg().dial = func(context.Context, string, int, string) (probelink.ProbeClient, string, error) { return fc, "", nil }
	t.Cleanup(s.stopJobs)
	text, isErr, rpcErr := call(t, s, "session_open", map[string]string{"host": "127.0.0.1", "token": "tok"})
	if isErr || rpcErr != nil {
		t.Fatalf("session_open: %s %v", text, rpcErr)
	}
	return s, sessionID(t, text), fc
}

func callMap(t *testing.T, s *Server, tool string, args map[string]string) map[string]any {
	t.Helper()
	text, isErr, rpcErr := call(t, s, tool, args)
	if rpcErr != nil || isErr {
		t.Fatalf("%s: isErr=%v rpcErr=%v text=%s", tool, isErr, rpcErr, text)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("%s did not answer JSON: %v: %s", tool, err, text)
	}
	return m
}

func writeSpec(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := os.WriteFile(p, []byte(petsSpec), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func num(m map[string]any, k string) int { f, _ := m[k].(float64); return int(f) }

// The three tools are listed, with the schema an agent needs, and say what they redact and bound.
func TestContractToolsListed(t *testing.T) {
	want := map[string][]string{
		"http_log":        {"session_id", "recording", "redact", "2000", "100"},
		"contract_check":  {"OpenAPI", "matches contract", "not_checked", "contracts.openapi", "64 KiB"},
		"contract_export": {"Pact v3", "--contracts-out", "dir", "passed"},
	}
	for name, subs := range want {
		var found bool
		for _, tl := range tools {
			if tl.Name != name {
				continue
			}
			found = true
			text := tl.Description
			for k, v := range tl.InputSchema.Properties {
				text += " " + k + " " + v.Description
			}
			for _, sub := range subs {
				if !strings.Contains(text, sub) {
					t.Errorf("%s: description and schema lack %q", name, sub)
				}
			}
		}
		if !found {
			t.Errorf("no %s tool", name)
		}
	}
}

func TestHTTPLogRedactsAndBounds(t *testing.T) {
	e1 := pet(1, `{"id":1,"name":"Rex"}`)
	e1.URL = "https://api.example.com/pets/1?api_key=SECRETKEY&page=2"
	e1.RequestBody = `{"password":"hunter2hunter2","user":"a"}`
	var entries []probelink.HTTPEntry
	entries = append(entries, e1)
	for i := 2; i <= 150; i++ {
		entries = append(entries, pet(i, strings.Repeat("x", 5000)))
	}
	s, sid, fc := openHTTPSession(t, entries...)

	// Default: the newest 20, no bodies, redacted.
	m := callMap(t, s, "http_log", map[string]string{"session_id": sid})
	if num(m, "matched") != 150 || num(m, "shown") != 20 || m["truncated"] != true {
		t.Errorf("matched/shown/truncated = %v/%v/%v", m["matched"], m["shown"], m["truncated"])
	}
	raw, _ := json.Marshal(m)
	if strings.Contains(string(raw), "key-9f8e7d6c") || strings.Contains(string(raw), "s3cr3t-token") || strings.Contains(string(raw), "response_body") {
		t.Errorf("a default answer holds a credential or a body: %.300s", raw)
	}
	ex := m["exchanges"].([]any)
	if first := ex[0].(map[string]any)["id"]; first != "131" {
		t.Errorf("the oldest shown exchange is %v, want 131 (the newest 20, oldest first)", first)
	}

	// The first exchange with bodies: query credential and body secret are masked.
	m = callMap(t, s, "http_log", map[string]string{"session_id": sid, "last": "150", "include_bodies": "true", "filter": "PETS/1?"})
	raw, _ = json.Marshal(m)
	for _, leak := range []string{"SECRETKEY", "hunter2hunter2", "s3cr3t-token", "key-9f8e7d6c"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("answer leaks %q: %.400s", leak, raw)
		}
	}
	if !strings.Contains(string(raw), "page=2") || num(m, "shown") != 1 {
		t.Errorf("the non-secret query parameter was lost or the filter matched %v: %.300s", m["shown"], raw)
	}

	// Bounded: 100 exchanges of 5 KB bodies, cut at 2000 characters each, stay under the answer limit.
	text, _, _ := call(t, s, "http_log", map[string]string{"session_id": sid, "last": "500", "include_bodies": "true"})
	if len(text) > maxHTTPLogBytes+2048 {
		t.Errorf("answer is %d bytes, limit %d", len(text), maxHTTPLogBytes)
	}
	m = callMap(t, s, "http_log", map[string]string{"session_id": sid, "last": "3", "include_bodies": "true"})
	for _, x := range m["exchanges"].([]any) {
		xm := x.(map[string]any)
		if n := len(xm["response_body"].(string)); n != maxBodyRunes || xm["body_cut"] != true {
			t.Errorf("body of %v: %d bytes, body_cut=%v", xm["id"], n, xm["body_cut"])
		}
	}

	// since reaches the agent.
	callMap(t, s, "http_log", map[string]string{"session_id": sid, "since": "148"})
	if got := fc.since[len(fc.since)-1]; got != 148 {
		t.Errorf("since sent to the agent = %d, want 148", got)
	}
}

func TestHTTPLogFilters(t *testing.T) {
	a := pet(1, "{}")
	b := pet(2, "{}")
	b.Method, b.Status = "POST", 503
	c := pet(3, "{}")
	c.Mocked = true
	s, sid, _ := openHTTPSession(t, a, b, c)
	for _, tc := range []struct {
		args map[string]string
		want int
	}{
		{map[string]string{"method": "post"}, 1},
		{map[string]string{"status": "5xx"}, 1},
		{map[string]string{"status": "200"}, 2},
		{map[string]string{"mocked": "true"}, 1},
		{map[string]string{"mocked": "false"}, 2},
		{map[string]string{"filter": "/pets/3"}, 1},
		{map[string]string{}, 3},
	} {
		tc.args["session_id"] = sid
		if m := callMap(t, s, "http_log", tc.args); num(m, "matched") != tc.want {
			t.Errorf("%v: matched %v, want %d", tc.args, m["matched"], tc.want)
		}
	}
}

func TestHTTPLogArgumentErrors(t *testing.T) {
	s, sid, _ := openHTTPSession(t, pet(1, "{}"))
	for name, args := range map[string]map[string]string{
		"no source":     {},
		"both sources":  {"session_id": sid, "recording": t.TempDir()},
		"unknown":       {"session_id": "nope"},
		"bad status":    {"session_id": sid, "status": "9xx"},
		"bad last":      {"session_id": sid, "last": "0"},
		"bad since":     {"session_id": sid, "since": "-1"},
		"bad mocked":    {"session_id": sid, "mocked": "maybe"},
		"no recordings": {"recording": t.TempDir()},
		"not a folder":  {"recording": filepath.Join(t.TempDir(), "missing")},
	} {
		text, isErr, rpcErr := call(t, s, "http_log", args)
		if !isErr && rpcErr == nil {
			t.Errorf("%s: want an error, got %s", name, text)
		}
	}
}

// writeBundle writes a recording bundle with the given exchanges the way `probe test --record` does.
func writeBundle(t *testing.T, dir string, exs ...record.Exchange) {
	t.Helper()
	b, err := record.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range exs {
		if err := b.WriteExchange(e); err != nil {
			t.Fatal(err)
		}
	}
}

func recExchange(id string, seq int, body string) record.Exchange {
	return record.Exchange{ID: id, Seq: seq, Method: "GET", URL: fmt.Sprintf("https://api.example.com/pets/%d", seq), Status: 200,
		ResponseHeaders: jsonHeaders(), ResponseBody: body, Source: "dart_io"}
}

func TestHTTPLogAndCheckFromRecording(t *testing.T) {
	root := t.TempDir()
	writeBundle(t, filepath.Join(root, "run1", "login"), recExchange("0001", 1, `{"id":1,"name":"Rex"}`), recExchange("0002", 2, `{"id":"two","name":"Tom"}`))
	writeBundle(t, filepath.Join(root, "run1", "logout"), recExchange("0001", 1, `{"id":3,"name":"Ann"}`))
	s := &Server{}

	m := callMap(t, s, "http_log", map[string]string{"recording": root})
	if num(m, "available") != 3 || num(m, "shown") != 3 {
		t.Fatalf("available/shown = %v/%v", m["available"], m["shown"])
	}
	ids := []string{}
	for _, x := range m["exchanges"].([]any) {
		ids = append(ids, x.(map[string]any)["id"].(string))
	}
	if strings.Join(ids, ",") != "run1/login/0001,run1/login/0002,run1/logout/0001" {
		t.Errorf("exchange ids = %v", ids)
	}
	// One bundle on its own works too.
	if m := callMap(t, s, "http_log", map[string]string{"recording": filepath.Join(root, "run1", "login")}); num(m, "available") != 2 {
		t.Errorf("one bundle: available = %v", m["available"])
	}

	c := callMap(t, s, "contract_check", map[string]string{"recording": root, "spec": writeSpec(t)})
	if c["ok"] != false || num(c, "checked") != 3 || num(c, "matched") != 2 || num(c, "mismatched") != 1 {
		t.Fatalf("check = %v", c)
	}
	res := c["results"].([]any)
	if len(res) != 1 || res[0].(map[string]any)["id"] != "run1/login/0002" {
		t.Fatalf("results = %v", res)
	}
	f := res[0].(map[string]any)["findings"].([]any)[0].(map[string]any)
	if f["pointer"] != "$.id" || !strings.Contains(f["message"].(string), "integer") || f["spec"] == "" {
		t.Errorf("finding = %v", f)
	}
}

func TestContractCheckVerdicts(t *testing.T) {
	good := pet(1, `{"id":1,"name":"Rex"}`)
	bad := pet(2, `{"id":2}`)
	mocked := pet(3, `{"id":"x"}`)
	mocked.Mocked = true
	failed := pet(4, "")
	failed.Status, failed.Error = 0, "SocketException: connection refused"
	unknown := pet(5, "{}")
	unknown.URL = "https://api.example.com/other"
	cut := pet(6, `{"id":6,"name":"Cut"}`)
	cut.ResponseBytes = 200 << 10
	undeclaredStatus := pet(7, "{}")
	undeclaredStatus.Status = 418
	s, sid, _ := openHTTPSession(t, good, bad, mocked, failed, unknown, cut, undeclaredStatus)
	spec := writeSpec(t)

	m := callMap(t, s, "contract_check", map[string]string{"session_id": sid, "spec": spec})
	want := map[string]int{"checked": 6, "matched": 1, "mismatched": 2, "not_checked": 3, "skipped_mocked": 1}
	for k, v := range want {
		if num(m, k) != v {
			t.Errorf("%s = %v, want %d (%v)", k, m[k], v, m)
		}
	}
	if m["ok"] != false {
		t.Error("ok must be false when anything mismatched or was not checked")
	}
	byID := map[string]map[string]any{}
	for _, r := range m["results"].([]any) {
		rm := r.(map[string]any)
		byID[rm["id"].(string)] = rm
	}
	if len(byID) != 5 || byID["1"] != nil {
		t.Errorf("results must list the 5 non-matching exchanges and not the match: %v", byID)
	}
	if byID["4"]["verdict"] != "not_checked" || !strings.Contains(byID["4"]["reason"].(string), "no response") {
		t.Errorf("failed request: %v", byID["4"])
	}
	if !strings.Contains(byID["6"]["reason"].(string), "cut at 64 KiB") {
		t.Errorf("cut body: %v", byID["6"])
	}
	if byID["5"]["verdict"] != "not_checked" || byID["7"]["verdict"] != "mismatch" {
		t.Errorf("undeclared url / status: %v %v", byID["5"], byID["7"])
	}

	// include_matches lists the match as well; last narrows to the newest.
	m = callMap(t, s, "contract_check", map[string]string{"session_id": sid, "spec": spec, "include_matches": "true", "last": "7", "filter": "pets/1"})
	if res := m["results"].([]any); len(res) != 1 || res[0].(map[string]any)["verdict"] != "match" {
		t.Errorf("include_matches = %v", m["results"])
	}
	m = callMap(t, s, "contract_check", map[string]string{"session_id": sid, "spec": spec, "last": "1", "mocked": "false"})
	if num(m, "checked") != 1 {
		t.Errorf("last 1: checked = %v", m["checked"])
	}
}

func TestContractCheckOKAndOwnExchange(t *testing.T) {
	s, sid, _ := openHTTPSession(t, pet(1, `{"id":1,"name":"Rex"}`))
	spec := writeSpec(t)
	if m := callMap(t, s, "contract_check", map[string]string{"session_id": sid, "spec": spec}); m["ok"] != true || num(m, "matched") != 1 {
		t.Errorf("a matching exchange: %v", m)
	}
	own := func(body string) map[string]any {
		return callMap(t, s, "contract_check", map[string]string{"spec": spec, "method": "GET", "url": "/pets/9", "status": "200", "content_type": "application/json", "body": body})
	}
	if m := own(`{"id":9,"name":"Z"}`); m["ok"] != true || len(m["results"].([]any)) != 1 {
		t.Errorf("own exchange that matches: %v", m)
	}
	if m := own(`{"id":"9","name":"Z"}`); m["ok"] != false || num(m, "mismatched") != 1 {
		t.Errorf("own exchange that does not match: %v", m)
	}
	// Nothing real to check is not ok.
	empty, sid2, _ := openHTTPSession(t)
	if m := callMap(t, empty, "contract_check", map[string]string{"session_id": sid2, "spec": spec}); m["ok"] != false || m["note"] == nil {
		t.Errorf("no exchanges: %v", m)
	}
}

func TestContractCheckSpecFromProbeYAML(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(petsSpec), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "probe.yaml")
	if err := os.WriteFile(cfg, []byte("project:\n  name: Demo\n  app: com.example.demo\ncontracts:\n  openapi: openapi.yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, sid, _ := openHTTPSession(t, pet(1, `{"id":1,"name":"Rex"}`))
	if m := callMap(t, s, "contract_check", map[string]string{"session_id": sid, "config": cfg}); m["ok"] != true {
		t.Errorf("contracts.openapi of probe.yaml: %v", m)
	}
	// No contract at all is an error that says how to fix it.
	text, isErr, _ := call(t, s, "contract_check", map[string]string{"session_id": sid, "config": filepath.Join(dir, "none.yaml")})
	if !isErr || !strings.Contains(text, "contracts.openapi") {
		t.Errorf("no contract: isErr=%v %s", isErr, text)
	}
	text, isErr, _ = call(t, s, "contract_check", map[string]string{"session_id": sid, "spec": filepath.Join(dir, "missing.yaml")})
	if !isErr {
		t.Errorf("a missing spec file must be an error: %s", text)
	}
	// An own exchange needs method, url and status.
	text, isErr, _ = call(t, s, "contract_check", map[string]string{"spec": filepath.Join(dir, "openapi.yaml")})
	if !isErr || !strings.Contains(text, "session_id") {
		t.Errorf("no traffic: isErr=%v %s", isErr, text)
	}
}

func TestContractCheckResultsAreBounded(t *testing.T) {
	var entries []probelink.HTTPEntry
	for i := 1; i <= 120; i++ {
		entries = append(entries, pet(i, `{"id":"x"}`))
	}
	s, sid, _ := openHTTPSession(t, entries...)
	m := callMap(t, s, "contract_check", map[string]string{"session_id": sid, "spec": writeSpec(t)})
	if n := len(m["results"].([]any)); n != maxCheckResults {
		t.Errorf("results = %d, want %d", n, maxCheckResults)
	}
	if num(m, "results_truncated") != 70 || num(m, "mismatched") != 120 {
		t.Errorf("results_truncated/mismatched = %v/%v", m["results_truncated"], m["mismatched"])
	}
}

func TestContractExportWritesPactLikeContractsOut(t *testing.T) {
	a := pet(1, `{"id":1,"name":"Rex"}`)
	a.URL = "https://api.example.com/pets/1?api_key=SECRETKEY"
	mocked := pet(2, `{"id":2,"name":"M"}`)
	mocked.Mocked = true
	failed := pet(3, "")
	failed.Status, failed.Error = 0, "boom"
	s, sid, _ := openHTTPSession(t, a, mocked, failed)
	dir := filepath.Join(t.TempDir(), "pacts")

	m := callMap(t, s, "contract_export", map[string]string{"session_id": sid, "dir": dir, "consumer": "demo-app"})
	w := m["written"].([]any)
	if len(w) != 1 {
		t.Fatalf("written = %v", m)
	}
	f := w[0].(map[string]any)
	if f["provider"] != "api.example.com" || num(f, "interactions") != 1 {
		t.Errorf("file = %v", f)
	}
	got, err := os.ReadFile(f["path"].(string))
	if err != nil {
		t.Fatal(err)
	}
	// The same bytes the --contracts-out code writes for the same exchange.
	b := pact.New("demo-app")
	b.Add(a, nil)
	files, _ := b.Files()
	if string(got) != string(files[0].Data) {
		t.Errorf("the tool wrote other bytes than pact.Builder:\n%s\nwant\n%s", got, files[0].Data)
	}
	if strings.Contains(string(got), "SECRETKEY") || strings.Contains(string(got), "s3cr3t-token") {
		t.Errorf("the pact holds a credential: %s", got)
	}
	if !strings.Contains(m["skipped_text"].(string), "1 mocked") || !strings.Contains(m["skipped_text"].(string), "1 without a response") {
		t.Errorf("skipped_text = %v", m["skipped_text"])
	}
	if m["pact_spec"] != pact.SpecVersion {
		t.Errorf("pact_spec = %v", m["pact_spec"])
	}
}

func TestContractExportFromRecordingAndConsumerFromConfig(t *testing.T) {
	root := t.TempDir()
	writeBundle(t, filepath.Join(root, "t1"), recExchange("0001", 1, `{"id":1,"name":"Rex"}`))
	cfg := filepath.Join(t.TempDir(), "probe.yaml")
	if err := os.WriteFile(cfg, []byte("project:\n  name: Shop\n  app: com.example.shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "p")
	m := callMap(t, &Server{}, "contract_export", map[string]string{"recording": root, "dir": out, "config": cfg})
	w := m["written"].([]any)
	if len(w) != 1 || !strings.HasSuffix(w[0].(map[string]any)["path"].(string), "Shop-api.example.com.json") {
		t.Errorf("written = %v", m["written"])
	}
}

func TestContractExportWithNothingWritesNothing(t *testing.T) {
	mocked := pet(1, "{}")
	mocked.Mocked = true
	s, sid, _ := openHTTPSession(t, mocked)
	dir := filepath.Join(t.TempDir(), "none")
	m := callMap(t, s, "contract_export", map[string]string{"session_id": sid, "dir": dir})
	if len(m["written"].([]any)) != 0 || m["note"] == nil {
		t.Errorf("answer = %v", m)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the folder was created although nothing was written")
	}
	for name, args := range map[string]map[string]string{
		"no dir":    {"session_id": sid},
		"no source": {"dir": dir},
	} {
		if text, isErr, rpcErr := call(t, s, "contract_export", args); !isErr && rpcErr == nil {
			t.Errorf("%s: want an error, got %s", name, text)
		}
	}
}

func TestExchangeFiltersStatus(t *testing.T) {
	for _, tc := range []struct {
		in      string
		wantErr bool
	}{{"200", false}, {"5xx", false}, {"5XX", false}, {"99", true}, {"600", true}, {"6xx", true}, {"abc", true}, {"", false}} {
		_, err := parseFilters(map[string]string{"status": tc.in})
		if (err != nil) != tc.wantErr {
			t.Errorf("status %q: err = %v", tc.in, err)
		}
	}
}

// A mismatch lists at most five findings and says how many more there were.
func TestContractCheckLimitsFindingsPerExchange(t *testing.T) {
	spec := filepath.Join(t.TempDir(), "list.yaml")
	doc := "openapi: 3.0.0\ninfo: {title: l, version: \"1\"}\npaths:\n  /nums:\n    get:\n      responses:\n        \"200\":\n          description: ok\n          content:\n            application/json:\n              schema:\n                type: array\n                items: {type: integer}\n"
	if err := os.WriteFile(spec, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	en := pet(1, `["a","b","c","d","e","f","g"]`)
	en.URL = "https://api.example.com/nums"
	s, sid, _ := openHTTPSession(t, en)
	m := callMap(t, s, "contract_check", map[string]string{"session_id": sid, "spec": spec})
	r := m["results"].([]any)[0].(map[string]any)
	if n := len(r["findings"].([]any)); n != maxFindingsEach {
		t.Errorf("findings = %d, want %d: %v", n, maxFindingsEach, r)
	}
	if num(r, "more_findings") < 1 {
		t.Errorf("more_findings = %v", r["more_findings"])
	}
}
