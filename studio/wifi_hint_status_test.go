package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

const (
	tokenHint   = "refused the token"
	nothingHint = "Nothing is listening"
	lateHint    = "did not answer in time"
)

// The hint is chosen from the failure, not from the digits or the words of the address: a port such as 40389 or a host called phone403.local is not an HTTP
// status, and a host called refused.example did not refuse anything.
func TestWiFiHintIsNotChosenFromTheAddress(t *testing.T) {
	for _, c := range []struct {
		name string
		host string
		port int
		err  string
		want string
		not  []string // sentences the hint must not hold, besides the token hint
	}{
		{"closed port 40389", "127.0.0.1", 40389, "dial tcp 127.0.0.1:40389: connect: connection refused", nothingHint, nil},
		{"closed port 40189", "127.0.0.1", 40189, "dial tcp 127.0.0.1:40189: connect: connection refused", nothingHint, nil},
		{"closed port 44031", "127.0.0.1", 44031, "dial tcp 127.0.0.1:44031: connect: connection refused", nothingHint, nil},
		{"the URL of the dial holds the port", "10.0.0.5", 40389, "probelink: dial ws://10.0.0.5:40389/probe?token=***: dial tcp 10.0.0.5:40389: connect: connection refused", nothingHint, nil},
		{"a host with 403 in its name", "phone403.local", 48686, "probelink: dial ws://phone403.local:48686/probe?token=***: dial tcp: lookup phone403.local: connection refused", nothingHint, nil},
		{"an IPv6 host with 403 in it", "[fe80::403:1]", 48686, "dial tcp [fe80::403:1]:48686: connect: connection refused", nothingHint, nil},
		{"a timeout on port 40389", "10.0.0.5", 40389, "dial tcp 10.0.0.5:40389: i/o timeout", lateHint, nil},
		{"a host called refused.example that timed out", "refused.example", 48686, "dial tcp refused.example:48686: i/o timeout", lateHint, nil},
		{"a host called timeout.example that refused", "timeout.example", 48686, "dial tcp timeout.example:48686: connect: connection refused", nothingHint, nil},
		{"a failure that says nothing about the cause", "10.0.0.5", 40389, "dial tcp 10.0.0.5:40389: something odd", "Check:", nil},
		// a failed name lookup names the host alone, with no port
		{"a name lookup of refused.example that timed out", "refused.example", 48686, "dial tcp: lookup refused.example on 10.0.0.1:53: i/o timeout", lateHint, nil},
		{"a name lookup of refused.example with no such host", "refused.example", 48686, "dial tcp: lookup refused.example on 10.0.0.1:53: no such host", "Check:", []string{nothingHint, lateHint}},
		{"a name lookup of timeout.example with no such host", "timeout.example", 48686, "dial tcp: lookup timeout.example: no such host", "Check:", []string{nothingHint, lateHint}},
		{"a name lookup of a one-letter host with no such host", "r", 48686, "dial tcp: lookup r on 10.0.0.1:53: no such host", "Check:", []string{nothingHint, lateHint}},
		{"a name lookup of the host tcp", "tcp", 48686, "dial tcp: lookup tcp: no such host", "Check:", []string{nothingHint, lateHint}},
		{"a name lookup of the host dial that timed out", "dial", 48686, "dial tcp: lookup dial on 10.0.0.1:53: i/o timeout", lateHint, nil},
		// a host that is a word of the message is not taken out of the message
		{"a one-letter host and a real refusal", "r", 48686, "dial tcp r:48686: connect: connection refused", nothingHint, nil},
		{"a one-letter host and a refusal that does not name it", "r", 48686, "dial tcp 10.0.0.5:48686: connect: connection refused", nothingHint, nil},
		{"the host tcp and a real refusal", "tcp", 48686, "dial tcp tcp:48686: connect: connection refused", nothingHint, nil},
		{"the host refused and a real refusal", "refused", 48686, "dial tcp refused:48686: connect: connection refused", nothingHint, nil},
		{"the host timeout and a real timeout", "timeout", 48686, "dial tcp timeout:48686: i/o timeout", lateHint, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := wifiHint(c.host, c.port, errString(c.err))
			if !strings.Contains(got, c.want) {
				t.Errorf("hint for %q lacks %q:\n%s", c.err, c.want, got)
			}
			for _, not := range append([]string{tokenHint}, c.not...) {
				if strings.Contains(got, not) {
					t.Errorf("hint for %q holds %q:\n%s", c.err, not, got)
				}
			}
		})
	}
}

// The agent's own refusal (HTTP 401 or 403, the type the dial returns) is the token hint, whatever the address or the rest of the message says.
func TestWiFiHintForARefusedToken(t *testing.T) {
	for _, c := range []struct {
		name string
		host string
		port int
		why  string
	}{
		{"401", "10.0.0.5", 48686, "websocket: bad handshake"},
		{"403", "10.0.0.5", 48686, "websocket: bad handshake"},
		{"an address with refused in it", "refused.example", 48686, "websocket: bad handshake"},
		{"a message that says refused", "10.0.0.5", 48686, "connection refused"},
		{"a message that says timeout", "10.0.0.5", 48686, "i/o timeout"},
	} {
		t.Run(c.name, func(t *testing.T) {
			status := 401
			if c.name == "403" {
				status = 403
			}
			rejected := &probelink.TokenRejectedError{Status: status, URL: fmt.Sprintf("ws://%s:%d/probe?token=***", c.host, c.port), Err: errors.New(c.why)}
			for _, err := range []error{rejected, fmt.Errorf("dial: %w", rejected)} {
				got := wifiHint(c.host, c.port, err)
				if !strings.Contains(got, tokenHint) || !strings.Contains(got, "PROBE_TOKEN=") {
					t.Errorf("hint for %v lacks the token hint:\n%s", err, got)
				}
			}
		})
	}
}

// A real agent answer, through the whole path: a server that refuses the handshake with 401 or 403 gives the token hint, and a closed port does not.
func TestTestWiFiTellsARefusedTokenFromAClosedPort(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
			defer srv.Close()
			host, portText, err := net.SplitHostPort(srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			var port int
			fmt.Sscan(portText, &port)
			a := &App{ctx: context.Background()}
			_, err = a.TestWiFi(host, port, goodToken)
			if err == nil || !strings.Contains(err.Error(), tokenHint) || strings.Contains(err.Error(), nothingHint) {
				t.Fatalf("err = %v, want the token hint", err)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", status)) {
				t.Errorf("err = %v, want the status in the message as before", err)
			}
		})
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	a := &App{ctx: context.Background()}
	if _, err := a.TestWiFi("127.0.0.1", port, goodToken); err == nil || !strings.Contains(err.Error(), nothingHint) || strings.Contains(err.Error(), tokenHint) {
		t.Fatalf("err = %v, want the closed-port hint", err)
	}
}
