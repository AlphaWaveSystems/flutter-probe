//go:build !windows

package mcp

import (
	"errors"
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
	rootRead = func(op, rel string) {
		reads = append(reads, op+" "+rel)
		failAfterTooManyReads(t, len(reads))
	}
	return &reads
}

// readBudget is far more reads than any case here makes (the longest chain of links is 300, which is about 600 reads). A resolver that does not stop at a
// loop of links reads for ever, and without this the test would hang until the timeout of ten minutes.
const readBudget = 10000

// failAfterTooManyReads fails the test, from the goroutine that runs it, when a resolution has made more than readBudget reads.
func failAfterTooManyReads(t *testing.T, n int) {
	t.Helper()
	if n > readBudget {
		t.Fatalf("the resolver made more than %d reads: it does not stop at a loop of links", readBudget)
	}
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
	if rootRead == nil { // no test hook of its own: count the reads anyway, so a resolver that loops fails here and does not hang
		n := 0
		rootRead = func(string, string) { n++; failAfterTooManyReads(t, n) }
		defer func() { rootRead = nil }()
	}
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

// linkIn makes the link name (a path below the working directory) that points to target, and skips the test where links cannot be made.
func linkIn(t *testing.T, name, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		t.Skip("no symbolic links here:", err)
	}
}

// A .. after a link is taken from the link's target, as the system does it, and not from the text of the path: with lnk pointing to deep/inner,
// lnk/../tests/x.probe is deep/tests/x.probe, and lnk/../deep/tests/x.probe is deep/deep/tests/x.probe, which does not exist. The path was cleaned by its text
// before it was resolved, so the tool answered the other way round for both (and said "does not exist" where the system opens the file). The path that is
// answered is the one that was resolved.
func TestListFilesTakesADotDotAfterALinkFromTheLinksTarget(t *testing.T) {
	dir := isolate(t)
	put(t, "deep/tests/x.probe")
	put(t, "tests/y.probe")
	if err := os.MkdirAll("deep/inner", 0o755); err != nil {
		t.Fatal(err)
	}
	linkIn(t, "lnk", filepath.Join("deep", "inner"))
	linkIn(t, "lnk-abs", filepath.Join(dir, "deep", "inner"))
	// links below deep: the path is answered with the name that was given (a link's own name), in the folder it was found in, and not with the name of the target
	linkIn(t, "deep/tests/alias.probe", "x.probe")
	linkIn(t, "deep/tests-link", "tests")
	missing := func(p string) string { return "The path does not exist: " + p }
	for _, c := range []struct{ path, want string }{
		// the system's answer is the file in deep/tests
		{"lnk/../tests/x.probe", "deep/tests/x.probe"},
		{"lnk-abs/../tests/x.probe", "deep/tests/x.probe"},
		{"lnk/./../tests/x.probe", "deep/tests/x.probe"},
		{"lnk//../tests/x.probe", "deep/tests/x.probe"},
		{"tests/../lnk/../tests/x.probe", "deep/tests/x.probe"},
		{"lnk/../tests", "deep/tests/alias.probe\ndeep/tests/x.probe"},
		{"lnk/../tests/", "deep/tests/alias.probe\ndeep/tests/x.probe"},
		{"lnk/..", "deep/tests/alias.probe\ndeep/tests/x.probe"},
		{"lnk/../.", "deep/tests/alias.probe\ndeep/tests/x.probe"},
		{"lnk/../tests/alias.probe", "deep/tests/alias.probe"},
		{"lnk/../tests-link", "deep/tests-link/alias.probe\ndeep/tests-link/x.probe"},
		// what the text of the path would say is not there
		{"lnk/../deep/tests/x.probe", missing("lnk/../deep/tests/x.probe")},
		{"lnk/../y.probe", missing("lnk/../y.probe")},
		{"lnk/../tests/y.probe", missing("lnk/../tests/y.probe")},
		// a .. that follows a folder (not a link) is still taken from the text, and the path is answered as written and cleaned
		{"tests/../tests/y.probe", "tests/y.probe"},
		{"deep/inner/../tests/x.probe", "deep/tests/x.probe"},
		{"./deep/../tests/", "tests/y.probe"},
	} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, c.path))
		if isErr != strings.HasPrefix(c.want, "The path does not exist") || got != c.want {
			t.Errorf("%s: %q error=%v, want %q", c.path, got, isErr, c.want)
		}
	}
}

