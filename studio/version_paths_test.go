package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The warning about an agent of another version reaches the window on every way of connecting, through the one event the window listens to
// (connection:changed, with the status): a typed token, a saved token and a paired one all end in ConnectWiFi, which emits it once. It is not
// emitted again by a status poll, and a disconnect carries none.

// withStudioVersion makes Studio a release for a test.
func withStudioVersion(t *testing.T, v string) {
	t.Helper()
	old := Version
	Version = v
	t.Cleanup(func() { Version = old })
}

// connected waits for the connection:changed event of a connection that was made and returns its status.
func (b *bindApp) connectedStatus(t *testing.T) ConnectionStatus {
	t.Helper()
	for {
		st, ok := b.next(t, "connection:changed")[0].(ConnectionStatus)
		if !ok {
			t.Fatal("the event does not carry a ConnectionStatus")
		}
		if st.Connected {
			return st
		}
	}
}

// noMoreConnectionEvents fails when another connection:changed arrives (the fake agent's frame stream errors are other events and not the point).
func (b *bindApp) noMoreConnectionEvents(t *testing.T) {
	t.Helper()
	deadline := time.After(300 * time.Millisecond)
	for {
		select {
		case ev := <-b.events:
			if ev.Name == "connection:changed" {
				t.Errorf("another connection:changed: %+v", ev.Data)
			}
		case <-deadline:
			return
		}
	}
}

func olderAgent(t *testing.T) *fakeAgent {
	t.Helper()
	agent := newFakeAgent(t)
	agent.pingExtra = map[string]any{"agent_version": "0.26.1"}
	return agent
}

func wantWarning(t *testing.T, st ConnectionStatus) {
	t.Helper()
	if !strings.Contains(st.VersionWarning, "Studio v0.34.0 and the app's agent v0.26.1") {
		t.Errorf("the status has no version warning: %+v", st)
	}
}

func TestTheVersionWarningReachesTheWindowOnAWiFiConnectWithATypedToken(t *testing.T) {
	withStudioVersion(t, "0.34.0")
	b := newBindApp(t, true)
	agent := olderAgent(t)
	st, err := b.a.ConnectWiFi("127.0.0.1", agent.port, goodToken)
	if err != nil {
		t.Fatal(err)
	}
	wantWarning(t, st)                   // the call's own answer (the manual form uses it)
	wantWarning(t, b.connectedStatus(t)) // and the event (the discovered-device form ignores the answer)
	// a status poll and the run's own traffic do not say it again
	for i := 0; i < 5; i++ {
		_ = b.a.Status()
	}
	b.noMoreConnectionEvents(t)
	// a disconnect carries no warning
	b.a.Disconnect()
	if st := b.next(t, "connection:changed")[0].(ConnectionStatus); st.Connected || st.VersionWarning != "" {
		t.Errorf("a disconnect: %+v", st)
	}
}

func TestTheVersionWarningReachesTheWindowOnAWiFiConnectWithASavedToken(t *testing.T) {
	withStudioVersion(t, "0.34.0")
	b := newBindApp(t, true)
	agent := olderAgent(t)
	b.savedAt(t, agent, "Desk phone")
	for { // the first connection and its disconnect
		if ev := b.next(t, "connection:changed"); !ev[0].(ConnectionStatus).Connected {
			break
		}
	}
	if err := result(t, b.connectSaved("127.0.0.1", agent.port, "Desk phone")); err != nil {
		t.Fatal(err)
	}
	wantWarning(t, b.connectedStatus(t))
	b.noMoreConnectionEvents(t)
}

func TestTheVersionWarningReachesTheWindowOnAPairedConnect(t *testing.T) {
	withStudioVersion(t, "0.34.0")
	b := newBindApp(t, true)
	agent := olderAgent(t)
	// One address that serves the pairing request and the agent, as a phone does.
	mux := http.NewServeMux()
	mux.HandleFunc("/probe/pair", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":` + strconv.Quote(goodToken) + `}`))
	})
	mux.Handle("/", agent.srv.Handler)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	host, portText, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(portText)
	b.a.lookupHost = stubResolver(nil)
	if _, err := b.a.PairWiFi(host, port, "12345678", "Desk phone"); err != nil {
		t.Fatal(err)
	}
	wantWarning(t, b.connectedStatus(t))
}

func TestNoVersionWarningForAMatchingAgentOrADevBuild(t *testing.T) {
	for name, c := range map[string]struct{ studio, agent string }{
		"the same version": {"0.34.0", "0.34.0"},
		"a dev build":      {"dev", "0.26.1"},
		"no agent version": {"0.34.0", ""},
	} {
		withStudioVersion(t, c.studio)
		b := newBindApp(t, true)
		agent := newFakeAgent(t)
		if c.agent != "" {
			agent.pingExtra = map[string]any{"agent_version": c.agent}
		}
		if _, err := b.a.ConnectWiFi("127.0.0.1", agent.port, goodToken); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if st := b.connectedStatus(t); st.VersionWarning != "" {
			t.Errorf("%s: a warning: %q", name, st.VersionWarning)
		}
		_ = context.Background()
	}
}
