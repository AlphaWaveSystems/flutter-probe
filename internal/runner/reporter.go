package runner

import (
	"github.com/alphawavesystems/flutter-probe/internal/perf"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Format is a report output format.
type Format string

const (
	FormatTerminal Format = "terminal"
	FormatJUnit    Format = "junit"
	FormatJSON     Format = "json"
	// FormatHTML is a self-contained single-file page of the run; FormatHTMLDetailed adds the step list of every test. The page is
	// written by the renderer SetHTMLRenderer installs (the report package, which this package cannot import).
	FormatHTML         Format = "html"
	FormatHTMLDetailed Format = "html-detailed"
)

// ParseFormat reads a --format value. The names are the ones `probe test --format` documents.
func ParseFormat(s string) (Format, error) {
	switch f := Format(s); f {
	case FormatTerminal, FormatJUnit, FormatJSON, FormatHTML, FormatHTMLDetailed:
		return f, nil
	}
	return "", fmt.Errorf("unknown format %q: must be one of terminal, junit, json, html, html-detailed", s)
}

// IsStructured reports whether the format is a document written for a tool or a page (not the terminal listing), so the
// status lines of a run go to stderr and the document owns stdout.
func (f Format) IsStructured() bool { return f != FormatTerminal }

// HTMLInput is what the HTML renderer gets: the run's results and the facts the page shows about the run.
type HTMLInput struct {
	Results    []TestResult
	Metadata   *RunMetadata
	Properties map[string]string
	// OutputDir is the absolute directory of the report file, or "" when the page goes to stdout (paths are then relative to the working directory).
	OutputDir string
	Detailed  bool // html-detailed: the page lists the steps of every test
}

// HTMLRenderer writes the page of a run.
type HTMLRenderer func(w io.Writer, in HTMLInput) error

// SetHTMLRenderer installs the renderer --format html and html-detailed use.
func (r *Reporter) SetHTMLRenderer(fn HTMLRenderer) { r.html = fn }

// RunMetadata contains device, app, and environment info for report traceability.
type RunMetadata struct {
	DeviceName   string `json:"device_name"`
	DeviceID     string `json:"device_id"`
	Platform     string `json:"platform"`      // "ios" or "android"
	OSVersion    string `json:"os_version"`     // "iOS 18.6" or "Android 14"
	Provider     string `json:"provider"`       // "local", "browserstack", "firebase", etc.
	AppID        string `json:"app_id"`         // bundle ID / package name
	AppVersion   string `json:"app_version"`    // e.g. "1.2.16"
	ProbeVersion string `json:"probe_version"`  // FlutterProbe CLI version
	AgentVersion string `json:"agent_version,omitempty"`
	ConfigFile   string `json:"config_file"`    // which probe.yaml was used
	Locale       string `json:"locale,omitempty"` // --locale: app language the run used ("" = device default)
	DeviceClass  string `json:"device_class,omitempty"` // emulator | simulator | physical | cloud | unknown
	Browser      string `json:"browser,omitempty"`      // a web run: the browser build that ran the page, e.g. "Chrome/159.0.8154.110" (Platform is "web")
}

// Reporter writes test results to various output formats.
type Reporter struct {
	format    Format
	out       io.Writer
	verbose   bool
	outputDir string // directory of the output file, used to relativize artifact paths
	metadata  *RunMetadata
	properties map[string]string // --property key=value, written by the JSON and JUnit reports
	streaming bool // when true, StreamResult emits one JSON line per result as tests complete
	junit     JUnitOptions
	html      HTMLRenderer
}

// NewReporter creates a reporter writing to the given writer.
func NewReporter(format Format, out io.Writer, verbose bool) *Reporter {
	return &Reporter{format: format, out: out, verbose: verbose}
}

// NewFileReporter creates a reporter writing to a file.
func NewFileReporter(format Format, path string, verbose bool) (*Reporter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	absDir, _ := filepath.Abs(filepath.Dir(path))
	return &Reporter{format: format, out: f, verbose: verbose, outputDir: absDir}, nil
}

// SetOutputDir sets the folder that relative image paths of an HTML report are read from, for a reporter that writes to a stream it did not create
// with NewFileReporter (which sets it to the folder of its file). dir must be absolute; an empty value keeps the working directory.
func (r *Reporter) SetOutputDir(dir string) { r.outputDir = dir }

// SetProperties attaches the run properties (see ParseProperties). The reports mask and clean them when they write.
func (r *Reporter) SetProperties(p map[string]string) { r.properties = p }

// SetMetadata attaches run metadata that will be included in JSON reports.
func (r *Reporter) SetMetadata(m RunMetadata) {
	r.metadata = &m
}

// SetStreaming enables newline-delimited JSON event emission during a run.
// When true, callers can invoke StreamResult after each test completes to
// emit a single JSON line on the reporter's output. The final Report() call
// still writes the full report. Streaming is JSON-format only; calling this
// with a non-JSON reporter is a no-op.
func (r *Reporter) SetStreaming(on bool) {
	r.streaming = on && r.format == FormatJSON
}

// StreamResult writes one newline-delimited JSON event for a completed test.
// No-op unless streaming is enabled. Safe to call from a goroutine that owns
// the result; the underlying writer is expected to be thread-safe (os.Stdout
// and os.Stderr are; *os.File generally is for line-sized writes on POSIX).
func (r *Reporter) StreamResult(res TestResult) {
	if !r.streaming {
		return
	}
	jr := jsonResult{
		Name:       res.TestName,
		File:       res.File,
		Passed:     res.Passed,
		Skipped:    res.Skipped,
		Duration:   float64(res.Duration.Milliseconds()),
		Row:        res.Row,
		DeviceID:   res.DeviceID,
		DeviceName: res.DeviceName,
		Shard:      res.Shard,
		Perf:       res.Perf,
		Crash:      crashJSON(res.Crash, r.outputDir),
	}
	if res.Attempts > 1 {
		jr.Attempts = res.Attempts
	}
	if res.TimeLimit > 0 {
		jr.TimeLimitSeconds = res.TimeLimit.Seconds()
	}
	jr.TimedOut = res.TimedOut
	jr.SourceFile, jr.SourceLine = res.SourceFile, res.SourceLine
	for _, art := range res.Artifacts {
		if r.outputDir != "" && filepath.IsAbs(art) {
			if rel, err := filepath.Rel(r.outputDir, art); err == nil {
				jr.Artifacts = append(jr.Artifacts, rel)
				continue
			}
		}
		jr.Artifacts = append(jr.Artifacts, art)
	}
	jr.Frames = relFrames(res.Frames, r.outputDir)
	if res.Error != nil {
		jr.Error = res.Error.Error()
	}
	evt := struct {
		Type   string     `json:"type"`
		Result jsonResult `json:"result"`
	}{Type: "test_result", Result: jr}
	// Manual encoding to ensure single-line output (no SetIndent).
	b, err := json.Marshal(evt)
	if err != nil {
		return
	}
	_, _ = r.out.Write(append(b, '\n'))
}

// Report writes results to the output.
func (r *Reporter) Report(results []TestResult) error {
	switch r.format {
	case FormatJUnit:
		return r.writeJUnit(results)
	case FormatJSON:
		return r.writeJSON(results)
	case FormatHTML, FormatHTMLDetailed:
		return r.writeHTML(results)
	default:
		r.writeTerminal(results)
		return nil
	}
}

// ---- Terminal ----

func (r *Reporter) writeTerminal(results []TestResult) {
	passed, failed, skipped := 0, 0, 0
	total := time.Duration(0)

	for _, res := range results {
		total += res.Duration
		switch {
		case res.Skipped:
			skipped++
			if r.verbose {
				fmt.Fprintf(r.out, "  ⟳  %s\n", res.TestName)
			}
		case res.Passed:
			passed++
			note := ""
			if res.Attempts > 1 {
				note = fmt.Sprintf(" \033[33m(passed on attempt %d)\033[0m", res.Attempts)
			}
			fmt.Fprintf(r.out, "  \033[32m✓\033[0m  %s \033[2m(%s)\033[0m%s\n", res.TestName, res.Duration.Round(time.Millisecond), note)
		default:
			failed++
			fmt.Fprintf(r.out, "  \033[31m✗\033[0m  %s \033[2m(%s)\033[0m\n", res.TestName, res.Duration.Round(time.Millisecond))
			fmt.Fprintf(r.out, "       \033[31m%s\033[0m\n", res.Error)
			if ref := res.SourceRef(); ref != "" {
				fmt.Fprintf(r.out, "       \033[2mat %s\033[0m\n", ref)
			}
		}
	}

	fmt.Fprintln(r.out)
	line := fmt.Sprintf("  %d passed", passed)
	if failed > 0 {
		line += fmt.Sprintf(", \033[31m%d failed\033[0m", failed)
	}
	if skipped > 0 {
		line += fmt.Sprintf(", %d skipped", skipped)
	}
	line += fmt.Sprintf("  (%s)", total.Round(time.Millisecond))
	fmt.Fprintln(r.out, line)
	fmt.Fprintln(r.out)
}

// PrintTestStart prints a test start line (real-time streaming).
func (r *Reporter) PrintTestStart(name string) {
	if r.format == FormatTerminal {
		fmt.Fprintf(r.out, "  \033[2m▸\033[0m  %s\n", name)
	}
}

// PrintStep prints a single step execution (verbose mode).
func (r *Reporter) PrintStep(step string) {
	if r.format == FormatTerminal && r.verbose {
		fmt.Fprintf(r.out, "        \033[2m%s\033[0m\n", step)
	}
}

// ---- HTML ----

func (r *Reporter) writeHTML(results []TestResult) error {
	if r.html == nil {
		return fmt.Errorf("--format %s: no HTML renderer is installed", r.format)
	}
	return r.html(r.out, HTMLInput{
		Results: results, Metadata: r.metadata, Properties: r.properties,
		OutputDir: r.outputDir, Detailed: r.format == FormatHTMLDetailed,
	})
}

// ---- JSON ----

type jsonResult struct {
	Name       string   `json:"name"`
	File       string   `json:"file"`
	Passed     bool     `json:"passed"`
	Skipped    bool     `json:"skipped"`
	Duration   float64  `json:"duration_ms"`
	Error      string   `json:"error,omitempty"`
	Row        int      `json:"row,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Artifacts  []string `json:"artifacts,omitempty"`
	Frames     []Frame  `json:"frames,omitempty"` // where each screenshot in artifacts came from: "device" (the whole screen) or "app" (the Flutter surface only), with a note (FP-278)
	DeviceID   string   `json:"device_id,omitempty"`
	DeviceName string   `json:"device_name,omitempty"`
	Shard      int      `json:"shard,omitempty"` // 1-based device of a --shard-all run that ran this test
	Perf       []perf.Metrics `json:"perf,omitempty"` // `start measuring` windows of the test
	Attempts   int      `json:"attempts,omitempty"` // only when a failed test was re-run (retry_failed_tests)
	SelectorProposal *SelectorProposal `json:"selector_proposal,omitempty"` // advisory, only with --ai-heal
	Crash *jsonCrash `json:"crash,omitempty"` // only for a failed test whose app died, with --crash-evidence
	TimedOut         bool              `json:"timed_out,omitempty"`          // a failed test that ran past defaults.test_timeout
	SourceFile       string            `json:"source_file,omitempty"`        // the Dart file a generated test comes from (flutter_probe_gen)
	SourceLine       int               `json:"source_line,omitempty"`        // and its 1-based line
	TimeLimitSeconds float64           `json:"time_limit_seconds,omitempty"` // the limit the test ran under; only when the limit is set
	Steps            []ReportStep        `json:"steps,omitempty"`              // one entry per step of the (last) attempt, in start order; absent when the test ran no steps
	StepsDropped     int               `json:"steps_dropped,omitempty"`      // steps past MaxStepsPerTest that are not in "steps"
}

// JSONSchemaVersion is the version of the JSON report document. It is raised only for a change a reader of the previous
// version would misread (a field removed, renamed or changed in meaning); a new optional field does not raise it.
const JSONSchemaVersion = 1

type jsonReport struct {
	SchemaVersion int        `json:"schema_version"`
	GeneratedAt string       `json:"generated_at"`
	Metadata    *RunMetadata `json:"metadata,omitempty"`
	Properties  map[string]string `json:"properties,omitempty"` // --property entries
	TotalTests  int          `json:"total_tests"`
	Passed      int          `json:"passed"`
	Failed      int          `json:"failed"`
	Skipped     int          `json:"skipped"`
	Results     []jsonResult `json:"results"`
}

// JSONBytes renders the JSON report (the same document --format json writes) without writing it anywhere.
func (r *Reporter) JSONBytes(results []TestResult) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r.buildJSONReport(results)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (r *Reporter) writeJSON(results []TestResult) error {
	enc := json.NewEncoder(r.out)
	enc.SetIndent("", "  ")
	return enc.Encode(r.buildJSONReport(results))
}

func (r *Reporter) buildJSONReport(results []TestResult) jsonReport {
	report := jsonReport{
		SchemaVersion: JSONSchemaVersion,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Metadata:    r.metadata,
		TotalTests:  len(results),
	}
	if props := ReportProperties(r.properties); len(props) > 0 {
		report.Properties = make(map[string]string, len(props))
		for _, kv := range props {
			report.Properties[kv.Name] = kv.Value
		}
	}
	for _, res := range results {
		jr := jsonResult{
			Name:       res.TestName,
			File:       res.File,
			Passed:     res.Passed,
			Skipped:    res.Skipped,
			Duration:   float64(res.Duration.Milliseconds()),
			Row:        res.Row,
			Tags:       ReportTags(res.Tags),
			DeviceID:   res.DeviceID,
			DeviceName: res.DeviceName,
			Shard:      res.Shard,
			Perf:       res.Perf,
			SelectorProposal: res.Proposal,
			Crash:      crashJSON(res.Crash, r.outputDir),
		}
		if res.Attempts > 1 {
			jr.Attempts = res.Attempts
		}
		if res.TimeLimit > 0 {
			jr.TimeLimitSeconds = res.TimeLimit.Seconds()
		}
		jr.TimedOut = res.TimedOut
		jr.SourceFile, jr.SourceLine = res.SourceFile, res.SourceLine
		jr.Steps, jr.StepsDropped = ReportSteps(res, r.outputDir), res.StepsDropped
			// Convert artifact paths to relative paths for portability (CI/CD)
		for _, art := range res.Artifacts {
			if r.outputDir != "" && filepath.IsAbs(art) {
				if rel, err := filepath.Rel(r.outputDir, art); err == nil {
					jr.Artifacts = append(jr.Artifacts, rel)
					continue
				}
			}
			jr.Artifacts = append(jr.Artifacts, art)
		}
		jr.Frames = relFrames(res.Frames, r.outputDir)
		if res.Error != nil {
			jr.Error = res.Error.Error()
		}
		switch {
		case res.Skipped:
			report.Skipped++
		case res.Passed:
			report.Passed++
		default:
			report.Failed++
		}
		report.Results = append(report.Results, jr)
	}
	return report
}

// ---- Summary ----

// Summary returns a one-line summary string.
func Summary(results []TestResult) string {
	passed, failed, skipped := 0, 0, 0
	for _, r := range results {
		switch {
		case r.Skipped:
			skipped++
		case r.Passed:
			passed++
		default:
			failed++
		}
	}
	parts := []string{fmt.Sprintf("%d passed", passed)}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", skipped))
	}
	return strings.Join(parts, ", ")
}

// AllPassed returns true if every result passed.
func AllPassed(results []TestResult) bool {
	for _, r := range results {
		if !r.Passed && !r.Skipped {
			return false
		}
	}
	return true
}

// ---- Real-time step feedback ----

// isTTY reports whether os.Stdout is an interactive terminal. The result is
// computed once (via sync.OnceValue) and cached — no repeated syscalls.
// Returns false in CI pipes, when stdout is redirected to a file, etc.
var isTTY = sync.OnceValue(func() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
})

// printStepBeforeW writes the "→ desc" pre-step line to w.
// On a TTY the line will be overwritten by printStepAfterNW (when tickLines==0).
func printStepBeforeW(w io.Writer, _ bool, depth int, desc string) {
	if desc == "" {
		return
	}
	indent := strings.Repeat("  ", depth)
	fmt.Fprintf(w, "    %s\033[2m→\033[0m  %s\n", indent, desc)
}

// printStepAfterNW writes the ✓/✗ result line.
// On a TTY with no tick lines printed below the "→" line, it moves the cursor
// up one line and overwrites in place (clean single-line-per-step output).
// When tickLines > 0 the "→" line has scrolled above the tick lines, so we
// just append — attempting to erase N lines is more fragile than helpful.
// On non-TTY output is always appended.
func printStepAfterNW(w io.Writer, tty bool, depth int, desc string, elapsed time.Duration, err error, tickLines int) {
	if desc == "" {
		return
	}
	indent := strings.Repeat("  ", depth)
	status := "\033[32m✓\033[0m"
	if err != nil {
		status = "\033[31m✗\033[0m"
	}
	line := fmt.Sprintf("    %s%s %s \033[2m(%.1fs)\033[0m", indent, status, desc, elapsed.Seconds())
	if tty && tickLines == 0 {
		// Cursor up one line, carriage return, erase to EOL, then print result.
		fmt.Fprintf(w, "\033[1A\r\033[K%s\n", line)
	} else {
		fmt.Fprintln(w, line)
	}
}

// printStepTickW writes a ⏱ progress line showing elapsed time.
func printStepTickW(w io.Writer, depth int, desc string, elapsed time.Duration) {
	indent := strings.Repeat("  ", depth)
	fmt.Fprintf(w, "    %s\033[33m⏱\033[0m  %s... \033[2m(%ds)\033[0m\n",
		indent, desc, int(elapsed.Seconds()))
}

// printStepWarningW writes a one-time ⚠ warning when a step is near its timeout.
func printStepWarningW(w io.Writer, depth int, desc string, elapsed, timeout time.Duration) {
	indent := strings.Repeat("  ", depth)
	fmt.Fprintf(w, "    %s\033[33m⚠\033[0m  %s still running — %ds elapsed, %ds timeout\n",
		indent, desc, int(elapsed.Seconds()), int(timeout.Seconds()))
}

// printCurrentStepW writes a transient \r-overwriting status line in non-verbose
// mode. On non-TTY this is a no-op so CI output stays clean.
func printCurrentStepW(w io.Writer, tty bool, desc string) {
	if !tty || desc == "" {
		return
	}
	const maxW = 80
	label := "  \033[2m" + desc + "\033[0m"
	// Pad to maxW so previous (longer) status is fully erased.
	fmt.Fprintf(w, "\r%-*s", maxW, label)
}

// clearCurrentStepW erases the transient status line written by printCurrentStepW.
func clearCurrentStepW(w io.Writer, tty bool) {
	if !tty {
		return
	}
	fmt.Fprintf(w, "\r%*s\r", 80, "")
}

// Public wrappers — called from executor.go. Each delegates to the testable
// helper with os.Stdout and the cached isTTY result.

// PrintStepBefore prints the "→ desc" line before a step runs (verbose mode).
func PrintStepBefore(depth int, desc string) {
	printStepBeforeW(os.Stdout, isTTY(), depth, desc)
}

// PrintStepAfterN prints the ✓/✗ result line after a step finishes.
// tickLines is the number of ⏱/⚠ lines printed below the "→" line.
func PrintStepAfterN(depth int, desc string, elapsed time.Duration, err error, tickLines int) {
	printStepAfterNW(os.Stdout, isTTY(), depth, desc, elapsed, err, tickLines)
}

// PrintStepTick prints a ⏱ progress line during a long-running step.
func PrintStepTick(depth int, desc string, elapsed time.Duration) {
	printStepTickW(os.Stdout, depth, desc, elapsed)
}

// PrintStepWarning prints a one-time ⚠ warning when a step is near its timeout.
func PrintStepWarning(depth int, desc string, elapsed, timeout time.Duration) {
	printStepWarningW(os.Stdout, depth, desc, elapsed, timeout)
}

// PrintCurrentStep prints a transient \r-based status line (non-verbose, TTY only).
func PrintCurrentStep(desc string) {
	printCurrentStepW(os.Stdout, isTTY(), desc)
}

// ClearCurrentStep erases the transient status line (non-verbose, TTY only).
func ClearCurrentStep() {
	clearCurrentStepW(os.Stdout, isTTY())
}

// relFrames is frames with each path relative to outputDir when it lies under it, the way the artifacts of a report are written.
func relFrames(frames []Frame, outputDir string) []Frame {
	if len(frames) == 0 {
		return nil
	}
	out := make([]Frame, 0, len(frames))
	for _, f := range frames {
		if outputDir != "" && filepath.IsAbs(f.Path) {
			if rel, err := filepath.Rel(outputDir, f.Path); err == nil {
				f.Path = rel
			}
		}
		out = append(out, f)
	}
	return out
}
