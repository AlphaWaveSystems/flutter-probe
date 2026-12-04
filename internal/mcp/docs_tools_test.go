package mcp

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The tool tables in mcp.md and the README are generated from tools/list, so they cannot drift from the server.
// Regenerate them after adding, renaming or rewording a tool with:
//
//	UPDATE_MCP_DOCS=1 go test ./internal/mcp -run TestGeneratedToolTablesUpToDate
//
// The server has no free or premium split of its tools (every tool of probe-mcp is served the same way), so the
// tables have no tier column. Add one here if the server ever gains a tier.

const (
	toolsTableStart = "<!-- tools-table:start (generated from tools/list; run UPDATE_MCP_DOCS=1 go test ./internal/mcp -run TestGeneratedToolTablesUpToDate) -->"
	toolsTableEnd   = "<!-- tools-table:end -->"
)

type listedTool struct{ Name, Description string }

// serverTools returns the tools probe-mcp reports for tools/list, in the order it reports them.
func serverTools(t *testing.T) []listedTool {
	t.Helper()
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	result, _ := resp["result"].(map[string]any)
	raw, _ := result["tools"].([]any)
	var out []listedTool
	for _, r := range raw {
		m, _ := r.(map[string]any)
		name, _ := m["name"].(string)
		desc, _ := m["description"].(string)
		out = append(out, listedTool{name, desc})
	}
	if len(out) == 0 {
		t.Fatal("tools/list returned no tools")
	}
	return out
}

// firstSentence is the description up to its first full stop that ends a sentence (or its first line break).
func firstSentence(desc string) string {
	desc = strings.TrimSpace(desc)
	if i := strings.Index(desc, "\n"); i >= 0 {
		desc = strings.TrimSpace(desc[:i])
	}
	for i := 0; i < len(desc); i++ {
		if desc[i] == '.' && (i+1 == len(desc) || desc[i+1] == ' ') {
			return desc[:i+1]
		}
	}
	return desc
}

// toolsTable renders the generated table: one row per tool, with the first sentence of its description.
func toolsTable(tools []listedTool) string {
	var b strings.Builder
	b.WriteString("| Tool | What it does |\n|---|---|\n")
	for _, tl := range tools {
		s := strings.ReplaceAll(firstSentence(tl.Description), "|", `\|`)
		fmt.Fprintf(&b, "| `%s` | %s |\n", tl.Name, s)
	}
	return b.String()
}

// generatedBlock returns the markers and the table between them, as they must appear in a document.
func generatedBlock(tools []listedTool) string {
	return toolsTableStart + "\n" + toolsTable(tools) + toolsTableEnd
}

// replaceGenerated swaps the text between the markers for the current table. It reports false when the markers are missing.
func replaceGenerated(doc string, tools []listedTool) (string, bool) {
	i := strings.Index(doc, "<!-- tools-table:start")
	j := strings.Index(doc, toolsTableEnd)
	if i < 0 || j < i {
		return "", false
	}
	return doc[:i] + generatedBlock(tools) + doc[j+len(toolsTableEnd):], true
}

