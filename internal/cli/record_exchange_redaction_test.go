package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/record"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// httpLogClient is a connected app whose request log is what the test says; any other call on it fails, and a recording treats that as
// an advisory warning.
type httpLogClient struct {
	probelink.ProbeClient
	res probelink.HTTPLogResult
}

func (c *httpLogClient) HTTPLog(context.Context, probelink.HTTPLogParams) (probelink.HTTPLogResult, error) {
	return c.res, nil
}

// `probe test --record` writes exchanges with the redactor Studio shows them with: a credential in a header, a URL, a JSON body or an
// error never reaches the recording, and an email and a home folder in a body are scrubbed as well, which the recorder's own redactor
// does not do.
func TestRecordingWritesExchangesThroughTheSharedRedactor(t *testing.T) {
	const secret = "hunter2-Xk9pq"
	dir := t.TempDir()
	file := filepath.Join(dir, "a.probe")
	if err := os.WriteFile(file, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := &httpLogClient{res: probelink.HTTPLogResult{Epoch: "e", Latest: 1, Entries: []probelink.HTTPEntry{{
		Seq: 1, Method: "POST", URL: "https://api.example.test/u?page=2&token=" + secret, Status: 200, Error: "failed: password=" + secret,
		RequestHeaders:  map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"},
		ResponseHeaders: map[string]string{"Set-Cookie": "sid=" + secret},
		RequestBody:     `{"password":"` + secret + `","mail":"jane.doe@example.com","dir":"/Users/alice/proj"}`,
		ResponseBody:    `{"ok":true}`,
	}}}}
	r := newRunRecording(filepath.Join(dir, "rec"))
	rec := r.NewDevice("Pixel 7")
	ev := runner.StepEvent{File: file, TestName: "login", Line: 1, Description: "step", Status: runner.StepStarted, At: time.Now()}
	_ = rec.BeginStep(client, ev)
	ev.Status = runner.StepPassed
	_ = rec.EndStep(client, ev)
	dirs, _ := r.Finish()
	if len(dirs) != 1 {
		t.Fatalf("dirs=%v", dirs)
	}
	files, _ := filepath.Glob(filepath.Join(dirs[0], "*", "http", "0001.json"))
	if len(files) != 1 {
		t.Fatalf("exchange files %v", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, leak := range []string{secret, "jane.doe", "alice"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q is in the recorded exchange:\n%s", leak, got)
		}
	}
	var e record.Exchange
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	if e.URL != "https://api.example.test/u?page=2&token=<redacted>" || e.Error != "failed: <redacted>" ||
		e.RequestHeaders["Authorization"] != "<redacted>" || e.RequestHeaders["Content-Type"] != "application/json" || e.ResponseHeaders["Set-Cookie"] != "<redacted>" ||
		e.RequestBody != `{"dir":"~/proj","mail":"[email]","password":"<redacted>"}` || e.ResponseBody != `{"ok":true}` {
		t.Errorf("recorded exchange %+v", e)
	}
}
