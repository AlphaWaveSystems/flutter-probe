package webrun

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func newServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>ok</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// target reads the websocket address and the token out of the page URL the way the agent does.
func target(t *testing.T, s *Server) (wsURL, token string) {
	t.Helper()
	u, err := url.Parse(s.PageURL())
	if err != nil {
		t.Fatal(err)
	}
	q, err := url.ParseQuery(u.Fragment)
	if err != nil {
		t.Fatal(err)
	}
	return q.Get("probe_ws"), q.Get("probe_token")
}

// dial opens a websocket as the page would and returns the HTTP status of the answer (101 when it connected).
func dial(t *testing.T, wsURL, token, origin string, setOrigin bool) (*websocket.Conn, int) {
	t.Helper()
	h := http.Header{}
	if setOrigin {
		h.Set("Origin", origin)
	}
	u := wsURL
	if token != "" {
		u += "?token=" + url.QueryEscape(token)
	}
	c, resp, err := websocket.DefaultDialer.Dial(u, h)
	if err != nil {
		if resp == nil {
			t.Fatalf("dial: %v", err)
		}
		return nil, resp.StatusCode
	}
	return c, resp.StatusCode
}

func closeIf(c *websocket.Conn) {
	if c != nil {
		c.Close()
	}
}

func portOf(s *Server) string { return strings.Split(s.Addr(), ":")[1] }

func TestListensOnLoopbackOnly(t *testing.T) {
	s := newServer(t)
	ta, ok := s.ln.Addr().(*net.TCPAddr)
	if !ok || !ta.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("listener %q, want 127.0.0.1 only", s.ln.Addr())
	}
	// every other IPv4 address of this machine must refuse the port
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ip, _, err := net.ParseCIDR(a.String())
		if err != nil || ip.IsLoopback() || ip.To4() == nil {
			continue
		}
		c, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), portOf(s)), time.Second)
		if err == nil {
			c.Close()
			t.Fatalf("the server answers on %s", ip)
		}
	}
}

func TestPageURLShape(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	u, _ := url.Parse(wsURL)
	if u.Scheme != "ws" || u.Host != s.Addr() || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/probe-web/") {
		t.Fatalf("target %q", wsURL)
	}
	if len(token) < 32 {
		t.Fatalf("token too short: %d", len(token))
	}
	s2 := newServer(t)
	w2, t2 := target(t, s2)
	if w2 == wsURL || t2 == token {
		t.Fatal("two servers share a path or a token")
	}
}

func TestGoodConnectionBecomesAClient(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	c, code := dial(t, wsURL, token, s.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", code)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, err := s.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if !cl.Connected() {
		t.Fatal("client not connected")
	}
}

func TestOriginChecks(t *testing.T) {
	cases := map[string]func(s *Server) (origin string, set bool){
		"missing":          func(*Server) (string, bool) { return "", false },
		"empty":            func(*Server) (string, bool) { return "", true },
		"null":             func(*Server) (string, bool) { return "null", true },
		"localhost name":   func(s *Server) (string, bool) { return "http://localhost:" + portOf(s), true },
		"another port":     func(*Server) (string, bool) { return "http://127.0.0.1:1", true },
		"another host":     func(*Server) (string, bool) { return "http://example.com", true },
		"https same host":  func(s *Server) (string, bool) { return "https://" + s.Addr(), true },
		"trailing slash":   func(s *Server) (string, bool) { return s.origin + "/", true },
		"uppercase scheme": func(s *Server) (string, bool) { return "HTTP://" + s.Addr(), true },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			wsURL, token := target(t, s)
			origin, set := mk(s)
			c, code := dial(t, wsURL, token, origin, set)
			closeIf(c)
			if code != http.StatusForbidden {
				t.Fatalf("status %d, want 403", code)
			}
			// fail closed: the token is burned and the run ends with the error
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := s.Wait(ctx); err != ErrOriginRefused {
				t.Fatalf("Wait: %v, want ErrOriginRefused", err)
			}
			c2, code2 := dial(t, wsURL, token, s.origin, true)
			closeIf(c2)
			if code2 != http.StatusUnauthorized {
				t.Fatalf("after a wrong Origin the right one got %d, want 401", code2)
			}
		})
	}
}

