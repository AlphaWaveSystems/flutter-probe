package record

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// A recorder writes an exchange with the redactor of its options, with every part of it going through the matching member, and an
// option that names none keeps this package's own redactor (the default the other recorder tests cover).
func TestRecorderWritesExchangesWithTheRedactorOfItsOptions(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "test.probe")
	if err := os.WriteFile(file, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	var bodies []string
	r := NewRecorder(Options{Dir: filepath.Join(root, "rec"), RunID: "run", Device: "device", Screenshots: "never", CLIVersion: "v", Exchanges: ExchangeRedactor{
		URL:     func(s string) string { return "url(" + s + ")" },
		Headers: func(h map[string]string) map[string]string { return map[string]string{"n": "headers"} },
		Body:    func(b, ct string) string { bodies = append(bodies, ct); return "body(" + b + ")" },
		Text:    func(s string) string { return "text(" + s + ")" },
	}})
	c := &recorderClient{replies: []recorderReply{{result: probelink.HTTPLogResult{Epoch: "one", Latest: 1, Entries: []probelink.HTTPEntry{{
		Seq: 1, Method: "GET", URL: "u", Status: 200, Error: "e", RequestBody: "rq", ResponseBody: "rs",
		RequestHeaders: map[string]string{"content-type": "text/x-request"}, ResponseHeaders: map[string]string{"Content-Type": "text/x-response"},
	}}}}}}
	ev := Event{File: file, TestName: "t", Attempt: 1, Line: 1, Description: "d", Status: "started", At: time.Now()}
	recordStep(t, r, c, ev, "passed")
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	e := readRecorderJSON[Exchange](t, filepath.Join(root, "rec", "t-attempt-1", "http", "0001.json"))
	if e.URL != "url(u)" || e.Error != "text(e)" || e.RequestBody != "body(rq)" || e.ResponseBody != "body(rs)" || e.RequestHeaders["n"] != "headers" || e.ResponseHeaders["n"] != "headers" {
		t.Errorf("exchange %+v", e)
	}
	if strings.Join(bodies, ",") != "text/x-request,text/x-response" {
		t.Errorf("content types given to the body redactor: %v", bodies)
	}
}
