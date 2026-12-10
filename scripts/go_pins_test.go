package scripts

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The Go version pins. go.mod's go directive is the authority: every other place that
// names the Go version the project builds and checks with must name the same one. The
// places are the nested modules and go.work, the setup-go version of each workflow job,
// the ci-local job table and its "(workflows: ...)" note, the Go archive in the
// Dockerfile, and the docs that state the minimum Go version. A pin that differs from
// go.mod is reported with its file and line. A workflow's go-version-file: go.mod reads
// the authority and is not a pin.
//
// A place that loses its pin is reported as well, so a file that stops naming the
// version cannot drop out of the comparison.

// goPinModules are the go.mod and go.work files. go.mod itself is the authority.
var goPinModules = []string{"go.mod", "studio/go.mod", "tools/probe-convert/go.mod", "go.work"}

// goPinDocs are the docs that state the minimum Go version.
var goPinDocs = []string{
	"README.md",
	"studio/README.md",
	"probe_agent/README.md",
	"website/src/content/docs/getting-started/installation.md",
	"docs/wiki/Development-Setup.md",
}

var (
	goModulePin    = regexp.MustCompile(`(?m)^go ([0-9][0-9.]*)\s*$`)
	goSetupPin     = regexp.MustCompile(`(?m)^\s*go-version:\s*"?([0-9][0-9.]*)"?\s*$`)
	goLocalJobPin  = regexp.MustCompile(`\bgo=([0-9][0-9.]*)`)
	goLocalNotePin = regexp.MustCompile(`\(workflows: ([0-9][0-9.]*)\)`)
	goDockerPin    = regexp.MustCompile(`\bgo([0-9][0-9.]*)\.linux-amd64`)
	goDocPin       = regexp.MustCompile(`\bGo ([0-9][0-9.]*)\+`)
	goDocTablePin  = regexp.MustCompile(`\| Go \| ([0-9][0-9.]*)\+ \|`)
)

// goPinOtherTools name a line that states another tool's Go requirement, not this
// project's pin. The Wails CLI is installed with the project's Go toolchain, but it
// has its own minimum, which its go.mod states.
var goPinOtherTools = []string{"Install Wails CLI once"}

// otherToolLine reports whether the line that holds the byte at offset at is one of goPinOtherTools.
func otherToolLine(b []byte, at int) bool {
	start := bytes.LastIndexByte(b[:at], '\n') + 1
	end := len(b)
	if i := bytes.IndexByte(b[at:], '\n'); i >= 0 {
		end = at + i
	}
	line := string(b[start:end])
	for _, p := range goPinOtherTools {
		if strings.Contains(line, p) {
			return true
		}
	}
	return false
}

// goPinSite is one pin: the file it is in (slash-separated, relative to the root), its
// line, and the version it names.
type goPinSite struct {
	file, value string
	line        int
}

// goPinCheck reads the pins under root. It returns every pin it found and the problems:
// a pin that differs from go.mod, a place with no pin, and a file it cannot read.
func goPinCheck(root string) ([]goPinSite, []string) {
	var sites []goPinSite
	var problems []string

	// scan records the pins of file that match any of the patterns and returns how many it found.
	scan := func(file string, res ...*regexp.Regexp) int {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", file, err))
			return 0
		}
		found := 0
		for _, re := range res {
			for _, m := range re.FindAllSubmatchIndex(b, -1) {
				if otherToolLine(b, m[0]) {
					continue
				}
				line := 1 + strings.Count(string(b[:m[0]]), "\n")
				sites = append(sites, goPinSite{file: file, line: line, value: string(b[m[2]:m[3]])})
				found++
			}
		}
		return found
	}

	authority := ""
	if n := scan("go.mod", goModulePin); n != 1 {
		problems = append(problems, fmt.Sprintf("go.mod: want one go directive, found %d", n))
	} else {
		authority = sites[len(sites)-1].value
	}

	for _, f := range goPinModules {
		if f != "go.mod" && scan(f, goModulePin) == 0 {
			problems = append(problems, f+": no go directive")
		}
	}

	for _, f := range goPinDocs {
		if scan(f, goDocPin, goDocTablePin) == 0 {
			problems = append(problems, f+": no Go version pin")
		}
	}

	workflows, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yml"))
	if err != nil {
		problems = append(problems, err.Error())
	}
	setupSites := 0
	for _, w := range workflows {
		rel, err := filepath.Rel(root, w)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		setupSites += scan(filepath.ToSlash(rel), goSetupPin)
	}
	if setupSites == 0 {
		problems = append(problems, ".github/workflows: no setup-go version pin")
	}

	if scan("scripts/ci-local.sh", goLocalJobPin, goLocalNotePin) == 0 {
		problems = append(problems, "scripts/ci-local.sh: no Go version pin")
	}
	if scan("docker/Dockerfile", goDockerPin) == 0 {
		problems = append(problems, "docker/Dockerfile: no Go archive pin")
	}

	if authority != "" {
		for _, s := range sites {
			if s.value != authority {
				problems = append(problems, fmt.Sprintf("%s:%d: Go %s, go.mod says %s", s.file, s.line, s.value, authority))
			}
		}
	}
	return sites, problems
}

