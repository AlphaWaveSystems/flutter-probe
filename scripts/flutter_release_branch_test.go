package scripts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+log, releaseFixtures+branches, releaseFixtures+pulls, releaseRepo, releaseFixtures+"own-yes.txt")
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
		r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-none.txt", releaseFixtures+"pulls-none.json", releaseRepo, releaseFixtures+"own-no.txt")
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
		r := runReleaseScript(t, "decide", releaseFixtures+manifest, releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-none.txt", releaseFixtures+"pulls-none.json", releaseRepo, releaseFixtures+"own-no.txt")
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
	r := runReleaseScript(t, "decide", releaseFixtures+"manifest-stable.json", log, releaseFixtures+"branches-none.txt", releaseFixtures+"pulls-none.json", releaseRepo, releaseFixtures+"own-no.txt")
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

// The branch the workflow made, and nothing else, is resumed. own-branch reads the commits on top of main (one line each: sha, author name,
// author address, and whether the parent is in main's history) and the names the branch changes; decide resumes only when own-branch says
// the branch is this workflow's own work. A branch a person made, with any other commit or file, is left alone: nothing is written.
const (
	botCommit    = "aaa\tgithub-actions[bot]\t41898282+github-actions[bot]@users.noreply.github.com\tyes\n"
	personCommit = "aaa\tPatrick Bertsch\tpatrick@example.com\tyes\n"
	twoFiles     = "docs/compat/RELEASES.md\ndocs/compat/catalog.json\n"
)

// ownBranch runs own-branch on the commit lines and the changed names, and returns the file that holds its answer.
func ownBranch(t *testing.T, commits, files string) string {
	t.Helper()
	dir := t.TempDir()
	c := filepath.Join(dir, "commits.txt")
	f := filepath.Join(dir, "files.txt")
	if err := os.WriteFile(c, []byte(commits), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(files), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runReleaseScript(t, "own-branch", c, f)
	if r.code != 0 {
		t.Fatalf("own-branch: exit %d (stderr %q)", r.code, r.stderr)
	}
	o := filepath.Join(dir, "own.txt")
	if err := os.WriteFile(o, []byte(r.stdout), 0o644); err != nil {
		t.Fatal(err)
	}
	return o
}

// decideWithOwn runs decide for a stable release whose branch exists with no pull request, and returns the decision.
func decideWithOwn(t *testing.T, own string) map[string]string {
	t.Helper()
	r := runReleaseScript(t, "decide", releaseFixtures+"manifest-stable.json", releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-has-3.50.2.txt", releaseFixtures+"pulls-none.json", releaseRepo, own)
	return decision(t, r.stdout)
}

func expectOwn(t *testing.T, commits, files, want string) {
	t.Helper()
	if got := strings.TrimSpace(runReleaseScriptOwn(t, commits, files)); got != want {
		t.Errorf("own-branch = %q, want %q", got, want)
	}
}

// runReleaseScriptOwn is the output of own-branch for the inputs (the test's own wrapper around ownBranch's file).
func runReleaseScriptOwn(t *testing.T, commits, files string) string {
	t.Helper()
	data, err := os.ReadFile(ownBranch(t, commits, files))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The workflow's own half-made branch: one bot commit on top of main, changing the two generated files. It is resumed.
func TestReleaseBranchOwnHalfMadeBranchIsResumed(t *testing.T) {
	own := ownBranch(t, botCommit, twoFiles)
	if got := decideWithOwn(t, own); got["action"] != "resume" || got["reason"] != "branch-without-pr" {
		t.Errorf("own half-made branch: decision %v, want resume", got)
	}
}

// A commit a person made (any name other than the bot's) is not the workflow's: the branch is left alone.
func TestReleaseBranchAPersonsCommitIsNotResumed(t *testing.T) {
	expectOwn(t, personCommit, twoFiles, "own=no reason=not-bot-author")
	if got := decideWithOwn(t, ownBranch(t, personCommit, twoFiles)); got["action"] != "none" || got["reason"] != "branch-not-ours" || got["ownreason"] != "not-bot-author" {
		t.Errorf("a person's commit: decision %v, want none branch-not-ours", got)
	}
}

// The bot's name with another address is not the bot's commit either: both the name and the address are checked.
func TestReleaseBranchTheBotsNameWithAnotherAddressIsNotResumed(t *testing.T) {
	fake := "aaa\tgithub-actions[bot]\tpatrick@example.com\tyes\n"
	expectOwn(t, fake, twoFiles, "own=no reason=not-bot-author")
}

// An extra commit on top of the workflow's commit (a person pushed to the branch) makes the branch not the workflow's own work.
func TestReleaseBranchAnExtraCommitOnTopIsNotResumed(t *testing.T) {
	expectOwn(t, botCommit+personCommit, twoFiles, "own=no reason=extra-commit")
	if got := decideWithOwn(t, ownBranch(t, botCommit+personCommit, twoFiles)); got["action"] != "none" || got["reason"] != "branch-not-ours" {
		t.Errorf("an extra commit: decision %v, want none branch-not-ours", got)
	}
}

// A third changed file makes it not the workflow's own work; so does a changed file set that lacks one of the two.
func TestReleaseBranchAThirdChangedFileIsNotResumed(t *testing.T) {
	expectOwn(t, botCommit, "docs/compat/MATRIX.md\n"+twoFiles, "own=no reason=changed-other-files")
	expectOwn(t, botCommit, "docs/compat/catalog.json\n", "own=no reason=changed-other-files")
	expectOwn(t, botCommit, "", "own=no reason=changed-other-files")
}

// A commit whose parent is not in main's history (the branch was not made on top of main) is not the workflow's own work.
func TestReleaseBranchNotOnMainIsNotResumed(t *testing.T) {
	offMain := "aaa\tgithub-actions[bot]\t41898282+github-actions[bot]@users.noreply.github.com\tno\n"
	expectOwn(t, offMain, twoFiles, "own=no reason=not-on-main")
}

// A branch with no commit of its own on top of main is not resumed.
func TestReleaseBranchWithoutCommitsIsNotResumed(t *testing.T) {
	expectOwn(t, "", "", "own=no reason=no-commits")
}

// decide without the branch needs no own-work answer: a new release is created whatever the branch-check says.
func TestReleaseBranchCreateDoesNotNeedTheOwnWorkAnswer(t *testing.T) {
	r := runReleaseScript(t, "decide", releaseFixtures+"manifest-stable.json", releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-none.txt", releaseFixtures+"pulls-none.json", releaseRepo, releaseFixtures+"own-no.txt")
	if got := decision(t, r.stdout); got["action"] != "create" {
		t.Errorf("no branch: decision %v, want create", got)
	}
}

// A missing input is an error: the workflow always writes the commits, the files and the own-work answer.
func TestReleaseBranchMissingOwnWorkInputIsAnError(t *testing.T) {
	if r := runReleaseScript(t, "own-branch", releaseFixtures+"no-such-commits.txt", releaseFixtures+"no-such-files.txt"); r.code == 0 {
		t.Error("own-branch with missing inputs exited 0")
	}
	if r := runReleaseScript(t, "decide", releaseFixtures+"manifest-stable.json", releaseFixtures+"log-unlogged.md", releaseFixtures+"branches-has-3.50.2.txt", releaseFixtures+"pulls-none.json", releaseRepo, releaseFixtures+"no-such-own.txt"); r.code == 0 {
		t.Error("decide with a missing own-work answer exited 0")
	}
}

// An analyzer output with no result line (a crash) is said so, and is not reported as zero issues.
func TestReleaseBranchCrashedAnalysisIsNotZeroIssues(t *testing.T) {
	sum := runReleaseScript(t, "analysis-summary", releaseFixtures+"analysis-crash.txt", "3.50.2").stdout
	if !strings.Contains(sum, "no result line") || strings.Contains(sum, "0 error(s)") {
		t.Errorf("a crashed analysis reports %q", sum)
	}
	if got := runReleaseScript(t, "analysis-annotation", releaseFixtures+"analysis-crash.txt", "3.50.2").stdout; !strings.HasPrefix(got, "::error ") {
		t.Errorf("annotation for a crashed analysis = %q, want an error", got)
	}
}

// verifyResume runs verify-resume on a fresh catalog, the branch's catalog and log, and the base log, against the manifest of the release.
func verifyResume(t *testing.T, fresh, branchCatalog, base, branchLog string) scriptRun {
	t.Helper()
	return runReleaseScript(t, "verify-resume", releaseFixtures+"manifest-stable.json", "3.50.2", fresh, branchCatalog, base, branchLog)
}

// stubOf is the RELEASES.md the workflow writes on top of base for the release: the stub command's own output.
func stubOf(t *testing.T, base string) string {
	t.Helper()
	log := copyFixture(t, filepathBase(base))
	if r := runReleaseScript(t, "stub", releaseFixtures+"manifest-stable.json", "3.50.2", log); r.code != 0 {
		t.Fatalf("stub: exit %d (stderr %q)", r.code, r.stderr)
	}
	return log
}

// filepathBase names a fixture from its path under releaseFixtures.
func filepathBase(p string) string {
	return strings.TrimPrefix(p, releaseFixtures)
}

// writeTemp writes text to a new file in a temporary folder and returns its path.
func writeTemp(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The resume check is a content check: the branch's catalog must be byte-identical to a fresh generate of the Flutter version, and its
// RELEASES.md to the stub the workflow writes on the base the branch was made from. Anything else is refused: a person decides.
func TestReleaseBranchResumeVerifiesTheFilesAgainstAFreshGenerate(t *testing.T) {
	base := releaseFixtures + "log-unlogged.md"
	fresh := releaseFixtures + "catalog-new.json"
	branchLog := stubOf(t, base)
	catalog, err := os.ReadFile(fresh)
	if err != nil {
		t.Fatal(err)
	}
	logText, err := os.ReadFile(branchLog)
	if err != nil {
		t.Fatal(err)
	}
	if r := verifyResume(t, fresh, fresh, base, branchLog); r.code != 0 || !strings.Contains(r.stdout, "verified") {
		t.Fatalf("the workflow's own files: exit %d, %q (stderr %q)", r.code, r.stdout, r.stderr)
	}
	madeUpCatalog := writeTemp(t, "catalog.json", string(catalog)+" ")
	r := verifyResume(t, fresh, madeUpCatalog, base, branchLog)
	if r.code == 0 {
		t.Error("a catalog that is not a fresh generate was accepted")
	}
	// The refusal names its likely cause in the same line, since a refused branch stays refused until a person acts.
	if !strings.Contains(r.stderr, "main's generator changed after the branch was made") {
		t.Errorf("the catalog refusal does not name its cause: stderr %q", r.stderr)
	}
	madeUpLog := writeTemp(t, "RELEASES.md", string(logText)+"\nmade-up line\n")
	r = verifyResume(t, fresh, fresh, base, madeUpLog)
	if r.code == 0 {
		t.Error("a RELEASES.md that is not the stub on the base was accepted")
	}
	if !strings.Contains(r.stderr, "main's stub text changed after the branch was made") {
		t.Errorf("the RELEASES.md refusal does not name its cause: stderr %q", r.stderr)
	}
	if r := verifyResume(t, fresh, fresh, base, base); r.code == 0 {
		t.Error("a RELEASES.md with no stub (the base itself) was accepted")
	}
}

// The reviewer's case: a commit with the bot's name and address, changing both files to made-up content, passes own-branch (the
// identity and the files are the expected ones), and is refused by the content check. So no PR, issue or dispatch follows.
func TestReleaseBranchABotCommitWithMadeUpContentIsRefusedByTheContentCheck(t *testing.T) {
	own := ownBranch(t, botCommit, twoFiles)
	if got := decideWithOwn(t, own); got["action"] != "resume" {
		t.Fatalf("the bot's identity and the two names pass own-branch: decision %v, want resume", got)
	}
	madeUp := writeTemp(t, "catalog.json", "{\"made\": \"up\"}\n")
	madeUpLog := writeTemp(t, "RELEASES.md", "# made up\n")
	if r := verifyResume(t, releaseFixtures+"catalog-new.json", madeUp, releaseFixtures+"log-unlogged.md", madeUpLog); r.code == 0 {
		t.Error("made-up content by the bot's identity was verified")
	}
}

// The head that own-branch checked travels with the decision, and the publish job compares it with the head it fetched: only the same
// head is resumed. An empty head is refused.
func TestReleaseBranchTheCheckedHeadIsTheDecidedHead(t *testing.T) {
	own := ownBranch(t, "abc123\tgithub-actions[bot]\t41898282+github-actions[bot]@users.noreply.github.com\tyes\n", twoFiles)
	got := decideWithOwn(t, own)
	if got["head"] != "abc123" {
		t.Errorf("decide's head = %q, want the checked commit abc123 (decision %v)", got["head"], got)
	}
	if r := runReleaseScript(t, "same-head", "abc123", "abc123"); r.code != 0 {
		t.Errorf("the same head: exit %d (stderr %q)", r.code, r.stderr)
	}
	if r := runReleaseScript(t, "same-head", "abc123", "def456"); r.code == 0 {
		t.Error("a head that moved after the check was accepted")
	}
	if r := runReleaseScript(t, "same-head", "", ""); r.code == 0 {
		t.Error("an empty head was accepted")
	}
}

// The dispatch job compares the head that publish pushed with the head the branch has now, before it starts the test workflow, the same
// way generate and publish compare theirs, and it prints the head it checked in the run summary. The job's text is checked: a dispatch
// without the comparison, with it after the dispatch, or with publish giving no head is refused.
func TestReleaseBranchDispatchComparesTheHeadBeforeDispatch(t *testing.T) {
	raw, err := os.ReadFile("../.github/workflows/flutter-release-branch.yml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	start := strings.Index(text, "\n  dispatch:\n")
	if start < 0 {
		t.Fatal("the workflow has no dispatch job")
	}
	job := text[start:]
	publish := text[strings.Index(text, "\n  publish:\n"):start]
	if !strings.Contains(publish, "head: ${{ steps.branch.outputs.head }}") {
		t.Error("publish does not hand the head it pushed to dispatch")
	}
	compare := strings.Index(job, "same-head")
	dispatch := strings.Index(job, "gh workflow run")
	if compare < 0 {
		t.Error("dispatch does not compare the branch's head with the head publish pushed")
	} else if dispatch < 0 || compare > dispatch {
		t.Error("dispatch starts the test workflow before it compares the head")
	}
	if !strings.Contains(job, "needs.publish.outputs.head") || !strings.Contains(job, `same-head "$PUBLISHED"`) {
		t.Error("the comparison is not against the head publish pushed")
	}
	if !strings.Contains(job, "GITHUB_STEP_SUMMARY") {
		t.Error("dispatch does not print the head it checked in the run summary")
	}
}

// verify-sums takes exactly two files, named catalog.json and RELEASES.md, with a plain name each, and checks their checksums.
// A third line, a folder in a name, another name, a missing one, a repeated one, or a changed file is refused.
func TestReleaseBranchChecksumsNameExactlyTheTwoFiles(t *testing.T) {
	catalog, err := os.ReadFile(releaseFixtures + "catalog-new.json")
	if err != nil {
		t.Fatal(err)
	}
	logText, err := os.ReadFile(releaseFixtures + "log-unlogged.md")
	if err != nil {
		t.Fatal(err)
	}
	sum := func(b []byte) string {
		h := sha256.Sum256(b)
		return hex.EncodeToString(h[:])
	}
	cases := []struct {
		name, lines string
		ok          bool
	}{
		{"the two files", fmt.Sprintf("%s  catalog.json\n%s  RELEASES.md\n", sum(catalog), sum(logText)), true},
		{"a third line", fmt.Sprintf("%s  catalog.json\n%s  RELEASES.md\n%s  extra.json\n", sum(catalog), sum(logText), sum(catalog)), false},
		{"a path with a folder", fmt.Sprintf("%s  sub/catalog.json\n%s  RELEASES.md\n", sum(catalog), sum(logText)), false},
		{"another name", fmt.Sprintf("%s  catalog.json\n%s  README.md\n", sum(catalog), sum(logText)), false},
		{"a missing file", fmt.Sprintf("%s  catalog.json\n", sum(catalog)), false},
		{"a repeated file", fmt.Sprintf("%s  catalog.json\n%s  catalog.json\n", sum(catalog), sum(catalog)), false},
		{"a third line repeating a name", fmt.Sprintf("%s  catalog.json\n%s  RELEASES.md\n%s  catalog.json\n", sum(catalog), sum(logText), sum(catalog)), false},
		{"a line that is not sha256  name", "not a checksum line\n", false},
	}
	for _, c := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "catalog.json"), catalog, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "RELEASES.md"), logText, 0o644); err != nil {
			t.Fatal(err)
		}
		// the same catalog in a folder, with the right checksum: only the name rule can refuse a line that names it
		if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sub", "catalog.json"), catalog, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(c.lines), 0o644); err != nil {
			t.Fatal(err)
		}
		r := runReleaseScript(t, "verify-sums", dir)
		if (r.code == 0) != c.ok {
			t.Errorf("%s: exit %d, want ok=%v (stdout %q, stderr %q)", c.name, r.code, c.ok, r.stdout, r.stderr)
		}
	}
	// a changed file is refused even when the names are right
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "RELEASES.md"), logText, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(fmt.Sprintf("%s  catalog.json\n%s  RELEASES.md\n", sum(catalog), sum(logText))), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runReleaseScript(t, "verify-sums", dir); r.code == 0 {
		t.Error("a changed catalog.json passed the checksums")
	}
}
