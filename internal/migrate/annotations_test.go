package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-234: `probe migrate maestro --format annotations` (experimental) writes the migrated ProbeScript as annotated Dart.

const (
	richProbe     = "testdata/annotations/rich.probe"
	richDart      = "testdata/annotations/rich.dart"
	checkoutYAML  = "testdata/annotations/checkout.yaml"
	checkoutFixt  = "../../probe_gen/test/fixtures/maestro_checkout.dart"
	exclusionsRel = "../../probe_gen/test/grammar_exclusions.txt"
)

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The migration's own ProbeScript for every step form it writes, as Dart: compared with a golden (go test -run TestProbeToAnnotations_RichGolden -update).
func TestProbeToAnnotations_RichGolden(t *testing.T) {
	probe := mustRead(t, richProbe)
	if _, err := parser.ParseFile(probe); err != nil {
		t.Fatalf("the input must be ProbeScript the strict parser reads: %v", err)
	}
	out, err := ProbeToAnnotations(probe, "rich.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if *updateCorpus {
		if err := os.WriteFile(richDart, []byte(out.Dart), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := mustRead(t, richDart); out.Dart != want {
		t.Errorf("Dart differs from %s (run with -update if intended):\n--- got\n%s\n--- want\n%s", richDart, out.Dart, want)
	}
	// Every converter TODO and every step with no form is one TODO comment and one warning.
	comments := strings.Count(out.Dart, "// TODO(migrate):")
	if comments != len(out.Todos) {
		t.Errorf("%d TODO comments but %d TODO items", comments, len(out.Todos))
	}
	if len(out.Warnings) != 8 {
		t.Errorf("want one warning for each of the 8 steps with no form, got %d: %v", len(out.Warnings), out.Warnings)
	}
}

// A step with no annotation form is a clearly marked TODO comment that quotes the step (and the lines under it), plus a warning that names why.
func TestProbeToAnnotations_GapsBecomeTodos(t *testing.T) {
	tests := []struct {
		name    string
		step    string
		comment string // what the TODO comment must contain
		key     string // the grammar production in grammar_exclusions.txt the warning names ("" = the migrator has no mapping)
	}{
		{"tap at a point", "tap at 50%, 50%", "// TODO(migrate): tap at 50%, 50%", "point-step"},
		{"long press at a point", "long press at 10%, 20%", "// TODO(migrate): long press at 10%, 20%", "point-step"},
		{"point inside an element", "tap \"Map\" at 50%, 50%", "// TODO(migrate): tap \"Map\" at 50%, 50%", "element-point"},
		{"swipe distance", "swipe up over 30 percent", "// TODO(migrate): swipe up over 30 percent", "swipe-distance"},
		{"swipe start", "swipe right on \"Menu\" from 2 percent", "// TODO(migrate): swipe right on \"Menu\" from 2 percent", "swipe-start"},
		{"scroll until", "scroll down until \"End\" appears", "// TODO(migrate): scroll down until \"End\" appears", "scroll-step"},
		{"wait until idle", "wait until idle", "// TODO(migrate): wait until idle", "wait-idle-step"},
		{"wait matching", "wait until \"Total\" appears matching \"[0-9]+\"", "// TODO(migrate): wait until \"Total\" appears matching", "wait-until-step"},
		{"repeat while", "repeat while \"Load more\" appears\n    tap \"Load more\"", "//   tap \"Load more\"", "repeat-step"},
		{"if platform", "if platform is ios\n    tap \"Allow\"", "//   tap \"Allow\"", "if-step"},
		{"open the app for another id", "open the app \"com.other.app\"", "// TODO(migrate): open the app \"com.other.app\"", "open-app-step"},
		{"kill another app", "kill the app \"com.other.app\"", "// TODO(migrate): kill the app \"com.other.app\"", "kill-step"},
		{"open link in the app", "open link \"https://example.com\" in the app", "// TODO(migrate): open link", "open-link-step"},
		{"scoped screenshot", "compare screenshot \"cart\" of \"Cart\"", "// TODO(migrate): compare screenshot", "compare-screenshot-step"},
		{"screenshot against a baseline path", "compare screenshot \"cart\" against \"refs/cart.png\"", "// TODO(migrate): compare screenshot", "compare-screenshot-step"},
		{"screenshot within a percentage", "compare screenshot \"cart\" within 95 percent", "// TODO(migrate): compare screenshot", "compare-screenshot-step"},
		{"screenshot of a widget", "take screenshot \"cart\" of \"Cart\"", "// TODO(migrate): take screenshot", "screenshot-crop"},
		{"close keyboard", "close keyboard", "// TODO(migrate): close keyboard", ""},
	}
	exclusions := mustRead(t, exclusionsRel)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			probe := "test \"t\"\n  open the app\n  " + tt.step + "\n  tap \"After\"\n"
			if _, err := parser.ParseFile(probe); err != nil {
				t.Fatalf("test input is not ProbeScript: %v", err)
			}
			out, err := ProbeToAnnotations(probe, "t.yaml")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.Dart, tt.comment) {
				t.Errorf("want %q in\n%s", tt.comment, out.Dart)
			}
			if !strings.Contains(out.Dart, "Tap(text: 'After')") || !strings.Contains(out.Dart, "Open()") {
				t.Errorf("the steps around the gap must still be written:\n%s", out.Dart)
			}
			if len(out.Warnings) != 1 || len(out.Todos) != 1 {
				t.Fatalf("want one warning and one TODO, got %v / %v", out.Warnings, out.Todos)
			}
			if out.Todos[0].Category != CategoryAnnotationGap {
				t.Errorf("category = %q", out.Todos[0].Category)
			}
			w := out.Warnings[0]
			if tt.key == "" {
				if strings.Contains(w, "no annotation form") {
					t.Errorf("a step the migrator does not map must not claim there is no form: %s", w)
				}
				return
			}
			if !strings.Contains(w, "no annotation form yet ("+tt.key+":") {
				t.Errorf("warning must name %q: %s", tt.key, w)
			}
			if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(tt.key) + ` \|`).MatchString(exclusions) {
				t.Errorf("%q is not in grammar_exclusions.txt: the migrator names a production the DSL does not list as missing", tt.key)
			}
		})
	}
}

