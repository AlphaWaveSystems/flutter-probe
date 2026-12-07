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

// afterStartStat is a test hook like afterPathCheck, run after the stat of the given path through the root and before the walk starts: the walk is
// the part that must go through the root too, and swapping the folder here is the only way to tell that apart from the stat. It is nil in the server.
var afterStartStat func()

// listFiles is the list_files tool: the .probe files under a folder, one path per line, sorted. It walks the folder itself. It used to run
// `probe lint <path> --list`, a flag the lint command has never had, so every call answered "unknown flag: --list" (FP-308).
//
// path is a folder, or one .probe file; empty means tests. It must lie inside the working directory (the project root the server is started
// in). That is decided on the text of the path first, before anything is read: an absolute path that is not under the working directory, and a
// relative path that leaves it (..), are refused whether or not they exist, so the answer does not tell which paths exist outside. It is decided again
// after symbolic links are resolved. Hidden folders, node_modules and build below the given path are not entered. A symbolic link to a folder
// is not followed; a symbolic link to a .probe file is listed when the file it points to lies inside the working directory.
//
// One rule for a file, whether it is the path itself or met in the walk: the name decides (it ends in .probe, the name of a link and not of its
// target), and what it names must be a regular file inside the working directory. A single file is answered as the cleaned path.
// The reads (the stat of the path and the walk) go through os.OpenRoot on the working directory, so a path is resolved once, inside it, and a link swapped
// in after the check cannot lead out of it.
//
// What the walk does not list is not hidden: a folder below the path that cannot be opened, and a .probe link that is not listed (broken, outside
// the working directory, a loop of links, not a file), are named after the list with the reason of each, up to maxNamedSkips, and the rest are counted. The list itself
// still succeeds. A hidden folder, node_modules and build are left out by rule and not named (run_tests, which runs the tests, does enter them).
func (s *Server) listFiles(id any, path string) *mcpResponse {
	text, err := listProbeFiles(path)
	return textResp(id, text, err)
}

