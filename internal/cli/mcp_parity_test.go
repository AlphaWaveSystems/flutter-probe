package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/alphawavesystems/flutter-probe/internal/mcp"
)

// MCP parity (owner rule: the MCP is always up to date). The test above it (mcp_contract_test.go) checks that every command line a tool runs is valid. This
// file checks the other direction: nothing the CLI can do is left out of the MCP without a decision written down.
//
//   - Every command of the CLI is run by an MCP tool (it has a line in internal/mcp/testdata/cli_invocations.golden) or is in mcpCommandExclusions with the
//     reason it is not.
//   - Every flag of a command that an MCP tool runs is (a) sent by a tool argument (it is in a golden line of that command), or (b) named as `--flag` in the
//     text a client reads (the descriptions and the schemas of tools/list), so a client knows it can pass it through the `flags` argument, or (c) in
//     mcpFlagExclusions with the reason it is not offered. A flag that is none of the three fails, and the message says what to do.
//   - The exclusion tables cannot go stale: an entry for a command or a flag that no longer exists, or for one that is already covered, fails too.
//
// What it does not check: that a description is right, or that the value of a flag is accepted (the command's own run does that); a flag named in the
// description of another tool than the one that runs its command counts, because the golden file does not record which tool ran which line.

const mcpParityGolden = "../mcp/testdata/cli_invocations.golden"

// mcpCommandExclusions are commands of the CLI that no MCP tool runs, with the reason. The key is the command path without "probe".
var mcpCommandExclusions = map[string]string{
	"ai":                      "optional AI helpers for a terminal (doctor checks the ai: provider); the MCP uses the ai: block through generate_test, triage_failure and the AI steps, and offers no check of it",
	"config":                  "reads and writes the person's user configuration; an AI tool must not change a person's settings",
	"prefs":                   "the person's own settings, including the consent that a destructive step asks for (clear app data); an AI tool must not read or change them",
	"license":                 "activates and shows the person's license key, a credential; not offered through an AI tool",
	"device list":             "list_devices, list_simulators and list_avds ask the device manager directly (noProbeCLI in internal/mcp/cli_contract_test.go)",
	"device start":            "start_device and shutdown_device ask the device manager directly",
	"device view":             "opens a live view window for a person",
	"generate from-recording": "turns a recording folder into a test; no MCP tool for it (a recording is turned into a test by the record tool)",
	"system-dialog type":      "typing into a system field is intentionally not offered, so that secrets never pass through an AI session (the system_dialog description says so); a test does it with the ProbeScript step",
	"heal":                    "not implemented in the CLI (it prints where to find proposals: probe test --ai-heal)",
	"hierarchy":               "get_widget_tree dumps the tree through a dump widget tree step (compact and format options), not through this command",
	"ide":                     "the language server for editor extensions (stdio); not a task for an AI tool",
	"ios-driver":              "installs and manages the XCUITest runner for iOS system dialogs; system_dialog starts it when it is needed",
	"mcp":                     "starts the MCP server itself",
	"mcp-server":              "deprecated alias of `probe mcp`",
	"migrate":                 "the migrate_maestro tool converts in the server with the converter library (it does not run this command)",
	"studio":                  "a live element picker window for a person; get_widget_tree gives an AI session the tree, and the studio_* tools drive the Probe Studio app",
	"version":                 "update_status reports the version and whether an update exists",
}