// Every production the migrator names in a warning is in grammar_exclusions.txt; once the DSL gains a form, the entry goes from there and
// from the migrator together.
func TestAnnotationGapKeysAreListedExclusions(t *testing.T) {
	src := mustRead(t, "annotations.go")
	exclusions := mustRead(t, exclusionsRel)
	keys := regexp.MustCompile(`gapForm\("([a-z-]+)"`).FindAllStringSubmatch(src, -1)
	if len(keys) == 0 {
		t.Fatal("no gapForm keys found")
	}
	for _, k := range keys {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(k[1]) + ` \|`).MatchString(exclusions) {
			t.Errorf("gapForm(%q) names a production that grammar_exclusions.txt does not list", k[1])
		}
	}
}

// A converter TODO keeps its place between the steps, and one inside a nested block stays in it.
func TestProbeToAnnotations_ConverterTodosStayInPlace(t *testing.T) {
	probe := "test \"t\"\n  open the app\n  # TODO: evalScript foo()\n  tap \"A\"\n  repeat 2 times\n    tap \"B\"\n    # TODO: inside\n    tap \"C\"\n  # TODO: last\n"
	out, err := ProbeToAnnotations(probe, "t.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Open(),", "// TODO(migrate): evalScript foo()", "Tap(text: 'A'),", "Tap(text: 'B'),", "// TODO(migrate): inside", "Tap(text: 'C'),", "// TODO(migrate): last"}
	pos := 0
	for _, w := range want {
		i := strings.Index(out.Dart[pos:], w)
		if i < 0 {
			t.Fatalf("want %q after position %d in:\n%s", w, pos, out.Dart)
		}
		pos += i + len(w)
	}
	if len(out.Todos) != 3 || out.Todos[0].Category != "evalscript" {
		t.Errorf("todos = %+v", out.Todos)
	}
}

