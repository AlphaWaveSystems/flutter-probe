package pact

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// This file checks the files of `--contracts-out` with the OFFICIAL Pact provider verifier (pact_verifier_cli, from
// pact-foundation/pact-reference, the Rust core every Pact language library shares). No broker is needed: the verifier reads a pact
// file, replays every request against a provider address and compares the answers with the pact's status, headers, body and matching
// rules. The provider here is a small local server that answers each request with the REAL response the app saw (not the synthetic
// shape the pact holds), so a wrong matching rule, a wrong path or a pact the verifier cannot read fails the test.
//
// The binary is pinned by version and by SHA-256 per platform, downloaded once into the user cache and checked on every run:
//
//	PROBE_PACT_VERIFIER_BIN=/path   use this binary (no download, no checksum)
//	PROBE_PACT_VERIFIER=required    fail instead of skip when the binary cannot be had (CI sets this)
//
// Offline, the test is skipped with a message that says so. A checksum that does not match is always a failure.

const verifierVersion = "1.5.1"

// verifierAssets: the asset of the pact_verifier_cli-v1.5.1 release of github.com/pact-foundation/pact-reference per GOOS/GOARCH, and
// the SHA-256 of the compressed file (the digest GitHub shows for the release asset).
var verifierAssets = map[string]struct{ name, sha256 string }{
	"linux/amd64":   {"pact-verifier-linux-x86_64.gz", "42d36282ffd477ab4770e29335747dead1eac3fab2bc850f7b8b94efa1d2fa67"},
	"linux/arm64":   {"pact-verifier-linux-aarch64.gz", "79ffd62ac38c7122ff69249a34aa0bb224f98e5793550ba9c257559609e83be3"},
	"darwin/arm64":  {"pact-verifier-macos-aarch64.gz", "40fdad8d7c9bd20a10257905f14a9c7aea26916fcb085d0325de9d04525b70bb"},
	"darwin/amd64":  {"pact-verifier-macos-x86_64.gz", "a5957824ce5558c305ff2599782f1793c73bfe203f5957565b363726a186190f"},
	"windows/amd64": {"pact-verifier-windows-x86_64.exe.gz", "ec3e7125e13b3170d9cbda6619c79326584dfe84dc06f32cd2e1eaff4da00046"},
}

