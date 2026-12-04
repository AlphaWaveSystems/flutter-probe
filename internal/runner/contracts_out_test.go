package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/pact"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

func apiEntry(seq int, method, url string, status int, body string) probelink.HTTPEntry {
	return probelink.HTTPEntry{
		Seq: seq, Method: method, URL: url, Status: status,
		ResponseHeaders: map[string]string{"Content-Type": "application/json"},
		RequestHeaders:  map[string]string{"Authorization": "Bearer abc.def.ghi-SECRET"},
		ResponseBody:    body, ResponseBytes: int64(len(body)),
	}
}

// TestCollectContracts: the exchanges of an attempt reach the builder; a mocked one does not; a value the test compared with `json ... equals`
// stays exact in the pact and every other value is checked by type.
func TestCollectContracts(t *testing.T) {
	mocked := apiEntry(3, "GET", "https://api.example.com/mocked", 200, `{"m":1}`)
	mocked.Mocked = true
	cases := []struct {
		name         string
		script       string
		wantPlan     any
		wantPlanRule bool
	}{
		{"asserted value is exact", "  see response GET \"/v1/me\" json \"plan\" equals \"pro\"\n", "pro", false},
		{"unasserted value is by type", "  see response GET \"/v1/me\" status 200\n", "string", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &httpFake{epoch: "e1", entries: []probelink.HTTPEntry{
				apiEntry(1, "GET", "https://api.example.com/v1/me", 200, `{"plan":"pro","id":4}`),
				apiEntry(2, "POST", "https://api.example.com/v1/login?token=SECRET", 401, `{"error":"no"}`),
				mocked,
			}}
			e, err := run(t, f, c.script)
			if err != nil {
				t.Fatal(err)
			}
			b := pact.New("shop")
			e.collectContracts(context.Background(), b)
			files, err := b.Files()
			if err != nil || len(files) != 1 {
				t.Fatalf("files = %d, %v", len(files), err)
			}
			text := string(files[0].Data)
			for _, bad := range []string{"SECRET", "/mocked", "Authorization"} {
				if strings.Contains(text, bad) {
					t.Errorf("%q must not be in the pact:\n%s", bad, text)
				}
			}
			var doc struct {
				Interactions []struct {
					Request  struct{ Method, Path string }
					Response struct {
						Status        int
						Body          map[string]any
						MatchingRules map[string]map[string]any
					}
				}
			}
			if err := json.Unmarshal(files[0].Data, &doc); err != nil || len(doc.Interactions) != 2 {
				t.Fatalf("interactions: %v\n%s", err, text)
			}
			var me = doc.Interactions[1] // /v1/login sorts before /v1/me
			if me.Request.Path != "/v1/me" {
				t.Fatalf("order: %+v", doc.Interactions)
			}
			if me.Response.Body["plan"] != c.wantPlan {
				t.Errorf("plan example = %v, want %v", me.Response.Body["plan"], c.wantPlan)
			}
			if _, has := me.Response.MatchingRules["body"]["$.plan"]; has != c.wantPlanRule {
				t.Errorf("matcher on $.plan = %v, want %v", has, c.wantPlanRule)
			}
			if _, has := me.Response.MatchingRules["body"]["$.id"]; !has {
				t.Error("an unasserted number is checked by type")
			}
			if b.Skipped().Mocked != 1 {
				t.Errorf("skipped = %+v", b.Skipped())
			}
		})
	}
}

// TestCollectContractsWithoutABuilderOrClient is a no-op, never a panic.
func TestCollectContractsWithoutABuilderOrClient(t *testing.T) {
	e := &Executor{}
	e.collectContracts(context.Background(), pact.New("x"))
	f := &httpFake{}
	e2, _ := run(t, f, "  wait 0 seconds\n")
	e2.collectContracts(context.Background(), nil)
}
