package runner

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// FP-260: probe lint reads a named argument as a variable of the recipe it is passed to, and warns when the recipe cannot see it.
func TestLintNamedRecipeArguments(t *testing.T) {
	const recipes = `recipe "sign in" (email)
  type "<email>" into "Email"
  type "${REGION}" into "Region"

recipe "plain"
  tap "Go"

recipe "forwards"
  sign in "x"

`
	tests := []struct {
		name     string
		call     string
		wantWarn string // substring of a finding; "" = no finding at all
	}{
		{"a parameter", `sign in with email="a"`, ""},
		{"an environment value the body reads", `sign in "a" with REGION="eu"`, ""},
		{"a name the recipe never reads", `plain with usr="a"`, `has no parameter usr`},
		{"a typo of a parameter", `sign in with emial="a"`, `has no parameter emial`},
		{"a recipe that calls another one may pass it on", `forwards with anything="a"`, ""},
		{"a placeholder in the value is checked", `sign in with email="<nobody>"`, `<nobody> is not defined`},
		{"a placeholder naming a parameter is defined", `sign in with email="<email>"`, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.probe")
			rep, err := LintSource(&config.Config{}, path, recipes+"test \"t\"\n  "+tc.call+"\n")
			if err != nil {
				t.Fatal(err)
			}
			var msgs []string
			for _, f := range rep.References {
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
