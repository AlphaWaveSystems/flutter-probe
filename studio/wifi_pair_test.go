package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

// The pairing path is tested against an httptest server that plays the agent. ConnectWiFi itself needs a real websocket agent, so its place is
// taken by the connectWiFi seam, which records what it is given and what the keychain held at that moment.

const pairToken = "pairedTokenValue123"

type pairAgent struct {
	srv    *httptest.Server
	host   string
	port   int
	mu     sync.Mutex
	hits   int
	bodies []string
	method string
	ctype  string
}

func newPairAgent(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *pairAgent {
	t.Helper()
	f := &pairAgent{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 1024)
		n, _ := r.Body.Read(buf)
		f.mu.Lock()
		f.hits++
		f.bodies = append(f.bodies, string(buf[:n]))
		f.method = r.Method + " " + r.URL.Path
		f.ctype = r.Header.Get("Content-Type")
		f.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	hostPort := strings.TrimPrefix(f.srv.URL, "http://")
	hst, p, _ := net.SplitHostPort(hostPort)
	f.host = hst
	f.port, _ = strconv.Atoi(p)
	return f
}

func (f *pairAgent) hitCount() int { f.mu.Lock(); defer f.mu.Unlock(); return f.hits }

func tokenAnswer(token string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":` + strconv.Quote(token) + `}`))
	}
}

type pairRig struct {
	a           *App
	connected   []string // tokens the seam was given
	savedAtDial bool     // whether the keychain held a token when the connection was made
}

func newPairRig(t *testing.T) *pairRig {
	t.Helper()
	keyring.MockInit()
	t.Setenv(allowPublicEnv, "")
	r := &pairRig{}
	r.a = &App{ctx: context.Background(), lookupHost: stubResolver(nil)}
	r.a.connectWiFi = func(host string, port int, token string) (ConnectionStatus, error) {
		r.connected = append(r.connected, token)
		saved, _ := r.a.WiFiTokenSaved("Desk phone")
		r.savedAtDial = saved
		return ConnectionStatus{}, nil
	}
	return r
}

func savedToken(t *testing.T, device string) string {
	t.Helper()
	v, err := keychainGetItem(wifiTokenUser(device))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPairWiFiConnectsWithTheTokenAndSavesItOnlyAfterTheConnection(t *testing.T) {
	f := newPairAgent(t, tokenAnswer(pairToken))
	r := newPairRig(t)
	if _, err := r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone"); err != nil {
		t.Fatal(err)
	}
	if len(r.connected) != 1 || r.connected[0] != pairToken {
		t.Fatalf("connected with %v; want the token the phone gave, once", r.connected)
	}
	if r.savedAtDial {
		t.Error("the token was saved before the connection was accepted")
	}
	if got := savedToken(t, "Desk phone"); got != pairToken {
		t.Errorf("saved token %q; want the paired one", got)
	}
	if f.method != "POST /probe/pair" || f.ctype != "application/json" {
		t.Errorf("request was %q with content type %q; want POST /probe/pair as JSON", f.method, f.ctype)
	}
	if len(f.bodies) != 1 || f.bodies[0] != `{"code":"12345678"}` {
		t.Errorf("body %v; want the digits as {\"code\":...}", f.bodies)
	}
}

func TestPairWiFiSavesNothingWhenTheConnectionIsRefused(t *testing.T) {
	f := newPairAgent(t, tokenAnswer(pairToken))
	r := newPairRig(t)
	r.a.connectWiFi = func(host string, port int, token string) (ConnectionStatus, error) {
		return ConnectionStatus{}, errors.New("dial: refused using " + token)
	}
	_, err := r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone")
	if err == nil {
		t.Fatal("a refused connection gave no error")
	}
	if strings.Contains(err.Error(), pairToken) {
		t.Errorf("error repeats the token: %v", err)
	}
	if saved, _ := r.a.WiFiTokenSaved("Desk phone"); saved {
		t.Error("a token was saved although the connection was refused")
	}
}

