package scripts

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scripts/check-pub-version-bump.sh stops a Dart package from being skipped by every release: pub.dev refuses a second upload of a
// version, so a package whose contents changed without a version bump is "already published" at release time and its changes never ship. The
// contents are everything in the package directory except the version line of the pubspec, CHANGELOG.md, README.md and test/.
// The tests build a small git repository with two packages and run the script against it.

type pubRepo struct {
	t   *testing.T
	dir string
}

func (r *pubRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (r *pubRepo) write(rel, text string) {
	r.t.Helper()
	writeFile(r.t, filepath.Join(r.dir, rel), text)
}

func (r *pubRepo) commit(msg string) { r.git("add", "-A"); r.git("commit", "-q", "-m", msg) }

func pubspec(name, version, description string) string {
	return "name: " + name + "\ndescription: " + description + "\nversion: " + version + "\n"
}

func newPubRepo(t *testing.T) *pubRepo {
	t.Helper()
	r := &pubRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "first"))
	r.write("alpha/lib/a.dart", "// a\n")
	r.write("beta/pubspec.yaml", pubspec("beta", "2.0.0", "first"))
	r.write("beta/lib/b.dart", "// b\n")
	r.commit("initial")
	return r
}

func runBump(t *testing.T, root string, pkgs ...string) (string, int) {
	t.Helper()
	args := append([]string{filepath.Join(snippetRoot, "scripts", "check-pub-version-bump.sh"), root}, pkgs...)
	cmd := exec.Command("bash", args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run: %v", err)
		}
		code = ee.ExitCode()
	}
	return out.String(), code
}

