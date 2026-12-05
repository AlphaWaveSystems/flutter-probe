package netredact

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/record"
)

func TestExportBodyReadsABodyByWhatItIsAndWritesJSONCompact(t *testing.T) {
	for _, c := range []struct {
		name, body, ct, want string
		bad                  []string
	}{
		{"json by key", `{"password":"` + netPlain + `","n":1,"user":{"token":"` + netPlain + `"}}`, "application/json", `{"n":1,"password":"<redacted>","user":{"token":"<redacted>"}}`, []string{netPlain}},
		{"json with no type", `[{"api_key":"` + netPlain + `"}]`, "", `[{"api_key":"<redacted>"}]`, []string{netPlain}},
		{"a form", "a=1&password=" + netPlain, "application/x-www-form-urlencoded", "a=1&password=<redacted>", []string{netPlain}},
		{"an assignment in text", "password=" + netPlain, "text/plain", "password=<redacted>", []string{netPlain}},
		{"xml", "<r><password>" + netPlain + "</password></r>", "application/xml", "<r><password><redacted></password></r>", []string{netPlain}},
		{"empty", "", "application/json", "", nil},
	} {
		got := ExportBody(c.body, c.ct)
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		mustNotContain(t, c.name, got, c.bad...)
	}
}

func TestExportBodyDoesNotReadWhatIsNotText(t *testing.T) {
	bin := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00\x01", 50) + netPlain
	if got := ExportBody(bin, "image/png"); strings.Contains(got, netPlain) || !strings.HasPrefix(got, "<binary body") {
		t.Errorf("binary: %q", got)
	}
	if got := ExportBody(bin, ""); strings.Contains(got, netPlain) || !strings.HasPrefix(got, "<binary body") {
		t.Errorf("binary with no type: %q", got)
	}
	if got := ExportBody(strings.Repeat("a", netBodyMax+1), "text/plain"); !strings.HasPrefix(got, "<body of") {
		t.Errorf("large: %.40q", got)
	}
}

func TestExportBodyKeepsWhatIsCutAtTheAgentLimitSafe(t *testing.T) {
	// A 64 KB body with a secret near its end: the bounded read drops the unfinished token at the cut, never half of a credential.
	body := strings.Repeat("a ", netRawBody) + "password=" + netPlain
	got := ExportBody(body, "text/plain")
	mustNotContain(t, "long body", got, netPlain, "password="+netPlain[:6])
	if len(got) > netRawBody*2 {
		t.Errorf("the read was not bounded: %d bytes", len(got))
	}
}

func TestExportHeadersKeepNamesAndNeverReturnNil(t *testing.T) {
	if got := ExportHeaders(nil); got == nil || len(got) != 0 {
		t.Errorf("nil headers: %#v", got)
	}
	in := map[string]string{"Authorization": "Bearer " + netPlain, "X_Api_Key": netPlain, "Accept": "application/json", "Location": "https://h.example.test/?code=" + netPlain + "&page=2", "X-Note": "sid=" + netPlain}
	got := ExportHeaders(in)
	want := map[string]string{"Authorization": "<redacted>", "X_Api_Key": "<redacted>", "Accept": "application/json", "Location": "https://h.example.test/?code=<redacted>&page=2", "X-Note": "<redacted>"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d headers, want %d", len(got), len(want))
	}
	if in["Authorization"] != "Bearer "+netPlain {
		t.Error("the input map was changed")
	}
}

func TestExportURLKeepsOrdinaryValuesAndHidesTheRest(t *testing.T) {
	for in, want := range map[string]string{
		"https://u:" + netPlain + "@h.example.test/a?page=2&token=" + netPlain + "#" + netPlain: "https://h.example.test/a?page=2&token=<redacted>",
		"https://h.example.test/a?q=" + netEmail:                                                "https://h.example.test/a?q=[email]",
		"https://h.example.test/a?flag":                                                         "https://h.example.test/a?<redacted>",
		"https://h.example.test/a?b=" + netToken:                                                "https://h.example.test/a?b=<redacted>",
		"https://h.example.test/p;jsessionid=" + netPlain + "/x":                                "https://h.example.test/p;jsessionid=<redacted>/x",
		"https://h.example.test/a?api_key=" + netPlain + "&api_key=" + netPlain:                 "https://h.example.test/a?api_key=<redacted>&api_key=<redacted>",
		"https://h.example.test/" + netHome + "/x":                                              "https://h.example.test/~/project/x",
	} {
		if got := ExportURL(in); got != want {
			t.Errorf("%q\n got  %q\n want %q", in, got, want)
		}
	}
}

