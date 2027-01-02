package runner

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// TestReconnectWithTokenSaysWhyItFailed: a restart whose reconnect ran out of time gives the last dial's error (#823). "Nothing listens" and "the agent
// refused the token" have different causes, and the message named neither.
func TestReconnectWithTokenSaysWhyItFailed(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	t.Cleanup(refusing.Close) // after the parallel cases
	u, err := url.Parse(refusing.URL)
	if err != nil {
		t.Fatal(err)
	}
	refusingPort, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	// a port that was free a moment ago: nothing listens on it
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := l.Addr().(*net.TCPAddr).Port
	l.Close()

	for _, tc := range []struct {
		name     string
		port     int
		useHTTP  bool
		want     []string
		rejected bool
	}{
		{"websocket, nothing listens", closedPort, false, []string{"agent not reachable within 50ms: ", "connection refused"}, false},
		{"http, nothing listens", closedPort, true, []string{"agent not reachable within 50ms: ", "connection refused"}, false},
		{"websocket, the token is refused", refusingPort, false, []string{"an agent answers, but it refused the token for 50ms: ", "HTTP 401"}, true},
		{"http, the token is refused", refusingPort, true, []string{"agent not reachable within 50ms: ", "status 401"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dc := reconnectTestContext(tc.port, tc.useHTTP)
			dc.DialTimeout, dc.TokenReadTimeout = 50*time.Millisecond, 50*time.Millisecond
			_, err := dc.ReconnectWithToken(context.Background(), token)
			if err == nil {
				t.Fatal("ReconnectWithToken succeeded; want an error")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error = %q; want it to contain %q", err, w)
				}
			}
			if strings.Contains(err.Error(), token) {
				t.Errorf("the error shows the token: %q", err)
			}
			var rejected *probelink.TokenRejectedError
			if errors.As(err, &rejected) != tc.rejected {
				t.Errorf("errors.As TokenRejectedError = %v; want %v (%v)", !tc.rejected, tc.rejected, err)
			}
		})
	}
}
