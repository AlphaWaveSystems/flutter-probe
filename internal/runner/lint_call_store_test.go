package runner

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// FP-280: a value taken from a call response with `and store json "path" as name` is a defined variable for lint, like a
// `store ... as name` step. Lint used to warn "<name> is not defined" for it.
func TestLintCallStoreJSONDefinesTheName(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		wantWarn string // substring of a finding; "" = no finding at all
	}{
		{"the stored name is defined", "test \"t\"\n  call POST \"http://x/login\" and store json \"data.token\" as token\n  type \"<token>\" into \"Field\"\n", ""},
		{"with before the store", "test \"t\"\n  call GET \"http://x\" with header \"A: b\" and store json \"id\" as id\n  type \"<id>\" into \"Field\"\n", ""},
		{"two stores on one call", "test \"t\"\n  call GET \"http://x\" and store json \"a\" as one and store json \"b\" as two\n  type \"<one>-<two>\" into \"Field\"\n", ""},
		{"a stored name in a recipe body is defined for the file", "recipe \"login api\"\n  call GET \"http://x\" and store json \"t\" as tok\n\ntest \"t\"\n  login api\n  type \"<tok>\" into \"Field\"\n", ""},
		{"a store in a nested block", "test \"t\"\n  repeat 2 times\n    call GET \"http://x\" and store json \"t\" as nested\n  type \"<nested>\" into \"Field\"\n", ""},
		{"a name that was not stored still warns", "test \"t\"\n  call GET \"http://x\" and store json \"t\" as token\n  type \"<other>\" into \"Field\"\n", "<other> is not defined"},
		{"a call without a store defines nothing", "test \"t\"\n  call GET \"http://x\"\n  type \"<token>\" into \"Field\"\n", "<token> is not defined"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.probe")
			rep, err := LintSource(&config.Config{}, path, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			var msgs []string
			for _, f := range append(append([]LintFinding{}, rep.Program...), rep.References...) {
				msgs = append(msgs, f.Message)
			}
			all := strings.Join(msgs, "\n")
			if tc.wantWarn == "" && all != "" {
				t.Errorf("want no finding, got:\n%s", all)
			}
			if tc.wantWarn != "" && !strings.Contains(all, tc.wantWarn) {
				t.Errorf("want a finding with %q, got:\n%s", tc.wantWarn, all)
			}
		})
	}
}
