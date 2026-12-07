//go:build !windows

package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// FP-308: list_files used to run `probe lint <path> --list`; lint has no such flag, so the tool answered "unknown flag: --list" on every call.
// These tests run the tool through the JSON-RPC entry point with no probe on the PATH (isolate), so the answer can only come from the server itself.

// recordReads records every read of the file system that the list_files resolver makes (the hook `rootRead`: the operation and the path below the root), for the
// test that is running.
func recordReads(t *testing.T) *[]string {
	t.Helper()
	var reads []string
	prev := rootRead
	t.Cleanup(func() { rootRead = prev })
	rootRead = func(op, rel string) { reads = append(reads, op+" "+rel) }
	return &reads
}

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
	// One file over the cap is cut too: a cap applied one file late would list all 5001.
	if err := os.Remove(fmt.Sprintf("tests/t%05d.probe", maxListedFiles+2)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fmt.Sprintf("tests/t%05d.probe", maxListedFiles+1)); err != nil {
		t.Fatal(err)
	}
	got, _ = listFilesCall(t, `{"path":"tests"}`)
	lines = strings.Split(got, "\n")
	if len(lines) != maxListedFiles+1 || !strings.Contains(lines[len(lines)-1], "and 1 more not listed") {
		t.Errorf("%d files: %d lines, last %q; want %d names and a line that says 1 more", maxListedFiles+1, len(lines), lines[len(lines)-1], maxListedFiles)
	}
	// Exactly the cap is not cut.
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

