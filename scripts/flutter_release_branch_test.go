package scripts

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The tests run scripts/flutter-release-branch.sh on the manifest and log fixtures in testdata/flutter-release. The
// decisions are the ones the release-branch workflow acts on: a new stable release, one already in the log, one whose
// branch exists, a patch release next to an older branch, a malformed version, a manifest with no stable release. The
// stub entry, its TODO check and the pull request body are covered too. Files the script writes are copies in a
// temporary folder: the fixtures are never changed.

const releaseFixtures = "testdata/flutter-release/"

type scriptRun struct {
	stdout, stderr string
	code           int
}

// runReleaseScript runs the script with args in the scripts folder (the test's working directory) and returns what it wrote.
func runReleaseScript(t *testing.T, args ...string) scriptRun {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Fatal("the release-branch script needs jq, which is not installed here")
	}
	cmd := exec.Command("bash", append([]string{"flutter-release-branch.sh"}, args...)...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return scriptRun{stdout: out.String(), stderr: errOut.String(), code: code}
}

// decision parses the key=value lines that decide prints.
func decision(t *testing.T, out string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("decide printed a line that is not key=value: %q", line)
		}
		m[k] = v
	}
	return m
}

// copyFixture copies a fixture into a temporary folder and returns the copy's path.
func copyFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(releaseFixtures + name)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func expectDecision(t *testing.T, manifest, log, branches string, want map[string]string) {
	t.Helper()
	r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+log, releaseFixtures+branches)
	got := decision(t, r.stdout)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s = %q, want %q (stdout %q, stderr %q)", manifest, k, got[k], v, r.stdout, r.stderr)
		}
	}
}

// A new stable release that is not in the log and has no branch is created, with its Dart version and date from the manifest.
func TestReleaseBranchNewStableIsCreated(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-none.txt", map[string]string{
		"action": "create", "reason": "new-stable", "version": "3.50.2", "dart": "3.14.2",
		"date": "2026-12-05", "older": "",
	})
}

// The stable release is in the log already: nothing is created, whatever branches exist.
func TestReleaseBranchLoggedVersionIsLeftAlone(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-logged.md", "branches-none.txt", map[string]string{
		"action": "none", "reason": "logged",
	})
}

// A branch for the version exists (the one made by hand, or one left by an earlier run): the version is left alone. Other
// branches in the listing do not count, and a branch named by ls-remote output counts.
func TestReleaseBranchExistingBranchIsLeftAlone(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-has-3.50.2.txt", map[string]string{
		"action": "none", "reason": "branch-exists",
	})
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-mixed.txt", map[string]string{
		"action": "none", "reason": "branch-exists",
	})
}

// A patch release gets its own branch and names the older release branch, so the workflow can say on that pull request
// that a newer patch exists.
func TestReleaseBranchPatchReleaseNamesTheOlderBranch(t *testing.T) {
	expectDecision(t, "manifest-patch.json", "log-logged.md", "branches-has-3.50.2.txt", map[string]string{
		"action": "create", "version": "3.50.3", "older": "3.50.2",
	})
}

