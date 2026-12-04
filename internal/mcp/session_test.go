package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// fakeSessionClient is a probelink.ProbeClient that records taps and sees. The embedded nil
// interface makes any other call panic, which a test would show at once.
type fakeSessionClient struct {
	probelink.ProbeClient
	mu     sync.Mutex
	taps   []string
	closed bool
	failOn string // a see text that fails
	tree   string
}

func (f *fakeSessionClient) Tap(_ context.Context, sel probelink.SelectorParam) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.taps = append(f.taps, sel.Text)
	return nil
}
func (f *fakeSessionClient) See(_ context.Context, p probelink.SeeParams) error {
	if p.Selector.Text == f.failOn {
		return errors.New("not found: " + f.failOn)
	}
	return nil
}
func (f *fakeSessionClient) DumpWidgetTree(context.Context) (string, error) { return f.tree, nil }
func (f *fakeSessionClient) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}
func (f *fakeSessionClient) Connected() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.closed
}
func (f *fakeSessionClient) isClosed() bool { return !f.Connected() }

func sessionServer(t *testing.T, c *fakeSessionClient) *Server {
	t.Helper()
	s := &Server{}
	reg := s.sessionReg()
	reg.dial = func(_ context.Context, host string, port int, token string) (probelink.ProbeClient, string, error) {
		if token == "bad" {
			return nil, "", fmt.Errorf("401 for token %s", token)
		}
		return c, "", nil
	}
	t.Cleanup(s.stopJobs)
	return s
}

func respText(r *mcpResponse) (string, bool) {
	m := r.Result.(map[string]any)
	txt := m["content"].([]map[string]any)[0]["text"].(string)
	return txt, m["isError"].(bool)
}

func sessionID(t *testing.T, text string) string {
	t.Helper()
	for _, l := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(l, "session_id: "); ok {
			return v
		}
	}
	t.Fatalf("no session_id in %q", text)
	return ""
}

func TestSessionOpenStepClose(t *testing.T) {
	c := &fakeSessionClient{}
	s := sessionServer(t, c)
	txt, isErr := respText(s.sessionOpen(1, map[string]string{"host": "127.0.0.1", "port": "48686", "token": "s3cr3t-token-value"}))
	if isErr || strings.Contains(txt, "s3cr3t-token-value") {
		t.Fatalf("open: err=%v text=%q", isErr, txt)
	}
	sid := sessionID(t, txt)

	// Two calls reach the same held client: no second dial.
	for _, step := range []string{`tap on "Login"`, "tap on \"Next\"\nsee \"Welcome\""} {
		txt, isErr = respText(s.sessionStep(2, map[string]string{"session_id": sid, "step": step}))
		if isErr || !strings.HasSuffix(txt, "passed") {
			t.Fatalf("step %q: err=%v text=%q", step, isErr, txt)
		}
	}
	if got := strings.Join(c.taps, ","); got != "Login,Next" {
		t.Errorf("taps = %q", got)
	}

	txt, isErr = respText(s.sessionClose(3, map[string]string{"session_id": sid}))
	if isErr || !c.isClosed() {
		t.Errorf("close: err=%v closed=%v text=%q", isErr, c.isClosed(), txt)
	}
	// After close the id is gone, and closing again is reported, not an error.
	if _, isErr = respText(s.sessionStep(4, map[string]string{"session_id": sid, "step": `tap on "x"`})); !isErr {
		t.Error("a step on a closed session must be an error")
	}
	if txt, isErr = respText(s.sessionClose(5, map[string]string{"session_id": sid})); isErr || !strings.Contains(txt, "no open session") {
		t.Errorf("second close: err=%v %q", isErr, txt)
	}
}

func TestSessionOnePerAddress(t *testing.T) {
	c := &fakeSessionClient{}
	s := sessionServer(t, c)
	args := map[string]string{"host": "10.0.0.5", "token": "tok-aaaaaaaa"}
	txt, _ := respText(s.sessionOpen(1, args))
	sid := sessionID(t, txt)
	txt, isErr := respText(s.sessionOpen(2, args))
	if !isErr || !strings.Contains(txt, sid) {
		t.Errorf("second open for the same address: err=%v %q", isErr, txt)
	}
	// Another port is another agent.
	other := map[string]string{"host": "10.0.0.5", "port": "48687", "token": "tok-aaaaaaaa"}
	if _, isErr = respText(s.sessionOpen(3, other)); isErr {
		t.Error("a different port must open")
	}
	// After close the address is free again.
	s.sessionClose(4, map[string]string{"session_id": sid})
	if _, isErr = respText(s.sessionOpen(5, args)); isErr {
		t.Error("reopen after close must work")
	}
}

func TestSessionOpenValidationAndDialFailure(t *testing.T) {
	s := sessionServer(t, &fakeSessionClient{})
	for name, args := range map[string]map[string]string{
		"no token":  {"host": "h"},
		"no host":   {"token": "t"},
		"bad port":  {"host": "h", "token": "t", "port": "99999"},
		"bad idle":  {"host": "h", "token": "t", "idle_seconds": "0"},
		"idle text": {"host": "h", "token": "t", "idle_seconds": "soon"},
	} {
		if r := s.sessionOpen(1, args); r.Error == nil {
			t.Errorf("%s: want a protocol error", name)
		}
	}
	txt, isErr := respText(s.sessionOpen(2, map[string]string{"host": "h", "token": "bad"}))
	if !isErr || strings.Contains(txt, "bad") && strings.Contains(txt, "token bad") {
		t.Errorf("dial failure must be an error with the token masked: %v %q", isErr, txt)
	}
	// A failed dial frees the address.
	if _, isErr = respText(s.sessionOpen(3, map[string]string{"host": "h", "token": "good-token-1"})); isErr {
		t.Error("the address must be free after a failed dial")
	}
}