// The walk goes through the workspace root too, not only the first stat: a folder that is swapped for a link to the outside after the stat of the path and
// before the walk must not be walked. (A walk through os.DirFS(root) follows the link and lists the outside: this is the test that tells the two apart.)
func TestListFilesWalkCannotBeLedOutByAFolderSwappedAfterTheFirstStat(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret.probe"))
	put(t, "tests/in.probe")
	t.Cleanup(func() { afterStartStat = nil })
	afterStartStat = func() {
		_ = os.RemoveAll(filepath.Join(dir, "tests"))
		_ = os.Symlink(outside, filepath.Join(dir, "tests"))
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if strings.Contains(got, "secret") || strings.Contains(got, outside) {
		t.Errorf("the walk followed a link swapped in after the first stat and listed the outside:\n%s", got)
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
	prevVol := volumeName
	t.Cleanup(func() { volumeName = prevVol })
	volumeName = func(p string) string {
		if strings.HasPrefix(p, "/remote-host/") {
			return `\\remote-host\share`
		}
		return ""
	}
	reads := recordReads(t)
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if isErr {
		t.Fatalf("error %q", got)
	}
	want := "tests/inside.probe\ntests/real.probe\nNot listed: tests/remote.probe (link that points outside the working directory)"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	remote, inside := 0, 0
	for _, r := range *reads {
		if strings.Contains(r, "remote-host") {
			t.Errorf("the target on another volume was looked at: %q", r)
		}
		if strings.HasSuffix(r, "tests/remote.probe") {
			remote++
		}
		if strings.HasSuffix(r, "tests/inside.probe") {
			inside++
		}
	}
	if remote != 2 { // the link itself: one lstat and one readlink, and nothing after them
		t.Errorf("the link on the other volume was read %d times, want 2 (lstat and readlink): %q", remote, *reads)
	}
	if inside == 0 {
		t.Errorf("the link inside was not read either, so the count proves nothing")
	}
}

// A path outside the working directory is refused by its text, before anything is read: the answer is the same whether or not the path exists (so the
// tool does not tell which paths exist outside), and nothing is resolved for it (a UNC path given on Windows would open a connection).
func TestListFilesAnswersOutsideForAPathOutsideWhetherOrNotItExists(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret.probe"))
	put(t, "tests/in.probe")
	reads := recordReads(t)
	for _, p := range []string{
		"/etc/nonexistent-xyz-fp308", "/etc", "../missing", "../missing/deeper.probe", "tests/../../missing", "..",
		filepath.Join(outside, "missing.probe"), filepath.Join(outside, "secret.probe"), outside,
	} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if want := "The path is outside the working directory, so it is not listed: " + p; !isErr || got != want {
			t.Errorf("%s: %q error=%v, want %q", p, got, isErr, want)
		}
	}
	if len(*reads) != 0 {
		t.Errorf("a path that is outside by its text was looked at: %q", *reads)
	}
	// Through a link inside that points out, the answer is "outside" for what exists out there and for what does not.
	if err := os.Symlink(outside, filepath.Join(dir, "tests", "link")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	for _, p := range []string{"tests/link", "tests/link/secret.probe", "tests/link/missing.probe", "tests/link/no/such/folder"} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if !isErr || !strings.Contains(got, "outside the working directory") {
			t.Errorf("%s: %q error=%v", p, got, isErr)
		}
	}
	// A path that is missing inside is still said to be missing.
	if got, isErr := listFilesCall(t, `{"path":"tests/missing"}`); !isErr || got != "The path does not exist: tests/missing" {
		t.Errorf("missing inside: %q error=%v", got, isErr)
	}
}

// A link inside the working directory, given AS THE PATH, whose target is outside: the answer is "outside" whether or not the target exists out there (it
// used to be "outside" for an existing target and "does not exist" for a missing one, which told which paths exist outside). A dangling link whose target is
// inside is still said not to exist, and a link that is not dangling and points inside is listed.
func TestListFilesAPathThatIsALinkOutAnswersAlikeWhetherOrNotItsTargetExists(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret.probe"))
	put(t, "tests/in.probe")
	link := func(name, target string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}
	rel := func(from, to string) string { // the target as a relative path, from the folder of the link
		r, err := filepath.Rel(filepath.Join(dir, filepath.Dir(from)), to)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	missingOut := filepath.Join(outside, "missing.probe")
	link("tests/exists-abs.probe", filepath.Join(outside, "secret.probe"))
	link("tests/dangling-abs.probe", missingOut)
	link("tests/dangling-rel.probe", rel("tests/dangling-rel.probe", missingOut))
	link("tests/exists-rel.probe", rel("tests/exists-rel.probe", filepath.Join(outside, "secret.probe")))
	// a chain: a link to a link to a missing place outside, with the first link written absolute and relative
	link("tests/chain-end.probe", missingOut)
	link("tests/chain-rel.probe", "chain-end.probe")
	link("tests/chain-abs.probe", filepath.Join(dir, "tests", "chain-rel.probe"))
	// a chain of three, the last two inside by text
	link("tests/hop-c.probe", missingOut)
	link("tests/hop-b.probe", "hop-c.probe")
	link("tests/hop-a.probe", "hop-b.probe")
	// a folder link that dangles to the outside, with a path under it
	link("tests/dangling-dir", filepath.Join(outside, "no-such-folder"))
	outsideMsg := func(p string) string { return "The path is outside the working directory, so it is not listed: " + p }
	for _, p := range []string{
		"tests/exists-abs.probe", "tests/dangling-abs.probe", "tests/dangling-rel.probe", "tests/exists-rel.probe",
		"tests/chain-end.probe", "tests/chain-rel.probe", "tests/chain-abs.probe", "tests/hop-a.probe", "tests/hop-b.probe", "tests/hop-c.probe",
		"tests/dangling-dir", "tests/dangling-dir/x.probe", "tests/dangling-dir/a/b/c.probe", "./tests/../tests/dangling-abs.probe",
	} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if !isErr || got != outsideMsg(p) {
			t.Errorf("%s: %q error=%v, want %q", p, got, isErr, outsideMsg(p))
		}
	}
	// A dangling link whose target is inside: the target does not exist, and that is true to say (nothing outside is being told).
	link("tests/dangling-in.probe", "no-such.probe")
	link("tests/dangling-in-abs.probe", filepath.Join(dir, "tests", "no-such.probe"))
	link("tests/chain-in.probe", "dangling-in.probe")
	for _, p := range []string{"tests/dangling-in.probe", "tests/dangling-in-abs.probe", "tests/chain-in.probe"} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if want := "The path does not exist: " + p; !isErr || got != want {
			t.Errorf("%s: %q error=%v, want %q", p, got, isErr, want)
		}
	}
	// A link to a folder inside, with a path below it that does not exist: the rest of the path is kept when the link is followed, so what is missing below
	// the link is said missing (and the folder the link points to is not listed in its place).
	if err := os.MkdirAll(filepath.Join(dir, "tests", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	link("tests/dir-in", "sub")
	link("tests/dir-in-abs", filepath.Join(dir, "tests", "sub"))
	for _, p := range []string{"tests/dir-in/nope.probe", "tests/dir-in/a/b/c.probe", "tests/dir-in-abs/nope.probe"} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if want := "The path does not exist: " + p; !isErr || got != want {
			t.Errorf("%s: %q error=%v, want %q", p, got, isErr, want)
		}
	}
	// A link to a real file inside is listed as the path itself; a loop of links is not called outside or missing.
	link("tests/real-link.probe", "in.probe")
	if got, isErr := listFilesCall(t, `{"path":"tests/real-link.probe"}`); isErr || got != "tests/real-link.probe" {
		t.Errorf("real link: %q error=%v", got, isErr)
	}
	link("tests/loop-a.probe", "loop-b.probe")
	link("tests/loop-b.probe", "loop-a.probe")
	if got, isErr := listFilesCall(t, `{"path":"tests/loop-a.probe"}`); !isErr || strings.Contains(got, "outside") || strings.Contains(got, "does not exist") {
		t.Errorf("loop: %q error=%v", got, isErr)
	}
}

// A chain of links answers the same whether or not the last target exists, for any length: up to maxLinkHops links the first target that is outside by its text
// decides (so "outside" for an existing and a missing target), and one more link than that is the loop answer for both (the hop that exceeds the limit comes
// before the target is looked at). The old limit was 40 links in this tool and 255 in the system, so a chain of 41 to 254 links told whether its target exists.
func TestListFilesAChainOfLinksAnswersAlikeWhetherOrNotItsTargetExistsForAnyLength(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret.probe"))
	put(t, "tests/in.probe")
	rel := func(from, to string) string {
		r, err := filepath.Rel(filepath.Join(dir, filepath.Dir(from)), to)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// chain makes name-1 -> name-2 -> ... -> name-n -> target, the links between written relative (the last one as given), and returns the first.
	chain := func(name string, n int, target string) string {
		t.Helper()
		for i := 1; i <= n; i++ {
			from := fmt.Sprintf("tests/%s-%d.probe", name, i)
			to := fmt.Sprintf("%s-%d.probe", name, i+1)
			if i == n {
				to = target
			}
			if err := os.Symlink(to, filepath.Join(dir, from)); err != nil {
				t.Skip("no symbolic links here:", err)
			}
		}
		return fmt.Sprintf("tests/%s-1.probe", name)
	}
	const loop = "a loop of links, or too many links in a row"
	const systemLinkHops = 255 // the limit of filepath.EvalSymlinks, which the tool's own limit must equal: written out here and not read from the code under test
	for _, n := range []int{1, 2, 40, 41, 100, 254, 255, 256, 257, 300} {
		var answers = map[string]string{}
		for _, kind := range []struct{ name, target string }{
			{"abs-exists", filepath.Join(outside, "secret.probe")},
			{"abs-missing", filepath.Join(outside, "missing.probe")},
			{"rel-exists", rel("tests/x", filepath.Join(outside, "secret.probe"))},
			{"rel-missing", rel("tests/x", filepath.Join(outside, "missing.probe"))},
		} {
			p := chain(fmt.Sprintf("c%d-%s", n, kind.name), n, kind.target)
			// the path is the same text for every kind, but the answer names it: compare with the name taken out
			got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
			if !isErr {
				t.Fatalf("n=%d %s: %q is not an error", n, kind.name, got)
			}
			answers[kind.name] = strings.ReplaceAll(got, p, "<path>")
		}
		var want string
		switch {
		case n <= systemLinkHops:
			want = "The path is outside the working directory, so it is not listed: <path>"
		default:
			want = "Cannot read <path>: " + loop
		}
		for kind, got := range answers {
			if got != want {
				t.Errorf("a chain of %d links, %s: %q, want %q", n, kind, got, want)
			}
		}
	}
	// A chain that ends inside answers for what is there: a file is listed, a missing one is not there, and a chain over the limit is the loop either way.
	for _, n := range []int{1, 40, 41, 255, 256} {
		present := chain(fmt.Sprintf("in%d-present", n), n, "in.probe")
		missing := chain(fmt.Sprintf("in%d-missing", n), n, "no-such.probe")
		gotP, errP := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, present))
		gotM, errM := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, missing))
		if n <= systemLinkHops {
			if errP || gotP != present {
				t.Errorf("a chain of %d links to a file inside: %q error=%v, want it listed", n, gotP, errP)
			}
			if want := "The path does not exist: " + missing; !errM || gotM != want {
				t.Errorf("a chain of %d links to a missing file inside: %q error=%v, want %q", n, gotM, errM, want)
			}
			continue
		}
		if !errP || !strings.HasSuffix(gotP, loop) || !errM || !strings.HasSuffix(gotM, loop) {
			t.Errorf("a chain of %d links inside: %q error=%v / %q error=%v, want the loop answer for both", n, gotP, errP, gotM, errM)
		}
	}
}