func TestExportTextAndValue(t *testing.T) {
	got := ExportText("GET https://h.example.test/x?token=" + netPlain + " failed for " + netToken + " in " + netHome)
	mustNotContain(t, "error text", got, netPlain, netToken, "alice")
	if v := ExportValue("  keep  this "); v != "  keep  this " {
		t.Errorf("an ordinary value changed: %q", v)
	}
	if v := ExportValue(netEmail); v != netEmail {
		t.Errorf("an email in an asserted value changed: %q", v)
	}
	mustNotContain(t, "asserted value", ExportValue("password="+netPlain+" "+netToken+" "+netJWTHS256), netPlain, netToken, netJWTHS256[:20])
}

func TestTheRecordingFormSpellsTheMarkLikeTheRecorder(t *testing.T) {
	if Placeholder != record.Placeholder {
		t.Fatalf("the recording form's mark is %q, the recorder's is %q", Placeholder, record.Placeholder)
	}
	r := ForRecorder()
	if r.URL == nil || r.Headers == nil || r.Body == nil || r.Text == nil {
		t.Fatalf("the recorder's redactor is not complete: %+v", r)
	}
}

// Every header name that the display form hides, the recording form hides.
func TestExportHidesEveryHeaderTheDisplayFormHides(t *testing.T) {
	for _, name := range []string{"Authorization", "authorization", "Cookie", "Set-Cookie", "X-Api-Key", "X_API_KEY", "x-auth-token", "Proxy-Authorization", "X-CSRF-Token", "Api\u200b-Key", "ＡＰＩ-Key", "user[password]"} {
		page, _ := redactHeaders(map[string]string{name: netPlain})
		if len(page) != 1 || page[0].Value != redactedMark {
			t.Errorf("the display form shows %q for %q", page, name)
			continue
		}
		if got := ExportHeaders(map[string]string{name: netPlain})[name]; got != Placeholder {
			t.Errorf("%q: the recording form has %q", name, got)
		}
	}
}

// TestExportURLKeepsARouteThatLooksLikeAHomeFolder: a REST path such as /users/42/profile is an endpoint. Before FP-243 the home-folder rule
// turned it into "~" and removed the slash, so https://api.example.test/users/42/profile was exported as https://api.example.test~/profile,
// a host that does not exist (found by running the official Pact verifier on an export).
func TestExportURLKeepsARouteThatLooksLikeAHomeFolder(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://api.example.test/users/42/profile", "https://api.example.test/users/42/profile"},
		{"https://api.example.test/users/ann%20b/profile", "https://api.example.test/users/ann%20b/profile"},
		{"http://api.example.test/home/feed", "http://api.example.test/home/feed"},
		{"https://api.example.test/v1/users/42?page=2", "https://api.example.test/v1/users/42?page=2"},
		{"https://api.example.test/root", "https://api.example.test/root"},
		{"https://api.example.test/files?path=/home/someone/x", "https://api.example.test/files?path=~/x"}, // a query value is still scrubbed
		{"https://api.example.test//home/someone/x", "https://api.example.test/~/x"},                       // a pasted filesystem path is still scrubbed
		{"http://home/feed", "http://home/feed"},                                                           // a host named like a folder is a host
		{"https://api.example.test/u/alice@example.org", "https://api.example.test/u/[email]"},
	}
	for _, c := range cases {
		if got := ExportURL(c.in); got != c.want {
			t.Errorf("ExportURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