func TestPairWiFiWithNoDeviceNameSavesNothing(t *testing.T) {
	f := newPairAgent(t, tokenAnswer(pairToken))
	r := newPairRig(t)
	if _, err := r.a.PairWiFi(f.host, f.port, "12345678", "  "); err != nil {
		t.Fatal(err)
	}
	if len(r.connected) != 1 {
		t.Fatal("did not connect")
	}
	if saved, _ := r.a.WiFiTokenSaved("  "); saved {
		t.Error("a token was saved under a blank device name")
	}
}

func TestPairWiFiAcceptsSpacesAndHyphensInTheCode(t *testing.T) {
	for _, code := range []string{"1234 5678", "1234-5678", " 12 34 56 78 ", "1234 - 5678"} {
		f := newPairAgent(t, tokenAnswer(pairToken))
		r := newPairRig(t)
		if _, err := r.a.PairWiFi(f.host, f.port, code, "Desk phone"); err != nil {
			t.Errorf("code %q: %v", code, err)
			continue
		}
		if len(f.bodies) != 1 || f.bodies[0] != `{"code":"12345678"}` {
			t.Errorf("code %q sent %v; want only the digits", code, f.bodies)
		}
	}
}

func TestPairWiFiRefusesACodeThatIsNotEightDigitsBeforeAnyRequest(t *testing.T) {
	f := newPairAgent(t, tokenAnswer(pairToken))
	r := newPairRig(t)
	for _, code := range []string{"", "1234567", "123456789", "1234567a", "abcdefgh", "1234.5678", "\u0661\u0662\u0663\u0664\u0665\u0666\u0667\u0668", "1234\t5678"} {
		_, err := r.a.PairWiFi(f.host, f.port, code, "Desk phone")
		if err == nil || err.Error() != pairCodeText {
			t.Errorf("code %q: err %v; want %q", code, err, pairCodeText)
		}
	}
	if f.hitCount() != 0 || len(r.connected) != 0 {
		t.Errorf("a bad code reached the phone (%d requests) or connected", f.hitCount())
	}
}