// Nothing is read outside the working directory for a link that points out: a link in the project to a file in a folder that cannot be searched answers
// "outside", as it does for a folder that can (a read of that file would answer "permission denied", and tell the difference). The first resolver read the
// target by its own path through the system; this one reads only through the root and decides the target by its text.
func TestListFilesDoesNotReadOutsideTheRootForALinkThatPointsOut(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a process with the privileges of root can search any folder, so the difference cannot show")
	}
	dir := isolate(t)
	locked := t.TempDir()
	put(t, filepath.Join(locked, "secret.probe"))
	if err := os.Chmod(locked, 0); err != nil {
		t.Skip("cannot make a folder that cannot be searched:", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	put(t, "tests/in.probe")
	for name, target := range map[string]string{"locked-file.probe": filepath.Join(locked, "secret.probe"), "locked-dir": filepath.Join(locked, "sub")} {
		if err := os.Symlink(target, filepath.Join(dir, "tests", name)); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}
	for _, p := range []string{"tests/locked-file.probe", "tests/locked-dir", "tests/locked-dir/x.probe"} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if want := "The path is outside the working directory, so it is not listed: " + p; !isErr || got != want {
			t.Errorf("%s: %q error=%v, want %q", p, got, isErr, want)
		}
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if want := "tests/in.probe\nNot listed: tests/locked-file.probe (link that points outside the working directory)"; isErr || got != want {
		t.Errorf("the walk: %q error=%v, want %q", got, isErr, want)
	}
}

// A file given as the path that is swapped for a link to the outside after the check is not listed: the first stat goes through the root, which refuses the
// link. (A stat of the path through the system follows the link and lists a path that now points outside.)
func TestListFilesTheFirstStatCannotBeLedOutByAFileSwappedAfterTheCheck(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret.probe"))
	put(t, "tests/one.probe")
	t.Cleanup(func() { afterPathCheck = nil })
	afterPathCheck = func() {
		_ = os.Remove(filepath.Join(dir, "tests", "one.probe"))
		_ = os.Symlink(filepath.Join(outside, "secret.probe"), filepath.Join(dir, "tests", "one.probe"))
	}
	got, isErr := listFilesCall(t, `{"path":"tests/one.probe"}`)
	if !isErr || got == "tests/one.probe" {
		t.Errorf("a file swapped for a link to the outside after the check was listed: %q error=%v", got, isErr)
	}
}

// An absolute path inside the working directory is listed, written with the working directory as it is named or with its links resolved (on macOS a
// temporary folder is reached through a link, so the two differ).
func TestListFilesTakesAnAbsolutePathInsideTheWorkingDirectory(t *testing.T) {
	dir := isolate(t)
	put(t, "tests/in.probe")
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{wd, realDir} {
		abs := filepath.Join(base, "tests")
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, abs))
		if want := filepath.ToSlash(filepath.Join(abs, "in.probe")); isErr || got != want {
			t.Errorf("%s: %q error=%v, want %q", abs, got, isErr, want)
		}
	}
}

