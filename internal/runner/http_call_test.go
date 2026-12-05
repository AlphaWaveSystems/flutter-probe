package runner

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// seen is what the fixture server saw of one request.
type seenRequest struct {
	Method      string
	Path        string
	Header      http.Header
	Host        string
	Body        string
	Parts       map[string]string // multipart: field name -> value
	FileNames   map[string]string // multipart: field name -> filename
	FileTypes   map[string]string // multipart: field name -> part Content-Type
	PartOrder   []string
	ContentType string
}

type callFixture struct {
	srv  *httptest.Server
	mu   sync.Mutex
	last seenRequest
}

func newCallFixture(t *testing.T) *callFixture {
	t.Helper()
	f := &callFixture{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := seenRequest{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Host: r.Host, ContentType: r.Header.Get("Content-Type")}
		if mr, err := r.MultipartReader(); err == nil {
			s.Parts, s.FileNames, s.FileTypes = map[string]string{}, map[string]string{}, map[string]string{}
			for {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				data, _ := io.ReadAll(p)
				s.Parts[p.FormName()] = string(data)
				s.PartOrder = append(s.PartOrder, p.FormName())
				if p.FileName() != "" {
					s.FileNames[p.FormName()] = p.FileName()
					s.FileTypes[p.FormName()] = p.Header.Get("Content-Type")
				}
			}
		} else {
			b, _ := io.ReadAll(r.Body)
			s.Body = string(b)
		}
		f.mu.Lock()
		f.last = s
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/fail":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":  map[string]any{"id": 42, "name": "ada", "tags": []string{"a", "b"}, "ok": true},
				"token": "tok-1",
			})
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *callFixture) seen() seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

func newCallExecutor() *Executor {
	return &Executor{vars: map[string]string{}, timeout: 10 * time.Second}
}

// runCall parses one line of ProbeScript with the real parser and runs it on an executor.
func runCall(t *testing.T, e *Executor, line string) error {
	t.Helper()
	prog, err := parser.ParseFile("test \"x\"\n  " + line + "\n")
	if err != nil {
		t.Fatalf("parse %q: %v", line, err)
	}
	if len(prog.Tests) != 1 || len(prog.Tests[0].Body) != 1 {
		t.Fatalf("parse %q: want one step, got %+v", line, prog.Tests)
	}
	return e.runStep(context.Background(), prog.Tests[0].Body[0])
}

func TestHTTPCallMethodsAndHeaders(t *testing.T) {
	f := newCallFixture(t)
	tests := []struct {
		name       string
		line       string
		wantMethod string
		wantHeader map[string]string
		wantBody   string
		wantCT     string
	}{
		{"patch with body", `call PATCH "` + f.srv.URL + `/u/1" with body "{\"n\":1}"`, "PATCH", nil, `{"n":1}`, "application/json"},
		{"lower case patch", `call patch "` + f.srv.URL + `/u/1"`, "PATCH", nil, "", ""},
		{"head", `call HEAD "` + f.srv.URL + `/u/1"`, "HEAD", nil, "", ""},
		{"options", `call OPTIONS "` + f.srv.URL + `/u/1"`, "OPTIONS", nil, "", ""},
		{"one header", `call GET "` + f.srv.URL + `/h" with header "X-Token: abc"`, "GET", map[string]string{"X-Token": "abc"}, "", ""},
		{"two headers with and", `call GET "` + f.srv.URL + `/h" with header "X-A: 1" and header "X-B: two words"`, "GET", map[string]string{"X-A": "1", "X-B": "two words"}, "", ""},
		{"header value with colon", `call GET "` + f.srv.URL + `/h" with header "Authorization: Bearer a:b"`, "GET", map[string]string{"Authorization": "Bearer a:b"}, "", ""},
		{"header and body", `call POST "` + f.srv.URL + `/h" with header "X-Id: 7" and body "raw"`, "POST", map[string]string{"X-Id": "7"}, "raw", "application/json"},
		{"body then header", `call POST "` + f.srv.URL + `/h" with body "raw" with header "X-Id: 7"`, "POST", map[string]string{"X-Id": "7"}, "raw", "application/json"},
		{"header overrides the json content type", `call POST "` + f.srv.URL + `/h" with header "Content-Type: text/plain" and body "hi"`, "POST", nil, "hi", "text/plain"},
		{"bare quoted body still works", `call POST "` + f.srv.URL + `/h" with "legacy"`, "POST", nil, "legacy", "application/json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newCallExecutor()
			if err := runCall(t, e, tc.line); err != nil {
				t.Fatal(err)
			}
			got := f.seen()
			if got.Method != tc.wantMethod {
				t.Errorf("method = %q, want %q", got.Method, tc.wantMethod)
			}
			for k, v := range tc.wantHeader {
				if got.Header.Get(k) != v {
					t.Errorf("header %s = %q, want %q", k, got.Header.Get(k), v)
				}
			}
			if got.Body != tc.wantBody {
				t.Errorf("body = %q, want %q", got.Body, tc.wantBody)
			}
			if got.ContentType != tc.wantCT {
				t.Errorf("content type = %q, want %q", got.ContentType, tc.wantCT)
			}
		})
	}
}

