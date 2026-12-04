package mcp

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The install snippets for each MCP client are copied from the client's official page. This test keeps them from
// drifting: every client keeps a table row with its official URL, a section whose snippet names probe-mcp, JSON
// snippets stay valid JSON, and every "N tools" claim in the docs equals the tool count probe-mcp reports.

const (
	mcpGuidePath = "../../website/src/content/docs/tools/mcp.md"
	readmePath   = "../../README.md"
	llmsPath     = "../../website/public/llms.txt"
)

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// clientDocs is the client name as the guide's table writes it, the official page, and the section heading.
var clientDocs = []struct {
	name, url, heading string
}{
	{"Claude Code", "https://code.claude.com/docs/en/mcp", "#### Claude Code"},
	{"Codex", "https://developers.openai.com/codex/mcp", "#### Codex"},
	{"Gemini CLI", "https://geminicli.com/docs/tools/mcp-server/", "#### Gemini CLI"},
	{"GitHub Copilot", "https://docs.github.com/en/copilot/how-tos/provide-context/use-mcp/extend-copilot-chat-with-mcp", "#### GitHub Copilot (VS Code and JetBrains)"},
	{"Cursor", "https://cursor.com/docs/mcp", "### Cursor"},
	{"Windsurf", "https://docs.windsurf.com/plugins/cascade/mcp", "#### Windsurf"},
	{"JetBrains AI Assistant", "https://www.jetbrains.com/help/ai-assistant/mcp.html", "#### JetBrains AI Assistant"},
}

// section returns the text from heading to the next heading of the same or a higher level.
func section(doc, heading string) string {
	i := strings.Index(doc, "\n"+heading+"\n")
	if i < 0 {
		return ""
	}
	rest := doc[i+1+len(heading):]
	level := len(heading) - len(strings.TrimLeft(heading, "#"))
	end := len(rest)
	for _, m := range regexp.MustCompile(`(?m)^(#{1,6}) `).FindAllStringSubmatchIndex(rest, -1) {
		if m[3]-m[2] <= level {
			end = m[0]
			break
		}
	}
	return rest[:end]
}

func TestInstallSnippetsPerClient(t *testing.T) {
	guide := readDoc(t, mcpGuidePath)
	readme := readDoc(t, readmePath)
	llms := readDoc(t, llmsPath)

	table := section(guide, "### Install per client")
	if table == "" {
		t.Fatal(`mcp.md has no "### Install per client" section`)
	}
	for _, c := range clientDocs {
		t.Run(c.name, func(t *testing.T) {
			row := ""
			for _, line := range strings.Split(table, "\n") {
				if strings.HasPrefix(line, "| "+c.name) {
					row = line
				}
			}
			if row == "" {
				t.Fatalf("no table row for %q in mcp.md", c.name)
			}
			if !strings.Contains(row, "("+c.url+")") {
				t.Errorf("row for %q does not link its official page %s: %s", c.name, c.url, row)
			}
			if !strings.Contains(readme, "| "+c.name) || !strings.Contains(readme, "("+c.url+")") {
				t.Errorf("README has no row for %q with %s", c.name, c.url)
			}
			if !strings.Contains(llms, c.name) {
				t.Errorf("llms.txt does not mention %q", c.name)
			}
			body := section(guide, c.heading)
			if body == "" {
				t.Fatalf("mcp.md has no section %q", c.heading)
			}
			if !strings.Contains(body, "probe-mcp") {
				t.Errorf("section %q has no snippet naming probe-mcp", c.heading)
			}
		})
	}
}

// Every fenced json block in the guide's install and HTTP sections must parse.
func TestInstallSnippetsJSONParses(t *testing.T) {
	guide := readDoc(t, mcpGuidePath)
	start := strings.Index(guide, "### Install per client")
	end := strings.Index(guide, "### Security model")
	if start < 0 || end < start {
		t.Fatal("install sections not found in mcp.md")
	}
	blocks := regexp.MustCompile("(?s)```json\n(.*?)```").FindAllStringSubmatch(guide[start:end], -1)
	if len(blocks) < 9 {
		t.Fatalf("found %d json blocks, want at least 9", len(blocks))
	}
	for i, b := range blocks {
		var v map[string]any
		if err := json.Unmarshal([]byte(b[1]), &v); err != nil {
			t.Errorf("json block %d does not parse: %v\n%s", i, err, b[1])
		}
	}
}

// The tool count written in the docs is the count probe-mcp reports.
func TestDocsToolCountMatchesServer(t *testing.T) {
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	result, _ := resp["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	want := len(tools)
	if want == 0 {
		t.Fatal("tools/list returned no tools")
	}
	claim := regexp.MustCompile(`\b(\d+) tools\b`)
	for _, path := range []string{
		readmePath, mcpGuidePath, llmsPath,
		"../../website/src/content/docs/tools/ai-agents.md",
		"../../mcpb/template/manifest.json",
	} {
		doc := readDoc(t, path)
		found := 0
		for _, m := range claim.FindAllStringSubmatch(doc, -1) {
			found++
			n, _ := strconv.Atoi(m[1])
			// Only whole-server totals are checked: the per-category headings in the guide are "(6 tools)" and so on.
			if strings.HasSuffix(path, "mcp.md") && strings.Contains(doc, "("+m[1]+" tools)") {
				continue
			}
			if n != want {
				t.Errorf("%s says %d tools, probe-mcp reports %d", path, n, want)
			}
		}
		if found == 0 {
			t.Errorf("%s has no \"N tools\" claim to check", path)
		}
	}
}
