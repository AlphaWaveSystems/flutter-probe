package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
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

// The decision whether the port was "set" comes from the value, not from the flag having been written: 0 is not a port. The MCP port argument reaches the CLI as
// "--agent-port N" in the flags of the probe test it runs (mergePortArg in internal/mcp; a 0 or invalid port argument is refused there before anything runs).
// runTests calls agentPortFromFlags (internal/cli/test.go, where it reads the flags and agent.port); no test drives that call site, which needs a device. This test
// covers the function itself.
func TestAgentPortFromFlags(t *testing.T) {
	cases := []struct {
		name      string
		flags     []string
		configSet bool
		want      bool
	}{
		{"nothing", nil, false, false},
		{"--agent-port 0 is not set", []string{"--agent-port", "0"}, false, false},
		{"--port 0 is not set", []string{"--port", "0"}, false, false},
		{"--agent-port 48731", []string{"--agent-port", "48731"}, false, true},
		{"--port 48686 is set whatever the value", []string{"--port", "48686"}, false, true},
		{"the MCP form, --agent-port=N", []string{"--agent-port=48731"}, false, true},
		{"probe.yaml agent.port", nil, true, true},
		{"--agent-port 0 does not hide probe.yaml agent.port", []string{"--agent-port", "0"}, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "test"}
			cmd.Flags().Int("port", 0, "")
			cmd.Flags().Int("agent-port", 0, "")
			if err := cmd.ParseFlags(tc.flags); err != nil {
				t.Fatal(err)
			}
			if _, got := agentPortFromFlags(cmd, tc.configSet); got != tc.want {
				t.Errorf("explicit = %v, want %v", got, tc.want)
			}
		})
	}
}
