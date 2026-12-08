package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	htmlreport "github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-296: Export HTML and Export detailed HTML. The page is made by the renderer `probe test --format html|html-detailed` installs, through the engine's
// Reporter, so for the same results it is the same page; only the "Generated ..." line differs, because it holds the time.

// generatedLine matches the one line of an HTML report that holds the time it was made.
var generatedLine = regexp.MustCompile(`Generated [^<]*? · Total duration`)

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

// The page embeds the image of a failed test only from a file inside the workspace or inside the folder the engine saved this process's screenshots to
// (`reports/screenshots` under the working folder, which is NOT the workspace here: Studio is started from wherever the person starts it). A path the agent named
// that points anywhere else (a picture in the home folder, a relative path, a link to such a file) is not read, and its name is not in the page.
func TestExportHTMLEmbedsOnlyImagesFromTheWorkspaceOrTheEnginesScreenshots(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "probe.yaml"), []byte("project:\n  name: Shop App\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	t.Chdir(t.TempDir()) // the working folder of the process: not the workspace

	inside := filepath.Join(ws, "reports", "screenshots", "inside.png")
	secretShot := filepath.Join(outside, "private-photo.png")
	writePNG(t, inside)
	writePNG(t, secretShot)
	engineShot := engineScreenshot(t, "engine-shot.png")
	// A file that is not an image is not embedded, so the page shows its name: the path relative to the workspace.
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
		Artifacts: []string{inside, engineShot, secretShot, note, link, rel, "reports/screenshots/inside.png", "relative/shot.png", "/definitely/not/there.png", ""},
		Frames:    []runner.Frame{{Path: inside, Source: "device"}, {Path: secretShot, Source: "app", Note: "private-note"}},
		Steps:     []runner.StepRecord{{Description: `take screenshot "x"`, Status: runner.StepFailed, Artifacts: []string{secretShot, inside}}},
	}}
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
	// Each allowed picture is in the page: the workspace image (as an artifact, in a frame and in a step) and the engine's screenshot. A picture that is not allowed is in
	// it zero times, wherever it was named (the step list included), so the count is the count of allowed uses and no more.
	embedded := strings.Count(s, "data:image/png;base64,")
	if want := expectedEmbeds(t, results, ws, []string{inside, engineShot, note}); embedded != want || embedded < 2 {
		t.Errorf("%d images embedded, want %d (the pictures the workspace and the engine's screenshots folder allow, each where it is named)", embedded, want)
	}
	if !strings.Contains(s, "reports/notes.txt") {
		t.Errorf("the path of a file that is not an image is not in the page as a path relative to the workspace")
	}
	for _, leak := range []string{"private-photo", "private-note", filepath.Base(outside), "link.png", "relative/shot", "definitely"} {
		if strings.Contains(s, leak) {
			t.Errorf("the page names %q: a path outside the workspace and the engine's screenshots folder reached it", leak)
		}
	}
	// The paths of what stayed are relative to the workspace or a bare file name, never the full path of the person's folder.
	if strings.Contains(s, ws) || strings.Contains(s, filepath.Base(ws)+"/reports") {
		t.Errorf("the page holds the full path of the workspace")
	}
	// The results the export was given are not changed.
	if len(results[0].Artifacts) != 10 || results[0].Artifacts[2] != secretShot {
		t.Errorf("exporting changed the stored results: %v", results[0].Artifacts)
	}
}

