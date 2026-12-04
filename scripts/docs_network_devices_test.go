package scripts

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// FP-204: the Genymotion SaaS and Docker-Android recipes. These tests keep the page reachable and honest: it is linked
// from the sidebar, the README, llms.txt, the wiki and the neighbouring CI pages; it says neither recipe was run end to end
// and marks each step; it quotes no price and names no plan; every option it names is a FlutterProbe flag the CLI reference
// documents or one of the vendor options listed below; the example workflows parse, write no secret value, cannot push or
// merge, always stop or remove the device, and are shown on the page verbatim. They do not run the workflows.

const (
	networkAndroidPage = "../website/src/content/docs/ci-cd/genymotion-and-docker-android.md"
	genymotionExample  = "../docs/ci-examples/genymotion-saas.yml"
	dockerExample      = "../docs/ci-examples/docker-android.yml"
)

// Vendor options the page and the workflows may name. Each was read in gmsaas 1.16.1's own --help or in the vendor's
// documentation on 2026-12-04. A new option must be checked the same way before it is added here.
var networkAndroidVendorFlags = map[string]string{
	"--max-run-duration":   "gmsaas instances start --help",
	"--adb-serial-port":    "gmsaas instances adbconnect --help",
	"--stop-when-inactive": "gmsaas instances start --help (deprecated)",
	"--name":               "gmsaas recipes list --help",
	"--source":             "gmsaas recipes list --help",
	"--help":               "gmsaas --help",
}

var probeCommand = regexp.MustCompile(`\bprobe (test|device|validate|doctor)\b`)

type networkAndroidWorkflow struct {
	Name        string            `yaml:"name"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]struct {
		If          string            `yaml:"if"`
		Env         map[string]string `yaml:"env"`
		Permissions map[string]string `yaml:"permissions"`
		Steps       []struct {
			Name string `yaml:"name"`
			If   string `yaml:"if"`
			Uses string `yaml:"uses"`
			Run  string `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func loadNetworkAndroid(t *testing.T, path string) (string, networkAndroidWorkflow) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wf networkAndroidWorkflow
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatalf("%s does not parse: %v", path, err)
	}
	return string(b), wf
}

func TestNetworkAndroidPageIsLinked(t *testing.T) {
	for _, f := range []struct{ path, want string }{
		{"../website/astro.config.mjs", "ci-cd/genymotion-and-docker-android"},
		{"../website/public/llms.txt", "ci-cd/genymotion-and-docker-android"},
		{"../README.md", "ci-cd/genymotion-and-docker-android"},
		{"../website/src/content/docs/ci-cd/github-actions.md", "/ci-cd/genymotion-and-docker-android/"},
		{"../website/src/content/docs/ci-cd/self-hosted-device-lab.md", "/ci-cd/genymotion-and-docker-android/"},
		{"../website/src/content/docs/comparisons/switching-from-maestro-cloud.md", "/ci-cd/genymotion-and-docker-android/"},
		{"../docs/wiki/_Sidebar.md", "Genymotion-And-Docker-Android"},
		{"../docs/wiki/Home.md", "Genymotion-And-Docker-Android"},
		{"../docs/wiki/Switching-From-Maestro-Cloud.md", "Genymotion-And-Docker-Android"},
		{"../docs/wiki/Genymotion-And-Docker-Android.md", "flutterprobe.dev/ci-cd/genymotion-and-docker-android/"},
		{"../CHANGELOG.md", "FP-204"},
	} {
		if !strings.Contains(readFileForTest(t, f.path), f.want) {
			t.Errorf("%s does not mention %s", f.path, f.want)
		}
	}
	if _, err := os.Stat("../docs/wiki/Genymotion-And-Docker-Android.md"); err != nil {
		t.Error(err)
	}
}

