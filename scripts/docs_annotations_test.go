package scripts

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// The annotation docs state how many step and selector classes exist and which package versions to install. Those
// numbers go stale silently, so this test derives them from the Dart sources and compares: a step count comes from
// probe_annotation/lib/src/steps.dart, a selector count from selectors.dart, a pin from the pubspec.yaml of the
// package it names. A claim that the compiler type-checks the strings is also refused: ids and labels are plain strings.

var annotationDocs = []string{
	"README.md",
	"probe_annotation/README.md",
	"probe_gen/README.md",
	"docs/wiki/Annotations.md",
	"website/src/content/docs/probescript/annotations.md",
}

var (
	concreteClass = regexp.MustCompile(`(?m)^class \w+ extends \w+`)
	countClaim    = regexp.MustCompile(`\b(\d+) (step|selector) classes\b`)
	pinClaim      = regexp.MustCompile(`(flutter_probe_(?:agent|annotation|gen)): \^(\S+)`)
	pubVersion    = regexp.MustCompile(`(?m)^version: (\S+)`)
	staleClaim    = regexp.MustCompile(`(?i)fully type-checked|type-checked by|type-checks every step|\ball 31\b|\b31 (?:ProbeScript )?(?:verbs|actions|step classes)`)
)

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(snippetRoot, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func TestAnnotationDocsCountsAndPinsMatchSources(t *testing.T) {
	counts := map[string]int{
		"step":     len(concreteClass.FindAllString(readRepoFile(t, "probe_annotation/lib/src/steps.dart"), -1)),
		"selector": len(concreteClass.FindAllString(readRepoFile(t, "probe_annotation/lib/src/selectors.dart"), -1)),
	}
	if counts["step"] < 40 || counts["selector"] < 5 {
		t.Fatalf("the class counts look wrong (%v): the pattern no longer matches the Dart sources", counts)
	}
	pubspecs := map[string]string{
		"flutter_probe_agent":      "probe_agent/pubspec.yaml",
		"flutter_probe_annotation": "probe_annotation/pubspec.yaml",
		"flutter_probe_gen":        "probe_gen/pubspec.yaml",
	}
	versions := map[string]string{}
	for pkg, rel := range pubspecs {
		m := pubVersion.FindStringSubmatch(readRepoFile(t, rel))
		if m == nil {
			t.Fatalf("no version in %s", rel)
		}
		versions[pkg] = m[1]
	}

	claims := 0
	for _, doc := range annotationDocs {
		text := readRepoFile(t, doc)
		for _, m := range countClaim.FindAllStringSubmatch(text, -1) {
			claims++
			if got, _ := strconv.Atoi(m[1]); got != counts[m[2]] {
				t.Errorf("%s says %s %s classes; %s has %d", doc, m[1], m[2], "probe_annotation/lib/src", counts[m[2]])
			}
		}
		for _, m := range pinClaim.FindAllStringSubmatch(text, -1) {
			claims++
			if m[2] != versions[m[1]] {
				t.Errorf("%s pins %s ^%s; %s has version %s", doc, m[1], m[2], pubspecs[m[1]], versions[m[1]])
			}
		}
		if loc := staleClaim.FindString(text); loc != "" {
			t.Errorf("%s still says %q: the analyzer checks the shape of a step, not that an id or label matches a widget", doc, loc)
		}
	}
	if claims < 8 {
		t.Errorf("found only %d count or pin claims in the annotation docs; the docs or the patterns changed", claims)
	}
}

// The docs that state the step count and the pins must keep stating them: a page that loses the claim is not
// checked by the test above.
func TestAnnotationDocsKeepTheCheckedClaims(t *testing.T) {
	for _, doc := range []string{"probe_annotation/README.md", "docs/wiki/Annotations.md", "website/src/content/docs/probescript/annotations.md"} {
		text := readRepoFile(t, doc)
		if !countClaim.MatchString(text) {
			t.Errorf("%s no longer states the step class count", doc)
		}
		if !pinClaim.MatchString(text) {
			t.Errorf("%s no longer has an install snippet", doc)
		}
	}
}
