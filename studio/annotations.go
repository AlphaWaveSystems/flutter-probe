package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/srcmap"
)

// Annotated tests in Studio (FP-229). flutter_probe_gen turns the @ProbeTest annotations of a Flutter project into .probe files under tests/generated/,
// each block headed by a "# Source: lib/x.dart:N" comment (internal/srcmap). The window treats such a file as a read-only product of the Dart source:
// a save is refused here, whoever asks (the window or the automation endpoint), a banner names the source, "Open source" jumps to the Dart line and
// "Regenerate" runs the build. Dart files themselves are never read or written by the window.

const (
	generateTimeout   = 10 * time.Minute
	maxGenerateOutput = 16 << 10 // tail of build_runner's output kept for the window
)

// generatedBelowRoot reports whether real (a path with its links resolved) lies in a tests/generated folder below the folder the person opened. Only the
// part below the root is judged, so a workspace that itself sits in a folder called tests/generated is still a workspace; the comparison ignores case,
// as the file systems of macOS and Windows do.
func generatedBelowRoot(roots []string, real string) bool {
	for _, root := range roots {
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rr, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(rr, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		// The last part is the file name; a folder pair tests/generated in front of it is what counts.
		for i := 0; i+1 < len(parts)-1; i++ {
			if strings.EqualFold(parts[i], "tests") && strings.EqualFold(parts[i+1], "generated") {
				return true
			}
		}
		return false
	}
	return false
}

// generatedRefusal is why a save into tests/generated is refused.
func generatedRefusal(p string) error {
	return fmt.Errorf("%s is in tests/generated: flutter_probe_gen writes it from the annotated Dart source and the next build overwrites it. Edit the @ProbeTest in the Dart file and press Regenerate", p)
}

// GeneratedBlock is one block of a generated file and the Dart place it comes from.
type GeneratedBlock struct {
	Line     int    `json:"line"`     // 1-based line of the block header in the .probe file
	Source   string `json:"source"`   // "lib/screens/login.dart:12"
	File     string `json:"file"`     // "lib/screens/login.dart"
	DartLine int    `json:"dartLine"` // 12
}

// GeneratedInfo says what the window needs to treat a .probe file as the product of annotations.
type GeneratedInfo struct {
	// Generated is true for a file in tests/generated: the window opens it read-only and Save refuses it.
	Generated bool `json:"generated"`
	// Blocks lists the "# Source:" entries of the file, in file order; empty for a hand-written file.
	Blocks []GeneratedBlock `json:"blocks"`
}

// GeneratedFileInfo reads the source map of an open .probe file. The path passes the check ReadFile makes.
func (a *App) GeneratedFileInfo(path string) (GeneratedInfo, error) {
	roots := a.automationRoots()
	real, err := probeFileWithinRoots(roots, path)
	if err != nil {
		return GeneratedInfo{}, err
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return GeneratedInfo{}, err
	}
	info := GeneratedInfo{Generated: generatedBelowRoot(roots, real), Blocks: []GeneratedBlock{}}
	for _, blk := range srcmap.Parse(string(b)).Blocks() {
		info.Blocks = append(info.Blocks, GeneratedBlock{Line: blk.Line, Source: blk.Loc.String(), File: blk.Loc.File, DartLine: blk.Loc.Line})
	}
	return info, nil
}

// sourcePath resolves a "lib/x.dart:12" reference to a Dart file inside the open workspace. The reference is relative to the workspace and has no ".."
// segment; the file must be a regular .dart file after its links are resolved and must stay inside the workspace. It returns the real path and the line.
func (a *App) sourcePath(ref string) (string, int, error) {
	loc, ok := srcmap.ParseRef(strings.TrimSpace(ref))
	if !ok {
		return "", 0, fmt.Errorf("%q is not a Dart source reference such as lib/screen.dart:12", ref)
	}
	if filepath.IsAbs(loc.File) || strings.HasPrefix(loc.File, "/") || strings.HasPrefix(loc.File, `\`) || hasDotDotSegment(loc.File) {
		return "", 0, fmt.Errorf("%s: a source reference is relative to the workspace and does not climb out of it", loc.File)
	}
	if !strings.HasSuffix(loc.File, ".dart") {
		return "", 0, fmt.Errorf("%s: only .dart files can be opened", loc.File)
	}
	a.mu.Lock()
	ws := a.workspace
	a.mu.Unlock()
	if ws == "" {
		return "", 0, errors.New("open a workspace first")
	}
	abs, err := filepath.Abs(filepath.Join(ws, filepath.FromSlash(loc.File)))
	if err != nil {
		return "", 0, err
	}
	real, err := resolveInRoots([]string{ws}, abs, false)
	if err != nil {
		return "", 0, fmt.Errorf("%s: not found inside the workspace", loc.File)
	}
	if !strings.HasSuffix(real, ".dart") {
		return "", 0, fmt.Errorf("%s: only .dart files can be opened", loc.File)
	}
	if st, err := os.Stat(real); err != nil || !st.Mode().IsRegular() {
		return "", 0, fmt.Errorf("%s: not a regular file in the workspace", loc.File)
	}
	return real, loc.Line, nil
}

// editorLauncher opens a file at a line in the person's editor. It is a variable so a test can stand in for the editor. The default is the code
// command of VS Code (code --goto file:line), which is what the FlutterProbe extension runs in; with no such command it fails and the window offers
// the location to copy.
var editorLauncher = func(file string, line int) error {
	bin, err := exec.LookPath("code")
	if err != nil {
		return errors.New("the code command of VS Code was not found on PATH")
	}
	// file is absolute, so it cannot be read as an option; the arguments are passed without a shell. The code command hands the file to a running
	// editor and returns, so the wait is short and bounded.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, "--goto", fmt.Sprintf("%s:%d", file, line)).Run()
}

// OpenDartSource opens the Dart file a generated block comes from at its line, in the editor on this machine, and returns "file:line" as it opened.
// When no editor can be started it returns the error and the window shows the reference so a person can open it by hand.
func (a *App) OpenDartSource(ref string) (string, error) {
	real, line, err := a.sourcePath(ref)
	if err != nil {
		return "", err
	}
	if err := editorLauncher(real, line); err != nil {
		return "", fmt.Errorf("%v: open %s yourself", err, strings.TrimSpace(ref))
	}
	return strings.TrimSpace(ref), nil
}

// RegenerateResult is what a build of the annotated tests answers.
type RegenerateResult struct {
	OK      bool   `json:"ok"`
	Output  string `json:"output"` // the tail of the build's output
	Message string `json:"message"`
}

var pubspecDep = func(pkg string) *regexp.Regexp { return regexp.MustCompile(`(?m)^\s*` + pkg + `\s*:`) }

// missingGenerator lists the packages pubspec.yaml lacks for the annotation build.
func missingGenerator(pubspec string) []string {
	var missing []string
	for _, pkg := range []string{"flutter_probe_annotation", "flutter_probe_gen", "build_runner"} {
		if !pubspecDep(pkg).MatchString(pubspec) {
			missing = append(missing, pkg)
		}
	}
	return missing
}

// dartBuild runs `dart run build_runner build` in dir and returns the tail of its output. It is a variable so a test can stand in for dart.
var dartBuild = func(ctx context.Context, dir string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "dart", "run", "build_runner", "build")
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	var out tailWriter
	out.max = maxGenerateOutput
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.buf.Bytes(), err
}

// tailWriter keeps the last max bytes written to it.
type tailWriter struct {
	buf bytes.Buffer
	max int
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - t.max; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}

// RegenerateTests runs the flutter_probe_gen build in the open workspace, so the Dart annotations are turned into the .probe files again. The command is
// fixed (dart run build_runner build), it takes the run slot (so it does not overlap a run, and Cancel stops it) and it has a time limit. It runs the
// project's own build code, as the same command does in a terminal.
func (a *App) RegenerateTests() (RegenerateResult, error) {
	a.mu.Lock()
	ws := a.workspace
	a.mu.Unlock()
	if ws == "" {
		return RegenerateResult{}, errors.New("open a workspace first")
	}
	pub, err := os.ReadFile(filepath.Join(ws, "pubspec.yaml"))
	if err != nil {
		return RegenerateResult{}, errors.New("no pubspec.yaml in the workspace: open the folder of the Flutter project")
	}
	if missing := missingGenerator(string(pub)); len(missing) > 0 {
		return RegenerateResult{}, fmt.Errorf("nothing was run: pubspec.yaml does not list %s (flutter_probe_annotation is a dependency; flutter_probe_gen and build_runner are dev_dependencies)", strings.Join(missing, ", "))
	}
	ctx, cancel, err := a.claimRun()
	if err != nil {
		return RegenerateResult{}, err
	}
	defer a.releaseRun(cancel)
	ctx, stop := context.WithTimeout(ctx, generateTimeout)
	defer stop()
	raw, runErr := dartBuild(ctx, ws)
	res := RegenerateResult{Output: oneLineTail(string(bytes.ToValidUTF8(raw, []byte("?"))), ws)}
	switch {
	case runErr == nil:
		res.OK = true
		res.Message = "Regenerated the tests from the Dart annotations."
	case errors.Is(runErr, exec.ErrNotFound):
		res.Message = "The dart tool was not found on PATH: install the Flutter or Dart SDK and put dart on PATH."
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.Message = fmt.Sprintf("The build did not finish within %s and was stopped.", generateTimeout)
	case errors.Is(ctx.Err(), context.Canceled):
		res.Message = "The build was cancelled."
	default:
		res.Message = "dart run build_runner build failed; the output below says why."
	}
	return res, nil
}

// oneLineTail keeps the line breaks of the build output (a person reads it as a log) but removes the workspace path and control characters that
// are not a line break or a tab.
func oneLineTail(s, root string) string {
	s = withoutPaths(s, root)
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '‮' || r == '⁦' || r == '⁧' || r == '⁨' || r == '⁩' {
			return -1
		}
		return r
	}, s)
}
