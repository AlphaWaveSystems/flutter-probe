package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// list_annotated_tests and generate_annotated_tests (FP-228): the MCP side of the annotation DSL (`flutter_probe_annotation` for the
// annotations, `flutter_probe_gen` for the build_runner builder that writes `tests/generated/<path>.probe` from `lib/<path>.dart`).
// Both are free and local, like every tool of this server. write_test also refuses a path inside tests/generated, because the next
// build overwrites it: the annotated Dart source is what an agent edits.

const (
	generatedDir          = "tests/generated"
	maxAnnotatedFiles     = 5000    // Dart files read below lib/
	maxAnnotatedFileBytes = 1 << 20 // one Dart file
	maxAnnotatedListed    = 200     // entries one answer lists
	maxGeneratedChecked   = 200     // generated files parse-checked after a build
	generateTimeout       = 10 * time.Minute
	maxGenerateOutput     = 16 << 10 // tail of build_runner's output
)

// annotationUse matches the four annotations the builder turns into a test file, the same list as its own text pre-check.
var annotationUse = regexp.MustCompile(`@(ProbeSuite|ProbeTest|ProbeRecipe|ProbeCompositeTest)\b`)

var annotationTools = []mcpTool{
	{
		Name:        "list_annotated_tests",
		Description: `List the Dart files of a Flutter project that declare tests as annotations (@ProbeSuite, @ProbeTest, @ProbeRecipe, @ProbeCompositeTest from flutter_probe_annotation), with the tests/generated/<path>.probe file the flutter_probe_gen builder writes for each, as JSON: {project, generator_ready, missing, count, files:[{source, annotations, generated, state}]}. state is "missing" (no generated file yet), "stale" (the Dart file is newer than the generated one) or "current". Read-only: nothing is written and no build runs. It counts the annotation text in lib/**/*.dart (a comment line is skipped); the analyzer, which the build uses, has the last word, so a count can be higher than what the build emits. generator_ready is false, with the missing pieces listed, when pubspec.yaml lacks flutter_probe_annotation, flutter_probe_gen or build_runner. Edit the annotated Dart source, never the generated file.`,
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"project": {Type: "string", Description: "Folder of the Flutter project (the one with pubspec.yaml); default: the current directory"},
			},
		},
	},
	{
		Name:        "generate_annotated_tests",
		Description: `Run the flutter_probe_gen build (dart run build_runner build) in a Flutter project, so the annotated Dart sources are turned into .probe files under tests/generated/, then parse-check each generated file with the strict ProbeScript parser. Returns JSON: {ok, project, command, output, generated:[{path, parses, error}]}. ok is true only when the build exited 0 and every generated file parses. The project must list flutter_probe_annotation, flutter_probe_gen and build_runner in pubspec.yaml; otherwise nothing runs and the missing pieces are named. The command is fixed (no other arguments are accepted), runs in the project folder with a 10 minute limit, and executes the project's own build code, as dart run build_runner does in a terminal. Needs the dart tool on PATH. delete_conflicting_outputs "true" adds --delete-conflicting-outputs, which overwrites a file already in tests/generated that the build did not write; leave it off unless the build asks for it. Run it again after every edit of an annotated file, then run_tests on tests/.`,
		InputSchema: mcpSchema{
			Type: "object",
			Properties: map[string]mcpProp{
				"project":                    {Type: "string", Description: "Folder of the Flutter project (the one with pubspec.yaml); default: the current directory"},
				"delete_conflicting_outputs": {Type: "string", Description: "\"true\" adds --delete-conflicting-outputs (overwrites a file in tests/generated the build did not write); default: off"},
			},
		},
	},
}

func init() { tools = append(tools, annotationTools...) }

// dartRunner runs the dart tool in a folder and returns the tail of its output. It is a variable so a test can stand in for dart.
var dartRunner = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "dart", args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	var out tailBuffer
	out.max = maxGenerateOutput
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.bytes(), err
}

