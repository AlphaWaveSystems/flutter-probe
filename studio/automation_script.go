package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// agentScriptDir is the folder, inside the first folder automation may use, that holds the scripts an MCP client sent with run_script.
// A script is run as a file, through the same path as run_file, so Studio shows its steps like any other run.
const agentScriptDir = ".probe-agent"

// maxAgentScriptBytes bounds one inline script: a run is a handful of steps, not a document.
const maxAgentScriptBytes = 64 << 10

// agentScriptSource turns what a client sent into a runnable file text. A script with no test block (bare steps, as session_step takes
// them) is wrapped in a test named "agent script"; one that has a test block is used as sent. The text is parsed with the strict parser
// so a script with a mistake is refused here, with the parser's message, and never written.
func agentScriptSource(script string) (string, error) {
	if strings.TrimSpace(script) == "" {
		return "", fmt.Errorf("run_script needs {\"script\": ...} with at least one step")
	}
	if len(script) > maxAgentScriptBytes {
		return "", fmt.Errorf("the script is %d bytes; the most run_script takes is %d", len(script), maxAgentScriptBytes)
	}
	src := strings.ReplaceAll(script, "\r\n", "\n")
	if !hasTestBlock(src) {
		var b strings.Builder
		b.WriteString("test \"agent script\"\n")
		for _, line := range strings.Split(strings.TrimRight(src, "\n"), "\n") {
			if strings.TrimSpace(line) == "" {
				b.WriteString("\n")
				continue
			}
			b.WriteString("  " + strings.TrimSpace(line) + "\n")
		}
		src = b.String()
	} else if !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	prog, err := parser.ParseFile(src)
	if err != nil {
		return "", fmt.Errorf("the script does not parse: %w", err)
	}
	if prog == nil || len(prog.Tests) == 0 {
		return "", fmt.Errorf("the script has no test to run")
	}
	return src, nil
}

// hasTestBlock says whether a line of src opens a test.
func hasTestBlock(src string) bool {
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(line, "test ") || strings.HasPrefix(line, "test\t") {
			return true
		}
	}
	return false
}

// writeAgentScript saves a script under the first automation root, in a file named after the hash of its text (the same script is the same
// file, a different one never overwrites a run that is still reading its own), and returns the real path to run. The path is checked against
// the roots like every path automation touches.
func writeAgentScript(roots []string, script string) (string, error) {
	src, err := agentScriptSource(script)
	if err != nil {
		return "", err
	}
	if len(roots) == 0 {
		return "", fmt.Errorf("no folder is open to automation: open a workspace in Studio, or set PROBE_STUDIO_WORKSPACE or PROBE_STUDIO_AUTOMATION_ROOTS")
	}
	sum := sha256.Sum256([]byte(src))
	name := "agent-" + hex.EncodeToString(sum[:])[:12] + ".probe"
	dir := filepath.Join(roots[0], agentScriptDir)
	path := filepath.Join(dir, name)
	if _, err := resolveInRoots(roots, path, true); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("cannot create %s: %w", dir, err)
	}
	if real, err := probeFileWithinRoots(roots, path); err == nil {
		if existing, rerr := os.ReadFile(real); rerr == nil && string(existing) == src {
			return real, nil // the same script, already saved
		}
	}
	if err := replaceFileAtomically(path, []byte(src), "agent-*.tmp"); err != nil {
		return "", fmt.Errorf("cannot save the script: %w", err)
	}
	return probeFileWithinRoots(roots, path)
}
