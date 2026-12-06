//go:build !windows

package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FP-308: list_files used to run `probe lint <path> --list`; lint has no such flag, so the tool answered "unknown flag: --list" on every call.
// These tests run the tool through the JSON-RPC entry point with no probe on the PATH (isolate), so the answer can only come from the server itself.

func put(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("test \"t\"\n  see \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func listFilesCall(t *testing.T, args string) (text string, isErr bool) {
	t.Helper()
	s := &Server{}
	resp := s.handle(toolsCallLine(1, "list_files", args))
	if resp == nil {
		t.Fatal("no response")
	}
	m, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("result is %T: %+v", resp.Result, resp)
	}
	content, _ := m["content"].([]map[string]any)
	if len(content) != 1 {
		t.Fatalf("want one content block, got %d", len(content))
	}
	isErr, _ = m["isError"].(bool)
	return content[0]["text"].(string), isErr
}

func TestListFilesDefaultsToTestsAndSortsNestedFiles(t *testing.T) {
	isolate(t)
	for _, f := range []string{"tests/b.probe", "tests/a.probe", "tests/z/deep/y.probe", "tests/z/c.probe", "tests/notes.txt", "other/x.probe"} {
		put(t, f)
	}
	for _, args := range []string{`{}`, `{"path":""}`, `{"path":"tests"}`, `{"path":"tests/"}`, `{"path":"./tests"}`} {
		got, isErr := listFilesCall(t, args)
		if isErr {
			t.Fatalf("%s: error %q", args, got)
		}
		want := strings.Join([]string{"tests/a.probe", "tests/b.probe", "tests/z/c.probe", "tests/z/deep/y.probe"}, "\n")
		if got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", args, got, want)
		}
	}
}

func TestListFilesStableOrderForManyNames(t *testing.T) {
	isolate(t)
	for _, f := range []string{"tests/a-b.probe", "tests/a/b.probe", "tests/a.probe", "tests/B.probe", "tests/a_b.probe"} {
		put(t, f)
	}
	first, _ := listFilesCall(t, `{"path":"tests"}`)
	for i := 0; i < 3; i++ {
		if again, _ := listFilesCall(t, `{"path":"tests"}`); again != first {
			t.Fatalf("the order changed between calls:\n%s\n---\n%s", first, again)
		}
	}
	lines := strings.Split(first, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i-1] >= lines[i] {
			t.Errorf("not sorted at %d: %q then %q", i, lines[i-1], lines[i])
		}
	}
}

func TestListFilesOneFileAndWhatIsNotAProbeFile(t *testing.T) {
	isolate(t)
	put(t, "tests/login.probe")
	put(t, "tests/readme.txt")
	if got, isErr := listFilesCall(t, `{"path":"tests/login.probe"}`); isErr || got != "tests/login.probe" {
		t.Errorf("one file: %q error=%v", got, isErr)
	}
	if got, isErr := listFilesCall(t, `{"path":"tests/readme.txt"}`); !isErr || !strings.Contains(got, "Not a .probe file") {
		t.Errorf("a text file: %q error=%v", got, isErr)
	}
}

func TestListFilesMissingPathAndEmptyDirectory(t *testing.T) {
	isolate(t)
	if got, isErr := listFilesCall(t, `{"path":"nope"}`); !isErr || !strings.Contains(got, "does not exist") || strings.Contains(got, "unknown flag") {
		t.Errorf("missing: %q error=%v", got, isErr)
	}
	if got, isErr := listFilesCall(t, `{}`); !isErr || !strings.Contains(got, "does not exist") {
		t.Errorf("no tests folder: %q error=%v", got, isErr)
	}
	if err := os.MkdirAll("tests/empty", 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, "tests/empty/readme.txt")
	got, isErr := listFilesCall(t, `{"path":"tests/empty"}`)
	if isErr || !strings.HasPrefix(got, "No .probe files found under tests/empty") {
		t.Errorf("empty folder: %q error=%v", got, isErr)
	}
}

