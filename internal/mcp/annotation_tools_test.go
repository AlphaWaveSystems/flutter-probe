package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// annCall runs one tools/call through the server and returns the text of the answer and whether it is an error.
func annCall(t *testing.T, name string, args map[string]any) (string, bool) {
	t.Helper()
	resp := roundTrip(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	if e, ok := resp["error"]; ok {
		return toJSON(t, e), true
	}
	result, _ := resp["result"].(map[string]any)
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("%s: no content in %+v", name, resp)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	isErr, _ := result["isError"].(bool)
	return text, isErr
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const validProbe = "test \"login\"\n  tap \"Login\"\n  see \"Welcome\"\n"

// write_test refuses a path inside tests/generated, however the path is spelled, and writes nothing there; every other path still works.
func TestWriteTestRefusesTestsGenerated(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		refuse bool
	}{
		{"direct", "tests/generated/login.probe", true},
		{"nested", "tests/generated/screens/login.probe", true},
		{"dot segments", "./tests/./generated/../generated/login.probe", true},
		{"escaped and back", "tests/other/../generated/login.probe", true},
		{"upper case", "Tests/Generated/login.probe", true},
		{"inside a project folder", "app/tests/generated/login.probe", true},
		{"absolute", "ABS/tests/generated/login.probe", true},
		{"plain tests folder", "tests/login.probe", false},
		{"folder with a longer name", "tests/generated_by_hand/login.probe", false},
		{"generated outside tests", "lib/generated/login.probe", false},
		{"file named generated", "tests/generated.probe", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := isolate(t)
			path := strings.Replace(tc.path, "ABS", dir, 1)
			text, isErr := annCall(t, "write_test", map[string]any{"path": path, "content": validProbe})
			_, statErr := os.Stat(path)
			if tc.refuse {
				if !isErr || !strings.Contains(text, "refused") || !strings.Contains(text, "generate_annotated_tests") {
					t.Fatalf("want a refusal that names generate_annotated_tests, got error=%v %q", isErr, text)
				}
				if statErr == nil {
					t.Fatal("a refused write created the file")
				}
				return
			}
			if isErr || statErr != nil {
				t.Fatalf("want the write to succeed, got error=%v %q (stat %v)", isErr, text, statErr)
			}
		})
	}
}