// isGeneratedPath reports whether a path lies inside a tests/generated folder, after the path is made absolute and cleaned (so ./,
// .. and a trailing separator do not hide it) and the folder it sits in is resolved when it exists (so a symlink does not hide it).
func isGeneratedPath(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	dir := filepath.Dir(abs)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		abs = filepath.Join(real, filepath.Base(abs))
	}
	parts := strings.Split(filepath.ToSlash(abs), "/")
	// The last element is the file name; a folder called generated in the path is what counts.
	for i := 0; i+1 < len(parts)-1; i++ {
		if strings.EqualFold(parts[i], "tests") && strings.EqualFold(parts[i+1], "generated") {
			return true
		}
	}
	return false
}

// generatedRefusal is the answer write_test gives for a path inside tests/generated.
func generatedRefusal(path string) string {
	return fmt.Sprintf("refused: %s is inside tests/generated, which flutter_probe_gen overwrites on every build. "+
		"Edit the annotated Dart source (@ProbeSuite or @ProbeTest in lib/) and call generate_annotated_tests instead; "+
		"list_annotated_tests shows which source writes which generated file.", path)
}

// projectDir resolves the project argument to a folder that exists.
func projectDir(arg string) (string, error) {
	dir := strings.TrimSpace(arg)
	if dir == "" {
		dir = "."
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("project %q: %v", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project %q is not a folder", dir)
	}
	return dir, nil
}

// generatorMissing lists what pubspec.yaml lacks for the annotation build. A missing pubspec.yaml is an error.
func generatorMissing(dir string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "pubspec.yaml"))
	if err != nil {
		return nil, fmt.Errorf("no pubspec.yaml in %s: is this the folder of a Flutter project?", dir)
	}
	text := string(b)
	var missing []string
	for _, pkg := range []string{"flutter_probe_annotation", "flutter_probe_gen", "build_runner"} {
		if !regexp.MustCompile(`(?m)^\s*` + pkg + `\s*:`).MatchString(text) {
			missing = append(missing, pkg)
		}
	}
	return missing, nil
}

type annotatedFile struct {
	Source      string         `json:"source"`
	Annotations map[string]int `json:"annotations"`
	Generated   string         `json:"generated"`
	State       string         `json:"state"`
}

// annotationCounts counts the annotations of a Dart source. A line that is a // comment is skipped.
func annotationCounts(src string) map[string]int {
	counts := map[string]int{}
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		for _, m := range annotationUse.FindAllStringSubmatch(line, -1) {
			counts[m[1]]++
		}
	}
	return counts
}

// generatedFor is the file the builder writes for a source below lib/: lib/screens/login.dart gives tests/generated/screens/login.probe.
func generatedFor(rel string) string {
	rel = strings.TrimSuffix(filepath.ToSlash(rel), ".dart")
	return generatedDir + "/" + rel + ".probe"
}

func (s *Server) listAnnotatedTests(id any, args map[string]string) *mcpResponse {
	dir, err := projectDir(args["project"])
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	missing, err := generatorMissing(dir)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	libRoot := filepath.Join(dir, "lib")
	var files []annotatedFile
	scanned := 0
	truncated := false
	walkErr := filepath.WalkDir(libRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == libRoot {
				return err
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || !strings.HasSuffix(p, ".dart") {
			return nil
		}
		if scanned >= maxAnnotatedFiles {
			truncated = true
			return fs.SkipAll
		}
		scanned++
		info, err := d.Info()
		if err != nil || info.Size() > maxAnnotatedFileBytes {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		counts := annotationCounts(string(data))
		if len(counts) == 0 {
			return nil
		}
		rel, _ := filepath.Rel(libRoot, p)
		gen := generatedFor(rel)
		state := "missing"
		if gi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(gen))); err == nil {
			state = "current"
			if info.ModTime().After(gi.ModTime()) {
				state = "stale"
			}
		}
		files = append(files, annotatedFile{Source: "lib/" + filepath.ToSlash(rel), Annotations: counts, Generated: gen, State: state})
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist) {
		return textResp(id, "Cannot read lib/: "+walkErr.Error(), walkErr)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Source < files[j].Source })
	total := len(files)
	if total > maxAnnotatedListed {
		files = files[:maxAnnotatedListed]
		truncated = true
	}
	if files == nil {
		files = []annotatedFile{}
	}
	if missing == nil {
		missing = []string{}
	}
	out := map[string]any{
		"project":         dir,
		"generator_ready": len(missing) == 0,
		"missing":         missing,
		"count":           total,
		"files":           files,
	}
	if truncated {
		out["truncated"] = true
	}
	body, err := json.Marshal(out)
	return textResp(id, string(body), err)
}

