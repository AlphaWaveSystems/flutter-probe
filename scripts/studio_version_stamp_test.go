package scripts

import (
	"regexp"
	"strings"
	"testing"
)

// Studio compares its own version with the agent's at connect (studio/version_check.go). A Studio built without the version stamp is a development build,
// which skips the check without a word, so the release build must carry it: the `wails build` of the release workflow sets main.Version, the variable
// studio/main.go declares. If either side is renamed or dropped, released Studios would silently stop warning.

func TestTheStudioReleaseBuildStampsItsVersion(t *testing.T) {
	workflow := readRepoFile(t, ".github/workflows/release.yml")
	var builds []string
	for _, line := range strings.Split(workflow, "\n") {
		if strings.Contains(line, "wails build") {
			builds = append(builds, line)
		}
	}
	if len(builds) == 0 {
		t.Fatal("the release workflow has no `wails build` line: Studio is no longer built there, or the line moved; update this test with it")
	}
	stamp := regexp.MustCompile(`-ldflags\s+"[^"]*-X\s+main\.Version=\$\{VERSION\}[^"]*"`)
	for _, b := range builds {
		if !stamp.MatchString(b) {
			t.Errorf("a Studio release build does not set main.Version from the release version, so the build would skip the agent version check: %s", strings.TrimSpace(b))
		}
	}
	if !regexp.MustCompile(`(?m)^var Version = "dev"`).MatchString(readRepoFile(t, "studio/main.go")) {
		t.Error(`studio/main.go no longer declares var Version = "dev": the -X main.Version stamp has nothing to set`)
	}
}
