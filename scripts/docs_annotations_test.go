package scripts

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// installPages are the website pages, besides the annotations page, that carry a `flutter_probe_agent: ^X.Y.Z` line: the install guide, the agent page and the
// login tutorial. This test did not read them, so one could stay at an old version unnoticed.
var installPages = []string{
	"website/src/content/docs/getting-started/installation.md",
	"website/src/content/docs/tools/agent.md",
	"website/src/content/docs/tutorials/flutter-login-test.md",
}

// pinDocs are the pages whose install snippets are checked: the annotation docs, the agent's README and the install pages.
var pinDocs = append(append([]string{"probe_agent/README.md"}, annotationDocs...), installPages...)

// packageReadmes ship inside their package, so pub.dev shows each of them for that very version: they name the version they ship with, with no allowance.
// Every other page is served from the repository or the website and may keep what pub.dev has until the new version is published.
var packageReadmes = map[string]bool{
	"probe_agent/README.md":      true,
	"probe_annotation/README.md": true,
	"probe_gen/README.md":        true,
}

var (
	concreteClass = regexp.MustCompile(`(?m)^class \w+ extends \w+`)
	countClaim    = regexp.MustCompile(`\b(\d+) (step|selector) classes\b`)
	pinClaim      = regexp.MustCompile(`(flutter_probe_(?:agent|annotation|gen)): \^(\S+)`)
	pubVersion    = regexp.MustCompile(`(?m)^version: (\S+)`)
	pkgRelease    = regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+) - `)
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

	// An install snippet is moved to a new version only after the package is on pub.dev (docs/ops/release-pipeline.md, "Install snippets"): a snippet ahead
	// of pub.dev makes `flutter pub get` fail for every new user. So until then it may name the release before the one the pubspec carries, which is the
	// one the package's changelog lists next. This holds for the agent, the annotation package and the generator alike.
	changelogs := map[string]string{
		"flutter_probe_agent":      "probe_agent/CHANGELOG.md",
		"flutter_probe_annotation": "probe_annotation/CHANGELOG.md",
		"flutter_probe_gen":        "probe_gen/CHANGELOG.md",
	}
	allowed := map[string][]string{}
	for pkg, v := range versions {
		allowed[pkg] = allowedPins(v, readRepoFile(t, changelogs[pkg]))
	}

	claims := 0
	for _, doc := range pinDocs {
		text := readRepoFile(t, doc)
		for _, m := range countClaim.FindAllStringSubmatch(text, -1) {
			claims++
			if got, _ := strconv.Atoi(m[1]); got != counts[m[2]] {
				t.Errorf("%s says %s %s classes; %s has %d", doc, m[1], m[2], "probe_annotation/lib/src", counts[m[2]])
			}
		}
		for _, m := range pinClaim.FindAllStringSubmatch(text, -1) {
			claims++
			if !pinAllowedIn(doc, m[2], versions[m[1]], allowed[m[1]]) {
				t.Errorf("%s pins %s ^%s; %s has version %s (allowed there: %v)", doc, m[1], m[2], pubspecs[m[1]], versions[m[1]], pinsAllowedIn(doc, versions[m[1]], allowed[m[1]]))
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

// An install page that loses its agent line is not checked by the pin test, so it must keep one.
func TestInstallPagesKeepTheirAgentSnippet(t *testing.T) {
	for _, doc := range installPages {
		found := false
		for _, m := range pinClaim.FindAllStringSubmatch(readRepoFile(t, doc), -1) {
			found = found || m[1] == "flutter_probe_agent"
		}
		if !found {
			t.Errorf("%s has no flutter_probe_agent install snippet; the pin test no longer reads it", doc)
		}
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

// pinsAllowedIn is what the install snippet of a package may name on a page: the version of the package's pubspec alone in a package README, and in any
// other page what allowedPins says.
func pinsAllowedIn(doc, pubspecVersion string, allowed []string) []string {
	if packageReadmes[doc] {
		return []string{pubspecVersion}
	}
	return allowed
}

func pinAllowedIn(doc, pin, pubspecVersion string, allowed []string) bool {
	return slices.Contains(pinsAllowedIn(doc, pubspecVersion, allowed), pin)
}

// A package README that is not checked, or that lost its install snippet, would stay at an old version unnoticed.
func TestEveryPackageReadmeIsCheckedAndHasASnippet(t *testing.T) {
	for doc := range packageReadmes {
		if !slices.Contains(pinDocs, doc) {
			t.Errorf("%s is not among the pages whose install snippets are checked", doc)
		}
		if !pinClaim.MatchString(readRepoFile(t, doc)) {
			t.Errorf("%s has no install snippet naming its package version", doc)
		}
	}
}

func TestPackageReadmesNameTheirOwnVersionAndOtherPagesMayLag(t *testing.T) {
	// 0.35.0 is the pubspec version; the changelog's release before it is 0.34.0 (agent) or 0.9.9 (the generator packages).
	agent := allowedPins("0.35.0", "## 0.35.0 - 2026-12-08\n## 0.34.0 - 2026-12-05\n")
	gen := allowedPins("0.35.0", "## 0.35.0 - 2026-12-08\n## 0.9.9 - 2026-05-13\n")
	for _, c := range []struct {
		name, doc, pkg, pin string
		allowed             []string
		want                bool
	}{
		{"agent README at its own version", "probe_agent/README.md", "flutter_probe_agent", "0.35.0", agent, true},
		{"agent README at the previous version", "probe_agent/README.md", "flutter_probe_agent", "0.34.0", agent, false},
		{"annotation README at the previous version", "probe_annotation/README.md", "flutter_probe_annotation", "0.9.9", gen, false},
		{"annotation README names the agent at the previous version", "probe_annotation/README.md", "flutter_probe_agent", "0.34.0", agent, false},
		{"gen README at its own version", "probe_gen/README.md", "flutter_probe_gen", "0.35.0", gen, true},
		{"gen README at the previous version", "probe_gen/README.md", "flutter_probe_gen", "0.9.9", gen, false},
		{"website page at the previous version", "website/src/content/docs/probescript/annotations.md", "flutter_probe_annotation", "0.9.9", gen, true},
		{"website page, agent at the previous version", "website/src/content/docs/tools/agent.md", "flutter_probe_agent", "0.34.0", agent, true},
		{"website page, agent two releases back", "website/src/content/docs/tools/agent.md", "flutter_probe_agent", "0.33.0", agent, false},
		{"root README ahead of the pubspec", "README.md", "flutter_probe_gen", "0.36.0", gen, false},
	} {
		if got := pinAllowedIn(c.doc, c.pin, "0.35.0", c.allowed); got != c.want {
			t.Errorf("%s: allowed = %v, want %v", c.name, got, c.want)
		}
	}
}

// allowedPins is what an install snippet of a package may name: the pubspec's version, and, when the changelog's newest release is that version, the release
// before it (the one pub.dev serves until the new version is published).
func allowedPins(pubspecVersion, changelog string) []string {
	pins := []string{pubspecVersion}
	if rel := pkgRelease.FindAllStringSubmatch(changelog, -1); len(rel) >= 2 && rel[0][1] == pubspecVersion {
		pins = append(pins, rel[1][1])
	}
	return pins
}

func TestAllowedPins(t *testing.T) {
	log := "## [Unreleased]\n## 0.35.0 - 2026-12-08\n## 0.34.0 - 2026-12-05\n## 0.33.0 - 2026-12-04\n"
	for name, c := range map[string]struct {
		pubspec, changelog string
		want               []string
	}{
		"the new version and the release before it": {"0.35.0", log, []string{"0.35.0", "0.34.0"}},
		"a pubspec the changelog has not released":  {"0.36.0", log, []string{"0.36.0"}},
		"an older pubspec than the changelog head":  {"0.34.0", log, []string{"0.34.0"}},
		"only one release in the changelog":         {"0.35.0", "## 0.35.0 - 2026-12-08\n", []string{"0.35.0"}},
		"the generator packages after 0.9.9":        {"0.35.0", "# Changelog\n\n## 0.35.0 - 2026-12-08\n- x\n\n## 0.9.9 - 2026-05-13\n- y\n", []string{"0.35.0", "0.9.9"}},
	} {
		if got := allowedPins(c.pubspec, c.changelog); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A snippet may name the release before the pubspec's version, and nothing else: a pin two minors back, or one ahead of the pubspec, fails.
func TestSnippetMayLagByOneReleaseOnly(t *testing.T) {
	rel := pkgRelease.FindAllStringSubmatch("## 0.35.0 - 2026-12-08\n- x\n## 0.34.0 - 2026-12-05\n- y\n## 0.33.0 - 2026-12-04\n", -1)
	if len(rel) != 3 || rel[0][1] != "0.35.0" || rel[1][1] != "0.34.0" {
		t.Fatalf("the heading pattern reads %v", rel)
	}
	if rel := pkgRelease.FindAllStringSubmatch("## 0.35.0\n## [Unreleased]\n", -1); len(rel) != 0 {
		t.Errorf("a heading with no date was read as a release: %v", rel)
	}
}
