package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/netredact"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/record"
)

// There is one redactor for an HTTP exchange. This test sends one corpus of exchanges down both paths that show or keep one, and
// compares what comes out: Studio's detail of an exchange (what the page shows), and a recording written the way `probe test --record`
// writes it (the recorder with the CLI's redactor, which is what the contract export and the MCP tools read back too).
//
// The paths may differ in three things only, none of which is a decision about what is a secret: the spelling of the mark ("[redacted]"
// on the page, "<redacted>" in a recording), JSON written indented on the page and compact in a recording, and the value of a query
// parameter whose name is not a secret (the page shows none, a recording keeps it). Everything else must be identical.

const (
	oneJWT  = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLTEifQ.c2lnbmF0dXJlLXZhbHVlLTEyMw"
	oneCard = "4111 1111 1111 1111"
)

// oneCorpus has a secret in every position the agent records: header names of every family, a token split by an invisible character, a
// credential in a URL, a body of each kind, an error text, an email and a home folder.
func oneCorpus() []probelink.HTTPEntry {
	split := func(s string) string { return s[:len(s)/2] + "\u200b" + s[len(s)/2:] }
	return []probelink.HTTPEntry{
		{ // headers
			Seq: 1, Method: "get", URL: "https://api.example.test/v1/items", Status: 200,
			RequestHeaders: map[string]string{
				"Authorization": "Bearer " + oneJWT, "Cookie": "sid=" + netPlain, "X-Api-Key": netPlain, "X_Auth_Token": netPlain, "Proxy-Authorization": "Basic dXNlcjpwYXNzd29yZA==",
				"Content-Type": "application/json", "X-Request-Id": "5d41402a-bc4b-4aa9-8f1e-0123456789ab", "Accept": "application/json",
				"X-Trace": split(netToken), "X-Note": "from " + netEmail + " at " + netHome, "Digest-Info": `Digest username="a", response="` + netPlain + `", cnonce="` + netPlain + `"`,
				"X-Plain": "sid=" + netPlain + "; theme=dark",
			},
			ResponseHeaders: map[string]string{
				"Set-Cookie": "sid=" + netPlain, "Location": "https://x.example.test/cb?code=" + netPlain, "Referer": "https://y.example.test/?token=" + netPlain,
				"Content-Type": "application/json", "X-Jwt-Echo": oneJWT,
			},
		},
		{ // JSON bodies with credentials, a card, an email, a home folder
			Seq: 2, Method: "post", URL: "https://api.example.test/login", Status: 200,
			RequestHeaders:  map[string]string{"Content-Type": "application/json"},
			ResponseHeaders: map[string]string{"Content-Type": "application/json; charset=utf-8"},
			RequestBody:     `{"password":"` + netPlain + `","user":"` + netEmail + `","nested":{"apiKey":"` + netPlain + `","list":[{"token":"` + netPlain + `"},{"n":1}]},"card":"` + oneCard + `"}`,
			ResponseBody:    `{"access_token":"` + netPlain + `","home":"` + netHome + `","note":"` + netToken + `","jwt":"` + oneJWT + `","pass` + "\u200b" + `word":"` + netPlain + `","ok":true,"n":12}`,
		},
		{ // a form, with a value that is JSON
			Seq: 3, Method: "post", URL: "https://api.example.test/oauth", Status: 200,
			RequestHeaders:  map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
			ResponseHeaders: map[string]string{"Content-Type": "text/plain"},
			RequestBody:     "grant_type=password&client_secret=" + netPlain + "&scope=read&payload=%7B%22password%22%3A%22" + netPlain + "%22%7D&email=" + netEmail,
			ResponseBody:    "password=" + netPlain + "\nstatus=ok\nauthorization: Bearer " + oneJWT + "\n",
		},
		{ // XML, HTML and YAML
			Seq: 4, Method: "put", URL: "https://api.example.test/doc", Status: 200,
			RequestHeaders:  map[string]string{"Content-Type": "application/xml"},
			ResponseHeaders: map[string]string{"Content-Type": "text/html"},
			RequestBody:     `<req><user>ann</user><password>` + netPlain + `</password><item key="api_key" value="` + netPlain + `"/></req>`,
			ResponseBody:    `<form><input type="password" name="pw" value="` + netPlain + `"><input name="csrf" value="` + netPlain + `"><p>` + netEmail + `</p></form>`,
		},
		{ // a URL with every kind of credential, an error text with one
			Seq: 5, Method: "delete", URL: "https://user:" + netPlain + "@api.example.test/u/" + netEmail + "/" + oneJWT + "?access_token=" + netPlain + "&api_key=" + netPlain + "&sig=" + netPlain + "#" + netPlain,
			Status: 500, Error: "request to https://api.example.test/x?token=" + netPlain + " failed for " + netToken + " in " + netHome,
		},
		{ // a body of plain text with shapes in it
			Seq: 6, Method: "post", URL: "https://api.example.test/echo", Status: 200,
			RequestHeaders:  map[string]string{"Content-Type": "text/plain"},
			ResponseHeaders: map[string]string{"Content-Type": "text/plain"},
			RequestBody:     "my key is " + netToken + " and my card " + oneCard + " and " + split(netToken),
			ResponseBody:    "token: " + netPlain + "\nuser " + netEmail + " in " + netHome + "\n",
		},
	}
}

