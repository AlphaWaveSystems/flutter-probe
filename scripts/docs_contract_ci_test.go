package scripts

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// FP-216: the contract-testing recipe (pact-broker publish, can-i-deploy, the provider verifier and the PactFlow
// bi-directional flow) has three example workflows. They are kept outside .github/workflows so they do not run in this
// repository, and these tests keep them honest: they parse, the docs page shows the same text, the token cannot write the
// code, no step commits, pushes or merges, no secret value is written, and every option they use exists (a FlutterProbe flag
// in the CLI source, a Pact option in the list below, which was taken from docs.pact.io on 2026-12-04). They do not run the
// workflows; the page says they have not run end to end.

var contractCIExamples = []string{
	"contract-consumer-pact-broker.yml",
	"contract-provider-verify.yml",
	"contract-bidirectional-pactflow.yml",
}

const contractCIPage = "../website/src/content/docs/ci-cd/contract-testing.md"

type contractCIWorkflow struct {
	Name        string            `yaml:"name"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]struct {
		Permissions map[string]string `yaml:"permissions"`
		Steps       []struct {
			Name string `yaml:"name"`
			Uses string `yaml:"uses"`
			Run  string `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func loadContractCI(t *testing.T, name string) (string, contractCIWorkflow) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "docs", "ci-examples", name))
	if err != nil {
		t.Fatal(err)
	}
	var wf contractCIWorkflow
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatalf("%s does not parse: %v", name, err)
	}
	return string(b), wf
}

func TestContractCIExamplesParse(t *testing.T) {
	for _, name := range contractCIExamples {
		_, wf := loadContractCI(t, name)
		if wf.Name == "" || len(wf.Jobs) == 0 {
			t.Errorf("%s: expected a named workflow with jobs, got %q with %d jobs", name, wf.Name, len(wf.Jobs))
		}
		for jn, job := range wf.Jobs {
			if len(job.Steps) == 0 {
				t.Errorf("%s: job %s has no steps", name, jn)
			}
		}
	}
}

var contractCIForbidden = []struct{ name, pattern string }{
	{"git push", `\bgit\s+push\b`},
	{"git commit", `\bgit\s+commit\b`},
	{"gh pr merge", `\bgh\s+pr\s+(merge|review|create)\b`},
	{"gh api call", `\bgh\s+api\b`},
	{"--admin", `--admin\b`},
	{"auto-merge", `(?i)auto[-_ ]?merge`},
	{"the merge API", `/merge\b`},
	{"a merge or push action", `(?i)uses:\s*\S*(merge|push)\S*`},
	{"pull_request_target (runs with secrets on fork code)", `pull_request_target`},
}

func TestContractCIExamplesHaveNoMergeOrPush(t *testing.T) {
	for _, name := range contractCIExamples {
		raw, wf := loadContractCI(t, name)
		var exec strings.Builder
		for _, job := range wf.Jobs {
			for _, s := range job.Steps {
				exec.WriteString("uses: " + s.Uses + "\n" + s.Run + "\n")
			}
		}
		for _, c := range contractCIForbidden {
			if regexp.MustCompile(c.pattern).MatchString(exec.String()) {
				t.Errorf("%s has %s in a step", name, c.name)
			}
		}
		if strings.Contains(raw, "pull_request_target") {
			t.Errorf("%s must not use pull_request_target", name)
		}
		if got := wf.Permissions["contents"]; got != "read" {
			t.Errorf("%s: workflow permissions.contents = %q, want read", name, got)
		}
		for jn, job := range wf.Jobs {
			for perm, level := range job.Permissions {
				if level == "write" {
					t.Errorf("%s: job %s has %s: write; these jobs need no write permission", name, jn, perm)
				}
			}
		}
		// No expression from the event (a branch name, a title) is placed in a script: it goes through env.
		for jn, job := range wf.Jobs {
			for _, s := range job.Steps {
				for _, bad := range []string{"github.head_ref", "github.ref_name", "github.event.pull_request.title", "github.event.pull_request.head.ref"} {
					if strings.Contains(s.Run, "${{ "+bad) {
						t.Errorf("%s: job %s puts ${{ %s }} in a script; pass it through env", name, jn, bad)
					}
				}
			}
		}
	}
}