// TestGoPinsAgree fails when a Go version pin in the repository differs from go.mod.
func TestGoPinsAgree(t *testing.T) {
	_, problems := goPinCheck("..")
	if len(problems) > 0 {
		t.Fatalf("Go version pins do not agree with go.mod:\n  %s", strings.Join(problems, "\n  "))
	}
}

// goPinFixture is a tree with one pin in each place the check reads, all at version.
func goPinFixture(version string) map[string]string {
	v := version
	return map[string]string{
		"go.mod":                     "module example.com/probe\n\ngo " + v + "\n",
		"go.work":                    "go " + v + "\n\nuse .\n",
		"studio/go.mod":              "module example.com/probe/studio\n\ngo " + v + "\n",
		"tools/probe-convert/go.mod": "module example.com/probe/tools/probe-convert\n\ngo " + v + "\n",
		".github/workflows/ci.yml": "jobs:\n  build:\n    steps:\n      - uses: actions/setup-go@v7\n" +
			"        with:\n          go-version: \"" + v + "\"\n",
		".github/workflows/release.yml": "jobs:\n  release:\n    steps:\n      - uses: actions/setup-go@v7\n" +
			"        with:\n          go-version-file: go.mod\n",
		"scripts/ci-local.sh": "job build required \"Build\" \"go make\" \"go=" + v + "\" \"ci.yml:build\"\n" +
			"echo \"- go: x (workflows: " + v + ")\"\n",
		"docker/Dockerfile":     "RUN curl -fsSL https://go.dev/dl/go" + v + ".linux-amd64.tar.gz | tar -C /usr/local -xz\n",
		"README.md":             "**Requirements:** Go " + v + "+, Dart 3.3+\n",
		"studio/README.md":      "- Go " + v + "+\n# Install Wails CLI once (wails v2.17.2 needs Go 1.26.0+):\n",
		"probe_agent/README.md": "# Option B: Go install (requires Go " + v + "+)\n",
		"website/src/content/docs/getting-started/installation.md": "### Option C (requires Go " + v + "+)\n",
		"docs/wiki/Development-Setup.md":                           "| Go | " + v + "+ | Build the CLI |\n",
	}
}

// writeGoPinTree writes files under a new temporary directory and returns its path.
func writeGoPinTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestGoPinsMutantsAreCaught changes one pin at a time in a consistent fixture and
// requires the check to fail and to name that file. It also removes a doc's pin and
// requires the missing pin to be reported.
func TestGoPinsMutantsAreCaught(t *testing.T) {
	const good, bad = "1.27.5", "1.27.4"

	fixture := goPinFixture(good)
	if _, problems := goPinCheck(writeGoPinTree(t, fixture)); len(problems) > 0 {
		t.Fatalf("the consistent fixture reports problems: %v", problems)
	}

	for name := range fixture {
		if !strings.Contains(fixture[name], good) {
			continue // a file with no pin of its own (release.yml reads go.mod)
		}
		t.Run(name, func(t *testing.T) {
			mutated := goPinFixture(good)
			mutated[name] = strings.ReplaceAll(mutated[name], good, bad)
			_, problems := goPinCheck(writeGoPinTree(t, mutated))
			if len(problems) == 0 {
				t.Fatalf("%s reads %s and the check passed", name, bad)
			}
			// go.mod is the authority: changing it makes the other pins the differing ones.
			if name == "go.mod" {
				return
			}
			for _, p := range problems {
				if strings.HasPrefix(p, name+":") {
					return
				}
			}
			t.Fatalf("%s reads %s and the check did not name it: %v", name, bad, problems)
		})
	}

	t.Run("missing doc pin", func(t *testing.T) {
		missing := goPinFixture(good)
		missing["README.md"] = "No version is named here.\n"
		_, problems := goPinCheck(writeGoPinTree(t, missing))
		for _, p := range problems {
			if p == "README.md: no Go version pin" {
				return
			}
		}
		t.Fatalf("a doc with no pin was not reported: %v", problems)
	})
}
