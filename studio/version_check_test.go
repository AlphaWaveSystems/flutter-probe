package main

import (
	"context"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// versionClient answers the handshake with a fixed agent version and records the client version it was sent.
type versionClient struct {
	probelink.ProbeClient
	agent string
	got   string
	asked int
}

func (c *versionClient) Handshake(_ context.Context, clientVersion string) (*probelink.HandshakeResult, error) {
	c.asked++
	c.got = clientVersion
	return &probelink.HandshakeResult{AgentVersion: c.agent}, nil
}

func TestHandshakeSendsStudiosVersionAndWarnsForADifferentAgent(t *testing.T) {
	for _, c := range []struct {
		name, studio, agent, sent string
		warns, fails              bool
	}{
		{"older agent", "0.34.0", "0.26.1", "0.34.0", true, false},
		{"v prefix", "v0.34.0", "0.26.1", "0.34.0", true, false},
		{"newer agent", "0.34.0", "0.35.0", "0.34.0", true, false},
		{"same version", "0.34.0", "0.34.0", "0.34.0", false, false},
		{"same release, pre-release Studio", "0.34.0-rc1", "0.34.0", "0.34.0-rc1", false, false},
		{"dev build", "dev", "0.26.1", "", false, false},
		{"built without a version", "", "0.26.1", "", false, false},
		{"agent reports no version", "0.34.0", "", "0.34.0", false, false},
		{"another major version", "1.0.0", "0.34.0", "1.0.0", false, true},
	} {
		cl := &versionClient{agent: c.agent}
		_, warning, err := handshake(context.Background(), cl, c.studio)
		if cl.asked != 1 || cl.got != c.sent {
			t.Errorf("%s: sent %q (asked %d), want %q", c.name, cl.got, cl.asked, c.sent)
		}
		if (err != nil) != c.fails {
			t.Errorf("%s: error %v, want error %v", c.name, err, c.fails)
		}
		if (warning != "") != c.warns {
			t.Errorf("%s: warning %q, want one: %v", c.name, warning, c.warns)
		}
		if c.warns && (!strings.Contains(warning, "Studio v"+strings.TrimPrefix(c.studio, "v")) || !strings.Contains(warning, "agent v"+c.agent)) {
			t.Errorf("%s: the warning does not name both versions: %q", c.name, warning)
		}
	}
}

// The warning is not the CLI's text (it says "CLI"): Studio has no CLI version, so it names itself.
func TestHandshakeWarningNeverSaysCLI(t *testing.T) {
	_, warning, _ := handshake(context.Background(), &versionClient{agent: "0.1.0"}, "0.34.0")
	if warning == "" || strings.Contains(warning, "CLI") {
		t.Fatalf("%q", warning)
	}
}

func TestStatusCarriesTheVersionWarning(t *testing.T) {
	a := &App{}
	a.conn = &connection{client: &versionClient{}, versionWarning: "w"}
	if got := a.Status().VersionWarning; got != "w" {
		t.Fatalf("status warning %q", got)
	}
}

func TestAboutShowsTheVersion(t *testing.T) {
	for in, want := range map[string]string{"0.34.0": "Version 0.34.0\n", "v0.34.0": "Version 0.34.0\n", "dev": "Version dev\n", "": "Version dev\n"} {
		if got := aboutMessage(in); !strings.HasPrefix(got, want) || !strings.Contains(got, "Alpha Wave Systems") {
			t.Errorf("aboutMessage(%q) = %q", in, got)
		}
	}
	old := Version
	defer func() { Version = old }()
	Version = "v0.34.0"
	if got := (&App{}).StudioVersion(); got != "0.34.0" {
		t.Errorf("StudioVersion = %q", got)
	}
}

func (c *versionClient) Connected() bool { return true }
