package scripts

import (
	"regexp"
	"strings"
	"testing"
)

// FP-202: the self-hosted device lab runbook. These tests keep it reachable and honest: it is linked from the sidebar, the
// README, llms.txt, the wiki and the CI and Maestro Cloud pages; it says the lab as a whole is untested and marks each step; it
// quotes no price and names no plan; and every `--flag` it names is one the CLI reference documents.

const deviceLabPage = "../website/src/content/docs/ci-cd/self-hosted-device-lab.md"

func TestDeviceLabPageIsLinked(t *testing.T) {
	for _, f := range []struct{ path, want string }{
		{"../website/astro.config.mjs", "ci-cd/self-hosted-device-lab"},
		{"../website/public/llms.txt", "ci-cd/self-hosted-device-lab"},
		{"../README.md", "ci-cd/self-hosted-device-lab"},
		{"../website/src/content/docs/ci-cd/github-actions.md", "/ci-cd/self-hosted-device-lab/"},
		{"../website/src/content/docs/comparisons/switching-from-maestro-cloud.md", "/ci-cd/self-hosted-device-lab/"},
		{"../docs/wiki/_Sidebar.md", "Self-Hosted-Device-Lab"},
		{"../docs/wiki/Home.md", "Self-Hosted-Device-Lab"},
		{"../docs/wiki/Switching-From-Maestro-Cloud.md", "Self-Hosted-Device-Lab"},
		{"../docs/wiki/Self-Hosted-Device-Lab.md", "flutterprobe.dev/ci-cd/self-hosted-device-lab/"},
		{"../CHANGELOG.md", "FP-202"},
	} {
		if !strings.Contains(readFileForTest(t, f.path), f.want) {
			t.Errorf("%s does not mention %s", f.path, f.want)
		}
	}
}

func TestDeviceLabPageIsHonest(t *testing.T) {
	page := readFileForTest(t, deviceLabPage)
	for _, want := range []string{
		"has not been run by this project",
		"Verified in the repository",
		"Untested",
		"WiFi",
		"--host",
		"--token",
		"adb tcpip",
		"self-hosted",
		"Auto-Lock",
		"--clear-data-before-each-test",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page must contain %q", want)
		}
	}
	price := regexp.MustCompile(`(?i)[$€£]\s?\d|\b\d+\s?(usd|eur)\b|per (month|minute|seat)|/\s?(mo|month|min)\b`)
	if m := price.FindString(page); m != "" {
		t.Errorf("the page must quote no price, found %q", m)
	}
	for _, bad := range []string{"Team plan", "Scale plan", "Free plan", "water-sip", "Water Sip", "NECT"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page must not contain %q", bad)
		}
	}
}

func TestDeviceLabPageFlagsExist(t *testing.T) {
	page := readFileForTest(t, deviceLabPage)
	ref := readFileForTest(t, "../website/src/content/docs/tools/cli-reference.md")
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

func TestDeviceLabPageLinksResolve(t *testing.T) {
	page := readFileForTest(t, deviceLabPage)
	docs := "../website/src/content/docs"
	for _, m := range regexp.MustCompile(`\]\(/([a-z-]+/[a-z0-9-]+)/(#[a-z0-9-]+)?\)`).FindAllStringSubmatch(page, -1) {
		target := docs + "/" + m[1] + ".md"
		body := readFileForTest(t, target)
		if m[2] == "" {
			continue
		}
		// An anchor must match a heading of the target page.
		found := false
		for _, h := range regexp.MustCompile(`(?m)^#{1,6} (.+)$`).FindAllStringSubmatch(body, -1) {
			if "#"+slugifyHeading(h[1]) == m[2] {
				found = true
			}
		}
		if !found {
			t.Errorf("the page links to %s%s, which has no such heading", m[1], m[2])
		}
	}
}

// slugifyHeading follows GitHub-style slugs, which Astro uses: lowercase, punctuation dropped, spaces to hyphens.
func slugifyHeading(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = regexp.MustCompile("[`*:()/,.]").ReplaceAllString(h, "")
	return strings.ReplaceAll(h, " ", "-")
}