// One rule for a file given as the path and a file met in the walk: the name decides (it ends in .probe; for a link, the name of the link), and what
// it names must be a regular file inside the working directory.
func TestListFilesTreatsAFileGivenAsThePathLikeAFileInTheWalk(t *testing.T) {
	isolate(t)
	put(t, "tests/login.probe")
	put(t, "tests/notes.txt")
	if err := syscall.Mkfifo("tests/pipe.probe", 0o644); err != nil {
		t.Skip("no named pipes here:", err)
	}
	if err := os.Symlink("notes.txt", "tests/to-notes.probe"); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if err := os.Symlink("login.probe", "tests/alias.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("pipe.probe", "tests/to-pipe.probe"); err != nil {
		t.Fatal(err)
	}
	// The walk: the link named .probe is listed whatever its target is called, the link named .txt is not, the pipe is not, the link to the pipe is named.
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	want := "tests/login.probe\ntests/to-notes.probe\nNot listed: tests/to-pipe.probe (link that does not point to a file)"
	if isErr || got != want {
		t.Errorf("the walk: got\n%s\nerror=%v, want\n%s", got, isErr, want)
	}
	// The same four as the path itself.
	if got, isErr := listFilesCall(t, `{"path":"tests/to-notes.probe"}`); isErr || got != "tests/to-notes.probe" {
		t.Errorf("a link named .probe as the path: %q error=%v", got, isErr)
	}
	if got, isErr := listFilesCall(t, `{"path":"tests/alias.txt"}`); !isErr || got != "Not a .probe file: tests/alias.txt" {
		t.Errorf("a link named .txt as the path: %q error=%v", got, isErr)
	}
	for _, p := range []string{"tests/pipe.probe", "tests/to-pipe.probe"} {
		if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p)); !isErr || got != "Not a regular file, so it is not listed: "+p {
			t.Errorf("%s as the path: %q error=%v", p, got, isErr)
		}
	}
}