// A symlink to tests/generated does not get around the refusal.
func TestWriteTestRefusesSymlinkIntoGenerated(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := isolate(t)
	if err := os.MkdirAll(filepath.Join(dir, "tests", "generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "tests", "generated"), filepath.Join(dir, "alias")); err != nil {
		t.Skip("cannot create a symlink: ", err)
	}
	text, isErr := annCall(t, "write_test", map[string]any{"path": "alias/login.probe", "content": validProbe})
	if !isErr || !strings.Contains(text, "refused") {
		t.Fatalf("want a refusal, got error=%v %q", isErr, text)
	}
	if _, err := os.Stat(filepath.Join(dir, "tests", "generated", "login.probe")); err == nil {
		t.Fatal("the symlinked write reached tests/generated")
	}
}

// read_test still reads a generated file: only writing is refused.
func TestReadTestReadsGenerated(t *testing.T) {
	dir := isolate(t)
	writeFile(t, filepath.Join(dir, "tests", "generated", "login.probe"), validProbe)
	text, isErr := annCall(t, "read_test", map[string]any{"path": "tests/generated/login.probe"})
	if isErr || text != validProbe {
		t.Fatalf("read_test = %v %q", isErr, text)
	}
}

const projectPubspec = `name: demo
dependencies:
  flutter_probe_annotation: ^0.9.0
dev_dependencies:
  build_runner: ^2.4.0
  flutter_probe_gen: ^0.9.0
`

func annotatedProject(t *testing.T) string {
	t.Helper()
	dir := isolate(t)
	writeFile(t, filepath.Join(dir, "pubspec.yaml"), projectPubspec)
	writeFile(t, filepath.Join(dir, "lib", "main.dart"), "void main() {}\n")
	writeFile(t, filepath.Join(dir, "lib", "screens", "login.dart"),
		"@ProbeSuite(name: 'login')\nclass LoginScreen {}\n\n@ProbeTest(name: 'bad pin')\nvoid badPin() {}\n// @ProbeTest(name: 'commented out')\n")
	writeFile(t, filepath.Join(dir, "lib", "screens", "home.dart"), "@ProbeRecipe(name: 'sign in')\nclass Home {}\n")
	writeFile(t, filepath.Join(dir, "lib", "flow", "checkout.dart"), "@ProbeCompositeTest(name: 'two devices')\nclass Checkout {}\n")
	writeFile(t, filepath.Join(dir, "lib", "screens", "notmine.dart"), "@ProbeTestHelper()\nclass X {}\n")
	return dir
}

type listAnswer struct {
	Project        string   `json:"project"`
	GeneratorReady bool     `json:"generator_ready"`
	Missing        []string `json:"missing"`
	Count          int      `json:"count"`
	Truncated      bool     `json:"truncated"`
	Files          []struct {
		Source      string         `json:"source"`
		Annotations map[string]int `json:"annotations"`
		Generated   string         `json:"generated"`
		State       string         `json:"state"`
	} `json:"files"`
}

func TestListAnnotatedTests(t *testing.T) {
	dir := annotatedProject(t)
	// home.dart has a generated file newer than the source (current); login.dart one older than the source (stale).
	writeFile(t, filepath.Join(dir, "tests", "generated", "screens", "home.probe"), validProbe)
	writeFile(t, filepath.Join(dir, "tests", "generated", "screens", "login.probe"), validProbe)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "tests", "generated", "screens", "login.probe"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "lib", "screens", "login.dart"), time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	old2 := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "lib", "screens", "home.dart"), old2, old2); err != nil {
		t.Fatal(err)
	}

	text, isErr := annCall(t, "list_annotated_tests", map[string]any{})
	if isErr {
		t.Fatalf("unexpected error: %s", text)
	}
	var got listAnswer
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	if !got.GeneratorReady || len(got.Missing) != 0 {
		t.Errorf("generator_ready = %v missing = %v, want ready", got.GeneratorReady, got.Missing)
	}
	if got.Count != 3 || len(got.Files) != 3 {
		t.Fatalf("count = %d files = %d, want 3 (main.dart has no annotation, notmine.dart only a longer name): %s", got.Count, len(got.Files), text)
	}
	want := []struct {
		source, generated, state string
		annotations              map[string]int
	}{
		{"lib/flow/checkout.dart", "tests/generated/flow/checkout.probe", "missing", map[string]int{"ProbeCompositeTest": 1}},
		{"lib/screens/home.dart", "tests/generated/screens/home.probe", "current", map[string]int{"ProbeRecipe": 1}},
		{"lib/screens/login.dart", "tests/generated/screens/login.probe", "stale", map[string]int{"ProbeSuite": 1, "ProbeTest": 1}},
	}
	for i, w := range want {
		f := got.Files[i]
		if f.Source != w.source || f.Generated != w.generated || f.State != w.state {
			t.Errorf("file %d = %s -> %s (%s), want %s -> %s (%s)", i, f.Source, f.Generated, f.State, w.source, w.generated, w.state)
		}
		if len(f.Annotations) != len(w.annotations) {
			t.Errorf("%s annotations = %v, want %v", w.source, f.Annotations, w.annotations)
		}
		for k, v := range w.annotations {
			if f.Annotations[k] != v {
				t.Errorf("%s annotations[%s] = %d, want %d", w.source, k, f.Annotations[k], v)
			}
		}
	}
}

