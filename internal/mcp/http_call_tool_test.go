package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// write_test validates ProbeScript with the real parser before it writes, so an agent that writes an HTTP call with headers, a multipart body or a
// JSON store learns at once whether the call can be read (FP-261).
func TestWriteTestAcceptsHTTPCallParts(t *testing.T) {
	tests := []struct {
		name    string
		step    string
		wantErr string
	}{
		{"patch with header and body", `call PATCH "https://api.example.com/u/1" with header "Authorization: Bearer <t>" and body "{}"`, ""},
		{"head", `call HEAD "https://api.example.com/u/1"`, ""},
		{"multipart", `call POST "https://api.example.com/up" with field "caption" "me" and file "avatar" "fixtures/me.png"`, ""},
		{"store json", `call POST "https://api.example.com/login" with body "{}" and store json "data.token" as token`, ""},
		{"header without a colon", `call GET "https://api.example.com/u" with header "Accept"`, "Name: value"},
		{"unknown part", `call GET "https://api.example.com/u" with cookie "a=b"`, "header, field, file or store json"},
		{"body and form", `call POST "https://api.example.com/u" with body "x" and field "a" "b"`, "not both"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "calls.probe")
			text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": "test \"calls\"\n  " + tc.step + "\n"})
			_, statErr := os.Stat(path)
			if tc.wantErr == "" {
				if isErr || statErr != nil {
					t.Fatalf("want the write to succeed, got error=%v %q (stat %v)", isErr, text, statErr)
				}
				return
			}
			if !isErr || !strings.Contains(text, tc.wantErr) {
				t.Fatalf("want an error containing %q, got error=%v %q", tc.wantErr, isErr, text)
			}
			if statErr == nil {
				t.Error("a refused write created the file")
			}
		})
	}
}

// The cheat sheet an agent reads before it writes a test shows the new call forms.
func TestCheatSheetShowsHTTPCallParts(t *testing.T) {
	for _, want := range []string{`with header "`, `and store json "`, `field "caption" "me"`, `file "avatar"`, `call PATCH`} {
		if !strings.Contains(cheatSheetMD, want) {
			t.Errorf("cheat sheet lacks %q", want)
		}
	}
}