func TestNetworkAndroidPageIsHonest(t *testing.T) {
	page := readFileForTest(t, networkAndroidPage)
	for _, want := range []string{
		"Neither recipe has been run end to end",
		"Verified against the vendor's docs",
		"Untested",
		"2026-12-04",
		"gmsaas instances start",
		"gmsaas instances adbconnect",
		"gmsaas instances stop",
		"GENYMOTION_API_TOKEN",
		"budtmo/docker-android:emulator_14.0",
		"/dev/kvm",
		"linux/amd64",
		"emulator-NNNN",
		"telemetry",
		"Telemetry",
	} {
		if !strings.Contains(page, want) && !strings.Contains(strings.ToLower(page), strings.ToLower(want)) {
			t.Errorf("the page must contain %q", want)
		}
	}
	// Nothing on the page may claim a run that did not happen.
	for _, bad := range []string{"Verified by a run", "Run on a named device", ":latest", "emulator_latest"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page must not contain %q", bad)
		}
	}
	// Public text: no price and no plan name.
	price := regexp.MustCompile(`(?i)[$€£]\s?\d|\b\d+\s?(usd|eur)\b|per (month|minute|seat|hour)|/\s?(mo|month|min|hour)\b`)
	if m := price.FindString(page); m != "" {
		t.Errorf("the page must quote no price, found %q", m)
	}
	for _, bad := range []string{"Team plan", "Scale plan", "Free plan"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page must not contain %q", bad)
		}
	}
}

