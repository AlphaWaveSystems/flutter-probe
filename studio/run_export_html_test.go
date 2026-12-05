package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	htmlreport "github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-296: Export HTML and Export detailed HTML. The page is made by the renderer `probe test --format html|html-detailed` installs, through the engine's
// Reporter, so for the same results it is the same page; only the "Generated ..." line differs, because it holds the time.

var exportMeta = runner.RunMetadata{DeviceName: "Pixel Test", DeviceID: "emu-1", Platform: "android", AppID: "com.example.app", ProbeVersion: "9.9.9"}

// cliPage is the page the CLI writes for results: the same Reporter, with the renderer the CLI installs and the project name it uses.
func cliPage(t *testing.T, format runner.Format, results []runner.TestResult, project, outputDir string) []byte {
	t.Helper()
	var buf bytes.Buffer
	rep := runner.NewReporter(format, &buf, false)
	rep.SetMetadata(exportMeta)
	rep.SetHTMLRenderer(htmlreport.RenderRun(project))
	if outputDir != "" {
		rep.SetOutputDir(outputDir)
	}
	if err := rep.Report(results); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// sameButTheClock compares two pages after the "Generated ... Total duration" line, which holds the time, is made equal.
func sameButTheClock(a, b []byte) bool {
	norm := func(x []byte) string {
		return generatedLine.ReplaceAllString(string(x), "Generated NOW · Total duration")
	}
	return norm(a) == norm(b)
}

// stagedHTMLApp is an App with a real workspace on disk (the export reads files inside it), whose last run left results.
func stagedHTMLApp(t *testing.T, results []runner.TestResult, out string) (*App, string) {
	t.Helper()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "probe.yaml"), []byte("project:\n  name: Shop App\n  app: com.example.app\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: context.Background()}
	a.SetWorkspace(ws)
	a.export.keep(results, exportMeta, ws)
	a.savePathFn = func(string, string, string) (string, error) { return out, nil }
	return a, ws
}

func step(desc string, status runner.StepStatus, errText string) runner.StepRecord {
	return runner.StepRecord{Line: 2, Description: desc, Status: status, Duration: 40 * time.Millisecond, Error: errText}
}

func htmlSample() []runner.TestResult {
	return []runner.TestResult{
		{TestName: "login works", File: "tests/login.probe", Passed: true, Duration: 900 * time.Millisecond, Attempts: 1,
			Steps: []runner.StepRecord{step(`tap "Sign in"`, runner.StepPassed, "")}},
		{TestName: "checkout fails", File: "tests/checkout.probe", Passed: false, Error: errors.New(`Expected to see "Order placed"`), Duration: 2 * time.Second, Attempts: 1,
			Steps: []runner.StepRecord{step(`tap "Pay"`, runner.StepPassed, ""), step(`see "Order placed"`, runner.StepFailed, `Expected to see "Order placed"`)}},
	}
}

func TestExportHTMLIsThePageTheCLIWrites(t *testing.T) {
	for name, format := range map[string]runner.Format{"html": runner.FormatHTML, "html-detailed": runner.FormatHTMLDetailed} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "r.html")
			a, ws := stagedHTMLApp(t, htmlSample(), out)
			o, err := a.ExportRunResults(name)
			if err != nil || !o.Saved || o.Name != "r.html" || o.Tests != 2 {
				t.Fatalf("export = %+v, %v", o, err)
			}
			got, _ := os.ReadFile(out)
			real, _ := filepath.EvalSymlinks(ws)
			want := cliPage(t, format, htmlSample(), "Shop App", real)
			if !sameButTheClock(got, want) {
				t.Errorf("the page is not the CLI's page:\n%s\n---\n%s", got, want)
			}
			s := string(got)
			for _, must := range []string{"Shop App", "login works", "checkout fails", "Order placed", "Pixel Test"} {
				if !strings.Contains(s, must) {
					t.Errorf("the page lacks %q", must)
				}
			}
			if !strings.HasPrefix(strings.TrimSpace(s), "<!DOCTYPE html>") && !strings.HasPrefix(strings.TrimSpace(s), "<!doctype html>") {
				t.Errorf("not an HTML page: %.60q", s)
			}
		})
	}
}

