package migrate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// Verdicts a converted file can get.
const (
	VerdictConverted   = "converted"
	VerdictWithTODOs   = "converted_with_todos"
	VerdictFailed      = "failed"
	todoPrefix         = "# TODO"
	categoryUnassigned = "other"
)

// FileReport is the outcome of converting and linting one Maestro file.
type FileReport struct {
	Source   string   `json:"source"`
	Output   string   `json:"output,omitempty"`
	Verdict  string   `json:"verdict"`
	TODOs    int      `json:"todos"`
	TODOList []string `json:"todo_lines,omitempty"`
	// WarningSteps counts the converter warnings that mean a step was lost or approximated (not lint findings, not the notes that only
	// ask you to export a variable).
	WarningSteps int `json:"warning_steps"`
	// Probe is the converted ProbeScript; it is set only for a dry run.
	Probe string `json:"probe,omitempty"`
	// Dart is the annotated Dart of --format annotations; it is set only for a dry run (Probe then holds the ProbeScript it was made from).
	Dart     string   `json:"dart,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	Errors   []string `json:"errors,omitempty"`
}

// Report is the result of a whole migration: one entry per file and a summary by category.
// The CLI prints it and writes it with --report; the MCP tool returns the same shape.
type Report struct {
	Files     []FileReport `json:"files"`
	Converted int          `json:"converted"`
	WithTODOs int          `json:"converted_with_todos"`
	Failed    int          `json:"failed"`
	// TODOSteps and WarningSteps are the totals over every file: steps left as a TODO and steps lost or approximated with a warning.
	// `probe migrate maestro --strict` and the MCP tool's strict option fail when either is above zero or a file failed.
	TODOSteps    int            `json:"todo_steps"`
	WarningSteps int            `json:"warning_steps"`
	Categories   map[string]int `json:"categories,omitempty"`
	// ProbeYAML is the probe.yaml written for a Maestro workspace config (dry runs carry the
	// text only); Notes lists workspace settings probe.yaml cannot hold.
	ProbeYAML string   `json:"probe_yaml,omitempty"`
	Notes     []string `json:"notes,omitempty"`
	// Format is the output format, "annotations" for annotated Dart (experimental); omitted for the default .probe files.
	Format string `json:"format,omitempty"`
}

// Migrate converts every file with OptionsFor, lints each output with the real lint (parse plus
// the reference rules, against cfg) and returns the report. A file that does not convert, does
// not parse or has a lint error is failed. It writes nothing to stdout.
func Migrate(files []YAMLFile, outputDir string, cfg *config.Config) Report {
	return MigrateWith(files, outputDir, cfg, false)
}

// MigrateWith is Migrate with a dry run: nothing is written, and each file's report carries the
// converted ProbeScript in Probe. The output is still linted, from the text.
func MigrateWith(files []YAMLFile, outputDir string, cfg *config.Config, dryRun bool) Report {
	return MigrateFormat(files, outputDir, cfg, dryRun, FormatProbe)
}

// MigrateFormat is MigrateWith with an output format. FormatAnnotations (experimental) writes each flow as annotated Dart, one .dart file
// per flow, for the flutter_probe_gen builder; the ProbeScript the converter makes is still what gets linted, and a step the annotation
// DSL has no form for stays in the Dart as a TODO(migrate) comment, counted in the report like any other TODO. The default format and the
// empty string write .probe files, as MigrateWith does.
func MigrateFormat(files []YAMLFile, outputDir string, cfg *config.Config, dryRun bool, format string) Report {
	annotations := format == FormatAnnotations
	opts := OptionsFor(files)
	rep := Report{Files: []FileReport{}, Categories: map[string]int{}}
	var lintRoot string
	if annotations {
		rep.Format = FormatAnnotations
		// The lint resolves `use` against files, and an annotation run writes no .probe: the ProbeScript of each flow goes to a scratch
		// tree with the layout of the output, helper flows first.
		if dir, err := os.MkdirTemp("", "probe-migrate-lint-"); err == nil {
			lintRoot = dir
			defer os.RemoveAll(dir)
		}
	}
	usedOut := map[string]int{}
	if ws := opts.Workspace; ws != nil {
		rep.ProbeYAML = ws.ProbeYAML()
		rep.Notes = ws.Notes()
		if !dryRun && outputDir != "" {
			// An existing probe.yaml is never overwritten.
			target := filepath.Join(outputDir, "probe.yaml")
			if _, err := os.Stat(target); err == nil {
				rep.Notes = append(rep.Notes, "probe.yaml already exists in the output directory and was left as it is")
			} else if err := writeProbe(target, rep.ProbeYAML); err != nil {
				rep.Notes = append(rep.Notes, "could not write probe.yaml: "+err.Error())
			}
		}
	}
	// Helper flows (recipes) go first: a flow that `use`s one is linted against the file on disk.
	ordered := append([]YAMLFile(nil), files...)
	sort.SliceStable(ordered, func(i, j int) bool {
		ai, _ := filepath.Abs(ordered[i].Path)
		aj, _ := filepath.Abs(ordered[j].Path)
		return opts.RecipeFiles[ai] && !opts.RecipeFiles[aj]
	})
	for _, f := range ordered {
		outPath := ""
		base := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
		switch {
		case annotations:
			dir := filepath.Join(outputDir, f.RelDir)
			if outputDir == "" {
				dir = filepath.Dir(f.Path)
			}
			outPath = filepath.Join(dir, DartFileName(base))
			// Two flows whose names differ only in characters a Dart file name cannot hold must not overwrite each other.
			first := outPath
			if n := usedOut[first]; n > 0 {
				outPath = strings.TrimSuffix(first, ".dart") + "_" + strconv.Itoa(n+1) + ".dart"
			}
			usedOut[first]++
		case outputDir != "":
			outPath = filepath.Join(outputDir, f.RelDir, base+".probe")
		}
		fr := FileReport{Source: f.Path}
		probe, out, warns, err := ConvertFileText(f.Path, outPath, opts)
		var ann AnnotationOutput
		if err == nil && annotations {
			ann, err = ProbeToAnnotations(probe, filepath.Base(f.Path))
			warns = append(warns, ann.Warnings...)
		}
		if err == nil && !dryRun {
			if annotations {
				err = writeProbe(out, ann.Dart)
			} else {
				err = writeProbe(out, probe)
			}
		}
		fr.Warnings = warns
		fr.WarningSteps = stepWarnings(warns)
		if err != nil {
			fr.Verdict = VerdictFailed
			fr.Errors = []string{err.Error()}
			rep.Failed++
			rep.Files = append(rep.Files, fr)
			continue
		}
		fr.Output = out
		if dryRun {
			fr.Probe = probe
			if annotations {
				fr.Dart = ann.Dart
			}
		}
		if annotations {
			for _, td := range ann.Todos {
				fr.TODOs++
				fr.TODOList = append(fr.TODOList, td.Text)
				rep.Categories[td.Category]++
			}
		} else {
			for _, line := range strings.Split(probe, "\n") {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, todoPrefix) {
					fr.TODOs++
					fr.TODOList = append(fr.TODOList, t)
					rep.Categories[category(t)]++
				}
			}
		}
		lintPath := out
		if annotations && lintRoot != "" {
			lintPath = filepath.Join(lintRoot, f.RelDir, base+".probe")
			if werr := writeProbe(lintPath, probe); werr != nil {
				fr.Errors = append(fr.Errors, "lint: "+werr.Error())
			}
		}
		lr, lerr := runner.LintSource(cfg, lintPath, probe)
		if lerr != nil {
			fr.Errors = append(fr.Errors, "lint: "+lerr.Error())
		}
		for _, fd := range lr.References {
			msg := fmt.Sprintf("line %d: %s", fd.Line, fd.Message)
			if fd.Warning {
				fr.Warnings = append(fr.Warnings, "lint: "+msg)
			} else {
				fr.Errors = append(fr.Errors, "lint: "+msg)
			}
		}
		switch {
		case len(fr.Errors) > 0:
			fr.Verdict = VerdictFailed
			rep.Failed++
		case fr.TODOs > 0:
			fr.Verdict = VerdictWithTODOs
			rep.WithTODOs++
		default:
			fr.Verdict = VerdictConverted
			rep.Converted++
		}
		rep.Files = append(rep.Files, fr)
	}
	for _, fr := range rep.Files {
		rep.TODOSteps += fr.TODOs
		rep.WarningSteps += fr.WarningSteps
	}
	return rep
}

func writeProbe(path, probe string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(probe), 0o644)
}

// category names what a TODO line is about: the command it mentions first.
func category(todo string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(todo, todoPrefix), ":"))
	word := strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == '\'' || r == '"' || r == ':' })
	if len(word) == 0 {
		return categoryUnassigned
	}
	return strings.ToLower(word[0])
}

// Failures reports whether any file failed.
func (r Report) Failures() bool { return r.Failed > 0 }

// Lossy reports whether any step was lost or approximated: a TODO step, a warning that says a step was approximated or dropped, or a file
// that failed. It is what --strict checks.
func (r Report) Lossy() bool { return r.Failed > 0 || r.TODOSteps > 0 || r.WarningSteps > 0 }

// StrictError is the error text for a strict run that found losses; empty when nothing was lost or approximated.
func (r Report) StrictError() string {
	if !r.Lossy() {
		return ""
	}
	return fmt.Sprintf("strict: %d TODO step(s), %d warning step(s) and %d failed file(s): every step must convert without loss", r.TODOSteps, r.WarningSteps, r.Failed)
}

// Summary returns the lines of the per-file verdicts and the category summary.
func (r Report) Summary() string {
	var b strings.Builder
	if r.Format == FormatAnnotations {
		b.WriteString("Format: annotations (experimental): annotated Dart files for flutter_probe_annotation; run `dart run build_runner build` to write the .probe files.\n\n")
	}
	for _, f := range r.Files {
		switch f.Verdict {
		case VerdictFailed:
			fmt.Fprintf(&b, "FAILED %s: %s\n", f.Source, strings.Join(f.Errors, "; "))
		case VerdictWithTODOs:
			fmt.Fprintf(&b, "converted with %d TODO(s) %s -> %s\n", f.TODOs, f.Source, f.Output)
		default:
			fmt.Fprintf(&b, "converted %s -> %s\n", f.Source, f.Output)
		}
		for _, w := range f.Warnings {
			fmt.Fprintf(&b, "  warning: %s: %s\n", filepath.Base(f.Source), w)
		}
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "note: %s\n", n)
	}
	fmt.Fprintf(&b, "\n%d converted, %d converted with TODOs, %d failed (of %d)\n", r.Converted, r.WithTODOs, r.Failed, len(r.Files))
	fmt.Fprintf(&b, "%d TODO step(s), %d warning step(s) (steps lost or approximated)\n", r.TODOSteps, r.WarningSteps)
	if len(r.Categories) > 0 {
		names := make([]string, 0, len(r.Categories))
		for k := range r.Categories {
			names = append(names, k)
		}
		sort.Strings(names)
		b.WriteString("Left to do by category:\n")
		for _, k := range names {
			fmt.Fprintf(&b, "  %-24s %d\n", k, r.Categories[k])
		}
	}
	return b.String()
}

// WriteJSON writes the report to path as indented JSON.
func (r Report) WriteJSON(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
