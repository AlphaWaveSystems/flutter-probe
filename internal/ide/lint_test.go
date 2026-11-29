package ide

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// lintCall builds the params of a lint_text call.
func lintCall(t *testing.T, root, path, text string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(map[string]string{"root": root, "path": path, "text": text})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lint runs lint_text on params and returns its findings, failing the test on a refusal.
func lint(t *testing.T, params json.RawMessage) []finding {
	t.Helper()
	res, rpcErr := lintText(params)
	if rpcErr != nil {
		t.Fatalf("lint_text refused: %d %s", rpcErr.Code, rpcErr.Message)
	}
	out := res.(lintResult)
	if out.Findings == nil {
		t.Fatal("findings is nil: a clean text must answer an empty list, not null")
	}
	return out.Findings
}

func TestLintTextOfACleanTextHasNoFindings(t *testing.T) {
	got := lint(t, lintCall(t, t.TempDir(), "", "test \"checkout\"\n  tap \"Buy\"\n"))
	if len(got) != 0 {
		t.Fatalf("findings %+v, want none", got)
	}
}

func TestLintTextReportsAParseErrorOnItsLine(t *testing.T) {
	got := lint(t, lintCall(t, t.TempDir(), "", "test \"a\"\n  tap \"x\"\nbefore all test\n  tap \"y\"\n"))
	if len(got) != 1 || got[0].Line != 3 || got[0].Severity != "error" || !strings.Contains(got[0].Message, "is not a hook") {
		t.Fatalf("findings %+v: want one error on line 3 about the hook", got)
	}
}

func TestLintTextRefusesARootOrAPathOutsideTheWorkspace(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name, root, path string
	}{
		{"a relative root", "relative/dir", ""},
		{"the file system root", string(filepath.Separator), ""},
		{"a path that climbs out", root, "../escape.probe"},
		{"an absolute path outside", root, filepath.Join(filepath.Dir(root), "other", "x.probe")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, rpcErr := lintText(lintCall(t, c.root, c.path, "test \"a\"\n"))
			if rpcErr == nil || rpcErr.Code != codeInvalidParams {
				t.Fatalf("got %+v: want an invalid-params refusal", rpcErr)
			}
		})
	}
}

func TestLintTextRefusesTextOverTheLimit(t *testing.T) {
	_, rpcErr := lintText(lintCall(t, t.TempDir(), "", strings.Repeat("a", maxLintText+1)))
	if rpcErr == nil || rpcErr.Code != codeInvalidParams {
		t.Fatalf("got %+v: want an invalid-params refusal for text over 1 MiB", rpcErr)
	}
}
