package scripts

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// FP-198: the GitHub Actions recipes (the iOS simulator and Android emulator workflows on the GitHub Actions page, the
// tutorial, the actions/probe-test examples and docs/ci-examples) were never run on a hosted runner, and one of them
// carried a command that cannot work there. This test runs every check that needs no runner:
//
//   - each full workflow parses, and passes actionlint when it is installed;
//   - every `probe` command and flag in a run step or an emulator script exists in a CLI built from this tree;
//   - every pinned release is the current minor of VERSION (so a release forces a look at the recipes);
//   - no line of an android-emulator-runner script ends in a backslash: the action runs each line as its own command;
//   - the pages say the workflows are untested on a hosted runner, until a recorded run is linked.
//
// It does not run a workflow. A green run on a hosted runner is still to be recorded.

const (
	ciActionsPage = "../website/src/content/docs/ci-cd/github-actions.md"
	ciTutorial    = "../website/src/content/docs/tutorials/flutter-e2e-github-actions.md"
	ciREADME      = "../README.md"
	ciStatusText  = "untested on a hosted runner"
)

// the two recipes this ticket is about, by file, with the number of full workflows each must yield
var ciRecipeMarkdown = []struct {
	file      string
	workflows int
}{
	{ciActionsPage, 2},
	{ciTutorial, 1},
	{ciREADME, 1},
}

var ciYAMLBlock = regexp.MustCompile("(?s)```yaml\n(.*?)```")