func TestHTTPCallHostHeaderSetsTheHost(t *testing.T) {
	f := newCallFixture(t)
	e := newCallExecutor()
	if err := runCall(t, e, `call GET "`+f.srv.URL+`/h" with header "Host: api.test"`); err != nil {
		t.Fatal(err)
	}
	if got := f.seen().Host; got != "api.test" {
		t.Errorf("host = %q, want api.test", got)
	}
}

func TestHTTPCallHeaderValuesExpandVariables(t *testing.T) {
	f := newCallFixture(t)
	e := newCallExecutor()
	e.setVar("tok", "s3cret", false)
	if err := runCall(t, e, `call GET "`+f.srv.URL+`/h" with header "Authorization: Bearer <tok>"`); err != nil {
		t.Fatal(err)
	}
	if got := f.seen().Header.Get("Authorization"); got != "Bearer s3cret" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestHTTPCallMultipart(t *testing.T) {
	f := newCallFixture(t)
	dir := t.TempDir()
	png := filepath.Join(dir, "avatar.png")
	bin := filepath.Join(dir, "blob.zzunknown")
	if err := os.WriteFile(png, []byte("\x89PNGfake"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("raw"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newCallExecutor()
	line := `call POST "` + f.srv.URL + `/up" with field "title" "hello world" and field "kind" "a\"b" and file "avatar" "` + png + `" and file "blob" "` + bin + `" and header "X-Up: 1"`
	if err := runCall(t, e, line); err != nil {
		t.Fatal(err)
	}
	got := f.seen()
	if !strings.HasPrefix(got.ContentType, "multipart/form-data; boundary=") {
		t.Fatalf("content type = %q", got.ContentType)
	}
	if got.Header.Get("X-Up") != "1" {
		t.Errorf("header lost: %v", got.Header)
	}
	want := map[string]string{"title": "hello world", "kind": `a"b`, "avatar": "\x89PNGfake", "blob": "raw"}
	for k, v := range want {
		if got.Parts[k] != v {
			t.Errorf("part %s = %q, want %q", k, got.Parts[k], v)
		}
	}
	if got.FileNames["avatar"] != "avatar.png" || got.FileTypes["avatar"] != "image/png" {
		t.Errorf("avatar part: filename %q type %q", got.FileNames["avatar"], got.FileTypes["avatar"])
	}
	if got.FileNames["blob"] != "blob.zzunknown" || got.FileTypes["blob"] != "application/octet-stream" {
		t.Errorf("blob part: filename %q type %q", got.FileNames["blob"], got.FileTypes["blob"])
	}
	if _, isFile := got.FileNames["title"]; isFile {
		t.Error("a text field was sent as a file")
	}
	if strings.Join(got.PartOrder, ",") != "title,kind,avatar,blob" {
		t.Errorf("part order = %v", got.PartOrder)
	}
}

func TestHTTPCallMultipartErrors(t *testing.T) {
	f := newCallFixture(t)
	dir := t.TempDir()
	tests := []struct {
		name string
		line string
		want string
	}{
		{"missing file", `call POST "` + f.srv.URL + `/up" with file "f" "` + filepath.Join(dir, "nope.png") + `"`, "nope.png"},
		{"directory", `call POST "` + f.srv.URL + `/up" with file "f" "` + dir + `"`, "not a regular file"},
		{"content type header with multipart", `call POST "` + f.srv.URL + `/up" with field "a" "b" and header "Content-Type: multipart/form-data"`, "boundary"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f.mu.Lock()
			f.last = seenRequest{}
			f.mu.Unlock()
			err := runCall(t, newCallExecutor(), tc.line)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if f.seen().Method != "" {
				t.Error("a request was sent although the step failed")
			}
		})
	}
}

func TestHTTPCallStoreJSON(t *testing.T) {
	f := newCallFixture(t)
	e := newCallExecutor()
	line := `call POST "` + f.srv.URL + `/x" with body "{}" and store json "data.id" as id and store json "data.tags[1]" as tag and store json "token" as "tok" and store json "data.ok" as ok and store json "data" as obj`
	if err := runCall(t, e, line); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"id": "42", "tag": "b", "tok": "tok-1", "ok": "true", "response.status": "200"} {
		if got := e.vars[name]; got != want {
			t.Errorf("<%s> = %q, want %q", name, got, want)
		}
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(e.vars["obj"]), &obj); err != nil || obj["name"] != "ada" {
		t.Errorf("<obj> = %q (%v)", e.vars["obj"], err)
	}
	if e.tainted["id"] {
		t.Error("a value from the call response must not be tainted")
	}
	// and the stored value is usable in the next call
	if err := runCall(t, e, `call GET "`+f.srv.URL+`/items/<id>" with header "X-Tok: <tok>"`); err != nil {
		t.Fatal(err)
	}
	if got := f.seen(); got.Path != "/items/42" || got.Header.Get("X-Tok") != "tok-1" {
		t.Errorf("second call saw %s %v", got.Path, got.Header)
	}
}

func TestHTTPCallStoreJSONMissingPath(t *testing.T) {
	f := newCallFixture(t)
	e := newCallExecutor()
	err := runCall(t, e, `call GET "`+f.srv.URL+`/x" and store json "data.nope" as v`)
	if err == nil || !strings.Contains(err.Error(), `json "data.nope" not found`) || !strings.Contains(err.Error(), "status 200") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "tok-1") {
		t.Errorf("the error repeats the response body: %v", err)
	}
	// the status and body are still readable for the next step
	if e.vars["response.status"] != "200" {
		t.Errorf("response.status = %q", e.vars["response.status"])
	}
}

func TestHTTPCallErrorStatusDoesNotFailButCanBeRead(t *testing.T) {
	f := newCallFixture(t)
	e := newCallExecutor()
	if err := runCall(t, e, `call GET "`+f.srv.URL+`/fail" and store json "error" as why`); err != nil {
		t.Fatal(err)
	}
	if e.vars["response.status"] != "500" || e.vars["why"] != "boom" {
		t.Errorf("status %q why %q", e.vars["response.status"], e.vars["why"])
	}
}

func TestHTTPCallPlainStepsUnchanged(t *testing.T) {
	f := newCallFixture(t)
	e := newCallExecutor()
	if err := runCall(t, e, `call GET "`+f.srv.URL+`/health"`); err != nil {
		t.Fatal(err)
	}
	got := f.seen()
	if got.Method != "GET" || got.Body != "" || got.ContentType != "" {
		t.Errorf("a plain GET changed: %+v", got)
	}
	if !strings.Contains(e.vars["response.body"], `"token":"tok-1"`) {
		t.Errorf("response.body = %q", e.vars["response.body"])
	}
}
