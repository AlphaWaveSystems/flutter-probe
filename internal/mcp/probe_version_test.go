package mcp

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProbeVersionNotice(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell fixture")
	}
	t.Setenv(TokenEnv, "never-send-this-token")
	tests := []struct {
		name, script, server, want string
	}{
		{"matching", `printf 'probe version 0.36.0\n'`, "0.36.0", ""},
		{"v prefix", `printf 'probe version v0.36.0\n'`, "0.36.0", ""},
		{"mismatch", `printf 'probe version 0.35.0\n'`, "0.36.0", `CLI "0.35.0"`},
		{"development build", `printf 'probe version 0.35.0\n'`, "dev", `MCP version "dev"`},
		{"unknown output", `printf 'private-output\n'`, "0.36.0", "could not verify"},
		{"failed command", `exit 1`, "0.36.0", "could not verify"},
		{"token withheld", `if [ -n "${PROBE_MCP_HTTP_TOKEN+x}" ]; then exit 1; fi; printf 'probe version 0.36.0\n'`, "0.36.0", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "probe with spaces")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+tc.script+"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			got := probeVersionNotice(context.Background(), bin, tc.server)
			if tc.want == "" && got != "" || tc.want != "" && (!strings.Contains(got, tc.want) || !strings.Contains(got, bin)) {
				t.Fatalf("notice = %q, want %q", got, tc.want)
			}
			if strings.Contains(got, "private-output") || strings.Contains(got, "never-send-this-token") {
				t.Fatalf("notice exposed subprocess output: %q", got)
			}
		})
	}
}

func TestVersionNoticeIsSentToMCPClients(t *testing.T) {
	s := NewServer()
	s.versionOnce.Do(func() { s.versionNotice = "Warning: test version mismatch"; s.versionPath = probeBin() })
	response := s.handle(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"lint","arguments":{"paths":"missing.probe"}}}`)
	content := response.Result.(map[string]any)["content"].([]map[string]any)
	if len(content) < 2 || content[len(content)-1]["text"] != s.versionNotice {
		t.Fatalf("tool call omitted the version warning: %#v", content)
	}
	response = s.handle(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_files","arguments":{"path":"missing.probe"}}}`)
	content = response.Result.(map[string]any)["content"].([]map[string]any)
	if len(content) != 1 {
		t.Fatalf("in-process tool should not report a CLI version: %#v", content)
	}
}

func TestToolWarnsAboutTheActualFallbackCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell fixture")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "probe")
	script := "#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$PROBE_VERSION_TEST_LOG\"\nif [ \"$1\" = version ]; then printf 'probe version 0.35.0\\n'; else printf 'lint output\\n'; fi\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("PROBE_VERSION_TEST_LOG", log)
	old := Version
	Version = "0.36.0"
	defer func() { Version = old }()
	s := NewServer()
	for range 2 {
		resp := s.handle(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"lint","arguments":{"paths":"test.probe"}}}`)
		content := resp.Result.(map[string]any)["content"].([]map[string]any)
		if len(content) != 2 || !strings.Contains(content[1]["text"].(string), bin) || !strings.Contains(content[1]["text"].(string), "0.35.0") {
			t.Fatalf("expected mismatch warning naming the invoked CLI: %#v", content)
		}
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(b), "version\n"); got != 1 {
		t.Fatalf("version calls = %d, want 1: %s", got, b)
	}
}