type generatedCheck struct {
	Path   string `json:"path"`
	Parses bool   `json:"parses"`
	Error  string `json:"error,omitempty"`
}

// checkGenerated parse-checks every .probe file below tests/generated with the strict parser.
func checkGenerated(dir string) (checks []generatedCheck, more bool) {
	root := filepath.Join(dir, filepath.FromSlash(generatedDir))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() || !strings.HasSuffix(p, ".probe") {
			return nil
		}
		if len(checks) >= maxGeneratedChecked {
			more = true
			return fs.SkipAll
		}
		rel, _ := filepath.Rel(dir, p)
		c := generatedCheck{Path: filepath.ToSlash(rel)}
		data, err := os.ReadFile(p)
		if err == nil {
			_, err = parser.ParseFile(string(data))
		}
		if err != nil {
			c.Error = err.Error()
		} else {
			c.Parses = true
		}
		checks = append(checks, c)
		return nil
	})
	return checks, more
}

func (s *Server) generateAnnotatedTests(id any, args map[string]string) *mcpResponse {
	dir, err := projectDir(args["project"])
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	missing, err := generatorMissing(dir)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	if len(missing) > 0 {
		msg := fmt.Sprintf("nothing was run: pubspec.yaml in %s does not list %s. Add flutter_probe_annotation as a dependency and flutter_probe_gen and build_runner as dev_dependencies (see list_annotated_tests, generator_ready).", dir, strings.Join(missing, ", "))
		return textResp(id, msg, errors.New(msg))
	}
	cmdArgs := []string{"run", "build_runner", "build"}
	switch args["delete_conflicting_outputs"] {
	case "", "false":
	case "true":
		cmdArgs = append(cmdArgs, "--delete-conflicting-outputs")
	default:
		return errResp(id, -32602, `delete_conflicting_outputs must be "true" or "false"`)
	}
	ctx, cancel := context.WithTimeout(s.context(), generateTimeout)
	defer cancel()
	raw, runErr := dartRunner(ctx, dir, cmdArgs...)
	output := string(bytes.ToValidUTF8(raw, []byte("?")))
	if runErr != nil {
		switch {
		case errors.Is(runErr, exec.ErrNotFound):
			runErr = errors.New("the dart tool was not found on PATH; install the Flutter or Dart SDK and put dart on PATH")
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			runErr = fmt.Errorf("the build did not finish within %s and was stopped", generateTimeout)
		default:
			runErr = fmt.Errorf("dart run build_runner build failed: %v", runErr)
		}
	}
	out := map[string]any{
		"project": dir,
		"command": "dart " + strings.Join(cmdArgs, " "),
		"output":  output,
	}
	ok := runErr == nil
	if runErr != nil {
		out["error"] = runErr.Error()
	}
	var checks []generatedCheck
	if runErr == nil {
		var more bool
		checks, more = checkGenerated(dir)
		for _, c := range checks {
			if !c.Parses {
				ok = false
			}
		}
		if more {
			out["generated_truncated"] = true
		}
	}
	if checks == nil {
		checks = []generatedCheck{}
	}
	out["generated"] = checks
	out["ok"] = ok
	body, err := json.Marshal(out)
	if err != nil {
		return textResp(id, "", err)
	}
	if !ok {
		return textResp(id, string(body), errors.New("generate_annotated_tests failed"))
	}
	return textResp(id, string(body), nil)
}
