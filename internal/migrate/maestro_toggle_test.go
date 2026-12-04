package migrate_test

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

// The toggle TODOs must name the ProbeScript step that sets the state.
func TestConvertYAML_ToggleTODOSuggestsSetStep(t *testing.T) {
	cases := []struct{ yaml, want string }{
		{"- toggleDarkMode\n", "use `set appearance dark|light`"},
		{"- toggleAirplaneMode\n", "use `set airplane mode on|off`"},
	}
	for _, tc := range cases {
		probe, warns, err := migrate.ConvertYAML(tc.yaml)
		if err != nil {
			t.Fatal(err)
		}
		assertContains(t, probe, tc.want)
		assertContains(t, probe, "flips the current state")
		if len(warns) == 0 {
			t.Errorf("%q: want a warning", tc.yaml)
		}
		mustParseProbe(t, probe)
	}
}