func TestContractCIExamplesWriteNoSecretValue(t *testing.T) {
	for _, name := range contractCIExamples {
		raw, _ := loadContractCI(t, name)
		for _, pat := range []string{
			`sk-[A-Za-z0-9_-]{16,}`, `ghp_[A-Za-z0-9]{20,}`, `github_pat_[A-Za-z0-9_]{20,}`,
			`AKIA[0-9A-Z]{16}`, `xox[abp]-[A-Za-z0-9-]{10,}`,
		} {
			if regexp.MustCompile(pat).MatchString(raw) {
				t.Errorf("%s contains something that looks like a secret (%s)", name, pat)
			}
		}
		key := regexp.MustCompile(`(?m)^\s*\w*(API_KEY|TOKEN|SECRET|PASSWORD)\w*:\s*(.+)$`)
		for _, m := range key.FindAllStringSubmatch(raw, -1) {
			if strings.HasPrefix(strings.TrimSpace(m[0]), "#") {
				continue
			}
			if !strings.Contains(m[2], "${{") {
				t.Errorf("%s: %q is set to a literal, not to a ${{ }} reference", name, strings.TrimSpace(m[0]))
			}
		}
		for _, line := range strings.Split(raw, "\n") {
			if strings.Contains(line, "secrets.") && !strings.Contains(line, "${{ secrets.") {
				t.Errorf("%s: a secrets reference outside ${{ }}: %q", name, strings.TrimSpace(line))
			}
		}
	}
	raw, _ := loadContractCI(t, contractCIExamples[0])
	if !strings.Contains(raw, "secrets.PACT_BROKER_TOKEN") {
		t.Error("the broker token must come from secrets.PACT_BROKER_TOKEN")
	}
}

func TestContractCIExamplesAreOutsideWorkflows(t *testing.T) {
	for _, name := range contractCIExamples {
		if _, err := os.Stat(filepath.Join("..", ".github", "workflows", name)); err == nil {
			t.Errorf("%s must not be installed under .github/workflows in this repository", name)
		}
	}
}

// joinedCommands returns every shell command of the run scripts, with a backslash continuation joined to one line.
func joinedCommands(wf contractCIWorkflow) []string {
	var out []string
	for _, job := range wf.Jobs {
		for _, s := range job.Steps {
			text := strings.ReplaceAll(s.Run, "\\\n", " ")
			for _, line := range strings.Split(text, "\n") {
				if l := strings.TrimSpace(line); l != "" {
					out = append(out, l)
				}
			}
		}
	}
	return out
}

var optionRe = regexp.MustCompile(`(?:^|\s)(--[a-z][a-z0-9-]*)`)

// Options of each Pact command, from docs.pact.io (the Pact Broker client CLI, the Pact verifier CLI) and the PactFlow guides,
// read on 2026-12-04. The PactFlow provider-contract options are shown there by example only.
var pactOptions = map[string][]string{
	"pact-broker publish":                {"--consumer-app-version", "--branch", "--broker-base-url", "--broker-token", "--auto-detect-version-properties", "--tag", "--build-url"},
	"pact-broker can-i-deploy":           {"--pacticipant", "--version", "--to-environment", "--retry-while-unknown", "--retry-interval", "--dry-run", "--broker-base-url", "--latest", "--branch", "--to"},
	"pact-broker record-deployment":      {"--pacticipant", "--version", "--environment", "--broker-base-url", "--application-instance"},
	"pactflow publish-provider-contract": {"--provider", "--provider-app-version", "--branch", "--content-type", "--verification-exit-code", "--verification-results", "--verification-results-content-type", "--verifier", "--specification", "--broker-base-url", "--broker-token"},
	"pact verifier":                      {"--broker-url", "--token", "--provider-name", "--hostname", "--port", "--transport", "--provider-version", "--provider-branch", "--publish", "--file", "--dir", "--url", "--state-change-url", "--filter-description", "--filter-consumer", "--base-path"},
}

