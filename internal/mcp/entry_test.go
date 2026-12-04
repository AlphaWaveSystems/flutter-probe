package mcp

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestRunArgsLeavesPlainStdioAlone(t *testing.T) {
	// No arguments, or words only, start stdio, as before the HTTP transport existed.
	for _, args := range [][]string{nil, {}, {"http"}, {"serve", "127.0.0.1:1"}, {"-"}, {"ignored"}} {
		var stderr bytes.Buffer
		if code, handled := runArgs("probe-mcp", args, "", &stderr); handled || code != 0 || stderr.Len() != 0 {
			t.Errorf("runArgs(%v) = %d, handled %v, stderr %q: stdio would not start", args, code, handled, stderr.String())
		}
	}
}

// TestRunArgsRefusesUnknownOptions: a mistyped option is an error, not a silent stdio server.
func TestRunArgsRefusesUnknownOptions(t *testing.T) {
	for _, args := range [][]string{{"--htpp", "127.0.0.1:0"}, {"--httpx"}, {"--stdio"}, {"--verbose"}, {"-x"}, {"word", "--htpp"}, {"--http=127.0.0.1:0", "--nope"}} {
		var stderr bytes.Buffer
		code, handled := runArgs("probe-mcp", args, "", &stderr)
		if !handled || code != 2 {
			t.Errorf("runArgs(%v) = %d, handled %v; want exit 2", args, code, handled)
		}
		if out := stderr.String(); !strings.Contains(out, "unknown option") || !strings.Contains(out, "usage: probe-mcp") {
			t.Errorf("runArgs(%v) stderr = %q, want the unknown option and a usage line", args, out)
		}
	}
}

func TestRunArgsRefusals(t *testing.T) {
	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--help"}, 0, "--dangerously-allow-non-loopback"},
		{[]string{"-h"}, 0, "[::1]:7391"},
		{[]string{"--dangerously-allow-non-loopback"}, 2, "--http needs an address"},
		{[]string{"word", "--http", "127.0.0.1:0"}, 2, "--http needs an address"},
		// Addresses from the documentation ranges: no interface has them, so nothing can be opened
		// to the network even if the refusal were missing.
		{[]string{"--http", "192.0.2.1:1"}, 1, "not a loopback address"},
		{[]string{"-http=192.0.2.1:1"}, 1, "not a loopback address"},
		{[]string{"--http=[2001:db8::1]:1"}, 1, "not a loopback address"},
		{[]string{"--http", "example.com:1"}, 1, "must be an IP address or localhost"},
	}
	for _, c := range cases {
		var stderr bytes.Buffer
		code, handled := runArgs("probe-mcp", c.args, "", &stderr)
		if !handled || code != c.code || !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%v: exit %d (handled %v), stderr %q; want exit %d and %q", c.args, code, handled, stderr.String(), c.code, c.want)
		}
	}
}

// TestTakeTokenUnsetsTheVariable: after the start-up read the variable is gone from the process, so
// no child process (probe test, adb) inherits the token, on the stdio path as on the HTTP path.
func TestTakeTokenUnsetsTheVariable(t *testing.T) {
	t.Setenv("PROBE_MCP_HTTP_TOKEN", "value-for-this-test")
	if got := takeToken(); got != "value-for-this-test" {
		t.Errorf("takeToken() = %q", got)
	}
	if v, set := os.LookupEnv("PROBE_MCP_HTTP_TOKEN"); set {
		t.Errorf("the variable is still set (%d characters): a child process would inherit it", len(v))
	}
	for _, kv := range exec.Command("true").Environ() {
		if strings.HasPrefix(kv, "PROBE_MCP_HTTP_TOKEN=") {
			t.Error("a child process would be started with the variable")
		}
	}
	src, err := os.ReadFile("entry.go")
	if err != nil {
		t.Fatal(err)
	}
	// Main takes the token before it looks at the arguments, so the stdio path is covered too.
	take, args := strings.Index(string(src), "token := takeToken()"), strings.Index(string(src), "runArgs(name, args, token, stderr)")
	if take < 0 || args < 0 || take > args {
		t.Error("Main does not take the token before it handles the arguments")
	}
}
