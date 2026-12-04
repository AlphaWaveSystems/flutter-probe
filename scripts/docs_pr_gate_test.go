package scripts

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// FP-207: the pull request check and the notification recipes have example workflows. They are kept outside
// .github/workflows so they do not run in this repository, and these tests keep them honest: they parse, the docs
// page shows the same text, the token cannot write the code and no step pushes or merges, every secret comes from a
// ${{ secrets.* }} reference, and every probe flag in them is one the CLI reference documents. They do not run the
// workflows; the page says they have not run green.

const prGatePage = "../website/src/content/docs/ci-cd/pr-gate-and-notifications.md"

var prGateExamples = []struct {
	file string
	jobs []string
	// the only permissions the jobs may set to write, besides none
	writable []string
}{
	{"../docs/ci-examples/pr-gate.yml", []string{"probe"}, []string{"pull-requests"}},
	{"../docs/ci-examples/nightly-notify.yml", []string{"probe"}, []string{"issues"}},
}

type prGateWorkflow struct {
	Name        string            `yaml:"name"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]struct {
		Permissions map[string]string `yaml:"permissions"`
		Steps       []struct {
			Name string            `yaml:"name"`
			Uses string            `yaml:"uses"`
			Run  string            `yaml:"run"`
			Env  map[string]string `yaml:"env"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func loadPRGate(t *testing.T, path string) (string, prGateWorkflow) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wf prGateWorkflow
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatalf("%s does not parse: %v", path, err)
	}
	return string(b), wf
}

func TestPRGateExamplesParse(t *testing.T) {
	for _, ex := range prGateExamples {
		_, wf := loadPRGate(t, ex.file)
		if wf.Name == "" {
			t.Errorf("%s has no name", ex.file)
		}
		for _, j := range ex.jobs {
			job, ok := wf.Jobs[j]
			if !ok {
				t.Errorf("%s: job %q is missing", ex.file, j)
				continue
			}
			if len(job.Steps) == 0 {
				t.Errorf("%s: job %q has no steps", ex.file, j)
			}
		}
	}
}

func TestPRGateExamplesHaveNoMergeOrPush(t *testing.T) {
	for _, ex := range prGateExamples {
		raw, wf := loadPRGate(t, ex.file)
		var exec strings.Builder
		for _, job := range wf.Jobs {
			for _, s := range job.Steps {
				exec.WriteString("uses: " + s.Uses + "\n" + s.Run + "\n")
			}
		}
		// Reuse the forbidden list of the agent recipe. gh issue create and gh pr comment are the only gh writes here.
		for _, c := range agentCIForbidden {
			if regexp.MustCompile(c.pattern).MatchString(exec.String()) {
				t.Errorf("%s has %s in a step", ex.file, c.name)
			}
		}
		if strings.Contains(raw, "pull_request_target") {
			t.Errorf("%s uses pull_request_target; use pull_request", ex.file)
		}
		if got := wf.Permissions["contents"]; got != "read" {
			t.Errorf("%s: workflow permissions.contents = %q, want read", ex.file, got)
		}
		for name, job := range wf.Jobs {
			if c, ok := job.Permissions["contents"]; ok && c != "read" {
				t.Errorf("%s: job %s has contents: %s, want read", ex.file, name, c)
			}
			for perm, level := range job.Permissions {
				if level != "write" {
					continue
				}
				allowed := false
				for _, w := range ex.writable {
					allowed = allowed || perm == w
				}
				if !allowed {
					t.Errorf("%s: job %s has %s: write; only %v may be written", ex.file, name, perm, ex.writable)
				}
			}
		}
	}
}

