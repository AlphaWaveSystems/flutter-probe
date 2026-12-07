package mcp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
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
	real, err := resolveInside(root, wd, abs)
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

// errOutsideRoot is the answer for a path, or the target of a link, that is not inside the working directory.
var errOutsideRoot = errors.New("outside the working directory")

// errLinkLoop is the answer for a link that leads back to itself, or a chain of links longer than the system follows.
var errLinkLoop = errors.New("a loop of links, or too many links in a row")

// maxLinkHops bounds how many links a path that does not exist is followed through (the system's own limit is the same order).
const maxLinkHops = 40

// resolveInside resolves the symbolic links of p, an absolute path that lies inside root (or wd, the working directory as the system names it) by its
// text, and answers errOutsideRoot when they lead out of root.
//
// A path that does not exist is answered as outside too when a link on the way to it, taken by the first link met from the top of the path, points
// outside: tests/link/x where link points out of root, and tests/link where link itself is dangling and points to <outside>/missing.probe. The answer for a
// link that points out must not depend on whether its target exists out there (else the tool would tell which paths exist outside), so the target of
// that link is decided by its text, as for any other path, before anything beyond it is looked at (see followDanglingLink). A path that does not exist
// and has no link on the way, or whose links lead to a missing place inside root, is answered with the error of the system (does not exist).
func resolveInside(root, wd, p string) (string, error) {
	return resolveInsideN(root, wd, p, 0)
}

func resolveInsideN(root, wd, p string, hops int) (string, error) {
	real, err := evalSymlinks(p)
	if err == nil {
		if !within(root, real) {
			return "", errOutsideRoot
		}
		return real, nil
	}
	if errors.Is(err, syscall.ELOOP) || strings.Contains(err.Error(), "too many links") {
		return "", errLinkLoop
	}
	if errors.Is(err, fs.ErrNotExist) {
		if r, handled, ferr := followDanglingLink(root, wd, p, hops); handled {
			return r, ferr
		}
	}
	return "", err
}

// followDanglingLink looks, from the working directory down, for the first component of p that is a symbolic link (an Lstat of each prefix of p through the
// workspace root, which refuses to look outside it). Where there is one, the rest of the path is rebuilt on
// the target of the link, as the system would resolve it, and:
//   - a target that lies outside by its text (an absolute path out of root and wd, a relative one that leaves it, another volume) is errOutsideRoot, and
//     nothing is looked at;
//   - any other target is resolved the same way (so a chain of links is followed, up to maxLinkHops), and answers what that resolution answers: outside,
//     a loop, or does not exist.
//
// handled is false when no component of p is a link before the first one that does not exist: the path simply does not exist.
func followDanglingLink(root, wd, p string, hops int) (string, bool, error) {
	if hops >= maxLinkHops {
		return "", true, errLinkLoop
	}
	// The components are looked at through the workspace root, as every other read of the tool is, so nothing outside it can be reached whatever the path
	// is made of: p is cut to its part below the working directory (as the root names it, or as the system names it).
	sep := string(filepath.Separator)
	var base string
	switch {
	case p == root || strings.HasPrefix(p, root+sep):
		base = root
	case p == wd || strings.HasPrefix(p, wd+sep):
		base = wd
	default:
		return "", false, nil // not written with the working directory under either name: the text of p was decided before, and nothing more is looked at
	}
	rootDir, err := os.OpenRoot(root)
	if err != nil {
		return "", false, nil
	}
	defer rootDir.Close()
	elems := strings.FieldsFunc(strings.TrimPrefix(p, base), func(r rune) bool { return r < 128 && os.IsPathSeparator(byte(r)) })
	curRel := ""
	for i, e := range elems {
		// By text, without cleaning: the system resolves a link before a .. that follows it.
		if curRel == "" {
			curRel = e
		} else {
			curRel += sep + e
		}
		fi, err := rootDir.Lstat(curRel)
		if err != nil {
			return "", false, nil // this part does not exist (or the root refuses it), and no link came before it
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		target, err := rootDir.Readlink(curRel)
		if err != nil {
			return "", true, err
		}
		var np string
		if filepath.IsAbs(target) {
			if volumesDiffer(volumeName(target), volumeName(root)) {
				return "", true, errOutsideRoot
			}
			np = target
		} else {
			np = parentOf(base+sep+curRel) + sep + target
		}
		if tail := elems[i+1:]; len(tail) > 0 {
			np += sep + strings.Join(tail, sep)
		}
		if c := filepath.Clean(np); !within(root, c) && !within(wd, c) {
			return "", true, errOutsideRoot
		}
		r, err := resolveInsideN(root, wd, np, hops+1)
		return r, true, err
	}
	return "", false, nil
}

// parentOf is p without its last element, by the text and without cleaning it (a/b/../c gives a/b/..): the system resolves a link before a .. that
// follows it, and filepath.Dir would not. It is empty when nothing is left to cut.
func parentOf(p string) string {
	i := len(p) - 1
	for i >= 0 && os.IsPathSeparator(p[i]) {
		i--
	}
	for i >= 0 && !os.IsPathSeparator(p[i]) {
		i--
	}
	for i > 0 && os.IsPathSeparator(p[i]) {
		i--
	}
	if i <= 0 {
		return ""
	}
	return p[:i+1]
}

// statLinkInRoot is Stat of the link p (a slash path under the root), following it only inside the working directory. The root refuses a link whose
// target is an absolute path, and one whose relative target leaves the root on its way, even when it ends inside. For those the target is resolved
// here to find where it lies under the root, and what is read is then read through the root again, so a link swapped in after this cannot lead out of
// it. As for the path of the tool, the text of the target decides first: a target that is outside by its text is not looked at, so the reason does
// not tell whether it exists. wd is the working directory as the system names it, root the same with its links resolved; a target may be written
// either way.
func statLinkInRoot(rootDir *os.Root, root, wd, p string) (fs.FileInfo, error) {
	info, err := rootDir.Stat(p)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return info, err
	}
	target, rerr := rootDir.Readlink(p)
	if rerr != nil {
		return nil, err
	}
	if filepath.IsAbs(target) {
		// A target on another volume (another drive, a UNC share, a device path) is outside, and is not looked at: resolving a UNC path would make
		// Windows open a connection to the host the link names.
		if volumesDiffer(volumeName(target), volumeName(root)) {
			return nil, errOutsideRoot
		}
	} else {
		// p comes from the walk, which follows no link to a folder, so the folder of p is a real folder under the root. The target is appended as it
		// is written, not cleaned, because the system resolves a link in it before a .. that follows.
		target = filepath.Join(root, filepath.FromSlash(pathpkg.Dir(p))) + string(filepath.Separator) + target
	}
	if c := filepath.Clean(target); !within(root, c) && !within(wd, c) {
		return nil, errOutsideRoot
	}
	t, err := resolveInside(root, wd, target)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, t)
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
