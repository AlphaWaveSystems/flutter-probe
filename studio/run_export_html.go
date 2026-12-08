package main

import (
	"bytes"
	"image"
	_ "image/gif" // the decoders image.DecodeConfig uses for the kinds the page embeds
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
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
// workspace), the images the page can embed are copied under that name into a private folder that exists for the export only, and the renderer reads from that folder.
// A file that is not embedded (not an image, too large, a passed test in the plain page) is therefore shown by that name, never by a path that climbs out of the
// workspace or starts at the root.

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
	left     int64           // what is left of the page's image budget (the renderer's own cap)
	tried    map[string]bool // shown names that were looked at once
}

// newExportStage makes the folder. The caller removes it (discardStage) when the page is made.
func newExportStage(detailed bool) (*exportStage, error) {
	dir, err := os.MkdirTemp("", "probe-export-*")
	if err != nil {
		return nil, err
	}
	return &exportStage{dir: dir, detailed: detailed, left: htmlreport.MaxEmbedTotalBytes, tried: map[string]bool{}}, nil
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

// foldName is the key of a shown name for the comparison of two names: two names that differ only by case are one name, because on a case-insensitive file
// system (macOS, Windows) the private folder would hold one file for both and the page would draw one picture under the other's name.
func foldName(shown string) string { return strings.ToLower(shown) }

// stageImage copies the file at real into the folder under shown when the page would embed it: a png, jpeg or gif that decodes as far as its header, within the renderer's limit for
// one image and for a page. The bytes are read from the file once it is open and checked to be a regular file with one name inside a root (internal/confined), so
// what is copied is what was checked. Anything else is not copied, and the page shows its name.
func (s *exportStage) stageImage(shown, real string, roots []string) {
	key := foldName(shown)
	if s.tried[key] {
		return
	}
	s.tried[key] = true
	fi, err := os.Lstat(real)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > htmlreport.MaxEmbedImageBytes || fi.Size() > s.left {
		return
	}
	data, _, err := confined.ReadFile(real, func(opened string) bool { return underARoot(opened, roots) })
	if err != nil || len(data) > htmlreport.MaxEmbedImageBytes || int64(len(data)) > s.left {
		return
	}
	if !isEmbeddableImage(data) {
		return
	}
	dst := filepath.Join(s.dir, shown)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return
	}
	s.left -= int64(len(data))
}

// exportConfined returns the results with every artifact path that does not point to a regular file inside the workspace or the engine's screenshots folder taken
// out: of Artifacts, of the Frames that describe them, of each step's Artifacts and of an analysis. A path that stays is replaced by the name the page shows: the
// path relative to the workspace, or the file name alone for a file outside it. Two different files that would be shown under one name: the first stays, the second
// is taken out. With a stage, the images of the tests whose images the page embeds (every test in the detailed page, the failed ones in the plain page) are copied
// into it under those names. The results themselves are not changed.
func exportConfined(results []runner.TestResult, workspace string, stage *exportStage) []runner.TestResult {
	ws, roots := confinedRoots(workspace)
	names := map[string]string{} // the name shown, and the file it stands for
	out := make([]runner.TestResult, len(results))
	for i, r := range results {
		embeds := stage != nil && (stage.detailed || (!r.Passed && !r.Skipped))
		keep := func(p string) (string, bool) {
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
			// names are compared without regard to case (see foldName): the first file keeps the name, a different file that would be shown under a name that
			// differs only by case is taken out, so every kept path stands for its own file on any file system
			if other, taken := names[foldName(shown)]; taken && other != real {
				return "", false
			}
			names[foldName(shown)] = real
			if embeds {
				stage.stageImage(shown, real, roots)
			}
			return shown, true
		}
		out[i] = r
		out[i].File = exportFileName(r.File, workspace, ws)
		out[i].SourceFile = exportFileName(r.SourceFile, workspace, ws) // the page shows SourceFile:SourceLine, and a hand-edited `# Source:` comment can name an absolute path
		kept := map[string]string{}                                     // the path the result had, and the one the page gets
		var arts []string
		for _, p := range r.Artifacts {
			if shown, ok := keep(p); ok {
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
					if shown, ok := keep(p); ok {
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
					if shown, ok := keep(a.Image); ok {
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