func TestGeneratedToolTablesUpToDate(t *testing.T) {
	tools := serverTools(t)
	for _, path := range []string{mcpGuidePath, readmePath} {
		doc := readDoc(t, path)
		want, ok := replaceGenerated(doc, tools)
		if !ok {
			t.Fatalf("%s has no generated tool table between %q and %q", path, "<!-- tools-table:start", toolsTableEnd)
		}
		if os.Getenv("UPDATE_MCP_DOCS") == "1" {
			if want != doc {
				if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			continue
		}
		if want != doc {
			t.Errorf("the tool table in %s is stale against tools/list; regenerate with: UPDATE_MCP_DOCS=1 go test ./internal/mcp -run TestGeneratedToolTablesUpToDate", path)
		}
	}
}

func TestFirstSentence(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"List all things. Returns JSON.", "List all things."},
		{"Read a .probe file.", "Read a .probe file."},
		{"Run tests against the app.\n\nNamed parameters.", "Run tests against the app."},
		{"No full stop here", "No full stop here"},
		{"Edit probe.yaml and the pin. Next.", "Edit probe.yaml and the pin."},
	} {
		if got := firstSentence(c.in); got != c.want {
			t.Errorf("firstSentence(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// listedNames returns the tool names the generated table of a document lists, in order.
func listedNames(doc string) []string {
	i := strings.Index(doc, "<!-- tools-table:start")
	j := strings.Index(doc, toolsTableEnd)
	if i < 0 || j < i {
		return nil
	}
	var names []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\|").FindAllStringSubmatch(doc[i:j], -1) {
		names = append(names, m[1])
	}
	return names
}

// Names a document lists must equal tools/list: none missing, none extra, none twice.
func assertSameNames(t *testing.T, where string, got []string, tools []listedTool) {
	t.Helper()
	want := map[string]bool{}
	for _, tl := range tools {
		want[tl.Name] = true
	}
	seen := map[string]int{}
	for _, n := range got {
		seen[n]++
	}
	var problems []string
	for n := range want {
		if seen[n] == 0 {
			problems = append(problems, "missing: "+n)
		}
	}
	for n, c := range seen {
		if !want[n] {
			problems = append(problems, "not a tool of the server: "+n)
		}
		if c > 1 {
			problems = append(problems, fmt.Sprintf("listed %d times: %s", c, n))
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		t.Errorf("%s does not match tools/list:\n  %s", where, strings.Join(problems, "\n  "))
	}
}

func TestDocsToolNamesMatchServer(t *testing.T) {
	tools := serverTools(t)

	// The generated tables in both documents list exactly the server's tools.
	for _, path := range []string{mcpGuidePath, readmePath} {
		assertSameNames(t, path+" (generated table)", listedNames(readDoc(t, path)), tools)
	}

	// The hand-written category tables of mcp.md list them too: the tool names in the first column of each row,
	// outside any parentheses (those hold parameters), under "What the MCP server exposes".
	guide := readDoc(t, mcpGuidePath)
	body := section(guide, "## What the MCP server exposes")
	if body == "" {
		t.Fatal(`mcp.md has no "## What the MCP server exposes" section`)
	}
	if i := strings.Index(body, "<!-- tools-table:start"); i >= 0 {
		j := strings.Index(body, toolsTableEnd)
		if j < i {
			t.Fatal("unbalanced tools-table markers in mcp.md")
		}
		body = body[:i] + body[j+len(toolsTableEnd):]
	}
	parens := regexp.MustCompile(`\([^)]*\)`)
	ident := regexp.MustCompile("`([a-z][a-z_]*)`")
	var names []string
	heading := regexp.MustCompile(`^### .*\((\d+) tools?\)\s*$`)
	claimed := 0
	current, inGroup := 0, false
	flush := func(h string) {
		if inGroup && current != claimed {
			t.Errorf("mcp.md heading %q says %d tools, its table lists %d", h, claimed, current)
		}
	}
	var lastHeading string
	for _, line := range strings.Split(body, "\n") {
		if m := heading.FindStringSubmatch(line); m != nil {
			flush(lastHeading)
			lastHeading = line
			claimed, _ = strconv.Atoi(m[1])
			current, inGroup = 0, true
			continue
		}
		if strings.HasPrefix(line, "#") {
			flush(lastHeading)
			inGroup = false
			continue
		}
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cell := strings.SplitN(strings.TrimPrefix(line, "|"), "|", 2)[0]
		for _, m := range ident.FindAllStringSubmatch(parens.ReplaceAllString(cell, ""), -1) {
			names = append(names, m[1])
			current++
		}
	}
	flush(lastHeading)
	assertSameNames(t, mcpGuidePath+" (category tables)", names, tools)
}

// The README no longer carries a hand-written tool list beside the generated one: a tool named in a table row's
// first column must be a tool of the server.
func TestReadmeToolRowsAreServerTools(t *testing.T) {
	tools := serverTools(t)
	known := map[string]bool{}
	for _, tl := range tools {
		known[tl.Name] = true
	}
	readme := readDoc(t, readmePath)
	if i := strings.Index(readme, "<!-- tools-table:start"); i >= 0 {
		if j := strings.Index(readme, toolsTableEnd); j > i {
			readme = readme[:i] + readme[j+len(toolsTableEnd):]
		}
	}
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z]+_[a-z_]+)` \\|").FindAllStringSubmatch(readme, -1) {
		if !known[m[1]] {
			t.Errorf("README has a table row for %q, which is not a tool of the server", m[1])
		}
	}
}