func TestTokenChecks(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	other := newServer(t)
	_, otherToken := target(t, other)
	bad := map[string]string{
		"missing":         "",
		"wrong":           differentFirst(token) + token[1:],
		"prefix":          token[:len(token)-1],
		"longer":          token + "a",
		"another session": otherToken,
	}
	for name, tok := range bad {
		c, code := dial(t, wsURL, tok, s.origin, true)
		closeIf(c)
		if code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, want 401", name, code)
		}
	}
	// a wrong token spends nothing: the right one still works
	c, code := dial(t, wsURL, token, s.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("right token after wrong ones: %d", code)
	}
	c.Close()
}

func TestTokenIsSingleUse(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	first, code := dial(t, wsURL, token, s.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("first: %d", code)
	}
	defer first.Close()
	for _, origin := range []string{s.origin, "http://example.com"} {
		c, code := dial(t, wsURL, token, origin, true)
		closeIf(c)
		if code != http.StatusUnauthorized {
			t.Fatalf("second use with origin %q: %d, want 401", origin, code)
		}
	}
	// the first connection is untouched
	if err := first.WriteMessage(websocket.TextMessage, []byte("hi")); err != nil {
		t.Fatalf("first connection broken: %v", err)
	}
}

func TestNoReconnectAfterClose(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	c, _ := dial(t, wsURL, token, s.origin, true)
	c.Close()
	c2, code := dial(t, wsURL, token, s.origin, true)
	closeIf(c2)
	if code != http.StatusUnauthorized {
		t.Fatalf("reconnect: %d, want 401", code)
	}
}

func TestHostHeader(t *testing.T) {
	s := newServer(t)
	for _, host := range []string{"localhost:" + portOf(s), "evil.example", "127.0.0.1", "127.0.0.1:1", "[::1]:" + portOf(s)} {
		req, _ := http.NewRequest(http.MethodGet, "http://"+s.Addr()+"/", nil)
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMisdirectedRequest {
			t.Fatalf("host %q: %d, want 421", host, resp.StatusCode)
		}
	}
	// the websocket endpoint is guarded too (right token, right Origin, wrong Host)
	wsURL, token := target(t, s)
	u, _ := url.Parse(wsURL)
	d := websocket.Dialer{NetDialContext: func(ctx context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, s.Addr())
	}}
	u.Host = "localhost:" + portOf(s)
	c, resp, err := d.Dial(u.String()+"?token="+token, http.Header{"Origin": {s.origin}})
	if err == nil {
		c.Close()
		t.Fatal("connected under another host name")
	}
	if resp == nil || resp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("answer %v", resp)
	}
}

func TestStaticFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "build")
	_ = os.MkdirAll(filepath.Join(dir, "sub"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("INDEX"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "sub", "a.js"), []byte("A"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "secret.txt"), []byte("SECRET"), 0o600)
	if err := os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(dir, "link.txt")); err != nil {
		t.Skip("no symlinks here")
	}
	s, err := Start(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	get := func(method, p string) (int, string) {
		req, _ := http.NewRequest(method, "http://"+s.Addr()+p, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b := make([]byte, 64)
		n, _ := resp.Body.Read(b)
		return resp.StatusCode, string(b[:n])
	}
	if c, b := get("GET", "/"); c != 200 || b != "INDEX" {
		t.Fatalf("/: %d %q", c, b)
	}
	if c, b := get("GET", "/sub/a.js"); c != 200 || b != "A" {
		t.Fatalf("a.js: %d %q", c, b)
	}
	if c, b := get("HEAD", "/sub/a.js"); c != 200 || b != "" {
		t.Fatalf("HEAD: %d %q", c, b)
	}
	for _, p := range []string{"/sub/", "/sub", "/../secret.txt", "/%2e%2e/secret.txt", "/sub/../../secret.txt", "/link.txt", "/missing", "/%2e%2e%2fsecret.txt", "/sub/%5c..%5c..%5csecret.txt"} {
		c, b := get("GET", p)
		if c == 200 || strings.Contains(b, "SECRET") {
			t.Fatalf("%s served: %d %q", p, c, b)
		}
	}
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		if c, _ := get(m, "/"); c != http.StatusMethodNotAllowed {
			t.Fatalf("%s: %d, want 405", m, c)
		}
	}
	if _, err := Start(filepath.Join(dir, "index.html")); err == nil {
		t.Fatal("a file is not a web dir")
	}
	if _, err := Start(filepath.Join(root, "nope")); err == nil {
		t.Fatal("a missing dir is not a web dir")
	}
}

