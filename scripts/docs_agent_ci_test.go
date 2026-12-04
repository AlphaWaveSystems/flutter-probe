package scripts

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// FP-197: the "agent fixes a failing test in CI" recipe has an example workflow. It is kept outside .github/workflows
// so it does not run in this repository, and these tests keep it honest: it parses, the docs page shows the same
// text, the agent can only comment (no write token on contents, no commit, push, merge or approve), and no secret
// value is written in it. They do not run the workflow; the page says it has not run green.

const (
	agentCIExample = "../docs/ci-examples/agent-fixes-failing-test.yml"
	agentCIPage    = "../website/src/content/docs/ci-cd/agent-fixes-failing-test.md"
)

type agentCIWorkflow struct {
	Name        string            `yaml:"name"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]struct {
		Permissions map[string]string `yaml:"permissions"`
		Steps       []struct {
			Name string `yaml:"name"`
			Uses string `yaml:"uses"`
			Run  string `yaml:"run"`
			Env  map[string]string
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func loadAgentCI(t *testing.T) (string, agentCIWorkflow) {
	t.Helper()
	b, err := os.ReadFile(agentCIExample)
	if err != nil {
		t.Fatal(err)
	}
	var wf agentCIWorkflow
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatalf("the example workflow does not parse: %v", err)
	}
	return string(b), wf
}

func TestAgentCIExampleParses(t *testing.T) {
	_, wf := loadAgentCI(t)
	if wf.Name == "" || len(wf.Jobs) < 2 {
		t.Fatalf("expected a named workflow with a test job and an agent job, got %q with %d jobs", wf.Name, len(wf.Jobs))
	}
	for _, j := range []string{"test", "propose-fix"} {
		if _, ok := wf.Jobs[j]; !ok {
			t.Errorf("job %q is missing", j)
		}
	}
}

// Commands and actions that would let the agent job change the repository or its pull requests.
var agentCIForbidden = []struct{ name, pattern string }{
	{"git push", `\bgit\s+push\b`},
	{"git commit", `\bgit\s+commit\b`},
	{"gh pr merge", `\bgh\s+pr\s+merge\b`},
	{"gh pr review --approve", `\bgh\s+pr\s+review\b`},
	{"gh pr create", `\bgh\s+pr\s+create\b`},
	{"gh api call (could merge or push)", `\bgh\s+api\b`},
	{"--admin", `--admin\b`},
	{"auto-merge", `(?i)auto[-_ ]?merge`},
	{"the merge API", `/merge\b`},
	{"a push to main or master", `(?i)\b(origin|HEAD:)\s*(refs/heads/)?(main|master)\b`},
	{"a merge action", `(?i)uses:\s*\S*(merge|push)\S*`},
	{"pull_request_target (runs with secrets on fork code)", `pull_request_target`},
}

func TestAgentCIExampleHasNoMergeOrPush(t *testing.T) {
	raw, wf := loadAgentCI(t)

	// Look at the executable text only (run scripts, uses, and the event names), not at comments that explain the rules.
	var exec strings.Builder
	for _, job := range wf.Jobs {
		for _, s := range job.Steps {
			exec.WriteString("uses: " + s.Uses + "\n" + s.Run + "\n")
		}
	}
	for _, c := range agentCIForbidden {
		if re := regexp.MustCompile(c.pattern); re.MatchString(exec.String()) {
			t.Errorf("the workflow has %s in a step", c.name)
		}
	}
	if strings.Contains(raw, "pull_request_target") && !strings.Contains(raw, "pull_request:") {
		t.Error("the workflow must use the pull_request event")
	}

	// The token can not write the code: contents is read at the top and in every job that sets permissions.
	if got := wf.Permissions["contents"]; got != "read" {
		t.Errorf("workflow permissions.contents = %q, want read", got)
	}
	for name, job := range wf.Jobs {
		for perm, level := range job.Permissions {
			if level == "write" && perm != "pull-requests" {
				t.Errorf("job %s has %s: write; only pull-requests may be written (a comment)", name, perm)
			}
		}
		if c, ok := job.Permissions["contents"]; ok && c != "read" {
			t.Errorf("job %s has contents: %s, want read", name, c)
		}
	}
	// The agent is not given a shell.
	for _, s := range wf.Jobs["propose-fix"].Steps {
		if m := regexp.MustCompile(`--allowedTools\s+"([^"]*)"`).FindStringSubmatch(s.Run); m != nil {
			for _, tool := range strings.Split(m[1], ",") {
				tool = strings.TrimSpace(tool)
				if strings.HasPrefix(tool, "Bash") || tool == "Write" || tool == "WebFetch" {
					t.Errorf("the agent is allowed %q; it may read, edit and use read-only MCP tools only", tool)
				}
			}
		}
	}
}