// oneSpelling puts a text from either path in one spelling: the mark of the page, and JSON with no indentation.
func oneSpelling(s string) string {
	s = strings.ReplaceAll(s, netredact.Placeholder, redactedMark)
	t := strings.TrimSpace(s)
	if t != "" && (t[0] == '{' || t[0] == '[') {
		var v any
		if json.Unmarshal([]byte(t), &v) == nil {
			if b, err := json.Marshal(v); err == nil {
				return string(b)
			}
		}
	}
	return s
}

// recorded writes the corpus the way a recording of a run is written and reads the exchange files back.
func recorded(t *testing.T, entries []probelink.HTTPEntry) []record.Exchange {
	t.Helper()
	root := t.TempDir()
	file := filepath.Join(root, "test.probe")
	if err := os.WriteFile(file, []byte("test one"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := record.NewRecorder(record.Options{Dir: filepath.Join(root, "rec"), RunID: "run", Device: "device", Screenshots: "never", CLIVersion: "v", Exchanges: netredact.ForRecorder()})
	client := &fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e1", Latest: len(entries), Entries: entries}}
	ev := record.Event{File: file, TestName: "one", Attempt: 1, Line: 1, Description: "step", Status: "started", At: time.Now()}
	if err := r.BeginStep(client, ev); err != nil {
		t.Fatal(err)
	}
	ev.Status = "passed"
	if err := r.EndStep(client, ev); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "rec", "*", "*", "http", "*.json"))
	if err != nil || len(files) == 0 {
		files, _ = filepath.Glob(filepath.Join(root, "rec", "*", "http", "*.json"))
	}
	if len(files) != len(entries) {
		t.Fatalf("%d exchanges were recorded, want %d (warnings %v)", len(files), len(entries), r.Warnings())
	}
	var out []record.Exchange
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var e record.Exchange
		if err := json.Unmarshal(b, &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func TestTheRecordingAndStudioShowTheSameRedactedExchange(t *testing.T) {
	entries := oneCorpus()
	exchanges := recorded(t, entries)
	a := netApp(&fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e1", Latest: len(entries), Entries: entries}})
	secrets := []string{netPlain, netToken, netToken[4:20], netEmail, "jane.doe", "alice", oneJWT, oneJWT[:20], "4111 1111", "dXNlcjpwYXNzd29yZA", "c2lnbmF0dXJl"}
	for i, e := range entries {
		page, err := a.HTTPExchange("e1", e.Seq)
		if err != nil {
			t.Fatal(err)
		}
		rec := exchanges[i]
		where := "exchange " + e.Method + " " + e.URL[:strings.Index(e.URL[8:], "/")+8]

		// Headers: the same names, the same values, whichever path.
		for _, side := range []struct {
			name string
			page []NetHeader
			rec  map[string]string
		}{{"request headers", page.RequestHeaders, rec.RequestHeaders}, {"response headers", page.ResponseHeaders, rec.ResponseHeaders}} {
			if len(side.page) != len(side.rec) {
				t.Errorf("%s %s: the page shows %d, the recording has %d", where, side.name, len(side.page), len(side.rec))
			}
			for _, h := range side.page {
				if got, ok := side.rec[h.Name]; !ok || oneSpelling(got) != oneSpelling(h.Value) {
					t.Errorf("%s %s %s: the page shows %q, the recording has %q", where, side.name, h.Name, h.Value, got)
				}
			}
		}
		// Bodies and the error text.
		if got, want := oneSpelling(rec.RequestBody), page.RequestBody.Text; got != oneSpelling(want) {
			t.Errorf("%s request body:\n recording %q\n page      %q", where, got, want)
		}
		if got, want := oneSpelling(rec.ResponseBody), page.ResponseBody.Text; got != oneSpelling(want) {
			t.Errorf("%s response body:\n recording %q\n page      %q", where, got, want)
		}
		if got, want := oneSpelling(rec.Error), page.Error; got != want {
			t.Errorf("%s error text:\n recording %q\n page      %q", where, got, want)
		}
		// The URL: identical where no value is an ordinary one.
		if got, want := oneSpelling(rec.URL), page.URL; got != want {
			t.Errorf("%s URL:\n recording %q\n page      %q", where, got, want)
		}
		// And nothing identifying is in either, whichever the path.
		raw, _ := json.Marshal([]any{page, rec})
		for _, s := range secrets {
			if strings.Contains(string(raw), s) {
				t.Errorf("%s: %q is in what the paths wrote", where, s)
			}
		}
	}
}

// The one place the paths differ on purpose: the page shows no query value, a recording and a contract keep the ordinary ones, and both
// hide the ones under a secret name.
func TestARecordingKeepsOrdinaryQueryValuesAndStudioShowsNone(t *testing.T) {
	url := "https://api.example.test/v1/items?page=2&sort=name&token=" + netPlain + "&code=" + netPlain
	e := probelink.HTTPEntry{Seq: 1, Method: "get", URL: url, Status: 200, ResponseHeaders: map[string]string{"Location": "https://x.example.test/cb?code=" + netPlain + "&state=ok"}}
	page := redactURL(url)
	if page != "https://api.example.test/v1/items?page="+redactedMark+"&sort="+redactedMark+"&token="+redactedMark+"&code="+redactedMark {
		t.Errorf("page URL %q", page)
	}
	got := recorded(t, []probelink.HTTPEntry{e})[0]
	if got.URL != "https://api.example.test/v1/items?page=2&sort=name&token=<redacted>&code=<redacted>" {
		t.Errorf("recorded URL %q", got.URL)
	}
	if got.ResponseHeaders["Location"] != "https://x.example.test/cb?code=<redacted>&state=ok" {
		t.Errorf("recorded Location %q", got.ResponseHeaders["Location"])
	}
}
