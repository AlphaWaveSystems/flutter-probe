package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// A held device session (FP-186): session_open dials the agent once and keeps the connection in
// this server process, session_step runs one ProbeScript step on it, session_close hangs up. It is
// the step-by-step counterpart of run_script, which starts a new `probe test` process (and a new
// connection) per call. The design note is docs/design/mcp-held-session.md.

const (
	defaultSessionIdle = 10 * time.Minute
	maxSessionIdle     = time.Hour
	defaultStepTimeout = 30 * time.Second
	maxStepTimeout     = 5 * time.Minute
	maxStepOutput      = 64 << 10
	maxSessions        = 8
	maxStepLines       = 50
)

var sessionTools = []mcpTool{
	{
		Name: "session_open",
		Description: `Open a held live session to a FlutterProbe agent and keep the connection, so you can run steps one at a time with session_step and look at the result before the next one (like Maestro's MCP). Give the agent's host, port and token: a phone on the network (a profile build made with PROBE_AGENT=true and PROBE_WIFI=true, the token is the value after PROBE_TOKEN= in the app's console) or a forwarded local port (host 127.0.0.1). One session per agent address: opening a second one for the same host and port is refused until the first is closed. A session closes itself after idle_seconds without a step (default 600, at most 3600). The token is never echoed back and is masked in every later output.
Not in this slice: connecting by device id (no automatic port forward or token read, use studio_connect or run_script for that), and steps that need device control (restart the app, clear app data, system dialogs, device settings): they fail with a clear error.`,
		InputSchema: mcpSchema{Type: "object", Required: []string{"host", "token"}, Properties: map[string]mcpProp{
			"host":         {Type: "string", Description: "Agent host: IPv4, IPv6 or hostname (127.0.0.1 for a forwarded port)"},
			"port":         {Type: "string", Description: "Agent port as a number in text (default 48686)"},
			"token":        {Type: "string", Description: "Agent token (the value after PROBE_TOKEN= in the app's console)"},
			"idle_seconds": {Type: "string", Description: "Close the session after this many seconds without a step (default 600, at most 3600)"},
		}},
	},
	{
		Name:        "session_step",
		Description: `Run ProbeScript on the held session from session_open and return what it printed and whether it passed. step is one step line such as tap on "Login", type "a@b.c" into "Email", see "Welcome", wait until "Home" appears, or several lines (at most 50, a block such as repeat or if visible may span lines). The same strict parser as probe test checks it first; a step the parser refuses is reported and nothing runs. Steps run one after another on the same connection and the same variables, in the order you send them; a failed step does not close the session. timeout_seconds bounds one call (default 30, at most 300). Text the agent returns (a widget tree dump) and the session token are masked.`,
		InputSchema: mcpSchema{Type: "object", Required: []string{"session_id", "step"}, Properties: map[string]mcpProp{
			"session_id":      {Type: "string", Description: "The session_id returned by session_open"},
			"step":            {Type: "string", Description: "One ProbeScript step line, or several lines"},
			"timeout_seconds": {Type: "string", Description: "Per-call limit in seconds (default 30, at most 300)"},
		}},
	},
	{
		Name:        "session_close",
		Description: "Close a held session from session_open and free its agent address. Closing an unknown or already closed session is reported, not an error. Sessions also close when the server stops or after their idle time.",
		InputSchema: mcpSchema{Type: "object", Required: []string{"session_id"}, Properties: map[string]mcpProp{
			"session_id": {Type: "string", Description: "The session_id returned by session_open"},
		}},
	},
}

func init() { tools = append(tools, sessionTools...) }

// heldSession is one open connection. mu serializes its steps.
type heldSession struct {
	id     string
	addr   string
	client probelink.ProbeClient
	exec   *runner.Executor
	idle   time.Duration
	timer  *time.Timer
	mu     sync.Mutex
	closed bool
}

type sessionRegistry struct {
	mu       sync.Mutex
	byID     map[string]*heldSession
	byAddr   map[string]string
	dial     func(ctx context.Context, host string, port int, token string) (probelink.ProbeClient, string, error)
	defIdle  time.Duration
	stepBase time.Duration // zero: defaultStepTimeout
}

func newSessionRegistry() *sessionRegistry {
	return &sessionRegistry{
		byID:    map[string]*heldSession{},
		byAddr:  map[string]string{},
		dial:    dialAgent,
		defIdle: defaultSessionIdle,
	}
}

