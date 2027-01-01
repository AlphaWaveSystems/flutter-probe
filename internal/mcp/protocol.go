package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

// Protocol hygiene (FP-195).
//
//   - A tool that fails while it works (the CLI exits non-zero, a device is missing, a file cannot be read) reports it as a result
//     with isError:true (textResp, toolErrResp), so the model sees the message and can correct itself.
//   - A JSON-RPC error is for what the protocol layer refuses: a message that is not JSON (-32700), an unknown method (-32601),
//     and a tools/call with unreadable params, an unknown tool name or an argument that is missing or malformed (-32602, the
//     rule of the protocol version this server announces).
//   - notifications/cancelled for an in-flight tools/call cancels that call's context. The foreground tools that start the probe
//     CLI (or wait on a device) stop with it, and the stdio server sends no response for a call the client cancelled, as the MCP
//     cancellation rule says. Background runs have their own tools (start_tests, test_status, cancel_tests); a cancelled
//     notification does not touch them.
//   - Nothing but JSON-RPC lines goes to stdout: tools that run code in this process capture what it prints (captureStdout), and
//     protocol_test.go runs every tool in tools/list to keep it so.

// callState is the in-flight table of tools/call requests, shared by the stdio loop and the HTTP endpoint.
type callState struct {
	mu    sync.Mutex
	calls map[string]*inflightCall
}

type inflightCall struct {
	cancel    context.CancelFunc
	cancelled bool
}

// requestKey is the map key of a JSON-RPC id (a number or a string; the two never collide).
func requestKey(id any) string {
	b, err := json.Marshal(id)
	if err != nil {
		return fmt.Sprint(id)
	}
	return string(b)
}

// root is the server the registries (background runs, held sessions) and the in-flight table live on. A per-call copy made by
// beginCall points back at it.
func (s *Server) root() *Server {
	if s.base != nil {
		return s.base
	}
	return s
}

// context is the context of the tools/call this server value serves; it is never nil.
func (s *Server) context() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

// command is exec.Command(probeBin(), args...) bound to the call's context, so a cancelled call kills the CLI it started. The
// wait delay keeps a grandchild that holds the output pipe from hanging the call after the kill.
func (s *Server) command(args ...string) *exec.Cmd {
	s.usedProbePath = probeBin()
	cmd := exec.CommandContext(s.context(), s.usedProbePath, args...)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// beginCall registers a tools/call and returns the server value that runs it plus the function that ends it. Call it before the
// call runs, from the goroutine that reads the requests, so a cancellation that follows the request always finds it.
func (s *Server) beginCall(id any) (*Server, func() (cancelled bool)) {
	root := s.root()
	ctx, cancel := context.WithCancel(context.Background())
	cs := &Server{base: root, ctx: ctx, inlineRunner: root.inlineRunner, hostRunner: root.hostRunner}

	st := &root.calls
	key := requestKey(id)
	st.mu.Lock()
	if st.calls == nil {
		st.calls = map[string]*inflightCall{}
	}
	c := &inflightCall{cancel: cancel}
	st.calls[key] = c
	st.mu.Unlock()

	return cs, func() bool {
		st.mu.Lock()
		if st.calls[key] == c {
			delete(st.calls, key)
		}
		was := c.cancelled
		st.mu.Unlock()
		cancel()
		return was
	}
}

// cancelCall cancels the in-flight tools/call with this id, if there is one.
func (s *Server) cancelCall(id any) {
	st := &s.root().calls
	st.mu.Lock()
	c := st.calls[requestKey(id)]
	if c != nil {
		c.cancelled = true
	}
	st.mu.Unlock()
	if c != nil {
		c.cancel()
	}
}

// cancelAllCalls cancels every in-flight call (the client went away).
func (s *Server) cancelAllCalls() {
	st := &s.root().calls
	st.mu.Lock()
	for _, c := range st.calls {
		c.cancelled = true
		c.cancel()
	}
	st.mu.Unlock()
}

// handleCancelled applies a notifications/cancelled message. A malformed one is ignored: a notification has no reply.
func (s *Server) handleCancelled(params json.RawMessage) {
	var p struct {
		RequestID any `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil || p.RequestID == nil {
		return
	}
	s.cancelCall(p.RequestID)
}

// toolErrResp reports a failed tool call (bad or missing arguments included) as an isError result, not a JSON-RPC error.
func toolErrResp(id any, msg string) *mcpResponse {
	return &mcpResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": msg}},
			"isError": true,
		},
	}
}