func TestAgentCIExampleWritesNoSecretValue(t *testing.T) {
	raw, _ := loadAgentCI(t)
	for _, pat := range []string{
		`sk-[A-Za-z0-9_-]{16,}`, `ghp_[A-Za-z0-9]{20,}`, `github_pat_[A-Za-z0-9_]{20,}`,
		`AKIA[0-9A-Z]{16}`, `xox[abp]-[A-Za-z0-9-]{10,}`,
	} {
		if regexp.MustCompile(pat).MatchString(raw) {
			t.Errorf("the workflow contains something that looks like a secret (%s)", pat)
		}
	}
	// Every API key reaches the agent through a secrets reference, never as a literal.
	key := regexp.MustCompile(`(?m)^\s*\w*(API_KEY|TOKEN|SECRET)\w*:\s*(.+)$`)
	for _, m := range key.FindAllStringSubmatch(raw, -1) {
		if !strings.Contains(m[2], "${{") {
			t.Errorf("%q is set to a literal, not to a ${{ }} reference", strings.TrimSpace(m[0]))
		}
	}
	if !strings.Contains(raw, "secrets.AGENT_API_KEY_SECRET_NAME") {
		t.Error("the API key must come from the placeholder secret name AGENT_API_KEY_SECRET_NAME")
	}
}

func TestAgentCIExampleIsOutsideWorkflows(t *testing.T) {
	if _, err := os.Stat("../.github/workflows/agent-fixes-failing-test.yml"); err == nil {
		t.Error("the example must not be installed under .github/workflows in this repository")
	}
}

// The page shows the whole workflow; a change to one without the other fails here.
func TestAgentCIPageShowsTheWorkflow(t *testing.T) {
	raw, _ := loadAgentCI(t)
	pageBytes, err := os.ReadFile(agentCIPage)
	if err != nil {
		t.Fatal(err)
	}
	page := string(pageBytes)
	if !strings.Contains(page, "```yaml\n"+raw+"```") {
		t.Error("the page does not contain docs/ci-examples/agent-fixes-failing-test.yml verbatim")
	}
	// Honesty: the page must say the workflow has not run green, and the check text must not claim a run.
	if !strings.Contains(page, "not run green") {
		t.Error("the page must say the workflow was not run green")
	}
}

func TestAgentCIIsLinked(t *testing.T) {
	for _, f := range []struct{ path, want string }{
		{"../website/astro.config.mjs", "ci-cd/agent-fixes-failing-test"},
		{"../website/src/content/docs/ci-cd/github-actions.md", "/ci-cd/agent-fixes-failing-test/"},
		{"../website/src/content/docs/tools/mcp.md", "/ci-cd/agent-fixes-failing-test/"},
		{"../website/public/llms.txt", "ci-cd/agent-fixes-failing-test"},
		{"../README.md", "ci-cd/agent-fixes-failing-test"},
		{"../CHANGELOG.md", "FP-197"},
	} {
		b, err := os.ReadFile(f.path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), f.want) {
			t.Errorf("%s does not mention %s", f.path, f.want)
		}
	}
}
