// Package webrun is the CLI's side of a Flutter web run: it serves a local web build on loopback and accepts the one WebSocket the page opens out to
// the CLI. The page is the client (a page cannot listen), so the roles are the reverse of a phone run.
//
// What it guarantees, and tests pin:
//   - it listens on 127.0.0.1 only;
//   - the page's host must be exactly 127.0.0.1:<port> (a name that resolves to loopback is refused: DNS rebinding);
//   - a session token is random, compared in constant time, and good for one successful upgrade; a wrong Origin burns it (fail closed);
//   - the token is in one string only, PageURL, which hands it to the browser and must not be logged; no other string this package returns or logs holds it;
//   - a connection the page opened is closed by Close unless Wait took it; then its Client closes it.
package webrun

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// ErrOriginRefused is what Wait returns after a connection that had the right token but the wrong Origin: the token is spent and the run must stop.
var ErrOriginRefused = errors.New("webrun: a connection with the right token came from the wrong origin; the session token is burned, start the run again")

// Server serves one web build and accepts one page connection.
type Server struct {
	ln       net.Listener
	srv      *http.Server
	token    string
	wsPath   string
	origin   string
	hostPort string

	mu       sync.Mutex
	used     bool // the token is spent: a good upgrade or a wrong-Origin attempt
	closed   bool // Close has run: a connection that completes after it is closed at once
	conn     chan *websocket.Conn
	fatal    chan error
	files    *fileHandler
	closeOne sync.Once
}

// Start listens on 127.0.0.1 (an ephemeral port) and serves dir. It returns at once; call Wait for the page's connection.
func Start(dir string) (*Server, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("webrun: listen on loopback: %w", err)
	}
	token, err := randomString(32)
	if err != nil {
		ln.Close()
		return nil, err
	}
	pathPart, err := randomString(12)
	if err != nil {
		ln.Close()
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	s := &Server{
		ln:       ln,
		token:    token,
		wsPath:   "/probe-web/" + pathPart,
		hostPort: fmt.Sprintf("127.0.0.1:%d", port),
		conn:     make(chan *websocket.Conn, 1),
		fatal:    make(chan error, 1),
	}
	s.origin = "http://" + s.hostPort

	files, err := newFileHandler(dir)
	if err != nil {
		ln.Close()
		return nil, err
	}
	s.files = files
	mux := http.NewServeMux()
	mux.HandleFunc(s.wsPath, s.handleWS)
	mux.Handle("/", files)
	s.srv = &http.Server{
		Handler:           s.hostGuard(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// Addr is the loopback address the server listens on, "127.0.0.1:<port>".
func (s *Server) Addr() string { return s.hostPort }

// PageURL is where the browser opens the page: the build's address with the target and the token in the fragment, which a browser never sends to a
// server and the agent removes from the address bar. It holds the token: pass it to the browser by a channel that is not a command line, and never log it.
func (s *Server) PageURL() string {
	frag := url.Values{}
	frag.Set("probe_ws", "ws://"+s.hostPort+s.wsPath)
	frag.Set("probe_token", s.token)
	return s.origin + "/#" + frag.Encode()
}

// Wait returns the Client for the page's connection, or an error when ctx ends first or a wrong-Origin attempt burned the token.
func (s *Server) Wait(ctx context.Context) (*probelink.Client, error) {
	select {
	case c := <-s.conn:
		return probelink.NewClientFromConn(c, "web://"+s.hostPort), nil
	case err := <-s.fatal:
		return nil, err
	case <-ctx.Done():
		return nil, fmt.Errorf("webrun: no page connected: %w", ctx.Err())
	}
}

// Close stops the server and closes a page connection that Wait has not taken. A Client from Wait is closed by its own Close.
func (s *Server) Close() error {
	var err error
	s.closeOne.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		err = s.srv.Close()
		s.files.close()
		// a page connection nobody took with Wait is still open: close it (one taken by Wait belongs to its Client)
		select {
		case c := <-s.conn:
			c.Close()
		default:
		}
	})
	return err
}

// hostGuard refuses a request whose Host is not exactly the loopback address and port the server is on.
func (s *Server) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.hostPort {
			http.Error(w, "unexpected host", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	got := r.URL.Query().Get("token")
	if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	if s.used {
		s.mu.Unlock()
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.used = true // spent from here on, whatever follows
	s.mu.Unlock()

	if r.Header.Get("Origin") != s.origin {
		http.Error(w, "forbidden", http.StatusForbidden)
		select {
		case s.fatal <- ErrOriginRefused:
		default:
		}
		return
	}
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }} // the Origin was checked above, exactly
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade has answered
	}
	// net/http does not track a hijacked connection, so Close must find this one: hand it over under the lock, or close it here when Close has run
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		c.Close()
		return
	}
	// one slot, and the token allows one upgrade; if it is ever full the single-use rule is broken, so fail closed: drop this connection, never block under the lock
	select {
	case s.conn <- c:
	default:
		c.Close()
	}
	s.mu.Unlock()
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("webrun: random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