func TestContractCIExamplesUseOnlyKnownPactOptions(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range contractCIExamples {
		_, wf := loadContractCI(t, name)
		for _, cmd := range joinedCommands(wf) {
			for prefix, allowed := range pactOptions {
				idx := strings.Index(cmd, " "+prefix+" ")
				if idx < 0 && !strings.HasPrefix(cmd, prefix+" ") {
					continue
				}
				seen[prefix] = true
				rest := cmd[strings.Index(cmd, prefix):]
				for _, m := range optionRe.FindAllStringSubmatch(rest, -1) {
					ok := false
					for _, a := range allowed {
						if a == m[1] {
							ok = true
						}
					}
					if !ok {
						t.Errorf("%s: %q uses %s, which is not a documented option", name, prefix, m[1])
					}
				}
			}
		}
	}
	for prefix := range pactOptions {
		if !seen[prefix] {
			t.Errorf("no example uses %q", prefix)
		}
	}
}

func TestContractCIExamplesUseExistingProbeFlags(t *testing.T) {
	var src strings.Builder
	files, err := filepath.Glob("../internal/cli/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no CLI source found: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	used := 0
	for _, name := range contractCIExamples {
		_, wf := loadContractCI(t, name)
		for _, cmd := range joinedCommands(wf) {
			if !strings.HasPrefix(cmd, "probe ") {
				continue
			}
			for _, m := range optionRe.FindAllStringSubmatch(cmd, -1) {
				used++
				if !strings.Contains(src.String(), `"`+strings.TrimPrefix(m[1], "--")+`"`) {
					t.Errorf("%s: %q uses %s, which the CLI does not define", name, cmd, m[1])
				}
			}
		}
	}
	if used == 0 {
		t.Error("expected the consumer example to use probe flags")
	}
}

// The page shows each whole workflow; a change to one without the other fails here.
func TestContractCIPageShowsTheWorkflows(t *testing.T) {
	pageBytes, err := os.ReadFile(contractCIPage)
	if err != nil {
		t.Fatal(err)
	}
	page := string(pageBytes)
	for _, name := range contractCIExamples {
		raw, _ := loadContractCI(t, name)
		if !strings.Contains(page, "```yaml\n"+raw+"```") {
			t.Errorf("the page does not contain docs/ci-examples/%s verbatim", name)
		}
	}
	if !strings.Contains(page, "NOT run end to end") {
		t.Error("the page must say the recipe was not run end to end")
	}
	if !strings.Contains(page, "2026-12-04") {
		t.Error("the page must give the date the commands were checked against the official docs")
	}
	for _, want := range []string{"300", "64 KiB", "dart:io", "pact-broker publish", "can-i-deploy", "record-deployment", "pactflow publish-provider-contract", "probe lint --contract", "matches contract", "is array"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not mention %q", want)
		}
	}
}

func TestContractCIIsLinked(t *testing.T) {
	for _, f := range []struct{ path, want string }{
		{"../website/astro.config.mjs", "ci-cd/contract-testing"},
		{"../website/src/content/docs/ci-cd/github-actions.md", "/ci-cd/contract-testing/"},
		{"../website/src/content/docs/tools/cli-reference.md", "/ci-cd/contract-testing/"},
		{"../website/src/content/docs/advanced/backend-data.md", "/ci-cd/contract-testing/"},
		{"../website/public/llms.txt", "ci-cd/contract-testing"},
		{"../README.md", "ci-cd/contract-testing"},
		{"../docs/wiki/Home.md", "ci-cd/contract-testing"},
		{"../CHANGELOG.md", "FP-216"},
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