func TestListAnnotatedTestsReportsAMissingGenerator(t *testing.T) {
	dir := isolate(t)
	writeFile(t, filepath.Join(dir, "pubspec.yaml"), "name: demo\ndependencies:\n  flutter_probe_annotation: ^0.9.0\n")
	writeFile(t, filepath.Join(dir, "lib", "a.dart"), "@ProbeTest(name: 'a')\nvoid a() {}\n")
	text, isErr := annCall(t, "list_annotated_tests", map[string]any{})
	if isErr {
		t.Fatalf("a project without the generator still lists: %s", text)
	}
	var got listAnswer
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	if got.GeneratorReady || strings.Join(got.Missing, ",") != "flutter_probe_gen,build_runner" || got.Count != 1 {
		t.Errorf("got ready=%v missing=%v count=%d", got.GeneratorReady, got.Missing, got.Count)
	}
}

func TestListAnnotatedTestsNeedsAProject(t *testing.T) {
	dir := isolate(t)
	for name, args := range map[string]map[string]any{
		"a missing folder":    {"project": "no-such-folder"},
		"a folder without it": {},
	} {
		text, isErr := annCall(t, "list_annotated_tests", args)
		if !isErr {
			t.Errorf("%s: want an error, got %q", name, text)
		}
	}
	// A project with a pubspec.yaml and no lib/ lists nothing and says so.
	writeFile(t, filepath.Join(dir, "pubspec.yaml"), projectPubspec)
	text, isErr := annCall(t, "list_annotated_tests", map[string]any{})
	if isErr || !strings.Contains(text, `"count":0`) || !strings.Contains(text, `"files":[]`) {
		t.Errorf("an empty project: error=%v %q", isErr, text)
	}
}

func TestAnnotationCounts(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want map[string]int
	}{
		{"none", "class A {}", map[string]int{}},
		{"comment line", "// @ProbeTest(name: 'x')\n/// @ProbeSuite()\n", map[string]int{}},
		{"two on one line", "@ProbeTest(name: 'a') @ProbeTest(name: 'b') void f() {}", map[string]int{"ProbeTest": 2}},
		{"all four", "@ProbeSuite()\n@ProbeTest()\n@ProbeRecipe()\n@ProbeCompositeTest()\n", map[string]int{"ProbeSuite": 1, "ProbeTest": 1, "ProbeRecipe": 1, "ProbeCompositeTest": 1}},
		{"longer name is not one", "@ProbeTestHelper() @ProbeSuiteX()", map[string]int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := annotationCounts(tc.src)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("%s = %d, want %d", k, got[k], v)
				}
			}
		})
	}
}

// fakeDart replaces the dart tool for one test and records how it was called.
type fakeDart struct {
	dir   string
	args  []string
	calls int
}

func stubDart(t *testing.T, run func(f *fakeDart, dir string) ([]byte, error)) *fakeDart {
	t.Helper()
	f := &fakeDart{}
	prev := dartRunner
	t.Cleanup(func() { dartRunner = prev })
	dartRunner = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		f.calls++
		f.dir = dir
		f.args = args
		return run(f, dir)
	}
	return f
}

type generateAnswer struct {
	OK        bool   `json:"ok"`
	Project   string `json:"project"`
	Command   string `json:"command"`
	Output    string `json:"output"`
	Error     string `json:"error"`
	Generated []struct {
		Path   string `json:"path"`
		Parses bool   `json:"parses"`
		Error  string `json:"error"`
	} `json:"generated"`
}

func decodeGenerate(t *testing.T, text string) generateAnswer {
	t.Helper()
	var got generateAnswer
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	return got
}

func TestGenerateAnnotatedTestsRunsTheBuildAndParseChecks(t *testing.T) {
	dir := annotatedProject(t)
	f := stubDart(t, func(f *fakeDart, dir string) ([]byte, error) {
		writeFile(t, filepath.Join(dir, "tests", "generated", "screens", "login.probe"), validProbe)
		writeFile(t, filepath.Join(dir, "tests", "generated", "flow", "checkout.probe"), validProbe)
		writeFile(t, filepath.Join(dir, "tests", "generated", "README.md"), "not a test")
		return []byte("Built with build_runner in 2s\n"), nil
	})
	text, isErr := annCall(t, "generate_annotated_tests", map[string]any{})
	if isErr {
		t.Fatalf("unexpected error: %s", text)
	}
	if f.calls != 1 || strings.Join(f.args, " ") != "run build_runner build" || f.dir != "." {
		t.Errorf("dart ran %d times with %q in %q, want one run of `run build_runner build` in .", f.calls, strings.Join(f.args, " "), f.dir)
	}
	got := decodeGenerate(t, text)
	if !got.OK || got.Command != "dart run build_runner build" || !strings.Contains(got.Output, "Built with build_runner") {
		t.Errorf("answer = %+v", got)
	}
	if len(got.Generated) != 2 {
		t.Fatalf("generated = %+v, want the two .probe files only", got.Generated)
	}
	for _, g := range got.Generated {
		if !g.Parses || g.Error != "" {
			t.Errorf("%s: parses=%v error=%q", g.Path, g.Parses, g.Error)
		}
	}
	_ = dir
}

