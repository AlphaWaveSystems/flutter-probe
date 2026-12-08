package main

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// The recording ends by itself when the app's connection is lost (the app was killed or crashed, the device was unplugged): what was recorded so far
// is kept, the window is told once with the reason "connection", a second Stop is harmless, and a reconnect does not resume the recording. These tests
// use real WebSocket clients against a fake agent whose connection they drop (fakeAgent.drop), so the signal is the client's own, the one the product uses.

func recordedTap(c *probelink.Client, text string) {
	c.OnNotify(probelink.NotifyRecordedEvent, json.RawMessage(`{"action":"tap","text":"`+text+`"}`))
}

// endedEvents counts the recorder:ended events seen on ch, with the reason of each, until quiet for [wait].
func endedEvents(ch chan hubEvent, first time.Duration, wait time.Duration) []any {
	var reasons []any
	timeout := time.After(first)
	for {
		select {
		case e := <-ch:
			if e.Name == recorderEnded && len(e.Data) == 1 {
				reasons = append(reasons, e.Data[0])
				timeout = time.After(wait) // keep listening a little: a second event would be a duplicate
			}
		case <-timeout:
			return reasons
		}
	}
}

func TestTheEventNamesAreTheOnesTheWindowListensFor(t *testing.T) {
	// studio/frontend/src/pane-note.ts: RECORDER_ENDED_EVENT and recordingEndedNote read these strings.
	if recorderEnded != "recorder:ended" || recordEndedHTTP != "http" || recordEndedConnection != "connection" {
		t.Errorf("event %q, reasons %q and %q: the window listens for recorder:ended with http or connection", recorderEnded, recordEndedHTTP, recordEndedConnection)
	}
}

func TestARecordingEndsWhenTheAppsConnectionIsLost(t *testing.T) {
	a, c1, _, agent1, _ := newRecordingApp(t)
	events, unsub := a.hub.subscribe()
	defer unsub()
	recordedTap(c1, "Login")
	recordedTap(c1, "Save")

	agent1.drop()

	reasons := endedEvents(events, 5*time.Second, 400*time.Millisecond)
	if len(reasons) != 1 || reasons[0] != recordEndedConnection {
		t.Fatalf("recorder:ended events %v, want exactly one with the reason %q", reasons, recordEndedConnection)
	}
	a.recMu.Lock()
	active, handler, client, stop := a.recActive, a.recHandler, a.recClient, a.recStop
	a.recMu.Unlock()
	if active || handler != nil || client != nil || stop != nil {
		t.Errorf("the recorder is still set up after the connection was lost: active %v, handler %v, client %v, stop %v", active, handler != nil, client != nil, stop != nil)
	}
	if c1.OnNotify != nil {
		t.Error("the recorder's handler is still on the lost client")
	}

	// what was recorded so far is kept, and handed over once; a second Stop is harmless and quick (the client is dead: nothing is sent to it)
	started := time.Now()
	script, err := a.StopRecording()
	if err != nil || !strings.Contains(script, `tap "Login"`) || !strings.Contains(script, `tap "Save"`) {
		t.Errorf("the steps recorded before the loss were not kept: %q, %v", script, err)
	}
	again, err := a.StopRecording()
	if err != nil || strings.TrimSpace(again) != "" {
		t.Errorf("a second Stop returned %q, %v: the steps are handed over once", again, err)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("Stop on a lost connection took %v", took)
	}
	if got := endedEvents(events, 100*time.Millisecond, 100*time.Millisecond); len(got) != 0 {
		t.Errorf("a Stop after the end sent another recorder:ended: %v", got)
	}
}