func TestDartString(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", `'plain'`},
		{"it's", `'it\'s'`},
		{`say "hi"`, `'say "hi"'`},
		{"cost $5 and ${NAME}", `'cost \$5 and \${NAME}'`},
		{`back\slash`, `'back\\slash'`},
		{"line\nbreak\ttab", `'line\nbreak\ttab'`},
		{"bell\x07", `'bell\x07'`},
		{"café — ünï", "'café — ünï'"},
	}
	for _, tt := range tests {
		if got := dartString(tt.in); got != tt.want {
			t.Errorf("dartString(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

func TestDartNames(t *testing.T) {
	tests := []struct{ base, file, class string }{
		{"login.yaml", "login.dart", "LoginFlow"},
		{"checkout-flow.yml", "checkout_flow.dart", "CheckoutFlow"},
		{"Sign In (v2).yaml", "sign_in_v2.dart", "SignInV2Flow"},
		{"2fa.yaml", "flow_2fa.dart", "Flow2faFlow"},
		{"---.yaml", "flow.dart", "Flow"},
		{"ünï.yaml", "n.dart", "NFlow"},
		{"dir/nested_flow.yaml", "nested_flow.dart", "NestedFlow"},
	}
	for _, tt := range tests {
		if got := DartFileName(tt.base); got != tt.file {
			t.Errorf("DartFileName(%q) = %q, want %q", tt.base, got, tt.file)
		}
		if got := DartClassName(tt.base); got != tt.class {
			t.Errorf("DartClassName(%q) = %q, want %q", tt.base, got, tt.class)
		}
	}
}

func TestValidFormat(t *testing.T) {
	for f, want := range map[string]bool{"": true, "probe": true, "annotations": true, "dart": false, "Annotations": false} {
		if got := ValidFormat(f); got != want {
			t.Errorf("ValidFormat(%q) = %v, want %v", f, got, want)
		}
	}
}

// The Dart of a real migration is what the probe_gen builder test compiles and turns into a .probe golden: the fixture there is this output.
func TestMigrateFormat_FixtureMatchesProbeGenFixture(t *testing.T) {
	rep := MigrateFormat([]YAMLFile{{Path: checkoutYAML, RelDir: "."}}, "", config.Default(), true, FormatAnnotations)
	fr := rep.Files[0]
	if fr.Verdict != VerdictWithTODOs || fr.TODOs != 3 {
		t.Fatalf("verdict = %s with %d TODOs, want converted_with_todos with 3 (%v %v)", fr.Verdict, fr.TODOs, fr.Errors, fr.Warnings)
	}
	if got, want := fr.Dart, mustRead(t, checkoutFixt); got != want {
		t.Errorf("the output differs from probe_gen/test/fixtures/maestro_checkout.dart; copy it there and regenerate the golden with the builder:\n%s", got)
	}
	if rep.Categories[CategoryAnnotationGap] != 3 || rep.Format != FormatAnnotations {
		t.Errorf("report = %+v", rep)
	}
	if !strings.Contains(rep.Summary(), "Format: annotations (experimental)") {
		t.Errorf("the summary must say the format is experimental:\n%s", rep.Summary())
	}
}

// Files are written as .dart (never .probe), the source layout is mirrored, a helper flow becomes a recipe the caller `use`s, and the lint of the
// ProbeScript behind them still resolves that `use`.
func TestMigrateFormat_WritesDartFiles(t *testing.T) {
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "lib")
	if err := os.MkdirAll(filepath.Join(src, "helpers"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) {
		if err := os.WriteFile(filepath.Join(src, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("helpers/log-in.yaml", "- tapOn: \"Login\"\n")
	write("main-flow.yaml", "- launchApp\n- runFlow: helpers/log-in.yaml\n- assertVisible: \"Home\"\n")
	files, err := DiscoverYAMLFiles([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	rep := MigrateFormat(files, out, config.Default(), false, FormatAnnotations)
	if rep.Failed != 0 || rep.Converted != 2 {
		t.Fatalf("report = %+v", rep)
	}
	helper := mustRead(t, filepath.Join(out, "helpers", "log_in.dart"))
	main := mustRead(t, filepath.Join(out, "main_flow.dart"))
	if !strings.Contains(helper, "recipes: [") || !strings.Contains(helper, "class LogInFlow {}") || !strings.Contains(helper, "Tap(text: 'Login')") {
		t.Errorf("the helper must be a recipe:\n%s", helper)
	}
	if !strings.Contains(main, "'helpers/log-in.probe'") || !strings.Contains(main, "RecipeStep(") || !strings.Contains(main, "class MainFlow {}") {
		t.Errorf("the caller must use the recipe:\n%s", main)
	}
	var probes []string
	_ = filepath.WalkDir(out, func(p string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() && filepath.Ext(p) != ".dart" {
			probes = append(probes, p)
		}
		return nil
	})
	if len(probes) != 0 {
		t.Errorf("annotations output must write no other file than .dart, got %v", probes)
	}
}

// Dart names differ from YAML names: two flows that map to one file name must not overwrite each other. A dry run writes nothing.
func TestMigrateFormat_NameCollisionAndDryRun(t *testing.T) {
	src, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	for _, n := range []string{"a-b.yaml", "a_b.yaml"} {
		if err := os.WriteFile(filepath.Join(src, n), []byte("- launchApp\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := DiscoverYAMLFiles([]string{src})
	dry := MigrateFormat(files, out, config.Default(), true, FormatAnnotations)
	if _, err := os.Stat(out); err == nil {
		t.Error("a dry run must not create the output directory")
	}
	if len(dry.Files) != 2 || dry.Files[0].Output == dry.Files[1].Output {
		t.Fatalf("two flows, two output files: %+v", dry.Files)
	}
	if dry.Files[0].Dart == "" || dry.Files[0].Probe == "" {
		t.Error("a dry run returns the Dart and the ProbeScript it came from")
	}
	MigrateFormat(files, out, config.Default(), false, FormatAnnotations)
	entries, _ := os.ReadDir(out)
	if len(entries) != 2 {
		t.Errorf("want 2 files, got %d", len(entries))
	}
}

// The default format is unchanged: .probe files, no Dart.
func TestMigrateFormat_ProbeIsTheDefault(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.yaml"), []byte("- launchApp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _ := DiscoverYAMLFiles([]string{src})
	for _, format := range []string{"", FormatProbe} {
		rep := MigrateFormat(files, out, config.Default(), true, format)
		if rep.Format != "" || rep.Files[0].Dart != "" || !strings.HasSuffix(rep.Files[0].Output, "a.probe") {
			t.Errorf("format %q: report = %+v", format, rep)
		}
	}
}

// The generated Dart is analyzed as far as it can be offline: a package with the annotation package as a path dependency, dart pub get --offline
// and dart analyze over the rich golden, the fixture and the Dart of every corpus flow. It is skipped when dart or its package cache is missing.
func TestAnnotationsDartAnalyzes(t *testing.T) {
	dart, err := exec.LookPath("dart")
	if err != nil {
		t.Skip("dart is not installed")
	}
	annotation, err := filepath.Abs("../../probe_annotation")
	if err != nil {
		t.Fatal(err)
	}
	pkg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pkg, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	pubspec := "name: analyze_probe_annotations\nenvironment:\n  sdk: \">=3.3.0 <4.0.0\"\ndependencies:\n  flutter_probe_annotation:\n    path: " + annotation + "\n"
	if err := os.WriteFile(filepath.Join(pkg, "pubspec.yaml"), []byte(pubspec), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command(dart, args...)
		cmd.Dir = pkg
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("pub", "get", "--offline"); err != nil {
		t.Skipf("dart pub get --offline failed (no package cache?): %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(pkg, "lib", "rich.dart"), []byte(mustRead(t, richDart)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "lib", "maestro_checkout.dart"), []byte(mustRead(t, checkoutFixt)), 0o644); err != nil {
		t.Fatal(err)
	}
	flows, _ := filepath.Glob("testdata/corpus/*.probe")
	for _, f := range flows {
		probe := mustRead(t, f)
		if strings.TrimSpace(probe) == "" {
			continue
		}
		res, err := ProbeToAnnotations(probe, filepath.Base(f))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		name := DartFileName("corpus_" + strings.TrimSuffix(filepath.Base(f), ".probe"))
		if err := os.WriteFile(filepath.Join(pkg, "lib", name), []byte(res.Dart), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := run("analyze", "--fatal-infos", "--fatal-warnings", "lib"); err != nil {
		t.Errorf("dart analyze failed: %v\n%s", err, out)
	}
}

// Every corpus flow's ProbeScript becomes Dart without error, and the steps the migration cannot write are all counted.
func TestProbeToAnnotations_CorpusConverts(t *testing.T) {
	flows, _ := filepath.Glob("testdata/corpus/*.probe")
	if len(flows) < 30 {
		t.Fatalf("corpus: want at least 30 flows, got %d", len(flows))
	}
	for _, f := range flows {
		probe := mustRead(t, f)
		if strings.TrimSpace(probe) == "" {
			continue
		}
		res, err := ProbeToAnnotations(probe, filepath.Base(f))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if got := strings.Count(res.Dart, "// TODO(migrate):"); got != len(res.Todos) {
			t.Errorf("%s: %d TODO comments, %d TODO items", f, got, len(res.Todos))
		}
		if !strings.Contains(res.Dart, "@ProbeSuite(") || !strings.Contains(res.Dart, "class ") {
			t.Errorf("%s: not an annotated class:\n%s", f, res.Dart)
		}
	}
}