// engineScreenshot saves a picture the way the engine does for a run (probelink.SaveScreenshotBytes: `reports/screenshots` under the working folder) and returns
// its path. It is how a Studio run's screenshots come to exist, so a test that uses it pins the folder the export accepts to the folder the engine writes to.
func engineScreenshot(t *testing.T, name string) string {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{0, 0, 255, 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p, err := probelink.SaveScreenshotBytes(name, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The folder the export accepts for a run's screenshots is the one the engine writes them to.
func TestEngineScreenshotsDirIsWhereTheEngineSavesScreenshots(t *testing.T) {
	t.Chdir(t.TempDir())
	if engineScreenshotsDir() != "" {
		t.Fatalf("before any screenshot the folder does not exist, got %q", engineScreenshotsDir())
	}
	p := engineScreenshot(t, "a.png")
	dir := engineScreenshotsDir()
	real, _ := filepath.EvalSymlinks(p)
	if dir == "" || filepath.Dir(real) != dir {
		t.Errorf("the engine saved %q, the export accepts %q", real, dir)
	}
}

// Studio's working folder is not the workspace (a Studio started from Finder runs in "/"), and the engine's screenshots are saved under it. The images of the workspace
// are still read: the renderer is given the folder the export made for it, not the working folder. With the folder not given (the block in ExportRunResults that
// calls SetOutputDir) the page would hold no image: a relative path is read from the working folder.
func TestExportHTMLEmbedsAWorkspaceImageWhateverTheWorkingFolderIs(t *testing.T) {
	for _, format := range []string{"html", "html-detailed"} {
		t.Run(format, func(t *testing.T) {
			ws := t.TempDir()
			shot := filepath.Join(ws, "reports", "screenshots", "failed.png")
			writePNG(t, shot)
			t.Chdir(t.TempDir())
			results := []runner.TestResult{{TestName: "fails", File: "tests/f.probe", Error: errors.New("boom"), Duration: time.Second, Attempts: 1, Artifacts: []string{shot}}}
			out := filepath.Join(t.TempDir(), "r.html")
			a, _ := stagedHTMLApp(t, results, out)
			a.SetWorkspace(ws)
			a.export.keep(results, exportMeta, ws)
			if _, err := a.ExportRunResults(format); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(out)
			if n := strings.Count(string(got), "data:image/png;base64,"); n < 1 {
				t.Errorf("the workspace image of a failed test is not in the page (%d images)", n)
			}
		})
	}
}

// A path that is not embedded is shown as its file name, never as a path that climbs out of the workspace or starts at the root: a screenshot of the engine's folder
// that is not a picture, and a picture of a test that passed in the plain page (which draws no pictures of passing tests).
func TestExportHTMLShowsAFileOutsideTheWorkspaceByItsNameOnly(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	t.Chdir(home)
	engineShot := engineScreenshot(t, "passed-run.png")
	notAPicture := filepath.Join(home, "reports", "screenshots", "dump.txt")
	if err := os.WriteFile(notAPicture, []byte("not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	results := []runner.TestResult{
		{TestName: "ok", File: "tests/a.probe", Passed: true, Duration: time.Second, Attempts: 1, Artifacts: []string{engineShot}},
		{TestName: "bad", File: "tests/b.probe", Error: errors.New("boom"), Duration: time.Second, Attempts: 1, Artifacts: []string{notAPicture}},
	}
	out := filepath.Join(t.TempDir(), "r.html")
	a := &App{ctx: context.Background()}
	a.SetWorkspace(ws)
	a.export.keep(results, exportMeta, ws)
	a.savePathFn = func(string, string, string) (string, error) { return out, nil }
	if _, err := a.ExportRunResults("html"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	s := string(got)
	for _, name := range []string{"passed-run.png", "dump.txt"} {
		if !strings.Contains(s, name) {
			t.Errorf("the page does not show %q", name)
		}
	}
	realHome, _ := filepath.EvalSymlinks(home)
	for _, bad := range []string{"../", "..\\", home, realHome, filepath.Base(home) + "/reports", "CoreSimulator"} {
		if strings.Contains(s, bad) {
			t.Errorf("the page holds %q: a path that climbs out of the workspace or names this computer's folders", bad)
		}
	}
	if strings.Contains(s, "data:image/png;base64,") {
		t.Errorf("an image was embedded: the passing test's picture is not drawn in the plain page and the other file is not a picture")
	}
}

// Two different files that would be shown under one name (a file at the top of the workspace and a screenshot of the engine's folder with the same file name): the
// first stays, the second is taken out, so a name never stands for the wrong picture.
func TestExportConfinedKeepsOneFileForOneShownName(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	engineShot := engineScreenshot(t, "same.png")
	inWorkspace := filepath.Join(ws, "same.png")
	deeper := filepath.Join(ws, "a", "same.png")
	writePNG(t, inWorkspace)
	writePNG(t, deeper)
	r := runner.TestResult{TestName: "t", Error: errors.New("e"), Artifacts: []string{engineShot, deeper, inWorkspace}}
	stage, err := newExportStage(true)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.discardStage()
	got := exportConfined([]runner.TestResult{r}, ws, stage)[0].Artifacts
	if len(got) != 2 || got[0] != "same.png" || got[1] != filepath.Join("a", "same.png") {
		t.Errorf("artifacts = %v: the engine's same.png stays, the workspace's same.png (another file, the same name) is taken out, the deeper one has its own name", got)
	}
	data, err := os.ReadFile(filepath.Join(stage.dir, "same.png"))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(engineShot)
	if !bytes.Equal(data, want) {
		t.Error("the staged same.png is not the file that kept the name")
	}
}

func TestExportConfinedKeepsEverythingElseOfAResult(t *testing.T) {
	r := runner.TestResult{TestName: "t", Error: errors.New("e"), Duration: time.Second, Attempts: 3, Tags: []string{"smoke"}, SourceFile: "lib/a.dart", SourceLine: 12,
		Steps: []runner.StepRecord{step("x", runner.StepFailed, "boom")}, TimedOut: true, TimeLimit: time.Minute}
	out := exportConfined([]runner.TestResult{r}, t.TempDir(), nil)
	if len(out) != 1 || out[0].TestName != "t" || out[0].Attempts != 3 || out[0].SourceLine != 12 || len(out[0].Steps) != 1 || out[0].Steps[0].Error != "boom" || !out[0].TimedOut || out[0].Tags[0] != "smoke" {
		t.Errorf("a field was lost: %+v", out)
	}
	if exportConfined(nil, "", nil) != nil && len(exportConfined(nil, "", nil)) != 0 {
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
	got := exportConfined([]runner.TestResult{r}, ws, nil)[0]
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

// The page shows the project name of probe.yaml and what the device and the app report about themselves. None of it is markup (FP-296 review): the export, like
// `probe test --format html`, shows a name that holds a tag as text.
func TestExportHTMLEscapesTheProjectNameTheDeviceAndTheApp(t *testing.T) {
	const hostile = `</title><script>alert(1)</script><img src=x onerror=alert(2)>`
	ws := t.TempDir()
	yaml := "project:\n  name: " + fmt.Sprintf("%q", hostile) + "\n  app: com.example.app\n"
	if err := os.WriteFile(filepath.Join(ws, "probe.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := runner.RunMetadata{DeviceName: hostile, DeviceID: hostile, OSVersion: hostile, Platform: hostile, AppID: hostile, AppVersion: hostile, Locale: hostile, ProbeVersion: "9.9.9"}
	for _, format := range []string{"html", "html-detailed"} {
		out := filepath.Join(t.TempDir(), "r.html")
		a := &App{ctx: context.Background()}
		a.SetWorkspace(ws)
		a.export.keep(htmlSample(), meta, ws)
		a.savePathFn = func(string, string, string) (string, error) { return out, nil }
		if _, err := a.ExportRunResults(format); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(out)
		s := string(got)
		for _, bad := range []string{"<script>alert(1)", "<img src=x", "</title><"} {
			if strings.Contains(s, bad) {
				t.Errorf("%s: the page holds %q as markup", format, bad)
			}
		}
		normal := cliPage(t, runner.FormatHTML, htmlSample(), "Shop App", "")
		for _, tag := range []string{"<script", "</script>", "<title>", "</title>", "<img"} {
			if strings.Count(s, tag) != strings.Count(string(normal), tag) {
				t.Errorf("%s: the number of %q changed: %d, with plain names %d", format, tag, strings.Count(s, tag), strings.Count(string(normal), tag))
			}
		}
		if !strings.Contains(s, "&lt;script&gt;alert(1)&lt;/script&gt;") {
			t.Errorf("%s: the hostile name is not in the page as text", format)
		}
	}
}

// Only a regular file is an artifact: a folder and a link to a folder are not, even when their names say .png and they are inside the workspace.
func TestConfinedArtifactRefusesAFolderAndALinkToOne(t *testing.T) {
	ws := t.TempDir()
	real, _ := filepath.EvalSymlinks(ws)
	roots := []string{real}
	dir := filepath.Join(ws, "folder.png")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(ws, "ok.png")
	writePNG(t, file)
	if _, ok := confinedArtifact(file, roots); !ok {
		t.Fatal("a regular file of the workspace is refused")
	}
	if _, ok := confinedArtifact(dir, roots); ok {
		t.Error("a folder was accepted as an artifact")
	}
	link := filepath.Join(ws, "to-folder.png")
	if err := os.Symlink(dir, link); err == nil {
		if _, ok := confinedArtifact(link, roots); ok {
			t.Error("a link to a folder was accepted as an artifact")
		}
	}
}

// The private folder holds only what the page would embed: a file whose content is not a picture (whatever its name), and one over the renderer's limit for a single
// image, are not copied into it.
func TestExportStageCopiesOnlyPicturesWithinTheLimit(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	good := filepath.Join(ws, "good.png")
	writePNG(t, good)
	fake := filepath.Join(ws, "fake.png")
	if err := os.WriteFile(fake, []byte("this is text, not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(ws, "big.png")
	data := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, htmlreport.MaxEmbedImageBytes+1)...)
	if err := os.WriteFile(big, data, 0o600); err != nil {
		t.Fatal(err)
	}
	stage, err := newExportStage(true)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.discardStage()
	r := runner.TestResult{TestName: "t", Error: errors.New("e"), Artifacts: []string{good, fake, big}}
	got := exportConfined([]runner.TestResult{r}, ws, stage)[0].Artifacts
	if len(got) != 3 {
		t.Errorf("all three stay as names: %v", got)
	}
	for name, want := range map[string]bool{"good.png": true, "fake.png": false, "big.png": false} {
		_, err := os.Stat(filepath.Join(stage.dir, name))
		if (err == nil) != want {
			t.Errorf("%s copied into the private folder = %v, want %v", name, err == nil, want)
		}
	}
}

// Two paths of one result whose shown names differ only by case (a workspace file Shot.png and an engine screenshot shot.png): on a case-insensitive file system the
// private folder would hold one file for both, so the page would draw one picture under the other's name. The names are compared without regard to case: the first
// file keeps the name and the other is taken out, so each kept path stands for its own picture on any file system. The check is on the bytes of each kept path, so it
// holds on a case-sensitive file system too.
func TestExportConfinedNeverGivesTwoPathsTheSameFileWhateverTheCase(t *testing.T) {
	for _, engineFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("engine first=%v", engineFirst), func(t *testing.T) {
			ws := t.TempDir()
			t.Chdir(t.TempDir())
			engineShot := engineScreenshot(t, "shot.png") // blue
			wsShot := filepath.Join(ws, "Shot.png")
			writePNG(t, wsShot) // red
			arts := []string{wsShot, engineShot}
			if engineFirst {
				arts = []string{engineShot, wsShot}
			}
			stage, err := newExportStage(true)
			if err != nil {
				t.Fatal(err)
			}
			defer stage.discardStage()
			got := exportConfined([]runner.TestResult{{TestName: "t", Error: errors.New("e"), Artifacts: arts}}, ws, stage)[0].Artifacts
			if len(got) != 1 {
				t.Fatalf("artifacts = %v: two names that differ only by case must not both stay", got)
			}
			want, _ := os.ReadFile(arts[0])
			have, err := os.ReadFile(filepath.Join(stage.dir, got[0]))
			if err != nil || !bytes.Equal(have, want) {
				t.Errorf("the picture staged under %q is not the picture of %q (err %v)", got[0], arts[0], err)
			}
			if entries, _ := os.ReadDir(stage.dir); len(entries) != 1 {
				t.Errorf("the private folder holds %d entries, want 1", len(entries))
			}
		})
	}
}

// A successful export, and a failed one, leave no private folder behind.
func TestExportLeavesNoPrivateFolderBehind(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	left := func() []string {
		m, _ := filepath.Glob(filepath.Join(tmp, "probe-export-*"))
		return m
	}
	out := filepath.Join(t.TempDir(), "r.html")
	a, _ := stagedHTMLApp(t, htmlSample(), out)
	for _, format := range []string{"html", "html-detailed"} {
		if _, err := a.ExportRunResults(format); err != nil {
			t.Fatal(err)
		}
		if l := left(); len(l) != 0 {
			t.Errorf("%s: a successful export left %v", format, l)
		}
	}
	// a name that cannot be written: the export fails after the folder was made
	bad := filepath.Join(t.TempDir(), "sub")
	if err := os.Mkdir(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	a2, _ := stagedHTMLApp(t, htmlSample(), filepath.Join(bad, "r.html"))
	if err := os.Chmod(bad, 0o555); err == nil && os.Getuid() != 0 {
		defer os.Chmod(bad, 0o755)
		if _, err := a2.ExportRunResults("html"); err == nil {
			t.Fatal("exporting into a read-only folder did not fail")
		}
		if l := left(); len(l) != 0 {
			t.Errorf("a failed export left %v", l)
		}
	}
}

// What the private folder takes is what decodes as a png, a jpeg or a gif: a file that only starts with a signature, a webp (no decoder in the
// standard library) and a file that is not a picture are not copied, and a real jpeg and a real gif are.
// pngHeaderOnly is the first bytes of a real png (signature and header chunk) with no image data after them: DecodeConfig accepts it, Decode does not.
func pngHeaderOnly(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()[:8+25] // the signature and the IHDR chunk
}

// hugeGrayPNG is a valid png of 5000 by 5000 pixels (over maxStagedPixels) that is small as a file because it is all one grey.
func hugeGrayPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 5000, 5000))); err != nil {
		t.Fatal(err)
	}
	if b.Len() > htmlreport.MaxEmbedImageBytes {
		t.Fatalf("the test picture is %d bytes, over the one-image limit: the cap on pixels would not be what refuses it", b.Len())
	}
	return b.Bytes()
}

func TestExportStageTakesOnlyWhatDecodesAsAPicture(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	img := image.NewRGBA(image.Rect(0, 0, 3, 3))
	var jb, gb bytes.Buffer
	if err := jpeg.Encode(&jb, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gb, image.NewPaletted(image.Rect(0, 0, 3, 3), color.Palette{color.Black, color.White}), nil); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"real.jpg":        jb.Bytes(),
		"real.gif":        gb.Bytes(),
		"signature.png":   append([]byte("\x89PNG\r\n\x1a\n"), []byte("then only text, no header")...),
		"signature.jpg":   append([]byte("\xff\xd8\xff"), []byte("then only text")...),
		"signature.gif":   []byte("GIF89a and then text"),
		"header-only.png": pngHeaderOnly(t),
		"huge.png":        hugeGrayPNG(t),
		"x.webp":          append(append([]byte("RIFF\x10\x00\x00\x00WEBP"), "VP8 "...), make([]byte, 16)...),
	}
	var arts []string
	for name, data := range files {
		p := filepath.Join(ws, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		arts = append(arts, p)
	}
	stage, err := newExportStage(true)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.discardStage()
	exportConfined([]runner.TestResult{{TestName: "t", Error: errors.New("e"), Artifacts: arts}}, ws, stage)
	for name := range files {
		_, err := os.Stat(filepath.Join(stage.dir, name))
		want := name == "real.jpg" || name == "real.gif"
		if (err == nil) != want {
			t.Errorf("%s staged = %v, want %v", name, err == nil, want)
		}
	}
}

// Studio runs a file by its absolute path, so the results hold it, and the HTML page writes the file of every test. A page made for sharing must not carry the
// name of a person's home folder on every test line: the JUnit export hides it (Base: workspace), and so do the two HTML pages (FP-296 review). The path inside
// the workspace is relative to it, a file outside shows its name only, and what the page does with images is as before.
func TestExportHTMLShowsNoAbsolutePathOfATestFile(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	t.Chdir(t.TempDir())
	inside := filepath.Join(ws, "probe-tests", "checkout", "pay.probe")
	outside := filepath.Join(home, "secret-folder", "elsewhere.probe")
	shot := filepath.Join(ws, "reports", "screenshots", "failed.png")
	writePNG(t, shot)
	results := []runner.TestResult{
		{TestName: "pay", File: inside, Error: errors.New("boom"), Duration: time.Second, Attempts: 1, Artifacts: []string{shot}},
		{TestName: "elsewhere", File: outside, Passed: true, Duration: time.Second, Attempts: 1},
		{TestName: "already relative", File: "probe-tests/rel.probe", Passed: true, Duration: time.Second, Attempts: 1},
	}
	for _, format := range []string{"html", "html-detailed"} {
		t.Run(format, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "r.html")
			a := &App{ctx: context.Background()}
			a.SetWorkspace(ws)
			a.export.keep(results, exportMeta, ws)
			a.savePathFn = func(string, string, string) (string, error) { return out, nil }
			if _, err := a.ExportRunResults(format); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(out)
			s := string(got)
			realWS, _ := filepath.EvalSymlinks(ws)
			realHome, _ := filepath.EvalSymlinks(home)
			for _, leak := range []string{ws, realWS, home, realHome, "secret-folder"} {
				if strings.Contains(s, leak) {
					t.Errorf("the page holds %q: the absolute path of a test file reached it", leak)
				}
			}
			for _, want := range []string{"probe-tests/checkout/pay.probe", "elsewhere.probe", "probe-tests/rel.probe"} {
				if !strings.Contains(s, want) {
					t.Errorf("the page lacks the file %q", want)
				}
			}
			if !strings.Contains(s, "data:image/png;base64,") {
				t.Errorf("the failed test's picture is not in the page: the filter still has to work")
			}
		})
	}
	// the stored results are not changed
	if results[0].File != inside {
		t.Errorf("exporting changed the stored results: %q", results[0].File)
	}
}

func TestExportFileName(t *testing.T) {
	ws := t.TempDir()
	realWS, _ := filepath.EvalSymlinks(ws)
	outside := t.TempDir()
	link := filepath.Join(t.TempDir(), "ws-link")
	linked := os.Symlink(ws, link) == nil
	for _, c := range []struct {
		name, file, want string
	}{
		{"a file in the workspace", filepath.Join(ws, "tests", "a.probe"), filepath.Join("tests", "a.probe")},
		{"a file at the top of the workspace", filepath.Join(ws, "a.probe"), "a.probe"},
		{"the same file by its resolved path", filepath.Join(realWS, "tests", "a.probe"), filepath.Join("tests", "a.probe")},
		{"a file outside", filepath.Join(outside, "deep", "b.probe"), "b.probe"},
		{"a relative file inside", filepath.Join("tests", "c.probe"), filepath.Join("tests", "c.probe")},
		{"a relative file that climbs out", filepath.Join("..", "..", "etc", "d.probe"), "d.probe"},
		{"no file", "", ""},
		{"a path that only starts like the workspace", ws + "-other" + string(filepath.Separator) + "e.probe", "e.probe"},
	} {
		if got := exportFileName(c.file, ws, realWS); got != c.want {
			t.Errorf("%s: exportFileName(%q) = %q, want %q", c.name, c.file, got, c.want)
		}
	}
	if linked {
		// a path through a link to the workspace names a file inside it (the file has to be there for the link to be resolved)
		if err := os.MkdirAll(filepath.Join(ws, "tests"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, "tests", "f.probe"), []byte("test \"t\"\n  tap \"x\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := exportFileName(filepath.Join(link, "tests", "f.probe"), ws, realWS); got != filepath.Join("tests", "f.probe") {
			t.Errorf("through a link: %q", got)
		}
	}
}

// The detailed page embeds the screenshots of every test, passed or failed; the plain page only those of the failed ones. This pins the difference: the stage is
// made for the detailed page with every test's pictures, and a passed test's picture is in that page and not in the other.
func TestExportDetailedHTMLEmbedsThePicturesOfAPassedTestAndPlainHTMLDoesNot(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	shot := filepath.Join(ws, "reports", "screenshots", "passed.png")
	writePNG(t, shot)
	results := []runner.TestResult{{TestName: "passes", File: "tests/a.probe", Passed: true, Duration: time.Second, Attempts: 1, Artifacts: []string{shot}}}
	count := func(format string) int {
		out := filepath.Join(t.TempDir(), "r.html")
		a := &App{ctx: context.Background()}
		a.SetWorkspace(ws)
		a.export.keep(results, exportMeta, ws)
		a.savePathFn = func(string, string, string) (string, error) { return out, nil }
		if _, err := a.ExportRunResults(format); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(out)
		return strings.Count(string(got), "data:image/png;base64,")
	}
	if n := count("html-detailed"); n < 1 {
		t.Errorf("the detailed page has %d pictures of a passed test, want at least 1", n)
	}
	if n := count("html"); n != 0 {
		t.Errorf("the plain page has %d pictures of a passed test, want 0", n)
	}
}

// Which format each export asks the engine for, and that the two HTML pages are not the same page: the button for the plain page gets the plain reporter and the
// detailed one the detailed reporter.
func TestEachHTMLExportFormatMapsToItsOwnReporter(t *testing.T) {
	for name, want := range map[string]runner.Format{"html": runner.FormatHTML, "html-detailed": runner.FormatHTMLDetailed} {
		f, ok := exportFormats[name]
		if !ok || f.format != want || f.ext != ".html" {
			t.Errorf("%s: %+v (found %v), want format %v and .html", name, f, ok, want)
		}
	}
}

// A generated test points to its Dart source as SourceFile:SourceLine, and the page shows it. The line is written by the generator relative to the package, but a
// hand-edited `# Source:` comment can name an absolute path: the page shows it the way it shows the test's file, relative or by its name, never whole.
func TestExportHTMLShowsNoAbsolutePathOfASourceFile(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	t.Chdir(t.TempDir())
	results := []runner.TestResult{
		{TestName: "outside", File: "tests/g.probe", Error: errors.New("boom"), Duration: time.Second, Attempts: 1, SourceFile: filepath.Join(home, "private-package", "lib", "a_test.dart"), SourceLine: 12},
		{TestName: "inside", File: "tests/h.probe", Error: errors.New("boom"), Duration: time.Second, Attempts: 1, SourceFile: filepath.Join(ws, "lib", "b_test.dart"), SourceLine: 7},
		{TestName: "relative", File: "tests/i.probe", Error: errors.New("boom"), Duration: time.Second, Attempts: 1, SourceFile: "lib/c_test.dart", SourceLine: 3},
	}
	out := filepath.Join(t.TempDir(), "r.html")
	a := &App{ctx: context.Background()}
	a.SetWorkspace(ws)
	a.export.keep(results, exportMeta, ws)
	a.savePathFn = func(string, string, string) (string, error) { return out, nil }
	if _, err := a.ExportRunResults("html"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	s := string(got)
	realHome, _ := filepath.EvalSymlinks(home)
	realWS, _ := filepath.EvalSymlinks(ws)
	for _, leak := range []string{home, realHome, ws, realWS, "private-package"} {
		if strings.Contains(s, leak) {
			t.Errorf("the page holds %q: the absolute path of a source file reached it", leak)
		}
	}
	for _, want := range []string{"a_test.dart:12", "lib/b_test.dart:7", "lib/c_test.dart:3"} {
		if !strings.Contains(s, want) {
			t.Errorf("the page lacks the source %q", want)
		}
	}
	if results[0].SourceFile == "" || !filepath.IsAbs(results[0].SourceFile) {
		t.Errorf("exporting changed the stored results: %q", results[0].SourceFile)
	}
}