// The window ends by itself and by the person at once: whatever order they come in, the event is sent once and nothing panics (run with -race).
func TestALostConnectionAndAStopTogetherEndTheRecordingOnce(t *testing.T) {
	for i := range 20 {
		a, c1, _, agent1, _ := newRecordingApp(t)
		events, unsub := a.hub.subscribe()
		recordedTap(c1, "Go")
		var wg sync.WaitGroup
		wg.Add(3)
		go func() { defer wg.Done(); agent1.drop() }()
		go func() { defer wg.Done(); _, _ = a.StopRecording() }()
		go func() { defer wg.Done(); a.endRecording(recordEndedConnection, c1) }()
		wg.Wait()
		reasons := endedEvents(events, 200*time.Millisecond, 100*time.Millisecond)
		unsub()
		if len(reasons) > 1 {
			t.Fatalf("round %d: %d recorder:ended events, want at most one: %v", i, len(reasons), reasons)
		}
		a.recMu.Lock()
		active := a.recActive
		a.recMu.Unlock()
		if active {
			t.Fatalf("round %d: the recording is still active", i)
		}
	}
}

// A reconnect does not resume the recording by itself: the new agent is not asked to record and the new client has no handler.
func TestAReconnectAfterTheLossDoesNotResumeTheRecording(t *testing.T) {
	a, c1, c2, agent1, agent2 := newRecordingApp(t)
	events, unsub := a.hub.subscribe()
	defer unsub()
	conn := a.conn
	recordedTap(c1, "Login")
	agent1.drop()
	if reasons := endedEvents(events, 5*time.Second, 200*time.Millisecond); len(reasons) != 1 {
		t.Fatalf("recorder:ended events %v, want one", reasons)
	}

	a.adoptClient(conn, c2) // the run's reconnect after the restart

	if agent2.asked(probelink.MethodStartRecording) != 0 {
		t.Error("the new agent was asked to record: the recording resumed by itself")
	}
	if c2.OnNotify != nil {
		t.Error("the new client has the recorder's handler")
	}
	a.recMu.Lock()
	active := a.recActive
	a.recMu.Unlock()
	if active {
		t.Error("the recording is active again after the reconnect")
	}
	if got := endedEvents(events, 100*time.Millisecond, 100*time.Millisecond); len(got) != 0 {
		t.Errorf("the reconnect sent recorder:ended again: %v", got)
	}
	if script, _ := a.StopRecording(); !strings.Contains(script, `tap "Login"`) {
		t.Errorf("the steps recorded before the loss are gone after the reconnect: %q", script)
	}
}

// A recording that has moved to the new client (a reconnect while the old connection was still up) is not ended by the old client's end, and is by the new one's.
func TestARecordingThatMovedIsEndedByTheConnectionItIsOn(t *testing.T) {
	a, c1, c2, agent1, agent2 := newRecordingApp(t)
	events, unsub := a.hub.subscribe()
	defer unsub()
	a.recMu.Lock()
	oldStop := a.recStop
	a.recMu.Unlock()
	a.carryRecording(c1, c2)
	select {
	case <-oldStop:
	default:
		t.Error("the watch of the old client was not ended when the recording moved to the new one")
	}
	// the loss of the old connection, reported after the recording moved (the two can fall together), is not the recording's end
	a.endRecording(recordEndedConnection, c1)
	a.recMu.Lock()
	stillOn := a.recActive && a.recClient == c2
	a.recMu.Unlock()
	if !stillOn {
		t.Fatal("the old client's loss ended a recording that is on the new client")
	}
	_ = c1.Close() // what adoptClient does with the old client

	if got := endedEvents(events, 300*time.Millisecond, 100*time.Millisecond); len(got) != 0 {
		t.Fatalf("the old client's end ended a recording that is on the new one: %v", got)
	}
	a.recMu.Lock()
	on := a.recActive && a.recClient == c2
	a.recMu.Unlock()
	if !on {
		t.Fatal("the recording is not on the new client any more")
	}
	_ = agent1

	agent2.drop()
	reasons := endedEvents(events, 5*time.Second, 300*time.Millisecond)
	if len(reasons) != 1 || reasons[0] != recordEndedConnection {
		t.Fatalf("the new connection's loss: events %v, want one %q", reasons, recordEndedConnection)
	}
}

