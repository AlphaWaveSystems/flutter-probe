package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/ios"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// The HTML reports of an export (`probe test --format html|html-detailed`) are made by the same renderer the CLI installs (internal/report, RenderRun) through the
// engine's Reporter, so for the same results the two pages are the same bytes except for the "Generated" line. The renderer embeds the images a test made into the
// page, reading the paths in the results. `probe test` pulls those files into its reports folder first, through a check of where each path points
// (runner.PullArtifacts); Studio does not pull, so a path in its results is the path the agent named, and it could name any file of this machine. The page
// therefore gets only the paths of files inside the open workspace or inside a simulator's data folder, which are the places a screenshot of a run really is.

// exportConfined returns the results with every artifact path that does not point to a regular file inside the workspace or a simulator's data folder taken
// out: of Artifacts, of the Frames that describe them, of each step's Artifacts and of an analysis. A path that stays is written relative to the workspace (the
// reporter is given the workspace as the folder to read relative paths from, so the page embeds the image and a path that is shown is never the full path of a
// file in the person's home folder); a simulator file keeps its full path. The results themselves are not changed.
func exportConfined(results []runner.TestResult, workspace string) []runner.TestResult {
	roots := confinedRoots(workspace)
	keep := func(p string) (string, bool) {
		real, ok := confinedArtifact(p, roots)
		if !ok {
			return "", false
		}
		for _, r := range roots {
			if rel, err := filepath.Rel(r, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return rel, true
			}
		}
		return real, true
	}
	out := make([]runner.TestResult, len(results))
	for i, r := range results {
		out[i] = r
		kept := map[string]string{} // the path the result had, and the one the page gets
		var arts []string
		for _, p := range r.Artifacts {
			if real, ok := keep(p); ok {
				kept[p] = real
				arts = append(arts, real)
			}
		}
		out[i].Artifacts = arts
		var frames []runner.Frame
		for _, f := range r.Frames {
			if real, ok := kept[f.Path]; ok {
				f.Path = real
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
					if real, ok := keep(p); ok {
						sa = append(sa, real)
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
					if real, ok := keep(a.Image); ok {
						an[j].Image = real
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

// confinedRoots are the folders an artifact may be in: the workspace, resolved. A workspace that cannot be resolved has no root.
func confinedRoots(workspace string) []string {
	if workspace == "" {
		return nil
	}
	real, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return nil
	}
	return []string{real}
}

// simulatorDevicesRoot is the folder that holds every simulator's data. A test replaces it.
var simulatorDevicesRoot = func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Developer", "CoreSimulator", "Devices"), nil
}

// confinedArtifact resolves p and says whether it is a regular file in one of the roots or in a simulator's data folder (<devices>/<UDID>/data/...). A relative
// path is not accepted: it would be read from wherever Studio was started.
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
	for _, r := range roots {
		if rel, err := filepath.Rel(r, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return real, true
		}
	}
	devices, err := simulatorDevicesRoot()
	if err != nil {
		return "", false
	}
	if rr, err := filepath.EvalSymlinks(devices); err == nil {
		devices = rr
	}
	rel, err := filepath.Rel(devices, real)
	if err != nil {
		return "", false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) >= 3 && ios.ValidSimulatorUDID(parts[0]) && parts[1] == "data" {
		return real, true
	}
	return "", false
}

// generatedLine matches the one line of an HTML report that holds the time it was made.
var generatedLine = regexp.MustCompile(`Generated [^<]*? · Total duration`)