// The detailed page lists the steps of every test and the plain page does not: that is the difference of the two formats, so the two files differ in it.
func TestExportDetailedHTMLHasTheStepsAndPlainHTMLDoesNot(t *testing.T) {
	dir := t.TempDir()
	plain, detailed := filepath.Join(dir, "p.html"), filepath.Join(dir, "d.html")
	a, _ := stagedHTMLApp(t, htmlSample(), plain)
	if _, err := a.ExportRunResults("html"); err != nil {
		t.Fatal(err)
	}
	a.savePathFn = func(string, string, string) (string, error) { return detailed, nil }
	if _, err := a.ExportRunResults("html-detailed"); err != nil {
		t.Fatal(err)
	}
	p, _ := os.ReadFile(plain)
	d, _ := os.ReadFile(detailed)
	if bytes.Equal(p, d) {
		t.Fatal("html and html-detailed wrote the same file")
	}
	if !strings.Contains(string(d), `tap &#34;Pay&#34;`) && !strings.Contains(string(d), `tap "Pay"`) && !strings.Contains(string(d), `tap "Pay"`) && !strings.Contains(string(d), `tap \"Pay\"`) {
		t.Errorf("the detailed page does not list the step tap \"Pay\"")
	}
	if strings.Contains(string(p), "Pay") && strings.Contains(string(p), "tap") && strings.Count(string(p), "Pay") >= strings.Count(string(d), "Pay") {
		t.Errorf("the plain page lists as many steps as the detailed one")
	}
}

func TestExportHTMLRefusesAWrongExtensionAndWritesNothing(t *testing.T) {
	for _, format := range []string{"html", "html-detailed"} {
		for _, name := range []string{"r.xml", "r.json", "r.htm", "r", "r.html.txt"} {
			out := filepath.Join(t.TempDir(), name)
			a, _ := stagedHTMLApp(t, htmlSample(), out)
			if _, err := a.ExportRunResults(format); err == nil || !strings.Contains(err.Error(), ".html") {
				t.Errorf("%s as %s: err = %v, want the extension refused", name, format, err)
			}
			if _, err := os.Stat(out); err == nil {
				t.Errorf("%s as %s: a file was written", name, format)
			}
		}
	}
	// An upper case extension is the same extension, as for the other formats.
	out := filepath.Join(t.TempDir(), "R.HTML")
	a, _ := stagedHTMLApp(t, htmlSample(), out)
	if o, err := a.ExportRunResults("html"); err != nil || !o.Saved {
		t.Errorf("R.HTML: %+v %v", o, err)
	}
}

