package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-296 follow-up: the name of a picture in the private folder of an export. Two files are the same file when the file system says so (os.SameFile), never because
// their names look alike, and a name that differs only by case or by Unicode normalisation is one file on one volume and two on another. The private folder is made
// on the volume of the temporary folder (APFS and NTFS ignore case, APFS ignores normalisation), the files of a run may be on any other volume, so the copies must
// never depend on how a name is folded.

// namePairs are two names a file system may or may not take for one. Each pair is two different files here: one in the workspace, one in the engine's screenshots
// folder, so they exist side by side on any volume.
var namePairs = []struct{ label, inWorkspace, inScreenshots string }{
	{"the same name", "same.png", "same.png"},
	{"names that differ by case", "Shot.png", "shot.png"},
	{"a letter and the same letter with its accent as one character or two", "café.png", "café.png"},
	{"a capital I with a dot and a plain i", "İ.png", "i.png"},
}

// stagedFiles are the files of the private folder, relative to it.
func stagedFiles(t *testing.T, stage *exportStage) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(stage.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(stage.dir, p)
			files = append(files, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// bluePNG writes a picture that is not the one writePNG writes, at path (any folder it needs is made), and returns its bytes.
func bluePNG(t *testing.T, path string) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{0, 0, 255, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// twoFiles makes the two files of a pair: a red picture in the workspace and a blue one in the engine's screenshots folder (the working folder of the process is
// changed for the test). It returns their paths and their bytes.
func twoFiles(t *testing.T, ws, inWorkspace, inScreenshots string) (paths [2]string, data [2][]byte) {
	t.Helper()
	t.Chdir(t.TempDir())
	paths[0] = filepath.Join(ws, inWorkspace)
	writePNG(t, paths[0])
	data[0], _ = os.ReadFile(paths[0])
	shots := filepath.Join("reports", "screenshots")
	if err := os.MkdirAll(shots, 0o755); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(filepath.Join(shots, inScreenshots))
	if err != nil {
		t.Fatal(err)
	}
	paths[1] = abs
	data[1] = bluePNG(t, abs)
	if bytes.Equal(data[0], data[1]) {
		t.Fatal("the two pictures of the test are the same")
	}
	return paths, data
}

// Two different files whose names a file system may fold into one stay two files in the private folder: both are kept, each copy is its own file with its own
// bytes, and no two copies have names that any file system could take for one. Without it the second copy overwrote the first on a volume that ignores case or
// normalisation (the page drew one picture under both names, the first was lost), and a name that only lower-cased alike (the capital I with a dot and a plain i,
// two files on APFS) was taken for one name and one of the two pictures left out without a word.
func TestExportStageNamesNeverMeetWhateverTheFileSystemFolds(t *testing.T) {
	for _, pair := range namePairs {
		for _, screenshotsFirst := range []bool{false, true} {
			label := pair.label + ", workspace file first"
			order := []int{0, 1}
			if screenshotsFirst {
				label, order = pair.label+", screenshot first", []int{1, 0}
			}
			t.Run(label, func(t *testing.T) {
				ws := t.TempDir()
				paths, data := twoFiles(t, ws, pair.inWorkspace, pair.inScreenshots)
				arts := []string{paths[order[0]], paths[order[1]]}
				stage, err := newExportStage(true)
				if err != nil {
					t.Fatal(err)
				}
				defer stage.discardStage()
				got := exportConfined([]runner.TestResult{{TestName: "t", Error: errors.New("e"), Artifacts: arts}}, ws, stage)[0].Artifacts
				if len(got) != 2 {
					t.Fatalf("artifacts = %v: two different files stay two, whatever their names", got)
				}
				if foldedName(got[0]) == foldedName(got[1]) {
					t.Errorf("the copies are named %q and %q: a file system that folds names takes them for one", got[0], got[1])
				}
				for i, name := range got {
					have, err := os.ReadFile(filepath.Join(stage.dir, name))
					if err != nil || !bytes.Equal(have, data[order[i]]) {
						t.Errorf("the copy named %q is not the picture of %q (err %v)", name, arts[i], err)
					}
				}
				if files := stagedFiles(t, stage); len(files) != 2 {
					t.Errorf("the private folder holds %v, want two copies", files)
				}
			})
		}
	}
}

// The page of an export shows both pictures of such a pair: each picture is in it once, as its own bytes. On a volume that ignores case or normalisation (the one the
// private folder is on, for most people) the page used to show the second picture twice or leave one out.
func TestExportHTMLDrawsBothPicturesOfTwoFilesWhoseNamesFoldTogether(t *testing.T) {
	for _, pair := range namePairs {
		t.Run(pair.label, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "r.html")
			a := &App{ctx: context.Background()}
			ws := t.TempDir()
			a.SetWorkspace(ws)
			paths, data := twoFiles(t, ws, pair.inWorkspace, pair.inScreenshots)
			a.export.keep([]runner.TestResult{{TestName: "t", File: "t.probe", Error: errors.New("failed"), Attempts: 1, Artifacts: []string{paths[0], paths[1]}}}, exportMeta, ws)
			a.savePathFn = func(string, string, string) (string, error) { return out, nil }
			if _, err := a.ExportRunResults("html"); err != nil {
				t.Fatal(err)
			}
			page, _ := os.ReadFile(out)
			for i, d := range data {
				uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(d)
				if n := strings.Count(string(page), uri); n != 1 {
					t.Errorf("picture %d (%s) is in the page %d times, want once", i, filepath.Base(paths[i]), n)
				}
			}
		})
	}
}

// Two different files that would be shown by one name both stay: the name is what the page shows when it does not draw the file, and a picture it draws has the name of
// its own copy. Before, the second of two files with one name was taken out of the results without a word.
func TestExportConfinedKeepsTwoFilesOfOneShownName(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	engineShot := engineScreenshot(t, "same.png")
	inWorkspace := filepath.Join(ws, "same.png")
	deeper := filepath.Join(ws, "a", "same.png")
	writePNG(t, inWorkspace)
	writePNG(t, deeper)
	r := runner.TestResult{TestName: "t", Error: errors.New("e"), Artifacts: []string{engineShot, deeper, inWorkspace}}

	names := exportConfined([]runner.TestResult{r}, ws, nil)[0].Artifacts
	if len(names) != 3 || names[0] != "same.png" || names[1] != filepath.Join("a", "same.png") || names[2] != "same.png" {
		t.Errorf("artifacts = %v: the three files stay, each shown by its name (the engine's and the workspace's top-level file by the same one)", names)
	}

	stage, err := newExportStage(true)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.discardStage()
	got := exportConfined([]runner.TestResult{r}, ws, stage)[0].Artifacts
	if len(got) != 3 {
		t.Fatalf("artifacts = %v, want the three files", got)
	}
	seen := map[string]bool{}
	for i, name := range got {
		if seen[name] {
			t.Errorf("artifacts = %v: %q names two copies", got, name)
		}
		seen[name] = true
		have, err := os.ReadFile(filepath.Join(stage.dir, name))
		want, _ := os.ReadFile(r.Artifacts[i])
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("the copy named %q is not the file %q (err %v)", name, r.Artifacts[i], err)
		}
		if filepath.Base(name) != "same.png" {
			t.Errorf("%q does not end in the name the page shows", name)
		}
	}
}