func TestGenerateAnnotatedTestsPassesTheConflictFlagOnlyOnRequest(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  string
		fails bool
	}{
		{"", "run build_runner build", false},
		{"false", "run build_runner build", false},
		{"true", "run build_runner build --delete-conflicting-outputs", false},
		{"yes", "", true},
		{"--help", "", true},
	} {
		t.Run("value "+tc.value, func(t *testing.T) {
			annotatedProject(t)
			f := stubDart(t, func(*fakeDart, string) ([]byte, error) { return nil, nil })
			args := map[string]any{}
			if tc.value != "" {
				args["delete_conflicting_outputs"] = tc.value
			}
			text, isErr := annCall(t, "generate_annotated_tests", args)
			if tc.fails {
				if !isErr || f.calls != 0 {
					t.Fatalf("want a refusal before any run, got error=%v calls=%d %q", isErr, f.calls, text)
				}
				return
			}
			if isErr || strings.Join(f.args, " ") != tc.want {
				t.Fatalf("error=%v args=%q, want %q (%s)", isErr, strings.Join(f.args, " "), tc.want, text)
			}
		})
	}
}

func TestGenerateAnnotatedTestsReportsAGeneratedFileThatDoesNotParse(t *testing.T) {
	annotatedProject(t)
	stubDart(t, func(f *fakeDart, dir string) ([]byte, error) {
		writeFile(t, filepath.Join(dir, "tests", "generated", "ok.probe"), validProbe)
		writeFile(t, filepath.Join(dir, "tests", "generated", "bad.probe"), "this is not valid probescript @@@ !!!\n  unterminated \"string")
		return nil, nil
	})
	text, isErr := annCall(t, "generate_annotated_tests", map[string]any{})
	if !isErr {
		t.Fatalf("a generated file that does not parse must make the answer an error: %s", text)
	}
	got := decodeGenerate(t, text)
	if got.OK {
		t.Error("ok must be false")
	}
	bad, good := 0, 0
	for _, g := range got.Generated {
		if g.Parses {
			good++
		} else if strings.HasSuffix(g.Path, "bad.probe") && g.Error != "" {
			bad++
		}
	}
	if bad != 1 || good != 1 {
		t.Errorf("generated = %+v, want one parsing file and bad.probe with an error", got.Generated)
	}
}

func TestGenerateAnnotatedTestsFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		runErr  error
		wantErr string
	}{
		{"dart is not installed", &exec.Error{Name: "dart", Err: exec.ErrNotFound}, "dart tool was not found"},
		{"the build fails", errors.New("exit status 1"), "build_runner build failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			annotatedProject(t)
			stubDart(t, func(*fakeDart, string) ([]byte, error) {
				return []byte("[SEVERE] could not resolve @Tapp\n"), tc.runErr
			})
			text, isErr := annCall(t, "generate_annotated_tests", map[string]any{})
			if !isErr {
				t.Fatalf("want an error, got %s", text)
			}
			got := decodeGenerate(t, text)
			if got.OK || !strings.Contains(got.Error, tc.wantErr) || !strings.Contains(got.Output, "could not resolve") {
				t.Errorf("answer = %+v, want the error %q and the build output", got, tc.wantErr)
			}
			if strings.Contains(text, "probe-mcp could not find") || strings.Contains(strings.ToLower(text), "install probe") {
				t.Errorf("the hint about the probe CLI does not belong here: %s", text)
			}
			if len(got.Generated) != 0 {
				t.Errorf("a failed build must not report generated files: %+v", got.Generated)
			}
		})
	}
}

