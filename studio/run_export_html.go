package main

import (
	"bytes"
	"image"
	_ "image/gif" // the decoders image.DecodeConfig uses for the kinds the page embeds
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/confined"
	htmlreport "github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// The HTML reports of an export (`probe test --format html|html-detailed`) are made by the same renderer the CLI installs (internal/report, RenderRun) through the
// engine's Reporter, so for the same results the two pages are the same bytes except for the "Generated" line. The renderer embeds the images a test made into the
// page, reading the paths in the results.
//
// Where those files are. The engine never keeps the path an agent names: it saves every screenshot of a run (the app surface the agent sends, the device's screen it
// captures itself, a redacted copy for an AI review) as a new file on this computer, in `reports/screenshots` under the working directory of the process, and the
// result holds that file's absolute path (internal/probelink saveScreenshotFile, internal/runner redactedScreenshotDir). `probe test` runs in the project folder and
// then copies the files into its reports folder (runner.PullArtifacts); Studio runs the engine in its own process, does not copy, and does not change its working
// directory, so the screenshots of a Studio run are in `reports/screenshots` under the folder Studio was started from, which is the workspace only when Studio was
// started there.
//
// So the page gets the regular files of two places and nothing else on disk: the open workspace, and that screenshots folder of this process. The renderer is never
// given a path of this computer. Each file that stays gets a name to show (its path relative to the workspace, or its file name alone when it is not in the
// workspace), the images the page can embed are copied into a private folder that exists for the export only, each under a name of its own (stageImage), and the
// renderer reads from that folder. A file that is not embedded (not an image, too large, a passed test in the plain page) is therefore shown by its name, never by a
// path that climbs out of the workspace or starts at the root. Two files are the same file when the file system says so (os.SameFile); names are never compared, so
// no file is left out, and none is drawn in place of another, because of how a name is spelled.

// engineScreenshotsDir is the folder the engine saves the screenshots of a run to in this process: `reports/screenshots` under the working directory (the folder
// probelink.SaveScreenshotBytes writes to; a test pins the two together). Empty when it does not exist or cannot be resolved.
func engineScreenshotsDir() string {
	abs, err := filepath.Abs(filepath.Join("reports", "screenshots"))
	if err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return ""
	}
	return real
}

// exportStage is the private folder the renderer reads the images of one export from.
type exportStage struct {
	dir      string
	detailed bool
	left     int64 // what is left of the page's image budget (the renderer's own cap)
	count    int   // the pictures looked at so far: the number that makes a staged name its own
}

// newExportStage makes the folder. The caller removes it (discardStage) when the page is made.
func newExportStage(detailed bool) (*exportStage, error) {
	dir, err := os.MkdirTemp("", "probe-export-*")
	if err != nil {
		return nil, err
	}
	return &exportStage{dir: dir, detailed: detailed, left: htmlreport.MaxEmbedTotalBytes}, nil
}

func (s *exportStage) discardStage() { _ = os.RemoveAll(s.dir) }

// maxStagedPixels is the largest picture (width times height) the export decodes: a screenshot is a few million pixels, and a small file can declare a size far
// beyond that, which decoding would allocate.
const maxStagedPixels = 16 << 20

// isEmbeddableImage says whether data is a png, a jpeg or a gif that decodes completely: the kinds the standard library can read. A file that only starts with a
// signature, or whose header is fine and whose data is not, does not pass; neither does a picture of more than maxStagedPixels. A webp is not staged: the
// standard library has no webp decoder and the engine saves screenshots as png.
func isEmbeddableImage(data []byte) bool {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "gif") {
		return false
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxStagedPixels {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(data))
	return err == nil
}

// stageImage copies the file at real into the folder when the page would embed it: a png, jpeg or gif that decodes completely, within the renderer's limit for one
// image and for a page. The bytes are read from the file once it is open and checked to be a regular file with one name inside a root (internal/confined), so what is
// copied is what was checked. It returns the name the renderer reads the copy by, and "" when nothing was copied (the page then shows the file by its name).
//
// The copy is named by construction, not by the name the page shows: every file looked at gets a folder of its own, "<number>/<shown>", so two copies never share a
// path, whatever the file system of the private folder treats as one name (case, Unicode normalisation, a letter that lower-cases to another one). The shown name only
// ends the path, so the name of a picture the page could not embed still says which file it was.
func (s *exportStage) stageImage(shown, real string, roots []string) string {
	s.count++
	fi, err := os.Lstat(real)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > htmlreport.MaxEmbedImageBytes || fi.Size() > s.left {
		return ""
	}
	data, _, err := confined.ReadFile(real, func(opened string) bool { return underARoot(opened, roots) })
	if err != nil || len(data) > htmlreport.MaxEmbedImageBytes || int64(len(data)) > s.left {
		return ""
	}
	if !isEmbeddableImage(data) {
		return ""
	}
	name := filepath.Join(strconv.Itoa(s.count), shown)
	dst := filepath.Join(s.dir, name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return ""
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return ""
	}
	s.left -= int64(len(data))
	return name
}

// resultFile is one file of the results: what it is called on the page, and, once it was copied, the name of the copy.
type resultFile struct {
	info   os.FileInfo
	shown  string
	staged string
	tried  bool
}

// resultFiles are the files of the results of one export. Two paths are the same file when the file system says so (os.SameFile: the same device and file), not when
// their names are alike: a name that differs by case or by Unicode normalisation is one file on one volume and two on another, and Studio does not guess which.
type resultFiles []*resultFile

// of returns the source of the file at real, and adds it when it is a file not seen before.
func (l *resultFiles) of(real, shown string) *resultFile {
	fi, err := os.Lstat(real)
	if err == nil {
		for _, src := range *l {
			if os.SameFile(src.info, fi) {
				return src
			}
		}
	}
	src := &resultFile{info: fi, shown: shown}
	*l = append(*l, src)
	return src
}

