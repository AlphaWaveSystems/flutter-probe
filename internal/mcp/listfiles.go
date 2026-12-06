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

// afterPathCheck is a test hook, run between the check that the path lies inside the working directory and the first read of it: the tests swap a folder for
// a link to the outside there, which a local process could do in that gap. It is nil in the server.
var afterPathCheck func()

// listFiles is the list_files tool: the .probe files under a folder, one path per line, sorted. It walks the folder itself. It used to run
// `probe lint <path> --list`, a flag the lint command has never had, so every call answered "unknown flag: --list" (FP-308).
//
// path is a folder, or one .probe file; empty means tests. It must lie inside the working directory (the project root the server is started
// in), after symbolic links are resolved. Hidden folders, node_modules and build below the given path are not entered. A symbolic link to a folder
// is not followed; a symbolic link to a .probe file is listed when the file it points to lies inside the working directory.
// The reads (the stat of the path and the walk) go through os.OpenRoot on the working directory, so a path is resolved once, inside it, and a link swapped
// in after the check cannot lead out of it.
//
// What the walk does not list is not hidden: a folder below the path that cannot be opened, and a .probe link that is not listed (broken, outside
// the working directory, not a file), are named after the list with the reason of each, up to maxNamedSkips, and the rest are counted. The list itself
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
	if afterPathCheck != nil {
		afterPathCheck()
	}
	// Everything below the check goes through the workspace root: a path is resolved once, inside it, and nothing outside it can be reached whatever is
	// swapped for a link after the check above (a folder for a link to the outside, say). The check above only chooses the message.
	rootDir, err := os.OpenRoot(root)
	if err != nil {
		return "Cannot read the working directory: " + err.Error(), err
	}
	defer rootDir.Close()
	rel, err := filepath.Rel(root, real)
	if err != nil {
		return "Cannot read " + path + ": " + err.Error(), err
	}
	start := filepath.ToSlash(rel) // "." for the root itself
	info, err := rootDir.Stat(start)
	if err != nil {
		return "Cannot read " + path + ": " + reasonOf(err), err
	}
	if !info.IsDir() {
		if !strings.HasSuffix(real, ".probe") {
			msg := "Not a .probe file: " + path
			return msg, errors.New(msg)
		}
		return filepath.ToSlash(path), nil
	}

	// below is a slash path under the root; under gives it relative to the given path.
	under := func(p string) string {
		if start == "." {
			return p
		}
		if p == start {
			return "."
		}
		return strings.TrimPrefix(p, start+"/")
	}
	var files, skipped []string
	skip := func(p string, why string) {
		skipped = append(skipped, fmt.Sprintf("%s (%s)", filepath.ToSlash(filepath.Join(path, filepath.FromSlash(under(p)))), why))
	}
	walkErr := fs.WalkDir(rootDir.FS(), start, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == start {
				return err
			}
			skip(p, reasonOf(err)) // an unreadable folder below the path is named in the answer, not the whole answer lost
			return nil
		}
		if d.IsDir() {
			if p != start && (strings.HasPrefix(d.Name(), ".") || skippedDirs[d.Name()]) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".probe") {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// The link is followed through the root, which refuses a target that is not inside it.
			ti, err := statLinkInRoot(rootDir, root, p)
			switch {
			case err == nil && ti.Mode().IsRegular():
			case err == nil:
				skip(p, "link that does not point to a file")
				return nil
			case errors.Is(err, fs.ErrNotExist):
				skip(p, "link that cannot be resolved: "+reasonOf(err))
				return nil
			default:
				skip(p, "link that points outside the working directory")
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		files = append(files, filepath.ToSlash(filepath.Join(path, filepath.FromSlash(under(p)))))
		return nil
	})
	if walkErr != nil {
		return "Cannot read " + path + ": " + reasonOf(walkErr), walkErr
	}
	sort.Strings(skipped)
	notes := ""
	if len(skipped) > 0 {
		shown := skipped
		if len(shown) > maxNamedSkips {
			shown = shown[:maxNamedSkips]
		}
		notes = "\nNot listed: " + strings.Join(shown, "; ")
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

// volumeName and evalSymlinks are the system's, as variables so a test can stand in for a Windows volume (the table below runs on every system) and count
// the resolutions. They are never set in the server.
var (
	volumeName   = filepath.VolumeName
	evalSymlinks = filepath.EvalSymlinks
)

// volumesDiffer reports whether two volume names (filepath.VolumeName of a target and of the working directory) name different volumes. A drive letter and
// a UNC share compare without regard to case, as Windows does. An extended path (\\?\C:) or a device path (\\.\C:) has the prefix in its volume name, so
// it differs from C: and counts as outside, which is the safe side (a target inside the working directory written in that form is not listed). On Linux and
// macOS both names are empty and the answer is false. Compiled and vetted for Windows, not run there.
func volumesDiffer(target, root string) bool {
	return !strings.EqualFold(target, root)
}

// errOutsideRoot is the answer of statLinkInRoot for a link whose target is not inside the working directory.
var errOutsideRoot = errors.New("link target is outside the working directory")

// statLinkInRoot is Stat of a link under the root, following the link only inside it. The root refuses a link whose target is an absolute path, even one
// that leads back inside, so an absolute target that lies inside root is followed here by its path under the root (and still through the root, so
// nothing outside it is reached; the check only decides whether to try). It gives up after 40 hops, as the system does.
func statLinkInRoot(rootDir *os.Root, root, p string) (fs.FileInfo, error) {
	for hops := 0; hops < 40; hops++ {
		info, err := rootDir.Stat(p)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return info, err
		}
		target, rerr := rootDir.Readlink(p)
		if rerr != nil || !filepath.IsAbs(target) {
			return nil, errOutsideRoot
		}
		// A target on another volume (another drive, a UNC share, a device path) is outside, and is not looked at: resolving a UNC path would make
		// Windows open a connection to the host the link names.
		if volumesDiffer(volumeName(target), volumeName(root)) {
			return nil, errOutsideRoot
		}
		// The target's own path is resolved only to find where it lies under the root (a temporary folder may be reached through a link, as on macOS);
		// what is read is then read through the root, so a link swapped in after this cannot lead out of it.
		t, eerr := evalSymlinks(target)
		if eerr != nil {
			return nil, eerr
		}
		if !within(root, t) {
			return nil, errOutsideRoot
		}
		rel, rerr := filepath.Rel(root, t)
		if rerr != nil {
			return nil, errOutsideRoot
		}
		p = filepath.ToSlash(rel)
	}
	return nil, errOutsideRoot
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