type ciWorkflow struct {
	Jobs map[string]struct {
		RunsOn any `yaml:"runs-on"`
		Steps  []struct {
			Name string         `yaml:"name"`
			Uses string         `yaml:"uses"`
			Run  string         `yaml:"run"`
			With map[string]any `yaml:"with"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

type ciSource struct {
	name string // file, plus #n for the n-th block of a page
	text string
}

// ciWorkflowsIn returns the full workflows of the page (a block with a top-level jobs: key).
func ciWorkflowsIn(t *testing.T, file string) []ciSource {
	t.Helper()
	var out []ciSource
	for i, m := range ciYAMLBlock.FindAllStringSubmatch(readFileForTest(t, file), -1) {
		if ciTopKey("jobs").MatchString(m[1]) && ciTopKey("on").MatchString(m[1]) {
			out = append(out, ciSource{fmt.Sprintf("%s#%d", filepath.Base(file), i+1), m[1]})
		}
	}
	return out
}

func ciTopKey(key string) *regexp.Regexp { return regexp.MustCompile(`(?m)^` + key + `:`) }

// ciFragmentsIn returns the other yaml blocks of a page (a snippet that is not a whole workflow).
func ciFragmentsIn(t *testing.T, file string) []ciSource {
	t.Helper()
	var out []ciSource
	for i, m := range ciYAMLBlock.FindAllStringSubmatch(readFileForTest(t, file), -1) {
		if !(ciTopKey("jobs").MatchString(m[1]) && ciTopKey("on").MatchString(m[1])) {
			out = append(out, ciSource{fmt.Sprintf("%s#%d", filepath.Base(file), i+1), m[1]})
		}
	}
	return out
}

func ciAllWorkflows(t *testing.T) []ciSource {
	t.Helper()
	var all []ciSource
	for _, md := range ciRecipeMarkdown {
		all = append(all, ciWorkflowsIn(t, md.file)...)
	}
	for _, pattern := range []string{"../actions/probe-test/examples/*.yml", "../docs/ci-examples/*.yml"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			all = append(all, ciSource{filepath.Base(f), readFileForTest(t, f)})
		}
	}
	return all
}

func TestCIRecipesAreFound(t *testing.T) {
	for _, md := range ciRecipeMarkdown {
		if got := len(ciWorkflowsIn(t, md.file)); got != md.workflows {
			t.Errorf("%s: %d full workflows (a yaml block with top-level on: and jobs: keys), want %d: a recipe is a fragment, or was removed", md.file, got, md.workflows)
		}
	}
	for _, pattern := range []string{"../actions/probe-test/examples/*.yml", "../docs/ci-examples/*.yml"} {
		if files, _ := filepath.Glob(pattern); len(files) == 0 {
			t.Errorf("%s matches no file", pattern)
		}
	}
}

func TestCIRecipesParse(t *testing.T) {
	for _, src := range ciAllWorkflows(t) {
		var wf ciWorkflow
		if err := yaml.Unmarshal([]byte(src.text), &wf); err != nil {
			t.Errorf("%s does not parse: %v", src.name, err)
			continue
		}
		if len(wf.Jobs) == 0 {
			t.Errorf("%s has no job", src.name)
		}
		for name, job := range wf.Jobs {
			if job.RunsOn == nil || len(job.Steps) == 0 {
				t.Errorf("%s job %s has no runs-on or no steps", src.name, name)
			}
		}
	}
}

func TestCIRecipesPassActionlint(t *testing.T) {
	bin, err := exec.LookPath("actionlint")
	if err != nil {
		t.Skip("actionlint is not installed; install it (go install github.com/rhysd/actionlint/cmd/actionlint@latest) to run this check")
	}
	dir := t.TempDir()
	for _, src := range ciAllWorkflows(t) {
		file := filepath.Join(dir, strings.NewReplacer("#", "-", "/", "-").Replace(src.name))
		if !strings.HasSuffix(file, ".yml") {
			file += ".yml"
		}
		if err := os.WriteFile(file, []byte(src.text), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		out, err := exec.CommandContext(ctx, bin, "-oneline", file).CombinedOutput()
		cancel()
		if err != nil {
			t.Errorf("actionlint on %s:\n%s", src.name, strings.ReplaceAll(string(out), file, src.name))
		}
	}
}

// ---- the probe commands and flags

var (
	ciCommandWord = regexp.MustCompile(`(?:^|[\s;&|(])(?:\./)?probe\s+([a-z][a-z-]*)`)
	ciFlagWord    = regexp.MustCompile(`^(--[a-z][a-z0-9-]*|-[A-Za-z])(?:=.*)?$`)
	ciHelpFlag    = regexp.MustCompile(`(?m)^\s+(?:-([A-Za-z]), )?(?:--([a-z][a-z0-9-]*))`)
	ciHelpCommand = regexp.MustCompile(`(?m)^  ([a-z][a-z-]*)\s{2,}\S`)
	ciJoinLines   = regexp.MustCompile(`\\[ \t]*\n[ \t]*`)
	ciQuoted      = regexp.MustCompile(`"[^"]*"|'[^']*'`)
)

// ciShellLines returns the shell text of a step: a run: block with its backslash continuations joined; an
// android-emulator-runner script: one entry per line, because the action runs each line separately.
func ciShellLines(t *testing.T, src ciSource) []string {
	t.Helper()
	var wf ciWorkflow
	if err := yaml.Unmarshal([]byte(src.text), &wf); err != nil {
		t.Fatalf("%s does not parse: %v", src.name, err)
	}
	var out []string
	for _, job := range wf.Jobs {
		for _, step := range job.Steps {
			if step.Run != "" {
				out = append(out, strings.Split(ciJoinLines.ReplaceAllString(step.Run, " "), "\n")...)
			}
			if s, ok := step.With["script"].(string); ok && strings.HasPrefix(step.Uses, "reactivecircus/android-emulator-runner") {
				out = append(out, strings.Split(s, "\n")...)
			}
		}
	}
	return out
}

// ciCLI builds the CLI of this tree once and reads its help.
type ciCLI struct {
	bin  string
	t    *testing.T
	help map[string]string
}

func newCICLI(t *testing.T) *ciCLI {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "probe")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/probe")
	cmd.Dir = snippetRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/probe: %v\n%s", err, out)
	}
	return &ciCLI{bin: bin, t: t, help: map[string]string{}}
}

