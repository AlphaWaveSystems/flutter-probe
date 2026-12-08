package scripts

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The tests run scripts/flutter-release-branch.sh on the fixtures in testdata/flutter-release. They cover the decisions the
// release-branch workflow acts on (a new stable release, one already in the log, a pull request of this repository open or
// closed, a branch without a pull request, a fork's pull request that must not count, a patch release, the names of older
// branches, malformed release fields), the drift check's freshness rule, the stub entry and its TODO check, the pull request
// body and the analyzer report. Files the script writes are copies in a temporary folder: the fixtures are never changed.

const (
	releaseFixtures = "testdata/flutter-release/"
	releaseRepo     = "AlphaWaveSystems/flutter-probe"
)

// driftNow is the clock the drift tests pass: 2026-12-08T12:00:00Z. The fixtures open their pull requests 10 and 45 days before it.
var driftNow = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC).Unix()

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

// expectDecision runs decide on the fixtures and checks each wanted key.
func expectDecision(t *testing.T, manifest, log, branches, pulls string, want map[string]string) {
	t.Helper()
	r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+log, releaseFixtures+branches, releaseFixtures+pulls, releaseRepo)
	got := decision(t, r.stdout)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s/%s/%s/%s: %s = %q, want %q (stdout %q, stderr %q)", manifest, log, branches, pulls, k, got[k], v, r.stdout, r.stderr)
		}
	}
}

// A new stable release that is not in the log, has no branch and no pull request is created, with its fields from the manifest.
func TestReleaseBranchNewStableIsCreated(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-none.txt", "pulls-none.json", map[string]string{
		"action": "create", "reason": "new-stable", "version": "3.50.2", "dart": "3.14.2",
		"hash": "7ba05ddf9b7af365a5d690bd7c42718d74a17a75", "date": "2026-12-05", "older": "",
	})
}

// The version is in the log already: nothing is created, whatever branches or pull requests exist.
func TestReleaseBranchLoggedVersionIsLeftAlone(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-logged.md", "branches-has-3.50.2.txt", "pulls-own-open.json", map[string]string{
		"action": "none", "reason": "logged",
	})
}

// A pull request of this repository that is open for the version stops the run: nothing is made or changed.
func TestReleaseBranchOpenOwnPullRequestIsLeftAlone(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-has-3.50.2.txt", "pulls-own-open.json", map[string]string{
		"action": "none", "reason": "pr-open",
	})
}

// A pull request of this repository that was closed without a merge stops the run too: the owner decides, the workflow does not
// open it again. This holds whether or not its branch still exists.
func TestReleaseBranchClosedOwnPullRequestStopsTheRun(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-has-3.50.2.txt", "pulls-own-closed.json", map[string]string{
		"action": "none", "reason": "pr-closed",
	})
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-none.txt", "pulls-own-closed.json", map[string]string{
		"action": "none", "reason": "pr-closed",
	})
}

// A branch of this repository without any pull request of this repository is a run that stopped half-way: the next run resumes it.
func TestReleaseBranchWithoutAPullRequestResumes(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-has-3.50.2.txt", "pulls-none.json", map[string]string{
		"action": "resume", "reason": "branch-without-pr",
	})
}

// A pull request from a fork that uses the same branch name is not a pull request of this repository: it does not stop a create,
// and it does not count as the pull request of a resume.
func TestReleaseBranchForkPullRequestsAreIgnored(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-none.txt", "pulls-fork-open.json", map[string]string{
		"action": "create",
	})
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-has-3.50.2.txt", "pulls-fork-open.json", map[string]string{
		"action": "resume",
	})
	// A closed pull request of this repository still counts when a fork's is open next to it.
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-has-3.50.2.txt", "pulls-fork-and-own-closed.json", map[string]string{
		"action": "none", "reason": "pr-closed",
	})
}

// own-pulls selects the pull requests whose head is a branch of the repository itself, by number, state and opening time.
func TestReleaseBranchOwnPullsSelectsOnlyThisRepository(t *testing.T) {
	r := runReleaseScript(t, "own-pulls", releaseFixtures+"pulls-fork-and-own-closed.json", releaseRepo, "release/flutter-3.50.2")
	if r.code != 0 {
		t.Fatalf("own-pulls: exit %d (stderr %q)", r.code, r.stderr)
	}
	if got := strings.TrimSpace(r.stdout); got != "1108 closed 2026-12-02T09:00:00Z" {
		t.Errorf("own-pulls = %q, want only the closed pull request of the repository", got)
	}
	if r := runReleaseScript(t, "own-pulls", releaseFixtures+"pulls-fork-open.json", releaseRepo, "release/flutter-3.50.2"); strings.TrimSpace(r.stdout) != "" {
		t.Errorf("own-pulls of a fork-only list = %q, want nothing", r.stdout)
	}
}

