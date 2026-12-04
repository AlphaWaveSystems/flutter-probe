package mcp

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProbeBinNextTo(t *testing.T) {
	name := "probe"
	if runtime.GOOS == "windows" {
		name = "probe.exe"
	}
	withCLI := t.TempDir()
	if err := os.WriteFile(filepath.Join(withCLI, name), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	withoutCLI := t.TempDir()
	dirNamedProbe := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirNamedProbe, name), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		exe  func() (string, error)
		want string
	}{
		{"cli next to probe-mcp", func() (string, error) { return filepath.Join(withCLI, "probe-mcp"), nil }, filepath.Join(withCLI, name)},
		{"no cli next to it", func() (string, error) { return filepath.Join(withoutCLI, "probe-mcp"), nil }, ""},
		{"a directory is not the cli", func() (string, error) { return filepath.Join(dirNamedProbe, "probe-mcp"), nil }, ""},
		{"executable unknown", func() (string, error) { return "", errors.New("unknown") }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := probeBinNextTo(tt.exe)
			if tt.want != "" {
				// macOS temp dirs are symlinks; compare resolved paths.
				w, _ := filepath.EvalSymlinks(tt.want)
				g, _ := filepath.EvalSymlinks(got)
				if g != w {
					t.Fatalf("got %q, want %q", got, tt.want)
				}
				return
			}
			if got != "" {
				t.Fatalf("got %q, want none", got)
			}
		})
	}
}

func TestTextRespExplainsMissingProbeCLI(t *testing.T) {
	_, lookErr := exec.LookPath("probe-definitely-not-installed-xyz")
	if !errors.Is(lookErr, exec.ErrNotFound) {
		t.Fatalf("setup: %v", lookErr)
	}
	tests := []struct {
		name     string
		err      error
		wantHint bool
	}{
		{"probe not found", lookErr, true},
		{"other failure", errors.New("exit status 1"), false},
		{"no error", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := textResp(1, "out", tt.err)
			content := resp.Result.(map[string]any)["content"].([]map[string]any)
			text := content[0]["text"].(string)
			if got := strings.Contains(text, "next to probe-mcp"); got != tt.wantHint {
				t.Fatalf("hint present = %v, want %v: %q", got, tt.wantHint, text)
			}
		})
	}
}

func TestBuildMCPBRequiresProbeCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	bin := filepath.Join(t.TempDir(), "probe-mcp-linux-amd64")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	script, _ := filepath.Abs("../../scripts/build-mcpb.sh")
	cmd := exec.Command(bash, script, bin, "linux", "0.0.0", t.TempDir())
	cmd.Env = append(os.Environ(), "MCPB_ALLOW_NO_CLI=")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "probe CLI binary is required") {
		t.Fatalf("expected refusal without the CLI, got err=%v out=%q", err, out)
	}
}
