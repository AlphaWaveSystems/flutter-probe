package mcp

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
)

// cheatSheetMD is the ProbeScript cheat sheet the cheat_sheet tool returns.
// It is generated from website/src/content/docs/probescript/grammar.md by
// buildCheatSheet and committed as cheat_sheet.md; TestCheatSheetUpToDate fails
// when the two differ, so the sheet cannot drift from the grammar. Regenerate
// with: UPDATE_CHEAT_SHEET=1 go test ./internal/mcp -run TestCheatSheetUpToDate
//
//go:embed cheat_sheet.md
var cheatSheetMD string

// serverInstructions is sent in the MCP initialize response (`instructions`)
// so a client can show it to the model once, before any tool description.
const serverInstructions = `FlutterProbe drives and tests Flutter apps on iOS simulators, Android emulators and physical devices with ProbeScript, a plain-English test language.

Start here:
1. Call cheat_sheet once for the ProbeScript syntax (every step form, with a runnable example). Pass section to get one part, for example section="Tap".
2. Call doctor if anything looks wrong, then list_devices (or start_device) to find or boot a device.
3. Look before you write: get_widget_tree (what is on screen) and take_screenshot.
4. Step by step: session_open (host, port, token), then session_step with one ProbeScript step at a time, then session_close.
5. Whole tests: write_test (checked by the strict parser) or lint, then run_tests, or start_tests with test_status and test_result for a long run.
6. When a test fails: triage_failure, and get_report for the results.
7. Backend traffic: http_log reads the app's HTTP exchanges (redacted, bounded) from a held session or a --record folder; contract_check checks them against an OpenAPI contract; contract_export writes them as a Pact file.

Tokens are masked in every output; never put a secret in a step, use "$ENV_VAR" instead.`

var (
	cheatFenceRe   = regexp.MustCompile("^```(\\S*)\\s*$")
	cheatHeadingRe = regexp.MustCompile(`^#{2,3}\s+(.+?)\s*$`)
	cheatQuotedRe  = regexp.MustCompile(`"([^"]+)"`)
)

// grammarBlock is one fenced block of grammar.md with the heading it sits under.
type grammarBlock struct {
	Heading string
	Info    string
	Body    string
}

func grammarBlocks(md string) []grammarBlock {
	var out []grammarBlock
	heading := ""
	var cur *grammarBlock
	var body []string
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimRight(line, "\r")
		if cur == nil {
			if m := cheatFenceRe.FindStringSubmatch(line); m != nil {
				cur = &grammarBlock{Heading: heading, Info: m[1]}
				body = nil
			} else if m := cheatHeadingRe.FindStringSubmatch(line); m != nil {
				heading = m[1]
			}
			continue
		}
		if strings.TrimSpace(line) == "```" {
			cur.Body = strings.Join(body, "\n") + "\n"
			out = append(out, *cur)
			cur = nil
			continue
		}
		body = append(body, line)
	}
	return out
}

// buildCheatSheet turns the grammar page into the cheat sheet: the reserved
// words (the keyword and compound-keyword productions), then every ```probe
// example under the heading it appears under. The examples are the ones the
// grammar conformance test parses with the strict parser, so each is valid.
func buildCheatSheet(grammarMD string) string {
	blocks := grammarBlocks(grammarMD)

	var words []string
	for _, b := range blocks {
		if b.Info != "ebnf" || (b.Heading != "Keywords" && b.Heading != "Compound keywords") {
			continue
		}
		for _, m := range cheatQuotedRe.FindAllStringSubmatch(b.Body, -1) {
			words = append(words, m[1])
		}
	}

	var sb strings.Builder
	sb.WriteString("# ProbeScript cheat sheet\n\n")
	sb.WriteString("Generated from website/src/content/docs/probescript/grammar.md by internal/mcp/cheatsheet.go. Do not edit by hand.\n")
	sb.WriteString("A file holds `test \"name\"` blocks (and recipes, hooks, composite tests); steps are indented two spaces under it, one per line. Strings are double-quoted. Words are case-insensitive. `#` starts a comment.\n\n")
	sb.WriteString("### Reserved words\n\n")
	sb.WriteString(strings.Join(words, ", "))
	sb.WriteString("\n")

	last := ""
	for _, b := range blocks {
		if b.Info != "probe" {
			continue
		}
		if b.Heading != last {
			fmt.Fprintf(&sb, "\n### %s\n", b.Heading)
			last = b.Heading
		}
		sb.WriteString("\n```probe\n")
		sb.WriteString(b.Body)
		sb.WriteString("```\n")
	}
	return sb.String()
}

// cheatSheetSection returns the cheat sheet, or only the sections whose heading
// contains section (case-insensitive). ok is false when nothing matches; names
// then lists the section headings.
func cheatSheetSection(sheet, section string) (text string, names []string, ok bool) {
	parts := strings.Split(sheet, "\n### ")
	head, rest := parts[0], parts[1:]
	for _, p := range rest {
		names = append(names, strings.SplitN(p, "\n", 2)[0])
	}
	section = strings.TrimSpace(section)
	if section == "" {
		return sheet, names, true
	}
	var sb strings.Builder
	sb.WriteString(strings.SplitN(head, "\n", 2)[0])
	sb.WriteString("\n")
	for _, p := range rest {
		if strings.Contains(strings.ToLower(strings.SplitN(p, "\n", 2)[0]), strings.ToLower(section)) {
			sb.WriteString("\n### " + strings.TrimRight(p, "\n") + "\n")
			ok = true
		}
	}
	return sb.String(), names, ok
}

func (s *Server) cheatSheet(id any, section string) *mcpResponse {
	text, names, ok := cheatSheetSection(cheatSheetMD, section)
	if !ok {
		return textResp(id, fmt.Sprintf("no cheat sheet section matches %q; sections: %s", section, strings.Join(names, ", ")), fmt.Errorf("unknown section"))
	}
	return textResp(id, text, nil)
}