func TestSessionStepRefusedAndFailed(t *testing.T) {
	c := &fakeSessionClient{failOn: "Missing"}
	s := sessionServer(t, c)
	txt, _ := respText(s.sessionOpen(1, map[string]string{"host": "h", "token": "tok-bbbbbbbb"}))
	sid := sessionID(t, txt)

	for name, step := range map[string]string{
		"empty":    "  ",
		"too many": strings.Repeat("wait 1 seconds\n", maxStepLines+1),
	} {
		txt, isErr := respText(s.sessionStep(2, map[string]string{"session_id": sid, "step": step}))
		if !isErr || !strings.Contains(txt, "nothing ran") {
			t.Errorf("%s: err=%v %q", name, isErr, txt)
		}
	}
	// A line the grammar reads as a recipe call fails when it runs, before any device call.
	if txt, isErr := respText(s.sessionStep(2, map[string]string{"session_id": sid, "step": "this is not probescript"})); !isErr || !strings.Contains(txt, "unknown recipe call") {
		t.Errorf("unknown line: err=%v %q", isErr, txt)
	}
	if len(c.taps) != 0 {
		t.Errorf("a refused step must not run: taps=%v", c.taps)
	}

	// A failing step is an error but the session stays usable.
	txt, isErr := respText(s.sessionStep(3, map[string]string{"session_id": sid, "step": `see "Missing"`}))
	if !isErr || !strings.Contains(txt, "FAILED") {
		t.Errorf("failing step: err=%v %q", isErr, txt)
	}
	if _, isErr = respText(s.sessionStep(4, map[string]string{"session_id": sid, "step": `tap on "Ok"`})); isErr {
		t.Error("the session must survive a failed step")
	}
	if r := s.sessionStep(5, map[string]string{"session_id": sid, "step": `tap on "Ok"`, "timeout_seconds": "-1"}); r.Error == nil {
		t.Error("a bad timeout_seconds must be refused")
	}
}

func TestSessionStepMasksSecretsAndKeepsStdout(t *testing.T) {
	secret := "hunter2-very-secret-value"
	c := &fakeSessionClient{tree: "TextField value=" + secret}
	s := sessionServer(t, c)
	txt, _ := respText(s.sessionOpen(1, map[string]string{"host": "h", "token": secret}))
	sid := sessionID(t, txt)
	txt, isErr := respText(s.sessionStep(2, map[string]string{"session_id": sid, "step": "dump the widget tree\nlog \"hello\""}))
	if isErr {
		t.Fatalf("dump: %q", txt)
	}
	if strings.Contains(txt, secret) {
		t.Errorf("the token leaked into the output: %q", txt)
	}
	if !strings.Contains(txt, "[widget_tree]") || !strings.Contains(txt, "hello") {
		t.Errorf("the printed output must come back: %q", txt)
	}
}

func TestSessionIdleTimeoutClosesConnection(t *testing.T) {
	c := &fakeSessionClient{}
	s := sessionServer(t, c)
	s.sessionReg().defIdle = 50 * time.Millisecond
	txt, _ := respText(s.sessionOpen(1, map[string]string{"host": "h", "token": "tok-cccccccc"}))
	sid := sessionID(t, txt)
	deadline := time.Now().Add(3 * time.Second)
	for !c.isClosed() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !c.isClosed() {
		t.Fatal("an idle session must close its connection")
	}
	if _, isErr := respText(s.sessionStep(2, map[string]string{"session_id": sid, "step": `tap on "x"`})); !isErr {
		t.Error("a step on a timed-out session must be an error")
	}
}

func TestSessionStopClosesAll(t *testing.T) {
	c := &fakeSessionClient{}
	s := sessionServer(t, c)
	respText(s.sessionOpen(1, map[string]string{"host": "h", "token": "tok-dddddddd"}))
	s.stopJobs()
	if !c.isClosed() || len(s.sessionReg().ids()) != 0 {
		t.Error("stopping the server must close every held session")
	}
}

func TestSessionToolsListedAndRouted(t *testing.T) {
	for _, name := range []string{"session_open", "session_step", "session_close"} {
		found := false
		for _, tl := range tools {
			if tl.Name == name {
				found = tl.Description != ""
			}
		}
		if !found {
			t.Errorf("%s is not in the tool list with a description", name)
		}
	}
	// Routed through callTool: a missing session is a tool error, not "unknown tool".
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 9, "method": "tools/call",
		"params": map[string]any{"name": "session_step", "arguments": map[string]string{"session_id": "nope", "step": "wait 1 seconds"}}})
	if !strings.Contains(fmt.Sprint(resp), "no open session") {
		t.Errorf("session_step not routed: %v", resp)
	}
}
