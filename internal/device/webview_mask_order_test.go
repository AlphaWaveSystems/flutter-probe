package device

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// shown() replaces a control character with a space after the run's secrets were masked, so a page that writes a registered secret with a control character where
// a space was ("zq\x01secret\x0177" for "zq secret 77") got it rebuilt in the message. The text is masked again after it is cleaned (maskedShown).

const rebuilt = "zq\x01secret\x0177" // becomes the registered secret once shown() has made it printable

func maskRebuilt(s string) string { return strings.ReplaceAll(s, "zq secret 77", "***") }

func openMasked(t *testing.T, p *pageFake, page string) (*WebViewSession, error) {
	t.Helper()
	fa := &fakeAdb{forward: func(args []string) ([]byte, error) { return []byte(strconv.Itoa(p.port) + "\n"), nil }}
	ad := &sessAdb{fakeAdb: fa, table: unixTableFor, pidof: "2783\n"}
	s, err := OpenWebView(context.Background(), WebViewOptions{Runner: ad, Serial: "emulator-5600", AppID: "com.example.app", Page: page, Redact: maskRebuilt})
	if err == nil {
		t.Cleanup(func() { _ = s.Close() })
	}
	return s, err
}

func requireMasked(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil || strings.Contains(err.Error(), "zq secret 77") || strings.Contains(err.Error(), "zq\x01secret") || !strings.Contains(err.Error(), "***") {
		t.Errorf("%s: %v", what, err)
	}
}

// The message of a DevTools error of a lookup. This one passes with or without maskedShown: the CDP client cleans the message (cleanCDPMessage) before the error exists, so
// the control character is already a space when the secret is masked. It pins that, and the second mask at this site is defence in depth.
func TestARegisteredSecretRebuiltByCleaningDoesNotComeBackInACDPError(t *testing.T) {
	p := newPageFake(t)
	p.rawReply = func(id float64) string {
		b, _ := json.Marshal(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "failed near " + rebuilt}})
		return string(b)
	}
	s, err := openMasked(t, p, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Find(context.Background(), Text("x"))
	requireMasked(t, "lookup error", err)
}

// the titles of the pages: in the list a message shows, and the title of the chosen page in the session and in every message that names it
func TestARegisteredSecretRebuiltByCleaningDoesNotComeBackInAPageTitle(t *testing.T) {
	p := newPageFake(t)
	p.list = func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]Target{
			{ID: "1", Type: "page", Title: "Account " + rebuilt, URL: "https://x.example/a", WebSocketDebuggerURL: "ws://127.0.0.1:" + strconv.Itoa(p.port) + "/devtools/page/1"},
			{ID: "2", Type: "page", Title: "Other", URL: "https://x.example/b", WebSocketDebuggerURL: "ws://127.0.0.1:" + strconv.Itoa(p.port) + "/devtools/page/1"},
			{ID: "3", Type: "page", Title: "Second " + rebuilt, URL: "https://x.example/c", WebSocketDebuggerURL: "ws://127.0.0.1:" + strconv.Itoa(p.port) + "/devtools/page/1"},
		})
	}
	// the list of titles in the "several pages" message
	_, err := openMasked(t, p, "")
	requireMasked(t, "the list of titles", err)
	// the title of the page chosen by a name, and the messages that name it
	p.lookup = func(q string) map[string]any { return map[string]any{"count": 0, "visible": false} }
	s, err := openMasked(t, p, "account")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.Title(), "zq secret 77") || !strings.Contains(s.Title(), "***") {
		t.Errorf("the title carries the secret: %q", s.Title())
	}
	requireMasked(t, "a message naming the page", s.Tap(context.Background(), Text("nothing")))
	// the "no match" message with the list of titles, and the name the script gave in it
	_, err = openMasked(t, p, "zzz-no-such-page")
	requireMasked(t, "the no-match list of titles", err)
	_, err = openMasked(t, p, "nope-"+rebuilt)
	requireMasked(t, "the page name in the no-match message", err)
	// a name that matches several pages: the name and the titles in the message
	_, err = openMasked(t, p, rebuilt)
	requireMasked(t, "a name that matches several pages", err)
}

