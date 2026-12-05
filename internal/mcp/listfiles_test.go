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
	for _, p := range []string{"..", "../" + filepath.Base(outside), outside, filepath.Join(outside, "secret.probe"), "tests/../.."} {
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
	want := "tests/file-link.probe\ntests/real.probe\ntests/sub/inner.probe"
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