func (c *ciCLI) helpOf(path ...string) string {
	key := strings.Join(path, " ")
	if h, ok := c.help[key]; ok {
		return h
	}
	args := append(append([]string{}, path...), "--help")
	out, err := exec.Command(c.bin, args...).CombinedOutput()
	if err != nil {
		c.t.Fatalf("probe %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	c.help[key] = string(out)
	return c.help[key]
}

func ciFlagsOf(help string) (long, short map[string]bool) {
	long, short = map[string]bool{}, map[string]bool{}
	for _, m := range ciHelpFlag.FindAllStringSubmatch(help, -1) {
		if m[1] != "" {
			short["-"+m[1]] = true
		}
		long["--"+m[2]] = true
	}
	return long, short
}

func ciSubcommandsOf(help string) map[string]bool {
	set := map[string]bool{}
	i := strings.Index(help, "Available Commands:")
	if i < 0 {
		return set
	}
	rest := help[i:]
	if j := strings.Index(rest, "\n\n"); j >= 0 {
		rest = rest[:j]
	}
	for _, m := range ciHelpCommand.FindAllStringSubmatch(rest, -1) {
		set[m[1]] = true
	}
	return set
}

// problems returns one line per probe command or flag of the shell lines that the CLI does not have.
func (c *ciCLI) problems(lines []string) (problems []string, commands int) {
	rootLong, rootShort := ciFlagsOf(c.helpOf())
	root := ciSubcommandsOf(c.helpOf())
	for _, line := range lines {
		line = ciQuoted.ReplaceAllString(line, `""`) // text inside quotes is an argument, not a command
		for _, m := range ciCommandWord.FindAllStringSubmatchIndex(line, -1) {
			if w := strings.Fields(line[:strings.LastIndex(line[:m[2]], "probe")]); len(w) > 0 && strings.HasPrefix(w[len(w)-1], "-") {
				continue // the word after a flag is its value: curl -o probe URL
			}
			rest := strings.Fields(line[m[2]:])
			// cut at the next shell operator
			for i, w := range rest {
				if strings.ContainsAny(w, "|;&)>") || w == "||" {
					rest = rest[:i]
					break
				}
			}
			if len(rest) == 0 {
				continue
			}
			if strings.Contains(rest[0], "/") {
				continue // a URL or a path, not a command
			}
			if !root[rest[0]] {
				problems = append(problems, fmt.Sprintf("`probe %s`: no such command (line: %s)", rest[0], strings.TrimSpace(line)))
				continue
			}
			commands++
			path, rest := []string{rest[0]}, rest[1:]
			if len(rest) > 0 && ciSubcommandsOf(c.helpOf(path...))[rest[0]] {
				path, rest = append(path, rest[0]), rest[1:]
			}
			long, short := ciFlagsOf(c.helpOf(path...))
			for _, w := range rest {
				f := ciFlagWord.FindStringSubmatch(w)
				if f == nil {
					continue
				}
				name := f[1]
				ok := long[name] || short[name] || rootLong[name] || rootShort[name]
				if !ok {
					problems = append(problems, fmt.Sprintf("`probe %s` has no flag %s (line: %s)", strings.Join(path, " "), name, strings.TrimSpace(line)))
				}
			}
		}
	}
	return problems, commands
}

func TestCIRecipesUseOnlyProbeCommandsAndFlagsThatExist(t *testing.T) {
	cli := newCICLI(t)
	total := 0
	for _, src := range ciAllWorkflows(t) {
		problems, n := cli.problems(ciShellLines(t, src))
		total += n
		for _, p := range problems {
			t.Errorf("%s: %s", src.name, p)
		}
	}
	// the snippets of the page that are not whole workflows (parallel, sharding, JUnit)
	for _, md := range ciRecipeMarkdown {
		for _, src := range ciFragmentsIn(t, md.file) {
			problems, n := cli.problems(strings.Split(ciJoinLines.ReplaceAllString(src.text, " "), "\n"))
			total += n
			for _, p := range problems {
				t.Errorf("%s: %s", src.name, p)
			}
		}
	}
	if total < 10 {
		t.Fatalf("only %d probe commands were checked; the check is not looking at the recipes", total)
	}
}

func TestCIProbeCommandCheckCatchesWrongCommands(t *testing.T) {
	cli := newCICLI(t)
	for _, tc := range []struct {
		name string
		line string
		want string // substring of the problem, empty for none
	}{
		{"good", "probe test tests/ --device emulator-5554 --timeout 60s -v -y --video --format json -o reports/results.json", ""},
		{"good report", "probe report --input reports/results.json -o reports/report.html", ""},
		{"good dotted", "./probe test tests/ --device x -y --format junit -o reports/results.xml", ""},
		{"unknown flag", "probe test tests/ --device x --no-such-flag", "--no-such-flag"},
		{"unknown short flag", "probe test tests/ -Z", "-Z"},
		{"unknown command", "probe frobnicate --device x", "no such command"},
		{"flag of another command", "probe report --device x", "--device"},
		{"after a pipe", "probe test tests/ --format json | jq .", ""},
		{"not a command: a path", "sudo chmod +x /usr/local/bin/probe", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			problems, _ := cli.problems([]string{tc.line})
			got := strings.Join(problems, "; ")
			if tc.want == "" && got != "" {
				t.Fatalf("flagged a good line: %s", got)
			}
			if tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatalf("problems = %q, want one that mentions %q", got, tc.want)
			}
		})
	}
}

