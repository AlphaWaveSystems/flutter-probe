package scripts

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// FP-230: the annotation CI example (docs/ci-examples/annotations-generate-check.yml) is kept outside .github/workflows, and
// these tests keep it honest: it parses, it has no push or merge and a read-only token (the rules of the contract
// examples), it generates before it compares, the compare step is the one the annotations page shows, and every command it
// runs is one the repository documents. They do not run the workflow; the page and the file say it has not run on a hosted
// runner.

const (
	annotationsCIExample = "annotations-generate-check.yml"
	annotationsCIPage    = "../website/src/content/docs/probescript/annotations.md"
)

func TestAnnotationsCIExampleHasNoMergeOrPushAndReadsOnly(t *testing.T) {
	raw, wf := loadContractCI(t, annotationsCIExample)
	if wf.Name == "" || len(wf.Jobs) == 0 {
		t.Fatalf("expected a named workflow with jobs, got %q with %d jobs", wf.Name, len(wf.Jobs))
	}
	var exec strings.Builder
	for _, job := range wf.Jobs {
		for perm, level := range job.Permissions {
			if level != "read" {
				t.Errorf("job permission %s: %s; the example needs read only", perm, level)
			}
		}
		for _, s := range job.Steps {
			exec.WriteString("uses: " + s.Uses + "\n" + s.Run + "\n")
		}
	}
	for _, c := range contractCIForbidden {
		if regexp.MustCompile(c.pattern).MatchString(exec.String()) {
			t.Errorf("the example has %s in a step", c.name)
		}
	}
	if wf.Permissions["contents"] != "read" {
		t.Errorf("workflow permissions.contents = %q, want read", wf.Permissions["contents"])
	}
	if strings.Contains(raw, "pull_request_target") {
		t.Error("the example must not use pull_request_target")
	}
	// A reader copies this file: it must say where it is not a finished workflow and that it has not run hosted.
	for _, want := range []string{"CHANGE ME", "has not run on a hosted runner"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the example does not say %q", want)
		}
	}
}

// The generate step comes before the compare step, the compare step fails on a new file as well as a changed one, and the
// annotations page shows the same compare command.
func TestAnnotationsCIExampleGeneratesThenCompares(t *testing.T) {
	_, wf := loadContractCI(t, annotationsCIExample)
	generate, compare := -1, -1
	var compareRun string
	for _, job := range wf.Jobs {
		for i, s := range job.Steps {
			if strings.Contains(s.Run, "dart run build_runner build") && generate < 0 {
				generate = i
			}
			if strings.Contains(s.Run, "git status --porcelain -- tests/generated") && compare < 0 {
				compare, compareRun = i, s.Run
			}
		}
	}
	if generate < 0 || compare < 0 || generate >= compare {
		t.Fatalf("want a build_runner step before a git status step on tests/generated, got generate=%d compare=%d", generate, compare)
	}
	// git status --porcelain lists an untracked file; git diff alone would not.
	if !strings.Contains(compareRun, "exit 1") {
		t.Error("the compare step does not fail the job")
	}

	page, err := os.ReadFile(annotationsCIPage)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"dart run build_runner build",
		`if [ -n "$(git status --porcelain -- tests/generated)" ]; then`,
		"probe lint tests/",
	} {
		if !strings.Contains(string(page), line) {
			t.Errorf("the annotations page does not show %q", line)
		}
		if !strings.Contains(compareRun+"\n"+annotationsCIRuns(wf), line) {
			t.Errorf("the example does not run %q", line)
		}
	}
}

func annotationsCIRuns(wf contractCIWorkflow) string {
	var b strings.Builder
	for _, job := range wf.Jobs {
		for _, s := range job.Steps {
			b.WriteString(s.Run + "\n")
		}
	}
	return b.String()
}

// The page links the example by the path it has, and the doctor lines it names are the ones the CLI writes.
func TestAnnotationsCIPageNamesTheExampleAndTheDoctorLines(t *testing.T) {
	page, err := os.ReadFile(annotationsCIPage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("../docs/ci-examples/" + annotationsCIExample); err != nil {
		t.Fatal(err)
	}
	doctorSrc, err := os.ReadFile("../internal/cli/doctor_annotations.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docs/ci-examples/" + annotationsCIExample, "\n## CI\n"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the annotations page does not contain %q", want)
		}
	}
	for _, line := range []string{"gen-pkgs", "gen-files", "gen-ci"} {
		if !strings.Contains(string(page), "`"+line+"`") {
			t.Errorf("the annotations page does not describe the doctor line %s", line)
		}
		if !strings.Contains(string(doctorSrc), `"`+line+`"`) {
			t.Errorf("probe doctor does not write a line named %s", line)
		}
	}
}