func TestPairWiFiGivesOneSentenceForEveryRefusal(t *testing.T) {
	cases := map[string]func(http.ResponseWriter, *http.Request){
		"401": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) },
		"403": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) },
		"404": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"500": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
		"204": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) },
		"401 with a token in the body": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"token":"` + pairToken + `"}`))
		},
	}
	for name, h := range cases {
		f := newPairAgent(t, h)
		r := newPairRig(t)
		_, err := r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone")
		if err == nil || err.Error() != pairRefusedText {
			t.Errorf("%s: err %v; want %q", name, err, pairRefusedText)
		}
		if len(r.connected) != 0 {
			t.Errorf("%s: connected after a refusal", name)
		}
		if saved, _ := r.a.WiFiTokenSaved("Desk phone"); saved {
			t.Errorf("%s: saved a token after a refusal", name)
		}
	}
}

func TestPairWiFiDoesNotFollowARedirect(t *testing.T) {
	target := newPairAgent(t, tokenAnswer(pairToken))
	f := newPairAgent(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.srv.URL+"/probe/pair", http.StatusTemporaryRedirect)
	})
	r := newPairRig(t)
	_, err := r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone")
	if err == nil {
		t.Fatal("a redirect was accepted")
	}
	if target.hitCount() != 0 {
		t.Errorf("the redirect target was asked %d times; want none", target.hitCount())
	}
	if len(r.connected) != 0 {
		t.Error("connected through a redirect")
	}
}

func TestPairWiFiRefusesAnAnswerThatCannotBeUsed(t *testing.T) {
	cases := map[string]string{
		"oversized":      `{"token":"` + strings.Repeat("a", 5000) + `"}`,
		"empty token":    `{"token":""}`,
		"no token":       `{}`,
		"not json":       `token=abc`,
		"token a number": `{"token":12345678}`,
		"non-ascii":      `{"token":"abcdefgh\u00e9\u00e9"}`,
		"with a space":   `{"token":"abcdefgh ijkl"}`,
		"control char":   `{"token":"abcdefgh\u0007ijkl"}`,
		"too long":       `{"token":"` + strings.Repeat("a", 257) + `"}`,
		"padded":         `{"token":"` + pairToken + `","pad":"` + strings.Repeat("a", 5000) + `"}`,
		"blank padded":   `{"token":"` + pairToken + `"}` + strings.Repeat(" ", 5000),
	}
	for name, body := range cases {
		body := body
		f := newPairAgent(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) })
		r := newPairRig(t)
		_, err := r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone")
		if err == nil || err.Error() != pairUnusableText {
			t.Errorf("%s: err %v; want %q", name, err, pairUnusableText)
		}
		if len(r.connected) != 0 {
			t.Errorf("%s: connected with an unusable token", name)
		}
	}
}

func TestPairWiFiTokenLengthLimitIs256PrintableCharacters(t *testing.T) {
	if !validPairToken(strings.Repeat("a", 256)) || validPairToken(strings.Repeat("a", 257)) || validPairToken("") {
		t.Error("the token length limit is not 1 to 256")
	}
	if !validPairToken("~!aZ09") || validPairToken("a b") || validPairToken("a\x7f") {
		t.Error("the printable range is wrong")
	}
	long := strings.Repeat("a", 128)
	f := newPairAgent(t, tokenAnswer(long))
	r := newPairRig(t)
	if _, err := r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone"); err != nil || len(r.connected) != 1 || r.connected[0] != long {
		t.Fatalf("a 128-character token: err %v, connected %d", err, len(r.connected))
	}
}

func TestPairWiFiAppliesTheLocalNetworkRuleAndTheHostRules(t *testing.T) {
	f := newPairAgent(t, tokenAnswer(pairToken))
	r := newPairRig(t)
	for _, host := range []string{"8.8.8.8", "93.184.216.34"} {
		_, err := r.a.PairWiFi(host, 48686, "12345678", "Desk phone")
		if err == nil || !strings.Contains(err.Error(), "not on this machine or a local network") {
			t.Errorf("%s: err %v; want the local-network refusal", host, err)
		}
	}
	for _, c := range []struct {
		host string
		port int
		want string
	}{
		{"", 48686, "enter the phone's IP address"},
		{"http://10.0.0.5", 48686, "must be an address or hostname only"},
		{"10.0.0.5/x", 48686, "must be an address or hostname only"},
		{"10.0.0.5", 0, "port 0 is out of range"},
		{"10.0.0.5", 70000, "port 70000 is out of range"},
	} {
		if _, err := r.a.PairWiFi(c.host, c.port, "12345678", "Desk phone"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("host %q port %d: err %v; want the validation sentence %q", c.host, c.port, err, c.want)
		}
	}
	if f.hitCount() != 0 || len(r.connected) != 0 {
		t.Error("a refused target was contacted")
	}
}

func TestPairWiFiIsRateLimitedLikeTheOtherWiFiEntries(t *testing.T) {
	f := newPairAgent(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	r := newPairRig(t)
	var last error
	for i := 0; i < wifiAttemptsPerMinute+1; i++ {
		_, last = r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone")
	}
	if !errors.Is(last, errWiFiRateLimited) {
		t.Errorf("after %d attempts: %v; want the rate limit", wifiAttemptsPerMinute+1, last)
	}
}

func TestPairWiFiUnreachablePhoneUsesTheUnreachableWording(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close() // nothing listens there now
	r := newPairRig(t)
	_, err = r.a.PairWiFi("127.0.0.1", port, "12345678", "Desk phone")
	if err == nil || !strings.Contains(err.Error(), "could not reach an agent at 127.0.0.1:") || !strings.Contains(err.Error(), "Nothing is listening on that port") {
		t.Fatalf("err %v; want the unreachable wording with its hint", err)
	}
	if strings.Contains(err.Error(), "12345678") {
		t.Error("the error repeats the code")
	}
}

func TestPairWiFiNeverRepeatsTheCodeOrTheTokenInAnError(t *testing.T) {
	const code = "87654321"
	answers := []func(http.ResponseWriter, *http.Request){
		func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) },
		func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"token":"` + pairToken + `\u00e9"}`))
		},
		func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat(pairToken+code, 1000)))
		},
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(code + pairToken))
		},
	}
	for i, h := range answers {
		f := newPairAgent(t, h)
		r := newPairRig(t)
		_, err := r.a.PairWiFi(f.host, f.port, code, "Desk phone")
		if err == nil {
			t.Fatalf("answer %d: no error", i)
		}
		if strings.Contains(err.Error(), code) || strings.Contains(err.Error(), pairToken) {
			t.Errorf("answer %d: error repeats the code or the token: %v", i, err)
		}
	}
	// A bad code is not repeated either.
	if _, err := newPairRig(t).a.PairWiFi("127.0.0.1", 1, "1234x678", "d"); err == nil || strings.Contains(err.Error(), "1234x678") {
		t.Errorf("a refused code is repeated: %v", err)
	}
}