func TestAStopBeforeTheLossMeansTheLossEndsNothing(t *testing.T) {
	a, c1, _, agent1, _ := newRecordingApp(t)
	events, unsub := a.hub.subscribe()
	defer unsub()
	recordedTap(c1, "Go")
	if _, err := a.StopRecording(); err != nil {
		t.Fatal(err)
	}
	a.recMu.Lock()
	stop := a.recStop
	a.recMu.Unlock()
	if stop != nil {
		t.Error("the watch of a stopped recording is still waiting")
	}
	agent1.drop()
	if got := endedEvents(events, 500*time.Millisecond, 100*time.Millisecond); len(got) != 0 {
		t.Errorf("the loss of a connection with no recording sent recorder:ended: %v", got)
	}
}

func TestARecordingThatCannotStartDoesNotWatchOrAnnounceAnything(t *testing.T) {
	agent := newFakeAgent(t)
	c := agent.dial(t)
	a := &App{ctx: context.Background(), hub: newEventHub()}
	a.conn = &connection{client: c}
	events, unsub := a.hub.subscribe()
	defer unsub()
	_ = c.Close()
	if err := a.StartRecording(); err == nil {
		t.Fatal("StartRecording on a closed connection succeeded")
	}
	a.recMu.Lock()
	active, stop := a.recActive, a.recStop
	a.recMu.Unlock()
	if active || stop != nil {
		t.Errorf("a recording that did not start left state behind: active %v, watch %v", active, stop != nil)
	}
	if got := endedEvents(events, 300*time.Millisecond, 100*time.Millisecond); len(got) != 0 {
		t.Errorf("a recording that never started was announced as ended: %v", got)
	}
}

// Many recordings on one long connection do not leave one waiting goroutine each.
func TestRecordingsOnOneConnectionLeaveNoWatcherBehind(t *testing.T) {
	agent := newFakeAgent(t)
	c := agent.dial(t)
	a := &App{ctx: context.Background(), hub: newEventHub()}
	a.conn = &connection{client: c}
	runtime.GC()
	before := runtime.NumGoroutine()
	for range 40 {
		if err := a.StartRecording(); err != nil {
			t.Fatal(err)
		}
		if _, err := a.StopRecording(); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	var after int
	for {
		after = runtime.NumGoroutine()
		if after <= before+5 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if after > before+5 {
		t.Errorf("goroutines went from %d to %d over 40 recordings: a watcher is left behind by each", before, after)
	}
}

func TestDisconnectDuringARecordingEndsItOnce(t *testing.T) {
	a, c1, _, _, _ := newRecordingApp(t)
	events, unsub := a.hub.subscribe()
	defer unsub()
	recordedTap(c1, "Go")
	a.Disconnect()
	reasons := endedEvents(events, 5*time.Second, 300*time.Millisecond)
	if len(reasons) != 1 || reasons[0] != recordEndedConnection {
		t.Fatalf("events %v, want one %q", reasons, recordEndedConnection)
	}
	if script, _ := a.StopRecording(); !strings.Contains(script, `tap "Go"`) {
		t.Errorf("the steps were lost by the disconnect: %q", script)
	}
}

// Ending when nothing is recorded tells nobody anything, whoever asks and whatever client they name.
func TestEndingWhenNothingIsRecordedSendsNothing(t *testing.T) {
	agent := newFakeAgent(t)
	c := agent.dial(t)
	a := &App{ctx: context.Background(), hub: newEventHub()}
	events, unsub := a.hub.subscribe()
	defer unsub()
	a.endRecording(recordEndedConnection, c)
	a.endRecording(recordEndedConnection, nil)
	a.endRecording(recordEndedHTTP, nil)
	if got := endedEvents(events, 200*time.Millisecond, 100*time.Millisecond); len(got) != 0 {
		t.Errorf("recorder:ended was sent with no recording on: %v", got)
	}
}

// Ending twice for one recording tells the window once.
func TestEndingTwiceSendsOneEvent(t *testing.T) {
	a, c1, _, _, _ := newRecordingApp(t)
	events, unsub := a.hub.subscribe()
	defer unsub()
	a.endRecording(recordEndedConnection, c1)
	a.endRecording(recordEndedConnection, c1)
	a.endRecording(recordEndedConnection, nil)
	if got := endedEvents(events, 2*time.Second, 200*time.Millisecond); len(got) != 1 {
		t.Errorf("%d recorder:ended events for one recording, want 1: %v", len(got), got)
	}
}