func TestWaitEndsWithContext(t *testing.T) {
	s := newServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.Wait(ctx); err == nil {
		t.Fatal("Wait returned no error")
	}
}

func TestTokenIsInNoStringTheServerReturns(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	c, _ := dial(t, wsURL, token, s.origin, true)
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, err := s.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if strings.Contains(s.Addr(), token) || strings.Contains(cl.Addr(), token) {
		t.Fatal("an address holds the token")
	}
	if strings.Contains(ErrOriginRefused.Error(), token) {
		t.Fatal("the error holds the token")
	}
}

func TestClientFromConnTalksJSONRPC(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	page, code := dial(t, wsURL, token, s.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", code)
	}
	defer page.Close()
	// the page answers every request with ok
	go func() {
		for {
			_, msg, err := page.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal(msg, &req) != nil || len(req.ID) == 0 {
				continue
			}
			_ = page.WriteMessage(websocket.TextMessage, []byte(`{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"ok":true}}`))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, err := s.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if err := cl.Ping(ctx); err != nil {
		t.Fatalf("ping through the accepted connection: %v", err)
	}
}

// pageSeesClose reports whether the page side of a connection learns of a close quickly (well before any read deadline).
func pageSeesClose(c *websocket.Conn) bool {
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err := c.ReadMessage()
	return err != nil && !strings.Contains(err.Error(), "i/o timeout")
}

func TestCloseClosesAConnectionNobodyTook(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	page, code := dial(t, wsURL, token, s.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", code)
	}
	defer page.Close()
	// Wait is never called: the connection sits in the server
	s.Close()
	if !pageSeesClose(page) {
		t.Fatal("the page connection is still open after Close")
	}
}

func TestCloseAfterWaitEndedWithItsContext(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.Wait(ctx); err == nil {
		t.Fatal("Wait should have timed out")
	}
	page, _ := dial(t, wsURL, token, s.origin, true) // the page comes after Wait gave up
	defer page.Close()
	s.Close()
	if !pageSeesClose(page) {
		t.Fatal("the page connection is still open after Close")
	}
}

func TestUpgradeCompletingAfterCloseIsClosedAtOnce(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	// stop the listener side the way Close does, but keep the handler reachable: the handler sees closed and must not keep the connection
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	page, code := dial(t, wsURL, token, s.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", code)
	}
	defer page.Close()
	if !pageSeesClose(page) {
		t.Fatal("a connection that completed after Close stays open")
	}
}

func TestCloseLeavesAConnectionWaitTook(t *testing.T) {
	s := newServer(t)
	wsURL, token := target(t, s)
	page, _ := dial(t, wsURL, token, s.origin, true)
	defer page.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, err := s.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	s.Close()
	if !cl.Connected() {
		t.Fatal("Close ended the Client that Wait returned")
	}
}

// differentFirst is a first character that is not the token's own (a fixed "x" equals it once in 64 runs).
func differentFirst(token string) string {
	if token[0] == 'A' {
		return "B"
	}
	return "A"
}

// The hand-over slot holds one connection and the token allows one upgrade. If the slot is ever full anyway, the new connection is
// closed and the one in the slot stays (fail closed, no block under the lock). The slot is filled by hand to reach that branch.
func TestFullSlotClosesTheNewConnection(t *testing.T) {
	other := newServer(t)
	oWS, oToken := target(t, other)
	held, code := dial(t, oWS, oToken, other.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", code)
	}
	defer held.Close()

	s := newServer(t)
	s.conn <- held // a connection already in the slot
	wsURL, token := target(t, s)
	page, code := dial(t, wsURL, token, s.origin, true)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", code)
	}
	defer page.Close()
	if !pageSeesClose(page) {
		t.Fatal("the connection that found the slot full stays open")
	}
	select {
	case got := <-s.conn:
		if got != held {
			t.Fatal("the slot lost the connection it held")
		}
		s.conn <- got
	default:
		t.Fatal("the slot was emptied")
	}
}