func TestWiFiPairingOpenReadsTheFlagFromTheStatus(t *testing.T) {
	cases := []struct {
		name string
		h    func(http.ResponseWriter, *http.Request)
		want bool
	}{
		{"open", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"agent":"flutter_probe","pairing":true}`))
		}, true},
		{"closed", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"agent":"flutter_probe","pairing":false}`))
		}, false},
		{"absent", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"agent":"flutter_probe"}`)) }, false},
		{"not a bool", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"pairing":"yes"}`)) }, false},
		{"not json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`pairing`)) }, false},
		{"server error", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"pairing":true}`))
		}, false},
		{"oversized", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"pad":"` + strings.Repeat("a", 5000) + `","pairing":true}`))
		}, false},
		{"redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere", http.StatusFound) }, false},
		{"blank padded", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"pairing":true}` + strings.Repeat(" ", 5000)))
		}, false},
	}
	for _, c := range cases {
		f := newPairAgent(t, c.h)
		r := newPairRig(t)
		got, err := r.a.WiFiPairingOpen(f.host, f.port)
		if err != nil || got != c.want {
			t.Errorf("%s: got %v, %v; want %v, nil", c.name, got, err, c.want)
		}
		if f.method != "GET /probe/status" {
			t.Errorf("%s: asked %q; want GET /probe/status", c.name, f.method)
		}
	}
}

func TestWiFiPairingOpenAppliesTheSameTargetRules(t *testing.T) {
	r := newPairRig(t)
	if ok, err := r.a.WiFiPairingOpen("8.8.8.8", 48686); ok || err == nil || !strings.Contains(err.Error(), "not on this machine or a local network") {
		t.Errorf("public host: %v, %v; want false and the local-network refusal", ok, err)
	}
	if ok, err := r.a.WiFiPairingOpen("", 48686); ok || err == nil {
		t.Errorf("empty host: %v, %v; want false and an error", ok, err)
	}
	if ok, err := r.a.WiFiPairingOpen("127.0.0.1", 0); ok || err == nil {
		t.Errorf("port 0: %v, %v; want false and an error", ok, err)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if ok, err := r.a.WiFiPairingOpen("127.0.0.1", port); ok || err != nil {
		t.Errorf("unreachable phone: %v, %v; want false and no error", ok, err)
	}
}

func TestPairWiFiStopsReadingAnEndlessAnswer(t *testing.T) {
	f := newPairAgent(t, func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat("a", 1024))
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	})
	r := newPairRig(t)
	start := time.Now()
	_, err := r.a.PairWiFi(f.host, f.port, "12345678", "Desk phone")
	if err == nil || err.Error() != pairUnusableText {
		t.Fatalf("err %v; want %q", err, pairUnusableText)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("an endless answer was read for %v; want it cut at 4 KiB", d)
	}
	start = time.Now()
	if ok, err := r.a.WiFiPairingOpen(f.host, f.port); ok || err != nil {
		t.Errorf("status: %v, %v; want false, nil", ok, err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("an endless status was read for %v; want it cut at 4 KiB", d)
	}
}

func TestPairClientUsesNoProxyAndFollowsNoRedirect(t *testing.T) {
	// Go reads the proxy variables once per process, so a test cannot set them late: the client itself is checked.
	c := pairClient(time.Second)
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Error("the pairing client may use a proxy from the environment")
	}
	if c.CheckRedirect == nil || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Error("the pairing client follows redirects")
	}
}