func listProbeFiles(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		path = "tests"
	}
	wd, root, err := workspaceRoot()
	if err != nil {
		return "Cannot read the working directory: " + err.Error(), err
	}
	outside := func() (string, error) {
		msg := "The path is outside the working directory, so it is not listed: " + path
		return msg, errors.New(msg)
	}
	// The text of the path decides first, and nothing is read for a path it puts outside: the answer for a path outside must not depend on whether it
	// exists, and a UNC path given on Windows must not be resolved (that opens a connection to the host it names).
	abs := filepath.Clean(path)
	if filepath.IsAbs(path) {
		if !within(root, abs) && !within(wd, abs) {
			return outside()
		}
	} else {
		if !filepath.IsLocal(path) {
			return outside()
		}
		abs = filepath.Join(wd, path)
	}
	// Everything below the text check goes through the workspace root: a path is resolved once, inside it, and nothing outside it is read whatever is
	// swapped for a link after the check (a folder for a link to the outside, say). The resolver reads only through the root, link by link, and decides a
	// link's target by its text before it looks at anything beyond it, so the answer for a link that points out does not depend on whether its target
	// exists out there.
	rootDir, err := os.OpenRoot(root)
	if err != nil {
		return "Cannot read the working directory: " + err.Error(), err
	}
	defer rootDir.Close()
	real, err := resolveInside(rootDir, root, wd, abs)
	switch {
	case errors.Is(err, errOutsideRoot):
		return outside()
	case errors.Is(err, fs.ErrNotExist):
		msg := "The path does not exist: " + path
		return msg, errors.New(msg)
	case err != nil:
		return "Cannot read " + path + ": " + reasonOf(err), err
	}
	if afterPathCheck != nil {
		afterPathCheck()
	}
	rel, err := filepath.Rel(root, real)
	if err != nil {
		return "Cannot read " + path + ": " + err.Error(), err
	}
	start := filepath.ToSlash(rel) // "." for the root itself
	info, err := rootDir.Stat(start)
	if err != nil {
		return "Cannot read " + path + ": " + reasonOf(err), err
	}
	// path is echoed cleaned from here on (./tests/../tests/login.probe is tests/login.probe), as the walk writes the paths below a folder.
	shown := filepath.ToSlash(filepath.Clean(path))
	if !info.IsDir() {
		// The same rule as for a file met in the walk: the name that was given decides, not the name of what a link points to, and what it names must
		// be a regular file (a named pipe, a socket or a device called x.probe is not a test).
		if !strings.HasSuffix(shown, ".probe") {
			msg := "Not a .probe file: " + path
			return msg, errors.New(msg)
		}
		if !info.Mode().IsRegular() {
			msg := "Not a regular file, so it is not listed: " + path
			return msg, errors.New(msg)
		}
		return shown, nil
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
	if afterStartStat != nil {
		afterStartStat()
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
			ti, err := statLinkInRoot(rootDir, root, wd, p)
			switch {
			case err == nil && ti.Mode().IsRegular():
			case err == nil:
				skip(p, "link that does not point to a file")
				return nil
			case errors.Is(err, errOutsideRoot):
				skip(p, "link that points outside the working directory")
				return nil
			default: // a target that does not exist, a loop of links, a folder on the way that cannot be read
				skip(p, "link that cannot be resolved: "+reasonOf(err))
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
		return "No .probe files found under " + shown + notes, nil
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

// volumeName is the system's, a variable so a test can stand in for a Windows volume (the table below runs on every system). rootRead is a test hook,
// called before every read of the file system that the resolver makes (the operation and the path below the root); it is nil in the server. Neither is
// set in the server.
var (
	volumeName = filepath.VolumeName
	rootRead   func(op, rel string)
)

// volumesDiffer reports whether two volume names (filepath.VolumeName of a target and of the working directory) name different volumes. A drive letter and
// a UNC share compare without regard to case, as Windows does. An extended path (\\?\C:) or a device path (\\.\C:) has the prefix in its volume name, so
// it differs from C: and counts as outside, which is the safe side (a target inside the working directory written in that form is not listed). On Linux and
// macOS both names are empty and the answer is false. Compiled and vetted for Windows, not run there.
func volumesDiffer(target, root string) bool {
	return !strings.EqualFold(target, root)
}

// errOutsideRoot is the answer for a path, or the target of a link, that is not inside the working directory.
var errOutsideRoot = errors.New("outside the working directory")

// errLinkLoop is the answer for a link that leads back to itself, or a chain of links longer than the system follows.
var errLinkLoop = errors.New("a loop of links, or too many links in a row")

// maxLinkHops is how many links one resolution follows: the limit of filepath.EvalSymlinks, which this resolver replaces. A chain longer than this answers the
// same whatever its last target is, because the hop that exceeds the limit comes before the target is looked at.
const maxLinkHops = 255

// resolveInside resolves p, an absolute path that lies inside root (or wd, the working directory as the system names it) by its text, to the path it names
// with every symbolic link resolved, reading only through rootDir and only inside the root.
//
// It walks the path component by component, as the system does: a link is replaced by its target and the walk goes on (a .. that follows a link is taken
// from the link's target, not from the folder the link was in). Nothing is read for a part of a path that lies above the root or outside it by its text, and
// a link whose target is outside by its text (an absolute path that is not under the root, a relative one that goes up out of it and does not come back,
// another volume) answers errOutsideRoot before anything beyond it is looked at: so a link that points out answers alike whether or not its target exists out
// there, for a chain of links as well (and a chain over maxLinkHops answers errLinkLoop, whatever is at its end). A component that does not exist
// answers the system's error (fs.ErrNotExist), which is true to say about a place inside.
func resolveInside(rootDir *os.Root, root, wd, p string) (string, error) {
	sep := string(filepath.Separator)
	vol := filepath.VolumeName(root)
	rootElems := pathElems(root[len(vol):])
	depth0 := len(rootElems)
	isRoot := func(stack []string) bool {
		if len(stack) < depth0 {
			return false
		}
		for i, e := range rootElems {
			if stack[i] != e {
				return false
			}
		}
		return true
	}
	// start gives the stack and the components still to walk for an absolute path: a path written with the working directory as the system names it is the
	// same place as one written with the root, so it starts from the root; any other path starts from the top and is decided by its text as it is walked.
	start := func(abs string) ([]string, []string) {
		if abs == wd || strings.HasPrefix(abs, wd+sep) {
			abs = root + abs[len(wd):]
		}
		if abs == root || strings.HasPrefix(abs, root+sep) {
			return append([]string(nil), rootElems...), pathElems(abs[len(root):])
		}
		return nil, pathElems(abs[len(filepath.VolumeName(abs)):])
	}
	stack, pending := start(p)
	hops := 0
	for len(pending) > 0 {
		e := pending[0]
		pending = pending[1:]
		switch e {
		case ".":
			continue
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if len(stack) < depth0 {
			stack = append(stack, e) // above the root: a part of the text of the path, nothing to read
			continue
		}
		if !isRoot(stack) {
			return "", errOutsideRoot
		}
		rel := strings.Join(append(append([]string(nil), stack[depth0:]...), e), sep)
		if rootRead != nil {
			rootRead("lstat", rel)
		}
		fi, err := rootDir.Lstat(rel)
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			stack = append(stack, e)
			continue
		}
		if hops++; hops > maxLinkHops {
			return "", errLinkLoop
		}
		if rootRead != nil {
			rootRead("readlink", rel)
		}
		target, err := rootDir.Readlink(rel)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			// A target on another volume (another drive, a UNC share, a device path) is outside and is not looked at: resolving a UNC path would make
			// Windows open a connection to the host the link names.
			if volumesDiffer(volumeName(target), volumeName(root)) {
				return "", errOutsideRoot
			}
			var rest []string
			stack, rest = start(target)
			pending = append(rest, pending...)
		} else {
			pending = append(pathElems(target), pending...)
		}
	}
	if !isRoot(stack) {
		return "", errOutsideRoot
	}
	if len(stack) == depth0 {
		return root, nil
	}
	return root + sep + strings.Join(stack[depth0:], sep), nil
}

// pathElems splits a path into its components, without cleaning it: a .. stays where it is written, because the system resolves a link before a .. that
// follows it.
func pathElems(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r < 128 && os.IsPathSeparator(byte(r)) })
}

// statLinkInRoot is Stat of the link p (a slash path under the root, met in the walk), following it only inside the working directory: the link is resolved
// by resolveInside, which decides a target outside by its text and reads nothing outside the root, and what it names is then read through the root again.
func statLinkInRoot(rootDir *os.Root, root, wd, p string) (fs.FileInfo, error) {
	real, err := resolveInside(rootDir, root, wd, root+string(filepath.Separator)+filepath.FromSlash(p))
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, real)
	if err != nil {
		return nil, errOutsideRoot
	}
	return rootDir.Stat(filepath.ToSlash(rel))
}

// reasonOf is the system's reason without the absolute path that the error also carries ("permission denied").
func reasonOf(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// workspaceRoot is the working directory as the system names it (wd), and with symbolic links resolved (root).
func workspaceRoot() (wd, root string, err error) {
	wd, err = os.Getwd()
	if err != nil {
		return "", "", err
	}
	root, err = filepath.EvalSymlinks(wd)
	return wd, root, err
}

// within reports whether p is root or lies under it. Both are absolute and have their symbolic links resolved.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