func TestListFilesLeavesOutHiddenWorktreeNodeModulesAndBuildFolders(t *testing.T) {
	isolate(t)
	for _, f := range []string{
		"tests/keep.probe", "tests/sub/keep2.probe",
		"tests/.hidden/skip.probe", ".worktrees/branch/tests/skip.probe", "tests/node_modules/pkg/skip.probe", "tests/build/skip.probe",
		"tests/sub/.git/skip.probe", "tests/.probe", // a file named .probe has no name before the suffix, but is a .probe file by suffix
	} {
		put(t, f)
	}
	got, _ := listFilesCall(t, `{"path":"tests"}`)
	for _, skip := range []string{".hidden", ".worktrees", "node_modules", "build/", ".git"} {
		if strings.Contains(got, skip) {
			t.Errorf("%s was listed:\n%s", skip, got)
		}
	}
	for _, keep := range []string{"tests/keep.probe", "tests/sub/keep2.probe"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%s missing:\n%s", keep, got)
		}
	}
	// The whole working directory: .worktrees (whole copies of the repository) must not drown the answer.
	root, _ := listFilesCall(t, `{"path":"."}`)
	if strings.Contains(root, ".worktrees") || strings.Contains(root, "node_modules") {
		t.Errorf("the project root listed a skipped folder:\n%s", root)
	}
	// A folder that is named on purpose is listed, even one that has a hidden name or the name of a skipped folder: the rules apply below the path.
	for _, path := range []string{".worktrees/branch/tests", ".worktrees", "tests/.hidden", "tests/node_modules", "tests/build"} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, path))
		if isErr || !strings.Contains(got, "skip.probe") {
			t.Errorf("a named folder %s: %q error=%v", path, got, isErr)
		}
	}
}

func TestListFilesRefusesAPathOutsideTheWorkingDirectory(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret.probe"))
	put(t, "tests/in.probe")
	// A sibling whose name starts with the name of the working directory is outside too: a check on the text prefix would let it in.
	sibling := dir + "-sibling"
	put(t, filepath.Join(sibling, "s.probe"))
	t.Cleanup(func() { _ = os.RemoveAll(sibling) })
	for _, p := range []string{"..", "../" + filepath.Base(outside), outside, filepath.Join(outside, "secret.probe"), "tests/../..", sibling, "../" + filepath.Base(sibling)} {
		args := fmt.Sprintf(`{"path":%q}`, p)
		got, isErr := listFilesCall(t, args)
		if !isErr || !strings.Contains(got, "outside the working directory") || strings.Contains(got, "\n") {
			t.Errorf("%s: %q error=%v", p, got, isErr)
		}
	}
	// A symbolic link inside that points outside is outside too, for a folder given as the path.
	if err := os.Symlink(outside, filepath.Join(dir, "tests", "link")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if got, isErr := listFilesCall(t, `{"path":"tests/link"}`); !isErr || !strings.Contains(got, "outside the working directory") {
		t.Errorf("a link to an outside folder as the path: %q error=%v", got, isErr)
	}
	// ... and it is not followed from a walk of the folder that holds it.
	if got, _ := listFilesCall(t, `{"path":"tests"}`); strings.Contains(got, "secret") || strings.Contains(got, "link") {
		t.Errorf("a link to an outside folder was followed:\n%s", got)
	}
}

func TestListFilesSymbolicLinks(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "out.probe"))
	put(t, "tests/real.probe")
	put(t, "tests/sub/inner.probe")
	links := map[string]string{
		"tests/file-link.probe":   filepath.Join(dir, "tests", "real.probe"), // a link to a file inside: listed
		"tests/out-link.probe":    filepath.Join(outside, "out.probe"),       // a link to a file outside: not listed
		"tests/dir-link":          filepath.Join(dir, "tests", "sub"),        // a link to a folder: not followed
		"tests/dangling.probe":    filepath.Join(dir, "tests", "gone.probe"), // a link to nothing: not listed
		"tests/link-to-dir.probe": filepath.Join(dir, "tests", "sub"),        // a link named like a file that points at a folder
	}
	for name, target := range links {
		if err := os.Symlink(target, name); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if isErr {
		t.Fatalf("error %q", got)
	}
	// The three links that are not listed are named with the reason (the dir-link is a folder by rule, not named).
	want := "tests/file-link.probe\ntests/real.probe\ntests/sub/inner.probe\n" +
		"Not listed: tests/dangling.probe (link that cannot be resolved: no such file or directory); " +
		"tests/link-to-dir.probe (link that does not point to a file); tests/out-link.probe (link that points outside the working directory)"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// A symbolic link to a folder inside, given as the path, is listed by the paths under the name that was given.
	got, isErr = listFilesCall(t, `{"path":"tests/dir-link"}`)
	if isErr || got != "tests/dir-link/inner.probe" {
		t.Errorf("a link to a folder as the path: %q error=%v", got, isErr)
	}
}

