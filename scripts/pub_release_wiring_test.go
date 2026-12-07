package scripts

import (
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The check in scripts/check-pub-version-bump.sh only protects a release when it is called: from scripts/release.sh, before anything is changed for a stable
// release, and from the publish workflow, in the step that would skip an already published package, with the full history to read. Removing a call, or
// the full checkout, leaves the check's own tests green, so these tests read the two files and pin the wiring.

const checkCall = "check-pub-version-bump.sh"

func lineIndex(lines []string, pred func(string) bool) int {
	for i, l := range lines {
		if pred(l) {
			return i
		}
	}
	return -1
}

func TestReleaseScriptRunsTheVersionBumpCheckBeforeAnythingIsChanged(t *testing.T) {
	lines := strings.Split(readRepoFile(t, "scripts/release.sh"), "\n")
	var calls []int
	for i, l := range lines {
		if strings.Contains(l, checkCall) && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			calls = append(calls, i)
		}
	}
	if len(calls) != 1 {
		t.Fatalf("scripts/release.sh calls %s %d times (lines %v), want exactly once", checkCall, len(calls), calls)
	}
	call := calls[0]
	// it runs for a stable release, inside the condition that excludes a canary (X.Y.Z-next.N)
	guard := lineIndex(lines, func(l string) bool { return strings.Contains(l, `"$VERSION" != *-next.*`) })
	if guard < 0 || guard > call {
		t.Errorf("the check is not inside the stable-release condition (guard at line %d, call at line %d)", guard+1, call+1)
	}
	// a failing check stops the script: the lines after the call, up to its fi, hold an exit 1
	end := len(lines)
	for i := call; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "fi" {
			end = i
			break
		}
	}
	stops := false
	for _, l := range lines[call:end] {
		if strings.TrimSpace(l) == "exit 1" {
			stops = true
		}
	}
	if !strings.Contains(lines[call], "if !") || !stops {
		t.Errorf("a failing check does not stop release.sh: %q followed by %v", lines[call], lines[call:end])
	}
	// it names no package, so it judges the two the script defaults to
	if m := regexp.MustCompile(checkCall + `"\s+"\$REPO_ROOT"\s*(\S.*)?\)?;`).FindStringSubmatch(lines[call]); m == nil || strings.TrimSpace(m[1]) != "" {
		t.Errorf("the call restricts the packages or is not the repository root form: %q", lines[call])
	}
	// before the first file is written (the VERSION file) and before the next steps are printed
	for _, marker := range []string{`echo "$VERSION" > VERSION`, "sed -i", "git tag", "git push", "git commit"} {
		if at := lineIndex(lines, func(l string) bool {
			return strings.Contains(l, marker) && !strings.HasPrefix(strings.TrimSpace(l), "#") && !strings.Contains(l, "echo \"  ")
		}); at >= 0 && at < call {
			t.Errorf("%q (line %d) runs before the check (line %d)", marker, at+1, call+1)
		}
	}
	if first := lineIndex(lines, func(l string) bool { return strings.Contains(l, `echo "$VERSION" > VERSION`) }); first < 0 || first < call {
		t.Errorf("the VERSION file is written at line %d, the check is at line %d: the check must come first", first+1, call+1)
	}
	// the packages the script defaults to are both of them
	script := readRepoFile(t, "scripts/check-pub-version-bump.sh")
	if !strings.Contains(script, "set -- probe_annotation probe_gen") {
		t.Error("scripts/check-pub-version-bump.sh no longer defaults to probe_annotation and probe_gen")
	}
}

type pubWorkflowStep struct {
	Name string            `yaml:"name"`
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	With map[string]any    `yaml:"with"`
	Dir  string            `yaml:"working-directory"`
	Env  map[string]string `yaml:"env"`
}

type pubWorkflowJob struct {
	Steps []pubWorkflowStep `yaml:"steps"`
}

func TestPublishWorkflowRunsTheVersionBumpCheckBeforeSkippingAPackage(t *testing.T) {
	var wf struct {
		Jobs map[string]pubWorkflowJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(readRepoFile(t, ".github/workflows/publish-pub-dev.yml")), &wf); err != nil {
		t.Fatal(err)
	}
	for job, pkg := range map[string]string{"publish-annotation": "probe_annotation", "publish-gen": "probe_gen"} {
		j, ok := wf.Jobs[job]
		if !ok {
			t.Errorf("the workflow has no job %q", job)
			continue
		}
		// the full history is checked out: a shallow clone cannot tell when the version was set, and the check refuses to judge one
		checkedOutFully := false
		for _, s := range j.Steps {
			if strings.HasPrefix(s.Uses, "actions/checkout@") {
				if d, ok := s.With["fetch-depth"]; ok && d == 0 {
					checkedOutFully = true
				}
			}
		}
		if !checkedOutFully {
			t.Errorf("job %s does not check out with fetch-depth: 0, so the check would refuse to run", job)
		}
		// the publish step: already published -> the check -> skip; otherwise publish. The check comes before both the skip and the publish.
		var run string
		for _, s := range j.Steps {
			if strings.Contains(s.Run, "dart pub publish -f") {
				run = s.Run
			}
		}
		if run == "" {
			t.Errorf("job %s has no step that runs dart pub publish -f", job)
			continue
		}
		lines := strings.Split(run, "\n")
		exists := lineIndex(lines, func(l string) bool { return strings.Contains(l, "curl") && strings.Contains(l, "pub.dev/packages") })
		check := lineIndex(lines, func(l string) bool {
			return strings.Contains(l, checkCall) && strings.Contains(l, pkg) && !strings.HasPrefix(strings.TrimSpace(l), "#")
		})
		skip := lineIndex(lines, func(l string) bool { return strings.TrimSpace(l) == "exit 0" })
		publish := lineIndex(lines, func(l string) bool { return strings.Contains(l, "dart pub publish -f") })
		if exists < 0 || check < 0 || skip < 0 || publish < 0 {
			t.Errorf("job %s: the publish step must hold the already-published test (line %d), the check for %s (line %d), the skip (line %d) and the publish (line %d)",
				job, exists+1, pkg, check+1, skip+1, publish+1)
			continue
		}
		if !(exists < check && check < skip && skip < publish) {
			t.Errorf("job %s: order must be already-published test (%d), check (%d), skip (%d), publish (%d)", job, exists+1, check+1, skip+1, publish+1)
		}
		// set -e is the shell's default in a GitHub Actions run step (bash -e), so a failing check stops the step: make sure nothing swallows it
		if strings.Contains(lines[check], "||") || strings.Contains(lines[check], "; true") {
			t.Errorf("job %s: the check's failure is swallowed: %q", job, lines[check])
		}
	}
}