// mcpFlagExclusions are flags of a command an MCP tool runs that the MCP does not offer, with the reason. The key is "<command path> --<flag>"; a flag of
// the root command (inherited by all) is "--<flag>".
var mcpFlagExclusions = map[string]string{
	"--verbose": "-v output is for a person at a terminal; a tool returns the command's own result",

	"test --upload-report":    "hosted upload is refused by the MCP (refusedHostedFlag): a run through the MCP stays local",
	"test --upload-dry-run":   "hosted upload is refused by the MCP (refusedHostedFlag)",
	"test --upload-label":     "hosted upload is refused by the MCP (refusedHostedFlag)",
	"test --upload-local":     "hosted upload is refused by the MCP (refusedHostedFlag)",
	"test --cloud-provider":   "cloud device farm runs are not offered through the MCP; the flag is accepted only inside the free-form flags argument and is not described there",
	"test --cloud-token":      "a credential for FlutterProbe Cloud; it must not pass through an AI session (the flag is accepted only inside the free-form flags argument)",
	"test --no-relay":         "relay mode belongs to cloud runs, which the MCP does not offer (accepted only inside the free-form flags argument)",
	"test --relay-session-id": "relay mode belongs to cloud runs, which the MCP does not offer",
	"test --relay-token":      "a relay credential; it must not pass through an AI session",
	"test --relay-url":        "relay mode belongs to cloud runs, which the MCP does not offer",

	"generate prompt --api-key": "an Anthropic key is a secret: it comes from probe.yaml (ai.api_key) or the environment, never through an AI tool argument",

	"system-dialog sign-in-sandbox --user-env":     "the names of the environment variables that hold the sandbox tester's account and password are the person's choice; the defaults PROBE_SANDBOX_USER and PROBE_SANDBOX_PASSWORD are documented",
	"system-dialog sign-in-sandbox --password-env": "see --user-env",
	"system-dialog sign-in-sandbox --wait":         "the 8 second default is enough to find out whether a sheet shows",
}

var mcpFlagMention = func(name string) *regexp.Regexp {
	return regexp.MustCompile(`--` + regexp.QuoteMeta(name) + `([^a-zA-Z0-9_-]|$)`)
}

// mcpToolsText is everything a client reads about the tools: tools/list as the server sends it (names, descriptions, input schemas), lower case.
func mcpToolsText(t *testing.T) string {
	t.Helper()
	t.Setenv("PROBE_PROJECT_DIR", "")
	t.Setenv("PROBE_MCP_HTTP_TOKEN", "")
	raw := toolsList(t, serveStdio(t, mcpToolsListInput, func() {
		if err := mcp.NewServer().Run(); err != nil {
			t.Fatal(err)
		}
	}))
	var parsed struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Tools) < 30 {
		t.Fatalf("tools/list gave %d tools: %v", len(parsed.Tools), err)
	}
	var sb strings.Builder
	for _, tool := range parsed.Tools {
		var v any
		_ = json.Unmarshal(tool, &v)
		collectStrings(v, &sb)
	}
	return strings.ToLower(sb.String())
}

func collectStrings(v any, sb *strings.Builder) {
	switch x := v.(type) {
	case string:
		sb.WriteString(x)
		sb.WriteString("\n")
	case []any:
		for _, e := range x {
			collectStrings(e, sb)
		}
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sb.WriteString(k + "\n") // an argument's name is text a client reads too
			collectStrings(x[k], sb)
		}
	}
}