// verifierBinary returns the path of the official verifier, or skips (or fails, when PROBE_PACT_VERIFIER=required) when it cannot be had.
func verifierBinary(t *testing.T) string {
	t.Helper()
	unavailable := func(format string, args ...any) string {
		msg := fmt.Sprintf(format, args...)
		if os.Getenv("PROBE_PACT_VERIFIER") == "required" {
			t.Fatalf("official Pact verifier required but unavailable: %s", msg)
		}
		t.Skipf("official Pact verifier not available (%s); set PROBE_PACT_VERIFIER_BIN or go online to run this check", msg)
		return ""
	}
	if p := os.Getenv("PROBE_PACT_VERIFIER_BIN"); p != "" {
		if _, err := os.Stat(p); err != nil {
			return unavailable("PROBE_PACT_VERIFIER_BIN: %v", err)
		}
		return p
	}
	asset, ok := verifierAssets[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return unavailable("no pinned release for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	dir := filepath.Join(cache, "flutterprobe", "pact-verifier", verifierVersion)
	bin := filepath.Join(dir, "pact-verifier")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if _, err := os.Stat(bin); err == nil {
		// The cache is only ever written after the checksum matched; a binary that is present is the pinned one unless someone replaced it,
		// so the compressed download is re-checked only when it is fetched. Check the running binary answers with the pinned version.
		if out, err := exec.Command(bin, "--version").Output(); err == nil && strings.Contains(string(out), "v"+verifierVersion) {
			return bin
		}
	}
	u := "https://github.com/pact-foundation/pact-reference/releases/download/pact_verifier_cli-v" + verifierVersion + "/" + asset.name
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(u)
	if err != nil {
		return unavailable("download %s: %v", asset.name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return unavailable("download %s: HTTP %d", asset.name, resp.StatusCode)
	}
	gz, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return unavailable("download %s: %v", asset.name, err)
	}
	sum := sha256.Sum256(gz)
	if got := hex.EncodeToString(sum[:]); got != asset.sha256 {
		t.Fatalf("checksum of %s is %s, pinned %s: refusing to run it", asset.name, got, asset.sha256)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatalf("gunzip %s: %v", asset.name, err)
	}
	raw, err := io.ReadAll(io.LimitReader(zr, 256<<20))
	if err != nil {
		t.Fatalf("gunzip %s: %v", asset.name, err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return unavailable("cache dir: %v", err)
	}
	tmp := bin + ".part"
	if err := os.WriteFile(tmp, raw, 0o755); err != nil {
		return unavailable("write %s: %v", tmp, err)
	}
	if err := os.Rename(tmp, bin); err != nil {
		return unavailable("install %s: %v", bin, err)
	}
	return bin
}

// stubProvider answers the requests of a pact with the real responses the app saw.
type stubProvider struct {
	answers map[string]probelink.HTTPEntry
	seen    []string
}

func requestKey(method string, u *url.URL, body string) string {
	q := u.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vs := append([]string(nil), q[k]...)
		sort.Strings(vs)
		parts = append(parts, k+"="+strings.Join(vs, ","))
	}
	return method + " " + u.EscapedPath() + "?" + strings.Join(parts, "&") + " " + strings.TrimSpace(body)
}

func (p *stubProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	// The pact holds a request body redacted and in compact JSON; the provider keys its answers by method, path and query, so a body
	// only tells the answers apart when two entries share a request line. The tests below keep those apart by query.
	key := requestKey(r.Method, r.URL, "")
	p.seen = append(p.seen, key+" body="+string(body))
	en, ok := p.answers[key]
	if !ok {
		http.Error(w, "no recorded answer for "+key, http.StatusNotImplemented)
		return
	}
	for k, v := range en.ResponseHeaders {
		w.Header().Set(k, v)
	}
	w.WriteHeader(en.Status)
	_, _ = io.WriteString(w, en.ResponseBody)
}

func jsonEntry(method, rawurl string, status int, body string) probelink.HTTPEntry {
	en := entry(method, rawurl, status, "application/json; charset=utf-8", body)
	return en
}

// verifyAll builds a pact from the exchanges, serves their real answers (or the overridden ones), runs the official verifier on each file
// and returns the verifier's output and whether it passed.
func verifyAll(t *testing.T, bin string, exchanges []probelink.HTTPEntry, asserted map[int][]string, override func(probelink.HTTPEntry) probelink.HTTPEntry) (string, bool) {
	t.Helper()
	b := New("fixture-app")
	prov := &stubProvider{answers: map[string]probelink.HTTPEntry{}}
	for i, en := range exchanges {
		if !b.Add(en, asserted[i]) {
			t.Fatalf("exchange %d (%s %s) was not added: %+v", i, en.Method, en.URL, b.Skipped())
		}
		u, _ := url.Parse(en.URL)
		ans := en
		if override != nil {
			ans = override(en)
		}
		prov.answers[requestKey(strings.ToUpper(en.Method), u, "")] = ans
	}
	dir := t.TempDir()
	paths, err := b.Write(dir)
	if err != nil || len(paths) == 0 {
		t.Fatalf("write: %v %v", paths, err)
	}
	srv := httptest.NewServer(prov)
	defer srv.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	var all strings.Builder
	ok := true
	for _, p := range paths {
		cmd := exec.Command(bin, "--file", p, "--hostname", host, "--port", port, "--provider-name", "fixture-provider", "--no-colour")
		out, err := cmd.CombinedOutput()
		fmt.Fprintf(&all, "== %s\n%s\n", filepath.Base(p), out)
		if err != nil {
			ok = false
		}
	}
	return all.String(), ok
}

// fixtureExchanges covers every shape the writer produces: object, array and scalar roots, nesting, null, decimal and integer numbers,
// booleans, empty containers, member names that need bracket paths, query values (several, encoded), an encoded path, a JSON request
// body, a form body, a status without a body, a non-JSON body and an error status.
func fixtureExchanges() []probelink.HTTPEntry {
	api := "https://api.example.test"
	post := jsonEntry("POST", api+"/orders?kind=new", 201, `{"id":"o-1","total":12.5,"paid":false,"items":[{"sku":"a","qty":2},{"sku":"b","qty":1}]}`)
	post.RequestHeaders = map[string]string{"Content-Type": "application/json", "Accept": "application/json", "Authorization": "Bearer should-not-appear"}
	post.RequestBody = `{"sku":"a","qty":2}`
	form := entry("POST", api+"/login?via=form", 200, "application/json", `{"ok":true}`)
	form.RequestHeaders = map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	form.RequestBody = "user=ann&lang=en"
	text := entry("GET", api+"/health?fmt=text", 200, "text/plain; charset=utf-8", "ok")
	noBody := entry("DELETE", api+"/orders/o-1", 204, "", "")
	return []probelink.HTTPEntry{
		jsonEntry("GET", api+"/items?page=2&tag=a&tag=b%20c", 200, `{"items":[{"id":1,"name":"x","price":1.25,"tags":["a","b"],"gone":null}],"empty":[],"nested":{"deep":{"ok":true}},"a-b":"dash","it's":1,"":2,"back\\slash":3}`),
		jsonEntry("GET", api+"/list?root=array", 200, `[{"id":1},{"id":2}]`),
		jsonEntry("GET", api+"/count?root=number", 200, `42`),
		jsonEntry("GET", api+"/name?root=string", 200, `"Ann"`),
		jsonEntry("GET", api+"/empty?root=object", 200, `{}`),
		jsonEntry("GET", api+"/users/ann%20b/profile", 200, `{"name":"Ann B","age":31}`),
		jsonEntry("GET", api+"/orders/missing", 404, `{"error":"not found","code":404}`),
		jsonEntry("GET", api+"/exact?x=1", 200, `{"status":"ready","version":3,"flag":true,"other":"varies"}`),
		post, form, text, noBody,
		jsonEntry("GET", "https://other.example.test/ping", 200, `{"pong":true}`),
	}
}

// TestOfficialVerifierAcceptsExport: every file the writer produces is read by the official verifier, replayed against a provider that
// answers with the real responses, and verified.
func TestOfficialVerifierAcceptsExport(t *testing.T) {
	bin := verifierBinary(t)
	exchanges := fixtureExchanges()
	asserted := map[int][]string{7: {"status", "version", "flag"}}
	out, ok := verifyAll(t, bin, exchanges, asserted, nil)
	if !ok {
		t.Fatalf("the official Pact verifier (v%s) rejected the export:\n%s", verifierVersion, out)
	}
	// Every interaction was replayed and its status was checked: a pact the verifier skipped would pass "ok" with nothing verified.
	if got := strings.Count(out, "has status code "); got != len(exchanges) {
		t.Errorf("the verifier checked %d interactions, the run had %d:\n%s", got, len(exchanges), out)
	}
	if strings.Contains(out, "(FAILED)") || strings.Contains(out, "Failed to load pact") {
		t.Errorf("unexpected failure text:\n%s", out)
	}
}

// TestOfficialVerifierCatchesADrift: the check is real. A provider that changes a type, drops a field, changes the status, changes an
// asserted exact value or changes the content type makes the official verifier fail on the same files.
func TestOfficialVerifierCatchesADrift(t *testing.T) {
	bin := verifierBinary(t)
	asserted := map[int][]string{7: {"status", "version", "flag"}}
	cases := []struct {
		name   string
		target string // the request path the change applies to
		change func(probelink.HTTPEntry) probelink.HTTPEntry
	}{
		{"a number becomes a string", "/items", func(e probelink.HTTPEntry) probelink.HTTPEntry {
			e.ResponseBody = strings.Replace(e.ResponseBody, `"id":1`, `"id":"1"`, 1)
			return e
		}},
		{"a field is dropped", "/users/ann%20b/profile", func(e probelink.HTTPEntry) probelink.HTTPEntry {
			e.ResponseBody = `{"name":"Ann B"}`
			return e
		}},
		{"the status changes", "/orders/missing", func(e probelink.HTTPEntry) probelink.HTTPEntry {
			e.Status = 500
			return e
		}},
		{"an asserted value changes", "/exact", func(e probelink.HTTPEntry) probelink.HTTPEntry {
			e.ResponseBody = strings.Replace(e.ResponseBody, `"ready"`, `"stopped"`, 1)
			return e
		}},
		{"the content type changes", "/list", func(e probelink.HTTPEntry) probelink.HTTPEntry {
			e.ResponseHeaders = map[string]string{"Content-Type": "text/html"}
			return e
		}},
		{"an array becomes empty", "/list", func(e probelink.HTTPEntry) probelink.HTTPEntry {
			e.ResponseBody = `[]`
			return e
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, ok := verifyAll(t, bin, fixtureExchanges(), asserted, func(e probelink.HTTPEntry) probelink.HTTPEntry {
				if strings.Contains(e.URL, c.target) {
					return c.change(e)
				}
				return e
			})
			if ok {
				t.Fatalf("the verifier passed a provider that drifted (%s):\n%s", c.name, out)
			}
			// It failed on the drift, not because it could not read the pact.
			if strings.Contains(out, "Failed to load pact") || !strings.Contains(out, "(FAILED)") {
				t.Errorf("%s: the failure is not a verification failure:\n%s", c.name, out)
			}
		})
	}
}

// TestPinnedVerifierAssets: the pins are well formed, so a bad edit is caught without the network.
func TestPinnedVerifierAssets(t *testing.T) {
	for platform, a := range verifierAssets {
		if len(a.sha256) != 64 || strings.Trim(a.sha256, "0123456789abcdef") != "" {
			t.Errorf("%s: sha256 %q is not 64 lower-case hex characters", platform, a.sha256)
		}
		if !strings.HasPrefix(a.name, "pact-verifier-") || !strings.HasSuffix(a.name, ".gz") {
			t.Errorf("%s: unexpected asset name %q", platform, a.name)
		}
	}
}
