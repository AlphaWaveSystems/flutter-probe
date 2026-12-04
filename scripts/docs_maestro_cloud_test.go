package scripts

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// FP-203: the "Switching from Maestro Cloud" page says what to use instead of Maestro Cloud. These tests keep it honest and
// reachable: it is linked from the sidebar, the README, llms.txt, the wiki and the pages that talk about CI and farms; it says
// there is no hosted run service and marks each path with a status; it quotes no price; and every `--flag` it names is a flag
// the CLI reference documents.

const maestroCloudPage = "../website/src/content/docs/comparisons/switching-from-maestro-cloud.md"

func readFileForTest(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMaestroCloudPageIsLinked(t *testing.T) {
	for _, f := range []struct{ path, want string }{
		{"../website/astro.config.mjs", "comparisons/switching-from-maestro-cloud"},
		{"../website/public/llms.txt", "comparisons/switching-from-maestro-cloud"},
		{"../README.md", "comparisons/switching-from-maestro-cloud"},
		{"../website/src/content/docs/ci-cd/github-actions.md", "/comparisons/switching-from-maestro-cloud/"},
		{"../website/src/content/docs/tools/cloud-farms.md", "/comparisons/switching-from-maestro-cloud/"},
		{"../website/src/content/docs/comparisons/switching-from-maestro.md", "/comparisons/switching-from-maestro-cloud/"},
		{"../docs/wiki/_Sidebar.md", "Switching-From-Maestro-Cloud"},
		{"../docs/wiki/Home.md", "Switching-From-Maestro-Cloud"},
		{"../docs/wiki/Switching-From-Maestro-Cloud.md", "flutterprobe.dev/comparisons/switching-from-maestro-cloud/"},
		{"../CHANGELOG.md", "FP-203"},
	} {
		if !strings.Contains(readFileForTest(t, f.path), f.want) {
			t.Errorf("%s does not mention %s", f.path, f.want)
		}
	}
}

func TestMaestroCloudPageIsHonest(t *testing.T) {
	page := readFileForTest(t, maestroCloudPage)
	for _, want := range []string{
		"no hosted run service",
		"Tested path",
		"Documented, not re-run",
		"Implemented, not verified",
		"Gap",
		"relay",
		"not in the repository",
		"2027-09-30",
		"not a FlutterProbe provider",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page must contain %q", want)
		}
	}
	// No price: a currency amount or a per-month/per-minute rate would need a vendor page and a date.
	price := regexp.MustCompile(`(?i)[$€£]\s?\d|\b\d+\s?(usd|eur)\b|per (month|minute|seat)|/\s?(mo|month|min)\b`)
	if m := price.FindString(page); m != "" {
		t.Errorf("the page must quote no price, found %q", m)
	}
	// Public text: nothing that names a plan.
	for _, bad := range []string{"Team plan", "Scale plan", "Free plan"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page must not name a plan: %q", bad)
		}
	}
}

func TestMaestroCloudPageFlagsExist(t *testing.T) {
	page := readFileForTest(t, maestroCloudPage)
	ref := readFileForTest(t, "../website/src/content/docs/tools/cli-reference.md") +
		readFileForTest(t, "../website/src/content/docs/ci-cd/github-actions.md") +
		readFileForTest(t, "../website/src/content/docs/comparisons/switching-from-maestro.md")
	flags := regexp.MustCompile("`(--[a-z][a-z-]*)").FindAllStringSubmatch(page, -1)
	if len(flags) == 0 {
		t.Fatal("the page names no flag; the check is not looking at it")
	}
	for _, m := range flags {
		if !strings.Contains(ref, m[1]) {
			t.Errorf("the page names %s, which the CLI reference does not document", m[1])
		}
	}
}