// The same with a link that points outside the working directory: lnk/../tests/x.probe is a file next to the target, outside, and is answered "outside"
// (it used to be "does not exist", or, with a tests/x.probe inside, that other file, which is not what the system opens). The answer does not depend on
// whether anything is there.
func TestListFilesADotDotAfterALinkOutAnswersOutside(t *testing.T) {
	dir := isolate(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "tests", "x.probe"))
	if err := os.MkdirAll(filepath.Join(outside, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, "tests/x.probe") // the file the cleaned text would name
	relOut, err := filepath.Rel(dir, filepath.Join(outside, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	linkIn(t, "lnk", filepath.Join(outside, "sub"))
	linkIn(t, "lnk-rel", relOut)
	for _, base := range []string{"lnk", "lnk-rel"} {
		for _, rest := range []string{"/../tests/x.probe", "/../tests", "/..", "/../missing/x.probe", "/../../x"} {
			p := base + rest
			got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
			if want := "The path is outside the working directory, so it is not listed: " + p; !isErr || got != want {
				t.Errorf("%s: %q error=%v, want %q", p, got, isErr, want)
			}
		}
	}
	// The one that leaves by its text is refused by its text, as before.
	if got, isErr := listFilesCall(t, `{"path":"lnk/../../x"}`); !isErr || !strings.Contains(got, "outside the working directory") {
		t.Errorf("a path that climbs out: %q error=%v", got, isErr)
	}
}

// A path that ends in a separator, or in a . or .., names a folder: a file with one of them after it is "not a directory" for the system, and the path
// cleaned by its text was listed as the file. A link whose target ends in a separator is the same.
func TestListFilesAPathThatEndsInASeparatorOrADotNamesAFolder(t *testing.T) {
	isolate(t)
	put(t, "tests/in.probe")
	linkIn(t, "tests-link", "tests")
	linkIn(t, "file-link.probe", filepath.Join("tests", "in.probe"))
	linkIn(t, "file-slash.probe", filepath.Join("tests", "in.probe")+"/")
	for _, p := range []string{
		"tests/in.probe/", "tests/in.probe/.", "tests/in.probe/./", "tests/in.probe/..", "tests/in.probe/../", "tests/in.probe//", "tests/in.probe/x",
		"file-link.probe/", "file-link.probe/.", "file-link.probe/..", "file-slash.probe", "file-slash.probe/x",
	} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if want := "Cannot read " + p + ": not a directory"; !isErr || got != want {
			t.Errorf("%s: %q error=%v, want %q", p, got, isErr, want)
		}
	}
	// what is a folder is still listed, with a separator or a . after it, and a link to a file is still the file without them
	for _, c := range []struct{ path, want string }{
		{"tests/", "tests/in.probe"}, {"tests/.", "tests/in.probe"}, {"tests/./", "tests/in.probe"}, {"./tests/../tests/", "tests/in.probe"},
		{"tests-link/", "tests-link/in.probe"}, {"tests-link/.", "tests-link/in.probe"}, {"tests-link/../tests", "tests/in.probe"},
		{"tests/in.probe", "tests/in.probe"}, {"file-link.probe", "file-link.probe"}, {"tests/../tests/in.probe", "tests/in.probe"},
	} {
		if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, c.path)); isErr || got != c.want {
			t.Errorf("%s: %q error=%v, want %q", c.path, got, isErr, c.want)
		}
	}
	// a link met in the walk, whose target ends in a separator after a file, is named with the reason
	linkIn(t, "tests/slash.probe", "in.probe/")
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if want := "tests/in.probe\nNot listed: tests/slash.probe (link that cannot be resolved: not a directory)"; isErr || got != want {
		t.Errorf("the walk: %q error=%v, want %q", got, isErr, want)
	}
}

