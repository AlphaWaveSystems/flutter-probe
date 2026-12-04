package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

const contractTestSpec = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /users/{id}:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                additionalProperties: false
                required: [id, name]
                properties:
                  id: {type: integer}
                  name: {type: string}
`

const contractSecret = "hunter2-Zq9XkLm3Vb7Rt5"

// contractWorkspace is a workspace folder with a probe.yaml that names the contract, and an App that has it open.
func contractWorkspace(t *testing.T, c *fakeNetClient, spec string) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "api.yaml"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte("contracts:\n  openapi: api.yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := netApp(c)
	a.workspace = dir
	return a, dir
}

func ex(seq int, url string, status int, body string) probelink.HTTPEntry {
	return probelink.HTTPEntry{
		Seq: seq, Method: "GET", URL: url, Status: status, DurationMs: 3,
		ResponseHeaders: map[string]string{"Content-Type": "application/json"},
		ResponseBody:    body, ResponseBytes: int64(len(body)),
	}
}

func TestNetContractColumnStatesAndRedaction(t *testing.T) {
	cut := ex(6, "https://api.example.test/users/1", 200, `{"id":1,"name":"a"}`)
	cut.ResponseBytes = 200 * 1024 // the agent kept only the first part
	failed := ex(5, "https://api.example.test/users/1", 0, "")
	failed.Error = "connection reset"
	c := &fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e", Latest: 8, Entries: []probelink.HTTPEntry{
		ex(1, "https://api.example.test/users/1", 200, `{"id":1,"name":"ana"}`),
		ex(2, "https://api.example.test/users/2", 200, `{"id":"`+contractSecret+`","name":"ana"}`),
		ex(3, "https://api.example.test/users/3", 200, `{"id":3}`),
		ex(4, "https://api.example.test/orders", 200, `{"token":"`+contractSecret+`"}`),
		failed,
		cut,
		ex(7, "https://api.example.test/users/7", 500, `{"error":"`+contractSecret+`"}`),
		ex(8, "https://api.example.test/users/8", 200, `{"id":8,"name":"x","`+contractSecret+`@mail.test":1}`),
	}}}
	a, _ := contractWorkspace(t, c, contractTestSpec)
	got, err := a.HTTPExchanges(NetFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !got.ContractOn {
		t.Fatal("ContractOn is false although the workspace names a contract")
	}
	if len(c.params) != 1 || c.params[0].NoBodies {
		t.Fatalf("with a contract the listing must read the bodies to check them: %+v", c.params)
	}
	cases := []struct {
		seq    int
		state  string
		reason string
	}{
		{1, contractOK, "matches the contract"},
		{2, contractViolation, "a value has the wrong type at $.id (GET /users/{id})"},
		{3, contractViolation, "a required property is missing at $ (GET /users/{id})"},
		{4, contractNotChecked, "no operation in the contract matches this request"},
		{5, contractNotChecked, "the exchange has no response"},
		{6, contractNotChecked, "the body is cut at 64 KiB"},
		{7, contractViolation, "the status is not declared (GET /users/{id})"},
		{8, contractViolation, "a property is not declared in the schema (GET /users/{id})"},
	}
	if len(got.Rows) != len(cases) {
		t.Fatalf("%d rows", len(got.Rows))
	}
	for i, tc := range cases {
		r := got.Rows[i]
		if r.Seq != tc.seq || r.Contract != tc.state || !strings.Contains(r.ContractNote, tc.reason) {
			t.Errorf("row %d = %q / %q, want %q containing %q", tc.seq, r.Contract, r.ContractNote, tc.state, tc.reason)
		}
	}
	// No value of a body reaches the page, whatever the finding quoted: not in a row, not in the detail.
	assertContractClean(t, "the listing", got)
	d, err := a.HTTPExchange("e", 2)
	if err != nil {
		t.Fatal(err)
	}
	if d.Contract != contractViolation || d.ContractNote == "" {
		t.Fatalf("detail contract = %q / %q", d.Contract, d.ContractNote)
	}
	for _, r := range got.Rows {
		if strings.Contains(r.ContractNote, "@") || strings.Contains(r.ContractNote, "\"") {
			t.Errorf("row %d note quotes something: %q", r.Seq, r.ContractNote)
		}
	}
}

func assertContractClean(t *testing.T, what string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), contractSecret) || strings.Contains(string(b), contractSecret[:10]) {
		t.Fatalf("%s carries a value of a response body: %s", what, b)
	}
}

func TestNetContractFilterAndMoreFindings(t *testing.T) {
	c := &fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e", Latest: 2, Entries: []probelink.HTTPEntry{
		ex(1, "https://api.example.test/users/1", 200, `{"id":"x","name":5,"extra":1}`),
		ex(2, "https://api.example.test/users/2", 200, `{"id":2,"name":"b"}`),
	}}}
	a, _ := contractWorkspace(t, c, contractTestSpec)
	l, err := a.HTTPExchanges(NetFilter{Text: "api.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Rows) != 2 || l.Rows[0].Contract != contractViolation || !strings.Contains(l.Rows[0].ContractNote, "more)") || l.Rows[1].Contract != contractOK {
		t.Fatalf("filtered rows = %+v", l.Rows)
	}
}

func TestNetContractAbsentOrBroken(t *testing.T) {
	// No contract in the workspace: no column, no bodies read, as before.
	c := &fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e", Latest: 1, Entries: []probelink.HTTPEntry{ex(1, "https://api.example.test/users/1", 200, `{}`)}}}
	a := netApp(c)
	a.workspace = t.TempDir()
	l, err := a.HTTPExchanges(NetFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if l.ContractOn || l.Rows[0].Contract != "" || !c.params[0].NoBodies {
		t.Fatalf("no contract: on=%v row=%q noBodies=%v", l.ContractOn, l.Rows[0].Contract, c.params[0].NoBodies)
	}
	// A contract that cannot be parsed: the column is there and every row says it was not checked, with a fixed text.
	c2 := &fakeNetClient{res: c.res}
	a2, _ := contractWorkspace(t, c2, "not: [valid openapi")
	l, err = a2.HTTPExchanges(NetFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !l.ContractOn || l.Rows[0].Contract != contractNotChecked || l.Rows[0].ContractNote != reasonLoadFailed {
		t.Fatalf("broken contract: %+v", l.Rows[0])
	}
}

func TestNetContractReloadsWhenTheFileChanges(t *testing.T) {
	c := &fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e", Latest: 1, Entries: []probelink.HTTPEntry{ex(1, "https://api.example.test/users/1", 200, `{"id":1,"name":"a"}`)}}}
	a, dir := contractWorkspace(t, c, contractTestSpec)
	state := func() string {
		l, err := a.HTTPExchanges(NetFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return l.Rows[0].Contract
	}
	if s := state(); s != contractOK {
		t.Fatalf("state = %q", s)
	}
	tightened := strings.Replace(contractTestSpec, "required: [id, name]", "required: [id, name, email]", 1)
	if err := os.WriteFile(filepath.Join(dir, "api.yaml"), []byte(tightened), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := state(); s != contractViolation {
		t.Fatalf("after the contract changed state = %q", s)
	}
}

func TestContractStatusIsOfflineAndSeedIsChecked(t *testing.T) {
	// A headless build's seeded log (no app) is checked the same way, with no network involved.
	a := &App{}
	a.workspace = func() string { _, d := contractWorkspace(t, &fakeNetClient{}, contractTestSpec); return d }()
	setNetSeed(probelink.HTTPLogResult{Epoch: "s", Latest: 1, Entries: []probelink.HTTPEntry{ex(1, "https://api.example.test/users/1", 200, `{"id":"bad"}`)}})
	defer func() { netSeed = nil }()
	l, err := a.HTTPExchanges(NetFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Rows[0].Contract != contractViolation {
		t.Fatalf("seeded row = %+v", l.Rows[0])
	}
}
