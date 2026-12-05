package scripts

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// probe_gen writes classes of flutter_probe_annotation that older versions do not have, so it must never resolve an annotation package older than
// the one in this repository: its constraint is the range ">=X.Y.Z <next minor" for the annotation version X.Y.Z (for 0.x that is the reach of
// ^X.Y.Z, written as a range because pub warns about a dependency that allows a single version). This test ties the range to probe_annotation's
// own version, so a bump of one fails until the other follows.

var (
	genAnnotationDep = regexp.MustCompile(`(?m)^dependencies:\n(?:[ \t]+.*\n)*?[ \t]+flutter_probe_annotation: *(.+?) *$`)
	versionParts     = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)
)

// annotationRange is the range probe_gen must declare for the annotation version v: ">=v <next breaking version" (next minor below 1.0, next major above).
func annotationRange(v string) (string, error) {
	m := versionParts.FindStringSubmatch(v)
	if m == nil {
		return "", fmt.Errorf("version %q is not X.Y.Z", v)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	next := fmt.Sprintf("%d.0.0", major+1)
	if major == 0 {
		next = fmt.Sprintf("0.%d.0", minor+1)
	}
	return fmt.Sprintf(`">=%s <%s"`, v, next), nil
}

// genAnnotationProblem returns what is wrong with the annotation constraint of a probe_gen pubspec, given the annotation package's pubspec.
func genAnnotationProblem(genPubspec, annotationPubspec string) string {
	av := pubVersion.FindStringSubmatch(annotationPubspec)
	if av == nil {
		return "no version in the probe_annotation pubspec"
	}
	want, err := annotationRange(av[1])
	if err != nil {
		return err.Error()
	}
	m := genAnnotationDep.FindStringSubmatch(genPubspec)
	if m == nil {
		return "probe_gen has no flutter_probe_annotation dependency"
	}
	if m[1] != want {
		return fmt.Sprintf("probe_gen asks for flutter_probe_annotation %s; with probe_annotation at %s it must be %s", m[1], av[1], want)
	}
	if !strings.Contains(genPubspec, "dependency_overrides:\n  flutter_probe_annotation:\n    path: ../probe_annotation") {
		return "the dependency_overrides path to ../probe_annotation is gone: development would resolve the annotation package from pub.dev"
	}
	return ""
}

func TestGenAnnotationRangeFollowsTheAnnotationVersion(t *testing.T) {
	if p := genAnnotationProblem(readRepoFile(t, "probe_gen/pubspec.yaml"), readRepoFile(t, "probe_annotation/pubspec.yaml")); p != "" {
		t.Error(p)
	}
}

func TestGenAnnotationRangeCases(t *testing.T) {
	annotation := "name: flutter_probe_annotation\nversion: 0.10.0\n"
	gen := func(constraint string, override bool) string {
		s := "name: flutter_probe_gen\nversion: 0.10.0\ndependencies:\n  analyzer: \">=8.0.0 <14.0.0\"\n  flutter_probe_annotation: " + constraint + "\n  source_gen: ^4.0.0\n\ndev_dependencies:\n  test: ^1.26.0\n"
		if override {
			s += "\ndependency_overrides:\n  flutter_probe_annotation:\n    path: ../probe_annotation\n"
		}
		return s
	}
	for _, c := range []struct {
		name, constraint string
		override         bool
		want             string // a word of the problem, "" for none
	}{
		{"the range of the annotation version", `">=0.10.0 <0.11.0"`, true, ""},
		{"a lower bound below the annotation version", `">=0.9.9 <0.11.0"`, true, "must be"},
		{"a lower bound above it", `">=0.10.1 <0.11.0"`, true, "must be"},
		{"an upper bound that reaches the next minor", `">=0.10.0 <0.12.0"`, true, "must be"},
		{"an upper bound inside the minor", `">=0.10.0 <0.10.5"`, true, "must be"},
		{"a caret", `^0.10.0`, true, "must be"},
		{"the old caret of the published version", `^0.9.9`, true, "must be"},
		{"an exact pin", `0.10.0`, true, "must be"},
		{"any", `any`, true, "must be"},
		{"the override removed", `">=0.10.0 <0.11.0"`, false, "dependency_overrides"},
	} {
		got := genAnnotationProblem(gen(c.constraint, c.override), annotation)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: problem %q, want one containing %q", c.name, got, c.want)
		}
	}
	// The range moves with the annotation version, and above 1.0 it ends at the next major.
	for v, want := range map[string]string{"0.10.0": `">=0.10.0 <0.11.0"`, "0.11.2": `">=0.11.2 <0.12.0"`, "1.2.3": `">=1.2.3 <2.0.0"`} {
		if got, err := annotationRange(v); err != nil || got != want {
			t.Errorf("annotationRange(%s) = %q, %v; want %q", v, got, err, want)
		}
	}
	if _, err := annotationRange("0.10"); err == nil {
		t.Error("a version that is not X.Y.Z must be an error")
	}
}