// The working directory as the system names it may be a link (a temporary folder on macOS, a project reached through a link): an absolute path written with
// it, with dots in it or a link after it, is the same place as one written with the root. The prefix is matched on the text as it is walked, so a path
// that was written with a . or a .. before the working directory is reached is not taken for outside. The name may be shorter than the root (macOS: /var
// for /private/var) or longer (a project reached through a link in a deep folder), and both are tried.
func TestListFilesAnAbsolutePathThroughALinkedWorkingDirectoryWithDots(t *testing.T) {
	for _, layout := range []struct{ name, real, alias string }{
		{"the name is longer than the root", "root", "a/b/c/d/alias"},
		{"the name is shorter than the root", "r1/r2/r3/r4/root", "alias"},
	} {
		t.Run(layout.name, func(t *testing.T) {
			isolate(t)
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			real, alias := filepath.Join(base, layout.real), filepath.Join(base, layout.alias)
			for _, d := range []string{real, filepath.Dir(alias)} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(real)
			put(t, "tests/in.probe")
			put(t, "deep/tests/x.probe")
			if err := os.MkdirAll("deep/inner", 0o755); err != nil {
				t.Fatal(err)
			}
			linkIn(t, "lnk", filepath.Join("deep", "inner"))
			if err := os.Symlink(real, alias); err != nil {
				t.Skip("no symbolic links here:", err)
			}
			t.Chdir(alias)
			if wd, err := os.Getwd(); err != nil || wd != alias {
				t.Skipf("the working directory is %q (%v), not the link %q", wd, err, alias)
			}
			for _, c := range []struct{ path, want string }{
				{alias + "/tests", alias + "/tests/in.probe"},
				{alias + "/./tests/../tests", alias + "/tests/in.probe"},
				{alias + "//tests/in.probe", alias + "/tests/in.probe"},
				{alias + "/tests/in.probe", alias + "/tests/in.probe"},
				{real + "/tests", real + "/tests/in.probe"},
				{alias + "/lnk/../tests/x.probe", "deep/tests/x.probe"},
				{alias + "/lnk/../tests", "deep/tests/x.probe"},
				{filepath.Dir(alias) + "/./" + filepath.Base(alias) + "/tests", filepath.Dir(alias) + "/" + filepath.Base(alias) + "/tests/in.probe"},
				{filepath.Dir(alias) + "/x/../" + filepath.Base(alias) + "/tests", filepath.Dir(alias) + "/" + filepath.Base(alias) + "/tests/in.probe"},
			} {
				got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, c.path))
				if isErr || got != c.want {
					t.Errorf("%s: %q error=%v, want %q", c.path, got, isErr, c.want)
				}
			}
			if p := alias + "/lnk/../deep/tests/x.probe"; true {
				if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p)); !isErr || got != "The path does not exist: "+p {
					t.Errorf("a path that the system does not have: %q error=%v", got, isErr)
				}
			}
			// a path beside the working directory, written with its name, is outside
			if p := filepath.Dir(alias) + "/other/tests"; true {
				if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p)); !isErr || !strings.Contains(got, "outside the working directory") {
					t.Errorf("%s: %q error=%v", p, got, isErr)
				}
			}
		})
	}
}

