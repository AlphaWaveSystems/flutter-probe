package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/mcp"
)

const mcpToolsListInput = `{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
	`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"

// serveStdio runs fn with input as os.Stdin and returns what it wrote to os.Stdout. The server
// reads and writes the process's stdio, so the swap is the only way to talk to it in a test.
func serveStdio(t *testing.T, input string, fn func()) string {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()

	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(outR)
		done <- string(b)
	}()
	go func() {
		_, _ = io.WriteString(inW, input)
		_ = inW.Close()
	}()
	fn()
	_ = outW.Close()
	return <-done
}

// toolsList pulls the result of the tools/list reply (id 2) out of the server's stdout.
func toolsList(t *testing.T, stdout string) json.RawMessage {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		var resp struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("not JSON-RPC on stdout: %q: %v", line, err)
		}
		if resp.ID == 2 {
			return resp.Result
		}
	}
	t.Fatalf("no tools/list reply in %q", stdout)
	return nil
}

func runRoot(t *testing.T, args ...string) error {
	t.Helper()
	rootCmd.SetArgs(args)
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	return rootCmd.Execute()
}

// TestMCPCommandsListTheSameTools: `probe mcp`, the deprecated `probe mcp-server` and the server
// that internal/mcp builds (what the standalone probe-mcp runs) answer tools/list with the same bytes.
func TestMCPCommandsListTheSameTools(t *testing.T) {
	t.Setenv("PROBE_PROJECT_DIR", "")
	t.Setenv("PROBE_MCP_HTTP_TOKEN", "")

	direct := toolsList(t, serveStdio(t, mcpToolsListInput, func() {
		if err := mcp.NewServer().Run(); err != nil {
			t.Fatal(err)
		}
	}))
	var parsed struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(direct, &parsed); err != nil || len(parsed.Tools) == 0 {
		t.Fatalf("the reference tools/list is empty or invalid: %v, %s", err, direct)
	}

	for _, name := range []string{"mcp", "mcp-server"} {
		got := toolsList(t, serveStdio(t, mcpToolsListInput, func() {
			if err := runRoot(t, name); err != nil {
				t.Errorf("probe %s: %v", name, err)
			}
		}))
		if !bytes.Equal(got, direct) {
			t.Errorf("probe %s answers a different tools/list than internal/mcp (%d vs %d bytes)", name, len(got), len(direct))
		}
	}
}

// TestMCPCommandOptions: the server's own options reach it untouched (cobra does not parse them),
// a mistyped one is exit code 2 with nothing on stdout, and --help prints on stderr.
func TestMCPCommandOptions(t *testing.T) {
	t.Setenv("PROBE_PROJECT_DIR", "")
	t.Setenv("PROBE_MCP_HTTP_TOKEN", "")
	for _, c := range []struct {
		name string
		args []string
		code int
	}{
		{"mcp unknown option", []string{"mcp", "--htpp", "127.0.0.1:0"}, 2},
		{"mcp-server unknown option", []string{"mcp-server", "--htpp"}, 2},
		{"mcp http without an address", []string{"mcp", "--dangerously-allow-non-loopback"}, 2},
		{"mcp http on a public address", []string{"mcp", "--http", "192.0.2.1:1"}, 1},
		{"mcp help", []string{"mcp", "--help"}, 0},
	} {
		stderr := captureStderr(t)
		var err error
		stdout := serveStdio(t, "", func() { err = runRoot(t, c.args...) })
		out := stderr()
		code := 0
		if err != nil {
			code = ExitCode(err)
		}
		if code != c.code || stdout != "" {
			t.Errorf("%s: exit %d, stdout %q (stderr %q); want exit %d and an empty stdout", c.name, code, stdout, out, c.code)
		}
		if c.code == 0 && !strings.Contains(out, "probe mcp is the FlutterProbe MCP server") {
			t.Errorf("%s: help text missing on stderr: %q", c.name, out)
		}
	}
}

// TestMCPServerIsDeprecatedOnStderrOnly: the old command says so on stderr, never on stdout where
// the JSON-RPC traffic goes, and names the replacement.
func TestMCPServerIsDeprecatedOnStderrOnly(t *testing.T) {
	t.Setenv("PROBE_PROJECT_DIR", "")
	t.Setenv("PROBE_MCP_HTTP_TOKEN", "")
	for _, c := range []struct {
		args       []string
		deprecated bool
	}{{[]string{"mcp-server"}, true}, {[]string{"mcp"}, false}} {
		stderr := captureStderr(t)
		stdout := serveStdio(t, mcpToolsListInput, func() { _ = runRoot(t, c.args...) })
		out := stderr()
		if strings.Contains(stdout, "deprecated") {
			t.Errorf("%v: the notice is on stdout: %q", c.args, stdout)
		}
		if got := strings.Contains(out, "deprecated") && strings.Contains(out, "`probe mcp`"); got != c.deprecated {
			t.Errorf("%v: deprecation notice on stderr = %v, want %v (stderr %q)", c.args, got, c.deprecated, out)
		}
	}
}

// captureStderr redirects os.Stderr and returns a function that restores it and gives what was written.
func captureStderr(t *testing.T) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	return func() string {
		os.Stderr = old
		_ = w.Close()
		return <-done
	}
}