// Every long option in the page and the workflows is a FlutterProbe flag the CLI reference documents, or a vendor option
// that was checked (listed above). A flag that is in neither is an invention or a typo.
func TestNetworkAndroidOptionsAreKnown(t *testing.T) {
	ref := readFileForTest(t, "../website/src/content/docs/tools/cli-reference.md")
	flag := regexp.MustCompile(`(?:^|[\s` + "`" + `(])(--[a-z][a-z0-9-]*)`)
	seen := 0
	for _, path := range []string{networkAndroidPage, genymotionExample, dockerExample} {
		for _, line := range strings.Split(readFileForTest(t, path), "\n") {
			// Only lines that name a probe or gmsaas command: curl, udevadm and docker options are not ours to check.
			if strings.HasPrefix(strings.TrimSpace(line), "#") || !(strings.Contains(line, "gmsaas") || probeCommand.MatchString(line)) {
				continue
			}
			for _, m := range flag.FindAllStringSubmatch(line, -1) {
				seen++
				if _, ok := networkAndroidVendorFlags[m[1]]; ok {
					continue
				}
				if !strings.Contains(ref, m[1]) {
					t.Errorf("%s names %s, which is neither in the CLI reference nor a checked vendor option", path, m[1])
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no option was found; the check is not looking at the files")
	}
}

func TestNetworkAndroidExamplesParseAndAreSafe(t *testing.T) {
	for _, path := range []string{genymotionExample, dockerExample} {
		raw, wf := loadNetworkAndroid(t, path)
		if wf.Name == "" {
			t.Errorf("%s has no name", path)
		}
		job, ok := wf.Jobs["probe"]
		if !ok || len(job.Steps) == 0 {
			t.Fatalf("%s has no probe job with steps", path)
		}
		if wf.Permissions["contents"] != "read" {
			t.Errorf("%s: workflow permissions.contents = %q, want read", path, wf.Permissions["contents"])
		}
		for perm, level := range job.Permissions {
			if level == "write" {
				t.Errorf("%s: job has %s: write; the token must only read", path, perm)
			}
		}
		var exec strings.Builder
		for _, s := range job.Steps {
			exec.WriteString("uses: " + s.Uses + "\n" + s.Run + "\n")
		}
		for _, c := range agentCIForbidden {
			if regexp.MustCompile(c.pattern).MatchString(exec.String()) {
				t.Errorf("%s has %s in a step", path, c.name)
			}
		}
		// A secret reference is a placeholder, never a literal or a name taken from a real project.
		for _, pat := range []string{`sk-[A-Za-z0-9_-]{16,}`, `ghp_[A-Za-z0-9]{20,}`, `github_pat_[A-Za-z0-9_]{20,}`, `://[^\s/$:@]+:[^\s/$:@]+@`} {
			if regexp.MustCompile(pat).MatchString(raw) {
				t.Errorf("%s contains something that looks like a secret (%s)", path, pat)
			}
		}
		for _, m := range regexp.MustCompile(`secrets\.([A-Z0-9_]+)`).FindAllStringSubmatch(raw, -1) {
			if !strings.HasSuffix(m[1], "_SECRET_NAME") {
				t.Errorf("%s: secrets.%s is not a placeholder name ending in _SECRET_NAME", path, m[1])
			}
		}
		for k, v := range job.Env {
			if regexp.MustCompile(`(TOKEN|SECRET|PASSWORD|KEY)`).MatchString(k) && !strings.Contains(v, "${{") {
				t.Errorf("%s: env %s is set to a literal, not to a ${{ }} reference", path, k)
			}
		}
		// The last step always runs, so a failed test cannot leave a device running.
		last := job.Steps[len(job.Steps)-1]
		if !strings.Contains(last.If, "always()") {
			t.Errorf("%s: the last step must run `if: always()`, has %q", path, last.If)
		}
		if _, err := os.Stat("../.github/workflows/" + path[strings.LastIndex(path, "/")+1:]); err == nil {
			t.Errorf("%s must not be installed under .github/workflows in this repository", path)
		}
	}
}

func TestNetworkAndroidGenymotionExample(t *testing.T) {
	raw, wf := loadNetworkAndroid(t, genymotionExample)
	job := wf.Jobs["probe"]
	last := job.Steps[len(job.Steps)-1]
	if !strings.Contains(last.Run, "gmsaas instances stop") {
		t.Error("the last step must run gmsaas instances stop")
	}
	for _, want := range []string{
		"--max-run-duration", // a crashed job cannot leave a device running
		"gmsaas instances adbconnect --adb-serial-port",
		"GENYMOTION_API_TOKEN: ${{ secrets.",
		"gmsaas config set android-sdk-path",
		"github.event.pull_request.head.repo.full_name == github.repository", // a fork gets no secret and starts no device
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("the Genymotion workflow must contain %q", want)
		}
	}
	if !strings.Contains(job.If, "head.repo.full_name") {
		t.Error("the job must skip pull requests from forks")
	}
}

func TestNetworkAndroidDockerExample(t *testing.T) {
	raw, wf := loadNetworkAndroid(t, dockerExample)
	job := wf.Jobs["probe"]
	last := job.Steps[len(job.Steps)-1]
	if !strings.Contains(last.Run, "docker rm -f") {
		t.Error("the last step must remove the container")
	}
	image := regexp.MustCompile(`budtmo/docker-android:(\S+)`).FindStringSubmatch(raw)
	if image == nil {
		t.Fatal("the workflow names no budtmo/docker-android image")
	}
	if !regexp.MustCompile(`^emulator_\d+\.\d+`).MatchString(image[1]) {
		t.Errorf("the image tag %q must be a pinned Android version tag", image[1])
	}
	for _, want := range []string{"--device /dev/kvm", "-p 5555:5555", "adb connect", "sys.boot_completed"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the Docker workflow must contain %q", want)
		}
	}
}

func TestNetworkAndroidPageShowsTheWorkflows(t *testing.T) {
	page := readFileForTest(t, networkAndroidPage)
	for _, path := range []string{genymotionExample, dockerExample} {
		raw, _ := loadNetworkAndroid(t, path)
		if !strings.Contains(page, "```yaml\n"+raw+"```") {
			t.Errorf("the page does not contain %s verbatim", path)
		}
	}
}

func TestNetworkAndroidPageLinksResolve(t *testing.T) {
	page := readFileForTest(t, networkAndroidPage)
	docs := "../website/src/content/docs"
	links := regexp.MustCompile(`\]\(/([a-z-]+/[a-z0-9-]+)/(#[a-z0-9-]+)?\)`).FindAllStringSubmatch(page, -1)
	if len(links) == 0 {
		t.Fatal("the page links to no docs page; the check is not looking at it")
	}
	for _, m := range links {
		body := readFileForTest(t, docs+"/"+m[1]+".md")
		if m[2] == "" {
			continue
		}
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