// The volume of a link's target is compared with the volume of the working directory before it is taken off, whatever is left of the path: a target on
// another drive or on a UNC share (\\host\share\proj\x.probe, with the working directory C:\proj) has the same components as a file inside the working
// directory once its volume is stripped, and was listed as that file. This runs on every system: the volume names are stood in for here (the real ones
// are empty on this one), and what is left of each target after its volume is the root and a file in it.
func TestListFilesAnotherVolumeIsComparedBeforeTheVolumeIsStripped(t *testing.T) {
	dir := isolate(t)
	put(t, "tests/real.probe")
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	prevVol := volumeName
	t.Cleanup(func() { volumeName = prevVol })
	volumeName = func(p string) string {
		for _, v := range []string{`//host/share`, `//HOST/Share`, `//other/share`, `C:`, `d:`} {
			if strings.HasPrefix(p, v+"/") || p == v {
				return v
			}
		}
		return ""
	}
	inside := root + "/tests/real.probe" // the same file, written without a volume: a file inside
	if err := os.Symlink(inside, "tests/same.probe"); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	var names []string
	for i, v := range []string{`//host/share`, `//HOST/Share`, `//other/share`, `C:`, `d:`} {
		name := fmt.Sprintf("tests/v%d.probe", i)
		if err := os.Symlink(v+inside, name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	// in the walk
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	want := "tests/real.probe\ntests/same.probe\nNot listed: "
	for i, n := range names {
		if i > 0 {
			want += "; "
		}
		want += n + " (link that points outside the working directory)"
	}
	if isErr || got != want {
		t.Errorf("the walk: got\n%s\nerror=%v, want\n%s", got, isErr, want)
	}
	// as the path itself, and as a link in the middle of a path
	for _, n := range names {
		for _, p := range []string{n, n + "/x"} {
			got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
			if want := "The path is outside the working directory, so it is not listed: " + p; !isErr || got != want {
				t.Errorf("%s: %q error=%v, want %q", p, got, isErr, want)
			}
		}
	}
	if got, isErr := listFilesCall(t, `{"path":"tests/same.probe"}`); isErr || got != "tests/same.probe" {
		t.Errorf("a target without a volume: %q error=%v", got, isErr)
	}
}

// A target with a volume and no separator after it (C:dir) is relative to the current folder of that drive, which is not known here: it is not looked at
// as a name below the link's folder, and is said to point outside.
func TestListFilesATargetRelativeToTheCurrentFolderOfADriveIsNotLookedAt(t *testing.T) {
	isolate(t)
	put(t, "tests/real.probe")
	prevVol := volumeName
	t.Cleanup(func() { volumeName = prevVol })
	volumeName = func(p string) string {
		if strings.HasPrefix(p, "C:") {
			return "C:"
		}
		return ""
	}
	linkIn(t, "tests/drive.probe", "C:tests/real.probe")
	reads := recordReads(t)
	got, isErr := listFilesCall(t, `{"path":"tests"}`)
	if want := "tests/real.probe\nNot listed: tests/drive.probe (link that points outside the working directory)"; isErr || got != want {
		t.Errorf("got\n%s\nerror=%v, want\n%s", got, isErr, want)
	}
	for _, r := range *reads {
		if strings.Contains(r, "C:") {
			t.Errorf("the target was looked at: %q", r)
		}
	}
}

// A chain of links longer than the limit is refused before the target of the link that exceeds it is read: the number of reads of a link is exactly the
// limit, so a resolver that reads first and counts after (256 reads) or that does not count (reads for ever, which the read budget of the helpers stops)
// is told apart from this one.
func TestListFilesRefusesTheLinkOverTheLimitBeforeReadingIt(t *testing.T) {
	isolate(t)
	put(t, "tests/in.probe")
	const limit = 255 // written out here and not read from the code under test
	chain := func(name string, n int) string {
		for i := 1; i <= n; i++ {
			to := fmt.Sprintf("%s-%d.probe", name, i+1)
			if i == n {
				to = "in.probe"
			}
			linkIn(t, fmt.Sprintf("tests/%s-%d.probe", name, i), to)
		}
		return fmt.Sprintf("tests/%s-1.probe", name)
	}
	readlinks := func(reads []string) (n int) {
		for _, r := range reads {
			if strings.HasPrefix(r, "readlink ") {
				n++
			}
		}
		return n
	}
	for _, c := range []struct {
		name   string
		n      int
		loop   bool
		reads  int
		answer string
	}{
		{"ok", limit, false, limit, ""},
		{"over", limit + 1, true, limit, "Cannot read %s: a loop of links, or too many links in a row"},
		{"far-over", limit + 40, true, limit, "Cannot read %s: a loop of links, or too many links in a row"},
	} {
		p := chain(c.name, c.n)
		reads := recordReads(t)
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p))
		if c.loop {
			if want := fmt.Sprintf(c.answer, p); !isErr || got != want {
				t.Errorf("%s: %q error=%v, want %q", c.name, got, isErr, want)
			}
		} else if isErr || got != p {
			t.Errorf("%s: %q error=%v, want it listed", c.name, got, isErr)
		}
		if n := readlinks(*reads); n != c.reads {
			t.Errorf("%s: %d links were read, want exactly %d", c.name, n, c.reads)
		}
	}
	// a link to itself stops at the limit as well, and does not read for ever
	linkIn(t, "tests/self.probe", "self.probe")
	reads := recordReads(t)
	if got, isErr := listFilesCall(t, `{"path":"tests/self.probe"}`); !isErr || got != "Cannot read tests/self.probe: a loop of links, or too many links in a row" {
		t.Errorf("a link to itself: %q error=%v", got, isErr)
	}
	if n := readlinks(*reads); n != limit {
		t.Errorf("a link to itself: %d reads of the link, want %d", n, limit)
	}
}

