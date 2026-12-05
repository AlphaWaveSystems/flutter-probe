package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/flowglob"
)

// CollectFilesGlob finds the .probe files `probe test` runs for the given paths, like CollectFiles, but a folder is read with the
// globs of probe.yaml tests.include: they are relative to that folder, `*` stays in one folder, `**` crosses folders, a `!` glob
// removes files. No globs means every .probe file under the folder, as CollectFiles. A file named in paths is always run.
func CollectFilesGlob(paths, globs []string) ([]string, error) {
	set, err := flowglob.Compile(globs, ".probe")
	if err != nil {
		return nil, fmt.Errorf("tests.include %w", err)
	}
	if set.Empty() {
		return CollectFiles(paths)
	}
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, p)
			continue
		}
		err = filepath.Walk(p, func(path string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if fi.IsDir() || !strings.HasSuffix(path, ".probe") {
				return nil
			}
			rel, rerr := filepath.Rel(p, path)
			if rerr == nil && set.Match(rel) {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// ExecutionOrder is the result of OrderFiles.
type ExecutionOrder struct {
	Files     []string // the ordered files first, then the others in their given order
	Ordered   int      // how many of Files, from the start, are the ordered ones
	Unmatched []string // names of the order that no file matches
}

// OrderFiles puts the files that names select first, in the order of names; the other files follow in their given order. A name is a
// file name without .probe ("login") or a path that ends the file's path ("auth/login", with or without .probe); a name that several
// files match selects all of them, in their given order, and a file is listed once, at its first name. A name no file matches is
// reported in Unmatched and does not stop the run.
func OrderFiles(files, names []string) ExecutionOrder {
	out := ExecutionOrder{}
	used := make(map[string]bool, len(files))
	for _, name := range names {
		n := strings.TrimSuffix(filepath.ToSlash(strings.TrimSpace(name)), ".probe")
		if n == "" {
			continue
		}
		matched := false
		for _, f := range files {
			if !matchesOrderName(f, n) {
				continue
			}
			matched = true
			if !used[f] {
				used[f] = true
				out.Files = append(out.Files, f)
			}
		}
		if !matched {
			out.Unmatched = append(out.Unmatched, name)
		}
	}
	out.Ordered = len(out.Files)
	for _, f := range files {
		if !used[f] {
			out.Files = append(out.Files, f)
		}
	}
	return out
}

// matchesOrderName reports whether file is the one n names: n is the file's path without .probe, or the end of it from a folder.
func matchesOrderName(file, n string) bool {
	f := strings.TrimSuffix(filepath.ToSlash(file), ".probe")
	return f == n || strings.HasSuffix(f, "/"+n)
}

// skippedAfterFailure is the result of an ordered file that did not run because an earlier ordered file had a failed test and
// tests.continue_on_failure is false.
func skippedAfterFailure(file, failed string) TestResult {
	return TestResult{
		TestName: filepath.Base(file),
		File:     file,
		Skipped:  true,
		Row:      -1,
		Error:    fmt.Errorf("not run: execution order stopped after a failure in %s (tests.continue_on_failure is false)", failed),
	}
}

// failedResults reports whether any of the results is a failed test (not a pass and not a skip).
func failedResults(results []TestResult) bool {
	for _, r := range results {
		if !r.Passed && !r.Skipped {
			return true
		}
	}
	return false
}
