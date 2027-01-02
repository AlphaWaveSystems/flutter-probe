package probelink

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDialOptions_TraceIsNilSafe(t *testing.T) {
	opts := DialOptions{} // Trace left nil
	opts.trace("this must not panic: %d", 42)
}

func TestDialOptions_TraceInvokesFunc(t *testing.T) {
	var got string
	opts := DialOptions{Trace: func(format string, args ...any) {
		got = fmt.Sprintf(format, args...)
	}}
	opts.trace("hello %s", "world")
	if got != "hello world" {
		t.Errorf("trace invoked with %q, want %q", got, "hello world")
	}
}

// TestDialWithOptions_Succeeds is a basic connectivity check for the plain
// WebSocket Dial path — previously untested in isolation (only DialRelay had
// coverage via relay_test.go).
func TestDialWithOptions_Succeeds(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc("/probe", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		conn.ReadMessage()
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	client, err := DialWithOptions(context.Background(), DialOptions{
		Host:        "127.0.0.1",
		Port:        port,
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("DialWithOptions: %v", err)
	}
	defer client.Close()
}

// TestDialWithOptions_RetriesOnConnectionRefusedAndTraces reproduces the
// real-world race this retry loop exists for (PT-01/agent token file written
// slightly before its WS server accepts connections): the target port
// refuses connections initially, then a WS server appears on it shortly
// after. Confirms both that the dial eventually succeeds and that Trace
// received a transient-failure line for the refused attempt(s) and a
// success line for the one that connected — this is the diagnostic
// visibility PT-01 asks for, verified end-to-end rather than just at the
// unit level.
func TestDialWithOptions_RetriesOnConnectionRefusedAndTraces(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	ln.Close() // free the port so the first dial attempt(s) hit "connection refused"

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	go func() {
		time.Sleep(1200 * time.Millisecond)
		mux := http.NewServeMux()
		mux.HandleFunc("/probe", func(w http.ResponseWriter, r *http.Request) {
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			conn.ReadMessage()
		})
		delayedLn, err := net.Listen("tcp", addr)
		if err != nil {
			return
		}
		(&http.Server{Handler: mux}).Serve(delayedLn)
	}()

	var mu sync.Mutex
	var traceLines []string
	trace := func(format string, args ...any) {
		mu.Lock()
		traceLines = append(traceLines, fmt.Sprintf(format, args...))
		mu.Unlock()
	}

	client, err := DialWithOptions(context.Background(), DialOptions{
		Host:        "127.0.0.1",
		Port:        port,
		DialTimeout: 5 * time.Second,
		Trace:       trace,
	})
	if err != nil {
		t.Fatalf("DialWithOptions: %v", err)
	}
	defer client.Close()

	mu.Lock()
	defer mu.Unlock()
	var sawRetry, sawSuccess bool
	for _, l := range traceLines {
		if strings.Contains(l, "failed (transient)") {
			sawRetry = true
		}
		if strings.Contains(l, "succeeded") {
			sawSuccess = true
		}
	}
	if !sawRetry {
		t.Errorf("expected a transient-retry trace line before the eventual success, got: %v", traceLines)
	}
	if !sawSuccess {
		t.Errorf("expected a dial-succeeded trace line, got: %v", traceLines)
	}
}

func TestIsTransientDialError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"connection refused", errors.New("dial tcp 127.0.0.1:48686: connect: connection refused"), true},
		{"connection reset", errors.New("read tcp: connection reset by peer"), true},
		{"i/o timeout", errors.New("dial tcp: i/o timeout"), true},
		{"no route to host", errors.New("dial tcp: no route to host"), true},
		{"network unreachable", errors.New("dial tcp: network is unreachable"), true},
		{"eof", errors.New("EOF"), true},
		{"unexpected eof", errors.New("unexpected EOF"), true},
		{"bad handshake", websocket.ErrBadHandshake, false},
		{"other", errors.New("something else"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isTransientDialError(tt.err); got != tt.want {
				t.Errorf("isTransientDialError(%q) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// serverHostPort splits an httptest server URL into host and port for DialOptions.
func serverHostPort(t *testing.T, srv *httptest.Server) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return host, port
}

// TestDialRetriesAfterBadHandshake simulates the Android adb-forward race:
// the first upgrade attempt fails with a non-101 response (surfacing as
// "websocket: bad handshake" on the client), and a later attempt succeeds.
// Dial must retry within its timeout window instead of failing immediately.
func TestDialRetriesAfterBadHandshake(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}
	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		// Keep the connection open until the client closes it.
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	host, port := serverHostPort(t, srv)
	client, err := DialWithOptions(context.Background(), DialOptions{
		Host:        host,
		Port:        port,
		Token:       "tok",
		DialTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("DialWithOptions: %v", err)
	}
	defer client.Close()

	if got := attempts.Load(); got < 2 {
		t.Errorf("attempts = %d, want >= 2 (first bad handshake should be retried)", got)
	}
}

// TestDialFailsFastOnAuthReject verifies that a 401 from the agent is fatal
// immediately — a stale token must not be retried for the full DialTimeout.
func TestDialFailsFastOnAuthReject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	host, port := serverHostPort(t, srv)
	start := time.Now()
	_, err := DialWithOptions(context.Background(), DialOptions{
		Host:        host,
		Port:        port,
		Token:       "stale",
		DialTimeout: 30 * time.Second,
	})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("DialWithOptions succeeded, want auth error")
	}
	if !strings.Contains(err.Error(), "rejected token") {
		t.Errorf("error = %q, want it to mention rejected token", err)
	}
	if elapsed > 3*time.Second {
		t.Errorf("dial took %v, want fast failure on 401 (no retry loop)", elapsed)
	}
}

// TestDialRetriesAfterImmediateClose simulates adb forward with no device-side
// listener yet: the host-side TCP connection is accepted and immediately
// closed, which the client sees as EOF during the handshake. Dial must retry.
func TestDialRetriesAfterImmediateClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	// First connection: accept and slam shut (adb with dead device side).
	// Then hand the listener to a real websocket server.
	firstConnClosed := make(chan struct{})
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		conn.Close()
		close(firstConnClosed)
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer c.Close()
			for {
				if _, _, err := c.ReadMessage(); err != nil {
					return
				}
			}
		})}
		_ = srv.Serve(ln)
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	client, err := DialWithOptions(context.Background(), DialOptions{
		Host:        "127.0.0.1",
		Port:        port,
		Token:       "tok",
		DialTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("DialWithOptions: %v", err)
	}
	defer client.Close()

	select {
	case <-firstConnClosed:
	default:
		t.Error("first connection was never accepted and closed")
	}
}