// A .. after a link goes up from where the link led, also when the link adds no folder to go up from (a link to ".") or goes up its own target (a link to
// "deep/.."): the cleaned text names another place there, and the path that is answered is the one that was resolved. With the working directory named 001,
// lnk-dot/../001/tests/y.probe is tests/y.probe of the working directory (the system opens it), and the answer must not be "001/tests/y.probe".
func TestListFilesADotDotAfterALinkThatAddsNoFolderAnswersThePathItResolved(t *testing.T) {
	dir := isolate(t)
	base := filepath.Base(dir)
	put(t, "tests/y.probe")
	put(t, "x.probe")
	if err := os.MkdirAll("deep", 0o755); err != nil {
		t.Fatal(err)
	}
	linkIn(t, "lnk-dot", ".")
	linkIn(t, "lnk-up", "deep/..") // written as is: filepath.Join would clean it to "."
	linkIn(t, "lnk-dot-abs", dir)
	for _, c := range []struct{ path, want string }{
		{"lnk-dot/../" + base + "/tests/y.probe", "tests/y.probe"},
		{"lnk-dot/./../" + base + "/tests/y.probe", "tests/y.probe"},
		{"lnk-dot/../" + base + "/tests", "tests/y.probe"},
		{"lnk-up/../" + base + "/x.probe", "x.probe"},
		{"lnk-dot-abs/../" + base + "/x.probe", "x.probe"},
		{"lnk-dot/lnk-up/../" + base + "/x.probe", "x.probe"},
		// where the cleaned text is the place, it is still answered as written
		{"tests/../tests/y.probe", "tests/y.probe"},
		{"lnk-dot/tests/y.probe", "lnk-dot/tests/y.probe"},
		{"lnk-dot/tests/../tests/y.probe", "lnk-dot/tests/y.probe"}, // a .. that goes up a part written after the link, not the link's target
	} {
		got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, c.path))
		if isErr || got != c.want {
			t.Errorf("%s: %q error=%v, want %q", c.path, got, isErr, c.want)
		}
	}
}

// An absolute path is known inside by two spellings: the working directory as the system names it (os.Getwd) and its real path. One spelled through a
// link above the working directory that neither of them uses (the parent of a working directory that is itself a link, written through another name) names
// a file inside and is answered as outside: matching it would mean resolving the folders above the root, outside it. A relative path and the two spellings
// work. This test pins the refusal, which is documented as a limit.
func TestListFilesAnAbsolutePathThroughAnotherLinkAboveTheWorkingDirectoryIsOutside(t *testing.T) {
	isolate(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "real", "proj")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(real)
	put(t, "tests/y.probe")
	alias, wdlink := filepath.Join(base, "alias"), filepath.Join(base, "wdlink")
	if err := os.Symlink(filepath.Join(base, "real"), alias); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if err := os.Symlink(real, wdlink); err != nil {
		t.Fatal(err)
	}
	t.Chdir(wdlink)
	if wd, err := os.Getwd(); err != nil || wd != wdlink {
		t.Skipf("the working directory is %q (%v), not the link %q", wd, err, wdlink)
	}
	for _, p := range []string{wdlink + "/tests/y.probe", real + "/tests/y.probe", "tests/y.probe"} {
		if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p)); isErr || got != p {
			t.Errorf("%s: %q error=%v, want it listed", p, got, isErr)
		}
	}
	p := alias + "/proj/tests/y.probe" // the system opens this file, which is inside
	if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, p)); !isErr || got != "The path is outside the working directory, so it is not listed: "+p {
		t.Errorf("%s: %q error=%v, want the refusal that is documented", p, got, isErr)
	}
}