func TestListFilesAnswersTheCleanedPath(t *testing.T) {
	isolate(t)
	put(t, "tests/login.probe")
	put(t, "tests/empty/readme.txt")
	for _, p := range []string{"./tests/../tests/login.probe", "tests//login.probe", "./tests/login.probe"} {
		if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p)); isErr || got != "tests/login.probe" {
			t.Errorf("%s: %q error=%v", p, got, isErr)
		}
	}
	if got, isErr := listFilesCall(t, `{"path":"./tests/../tests/empty/"}`); isErr || got != "No .probe files found under tests/empty" {
		t.Errorf("an empty folder: %q error=%v", got, isErr)
	}
}

// A loop of links, and a link whose target cannot be reached, are not said to point outside the working directory; a relative link that leaves the
// working directory and comes back to a file inside is listed; and a link whose target is outside by its text is said to point outside whether or not
// the target exists.
func TestListFilesSaysWhyALinkIsNotListed(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, "tests/real.probe")
	links := [][2]string{
		{"tests/loopa.probe", "loopb.probe"},
		{"tests/loopb.probe", "loopa.probe"},
		{"tests/self.probe", "self.probe"},
		{"tests/back.probe", filepath.Join("..", "..", filepath.Base(dir), "tests", "real.probe")}, // leaves the working directory and returns
		{"tests/gone-out-abs.probe", filepath.Join(outside, "missing.probe")},
		{"tests/gone-out-rel.probe", filepath.Join("..", "..", "missing-fp308.probe")},
		{"tests/gone-in.probe", "missing.probe"},
	}
	for _, l := range links {
		if err := os.Symlink(l[1], l[0]); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}
	reads := recordReads(t)
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	// A target that is outside by its text is not looked at (the two missing ones outside; the missing one inside is answered by the root itself).
	for _, r := range *reads {
		// The missing target inside (tests/missing.probe) is read, and is answered by the root; the two outside are not.
		if strings.Contains(r, "missing-fp308") || strings.Contains(r, filepath.Base(outside)) {
			t.Errorf("the target %q, outside by its text, was looked at", r)
		}
	}
	if len(*reads) == 0 {
		t.Errorf("nothing was read at all, so the check above proves nothing")
	}
	const loop = " (link that cannot be resolved: a loop of links, or too many links in a row)"
	const out = " (link that points outside the working directory)"
	want := "tests/back.probe\ntests/real.probe\nNot listed: " +
		"tests/gone-in.probe (link that cannot be resolved: no such file or directory); " +
		"tests/gone-out-abs.probe" + out + "; tests/gone-out-rel.probe" + out + "; " +
		"tests/loopa.probe" + loop + "; tests/loopb.probe" + loop + "; tests/self.probe" + loop
	if isErr || got != want {
		t.Errorf("got\n%s\nerror=%v, want\n%s", got, isErr, want)
	}
	// A loop given as the path is an error that says so.
	if got, isErr := listFilesCall(t, `{"path":"tests/loopa.probe"}`); !isErr || got != "Cannot read tests/loopa.probe: a loop of links, or too many links in a row" {
		t.Errorf("a loop as the path: %q error=%v", got, isErr)
	}
}

// A link to a file in a folder that cannot be read is not said to point outside either.
func TestListFilesNamesALinkIntoAFolderItCannotRead(t *testing.T) {
	isolate(t)
	put(t, "tests/a.probe")
	put(t, "locked/x.probe")
	if err := os.Symlink(filepath.Join("..", "locked", "x.probe"), "tests/to-locked.probe"); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if err := os.Chmod("locked", 0o000); err != nil {
		t.Skip("cannot take permissions away:", err)
	}
	t.Cleanup(func() { _ = os.Chmod("locked", 0o755) })
	if _, err := os.ReadDir("locked"); err == nil {
		t.Skip("this user can read a folder without permissions (root?), so the case cannot be made")
	}
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	want := "tests/a.probe\nNot listed: tests/to-locked.probe (link that cannot be resolved: permission denied)"
	if isErr || got != want {
		t.Errorf("got\n%s\nerror=%v, want\n%s", got, isErr, want)
	}
}
