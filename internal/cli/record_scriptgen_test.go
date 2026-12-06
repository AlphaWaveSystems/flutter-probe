package cli

import (
	"github.com/alphawavesystems/flutter-probe/internal/config"
	"strings"
	"testing"
	"time"
)

// The recorded script is written by the engine's shared mapping (internal/scriptgen), the same one Studio's recorder uses: the header, the test
// and `open the app` are this command's, the gap waits and the steps are the mapping's.
func TestGenerateProbeScriptUsesTheSharedMapping(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	events := []recordedEvent{
		{At: at, Params: map[string]interface{}{"action": "tap", "selector": map[string]interface{}{"kind": "text", "text": "Sign In"}}},
		{At: at.Add(2 * time.Second), Params: map[string]interface{}{"action": "tap", "text": "Two seconds is no pause"}},
		{At: at.Add(5 * time.Second), Params: map[string]interface{}{"action": "type", "text": "hello", "id": "email"}},
		{At: at.Add(5100 * time.Millisecond), Params: map[string]interface{}{"action": "swipe", "direction": "left"}},
		{At: at.Add(6 * time.Second), Params: map[string]interface{}{"action": "pinch", "text": "SECRET"}},
		{At: at.Add(7 * time.Second), Params: map[string]interface{}{"action": "navigate"}},
	}
	// By default a pause writes nothing, or the wait for the element of a tap (FP-318); the events here have no tap after a long pause.
	got := generateProbeScript(events, false)
	body := got[strings.Index(got, "test \"recorded flow\""):]
	want := "test \"recorded flow\"\n  open the app\n  tap \"Sign In\"\n  tap \"Two seconds is no pause\"\n  type \"hello\" into the #email field\n  swipe left\n  # pinch\n  go back\n"
	if body != want {
		t.Errorf("got:\n%s\nwant:\n%s", body, want)
	}
	if !strings.HasPrefix(got, "# Recorded on ") {
		t.Errorf("no header: %q", got)
	}
	// --keep-pauses (or defaults.record_keep_pauses) writes the old wait for a gap of more than two seconds
	kept := generateProbeScript(events, true)
	if !strings.Contains(kept, "  tap \"Two seconds is no pause\"\n  wait 3 seconds\n  type \"hello\"") {
		t.Errorf("with keep, the 3 s gap before the type is not `wait 3 seconds`:\n%s", kept)
	}
}

// FP-318: a pause before a tap on a known element becomes the wait for that element, not a sleep; before anything else it writes nothing.
func TestGenerateProbeScriptWaitsForTheElementAfterAPause(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	events := []recordedEvent{
		{At: at, Params: map[string]interface{}{"action": "tap", "selector": map[string]interface{}{"kind": "text", "text": "Login"}}},
		{At: at.Add(7 * time.Second), Params: map[string]interface{}{"action": "tap", "selector": map[string]interface{}{"kind": "text", "text": "Sign In"}}},
		{At: at.Add(20 * time.Second), Params: map[string]interface{}{"action": "swipe", "direction": "up"}},
	}
	body := generateProbeScript(events, false)
	want := "  tap \"Login\"\n  wait until \"Sign In\" appears\n  tap \"Sign In\"\n  swipe up\n"
	if !strings.Contains(body, want) || strings.Contains(body, "wait 7 seconds") || strings.Contains(body, "wait 13 seconds") {
		t.Errorf("got:\n%s", body)
	}
}

// A selector without a text key used to panic the recorder (an unchecked type assertion); it now records the step without that selector.
func TestAnEventWithASelectorWithoutTextDoesNotPanic(t *testing.T) {
	events := []recordedEvent{
		{At: time.Now(), Params: map[string]interface{}{"action": "tap", "selector": map[string]interface{}{"kind": "id"}}},
		{At: time.Now(), Params: map[string]interface{}{"action": "long_press", "selector": map[string]interface{}{"kind": "text"}, "text": "Item"}},
		{At: time.Now(), Params: map[string]interface{}{"action": "type", "text": "hi", "selector": map[string]interface{}{}}},
	}
	got := generateProbeScript(events, false)
	for _, want := range []string{"  # could not record a selector for tap: add the step by hand.\n", "  long press on \"Item\"\n", "  type \"hi\"\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	printRecordedEvent(events[0]) // the live line takes the same path
}

// The live line (what `probe record` prints as events arrive) takes the same target as the script: a type event with no target does not use the
// typed text as the field, and an obscured field's value is never printed, whatever else the event carries.
func TestLiveLineUsesTheSharedTypeTarget(t *testing.T) {
	const secret = "quorvex-secret-123"
	out := captureStdoutForTest(t, func() {
		printRecordedEvent(recordedEvent{At: time.Now(), Params: map[string]interface{}{"action": "type", "text": "hi"}})
		printRecordedEvent(recordedEvent{At: time.Now(), Params: map[string]interface{}{"action": "type", "text": "hi", "id": "name"}})
		printRecordedEvent(recordedEvent{At: time.Now(), Params: map[string]interface{}{"action": "type", "text": secret, "obscured": true}})
		printRecordedEvent(recordedEvent{At: time.Now(), Params: map[string]interface{}{"action": "tap", "text": secret, "obscured": true}})
	})
	if strings.Contains(out, `into "hi"`) || !strings.Contains(out, `type "hi"`) {
		t.Errorf("a type event with no target used the typed text as the field:\n%s", out)
	}
	if !strings.Contains(out, `type "hi" into #name`) {
		t.Errorf("a type event with a flat id lost its target:\n%s", out)
	}
	if strings.Contains(out, secret) && strings.Contains(out, "type into") {
		t.Errorf("an obscured field's value was printed as its target:\n%s", out)
	}
}

// FP-318: the pauses are kept when the flag or the probe.yaml key says so, and not otherwise.
func TestKeepPausesForTheFlagAndTheConfigKey(t *testing.T) {
	on, off := &config.Config{}, &config.Config{}
	on.Defaults.RecordKeepPauses = true
	for _, c := range []struct {
		name string
		flag bool
		cfg  *config.Config
		want bool
	}{
		{"neither", false, off, false}, {"the flag", true, off, true}, {"the key", false, on, true}, {"both", true, on, true}, {"no config", false, nil, false}, {"the flag, no config", true, nil, true},
	} {
		if got := keepPausesFor(c.flag, c.cfg); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