// the selector the script gave, repeated in the messages of a lookup
func TestARegisteredSecretRebuiltByCleaningDoesNotComeBackInASelectorMessage(t *testing.T) {
	p := newPageFake(t)
	p.lookup = func(q string) map[string]any {
		if strings.HasPrefix(q, "[bad") {
			return map[string]any{"invalid": true}
		}
		return map[string]any{"count": 0, "visible": false}
	}
	s, err := openMasked(t, p, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Find(context.Background(), CSS("[bad-"+rebuilt))
	requireMasked(t, "invalid selector", err)
	requireMasked(t, "not found", s.Tap(context.Background(), CSS("#field-"+rebuilt)))
	p.lookup = func(q string) map[string]any { return map[string]any{"count": 1, "visible": false} }
	requireMasked(t, "not visible", s.Tap(context.Background(), CSS("#field-"+rebuilt)))
	p.lookup = func(q string) map[string]any { return visibleAt(1, 1, "") }
	p.typeErr = ""
	p.lookup = func(q string) map[string]any {
		v := visibleAt(1, 1, "")
		v["tag"], v["inputType"], v["readOnly"] = "input", "text", true
		return v
	}
	requireMasked(t, "not editable", s.Type(context.Background(), CSS("#field-"+rebuilt), "text"))
	p.lookup = func(q string) map[string]any {
		v := visibleAt(1, 1, "")
		v["focused"] = false
		return v
	}
	requireMasked(t, "not focusable", s.Type(context.Background(), CSS("#field-"+rebuilt), "text"))
	// a wait that times out
	p.lookup = func(q string) map[string]any { return map[string]any{"count": 0, "visible": false} }
	requireMasked(t, "wait timeout", s.WaitFor(context.Background(), CSS("#field-"+rebuilt), 300*time.Millisecond))
}

// the text of an element, as the page gave it
func TestARegisteredSecretRebuiltByCleaningDoesNotComeBackInTheTextOfAnElement(t *testing.T) {
	p := newPageFake(t)
	p.lookup = func(q string) map[string]any { return visibleAt(1, 1, "balance "+rebuilt) }
	s, err := openMasked(t, p, "")
	if err != nil {
		t.Fatal(err)
	}
	info, err := s.Find(context.Background(), Text("x"))
	if err != nil || strings.Contains(info.Text, "zq secret 77") || !strings.Contains(info.Text, "***") {
		t.Errorf("element text = %q, %v", info.Text, err)
	}
}

// androidEchoesOf is a text and the ways a DevTools error message can quote it that a replacement of the exact text does not find: another case, percent-encoded, decomposed
// (NFD for an NFC text), JSON-encoded twice, with a control character where a space was. A line break needs no entry of its own: the DevTools client turns it into a
// space before the error exists, so a text with a line break is one of the texts below.
func androidEchoesOf(text string) []string {
	twice, _ := json.Marshal(text)
	twice, _ = json.Marshal(string(twice))
	return []string{
		text,
		strings.ToUpper(text),
		strings.ToLower(text),
		url.QueryEscape(text),
		strings.ReplaceAll(text, "\u00e9", "e\u0301"),
		string(twice),
		strings.ReplaceAll(text, " ", "\x01"),
		strings.ReplaceAll(text, "\n", " "), // what the DevTools client makes of a line break
	}
}

const androidInsertFailure = "the WebView page refused to insert the <typed text> (a DevTools error, code -32000); its message is not shown, because it could quote the text"

// A failed insertion carries no word of the page's message: whatever the page says, and in whatever form it quotes the typed text, the step's error is the same fixed
// message. The exact-text replacement this used to be (redactText) missed a text with a line break and every other form.
func TestAnAndroidInsertErrorCarriesNoWordsFromThePage(t *testing.T) {
	for _, text := range []string{"Zq typed \u00e9 secret 9", "zq-literal-typed-9", "123", "ab cd", "ab\x01cd", "zq line one\nzq line two"} {
		for _, echo := range androidEchoesOf(text) {
			p := newPageFake(t)
			p.lookup = func(q string) map[string]any { return visibleAt(1, 1, "") }
			p.typeErr = "cannot insert " + echo + " here\nsecond line " + echo
			s, err := openMasked(t, p, "")
			if err != nil {
				t.Fatal(err)
			}
			err = s.Type(context.Background(), CSS("#f"), text)
			var we *WebViewError
			if !errors.As(err, &we) || we.Kind != "page error" || we.Message != androidInsertFailure {
				t.Errorf("a page quoting %q for the text %q: %v", echo, text, err)
			}
		}
	}
}

// The other failures of an insertion keep their own fixed messages: a lost connection and a malformed reply.
func TestAnAndroidInsertThatLosesTheConnectionSaysSoWithoutAnyText(t *testing.T) {
	p := newPageFake(t)
	p.lookup = func(q string) map[string]any { return visibleAt(1, 1, "") }
	p.dropAt = "Input.insertText"
	s, err := openMasked(t, p, "")
	if err != nil {
		t.Fatal(err)
	}
	err = s.Type(context.Background(), CSS("#f"), "zq-literal-typed-9")
	var we *WebViewError
	if !errors.As(err, &we) || we.Kind != "connection lost" || strings.Contains(err.Error(), "zq-literal-typed-9") {
		t.Errorf("err = %v", err)
	}
}

// KNOWN LIMIT, pinned so that a change is deliberate: the lookup that runs before an insertion repeats the page's message with the run's registered secrets masked, made
// printable and cut. A typed text that is not a registered secret comes back there if the message quotes it. A page can quote a typed text it already shows (for example a
// value the app displays before the test types it), and a replacement of the exact text would be incomplete anyway.
func TestKnownLimitAndroidLookupErrorRepeatsATypedTextThatIsNotASecret(t *testing.T) {
	for _, typed := range []string{"zq-literal-typed-9", "123"} {
		p := newPageFake(t)
		p.rawReply = func(id float64) string {
			b, _ := json.Marshal(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "field shows " + typed}})
			return string(b)
		}
		s, err := openMasked(t, p, "") // the mask of openMasked knows only "zq secret 77"
		if err != nil {
			t.Fatal(err)
		}
		got := s.Type(context.Background(), CSS("#f"), typed)
		if got == nil || !strings.Contains(got.Error(), "field shows "+typed) {
			t.Errorf("the known limit no longer holds for %q (a change must be deliberate): %v", typed, got)
		}
	}
	// and a registered secret is masked there
	p := newPageFake(t)
	p.rawReply = func(id float64) string {
		b, _ := json.Marshal(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "field shows zq secret 77"}})
		return string(b)
	}
	s, err := openMasked(t, p, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Type(context.Background(), CSS("#f"), "zq secret 77"); got == nil || strings.Contains(got.Error(), "zq secret 77") || !strings.Contains(got.Error(), "field shows ***") {
		t.Errorf("a registered secret is not masked in the lookup error: %v", got)
	}
}