// dialAgent is the real connection: dial, then the version handshake the CLI does.
func dialAgent(ctx context.Context, host string, port int, token string) (probelink.ProbeClient, string, error) {
	c, err := probelink.Dial(ctx, host, port, token)
	if err != nil {
		return nil, "", err
	}
	_, warning, err := probelink.CheckHandshakeVersion(ctx, c, Version)
	if err != nil {
		_ = c.Close()
		return nil, "", err
	}
	return c, warning, nil
}

func (s *Server) sessionReg() *sessionRegistry {
	r := s.root() // a per-call copy (protocol.go) shares the registry of its server
	r.sessionsOnce.Do(func() { r.sessions = newSessionRegistry() })
	return r.sessions
}

func (s *Server) closeSessions() { s.sessionReg().closeAll() }

func (r *sessionRegistry) closeAll() {
	r.mu.Lock()
	all := make([]*heldSession, 0, len(r.byID))
	for _, h := range r.byID {
		all = append(all, h)
	}
	r.mu.Unlock()
	for _, h := range all {
		r.close(h.id)
	}
}

// close removes and hangs up a session; false when there was none.
func (r *sessionRegistry) close(id string) bool {
	r.mu.Lock()
	h, ok := r.byID[id]
	if ok {
		delete(r.byID, id)
		delete(r.byAddr, h.addr)
	}
	r.mu.Unlock()
	if !ok {
		return false
	}
	if h.timer != nil {
		h.timer.Stop()
	}
	h.mu.Lock() // wait for a step in flight
	h.closed = true
	h.mu.Unlock()
	_ = h.client.Close()
	return true
}

func (r *sessionRegistry) ids() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.byID))
	for id := range r.byID {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func newSessionID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "sess-" + hex.EncodeToString(b)
}

func parseSeconds(raw string, def, max time.Duration, name string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s must be a positive whole number of seconds", name)
	}
	d := time.Duration(n) * time.Second
	if d > max {
		d = max
	}
	return d, nil
}

func (s *Server) sessionOpen(id any, args map[string]string) *mcpResponse {
	host := strings.TrimSpace(args["host"])
	token := args["token"]
	if host == "" || token == "" {
		return errResp(id, -32602, "host and token are required")
	}
	port := probelink.DefaultPort()
	if p := strings.TrimSpace(args["port"]); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return errResp(id, -32602, "port must be a number from 1 to 65535")
		}
		port = n
	}
	reg := s.sessionReg()
	idle, err := parseSeconds(args["idle_seconds"], reg.defIdle, maxSessionIdle, "idle_seconds")
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	// The token is a secret from here on: it must not come back in an error or a step's output.
	sysdialog.NoteSecret(token)
	addr := net.JoinHostPort(host, strconv.Itoa(port))

	reg.mu.Lock()
	if existing, ok := reg.byAddr[addr]; ok {
		reg.mu.Unlock()
		return textResp(id, fmt.Sprintf("a session for %s is already open (%s); close it with session_close first", addr, existing), fmt.Errorf("session exists"))
	}
	if len(reg.byID) >= maxSessions {
		reg.mu.Unlock()
		return textResp(id, fmt.Sprintf("%d sessions are open (the limit); close one with session_close", maxSessions), fmt.Errorf("too many sessions"))
	}
	sid := newSessionID()
	reg.byAddr[addr] = sid // reserve the address while dialing
	reg.mu.Unlock()

	ctx, cancel := context.WithTimeout(s.context(), 30*time.Second)
	defer cancel()
	client, warning, derr := reg.dial(ctx, host, port, token)
	if derr != nil {
		reg.mu.Lock()
		delete(reg.byAddr, addr)
		reg.mu.Unlock()
		return textResp(id, sysdialog.ScrubKnown(fmt.Sprintf("cannot connect to %s: %v", addr, derr)), derr)
	}

	h := &heldSession{id: sid, addr: addr, client: client, idle: idle}
	h.exec = runner.NewExecutor(client, nil, func(c probelink.ProbeClient) { h.client = c }, reg.stepTimeout(), false)
	h.timer = time.AfterFunc(idle, func() { reg.close(sid) })
	reg.mu.Lock()
	reg.byID[sid] = h
	reg.mu.Unlock()

	msg := fmt.Sprintf("session_id: %s\nconnected: %s\nidle timeout: %s\nRun steps with session_step, then session_close.", sid, addr, idle)
	if warning != "" {
		msg += "\nnote: " + sysdialog.ScrubKnown(warning)
	}
	return textResp(id, msg, nil)
}