// The same file named again (twice in the artifacts, in a step, through a link) is one file: it is copied once, every use gets the one copy, and its share of the
// page's picture budget is taken once.
func TestTheSameFileListedAgainIsCopiedOnce(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	shot := filepath.Join(ws, "shot.png")
	writePNG(t, shot)
	link := filepath.Join(ws, "link.png")
	if err := os.Symlink(shot, link); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	stage, err := newExportStage(true)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.discardStage()
	before := stage.left
	r := runner.TestResult{TestName: "t", Error: errors.New("e"), Artifacts: []string{shot, shot, link},
		Steps: []runner.StepRecord{{Description: "take screenshot", Status: runner.StepFailed, Artifacts: []string{shot}}}}
	out := exportConfined([]runner.TestResult{r}, ws, stage)[0]
	uses := append(append([]string{}, out.Artifacts...), out.Steps[0].Artifacts...)
	if len(uses) != 4 {
		t.Fatalf("names = %v, want the four uses to stay", uses)
	}
	for _, name := range uses {
		if name != uses[0] {
			t.Errorf("names = %v: one file has one copy and one name", uses)
			break
		}
	}
	if files := stagedFiles(t, stage); len(files) != 1 {
		t.Errorf("the private folder holds %v, want one copy", files)
	}
	if used, size := before-stage.left, int64(len(mustRead(t, shot))); used != size {
		t.Errorf("%d bytes of the page's budget taken, want %d (the one copy)", used, size)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Two names of one file are one file, by what the file system says (os.SameFile) and not by their spelling: a hard link, and the spellings the volume treats as one
// (case, Unicode normalisation) where it does. A pair a volume cannot make or does not fold is skipped, with the reason.
func TestTwoNamesOfOneFileAreOneFile(t *testing.T) {
	ways := []struct {
		label  string
		copies int // the copies of the file in the private folder (a file with two names is never copied: internal/confined takes a file with one name only)
		make   func(t *testing.T, dir string) (first, second string)
	}{
		{"a hard link", 0, func(t *testing.T, dir string) (string, string) {
			first, second := filepath.Join(dir, "first.png"), filepath.Join(dir, "second.png")
			writePNG(t, first)
			if err := os.Link(first, second); err != nil {
				t.Skip("no hard links here:", err)
			}
			return first, second
		}},
		{"names that differ by case", 1, func(t *testing.T, dir string) (string, string) {
			first, second := filepath.Join(dir, "Shot.png"), filepath.Join(dir, "shot.png")
			writePNG(t, first)
			if !sameFileOnDisk(first, second) {
				t.Skip("this volume tells Shot.png from shot.png: they are two files here, and the other tests cover that")
			}
			return first, second
		}},
		{"a letter written as one character or as two", 1, func(t *testing.T, dir string) (string, string) {
			first, second := filepath.Join(dir, "café.png"), filepath.Join(dir, "café.png")
			writePNG(t, first)
			if !sameFileOnDisk(first, second) {
				t.Skip("this volume tells the two spellings of an accented letter apart: they are two files here, and the other tests cover that")
			}
			return first, second
		}},
	}
	for _, way := range ways {
		t.Run(way.label, func(t *testing.T) {
			ws := t.TempDir()
			t.Chdir(t.TempDir())
			first, second := way.make(t, ws)
			stage, err := newExportStage(true)
			if err != nil {
				t.Fatal(err)
			}
			defer stage.discardStage()
			got := exportConfined([]runner.TestResult{{TestName: "t", Error: errors.New("e"), Artifacts: []string{first, second}}}, ws, stage)[0].Artifacts
			if len(got) != 2 || got[0] != got[1] {
				t.Errorf("artifacts = %v: two names of one file stay, with the one name of its one copy", got)
			}
			if files := stagedFiles(t, stage); len(files) != way.copies {
				t.Errorf("the private folder holds %v, want %d copies", files, way.copies)
			}
		})
	}
}

// sameFileOnDisk says whether both paths exist and are one file.
func sameFileOnDisk(a, b string) bool {
	fa, err := os.Lstat(a)
	if err != nil {
		return false
	}
	fb, err := os.Lstat(b)
	return err == nil && os.SameFile(fa, fb)
}

// A file is copied for the tests whose pictures the page draws and named by its copy only there: another test that names the same file, and whose picture the plain page
// does not draw (a passed one), shows it by its name, whichever of the two comes first.
func TestAFileIsNamedByItsCopyOnlyWhereThePageDrawsIt(t *testing.T) {
	for _, passedFirst := range []bool{true, false} {
		label := "failed test first"
		if passedFirst {
			label = "passed test first"
		}
		t.Run(label, func(t *testing.T) {
			ws := t.TempDir()
			t.Chdir(t.TempDir())
			shot := filepath.Join(ws, "shot.png")
			writePNG(t, shot)
			failed := runner.TestResult{TestName: "failed", Error: errors.New("e"), Artifacts: []string{shot}}
			passed := runner.TestResult{TestName: "passed", Passed: true, Artifacts: []string{shot}}
			results, which := []runner.TestResult{failed, passed}, [2]int{0, 1}
			if passedFirst {
				results, which = []runner.TestResult{passed, failed}, [2]int{1, 0}
			}
			stage, err := newExportStage(false) // the plain page: only a failed test's pictures are drawn
			if err != nil {
				t.Fatal(err)
			}
			defer stage.discardStage()
			out := exportConfined(results, ws, stage)
			if got := out[which[0]].Artifacts; len(got) != 1 || got[0] == "shot.png" || filepath.Base(got[0]) != "shot.png" {
				t.Errorf("the failed test's artifacts = %v, want the name of the copy", got)
			}
			if got := out[which[1]].Artifacts; len(got) != 1 || got[0] != "shot.png" {
				t.Errorf("the passed test's artifacts = %v, want the name alone: the plain page does not draw it", got)
			}
			if files := stagedFiles(t, stage); len(files) != 1 {
				t.Errorf("the private folder holds %v, want one copy", files)
			}
		})
	}
}

// The page does not draw the image of an analysis, so nothing is copied for it and it does not take a share of the page's picture budget; it is named as it is shown.
func TestNothingIsCopiedForAnAnalysisImage(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	shot := filepath.Join(ws, "analysed.png")
	writePNG(t, shot)
	stage, err := newExportStage(true)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.discardStage()
	before := stage.left
	out := exportConfined([]runner.TestResult{{TestName: "t", Error: errors.New("e"), Analysis: []runner.ScreenAnalysis{{Image: shot}}}}, ws, stage)[0]
	if len(out.Analysis) != 1 || out.Analysis[0].Image != "analysed.png" {
		t.Errorf("analysis = %+v, want the image by its name", out.Analysis)
	}
	if files := stagedFiles(t, stage); len(files) != 0 || stage.left != before {
		t.Errorf("the private folder holds %v and %d bytes of the budget are taken: nothing is drawn, so nothing is copied", files, before-stage.left)
	}
}

// A step that names one of two pictures with one file name (a/shot.png and b/shot.png) draws that picture in the detailed page, not the other: the step's pictures are
// matched to the test's by the whole path (internal/runner ReportSteps), where they were matched by the file name, so the second of the two stood for both.
func TestExportDetailedHTMLDrawsTheStepsOwnPictureOfTwoFilesOfOneName(t *testing.T) {
	ws := t.TempDir()
	t.Chdir(t.TempDir())
	red, blue := filepath.Join(ws, "a", "shot.png"), filepath.Join(ws, "b", "shot.png")
	writePNG(t, red)
	redBytes, blueBytes := mustRead(t, red), bluePNG(t, blue)
	out := filepath.Join(t.TempDir(), "r.html")
	a := &App{ctx: context.Background()}
	a.SetWorkspace(ws)
	a.export.keep([]runner.TestResult{{TestName: "t", File: "t.probe", Error: errors.New("failed"), Attempts: 1, Artifacts: []string{red, blue},
		Steps: []runner.StepRecord{{Description: `take screenshot "a"`, Status: runner.StepFailed, Artifacts: []string{red}}}}}, exportMeta, ws)
	a.savePathFn = func(string, string, string) (string, error) { return out, nil }
	if _, err := a.ExportRunResults("html-detailed"); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(out)
	uri := func(d []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(d) }
	// each picture once as an artifact of the test, and the red one once more in the step that took it
	if n := strings.Count(string(page), uri(redBytes)); n != 2 {
		t.Errorf("the step's own picture is in the page %d times, want 2 (the test's list and the step)", n)
	}
	if n := strings.Count(string(page), uri(blueBytes)); n != 1 {
		t.Errorf("the other picture is in the page %d times, want 1 (the test's list only)", n)
	}
}
