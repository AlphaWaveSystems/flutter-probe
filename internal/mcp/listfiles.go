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
// relative path that leaves it (..), are refused whether or not they exist, so the answer does not tell which paths exist outside. The text is cleaned for
// that check alone (so a path whose cleaned text leaves the folder is refused even if a link would lead back in); what is then resolved is the text as
// it was given, link by link, as the system does it (a .. after a link is taken from the link's target, not from the folder the link is in, and
// a path that ends in a separator or in a . names a folder). It is decided again after symbolic links are resolved. Hidden folders, node_modules and build below the given path are not entered. A symbolic link to a folder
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
	// exists, and a UNC path given on Windows must not be resolved (that opens a connection to the host it names). The cleaned text is used for this check
	// only; the resolver below gets the path as it was written, because the system takes a .. after a link from the link's target.
	clean := filepath.Clean(path)
	if filepath.IsAbs(path) {
		if !within(root, clean) && !within(wd, clean) {
			return outside()
		}
	} else if !filepath.IsLocal(path) {
		return outside()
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
	res, err := resolveInside(rootDir, root, wd, path)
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
	rel, err := filepath.Rel(root, res.real)
	if err != nil {
		return "Cannot read " + path + ": " + err.Error(), err
	}
	start := filepath.ToSlash(rel) // "." for the root itself
	info, err := rootDir.Stat(start)
	if err != nil {
		return "Cannot read " + path + ": " + reasonOf(err), err
	}
	// The path is echoed from here on as the cleaned text (./tests/../tests/login.probe is tests/login.probe), as the walk writes the paths below a folder,
	// when the cleaned text names the place that was resolved; when a .. went up from a link's target, the cleaned text names another place, and the path
	// shown is the one that was resolved (the folder the last name was found in, and that name).
	shown := filepath.ToSlash(clean)
	if !res.exact {
		shown = start
		if res.hasName {
			shown = pathpkg.Join(res.parent, res.name)
		}
	}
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
		skipped = append(skipped, fmt.Sprintf("%s (%s)", pathpkg.Join(shown, under(p)), why))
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
		files = append(files, pathpkg.Join(shown, under(p)))
		return nil
	})
	if walkErr != nil {
		return "Cannot read " + path + ": " + reasonOf(walkErr), walkErr
	}
	sort.Strings(skipped)
	notes := ""
	if len(skipped) > 0 {
		named := skipped
		if len(named) > maxNamedSkips {
			named = named[:maxNamedSkips]
		}
		notes = "\nNot listed: " + strings.Join(named, "; ")
		if more := len(skipped) - len(named); more > 0 {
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

// resolved is what resolveInside answers: the place a path names, and what is needed to say which path was resolved.
type resolved struct {
	real string // the place, absolute, with every link resolved
	// exact is true when the path as written, cleaned by its text (a . dropped, a .. cancelling the name before it), names the same place as real. It is
	// false when a .. went up from the target of a link: lnk/../x is not the x next to lnk when lnk points into another folder.
	exact bool
	// parent and name are, for a path whose last part is a name (not a . or .. or a trailing separator): the folder, as a slash path under the root, that
	// the name was found in, and the name as written (the name of a link, not of its target). hasName is false when there is none, or when the
	// folder was not inside the root while the walk was above it.
	parent, name string
	hasName      bool
}

// pathElem is a component of a path that is still to be walked; fromLink is true for a component that comes from the target of a link, last for the last
// component of the path as it was written.
type pathElem struct {
	name     string
	fromLink bool
	last     bool
}

// frame is a component of the place reached so far; linked is true for a component that comes from the target of a link.
type frame struct {
	name   string
	linked bool
}

// resolveInside resolves p, the path as it was written (absolute, or relative to the working directory), to the place it names with every symbolic link
// resolved, reading only through rootDir and only inside the root. wd is the working directory as the system names it and root with its links resolved.
//
// It walks the path component by component, as the system does: a link is replaced by its target and the walk goes on (a .. that follows a link is taken
// from the link's target, not from the folder the link was in), a . or .. or a trailing separator after something that is not a folder is the system's
// "not a directory", and nothing is cleaned beforehand. Nothing is read for a part of a path that lies above the root or outside it by its text, and
// a link whose target is outside by its text (an absolute path that is not under the root, a relative one that goes up out of it and does not come back,
// another volume) answers errOutsideRoot before anything beyond it is looked at: so a link that points out answers alike whether or not its target exists out
// there, for a chain of links as well (and a chain over maxLinkHops answers errLinkLoop, whatever is at its end: the hop that exceeds the limit is refused
// before its target is read). A component that does not exist answers the system's error (fs.ErrNotExist), which is true to say about a place inside.
func resolveInside(rootDir *os.Root, root, wd, p string) (resolved, error) {
	sep := string(filepath.Separator)
	rootVol, wdVol := volumeName(root), volumeName(wd)
	rootElems := pathNames(root[len(rootVol):])
	wdElems := pathNames(wd[len(wdVol):])
	depth0 := len(rootElems)
	isRoot := func(stack []frame) bool {
		if len(stack) < depth0 {
			return false
		}
		for i, e := range rootElems {
			if stack[i].name != e {
				return false
			}
		}
		return true
	}
	fromRoot := func() []frame {
		stack := make([]frame, 0, depth0+4)
		for _, e := range rootElems {
			stack = append(stack, frame{name: e})
		}
		return stack
	}
	// start gives the components of an absolute path, which is walked from the top. The volume is compared before it is stripped: a path on another volume
	// (another drive, a UNC share, a device path) is outside and is not looked at, whatever is left of it when its volume name is taken off, and resolving
	// a UNC path would make Windows open a connection to the host it names. The volume of the working directory as the system names it is allowed too when
	// it is not the root's (a junction: C:\proj is D:\real\proj), but only for a path that starts with the working directory as it is named: the rest of
	// such a path, with its volume off, would be taken for a place on the root's volume.
	start := func(abs string, fromLink bool) ([]pathElem, error) {
		v := volumeName(abs)
		if volumesDiffer(v, rootVol) {
			if volumesDiffer(v, wdVol) || !hasPrefixNames(pathNames(abs[len(v):]), wdElems) {
				return nil, errOutsideRoot
			}
		}
		return pathElems(abs[len(v):], fromLink), nil
	}
	var (
		stack   []frame
		pending []pathElem
		err     error
	)
	if filepath.IsAbs(p) {
		if pending, err = start(p, false); err != nil {
			return resolved{}, err
		}
	} else {
		stack, pending = fromRoot(), pathElems(p, false)
	}
	if len(pending) > 0 {
		pending[len(pending)-1].last = true
	}
	// The working directory, named as the system names it, is the root: a path written through a link above the root, as the working directory is, is the
	// same place as the one written with the root.
	rebase := func() {
		if wd != root && !isRoot(stack) && len(stack) == len(wdElems) {
			for i, e := range wdElems {
				if stack[i].name != e {
					return
				}
			}
			stack = fromRoot()
		}
	}
	res := resolved{exact: true}
	notDir := false    // the last component reached is not a folder
	afterLink := false // a link was followed, and no component of the path as written has been taken since: a .. now goes up from where the link led
	hops := 0
	for len(pending) > 0 {
		rebase()
		el := pending[0]
		pending = pending[1:]
		switch el.name {
		case ".", "..":
			if notDir {
				return resolved{}, &fs.PathError{Op: "lstat", Err: syscall.ENOTDIR}
			}
			if el.name == ".." && !el.fromLink && (afterLink || (len(stack) > 0 && stack[len(stack)-1].linked)) {
				// The .. is written after a link (or after a part of the path that a link led to), and takes the folder above where the link led, which is not
				// the folder above the link: the cleaned text names another place. A link that leads nowhere new (to ".") or that goes up its own target
				// ("deep/..") adds no folder to go up from, and is still such a case.
				res.exact = false
			}
			if el.name == ".." && len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		// Above the root, and on the way to the working directory as the system names it (which may be longer than the root, or shorter): a part of the text of
		// the path, nothing to read.
		if len(stack) < depth0 || (wd != root && !isRoot(stack) && len(stack) < len(wdElems)) {
			stack = append(stack, frame{el.name, el.fromLink})
			afterLink = afterLink && el.fromLink
			continue
		}
		if !isRoot(stack) {
			return resolved{}, errOutsideRoot
		}
		dir := make([]string, 0, len(stack)-depth0)
		for _, f := range stack[depth0:] {
			dir = append(dir, f.name)
		}
		rel := strings.Join(append(dir, el.name), sep)
		if el.last {
			res.parent, res.name, res.hasName = pathpkg.Join(append([]string{"."}, dir...)...), el.name, true
		}
		if rootRead != nil {
			rootRead("lstat", rel)
		}
		fi, err := rootDir.Lstat(rel)
		if err != nil {
			return resolved{}, err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			stack = append(stack, frame{el.name, el.fromLink})
			afterLink = afterLink && el.fromLink
			notDir = !fi.IsDir()
			continue
		}
		if hops++; hops > maxLinkHops {
			return resolved{}, errLinkLoop
		}
		if rootRead != nil {
			rootRead("readlink", rel)
		}
		target, err := rootDir.Readlink(rel)
		if err != nil {
			return resolved{}, err
		}
		notDir = false
		afterLink = true
		tv := volumeName(target)
		switch {
		case filepath.IsAbs(target) || (tv == "" && target != "" && os.IsPathSeparator(target[0])):
			// An absolute target; one with a separator in front and no volume (\dir on Windows) is on the volume of the working directory.
			if tv == "" {
				target = rootVol + target
			}
			rest, err := start(target, true)
			if err != nil {
				return resolved{}, err
			}
			stack, pending = nil, append(rest, pending...)
		case tv != "":
			// A target with a volume and no separator after it (C:dir on Windows) is relative to the current folder of that drive, which is not the folder
			// of the link and is not known here: not looked at, as it is outside as far as can be said.
			return resolved{}, errOutsideRoot
		default:
			pending = append(pathElems(target, true), pending...)
		}
	}
	rebase()
	if !isRoot(stack) {
		return resolved{}, errOutsideRoot
	}
	res.real = root
	if len(stack) > depth0 {
		names := make([]string, 0, len(stack)-depth0)
		for _, f := range stack[depth0:] {
			names = append(names, f.name)
		}
		res.real = root + sep + strings.Join(names, sep)
	}
	return res, nil
}

// hasPrefixNames reports whether names starts with prefix.
func hasPrefixNames(names, prefix []string) bool {
	if len(names) < len(prefix) {
		return false
	}
	for i, p := range prefix {
		if names[i] != p {
			return false
		}
	}
	return true
}

// pathNames splits a path into its components, without cleaning it: a .. stays where it is written, because the system resolves a link before a .. that
// follows it. Empty components (a doubled separator) are dropped.
func pathNames(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r < 128 && os.IsPathSeparator(byte(r)) })
}

// pathElems is pathNames as the components to walk. A path that ends in a separator names a folder, as the system has it (a file with a / after it is "not
// a directory"), which is written as a . at the end, a component the walk checks the same way.
func pathElems(p string, fromLink bool) []pathElem {
	names := pathNames(p)
	elems := make([]pathElem, 0, len(names)+1)
	for _, n := range names {
		elems = append(elems, pathElem{name: n, fromLink: fromLink})
	}
	if p != "" && os.IsPathSeparator(p[len(p)-1]) {
		elems = append(elems, pathElem{name: ".", fromLink: fromLink})
	}
	return elems
}

// statLinkInRoot is Stat of the link p (a slash path under the root, met in the walk), following it only inside the working directory: the link is resolved
// by resolveInside, which decides a target outside by its text and reads nothing outside the root, and what it names is then read through the root again.
func statLinkInRoot(rootDir *os.Root, root, wd, p string) (fs.FileInfo, error) {
	res, err := resolveInside(rootDir, root, wd, filepath.FromSlash(p))
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, res.real)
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