// A patch release gets its own branch, and names the older release branch that exists, so the workflow can say so on its pull request.
func TestReleaseBranchPatchReleaseNamesTheOlderBranch(t *testing.T) {
	expectDecision(t, "manifest-patch.json", "log-logged.md", "branches-has-3.50.2.txt", "pulls-none.json", map[string]string{
		"action": "create", "version": "3.50.3", "older": "3.50.2",
	})
}

// Only branches named release/flutter-x.y.z count as older releases: a short name or a pre-release name does not.
func TestReleaseBranchOlderBranchesAreNamedBySemanticVersionOnly(t *testing.T) {
	expectDecision(t, "manifest-stable.json", "log-unlogged.md", "branches-odd-names.txt", "pulls-none.json", map[string]string{
		"action": "create", "older": "3.50.1",
	})
}

// A stable release whose version is not x.y.z is an error and exits non-zero; so is any other field that is not what a stable
// release looks like. Nothing is created.
func TestReleaseBranchMalformedFieldsAreErrors(t *testing.T) {
	for _, manifest := range []string{"manifest-malformed.json", "manifest-bad-hash.json", "manifest-bad-dart.json", "manifest-bad-date.json"} {
		r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-none.txt", releaseFixtures+"pulls-none.json", releaseRepo)
		if r.code == 0 {
			t.Errorf("%s: exit 0, want an error (stdout %q)", manifest, r.stdout)
		}
		if got := decision(t, r.stdout)["action"]; got != "error" {
			t.Errorf("%s: action = %q, want error", manifest, got)
		}
	}
}

// A manifest that names no stable release, pre-releases only or a stable hash with no entry, creates nothing and is not an error.
func TestReleaseBranchPreReleaseOnlyCreatesNothing(t *testing.T) {
	for _, manifest := range []string{"manifest-prerelease-only.json", "manifest-no-stable-entry.json"} {
		r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-none.txt", releaseFixtures+"pulls-none.json", releaseRepo)
		if r.code != 0 {
			t.Errorf("%s: exit %d, want 0 (stderr %q)", manifest, r.code, r.stderr)
		}
		got := decision(t, r.stdout)
		if got["action"] != "none" || got["reason"] != "no-stable-release" {
			t.Errorf("%s: decision %v, want action none for no-stable-release", manifest, got)
		}
	}
}

// version prints the stable version the workflow queries pull requests for; none when the manifest has no stable release.
func TestReleaseBranchVersionSubcommand(t *testing.T) {
	if r := runReleaseScript(t, "version", releaseFixtures+"manifest-stable.json"); strings.TrimSpace(r.stdout) != "version=3.50.2" {
		t.Errorf("version = %q, want version=3.50.2", r.stdout)
	}
	if r := runReleaseScript(t, "version", releaseFixtures+"manifest-prerelease-only.json"); strings.TrimSpace(r.stdout) != "version=none" {
		t.Errorf("version for a pre-release only = %q, want version=none", r.stdout)
	}
	if r := runReleaseScript(t, "version", releaseFixtures+"manifest-malformed.json"); r.code == 0 {
		t.Error("version of a malformed release exited 0")
	}
}

// Once the stub is written, a second run decides that the version is logged, so a second run changes nothing; and a stub for a
// version that is logged already is refused.
func TestReleaseBranchSecondRunChangesNothing(t *testing.T) {
	log := copyFixture(t, "log-unlogged.md")
	if r := runReleaseScript(t, "stub", releaseFixtures+"manifest-stable.json", "3.50.2", log); r.code != 0 {
		t.Fatalf("stub: exit %d (stderr %q)", r.code, r.stderr)
	}
	r := runReleaseScript(t, "decide", releaseFixtures+"manifest-stable.json", log, releaseFixtures+"branches-none.txt", releaseFixtures+"pulls-none.json", releaseRepo)
	if got := decision(t, r.stdout); got["action"] != "none" || got["reason"] != "logged" {
		t.Errorf("after the stub, decision %v, want logged", got)
	}
	if again := runReleaseScript(t, "stub", releaseFixtures+"manifest-stable.json", "3.50.2", log); again.code == 0 {
		t.Error("a second stub for a logged version exited 0")
	}
}