func TestListFilesCapsAVeryLongAnswer(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll("tests", 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxListedFiles+3; i++ {
		if err := os.WriteFile(fmt.Sprintf("tests/t%05d.probe", i), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	lines := strings.Split(got, "\n")
	if isErr || len(lines) != maxListedFiles+1 {
		t.Fatalf("error=%v, %d lines, want %d", isErr, len(lines), maxListedFiles+1)
	}
	if lines[0] != "tests/t00000.probe" || lines[maxListedFiles-1] != fmt.Sprintf("tests/t%05d.probe", maxListedFiles-1) {
		t.Errorf("the cap must keep the first names in order: %q ... %q", lines[0], lines[maxListedFiles-1])
	}
	if !strings.Contains(lines[maxListedFiles], "and 3 more not listed") {
		t.Errorf("the last line must say how many were cut: %q", lines[maxListedFiles])
	}
	// Exactly the cap is not cut.
	if err := os.Remove(fmt.Sprintf("tests/t%05d.probe", maxListedFiles+2)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fmt.Sprintf("tests/t%05d.probe", maxListedFiles+1)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fmt.Sprintf("tests/t%05d.probe", maxListedFiles)); err != nil {
		t.Fatal(err)
	}
	got, _ = listFilesCall(t, `{"path":"tests"}`)
	if n := len(strings.Split(got, "\n")); n != maxListedFiles || strings.Contains(got, "more not listed") {
		t.Errorf("exactly %d files: %d lines, cut line present=%v", maxListedFiles, n, strings.Contains(got, "more not listed"))
	}
}

func TestListFilesPathWithASpaceIsOneArgument(t *testing.T) {
	isolate(t)
	put(t, "my tests/one.probe")
	got, isErr := listFilesCall(t, `{"path":"my tests"}`)
	if isErr || got != "my tests/one.probe" {
		t.Errorf("%q error=%v", got, isErr)
	}
}

// An unreadable folder below the path used to be left out without a word, so a listing hid tests and said nothing. It is named, with the reason, and
// the list of what could be read still succeeds. Permissions cannot be taken away from root (or on Windows, which this file is not built for), so the
// test skips there and says why.
func TestListFilesNamesAFolderItCannotRead(t *testing.T) {
	isolate(t)
	put(t, "tests/a.probe")
	put(t, "tests/locked/hidden.probe")
	put(t, "tests/open/b.probe")
	if err := os.Chmod("tests/locked", 0o000); err != nil {
		t.Skip("cannot take permissions away:", err)
	}
	t.Cleanup(func() { _ = os.Chmod("tests/locked", 0o755) })
	if _, err := os.ReadDir("tests/locked"); err == nil {
		t.Skip("this user can read a folder without permissions (root?), so the case cannot be made")
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if isErr {
		t.Fatalf("a folder below the path that cannot be read must not fail the listing: %q", got)
	}
	want := "tests/a.probe\ntests/open/b.probe\nNot listed: tests/locked (permission denied)"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if wd, _ := os.Getwd(); strings.Contains(got, wd) {
		t.Errorf("the answer carries the absolute path of the working directory: %q", got)
	}
}

func TestListFilesNamesNothingExtraWhenEveryFolderCanBeRead(t *testing.T) {
	isolate(t)
	put(t, "tests/a.probe")
	put(t, "tests/sub/b.probe")
	got, _ := listFilesCall(t, `{"path":"tests"}`)
	if strings.Contains(got, "Not listed") {
		t.Errorf("a clean listing names skips: %q", got)
	}
}

func TestListFilesNamesAtMostTenSkippedFoldersAndCountsTheRest(t *testing.T) {
	isolate(t)
	put(t, "tests/a.probe")
	for i := 0; i < 13; i++ {
		d := fmt.Sprintf("tests/l%02d", i)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o000); err != nil {
			t.Skip("cannot take permissions away:", err)
		}
		dir := d
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}
	if _, err := os.ReadDir("tests/l00"); err == nil {
		t.Skip("this user can read a folder without permissions (root?), so the case cannot be made")
	}
	got, _ := listFilesCall(t, `{"path":"tests"}`)
	if n := strings.Count(got, "(permission denied)"); n != 10 || !strings.HasSuffix(got, "; and 3 more") {
		t.Errorf("want 10 named and \"and 3 more\", got %d in\n%s", n, got)
	}
}

func TestListFilesWithOnlyUnreadableFoldersStillSaysNoFilesAndNamesThem(t *testing.T) {
	isolate(t)
	put(t, "tests/locked/x.probe")
	if err := os.Chmod("tests/locked", 0o000); err != nil {
		t.Skip("cannot take permissions away:", err)
	}
	t.Cleanup(func() { _ = os.Chmod("tests/locked", 0o755) })
	if _, err := os.ReadDir("tests/locked"); err == nil {
		t.Skip("this user can read a folder without permissions (root?), so the case cannot be made")
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	want := "No .probe files found under tests\nNot listed: tests/locked (permission denied)"
	if isErr || got != want {
		t.Errorf("got %q error=%v\nwant %q", got, isErr, want)
	}
}

// The named entries are sorted as strings, not in the order the walk met them. "a/x" (a folder below "a") is met before "a-b.probe" because the walk
// reads a directory's names in order and "a" comes before "a-b.probe"; as strings "a-b.probe" comes first, because '-' sorts before '/'.
func TestListFilesNamesTheSkippedEntriesInStringOrder(t *testing.T) {
	isolate(t)
	put(t, "tests/a/x/hidden.probe")
	put(t, "tests/b.probe")
	if err := os.Chmod("tests/a/x", 0o000); err != nil {
		t.Skip("cannot take permissions away:", err)
	}
	t.Cleanup(func() { _ = os.Chmod("tests/a/x", 0o755) })
	if _, err := os.ReadDir("tests/a/x"); err == nil {
		t.Skip("this user can read a folder without permissions (root?), so the case cannot be made")
	}
	if err := os.Symlink(filepath.Join("tests", "gone.probe"), "tests/a-b.probe"); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	got, _ := listFilesCall(t, `{"path":"tests"}`)
	want := "tests/b.probe\nNot listed: tests/a-b.probe (link that cannot be resolved: no such file or directory); tests/a/x (permission denied)"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A local process could swap the folder for a link to the outside between the check that the path is inside the working directory and the walk. The walk
// goes through the workspace root, so nothing outside is reached: the swap is injected through the hook between the two, which makes the race certain.
func TestListFilesCannotBeLedOutByALinkSwappedInAfterTheCheck(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret.probe"))
	put(t, "tests/in.probe")
	t.Cleanup(func() { afterPathCheck = nil })

	// The folder that was checked is replaced by a link to the outside.
	afterPathCheck = func() {
		_ = os.RemoveAll(filepath.Join(dir, "tests"))
		_ = os.Symlink(outside, filepath.Join(dir, "tests"))
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if strings.Contains(got, "secret") || strings.Contains(got, outside) {
		t.Errorf("a link swapped in after the check led out of the working directory:\n%s", got)
	}
	if !isErr {
		t.Errorf("want an error for a folder that became a link to the outside, got %q", got)
	}
}

// A link whose absolute target is on another volume (a UNC share, another drive) is called outside without the target being resolved: resolving a UNC path
// makes Windows open a connection to the host the link names. The volumes are stood in for here (the real names are empty on this system), and the
// count of resolutions shows that none was made for the link on the other volume.
func TestListFilesDoesNotResolveATargetOnAnotherVolume(t *testing.T) {
	dir := isolate(t)
	put(t, "tests/real.probe")
	if err := os.Symlink(filepath.Join(dir, "tests", "real.probe"), "tests/inside.probe"); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if err := os.Symlink("/remote-host/share/secret.probe", "tests/remote.probe"); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	prevVol, prevEval := volumeName, evalSymlinks
	t.Cleanup(func() { volumeName, evalSymlinks = prevVol, prevEval })
	volumeName = func(p string) string {
		if strings.HasPrefix(p, "/remote-host/") {
			return `\\remote-host\share`
		}
		return ""
	}
	var resolved []string
	evalSymlinks = func(p string) (string, error) {
		resolved = append(resolved, p)
		return prevEval(p)
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if isErr {
		t.Fatalf("error %q", got)
	}
	want := "tests/inside.probe\ntests/real.probe\nNot listed: tests/remote.probe (link that points outside the working directory)"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, p := range resolved {
		if strings.HasPrefix(p, "/remote-host/") {
			t.Errorf("the target %q on another volume was resolved", p)
		}
	}
	if len(resolved) == 0 {
		t.Errorf("the link inside was not resolved either, so the count proves nothing")
	}
}