// flagsOfGoldenLines returns, for each command path of the golden file, the long names of the flags some line passes.
func flagsOfGoldenLines(t *testing.T, path string) map[string]map[string]bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string]map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var argv []string
		if err := json.Unmarshal([]byte(line), &argv); err != nil {
			t.Fatalf("%s: %q: %v", path, line, err)
		}
		cmd, rest, err := rootCmd.Find(argv)
		if err != nil || cmd == rootCmd {
			continue // mcp_contract_test.go reports a bad line
		}
		key := commandKey(cmd)
		if out[key] == nil {
			out[key] = map[string]bool{}
		}
		for _, a := range rest {
			if a == "--" {
				break
			}
			if strings.HasPrefix(a, "--") {
				out[key][strings.SplitN(strings.TrimPrefix(a, "--"), "=", 2)[0]] = true
			} else if strings.HasPrefix(a, "-") && len(a) >= 2 {
				if fl := cmd.Flags().ShorthandLookup(a[1:2]); fl != nil {
					out[key][fl.Name] = true
				} else if fl := cmd.InheritedFlags().ShorthandLookup(a[1:2]); fl != nil {
					out[key][fl.Name] = true
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func commandKey(c *cobra.Command) string {
	return strings.TrimSpace(strings.TrimPrefix(c.CommandPath(), rootCmd.Name()))
}

// allCommands lists every command below the root except the generated help and completion ones.
func allCommands(c *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	for _, sub := range c.Commands() {
		if sub.Name() == "help" || sub.Name() == "completion" {
			continue
		}
		out = append(out, sub)
		out = append(out, allCommands(sub)...)
	}
	return out
}

// mcpParityProblems is the whole check, on the real commands (or on a root a test builds), so the guard itself can be tested.
func mcpParityProblems(root *cobra.Command, golden map[string]map[string]bool, text string, cmdExcl, flagExcl map[string]string) []string {
	var problems []string
	used := map[string]bool{} // exclusions that were needed
	wrapped := func(key string) bool {
		_, ok := golden[key]
		return ok
	}
	// A command is wrapped when a golden line is of it or of one of its subcommands (the group `device` is wrapped by `device set`).
	groupWrapped := func(key string) bool {
		for k := range golden {
			if k == key || strings.HasPrefix(k, key+" ") {
				return true
			}
		}
		return false
	}
	flagsOf := func(c *cobra.Command) []*pflag.Flag {
		var fl []*pflag.Flag
		c.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) { fl = append(fl, f) })
		c.PersistentFlags().VisitAll(func(f *pflag.Flag) { fl = append(fl, f) })
		return fl
	}
	checkFlag := func(key, scope string, f *pflag.Flag, sent map[string]bool) {
		if f.Name == "help" || f.Hidden {
			return
		}
		name := scope + "--" + f.Name
		if sent[f.Name] {
			if _, ok := flagExcl[name]; ok {
				problems = append(problems, fmt.Sprintf("mcpFlagExclusions has %q but an MCP tool sends the flag: remove the entry", name))
				used[name] = true
			}
			return
		}
		if mcpFlagMention(f.Name).MatchString(text) {
			if _, ok := flagExcl[name]; ok {
				problems = append(problems, fmt.Sprintf("mcpFlagExclusions has %q but a tool description names the flag: remove the entry", name))
				used[name] = true
			}
			return
		}
		if _, ok := flagExcl[name]; ok {
			used[name] = true
			return
		}
		problems = append(problems, fmt.Sprintf("the flag %s of `probe %s` is not reachable through the MCP: no tool argument sends it and no tool description names it. "+
			"Update the MCP (a tool argument in internal/mcp, or the description of the tool that takes `flags`), or add %q to mcpFlagExclusions in internal/cli/mcp_parity_test.go with the reason it is not offered",
			"--"+f.Name, strings.TrimSpace(key), name))
	}

	// the root's own flags are inherited by every command: judged once, against every flag any MCP line sent
	allSent := map[string]bool{}
	for _, m := range golden {
		for n := range m {
			allSent[n] = true
		}
	}
	for _, f := range flagsOf(root) {
		checkFlag("", "", f, allSent)
	}

	for _, c := range allCommands(root) {
		key := commandKey(c)
		if !groupWrapped(key) {
			// an entry for a group excludes its subcommands too
			excluded := false
			for k := range cmdExcl {
				if key == k || strings.HasPrefix(key, k+" ") {
					used["cmd "+k] = true
					excluded = true
				}
			}
			if excluded {
				continue
			}
			problems = append(problems, fmt.Sprintf("the command `probe %s` is run by no MCP tool (no line in internal/mcp/testdata/cli_invocations.golden). "+
				"Add an MCP tool for it, or add %q to mcpCommandExclusions in internal/cli/mcp_parity_test.go with the reason it is not offered", key, key))
			continue
		}
		if _, ok := cmdExcl[key]; ok {
			problems = append(problems, fmt.Sprintf("mcpCommandExclusions has %q but an MCP tool runs it: remove the entry", key))
			used["cmd "+key] = true
		}
		if !wrapped(key) {
			continue // a group: its subcommands are checked on their own
		}
		for _, f := range flagsOf(c) {
			checkFlag(key, key+" ", f, golden[key])
		}
	}
	for k := range cmdExcl {
		if !used["cmd "+k] {
			problems = append(problems, fmt.Sprintf("mcpCommandExclusions has %q, which is no command of the CLI: remove the entry", k))
		}
	}
	for k := range flagExcl {
		if !used[k] {
			problems = append(problems, fmt.Sprintf("mcpFlagExclusions has %q, which is no flag of a command an MCP tool runs: remove the entry", k))
		}
	}
	sort.Strings(problems)
	return problems
}

func TestEveryCLIFlagAndCommandIsReachableThroughTheMCPOrExcluded(t *testing.T) {
	golden := flagsOfGoldenLines(t, mcpParityGolden)
	if len(golden) < 8 {
		t.Fatalf("the golden file names only %d commands", len(golden))
	}
	for _, p := range mcpParityProblems(rootCmd, golden, mcpToolsText(t), mcpCommandExclusions, mcpFlagExclusions) {
		t.Error(p)
	}
}

// ---- ProbeScript keywords ----

const (
	mcpParityGrammar = "../../website/src/content/docs/probescript/grammar.md"
	mcpParityMCPDoc  = "../../website/src/content/docs/tools/mcp.md"
)

// mcpKeywordExclusions are statement keywords of the grammar that the MCP text does not name, with the reason. The key is the keyword as the grammar
// writes it.
var mcpKeywordExclusions = map[string]string{}

var stepProductionRe = regexp.MustCompile(`(?m)^([a-z0-9-]+)\s*=\s*\(?\s*"([^"]+)"`)

// statementKeywords are the words a built-in statement of ProbeScript starts with: the first quoted word (or compound word) of every *-step production of
// the grammar page. The grammar page is held to the lexer by the parser's own conformance test, so this is the parser's list.
func statementKeywords(grammar string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range stepProductionRe.FindAllStringSubmatch(grammar, -1) {
		if !strings.HasSuffix(m[1], "-step") || seen[m[2]] {
			continue
		}
		seen[m[2]] = true
		out = append(out, m[2])
	}
	sort.Strings(out)
	return out
}

// toolDescriptions returns the description of the named tools, lower case.
func toolDescriptions(t *testing.T, names ...string) string {
	t.Helper()
	t.Setenv("PROBE_PROJECT_DIR", "")
	t.Setenv("PROBE_MCP_HTTP_TOKEN", "")
	raw := toolsList(t, serveStdio(t, mcpToolsListInput, func() {
		if err := mcp.NewServer().Run(); err != nil {
			t.Fatal(err)
		}
	}))
	var parsed struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, tool := range parsed.Tools {
		for _, n := range names {
			if tool.Name == n {
				sb.WriteString(tool.Description + "\n")
			}
		}
	}
	return strings.ToLower(sb.String())
}

func mentionsWord(text, word string) bool {
	return regexp.MustCompile(`(^|[^a-z0-9_])` + regexp.QuoteMeta(strings.ToLower(word)) + `([^a-z0-9_]|$)`).MatchString(text)
}

// mcpKeywordProblems checks every statement keyword against the text an MCP client reads about writing a test.
func mcpKeywordProblems(keywords []string, text string, excl map[string]string) []string {
	var problems []string
	used := map[string]bool{}
	for _, k := range keywords {
		named := mentionsWord(text, k)
		if _, ok := excl[k]; ok {
			used[k] = true
			if named {
				problems = append(problems, fmt.Sprintf("mcpKeywordExclusions has %q but the MCP text names it: remove the entry", k))
			}
			continue
		}
		if !named {
			problems = append(problems, fmt.Sprintf("the ProbeScript statement keyword %q is named neither in the write_test description nor in website/src/content/docs/tools/mcp.md. "+
				"Name it in one of them (an example of the step in the write_test description or a line in mcp.md), or add it to mcpKeywordExclusions in internal/cli/mcp_parity_test.go with the reason it is not", k))
		}
	}
	for k := range excl {
		if !used[k] {
			problems = append(problems, fmt.Sprintf("mcpKeywordExclusions has %q, which is no statement keyword of the grammar: remove the entry", k))
		}
	}
	sort.Strings(problems)
	return problems
}

func TestEveryProbeScriptStatementKeywordIsNamedInTheMCPText(t *testing.T) {
	grammar, err := os.ReadFile(mcpParityGrammar)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile(mcpParityMCPDoc)
	if err != nil {
		t.Fatal(err)
	}
	keywords := statementKeywords(string(grammar))
	if len(keywords) < 50 {
		t.Fatalf("only %d statement keywords were read from the grammar page: the extraction is broken", len(keywords))
	}
	text := toolDescriptions(t, "write_test") + strings.ToLower(string(doc))
	for _, p := range mcpKeywordProblems(keywords, text, mcpKeywordExclusions) {
		t.Error(p)
	}
}

// ---- the guard itself ----

func TestMCPParityGuardReportsGapsAndStaleExclusions(t *testing.T) {
	root := &cobra.Command{Use: "probe"}
	run := &cobra.Command{Use: "run", Run: func(*cobra.Command, []string) {}}
	run.Flags().String("sent", "", "")
	run.Flags().String("named", "", "")
	run.Flags().String("hidden-gap", "", "")
	run.Flags().String("excluded", "", "")
	other := &cobra.Command{Use: "other", Run: func(*cobra.Command, []string) {}}
	root.AddCommand(run, other)
	golden := map[string]map[string]bool{"run": {"sent": true}}
	text := "use --named to name it"

	got := strings.Join(mcpParityProblems(root, golden, text, nil, map[string]string{"run --excluded": "reason"}), "\n")
	for _, want := range []string{"--hidden-gap of `probe run`", "the command `probe other`"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{"--sent", "--named", "--excluded"} {
		if strings.Contains(got, bad) {
			t.Errorf("%s was reported but is covered:\n%s", bad, got)
		}
	}

	stale := strings.Join(mcpParityProblems(root, golden, text,
		map[string]string{"other": "r", "gone": "r"},
		map[string]string{"run --sent": "r", "run --nothing": "r", "run --hidden-gap": "r", "run --excluded": "r"}), "\n")
	for _, want := range []string{`"gone", which is no command`, `"run --nothing"`, `"run --sent" but an MCP tool sends`} {
		if !strings.Contains(stale, want) {
			t.Errorf("missing %q in:\n%s", want, stale)
		}
	}
	if strings.Contains(stale, "hidden-gap of") || strings.Contains(stale, "the command `probe other`") {
		t.Errorf("an excluded item was reported as a gap:\n%s", stale)
	}
}

func TestMCPKeywordGuard(t *testing.T) {
	text := "tap \"x\" and go back, then verify external browser opened"
	got := strings.Join(mcpKeywordProblems([]string{"tap", "go back", "drag", "excl"}, text, map[string]string{"excl": "r", "ghost": "r"}), "\n")
	if !strings.Contains(got, `"drag"`) || !strings.Contains(got, `"ghost"`) {
		t.Errorf("gaps not reported:\n%s", got)
	}
	if strings.Contains(got, `"tap"`) || strings.Contains(got, `"go back"`) || strings.Contains(got, `"excl"`) {
		t.Errorf("covered or excluded keyword reported:\n%s", got)
	}
	if mentionsWord("a tapper", "tap") {
		t.Error("tap must not match inside tapper")
	}
	got = strings.Join(mcpKeywordProblems([]string{"tap"}, text, map[string]string{"tap": "r"}), "\n")
	if !strings.Contains(got, "names it: remove the entry") {
		t.Errorf("an exclusion for a named keyword must fail:\n%s", got)
	}
}