// FP-19: right after a cold launch the readable token can be the previous app
// instance's. With an auto-detected token (RefreshToken set), a 401 re-reads the
// token and retries instead of failing at once.
func TestDialRefreshesAStaleAutoDetectedTokenOn401(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var live atomic.Value
	live.Store("old-token")
	var rejected atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != live.Load().(string) {
			rejected.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	// The new app instance comes up and its token becomes readable after a moment.
	go func() {
		time.Sleep(1500 * time.Millisecond)
		live.Store("fresh-token")
	}()
	var reads atomic.Int32
	host, port := serverHostPort(t, srv)
	client, err := DialWithOptions(context.Background(), DialOptions{
		Host: host, Port: port, Token: "stale-token", DialTimeout: 20 * time.Second,
		RefreshToken: func(context.Context) (string, error) {
			reads.Add(1)
			return live.Load().(string), nil
		},
	})
	if err != nil {
		t.Fatalf("a stale token that becomes fresh must be recovered, got %v (rejected %d times)", err, rejected.Load())
	}
	defer client.Close()
	if reads.Load() == 0 || rejected.Load() == 0 {
		t.Errorf("expected at least one rejection and one token re-read (rejected=%d reads=%d)", rejected.Load(), reads.Load())
	}
}

func TestDialExplicitTokenStillFailsFastOn401(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	host, port := serverHostPort(t, srv)
	start := time.Now()
	_, err := DialWithOptions(context.Background(), DialOptions{Host: host, Port: port, Token: "wrong", DialTimeout: 20 * time.Second})
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("an explicit --token must fail fast: err=%v after %s", err, time.Since(start))
	}
}

func TestDialRefreshRetryIsBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the refresh window")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	host, port := serverHostPort(t, srv)
	start := time.Now()
	_, err := DialWithOptions(context.Background(), DialOptions{
		Host: host, Port: port, Token: "t", DialTimeout: 60 * time.Second,
		RefreshToken: func(context.Context) (string, error) { return "still-wrong", nil },
	})
	took := time.Since(start)
	if err == nil {
		t.Fatal("a foreign agent must still be reported")
	}
	if took > tokenRefreshWindow+5*time.Second || took < 2*time.Second {
		t.Errorf("rejection should be reported after about %s, took %s", tokenRefreshWindow, took)
	}
}