// exportConfined returns the results with every artifact path that does not point to a regular file inside the workspace or the engine's screenshots folder taken
// out: of Artifacts, of the Frames that describe them, of each step's Artifacts and of an analysis. A path that stays is replaced by the name the page shows: the
// path relative to the workspace, or the file name alone for a file outside it. With a stage, a file the page embeds (every test in the detailed page, the failed ones
// in the plain page) and that was copied into it is named by its copy instead (see stageImage), which the renderer reads and shows as the picture.
//
// A file is never taken out for its name: two different files that would be shown by one name both stay, each with the name of its own copy when it is embedded.
// The same file, however it was spelled (os.SameFile), is one file: it is copied once and keeps the name of its first path. The results themselves are not changed.
func exportConfined(results []runner.TestResult, workspace string, stage *exportStage) []runner.TestResult {
	ws, roots := confinedRoots(workspace)
	var sources resultFiles
	out := make([]runner.TestResult, len(results))
	for i, r := range results {
		embeds := stage != nil && (stage.detailed || (!r.Passed && !r.Skipped))
		keep := func(p string, embed bool) (string, bool) {
			real, ok := confinedArtifact(p, roots)
			if !ok {
				return "", false
			}
			shown := filepath.Base(real)
			if ws != "" {
				if rel, err := filepath.Rel(ws, real); err == nil && confined.Under(ws, real) {
					shown = rel
				}
			}
			src := sources.of(real, shown)
			if embed && !src.tried {
				src.tried = true
				src.staged = stage.stageImage(src.shown, real, roots)
			}
			if embed && src.staged != "" {
				return src.staged, true
			}
			return src.shown, true
		}
		out[i] = r
		out[i].File = exportFileName(r.File, workspace, ws)
		out[i].SourceFile = exportFileName(r.SourceFile, workspace, ws) // the page shows SourceFile:SourceLine, and a hand-edited `# Source:` comment can name an absolute path
		kept := map[string]string{}                                     // the path the result had, and the one the page gets
		var arts []string
		for _, p := range r.Artifacts {
			if shown, ok := keep(p, embeds); ok {
				kept[p] = shown
				arts = append(arts, shown)
			}
		}
		out[i].Artifacts = arts
		var frames []runner.Frame
		for _, f := range r.Frames {
			if shown, ok := kept[f.Path]; ok {
				f.Path = shown
				frames = append(frames, f)
			}
		}
		out[i].Frames = frames
		if r.Steps != nil {
			steps := make([]runner.StepRecord, len(r.Steps))
			for j, s := range r.Steps {
				steps[j] = s
				var sa []string
				for _, p := range s.Artifacts {
					if shown, ok := keep(p, embeds); ok {
						sa = append(sa, shown)
					}
				}
				steps[j].Artifacts = sa
			}
			out[i].Steps = steps
		}
		if r.Analysis != nil {
			an := make([]runner.ScreenAnalysis, len(r.Analysis))
			for j, a := range r.Analysis {
				an[j] = a
				if a.Image != "" {
					if shown, ok := keep(a.Image, false); ok { // the page does not draw an analysis image: nothing is copied for it
						an[j].Image = shown
					} else {
						an[j].Image = ""
					}
				}
			}
			out[i].Analysis = an
		}
	}
	return out
}

// confinedRoots are the folders an artifact may be in, resolved: the workspace (returned on its own too, empty when it cannot be resolved) and the engine's
// screenshots folder of this process.
func confinedRoots(workspace string) (ws string, roots []string) {
	if workspace != "" {
		if real, err := filepath.EvalSymlinks(workspace); err == nil {
			ws = real
			roots = append(roots, real)
		}
	}
	if shots := engineScreenshotsDir(); shots != "" {
		roots = append(roots, shots)
	}
	return ws, roots
}

func underARoot(real string, roots []string) bool {
	for _, r := range roots {
		if confined.Under(r, real) {
			return true
		}
	}
	return false
}

// confinedArtifact resolves p (every link in it) and says whether it is a regular file in one of the roots. A relative path is not accepted: it would be read from
// wherever Studio was started.
func confinedArtifact(p string, roots []string) (string, bool) {
	if p == "" || strings.ContainsRune(p, 0) || !filepath.IsAbs(p) {
		return "", false
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", false
	}
	if fi, err := os.Lstat(real); err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	if !underARoot(real, roots) {
		return "", false
	}
	return real, true
}

// exportFileName is the file of a test as the HTML page shows it: the path inside the workspace, relative to it, as the JUnit export writes it, and the file name
// alone for a file outside the workspace, so a page made for sharing does not carry the name of a person's home folder on every test line. Studio runs a file by
// its absolute path, so the results hold one. A path that is already relative and stays inside is kept as it is. workspace is the open folder as written, ws the
// same folder resolved (see confinedRoots); both are tried, and so is the resolved file, because a path through a link names the same folder.
func exportFileName(file, workspace, ws string) string {
	if file == "" {
		return ""
	}
	if !filepath.IsAbs(file) {
		if clean := filepath.Clean(file); clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return file
		}
		return filepath.Base(file)
	}
	candidates := []string{file}
	if real, err := filepath.EvalSymlinks(file); err == nil && real != file {
		candidates = append(candidates, real)
	}
	for _, root := range []string{workspace, ws} {
		if root == "" {
			continue
		}
		for _, f := range candidates {
			if confined.Under(root, f) {
				if rel, err := filepath.Rel(root, f); err == nil {
					return rel
				}
			}
		}
	}
	return filepath.Base(file)
}