func TestPubVersionBump(t *testing.T) {
	t.Run("a package untouched since its version was set passes", func(t *testing.T) {
		r := newPubRepo(t)
		out, code := runBump(t, r.dir, "alpha", "beta")
		if code != 0 || !strings.Contains(out, "ok   alpha 1.0.0") || !strings.Contains(out, "ok   beta 2.0.0") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a change under lib after the version was set fails and names the file", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// a changed\n")
		r.commit("fix alpha")
		out, code := runBump(t, r.dir, "alpha", "beta")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		if !strings.Contains(out, "FAIL alpha") || !strings.Contains(out, "alpha/lib/a.dart") || strings.Contains(out, "FAIL beta") {
			t.Fatalf("the failure must name alpha and its file, and not beta:\n%s", out)
		}
	})

	t.Run("a new file under lib counts, a deleted one counts", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/src/new.dart", "// new\n")
		r.commit("add")
		if _, code := runBump(t, r.dir, "alpha"); code != 1 {
			t.Fatalf("a new file under lib: exit %d, want 1", code)
		}
		r2 := newPubRepo(t)
		r2.git("rm", "-q", "beta/lib/b.dart")
		r2.commit("delete")
		if _, code := runBump(t, r2.dir, "beta"); code != 1 {
			t.Fatalf("a deleted file under lib: exit %d, want 1", code)
		}
	})

	t.Run("bumping the version after the change passes", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// a changed\n")
		r.commit("fix alpha")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("bump alpha")
		out, code := runBump(t, r.dir, "alpha", "beta")
		if code != 0 || !strings.Contains(out, "ok   alpha 1.1.0") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a change after the bump fails again", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("bump alpha")
		r.write("alpha/lib/a.dart", "// changed after the bump\n")
		r.commit("fix alpha")
		if _, code := runBump(t, r.dir, "alpha"); code != 1 {
			t.Fatalf("exit %d, want 1", code)
		}
	})

	t.Run("a change in the same commit as the bump is covered by that bump", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// changed with the bump\n")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("fix and bump alpha")
		if out, code := runBump(t, r.dir, "alpha"); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a change to documentation or tests, or to another package, does not count", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/README.md", "docs\n")
		r.write("alpha/test/a_test.dart", "// test\n")
		r.write("alpha/CHANGELOG.md", "# c\n")
		r.write("beta/lib/b.dart", "// b changed\n")
		r.commit("docs, tests, and another package")
		if out, code := runBump(t, r.dir, "alpha"); code != 0 {
			t.Fatalf("alpha: exit %d:\n%s", code, out)
		}
	})

	t.Run("a pubspec edit that is not the version line does not reset the check", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// a changed\n")
		r.commit("fix alpha")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "a new description"))
		r.commit("describe alpha")
		if _, code := runBump(t, r.dir, "alpha"); code != 1 {
			t.Fatalf("exit %d, want 1: a description change must not count as a bump", code)
		}
	})

	t.Run("uncommitted edits are not judged", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// not committed\n")
		if out, code := runBump(t, r.dir, "alpha"); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a shallow clone is refused, not passed", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// a changed\n")
		r.commit("fix alpha")
		clone := filepath.Join(t.TempDir(), "clone")
		if out, err := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+r.dir, clone).CombinedOutput(); err != nil {
			t.Fatalf("clone: %v\n%s", err, out)
		}
		out, code := runBump(t, clone, "alpha")
		if code != 2 || !strings.Contains(out, "shallow") {
			t.Fatalf("exit %d, want 2 with a word about the shallow clone:\n%s", code, out)
		}
	})

	t.Run("a changed build.yaml, or any other shipped file at the top of the package, needs a bump", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/build.yaml", "builders: {}\n")
		r.commit("add the builder definition")
		out, code := runBump(t, r.dir, "alpha", "beta")
		if code != 1 || !strings.Contains(out, "alpha/build.yaml") || strings.Contains(out, "FAIL beta") {
			t.Fatalf("a new build.yaml: exit %d:\n%s", code, out)
		}
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("bump alpha")
		r.write("alpha/build.yaml", "builders: {changed: true}\n")
		r.commit("change the builder definition")
		if out, code := runBump(t, r.dir, "alpha"); code != 1 || !strings.Contains(out, "alpha/build.yaml") {
			t.Fatalf("a changed build.yaml: exit %d:\n%s", code, out)
		}
		r.write("alpha/analysis_options.yaml", "linter: {}\n")
		r.commit("a new top-level file")
		if out, code := runBump(t, r.dir, "alpha"); code != 1 || !strings.Contains(out, "alpha/analysis_options.yaml") {
			t.Fatalf("a new top-level file: exit %d:\n%s", code, out)
		}
	})

	t.Run("a deleted shipped file needs a bump", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/LICENSE", "text\n")
		r.commit("license")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("bump alpha")
		r.git("rm", "-q", "alpha/LICENSE")
		r.commit("delete the license")
		if out, code := runBump(t, r.dir, "alpha"); code != 1 || !strings.Contains(out, "alpha/LICENSE") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a changed dependency range, environment or description needs a bump", func(t *testing.T) {
		for _, edit := range []struct{ name, from, to string }{
			{"a dependency range", "dependencies:\n  dep: ^1.0.0\n", "dependencies:\n  dep: ^2.0.0\n"},
			{"the environment", "environment:\n  sdk: \">=3.3.0 <4.0.0\"\n", "environment:\n  sdk: \">=3.5.0 <4.0.0\"\n"},
			{"the description", "description: first\n", "description: second\n"},
		} {
			r := newPubRepo(t)
			base := pubspec("alpha", "1.0.0", "first") + "environment:\n  sdk: \">=3.3.0 <4.0.0\"\ndependencies:\n  dep: ^1.0.0\n"
			r.write("alpha/pubspec.yaml", strings.Replace(base, "1.0.0", "1.1.0", 1))
			r.commit("bump alpha with dependencies")
			if _, code := runBump(t, r.dir, "alpha"); code != 0 {
				t.Fatalf("%s: before the edit, exit %d, want 0", edit.name, code)
			}
			r.write("alpha/pubspec.yaml", strings.Replace(strings.Replace(base, "1.0.0", "1.1.0", 1), edit.from, edit.to, 1))
			r.commit("edit " + edit.name)
			out, code := runBump(t, r.dir, "alpha")
			if code != 1 || !strings.Contains(out, "alpha/pubspec.yaml") {
				t.Fatalf("%s: exit %d, want 1 naming the pubspec:\n%s", edit.name, code, out)
			}
		}
	})

	t.Run("only the version line changed is a bump, and passes", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// a changed\n")
		r.commit("fix alpha")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.1", "first"))
		r.commit("bump alpha")
		if out, code := runBump(t, r.dir, "alpha"); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("only CHANGELOG, README or a test changed passes", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("bump alpha")
		r.write("alpha/CHANGELOG.md", "# changed\n")
		r.write("alpha/README.md", "# changed\n")
		r.write("alpha/test/new_test.dart", "// new test\n")
		r.write("alpha/test/fixtures/deep/x.golden", "x\n")
		r.commit("docs and tests")
		if out, code := runBump(t, r.dir, "alpha"); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a spacing change of the version line does not move the baseline", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// a changed without a bump\n")
		r.commit("fix alpha")
		if _, code := runBump(t, r.dir, "alpha"); code != 1 {
			t.Fatalf("before the reformat: exit %d, want 1", code)
		}
		r.write("alpha/pubspec.yaml", strings.Replace(pubspec("alpha", "1.0.0", "first"), "version: 1.0.0", "version:   1.0.0", 1))
		r.commit("reformat the version line")
		if out, code := runBump(t, r.dir, "alpha"); code != 2 || !strings.Contains(out, "exactly") {
			t.Fatalf("the reformatted line must be refused, exit %d:\n%s", code, out)
		}
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "first"))
		r.commit("put the line back")
		if out, code := runBump(t, r.dir, "alpha"); code != 1 || !strings.Contains(out, "alpha/lib/a.dart") {
			t.Fatalf("the line put back is not a bump: exit %d:\n%s", code, out)
		}
	})

	t.Run("a version line that is moved is a pubspec change, not a bump", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "first")+"environment:\n  sdk: \">=3.3.0 <4.0.0\"\n")
		r.commit("add an environment")
		r.write("alpha/pubspec.yaml", "version: 1.0.0\nname: alpha\ndescription: first\nenvironment:\n  sdk: \">=3.3.0 <4.0.0\"\n")
		r.commit("move the version line to the top")
		out, code := runBump(t, r.dir, "alpha")
		if code != 1 || !strings.Contains(out, "alpha/pubspec.yaml") {
			t.Fatalf("exit %d, want 1 naming the pubspec:\n%s", code, out)
		}
	})

	t.Run("an edit of a comment on the version line is refused, and removing it again passes", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/pubspec.yaml", strings.Replace(pubspec("alpha", "1.0.0", "first"), "version: 1.0.0", "version: 1.0.0 # release", 1))
		r.commit("comment the version")
		if out, code := runBump(t, r.dir, "alpha"); code != 2 || !strings.Contains(out, "exactly") {
			t.Fatalf("a comment on the line: exit %d:\n%s", code, out)
		}
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "first"))
		r.commit("remove the comment")
		if out, code := runBump(t, r.dir, "alpha"); code != 0 {
			t.Fatalf("the pubspec is as it was and nothing else changed: exit %d:\n%s", code, out)
		}
	})

	t.Run("two version lines are refused", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "first")+"version: 9.9.9\n")
		r.commit("a second version line")
		if out, code := runBump(t, r.dir, "alpha"); code != 2 || !strings.Contains(out, "exactly one") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		// An indented line is not a version line of the pubspec (it is a key of a nested map) and is not counted.
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "first")+"dependencies:\n  dep:\n    version: 2.0.0\n")
		r.commit("a nested version key")
		if out, code := runBump(t, r.dir, "alpha"); code != 1 || strings.Contains(out, "exactly one") {
			t.Fatalf("a nested key is a pubspec change (exit 1), not a second version line: exit %d:\n%s", code, out)
		}
	})

	t.Run("a malformed version is refused", func(t *testing.T) {
		for _, bad := range []string{"1.0", "abc", "v1.0.0", "1.0.0.0", "1.0.0 ", "01.0.0x", "1.0.0-", "1.0.0+"} {
			r := newPubRepo(t)
			r.write("alpha/pubspec.yaml", "name: alpha\ndescription: first\nversion: "+bad+"\n")
			r.commit("version " + bad)
			if out, code := runBump(t, r.dir, "alpha"); code != 2 || !strings.Contains(out, "exactly") {
				t.Errorf("%q: exit %d, want 2:\n%s", bad, code, out)
			}
		}
	})

	t.Run("a value that changed and changed back keeps the baseline of its first appearance", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/lib/a.dart", "// a changed with the bump\n")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.1", "first"))
		r.commit("bump to 1.0.1")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.0.0", "first"))
		r.commit("back to 1.0.0")
		out, code := runBump(t, r.dir, "alpha")
		if code != 1 || !strings.Contains(out, "alpha/lib/a.dart") {
			t.Fatalf("1.0.0 was published with other contents: exit %d, want 1:\n%s", code, out)
		}
	})

	t.Run("a pre-release or build suffix is a value like any other", func(t *testing.T) {
		for _, v := range []string{"1.1.0-next.1", "1.1.0+3", "1.1.0-next.1+3"} {
			r := newPubRepo(t)
			r.write("alpha/lib/a.dart", "// a changed\n")
			r.write("alpha/pubspec.yaml", pubspec("alpha", v, "first"))
			r.commit("bump to " + v)
			if out, code := runBump(t, r.dir, "alpha"); code != 0 || !strings.Contains(out, "ok   alpha "+v) {
				t.Errorf("%s: exit %d:\n%s", v, code, out)
			}
			r.write("alpha/lib/a.dart", "// a changed again\n")
			r.commit("fix without a bump")
			if _, code := runBump(t, r.dir, "alpha"); code != 1 {
				t.Errorf("%s: a change after it: exit %d, want 1", v, code)
			}
		}
	})

	t.Run("the first appearance of a value may have had spacing or a comment", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("gamma/pubspec.yaml", "name: gamma\nversion:   2.0.0 # first\n")
		r.write("gamma/lib/g.dart", "// g\n")
		r.commit("add gamma, with a loose version line")
		r.write("gamma/lib/g.dart", "// g changed without a bump\n")
		r.commit("fix gamma")
		r.write("gamma/pubspec.yaml", "name: gamma\nversion: 2.0.0\n")
		r.commit("tidy the version line of gamma")
		out, code := runBump(t, r.dir, "gamma")
		if code != 1 || !strings.Contains(out, "gamma/lib/g.dart") {
			t.Fatalf("2.0.0 was first set before the fix: exit %d, want 1:\n%s", code, out)
		}
	})

	t.Run("the output says which commit was judged", func(t *testing.T) {
		r := newPubRepo(t)
		out, _ := runBump(t, r.dir, "alpha")
		if !strings.Contains(out, "judging main at") || !strings.Contains(out, "initial") {
			t.Fatalf("no ref in the output:\n%s", out)
		}
	})

	t.Run("a package with no version line is an error", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("gamma/pubspec.yaml", "name: gamma\n")
		r.write("gamma/lib/g.dart", "// g\n")
		r.commit("gamma")
		out, code := runBump(t, r.dir, "gamma")
		if code != 2 || !strings.Contains(out, "no version line") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a directory that is not a repository is an error", func(t *testing.T) {
		out, code := runBump(t, t.TempDir(), "alpha")
		if code != 2 || !strings.Contains(out, "not a git repository") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	// A merge commit of a side branch is ONE commit on the first-parent walk. When the bump is inside the merge, the merge is the baseline and the edit
	// that came after the bump on the side branch is part of that version (ok). When the version was already set on main, a side branch that only edits
	// lib/ fails like any later edit: a merge commit does not reset the check. Dropping --first-parent from the script makes the first case fail.
	t.Run("a merge commit that brings a bump and a later edit is the baseline and passes", func(t *testing.T) {
		r := newPubRepo(t)
		r.git("checkout", "-q", "-b", "side")
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("bump alpha")
		r.write("alpha/lib/a.dart", "// a edited after the bump\n")
		r.commit("edit alpha after the bump")
		r.git("checkout", "-q", "main")
		r.write("beta/lib/b.dart", "// b edited on main\n") // main moved on, so the merge is a real merge commit
		r.commit("main moves")
		r.git("merge", "-q", "--no-ff", "-m", "merge side", "side")
		out, code := runBump(t, r.dir, "alpha")
		if code != 0 || !strings.Contains(out, "ok   alpha 1.1.0") || !strings.Contains(out, "merge side") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})

	t.Run("a merge commit of a side branch that edits a package whose version was set earlier fails", func(t *testing.T) {
		r := newPubRepo(t)
		r.write("alpha/pubspec.yaml", pubspec("alpha", "1.1.0", "first"))
		r.commit("bump alpha")
		r.git("checkout", "-q", "-b", "side")
		r.write("alpha/lib/a.dart", "// a edited on the side branch\n")
		r.commit("edit alpha")
		r.git("checkout", "-q", "main")
		r.write("beta/lib/b.dart", "// b edited on main\n")
		r.commit("main moves")
		r.git("merge", "-q", "--no-ff", "-m", "merge side", "side")
		out, code := runBump(t, r.dir, "alpha")
		if code != 1 || !strings.Contains(out, "alpha/lib/a.dart") {
			t.Fatalf("exit %d, want 1 naming the edited file:\n%s", code, out)
		}
	})

	// A failure of git diff must not read as "nothing changed": the check used to end that pipeline with `|| true`, so a diff that could not run
	// printed ok. A git that fails on `diff` stands in for a repository whose objects are damaged.
	t.Run("a git diff that fails is an error, not ok", func(t *testing.T) {
		r := newPubRepo(t)
		real, err := exec.LookPath("git")
		if err != nil {
			t.Skip("no git on the PATH")
		}
		shim := t.TempDir()
		writeFile(t, filepath.Join(shim, "git"), "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = diff ]; then echo 'fatal: bad object' >&2; exit 3; fi\ndone\nexec "+real+" \"$@\"\n")
		if err := os.Chmod(filepath.Join(shim, "git"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, code := runBump(t, r.dir, "alpha")
		if code != 2 || !strings.Contains(out, "git diff") || !strings.Contains(out, "cannot be judged") || strings.Contains(out, "ok   alpha") {
			t.Fatalf("exit %d, want 2 and no ok:\n%s", code, out)
		}
	})

	t.Run("a package that is not a directory of the repository is named as such, not as a missing version line", func(t *testing.T) {
		r := newPubRepo(t)
		out, code := runBump(t, r.dir, "nope")
		if code != 2 || !strings.Contains(out, `"nope" is not a directory of this repository at HEAD`) || strings.Contains(out, "no version line") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		// a file is not a package either
		out, code = runBump(t, r.dir, "alpha/pubspec.yaml")
		if code != 2 || strings.Contains(out, "ok   ") {
			t.Fatalf("a file as the package: exit %d:\n%s", code, out)
		}
		out, code = runBump(t, r.dir, "")
		if code != 2 || !strings.Contains(out, "is not a directory") {
			t.Fatalf("an empty argument: exit %d:\n%s", code, out)
		}
	})

	t.Run("a package written with a trailing slash is refused with a message that says so", func(t *testing.T) {
		r := newPubRepo(t)
		out, code := runBump(t, r.dir, "alpha/")
		if code != 2 || !strings.Contains(out, "ends with a slash") || !strings.Contains(out, "alpha") || strings.Contains(out, "no version line") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		// the other package in the same call is still judged
		out, code = runBump(t, r.dir, "alpha/", "beta")
		if code != 2 || !strings.Contains(out, "ok   beta 2.0.0") {
			t.Fatalf("exit %d, want 2 and beta judged:\n%s", code, out)
		}
	})
}