func TestPRGateExamplesWriteNoSecretValue(t *testing.T) {
	secretKey := regexp.MustCompile(`(?m)^\s*\w*(API_KEY|TOKEN|SECRET|PASSWORD|WEBHOOK|SMTP_URL|MAIL_FROM|MAIL_TO)\w*:\s*(.+)$`)
	for _, ex := range prGateExamples {
		raw, _ := loadPRGate(t, ex.file)
		for _, pat := range []string{
			`sk-[A-Za-z0-9_-]{16,}`, `ghp_[A-Za-z0-9]{20,}`, `github_pat_[A-Za-z0-9_]{20,}`,
			`AKIA[0-9A-Z]{16}`, `xox[abp]-[A-Za-z0-9-]{10,}`,
			`hooks\.slack\.com/services/`, // a real webhook URL; only a secret reference may appear
			`://[^\s/$:@]+:[^\s/$:@]+@`,   // credentials inside a URL
		} {
			if regexp.MustCompile(pat).MatchString(raw) {
				t.Errorf("%s contains something that looks like a secret (%s)", ex.file, pat)
			}
		}
		for _, m := range secretKey.FindAllStringSubmatch(raw, -1) {
			if !strings.Contains(m[2], "${{") {
				t.Errorf("%s: %q is set to a literal, not to a ${{ }} reference", ex.file, strings.TrimSpace(m[0]))
			}
		}
		// Every secrets reference is a placeholder name the reader replaces, never a name taken from a real project.
		for _, m := range regexp.MustCompile(`secrets\.([A-Z0-9_]+)`).FindAllStringSubmatch(raw, -1) {
			if !strings.HasSuffix(m[1], "_SECRET_NAME") {
				t.Errorf("%s: secrets.%s is not a placeholder name ending in _SECRET_NAME", ex.file, m[1])
			}
		}
	}
	nightly, _ := loadPRGate(t, "../docs/ci-examples/nightly-notify.yml")
	for _, want := range []string{"secrets.SLACK_WEBHOOK_URL_SECRET_NAME", "secrets.SMTP_PASSWORD_SECRET_NAME"} {
		if !strings.Contains(nightly, want) {
			t.Errorf("the notification workflow must read %s", want)
		}
	}
}

// Every long flag after "probe test" or "probe report" in a workflow is one the CLI reference documents.
func TestPRGateExamplesFlagsExist(t *testing.T) {
	ref := readFileForTest(t, "../website/src/content/docs/tools/cli-reference.md")
	cmd := regexp.MustCompile(`probe (test|report)\b[^\n]*`)
	flag := regexp.MustCompile(`\s(--[a-z][a-z-]*)`)
	seen := 0
	for _, ex := range prGateExamples {
		raw, _ := loadPRGate(t, ex.file)
		for _, line := range cmd.FindAllString(raw, -1) {
			for _, f := range flag.FindAllStringSubmatch(line, -1) {
				seen++
				if !strings.Contains(ref, f[1]) {
					t.Errorf("%s uses %s, which the CLI reference does not document", ex.file, f[1])
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no flag was found; the check is not looking at the workflows")
	}
}

func TestPRGatePageShowsTheWorkflows(t *testing.T) {
	page := readFileForTest(t, prGatePage)
	for _, ex := range prGateExamples {
		raw, _ := loadPRGate(t, ex.file)
		if !strings.Contains(page, "```yaml\n"+raw+"```") {
			t.Errorf("the page does not contain %s verbatim", ex.file)
		}
	}
	if !strings.Contains(page, "not run green") {
		t.Error("the page must say the workflows were not run green")
	}
	// The async story names the real MCP tools.
	for _, tool := range []string{"start_tests", "test_status", "test_result"} {
		if !strings.Contains(page, tool) {
			t.Errorf("the page must mention the %s tool", tool)
		}
	}
	// Public text: no price and no plan name.
	price := regexp.MustCompile(`(?i)[$€£]\s?\d|\b\d+\s?(usd|eur)\b|per (month|minute|seat)`)
	if m := price.FindString(page); m != "" {
		t.Errorf("the page must quote no price, found %q", m)
	}
}

func TestPRGateExamplesAreOutsideWorkflows(t *testing.T) {
	for _, name := range []string{"pr-gate.yml", "nightly-notify.yml"} {
		if _, err := os.Stat("../.github/workflows/" + name); err == nil {
			t.Errorf("%s must not be installed under .github/workflows in this repository", name)
		}
	}
}

func TestPRGateIsLinked(t *testing.T) {
	for _, f := range []struct{ path, want string }{
		{"../website/astro.config.mjs", "ci-cd/pr-gate-and-notifications"},
		{"../website/src/content/docs/ci-cd/github-actions.md", "/ci-cd/pr-gate-and-notifications/"},
		{"../website/src/content/docs/comparisons/switching-from-maestro-cloud.md", "/ci-cd/pr-gate-and-notifications/"},
		{"../website/src/content/docs/tools/mcp.md", "/ci-cd/pr-gate-and-notifications/"},
		{"../website/public/llms.txt", "ci-cd/pr-gate-and-notifications"},
		{"../README.md", "ci-cd/pr-gate-and-notifications"},
		{"../docs/wiki/Home.md", "ci-cd/pr-gate-and-notifications"},
		{"../docs/wiki/Switching-From-Maestro-Cloud.md", "ci-cd/pr-gate-and-notifications"},
		{"../CHANGELOG.md", "FP-207"},
	} {
		if !strings.Contains(readFileForTest(t, f.path), f.want) {
			t.Errorf("%s does not mention %s", f.path, f.want)
		}
	}
}