// The stub goes above the first entry (newest first), names the release and carries TODO items; check-entry refuses it until they
// are replaced.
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
		t.Fatal("the 3.50.2 entry is not above the 3.50.1 entry")
	}
	if r := runReleaseScript(t, "check-entry", log, "3.50.2"); r.code == 0 {
		t.Fatal("check-entry passed while the stub still has TODO items")
	}
	if err := os.WriteFile(log, []byte(strings.ReplaceAll(text, "TODO", "done")), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runReleaseScript(t, "check-entry", log, "3.50.2"); r.code != 0 {
		t.Fatalf("check-entry failed with no TODO items left: %q", r.stdout+r.stderr)
	}
}

// has-entry tells whether the log has the version, whatever its TODO items: a resumed run reads the branch's copy of the log with it.
func TestReleaseBranchHasEntry(t *testing.T) {
	if r := runReleaseScript(t, "has-entry", releaseFixtures+"log-unlogged.md", "3.50.1"); r.code != 0 {
		t.Errorf("has-entry for an entry the log has: exit %d", r.code)
	}
	if r := runReleaseScript(t, "has-entry", releaseFixtures+"log-unlogged.md", "3.50.2"); r.code == 0 {
		t.Error("has-entry for a version the log does not have exited 0")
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

// drift-state: a release pull request of this repository open for 30 days or less is fresh (the drift check is silenced); open
// for longer it is stale (the check runs again). A fork's pull request, or none, leaves the check running.
func TestReleaseBranchDriftStateFreshnessRule(t *testing.T) {
	now := driftNow
	cases := []struct {
		pulls, state, days string
	}{
		{"pulls-drift-fresh.json", "fresh", "10"},
		{"pulls-drift-stale.json", "stale", "45"},
		{"pulls-drift-fork-stale.json", "none", "0"},
		{"pulls-none.json", "none", "0"},
	}
	for _, c := range cases {
		r := runReleaseScript(t, "drift-state", releaseFixtures+c.pulls, releaseRepo, "release/flutter-3.50.2", strconv.FormatInt(now, 10), "30")
		got := decision(t, r.stdout)
		if got["state"] != c.state || got["days"] != c.days {
			t.Errorf("%s: %v, want state=%s days=%s (stderr %q)", c.pulls, got, c.state, c.days, r.stderr)
		}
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
	if n := strings.Count(r.stdout, "- [ ] "); n != 8 {
		t.Errorf("the checklist has %d open items, want 8", n)
	}
}

// The analyzer report reads the output of dart analyze: errors, warnings and infos are counted; a missing output says the analysis
// did not run; the annotation is a warning for infos and warnings, an error for errors, and nothing for a clean analysis.
func TestReleaseBranchAnalyzerReport(t *testing.T) {
	clean := runReleaseScript(t, "analysis-summary", releaseFixtures+"analysis-clean.txt", "3.50.2").stdout
	if !strings.Contains(clean, "0 error(s), 0 warning(s), 0 info(s)") {
		t.Errorf("a clean analysis reports %q", clean)
	}
	mixed := runReleaseScript(t, "analysis-summary", releaseFixtures+"analysis-infos-warnings.txt", "3.50.2").stdout
	if !strings.Contains(mixed, "0 error(s), 1 warning(s), 2 info(s)") {
		t.Errorf("infos and a warning report %q", mixed)
	}
	errs := runReleaseScript(t, "analysis-summary", releaseFixtures+"analysis-errors.txt", "3.50.2").stdout
	if !strings.Contains(errs, "1 error(s), 0 warning(s), 1 info(s)") {
		t.Errorf("an error reports %q", errs)
	}
	missing := runReleaseScript(t, "analysis-summary", releaseFixtures+"analysis-does-not-exist.txt", "3.50.2").stdout
	if !strings.Contains(missing, "The analysis did not run") || strings.Contains(missing, "0 error(s)") {
		t.Errorf("a missing output reports %q; it must say the analysis did not run, not zero issues", missing)
	}
	if got := runReleaseScript(t, "analysis-annotation", releaseFixtures+"analysis-infos-warnings.txt", "3.50.2").stdout; !strings.HasPrefix(got, "::warning ") || !strings.Contains(got, "not blocking") {
		t.Errorf("annotation for warnings = %q", got)
	}
	if got := runReleaseScript(t, "analysis-annotation", releaseFixtures+"analysis-errors.txt", "3.50.2").stdout; !strings.HasPrefix(got, "::error ") {
		t.Errorf("annotation for errors = %q", got)
	}
	if got := runReleaseScript(t, "analysis-annotation", releaseFixtures+"analysis-clean.txt", "3.50.2").stdout; got != "" {
		t.Errorf("annotation for a clean analysis = %q, want nothing", got)
	}
	if got := runReleaseScript(t, "analysis-annotation", releaseFixtures+"analysis-does-not-exist.txt", "3.50.2").stdout; !strings.Contains(got, "did not run") {
		t.Errorf("annotation for a missing output = %q", got)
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