// A version that is not x.y.z is an error and exits non-zero: nothing is created.
func TestReleaseBranchMalformedVersionIsAnError(t *testing.T) {
	r := runReleaseScript(t, "decide", releaseFixtures+"manifest-malformed.json", releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-none.txt")
	if r.code == 0 {
		t.Fatalf("a malformed version exited 0 (stdout %q)", r.stdout)
	}
	if got := decision(t, r.stdout)["action"]; got != "error" {
		t.Errorf("action = %q, want error", got)
	}
}

// A manifest that names no stable release, pre-releases only or a stable hash with no entry, creates nothing and is not
// an error: there is no stable release to make a branch for.
func TestReleaseBranchPreReleaseOnlyCreatesNothing(t *testing.T) {
	for _, manifest := range []string{"manifest-prerelease-only.json", "manifest-no-stable-entry.json"} {
		r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-none.txt")
		if r.code != 0 {
			t.Errorf("%s: exit %d, want 0 (stderr %q)", manifest, r.code, r.stderr)
		}
		got := decision(t, r.stdout)
		if got["action"] != "none" || got["reason"] != "no-stable-release" {
			t.Errorf("%s: decision %v, want action none for no-stable-release", manifest, got)
		}
	}
}

// Once the stub is written, a second run decides that the version is logged, so a second run changes nothing; and a
// stub for a version that is logged already is refused.
func TestReleaseBranchSecondRunChangesNothing(t *testing.T) {
	log := copyFixture(t, "log-unlogged.md")
	if r := runReleaseScript(t, "stub", releaseFixtures+"manifest-stable.json", "3.50.2", log); r.code != 0 {
		t.Fatalf("stub: exit %d (stderr %q)", r.code, r.stderr)
	}
	r := runReleaseScript(t, "decide", releaseFixtures+"manifest-stable.json", log, releaseFixtures+"branches-none.txt")
	if got := decision(t, r.stdout); got["action"] != "none" || got["reason"] != "logged" {
		t.Errorf("after the stub, decision %v, want logged", got)
	}
	again := runReleaseScript(t, "stub", releaseFixtures+"manifest-stable.json", "3.50.2", log)
	if again.code == 0 {
		t.Error("a second stub for a logged version exited 0")
	}
}

// The stub goes above the first entry (newest first), names the release and carries TODO items; check-entry refuses it
// until they are replaced.
func TestReleaseBranchStubIsPlacedNewestFirstAndNeedsItsTodosReplaced(t *testing.T) {
	log := copyFixture(t, "log-unlogged.md")
	if r := runReleaseScript(t, "stub", releaseFixtures+"manifest-stable.json", "3.50.2", log); r.code != 0 {
		t.Fatalf("stub: exit %d (stderr %q)", r.code, r.stderr)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if i, j := strings.Index(text, "## Flutter 3.50.2 "), strings.Index(text, "## Flutter 3.50.1 "); i < 0 || j < 0 || i > j {
		t.Fatalf("the 3.50.2 entry is not above the 3.50.1 entry")
	}
	if r := runReleaseScript(t, "check-entry", log, "3.50.2"); r.code == 0 {
		t.Fatal("check-entry passed while the stub still has TODO items")
	}
	replaced := strings.ReplaceAll(text, "TODO", "done")
	if err := os.WriteFile(log, []byte(replaced), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runReleaseScript(t, "check-entry", log, "3.50.2"); r.code != 0 {
		t.Fatalf("check-entry failed with no TODO items left: %q", r.stdout+r.stderr)
	}
}

// The stub is for the release the manifest names: another version is refused, and so is a version no entry has.
func TestReleaseBranchStubAndCheckRefuseWhatIsNotThere(t *testing.T) {
	log := copyFixture(t, "log-unlogged.md")
	if r := runReleaseScript(t, "stub", releaseFixtures+"manifest-stable.json", "3.50.9", log); r.code == 0 {
		t.Error("a stub for a version the manifest does not name exited 0")
	}
	if r := runReleaseScript(t, "check-entry", log, "9.9.9"); r.code == 0 {
		t.Error("check-entry passed for a version with no entry")
	}
}

// The pull request body names the checklist of the standing rule and the catalog diff: added, removed and changed widgets.
func TestReleaseBranchPullRequestBodyListsTheCatalogDiff(t *testing.T) {
	r := runReleaseScript(t, "pr-body", "3.50.2", releaseFixtures+"catalog-old.json", releaseFixtures+"catalog-new.json")
	if r.code != 0 {
		t.Fatalf("pr-body: exit %d (stderr %q)", r.code, r.stderr)
	}
	for _, want := range []string{
		"Added (1): SliverClipRect (widgets)",
		"Removed (1): WillPopScope (widgets)",
		"Base, abstract or deprecated changed (1): AbsorbPointer (widgets)",
		"Hosted runners cannot do this; it is a manual step.",
		"Squash merge to `main`",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("the pull request body does not contain %q", want)
		}
	}
	if n := strings.Count(r.stdout, "- [ ] "); n != 7 {
		t.Errorf("the checklist has %d open items, want 7", n)
	}
}

// An unknown subcommand and missing arguments are errors, not a silent no-op.
func TestReleaseBranchUnknownSubcommandIsAnError(t *testing.T) {
	if r := runReleaseScript(t, "publish"); r.code == 0 {
		t.Error("an unknown subcommand exited 0")
	}
	if r := runReleaseScript(t, "decide", releaseFixtures+"manifest-stable.json"); r.code == 0 {
		t.Error("decide with missing arguments exited 0")
	}
}