func TestGenerateAnnotatedTestsRefusesAProjectWithoutTheGenerator(t *testing.T) {
	for _, tc := range []struct {
		name, pubspec, want string
	}{
		{"no pubspec", "", "no pubspec.yaml"},
		{"only the annotation package", "name: demo\ndependencies:\n  flutter_probe_annotation: ^0.9.0\n", "flutter_probe_gen, build_runner"},
		{"a package named in a comment", "name: demo\n# flutter_probe_gen: ^1\n# build_runner: ^2\n# flutter_probe_annotation: ^1\n", "flutter_probe_annotation, flutter_probe_gen, build_runner"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := isolate(t)
			if tc.pubspec != "" {
				writeFile(t, filepath.Join(dir, "pubspec.yaml"), tc.pubspec)
			}
			f := stubDart(t, func(*fakeDart, string) ([]byte, error) { return nil, nil })
			text, isErr := annCall(t, "generate_annotated_tests", map[string]any{})
			if !isErr || f.calls != 0 || !strings.Contains(text, tc.want) {
				t.Fatalf("want a refusal naming %q with no run, got error=%v calls=%d %q", tc.want, isErr, f.calls, text)
			}
		})
	}
}

func TestGenerateAnnotatedTestsRunsInTheNamedProject(t *testing.T) {
	root := isolate(t)
	proj := filepath.Join(root, "apps", "demo")
	writeFile(t, filepath.Join(proj, "pubspec.yaml"), projectPubspec)
	f := stubDart(t, func(*fakeDart, string) ([]byte, error) { return nil, nil })
	text, isErr := annCall(t, "generate_annotated_tests", map[string]any{"project": proj})
	if isErr || f.dir != proj {
		t.Fatalf("error=%v dir=%q want %q: %s", isErr, f.dir, proj, text)
	}
}

// The new tools are on the normal free tool list, with the arguments the docs name.
func TestAnnotationToolsAreListed(t *testing.T) {
	seen := map[string]mcpTool{}
	for _, tl := range tools {
		seen[tl.Name] = tl
	}
	for _, name := range []string{"list_annotated_tests", "generate_annotated_tests"} {
		tl, ok := seen[name]
		if !ok {
			t.Fatalf("%s is not registered", name)
		}
		if _, ok := tl.InputSchema.Properties["project"]; !ok {
			t.Errorf("%s has no project argument", name)
		}
		if len(tl.InputSchema.Required) != 0 {
			t.Errorf("%s requires %v; the current directory is the default", name, tl.InputSchema.Required)
		}
	}
	if _, ok := seen["generate_annotated_tests"].InputSchema.Properties["delete_conflicting_outputs"]; !ok {
		t.Error("generate_annotated_tests has no delete_conflicting_outputs argument")
	}
	if d := seen["write_test"].Description; !strings.Contains(d, "tests/generated") || !strings.Contains(d, "generate_annotated_tests") {
		t.Error("the write_test description must say it refuses tests/generated and point to generate_annotated_tests")
	}
}

// The MCP guide documents both tools, shows a call of each and says write_test refuses tests/generated.
func TestMCPGuideDocumentsAnnotationTools(t *testing.T) {
	guide := readDoc(t, mcpGuidePath)
	i := strings.Index(guide, "\n## Annotation-driven tests")
	if i < 0 {
		t.Fatal("the annotation section is missing from mcp.md")
	}
	section := guide[i+1:]
	if j := strings.Index(section[3:], "\n## "); j >= 0 {
		section = section[:j+3]
	}
	for _, want := range []string{
		`"name": "list_annotated_tests"`, `"name": "generate_annotated_tests"`,
		"refuses", "tests/generated", "delete_conflicting_outputs",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the annotation section of mcp.md does not contain %q", want)
		}
	}
}
