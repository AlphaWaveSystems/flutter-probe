package scripts

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The macOS minimum of the macOS binaries (probe, probe-mcp and Studio). Go 1.27 requires macOS 13, so from this release on the
// Studio docs state it as "macOS N ... or later", and each Studio app bundle's LSMinimumSystemVersion is that version with a .0.

// macOSMinimumDoc is the Studio page whose system requirements state the minimum.
const macOSMinimumDoc = "website/src/content/docs/tools/studio.md"

// macOSMinimumPlists are the Studio app bundle plists, whose LSMinimumSystemVersion is the lowest macOS the app starts on.
var macOSMinimumPlists = []string{"studio/build/darwin/Info.plist", "studio/build/darwin/Info.dev.plist"}

var (
	macOSDocLine      = regexp.MustCompile(`(?m)^- macOS ([0-9]+)\b[^\n]*\bor later`)
	macOSPlistMinimum = regexp.MustCompile(`<key>LSMinimumSystemVersion</key>\s*<string>([^<]*)</string>`)
)

// macOSMinimumCheck returns the problems: a plist whose LSMinimumSystemVersion is not the documented minimum with .0, a plist with
// no LSMinimumSystemVersion, a file it cannot read, and a docs page with no "macOS N ... or later" line.
func macOSMinimumCheck(root string) []string {
	var problems []string
	doc, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(macOSMinimumDoc)))
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", macOSMinimumDoc, err)}
	}
	m := macOSDocLine.FindSubmatch(doc)
	if m == nil {
		return []string{macOSMinimumDoc + ": no \"macOS N ... or later\" line in the system requirements"}
	}
	want := string(m[1]) + ".0"
	for _, f := range macOSMinimumPlists {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", f, err))
			continue
		}
		v := macOSPlistMinimum.FindSubmatch(b)
		switch {
		case v == nil:
			problems = append(problems, f+": no LSMinimumSystemVersion")
		case string(v[1]) != want:
			problems = append(problems, fmt.Sprintf("%s: LSMinimumSystemVersion %s, but %s documents macOS %s", f, v[1], macOSMinimumDoc, m[1]))
		}
	}
	return problems
}

// TestMacOSMinimumAgrees fails when the Studio plists and the Studio docs name different macOS minimums.
func TestMacOSMinimumAgrees(t *testing.T) {
	if problems := macOSMinimumCheck(".."); len(problems) > 0 {
		t.Fatalf("the macOS minimum is not the same in the plists and the docs:\n  %s", strings.Join(problems, "\n  "))
	}
}

// macOSPlistXML is an Info.plist that states value as its LSMinimumSystemVersion.
func macOSPlistXML(value string) string {
	return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\">\n<dict>\n" +
		"        <key>LSMinimumSystemVersion</key>\n        <string>" + value + "</string>\n</dict>\n</plist>\n"
}

// macOSMinimumFixture is a tree with both plists at the given values and a system-requirements line of doc.
func macOSMinimumFixture(plist, dev, doc string) map[string]string {
	return map[string]string{
		"studio/build/darwin/Info.plist":     macOSPlistXML(plist),
		"studio/build/darwin/Info.dev.plist": macOSPlistXML(dev),
		macOSMinimumDoc:                      "## System requirements\n\n" + doc + ", Windows 10/11, or a recent Linux distribution\n",
	}
}

// TestMacOSMinimumMutantsAreCaught changes one place at a time in a consistent fixture and requires the check to name that file.
func TestMacOSMinimumMutantsAreCaught(t *testing.T) {
	const doc = "- macOS 13 (Ventura) or later (Apple Silicon or Intel)"

	if problems := macOSMinimumCheck(writeGoPinTree(t, macOSMinimumFixture("13.0", "13.0", doc))); len(problems) > 0 {
		t.Fatalf("the consistent fixture reports problems: %v", problems)
	}

	withoutKey := macOSMinimumFixture("13.0", "13.0", doc)
	withoutKey["studio/build/darwin/Info.plist"] = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\">\n<dict>\n</dict>\n</plist>\n"

	cases := []struct {
		name  string
		files map[string]string
		named string
	}{
		{"plist below the minimum", macOSMinimumFixture("10.13.0", "13.0", doc), "studio/build/darwin/Info.plist"},
		{"dev plist below the minimum", macOSMinimumFixture("13.0", "12.0", doc), "studio/build/darwin/Info.dev.plist"},
		{"docs still say macOS 11+", macOSMinimumFixture("13.0", "13.0", "- macOS 11+ (Apple Silicon or Intel)"), macOSMinimumDoc},
		{"plist without the key", withoutKey, "studio/build/darwin/Info.plist"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			problems := macOSMinimumCheck(writeGoPinTree(t, c.files))
			for _, p := range problems {
				if strings.HasPrefix(p, c.named+":") {
					return
				}
			}
			t.Fatalf("%s: the check did not name %s: %v", c.name, c.named, problems)
		})
	}
}