// On Windows the working directory may be named on one volume and be on another (a junction: C:\proj is D:\real\proj). A path on the working directory's
// volume that is not under the working directory as it is named is not on the root's volume, and its components, with the volume off, are not places in the
// root: C:\real\proj\x.probe is not D:\real\proj\x.probe. The volumes are stood in for (//c and //d), and resolveInside is called with the names written out.
func TestResolveInsideAPathOnTheWorkingDirectorysVolumeMustBeUnderTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.probe"), []byte("test \"t\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"lnk-same-names": "//c/real/proj/x.probe", "lnk-wd": "//c/wd/x.probe", "lnk-root": "//d/real/proj/x.probe", "lnk-other": "//e/real/proj/x.probe"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}
	rootDir, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer rootDir.Close()
	prev := volumeName
	t.Cleanup(func() { volumeName = prev })
	volumeName = func(p string) string {
		for _, v := range []string{"//c", "//d", "//e"} {
			if strings.HasPrefix(p, v+"/") || p == v {
				return v
			}
		}
		return ""
	}
	const root, wd = "//d/real/proj", "//c/wd"
	for _, c := range []struct {
		p       string
		want    string // the real path, or "" for outside
		comment string
	}{
		{"//c/real/proj/x.probe", "", "on the working directory's volume, with the root's components: not under the working directory"},
		{"lnk-same-names", "", "a link to it"},
		{"//c/wd/x.probe", root + "/x.probe", "under the working directory as it is named"},
		{"lnk-wd", root + "/x.probe", "a link to it"},
		{"//c/wd/../real/proj/x.probe", "", "leaves the working directory by its text and comes back through the root's components"},
		{"//d/real/proj/x.probe", root + "/x.probe", "on the root's volume"},
		{"lnk-root", root + "/x.probe", "a link to it"},
		{"//e/real/proj/x.probe", "", "on a third volume"},
		{"lnk-other", "", "a link to it"},
	} {
		got, err := resolveInside(rootDir, root, wd, c.p)
		switch {
		case c.want == "" && !errors.Is(err, errOutsideRoot):
			t.Errorf("%s (%s): %q, %v; want outside", c.p, c.comment, got.real, err)
		case c.want != "" && (err != nil || got.real != c.want):
			t.Errorf("%s (%s): %q, %v; want %q", c.p, c.comment, got.real, err, c.want)
		}
	}
	// The working directory is matched by whole names, not by the start of the text: with the working directory //c/wd and the root //d/wd2, //c/wd2/x.probe
	// starts with the text of the working directory and is not under it (its first name is wd2, not wd), and with the root's components it would be the root's file.
	got, err := resolveInside(rootDir, "//d/wd2", wd, "//c/wd2/x.probe")
	if !errors.Is(err, errOutsideRoot) {
		t.Errorf("//c/wd2/x.probe next to the working directory //c/wd: %q, %v; want outside", got.real, err)
	}
	if err := os.Symlink("//c/wd2/x.probe", filepath.Join(dir, "lnk-wd2")); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveInside(rootDir, "//d/wd2", wd, "lnk-wd2"); !errors.Is(err, errOutsideRoot) {
		t.Errorf("a link to it: %q, %v; want outside", got.real, err)
	}
	if got, err := resolveInside(rootDir, "//d/wd2", wd, "//c/wd/x.probe"); err != nil || got.real != "//d/wd2/x.probe" {
		t.Errorf("under the working directory, with this root: %q, %v; want //d/wd2/x.probe", got.real, err)
	}
}

// A .. that a link's own target holds goes up inside the target and says nothing about the path as written: with lnk pointing to deep/inner/.. (which is
// deep), lnk/x.probe is the file deep/x.probe, and is answered as it was written. Only a .. written in the path after a followed link makes the answer the
// resolved path; counting the .. of the target as well answered deep/x.probe, the same file under another name.
func TestListFilesADotDotInALinksTargetDoesNotChangeTheEchoedPath(t *testing.T) {
	isolate(t)
	put(t, "deep/x.probe")
	if err := os.MkdirAll("deep/inner", 0o755); err != nil {
		t.Fatal(err)
	}
	linkIn(t, "lnk", "deep/inner/..")
	for _, c := range []struct{ path, want string }{
		{"lnk/x.probe", "lnk/x.probe"},
		{"lnk", "lnk/x.probe"},
		{"lnk/", "lnk/x.probe"},
		{"lnk/./x.probe", "lnk/x.probe"},
	} {
		if got, isErr := listFilesCall(t, fmt.Sprintf(`{"path":%q}`, c.path)); isErr || got != c.want {
			t.Errorf("%s: %q error=%v, want %q", c.path, got, isErr, c.want)
		}
	}
}
