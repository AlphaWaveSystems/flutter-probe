package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-318: Studio's recorder does not write the person's pauses as sleeps. By default a pause writes nothing, or the wait for the element of the next
// tap; with defaults.record_keep_pauses in the workspace's probe.yaml it writes `wait N seconds`.

// recordingAppIn is an App connected to a fake agent, with a workspace that has the given probe.yaml; the test starts the recording itself.
func recordingAppIn(t *testing.T, yaml string) (*App, *probelink.Client) {
	t.Helper()
	dir := t.TempDir()
	if yaml != "" {
		if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	agent := newFakeAgent(t)
	c := agent.dial(t)
	a := &App{ctx: context.Background(), hub: newEventHub()}
	a.conn = &connection{client: c}
	a.workspace = dir
	return a, c
}

// recordWithPause records a tap, then (after a pause of the given length) the next event, and returns the lines.
func recordWithPause(t *testing.T, a *App, c *probelink.Client, pause time.Duration, next string) []string {
	t.Helper()
	c.NotifyHandler()(probelink.NotifyRecordedEvent, json.RawMessage(`{"action":"tap","text":"Login"}`))
	a.recMu.Lock()
	a.recLastAt = time.Now().Add(-pause)
	a.recMu.Unlock()
	c.NotifyHandler()(probelink.NotifyRecordedEvent, json.RawMessage(next))
	a.recMu.Lock()
	defer a.recMu.Unlock()
	return append([]string(nil), a.recLines...)
}

func TestARecordingWritesNoSleepForAPauseByDefault(t *testing.T) {
	a, c := recordingAppIn(t, "")
	if err := a.StartRecording(); err != nil {
		t.Fatal(err)
	}
	lines := recordWithPause(t, a, c, 7*time.Second, `{"action":"swipe","direction":"up"}`)
	if got, want := strings.Join(lines, "|"), `  tap "Login"|  swipe up`; got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

func TestARecordingWaitsForTheElementOfATapAfterAPause(t *testing.T) {
	a, c := recordingAppIn(t, "")
	if err := a.StartRecording(); err != nil {
		t.Fatal(err)
	}
	lines := recordWithPause(t, a, c, 7*time.Second, `{"action":"tap","text":"Sign In"}`)
	if got, want := strings.Join(lines, "|"), `  tap "Login"|  wait until "Sign In" appears|  tap "Sign In"`; got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

func TestARecordingKeepsThePausesWhenTheWorkspaceAsksFor(t *testing.T) {
	a, c := recordingAppIn(t, "defaults:\n  record_keep_pauses: true\n")
	if err := a.StartRecording(); err != nil {
		t.Fatal(err)
	}
	lines := recordWithPause(t, a, c, 7*time.Second, `{"action":"swipe","direction":"up"}`)
	if got, want := strings.Join(lines, "|"), `  tap "Login"|  wait 7 seconds|  swipe up`; got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// A probe.yaml that cannot be read leaves the setting off, and the recording still works.
func TestARecordingWithAnUnreadableProbeYAMLStillRecordsWithoutSleeps(t *testing.T) {
	a, c := recordingAppIn(t, "defaults: [unclosed\n")
	if err := a.StartRecording(); err != nil {
		t.Fatal(err)
	}
	lines := recordWithPause(t, a, c, 7*time.Second, `{"action":"swipe","direction":"up"}`)
	if got, want := strings.Join(lines, "|"), `  tap "Login"|  swipe up`; got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// A short gap writes nothing in either mode.
func TestAShortGapWritesNothingEvenWhenPausesAreKept(t *testing.T) {
	a, c := recordingAppIn(t, "defaults:\n  record_keep_pauses: true\n")
	if err := a.StartRecording(); err != nil {
		t.Fatal(err)
	}
	lines := recordWithPause(t, a, c, time.Second, `{"action":"swipe","direction":"up"}`)
	if got, want := strings.Join(lines, "|"), `  tap "Login"|  swipe up`; got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}
