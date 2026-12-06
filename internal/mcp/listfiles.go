package mcp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxListedFiles caps what list_files returns, so a folder of a hundred thousand files cannot fill the answer of a tool call.
const maxListedFiles = 5000

// maxNamedSkips caps how many unreadable entries the answer names; the rest are counted.
const maxNamedSkips = 10

// skippedDirs are the folders below the given path that list_files does not enter besides hidden ones (a name that starts with a dot: .git, .dart_tool,
// .worktrees with whole copies of the repository in it): dependency and build output that holds no test of the project.
var skippedDirs = map[string]bool{"node_modules": true, "build": true}

// listFiles is the list_files tool: the .probe files under a folder, one path per line, sorted. It walks the folder itself. It used to run
// `probe lint <path> --list`, a flag the lint command has never had, so every call answered "unknown flag: --list" (FP-308).
//
// path is a folder, or one .probe file; empty means tests. It must lie inside the working directory (the project root the server is started
// in), after symbolic links are resolved. Hidden folders, node_modules and build below the given path are not entered. A symbolic link to a folder
// is not followed; a symbolic link to a .probe file is listed when the file it points to lies inside the working directory.
//
// What the walk cannot read is not hidden: a folder below the path that cannot be opened, and a .probe link that cannot be listed (broken, outside
// the working directory, not a file), are named after the list with the reason, up to maxNamedSkips, and the rest are counted. The list itself
// still succeeds. A hidden folder, node_modules and build are left out by rule and not named (run_tests, which runs the tests, does enter them).
func (s *Server) listFiles(id any, path string) *mcpResponse {
	text, err := listProbeFiles(path)
	return textResp(id, text, err)
}

func listProbeFiles(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		path = "tests"
	}
	root, err := workspaceRoot()
	if err != nil {
		return "Cannot read the working directory: " + err.Error(), err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "Cannot resolve " + path + ": " + err.Error(), err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			msg := "The path does not exist: " + path
			return msg, errors.New(msg)
		}
		return "Cannot read " + path + ": " + err.Error(), err
	}
	if !within(root, real) {
		msg := "The path is outside the working directory, so it is not listed: " + path
		return msg, errors.New(msg)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "Cannot read " + path + ": " + err.Error(), err
	}
	if !info.IsDir() {
		if !strings.HasSuffix(real, ".probe") {
			msg := "Not a .probe file: " + path
			return msg, errors.New(msg)
		}
		return filepath.ToSlash(path), nil
	}

	var files, skipped []string
	skip := func(p string, why string) {
		rel, rerr := filepath.Rel(real, p)
		if rerr != nil {
			rel = filepath.Base(p)
		}
		skipped = append(skipped, fmt.Sprintf("%s (%s)", filepath.ToSlash(filepath.Join(path, rel)), why))
	}
	walkErr := filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == real {
				return err
			}
			skip(p, reasonOf(err)) // an unreadable folder below the path is named in the answer, not the whole answer lost
			return nil
		}
		if d.IsDir() {
			if p != real && (strings.HasPrefix(d.Name(), ".") || skippedDirs[d.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".probe") {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(p)
			if err != nil {
				skip(p, "link that cannot be resolved: "+reasonOf(err))
				return nil
			}
			if !within(root, target) {
				skip(p, "link that points outside the working directory")
				return nil
			}
			if ti, err := os.Stat(target); err != nil || !ti.Mode().IsRegular() {
				skip(p, "link that does not point to a file")
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(real, p)
		if err != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(filepath.Join(path, rel)))
		return nil
	})
	if walkErr != nil {
		return "Cannot read " + path + ": " + walkErr.Error(), walkErr
	}
	sort.Strings(skipped)
	notes := ""
	if len(skipped) > 0 {
		shown := skipped
		if len(shown) > maxNamedSkips {
			shown = shown[:maxNamedSkips]
		}
		notes = "\nNot listed, could not be read: " + strings.Join(shown, "; ")
		if more := len(skipped) - len(shown); more > 0 {
			notes += fmt.Sprintf("; and %d more", more)
		}
	}
	if len(files) == 0 {
		return "No .probe files found under " + filepath.ToSlash(path) + notes, nil
	}
	sort.Strings(files)
	var more int
	if len(files) > maxListedFiles {
		more = len(files) - maxListedFiles
		files = files[:maxListedFiles]
	}
	out := strings.Join(files, "\n")
	if more > 0 {
		out += fmt.Sprintf("\n... and %d more not listed (the most listed is %d); pass a narrower path", more, maxListedFiles)
	}
	return out + notes, nil
}

// reasonOf is the system's reason without the absolute path that the error also carries ("permission denied").
func reasonOf(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// workspaceRoot is the working directory with symbolic links resolved.
func workspaceRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(wd)
}

// within reports whether p is root or lies under it. Both are absolute and have their symbolic links resolved.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
