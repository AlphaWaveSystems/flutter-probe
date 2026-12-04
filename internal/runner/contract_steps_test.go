package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

const ordersContract = `openapi: 3.0.3
info: {title: shop, version: "1"}
paths:
  /api/orders:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                required: [items]
                properties:
                  items:
                    type: array
                    items:
                      type: object
                      required: [id, total]
                      properties:
                        id: {type: integer}
                        total: {type: number}
        "401":
          description: no
`

func writeContract(t *testing.T) []string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := os.WriteFile(p, []byte(ordersContract), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{p}
}

func runContract(t *testing.T, files []string, entries []probelink.HTTPEntry, body string) error {
	t.Helper()
	prog, err := parser.ParseFile("test \"t\"\n" + body)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(&httpFake{epoch: "e1", entries: entries}, nil, nil, 2*time.Second, false)
	e.SetContractFiles(files)
	return e.RunBody(context.Background(), prog.Tests[0].Body)
}

func orders(status int, ct, body string) probelink.HTTPEntry {
	e := probelink.HTTPEntry{Seq: 1, Method: "GET", URL: "https://api.example.com/api/orders", Status: status, ResponseBody: body, ResponseBytes: int64(len(body))}
	if ct != "" {
		e.ResponseHeaders = map[string]string{"Content-Type": ct}
	}
	return e
}

func TestSeeResponseMatchesContract(t *testing.T) {
	files := writeContract(t)
	big := `{"items":[` + strings.Repeat(`{"id":1,"total":2.5},`, 4000) + `{"id":2,"total":1}]}`
	cut := orders(200, "application/json", big[:agentBodyLimit])
	cut.ResponseBytes = int64(len(big))
	failed := orders(0, "", "")
	failed.Error = "SocketException: connection refused"

	cases := []struct {
		name    string
		files   []string
		entry   probelink.HTTPEntry
		script  string
		wantErr []string // all must appear; nil means the step passes
	}{
		{name: "matching response passes", files: files,
			entry:  orders(200, "application/json; charset=utf-8", `{"items":[{"id":1,"total":9.5}]}`),
			script: `  see response GET "/api/orders" matches contract`},
		{name: "wrong type in the body fails with its place", files: files,
			entry:   orders(200, "application/json", `{"items":[{"id":"1","total":9.5}]}`),
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"does not match the contract", "$.items[0].id", "GET /api/orders"}},
		{name: "undeclared status fails", files: files,
			entry:   orders(500, "application/json", `{"error":"boom"}`),
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"status 500 is not declared", "-> 500"}},
		{name: "undeclared content type fails", files: files,
			entry:   orders(200, "text/html", `<html></html>`),
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"content type text/html is not declared"}},
		{name: "a url the contract does not declare is not checked, so the step fails", files: files,
			entry:   probelink.HTTPEntry{Seq: 1, Method: "GET", URL: "https://api.example.com/api/other", Status: 200, ResponseBody: `{}`, ResponseBytes: 2},
			script:  `  see response "/api/other" matches contract`,
			wantErr: []string{"not checked", "/api/other"}},
		{name: "a body cut at the agent limit is not checked", files: files,
			entry:   cut,
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"not checked", "64 KiB"}},
		{name: "a cut body still fails on a status the contract does not declare", files: files,
			entry:   func() probelink.HTTPEntry { e := cut; e.Status = 500; return e }(),
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"does not match the contract", "status 500"}},
		{name: "a failed request is not checked", files: files,
			entry:   failed,
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"not checked", "no response"}},
		{name: "no contract configured", files: nil,
			entry:   orders(200, "application/json", `{"items":[]}`),
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"contracts.openapi"}},
		{name: "a contract file that is missing", files: []string{filepath.Join(t.TempDir(), "nope.yaml")},
			entry:   orders(200, "application/json", `{"items":[]}`),
			script:  `  see response "/api/orders" matches contract`,
			wantErr: []string{"nope.yaml"}},
		{name: "if response matches contract is false on a drift, so its body is skipped", files: files,
			entry:   orders(200, "application/json", `{"items":[{"id":"x","total":1}]}`),
			script:  "  if response \"/api/orders\" matches contract\n    see response \"/api/orders\" status 418\n",
			wantErr: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := runContract(t, tc.files, []probelink.HTTPEntry{tc.entry}, tc.script+"\n")
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("want a pass, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("want a failure containing %q, got a pass", tc.wantErr)
			}
			for _, w := range tc.wantErr {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
		})
	}
}

// A drifted response must not print a secret the app sent: the message goes through the same masking as the body hint.
func TestSeeResponseMatchesContractMasksSecrets(t *testing.T) {
	files := writeContract(t)
	entry := orders(200, "application/json", `{"items":[{"id":"Bearer abcdefghijklmnopqrstuvwxyz0123456789","total":1}]}`)
	err := runContract(t, files, []probelink.HTTPEntry{entry}, `  see response "/api/orders" matches contract`+"\n")
	if err == nil {
		t.Fatal("want a failure")
	}
	if strings.Contains(err.Error(), "abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Errorf("the message carries the token: %v", err)
	}
}

func TestMatchesContractIsParsedAsAResponseCheck(t *testing.T) {
	prog, err := parser.ParseFile("test \"t\"\n  see response GET \"/api/orders\" matches contract\n")
	if err != nil {
		t.Fatal(err)
	}
	st, ok := prog.Tests[0].Body[0].(parser.HTTPStep)
	if !ok || st.Kind != parser.HTTPSeeResponse || st.Check.Kind != parser.CheckContract || st.Ref.Method != "GET" || st.Ref.Pattern != "/api/orders" {
		t.Fatalf("parsed as %#v", prog.Tests[0].Body[0])
	}
	if got := describeCheck(st.Check); got != "matches contract" {
		t.Errorf("describeCheck = %q", got)
	}
}
