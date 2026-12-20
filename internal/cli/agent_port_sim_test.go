package cli

import (
	"strings"
	"testing"
)

func TestSimulatorPortDecision(t *testing.T) {
	cases := []struct {
		name       string
		configured int
		explicit   bool
		written    int
		wantPort   int
		wantNote   string // substring of the status line, "" for none
		wantErr    []string
	}{
		{"default port, the app took the next one: follow it", 48686, false, 48687, 48687, "48687, not 48686", nil},
		{"default port, the app is on it", 48686, false, 48686, 48686, "", nil},
		{"set port, the app is on it", 48731, true, 48731, 48731, "", nil},
		{"set port, the app listens elsewhere: an error with both ports and the rebuild line", 48731, true, 48686, 0, "", []string{"48731", "48686", "--dart-define=PROBE_PORT=48731", "Rebuild"}},
		{"explicit 48686, the app moved to 48687: also an error", 48686, true, 48687, 0, "", []string{"48686", "48687", "PROBE_PORT=48686"}},
		{"set port, the app wrote nothing: dial the set port", 48731, true, 0, 48731, "", nil},
		{"default port, the app wrote nothing: dial the default", 48686, false, 0, 48686, "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port, note, err := simulatorPort(tc.configured, tc.explicit, tc.written)
			if len(tc.wantErr) > 0 {
				if err == nil {
					t.Fatalf("no error, port %d", port)
				}
				for _, w := range tc.wantErr {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("error %q does not contain %q", err, w)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if port != tc.wantPort {
				t.Errorf("port = %d, want %d", port, tc.wantPort)
			}
			if (tc.wantNote == "") != (note == "") || !strings.Contains(note, tc.wantNote) {
				t.Errorf("note = %q, want it to contain %q", note, tc.wantNote)
			}
			if strings.Contains(note, "another simulator or session") {
				t.Errorf("the note blames another session: %q", note)
			}
		})
	}
}

// The hint belongs to an iOS simulator's app only: a physical iPhone and a port nobody set get none.
func TestSimulatorDialHint(t *testing.T) {
	if h := simulatorDialHint(false, true, 48731); !strings.Contains(h, "PROBE_PORT") || !strings.Contains(h, "48731") {
		t.Errorf("simulator, set port: %q", h)
	}
	if h := simulatorDialHint(false, false, 48686); h != "" {
		t.Errorf("simulator, default port: %q", h)
	}
	if h := simulatorDialHint(true, true, 48731); h != "" {
		t.Errorf("physical iPhone: %q", h)
	}
}

// Android keeps its rule: what makes a port "default" there is its value alone, whether or not it was written down (FP-281), so the simulator rule does not reach it.
func TestAndroidPortRuleIsUnchanged(t *testing.T) {
	if !agentPortIsDefault(48686) || agentPortIsDefault(48731) {
		t.Fatal("agentPortIsDefault changed")
	}
}
