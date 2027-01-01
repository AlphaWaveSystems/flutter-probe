package mcp

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var probeVersionLine = regexp.MustCompile(`^probe version ([A-Za-z0-9][A-Za-z0-9.+-]{0,63})$`)

// cliVersionNotice is checked once per server. Restart the server after replacing the CLI.
func (s *Server) cliVersionNotice(bin string) string {
	root := s.root()
	root.versionOnce.Do(func() {
		root.versionPath = bin
		root.versionNotice = probeVersionNotice(context.Background(), bin, Version)
	})
	if root.versionPath != bin {
		return probeVersionNotice(context.Background(), bin, Version)
	}
	return root.versionNotice
}

// probeVersionNotice reports a mismatch without putting subprocess output into the protocol.
// The check is advisory: an absent or unreadable CLI is still handled by the tool that needs it.
func probeVersionNotice(ctx context.Context, bin, serverVersion string) string {
	if _, err := exec.LookPath(bin); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version")
	cmd.WaitDelay = time.Second
	// The MCP HTTP token must never be given to a child process, including this check.
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if !strings.EqualFold(key, TokenEnv) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	var out versionOutput
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil || out.truncated {
		return fmt.Sprintf("Warning: could not verify the version of the probe CLI at %q against MCP version %q.", bin, serverVersion)
	}
	m := probeVersionLine.FindStringSubmatch(strings.TrimSpace(out.text))
	if m == nil {
		return fmt.Sprintf("Warning: could not verify the version of the probe CLI at %q against MCP version %q.", bin, serverVersion)
	}
	if strings.TrimPrefix(m[1], "v") == strings.TrimPrefix(serverVersion, "v") {
		return ""
	}
	return fmt.Sprintf("Warning: probe MCP version %q resolves CLI %q at %q. Install matching versions; tools may otherwise behave differently.", serverVersion, m[1], bin)
}

// versionOutput bounds memory even if a broken executable writes indefinitely.
type versionOutput struct {
	text      string
	truncated bool
}

func (o *versionOutput) Write(p []byte) (int, error) {
	n := len(p)
	const maxVersionOutput = 1024
	remaining := maxVersionOutput - len(o.text)
	if len(p) > remaining {
		o.truncated = true
		p = p[:remaining]
	}
	o.text += string(p)
	return n, nil
}