func TestDialCallsOnConnectRefusedAndExplainsTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	ln.Close()

	var calls int32
	_, err = DialWithOptions(context.Background(), DialOptions{
		Host:             "127.0.0.1",
		Port:             port,
		DialTimeout:      1500 * time.Millisecond,
		OnConnectRefused: func(context.Context) { atomic.AddInt32(&calls, 1) },
	})
	if err == nil {
		t.Fatal("expected a dial error")
	}
	if atomic.LoadInt32(&calls) < 1 {
		t.Errorf("OnConnectRefused was never called")
	}
	if atomic.LoadInt32(&calls) > 1 {
		t.Errorf("OnConnectRefused must be throttled, called %d times in 1.5s", calls)
	}
	if !strings.Contains(err.Error(), "agent never started") {
		t.Errorf("error should explain a refused timeout, got: %v", err)
	}
}

// The agent's refusal is a TokenRejectedError whatever the status (401 or 403) and wherever the dial gives up, so a caller asks for the type and not
// for the words of the message, which hold the address. The message is as it was.
func TestDialAuthRejectIsATokenRejectedError(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		for _, refresh := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d refresh=%v", status, refresh), func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
				defer srv.Close()
				host, port := serverHostPort(t, srv)
				opts := DialOptions{Host: host, Port: port, Token: "stale", DialTimeout: 300 * time.Millisecond}
				if refresh {
					// the dial gives up while it waits to read the token again
					opts.RefreshToken = func(context.Context) (string, error) { return "", nil }
				}
				_, err := DialWithOptions(context.Background(), opts)
				var rejected *TokenRejectedError
				if !errors.As(err, &rejected) {
					t.Fatalf("err = %v (%T), want a *TokenRejectedError", err, err)
				}
				if rejected.Status != status || !errors.Is(err, websocket.ErrBadHandshake) {
					t.Errorf("status = %d, handshake error wrapped = %v", rejected.Status, errors.Is(err, websocket.ErrBadHandshake))
				}
				want := fmt.Sprintf("probelink: dial ws://%s:%d/probe?token=***: agent rejected token (HTTP %d): websocket: bad handshake", host, port, status)
				if !strings.HasPrefix(err.Error(), want) {
					t.Errorf("message = %q, want it to start with %q", err.Error(), want)
				}
			})
		}
	}
}

// Any other failure to dial is not one.
func TestDialRefusedConnectionIsNotATokenRejectedError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	_, err = DialWithOptions(context.Background(), DialOptions{Host: "127.0.0.1", Port: port, Token: "x", DialTimeout: 200 * time.Millisecond})
	var rejected *TokenRejectedError
	if err == nil || errors.As(err, &rejected) {
		t.Fatalf("err = %v, want a dial error that is not a rejected token", err)
	}
}

// A dial that ran out of time says how long it waited and names the setting that gives it longer, whatever the last error was (#408): on a busy machine that is
// "unexpected EOF" or "i/o timeout", which reads like a protocol fault.
func TestDialTimeoutNamesTheSetting(t *testing.T) {
	// a server that closes every connection at once (what an adb forward with no listener on the device does)
	closing, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer closing.Close()
	go func() {
		for {
			c, err := closing.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	// a server that accepts and never answers
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	refused, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused.Close()

	ws := func(ctx context.Context, o DialOptions) error { _, err := DialWithOptions(ctx, o); return err }
	http := func(ctx context.Context, o DialOptions) error { _, err := DialHTTP(ctx, o); return err }
	for _, dial := range []struct {
		name string
		fn   func(context.Context, DialOptions) error
	}{{"websocket", ws}, {"http", http}} {
		for name, ln := range map[string]net.Listener{"closing": closing, "silent": silent, "refused": refused} {
			t.Run(dial.name+" "+name, func(t *testing.T) {
				t.Parallel()
				opts := DialOptions{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, DialTimeout: 300 * time.Millisecond}
				err := dial.fn(context.Background(), opts)
				if err == nil {
					t.Fatal("want an error")
				}
				for _, want := range []string{"gave up after 300ms", "agent.dial_timeout", "--dial-timeout"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error does not say %q: %v", want, err)
					}
				}

				opts.FixedTimeout = true
				if err := dial.fn(context.Background(), opts); err == nil || strings.Contains(err.Error(), "dial_timeout") {
					t.Errorf("a timeout that is not the user's setting names it: %v", err)
				}

				// the caller stopped the dial: it did not run out of time
				opts.FixedTimeout, opts.DialTimeout = false, 30*time.Second
				ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
				defer cancel()
				if err := dial.fn(ctx, opts); err == nil || strings.Contains(err.Error(), "gave up after") {
					t.Errorf("a cancelled dial says it gave up: %v", err)
				}
			})
		}
	}
}