func (r *sessionRegistry) stepTimeout() time.Duration {
	if r.stepBase > 0 {
		return r.stepBase
	}
	return defaultStepTimeout
}

// parseSessionSteps wraps the step lines in a test body so the strict parser reads them.
func parseSessionSteps(step string) ([]parser.Step, error) {
	step = strings.Trim(step, "\r\n")
	if strings.TrimSpace(step) == "" {
		return nil, fmt.Errorf("step is empty")
	}
	lines := strings.Split(strings.ReplaceAll(step, "\r\n", "\n"), "\n")
	if len(lines) > maxStepLines {
		return nil, fmt.Errorf("step has %d lines (at most %d)", len(lines), maxStepLines)
	}
	var b strings.Builder
	b.WriteString("test \"session\"\n")
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString("  " + l + "\n")
	}
	prog, err := parser.ParseFile(b.String())
	if err != nil {
		return nil, err
	}
	if len(prog.Tests) != 1 || len(prog.Tests[0].Body) == 0 || len(prog.Recipes) > 0 || len(prog.Hooks) > 0 {
		return nil, fmt.Errorf("send only steps (no test, recipe or hook lines)")
	}
	return prog.Tests[0].Body, nil
}

func (s *Server) sessionStep(id any, args map[string]string) *mcpResponse {
	reg := s.sessionReg()
	sid := strings.TrimSpace(args["session_id"])
	reg.mu.Lock()
	h, ok := reg.byID[sid]
	reg.mu.Unlock()
	if !ok {
		return textResp(id, fmt.Sprintf("no open session %q (it may have closed after its idle time); open one with session_open", sid), fmt.Errorf("no session"))
	}
	limit, err := parseSeconds(args["timeout_seconds"], reg.stepTimeout(), maxStepTimeout, "timeout_seconds")
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	steps, perr := parseSessionSteps(args["step"])
	if perr != nil {
		return textResp(id, sysdialog.ScrubKnown("step refused, nothing ran: "+perr.Error()), perr)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return textResp(id, fmt.Sprintf("session %s was closed", sid), fmt.Errorf("closed"))
	}
	h.timer.Reset(h.idle)
	ctx, cancel := context.WithTimeout(s.context(), limit)
	defer cancel()
	out, rerr := captureStdout(func() error { return h.exec.RunBody(ctx, steps) })
	h.timer.Reset(h.idle)

	text := sysdialog.ScrubKnown(strings.TrimRight(out, "\n"))
	if rerr != nil {
		text = strings.TrimLeft(text+"\nFAILED: "+sysdialog.ScrubKnown(rerr.Error()), "\n")
		if !h.client.Connected() {
			text += "\nthe connection to the agent is gone; session_close it and open a new one"
		}
		return textResp(id, text, rerr)
	}
	if text == "" {
		text = "passed"
	} else {
		text += "\npassed"
	}
	return textResp(id, text, nil)
}

func (s *Server) sessionClose(id any, args map[string]string) *mcpResponse {
	sid := strings.TrimSpace(args["session_id"])
	if s.sessionReg().close(sid) {
		return textResp(id, "closed "+sid, nil)
	}
	return textResp(id, fmt.Sprintf("no open session %q (already closed or timed out)", sid), nil)
}

// captureStdout runs fn with os.Stdout pointing at a pipe and returns what was printed (capped). The
// step executor prints its output (log, widget tree) to stdout, which for the stdio server is the
// JSON-RPC channel: the server writes through the *os.File it took at start, so swapping os.Stdout
// here cannot reach the protocol, and nothing the executor prints can corrupt it.
var stdoutMu sync.Mutex

func captureStdout(fn func() error) (string, error) {
	stdoutMu.Lock()
	defer stdoutMu.Unlock()
	pr, pw, err := os.Pipe()
	if err != nil {
		return "", err
	}
	orig := os.Stdout
	os.Stdout = pw
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&limitedBuf{b: &buf, max: maxStepOutput}, pr)
	}()
	ferr := fn()
	os.Stdout = orig
	_ = pw.Close()
	<-done
	_ = pr.Close()
	out := buf.String()
	if buf.Len() >= maxStepOutput {
		out += "\n[output cut at 64 KB]"
	}
	return out, ferr
}

// limitedBuf keeps the first max bytes and drops the rest, but keeps draining the pipe.
type limitedBuf struct {
	b   *bytes.Buffer
	max int
}

func (l *limitedBuf) Write(p []byte) (int, error) {
	if room := l.max - l.b.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		l.b.Write(p[:room])
	}
	return len(p), nil
}