// ---- the emulator script

// ciEmulatorScriptProblems reports an android-emulator-runner script that the action would run wrongly.
func ciEmulatorScriptProblems(t *testing.T, src ciSource) (problems []string, scripts int) {
	t.Helper()
	var wf ciWorkflow
	if err := yaml.Unmarshal([]byte(src.text), &wf); err != nil {
		t.Fatalf("%s does not parse: %v", src.name, err)
	}
	for _, job := range wf.Jobs {
		for _, step := range job.Steps {
			if !strings.HasPrefix(step.Uses, "reactivecircus/android-emulator-runner") {
				continue
			}
			scripts++
			script, _ := step.With["script"].(string)
			for _, line := range strings.Split(script, "\n") {
				if strings.HasSuffix(strings.TrimSpace(line), `\`) {
					problems = append(problems, fmt.Sprintf("script line ends in a backslash (the action runs each line as its own command): %s", strings.TrimSpace(line)))
				}
			}
		}
	}
	return problems, scripts
}

func TestCIEmulatorScriptsHaveNoLineContinuation(t *testing.T) {
	scripts := 0
	for _, src := range ciAllWorkflows(t) {
		problems, n := ciEmulatorScriptProblems(t, src)
		scripts += n
		for _, p := range problems {
			t.Errorf("%s: %s", src.name, p)
		}
	}
	if scripts < 3 {
		t.Fatalf("%d emulator scripts found, want at least 3 (GitHub Actions page, tutorial, action example)", scripts)
	}
}

func TestCIEmulatorScriptCheckCatchesBackslash(t *testing.T) {
	bad := ciSource{"bad", `
jobs:
  a:
    runs-on: ubuntu-latest
    steps:
      - uses: reactivecircus/android-emulator-runner@v2
        with:
          script: |
            probe test tests/ \
              --device emulator-5554
`}
	if problems, _ := ciEmulatorScriptProblems(t, bad); len(problems) != 1 {
		t.Fatalf("problems = %v, want one", problems)
	}
	good := ciSource{"good", strings.ReplaceAll(bad.text, " \\\n              --device", " --device")}
	if problems, _ := ciEmulatorScriptProblems(t, good); len(problems) != 0 {
		t.Fatalf("flagged a one-line script: %v", problems)
	}
}

// ---- the pins

var (
	ciPinURL     = regexp.MustCompile(`releases/download/v(\d+\.\d+\.\d+)/`)
	ciPinInput   = regexp.MustCompile(`(?m)^\s*version:\s*'?(\d+\.\d+\.\d+)'?`)
	ciPinProbeYA = regexp.MustCompile(`(?m)^probe_version:\s*(\d+)\.(\d+)\.(\d+|x)`)
)

func ciParseVersion(s string) (v [3]int, ok bool) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// ciPinProblems reports a pinned version in text that is not the current minor of current, or is newer than it.
func ciPinProblems(name, text, current string) []string {
	cur, ok := ciParseVersion(current)
	if !ok {
		return []string{fmt.Sprintf("VERSION %q is not X.Y.Z", current)}
	}
	var pins []string
	for _, re := range []*regexp.Regexp{ciPinURL, ciPinInput} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			pins = append(pins, m[1])
		}
	}
	for _, m := range ciPinProbeYA.FindAllStringSubmatch(text, -1) {
		pins = append(pins, m[1]+"."+m[2]+"."+strings.Replace(m[3], "x", "0", 1))
	}
	var problems []string
	for _, p := range pins {
		v, ok := ciParseVersion(p)
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("%s: pin %q is not X.Y.Z", name, p))
		case v[0] != cur[0] || v[1] != cur[1]:
			problems = append(problems, fmt.Sprintf("%s: pins %s, the tree is %s; set the recipe to the current release, and record that it was not re-run if it was not", name, p, current))
		case v[2] > cur[2]:
			problems = append(problems, fmt.Sprintf("%s: pins %s, which is newer than the tree (%s)", name, p, current))
		}
	}
	return problems
}

func TestCIRecipePinsAreTheCurrentMinor(t *testing.T) {
	current := strings.TrimSpace(readRepoFile(t, "VERSION"))
	files := []string{ciActionsPage, ciTutorial, ciREADME, "../actions/probe-test/README.md"}
	for _, pattern := range []string{"../actions/probe-test/examples/*.yml", "../docs/ci-examples/*.yml"} {
		m, _ := filepath.Glob(pattern)
		files = append(files, m...)
	}
	sort.Strings(files)
	pins := 0
	for _, f := range files {
		text := readFileForTest(t, f)
		pins += len(ciPinURL.FindAllString(text, -1)) + len(ciPinInput.FindAllString(text, -1))
		for _, p := range ciPinProblems(filepath.Base(f), text, current) {
			t.Error(p)
		}
	}
	if pins < 6 {
		t.Fatalf("only %d pins were checked; the check is not looking at the recipes", pins)
	}
}

func TestCIPinCheckCatchesStalePins(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		bad        bool
	}{
		{"current", "releases/download/v0.32.0/probe-linux-amd64", false},
		{"older patch", "releases/download/v0.32.0/probe-linux-amd64", false},
		{"stale minor", "releases/download/v0.28.1/probe-linux-amd64", true},
		{"stale input", "          version: '0.28.1'", true},
		{"ahead of the tree", "releases/download/v0.32.9/probe-linux-amd64", true},
		{"newer minor", "releases/download/v0.33.0/probe-linux-amd64", true},
		{"probe.yaml pin, same minor", "probe_version: 0.32.x", false},
		{"probe.yaml pin, stale", "probe_version: 0.30.x", true},
	} {
		got := ciPinProblems("t", tc.text, "0.32.1")
		if (len(got) > 0) != tc.bad {
			t.Errorf("%s: problems = %v, want bad=%v", tc.name, got, tc.bad)
		}
	}
}

// ---- the status

func TestCIRecipePagesSayTheyAreUntestedOnAHostedRunner(t *testing.T) {
	for _, f := range []string{ciActionsPage, ciTutorial} {
		if !strings.Contains(strings.ToLower(readFileForTest(t, f)), ciStatusText) {
			t.Errorf("%s does not say the workflow is %q; no green hosted run is recorded, so the page must say so (when one is, link it and change this test)", f, ciStatusText)
		}
	}
}