// The file is replaced in one step and a failure leaves the old file as it was; no temporary file stays.
func TestExportHTMLReplacesAnExistingFileAndLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "r.html")
	if err := os.WriteFile(out, []byte("old report"), 0o640); err != nil {
		t.Fatal(err)
	}
	a, _ := stagedHTMLApp(t, htmlSample(), out)
	if _, err := a.ExportRunResults("html"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if bytes.Contains(got, []byte("old report")) || !bytes.Contains(got, []byte("login works")) {
		t.Errorf("the file was not replaced")
	}
	if fi, _ := os.Stat(out); fi.Mode().Perm() != 0o640 {
		t.Errorf("permissions = %v, an existing file keeps its own", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the folder holds %d entries after the export: a temporary file stayed", len(entries))
	}
}

func TestExportHTMLToAFolderThatCannotBeWrittenKeepsTheOldFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "r.html")
	if err := os.WriteFile(out, []byte("old report"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	a, _ := stagedHTMLApp(t, htmlSample(), out)
	if _, err := a.ExportRunResults("html"); err == nil {
		t.Fatal("exporting into a read-only folder did not fail")
	}
	if b, _ := os.ReadFile(out); string(b) != "old report" {
		t.Errorf("the old file changed: %q", b)
	}
	// A name that is a folder is refused too.
	sub := filepath.Join(t.TempDir(), "r.html")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	a2, _ := stagedHTMLApp(t, htmlSample(), sub)
	if _, err := a2.ExportRunResults("html"); err == nil {
		t.Error("exporting over a folder did not fail")
	}
}

// What the person has not got to export is told before a dialog is shown, whatever the format.
func TestExportHTMLWithNothingToExport(t *testing.T) {
	for _, format := range []string{"html", "html-detailed"} {
		a := &App{ctx: context.Background()}
		dialogs := 0
		a.savePathFn = func(string, string, string) (string, error) { dialogs++; return "", nil }
		if _, err := a.ExportRunResults(format); !errors.Is(err, errNothingToExport) {
			t.Errorf("%s with no run: err = %v", format, err)
		}
		a.export.keep([]runner.TestResult{}, exportMeta, "/w")
		if _, err := a.ExportRunResults(format); !errors.Is(err, errNothingToExport) {
			t.Errorf("%s with a run of zero tests: err = %v", format, err)
		}
		if dialogs != 0 {
			t.Errorf("%s: a dialog was shown with nothing to export", format)
		}
	}
	a := &App{ctx: context.Background()}
	if _, err := a.ExportRunResults("html5"); err == nil || !strings.Contains(err.Error(), "html-detailed") {
		t.Errorf("an unknown format must name the formats there are: %v", err)
	}
}

// A page is made for a run in which every test failed, and a test that timed out: the failure is in the page.
func TestExportHTMLOfAFailedRun(t *testing.T) {
	results := []runner.TestResult{
		{TestName: "boom", File: "tests/a.probe", Error: errors.New("element not found: #pay"), Duration: time.Second, Attempts: 2,
			AttemptLog: []runner.AttemptOutcome{{Error: errors.New("first try failed")}, {Error: errors.New("element not found: #pay")}}},
		{TestName: "slow", File: "tests/a.probe", TimedOut: true, TimeLimit: 90 * time.Second, Error: errors.New("test exceeded 90s")},
	}
	out := filepath.Join(t.TempDir(), "r.html")
	a, _ := stagedHTMLApp(t, results, out)
	if _, err := a.ExportRunResults("html-detailed"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	for _, must := range []string{"boom", "slow", "element not found: #pay", "test exceeded 90s"} {
		if !strings.Contains(string(got), must) {
			t.Errorf("the page of a failed run lacks %q", must)
		}
	}
}

// Masking is done by the engine where it makes the text (a typed value in an error goes through device.MaskTypedText), not by the reporters: the JSON, JUnit and
// HTML reporters write the text they are given. The export adds no masking and takes none away, so it carries what the engine masked and is the CLI's page for the same
// results. Both halves are pinned: a result the engine masked has no secret in the page, and a result that holds one unmasked has it in the export exactly when it has
// it in the CLI's page (the reporters do not clean it), so the export is never the place where a secret first appears or is first hidden.
func TestExportHTMLCarriesWhatTheEngineMaskedAndNothingElse(t *testing.T) {
	const secret = "hunter2-very-secret-value"
	masked := device.MaskTypedText(errors.New("typing failed: could not type "+secret+" into the field"), secret)
	if strings.Contains(masked.Error(), secret) {
		t.Fatalf("the engine's masker kept the secret: %v", masked)
	}
	results := []runner.TestResult{{
		TestName: "login", File: "tests/login.probe", Error: masked, Duration: time.Second, Attempts: 1,
		Steps: []runner.StepRecord{step(`type "***" into "password"`, runner.StepFailed, masked.Error())},
	}}
	out := filepath.Join(t.TempDir(), "r.html")
	a, ws := stagedHTMLApp(t, results, out)
	if _, err := a.ExportRunResults("html-detailed"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	real, _ := filepath.EvalSymlinks(ws)
	want := cliPage(t, runner.FormatHTMLDetailed, results, "Shop App", real)
	if !sameButTheClock(got, want) {
		t.Error("the page of a masked result is not the CLI's page")
	}
	if bytes.Contains(got, []byte(secret)) {
		t.Error("the secret is in the page although the engine masked it")
	}

	// A secret the engine did not mask: the CLI's page has it, and so does the export. That is the same page, not a second path for the secret.
	unmasked := []runner.TestResult{{TestName: "leaky", File: "tests/leaky.probe", Error: errors.New("Authorization: Bearer " + secret), Duration: time.Second, Attempts: 1}}
	out2 := filepath.Join(t.TempDir(), "r2.html")
	a2, ws2 := stagedHTMLApp(t, unmasked, out2)
	if _, err := a2.ExportRunResults("html"); err != nil {
		t.Fatal(err)
	}
	got2, _ := os.ReadFile(out2)
	real2, _ := filepath.EvalSymlinks(ws2)
	want2 := cliPage(t, runner.FormatHTML, unmasked, "Shop App", real2)
	if !sameButTheClock(got2, want2) || bytes.Contains(got2, []byte(secret)) != bytes.Contains(want2, []byte(secret)) {
		t.Error("the export and the CLI's page differ for a result the engine did not mask")
	}
}

// Test names and messages are text: a name that looks like markup is escaped, and the page keeps its shape.
func TestExportHTMLEscapesWhatATestNameSays(t *testing.T) {
	names := []string{`<script>alert(1)</script>`, `a & b < c > d "quoted" 'single'`, "emoji \U0001F600 and ünïcode and 日本語", "</script><img src=x onerror=alert(2)>", "line\nbreak", "a]]>b", "\u202eright-to-left"}
	var results []runner.TestResult
	for i, n := range names {
		results = append(results, runner.TestResult{TestName: n, File: "tests/odd.probe", Passed: i%2 == 0, Error: errors.New("<b>" + n + "</b>"), Duration: time.Millisecond, Attempts: 1,
			Steps: []runner.StepRecord{step("tap \""+n+"\"", runner.StepPassed, "")}})
	}
	out := filepath.Join(t.TempDir(), "r.html")
	a, _ := stagedHTMLApp(t, results, out)
	if _, err := a.ExportRunResults("html-detailed"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	s := string(got)
	for _, bad := range []string{"<script>alert(1)</script>", "<img src=x onerror=alert(2)>", "<b>"} {
		if strings.Contains(s, bad) {
			t.Errorf("the page holds the markup %q unescaped", bad)
		}
	}
	normal := cliPage(t, runner.FormatHTMLDetailed, htmlSample(), "Shop App", "")
	if strings.Count(s, "<script") != strings.Count(string(normal), "<script") {
		t.Errorf("a test name changed the number of script elements: %d, with plain names %d", strings.Count(s, "<script"), strings.Count(string(normal), "<script"))
	}
	if !strings.Contains(s, "ünïcode") && !strings.Contains(s, "\\u00fc") {
		t.Errorf("the non-ASCII name is not in the page")
	}
}

func TestExportHTMLOfAVeryLargeRun(t *testing.T) {
	var results []runner.TestResult
	for i := 0; i < 3000; i++ {
		r := runner.TestResult{TestName: fmt.Sprintf("test %04d", i), File: fmt.Sprintf("tests/f%02d.probe", i%40), Passed: i%7 != 0, Duration: time.Duration(i) * time.Millisecond, Attempts: 1}
		if !r.Passed {
			r.Error = fmt.Errorf("failure %d: %s", i, strings.Repeat("x", 300))
		}
		for s := 0; s < 10; s++ {
			r.Steps = append(r.Steps, step(fmt.Sprintf("tap \"button %d\"", s), runner.StepPassed, ""))
		}
		results = append(results, r)
	}
	out := filepath.Join(t.TempDir(), "big.html")
	a, _ := stagedHTMLApp(t, results, out)
	start := time.Now()
	o, err := a.ExportRunResults("html-detailed")
	if err != nil || !o.Saved || o.Tests != 3000 {
		t.Fatalf("export = %+v, %v", o, err)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("the export of 3000 tests took %v", d)
	}
	got, _ := os.ReadFile(out)
	if !strings.Contains(string(got), "test 0000") || !strings.Contains(string(got), "test 2999") {
		t.Error("the page lacks the first or the last test")
	}
}

func writePNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		img.Set(x, x, color.RGBA{255, 0, 0, 255})
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// The page embeds the image of a failed test only from a file inside the workspace or a simulator's data folder. A path the agent named that points anywhere else
// (a picture in the home folder, a relative path that climbs out, a link to such a file) is not read, and its name is not in the page.
func TestExportHTMLEmbedsOnlyImagesFromTheWorkspaceOrASimulator(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "probe.yaml"), []byte("project:\n  name: Shop App\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	devices := t.TempDir()
	prev := simulatorDevicesRoot
	simulatorDevicesRoot = func() (string, error) { return devices, nil }
	defer func() { simulatorDevicesRoot = prev }()

	inside := filepath.Join(ws, "reports", "screenshots", "inside.png")
	secretShot := filepath.Join(outside, "private-photo.png")
	simShot := filepath.Join(devices, "0123ABCD-0123-4123-8123-0123456789AB", "data", "Containers", "shot.png")
	otherSim := filepath.Join(devices, "not-a-udid", "data", "shot.png")
	notData := filepath.Join(devices, "0123ABCD-0123-4123-8123-0123456789AB", "elsewhere.png")
	notDataDeep := filepath.Join(devices, "0123ABCD-0123-4123-8123-0123456789AB", "other", "Containers", "shot.png") // a simulator folder that is not its data folder
	for _, p := range []string{inside, secretShot, simShot, otherSim, notData, notDataDeep} {
		writePNG(t, p)
	}
	// A file that is not an image is not embedded, so the page shows its path: the path must be the one relative to the workspace.
	note := filepath.Join(ws, "reports", "notes.txt")
	if err := os.WriteFile(note, []byte("plain text, not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ws, "reports", "screenshots", "link.png")
	if err := os.Symlink(secretShot, link); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	rel, _ := filepath.Rel(ws, secretShot)
	results := []runner.TestResult{{
		TestName: "shots", File: "tests/s.probe", Error: errors.New("failed"), Duration: time.Second, Attempts: 1,
		Artifacts: []string{inside, secretShot, simShot, otherSim, notData, notDataDeep, note, link, rel, "reports/screenshots/inside.png", "relative/shot.png", "/definitely/not/there.png", ""},
		Frames:    []runner.Frame{{Path: inside, Source: "device"}, {Path: secretShot, Source: "app", Note: "private-note"}},
		Steps:     []runner.StepRecord{{Description: `take screenshot "x"`, Status: runner.StepFailed, Artifacts: []string{secretShot, otherSim, inside}}},
	}}
	t.Chdir(ws) // so that a relative path such as reports/screenshots/inside.png would find a file if it were accepted
	out := filepath.Join(t.TempDir(), "r.html")
	a := &App{ctx: context.Background()}
	a.SetWorkspace(ws)
	a.export.keep(results, exportMeta, ws)
	a.savePathFn = func(string, string, string) (string, error) { return out, nil }
	if _, err := a.ExportRunResults("html-detailed"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	s := string(got)
	// Each allowed picture is in the page: the workspace image (as an artifact, in a frame and in a step), the simulator image. A picture that is not allowed is in it zero
	// times, wherever it was named (the step list included), so the count is the count of allowed uses and no more.
	embedded := strings.Count(s, "data:image/png;base64,")
	if embedded < 2 {
		t.Errorf("the workspace image and the simulator image must be embedded: %d images embedded", embedded)
	}
	if want := expectedEmbeds(t, results, ws, []string{inside, simShot, note}); embedded != want {
		t.Errorf("%d images embedded, want %d (the pictures the workspace and the simulator folder allow, each where it is named)", embedded, want)
	}
	if !strings.Contains(s, "reports/notes.txt") {
		t.Errorf("the path of a file that is not an image is not in the page as a path relative to the workspace")
	}
	for _, leak := range []string{"private-photo", "private-note", filepath.Base(outside), "not-a-udid", "elsewhere.png", "link.png", "relative/shot", "definitely"} {
		if strings.Contains(s, leak) {
			t.Errorf("the page names %q: a path outside the workspace and the simulator folders reached it", leak)
		}
	}
	// The paths of what stayed are relative to the workspace, never the full path of the person's folder.
	if strings.Contains(s, ws) || strings.Contains(s, filepath.Base(ws)+"/reports") {
		t.Errorf("the page holds the full path of the workspace")
	}
	// The results the export was given are not changed.
	if len(results[0].Artifacts) != 13 || results[0].Artifacts[1] != secretShot {
		t.Errorf("exporting changed the stored results: %v", results[0].Artifacts)
	}
}

func TestExportConfinedKeepsEverythingElseOfAResult(t *testing.T) {
	r := runner.TestResult{TestName: "t", Error: errors.New("e"), Duration: time.Second, Attempts: 3, Tags: []string{"smoke"}, SourceFile: "lib/a.dart", SourceLine: 12,
		Steps: []runner.StepRecord{step("x", runner.StepFailed, "boom")}, TimedOut: true, TimeLimit: time.Minute}
	out := exportConfined([]runner.TestResult{r}, t.TempDir())
	if len(out) != 1 || out[0].TestName != "t" || out[0].Attempts != 3 || out[0].SourceLine != 12 || len(out[0].Steps) != 1 || out[0].Steps[0].Error != "boom" || !out[0].TimedOut || out[0].Tags[0] != "smoke" {
		t.Errorf("a field was lost: %+v", out)
	}
	if exportConfined(nil, "") != nil && len(exportConfined(nil, "")) != 0 {
		t.Error("nil results must stay empty")
	}
}

// expectedEmbeds counts how many embedded images the CLI's own page holds for the results with every path but the ones the test allows removed, which is what the
// export must give: the same renderer on the same allowed paths. The allowed paths are listed by the test, so the count does not depend on the rule it checks.
func expectedEmbeds(t *testing.T, results []runner.TestResult, ws string, allowedPaths []string) int {
	t.Helper()
	real, _ := filepath.EvalSymlinks(ws)
	r := results[0]
	allowed := func(p string) bool { return slices.Contains(allowedPaths, p) } // named by hand in the test, not by the code under test
	var arts []string
	for _, p := range r.Artifacts {
		if allowed(p) {
			rel, err := filepath.Rel(real, p)
			if err == nil && !strings.HasPrefix(rel, "..") {
				p = rel
			}
			arts = append(arts, p)
		}
	}
	var frames []runner.Frame
	for _, f := range r.Frames {
		if allowed(f.Path) {
			rel, err := filepath.Rel(real, f.Path)
			if err == nil && !strings.HasPrefix(rel, "..") {
				f.Path = rel
			}
			frames = append(frames, f)
		}
	}
	steps := []runner.StepRecord{r.Steps[0]}
	steps[0].Artifacts = nil
	for _, p := range r.Steps[0].Artifacts {
		if allowed(p) {
			rel, err := filepath.Rel(real, p)
			if err == nil && !strings.HasPrefix(rel, "..") {
				p = rel
			}
			steps[0].Artifacts = append(steps[0].Artifacts, p)
		}
	}
	r.Artifacts, r.Frames, r.Steps = arts, frames, steps
	page := cliPage(t, runner.FormatHTMLDetailed, []runner.TestResult{r}, "Shop App", real)
	return strings.Count(string(page), "data:image/png;base64,")
}

// exportConfined is also checked on its own for what the HTML page does not draw (the image of an AI review), so the filter does not depend on how the page is made.
func TestExportConfinedFiltersEveryPathFieldOfAResult(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	in, out := filepath.Join(ws, "a.png"), filepath.Join(outside, "b.png")
	writePNG(t, in)
	writePNG(t, out)
	r := runner.TestResult{TestName: "t", Artifacts: []string{in, out}, Frames: []runner.Frame{{Path: in}, {Path: out}},
		Steps:    []runner.StepRecord{{Artifacts: []string{out, in}}},
		Analysis: []runner.ScreenAnalysis{{Image: out}, {Image: in}, {Label: "no image"}}}
	got := exportConfined([]runner.TestResult{r}, ws)[0]
	if len(got.Artifacts) != 1 || got.Artifacts[0] != "a.png" || len(got.Frames) != 1 || got.Frames[0].Path != "a.png" {
		t.Errorf("artifacts or frames: %v %v", got.Artifacts, got.Frames)
	}
	if len(got.Steps[0].Artifacts) != 1 || got.Steps[0].Artifacts[0] != "a.png" {
		t.Errorf("step artifacts: %v", got.Steps[0].Artifacts)
	}
	if got.Analysis[0].Image != "" || got.Analysis[1].Image != "a.png" || got.Analysis[2].Label != "no image" {
		t.Errorf("analysis: %+v", got.Analysis)
	}
	if r.Artifacts[1] != out || r.Analysis[0].Image != out || r.Steps[0].Artifacts[0] != out {
		t.Error("the stored result was changed")
	}
}
