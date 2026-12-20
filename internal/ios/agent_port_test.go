package ios

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writePort puts a port file next to the token of one container of simulatorWith's simulator.
func writePort(t *testing.T, udid, container, text string) {
	t.Helper()
	p := filepath.Join(os.Getenv("HOME"), "Library", "Developer", "CoreSimulator", "Devices", udid, "data", "Containers", "Data", "Application", container, "tmp", "probe", "port")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// FP-281: the port the simulator's agent wrote is the port to dial; no file (an older agent) or a file that is no port gives 0, so the caller keeps the configured port.
func TestReadAgentPort(t *testing.T) {
	tests := []struct {
		name string
		file *string // nil: no port file
		want int
	}{
		{"a port above the default", ptr("48687\n"), 48687},
		{"no trailing newline", ptr("48690"), 48690},
		{"no file, an older agent", nil, 0},
		{"an empty file", ptr(""), 0},
		{"text", ptr("abc"), 0},
		{"a port with text after it", ptr("48687 extra"), 0},
		{"zero", ptr("0"), 0},
		{"negative", ptr("-1"), 0},
		{"too large", ptr("65536"), 0},
		{"a leading zero is not a plain number", ptr("048687"), 0},
		{"a huge file", ptr(strings.Repeat("1", 4096)), 0},
		{"the highest port", ptr("65535"), 65535},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			udid := simulatorWith(t, map[string]string{"container-1": tokenA})
			if tc.file != nil {
				writePort(t, udid, "container-1", *tc.file)
			}
			if got := New().ReadAgentPort(context.Background(), udid); got != tc.want {
				t.Errorf("ReadAgentPort = %d, want %d", got, tc.want)
			}
		})
	}
}

func ptr(s string) *string { return &s }

// The port is the one beside the token of the app asked for, not another app's on the same simulator.
func TestReadAgentPortIsThatOfTheAppAsked(t *testing.T) {
	udid := simulatorWith(t, map[string]string{"container-1": tokenA, "container-2": tokenB})
	writePort(t, udid, "container-1", "48686")
	writePort(t, udid, "container-2", "48688")
	s := New()
	root := filepath.Join(os.Getenv("HOME"), "Library", "Developer", "CoreSimulator", "Devices", udid, "data", "Containers", "Data", "Application")
	s.containerOf = func(_ context.Context, _, bundle string) string {
		switch bundle {
		case "app.one":
			return filepath.Join(root, "container-1")
		case "app.two":
			return filepath.Join(root, "container-2")
		}
		return ""
	}
	if got := s.ReadAgentPort(context.Background(), udid, "app.one"); got != 48686 {
		t.Errorf("app one: %d", got)
	}
	if got := s.ReadAgentPort(context.Background(), udid, "app.two"); got != 48688 {
		t.Errorf("app two: %d", got)
	}
}

// A port file with no token beside it is a leftover and says nothing; a container with a token but no port file says nothing either, even when another
// container has a port file (it is not that app's).
func TestReadAgentPortNeedsTheTokenBesideIt(t *testing.T) {
	udid := simulatorWith(t, map[string]string{"container-1": "", "container-2": tokenB})
	writePort(t, udid, "container-1", "48699") // leftover: no token in this container
	if got := New().ReadAgentPort(context.Background(), udid); got != 0 {
		t.Errorf("a port without a token beside it was used: %d", got)
	}
}

// Anything that is not a simulator id has no port file: nothing relative to the working directory is read.
func TestReadAgentPortForAnIDThatIsNotASimulator(t *testing.T) {
	for _, id := range []string{"", "../../etc", "emulator-5554", "00008110-001A2B3C4D5E801E"} {
		if got := New().ReadAgentPort(context.Background(), id); got != 0 {
			t.Errorf("%q: %d", id, got)
		}
	}
}

// A port file that does not match its token file is not followed: an older agent rewrites the token and leaves the port file of an earlier launch (older by more than
// the freshness window), and a port file newer than its token is not from the launch that wrote it.
func TestAgentPortThatDoesNotMatchItsTokenFileIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	port := filepath.Join(dir, "port")
	if err := os.WriteFile(token, []byte(strings.Repeat("a", 32)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(port, []byte("48687"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	set := func(portAge, tokenAge time.Duration) {
		t.Helper()
		if err := os.Chtimes(port, now.Add(-portAge), now.Add(-portAge)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(token, now.Add(-tokenAge), now.Add(-tokenAge)); err != nil {
			t.Fatal(err)
		}
	}
	set(100*time.Millisecond, 0) // the agent writes the port, then the token
	if got := freshAgentPort(token); got != 48687 {
		t.Errorf("same launch: %d", got)
	}
	set(time.Hour, 0) // a token written an hour after the port
	if got := freshAgentPort(token); got != 0 {
		t.Errorf("a port an hour older than the token was followed: %d", got)
	}
	set(0, time.Hour) // a port written an hour after the token cannot be of its launch either
	if got := freshAgentPort(token); got != 0 {
		t.Errorf("a port newer than the token was followed: %d", got)
	}
	if got := freshAgentPort(filepath.Join(dir, "missing", "token")); got != 0 {
		t.Errorf("no files: %d", got)
	}
}
