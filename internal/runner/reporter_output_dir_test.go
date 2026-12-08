package runner

import (
	"bytes"
	"io"
	"testing"
)

// SetOutputDir is how a caller that writes a report to a stream says which folder the report's relative image paths are read from: the HTML
// renderer gets that folder. Without the call it gets none, and the renderer reads from the working directory.
func TestReporterSetOutputDirReachesTheHTMLRenderer(t *testing.T) {
	for _, format := range []Format{FormatHTML, FormatHTMLDetailed} {
		for _, dir := range []string{"", t.TempDir()} {
			var got HTMLInput
			calls := 0
			var buf bytes.Buffer
			r := NewReporter(format, &buf, false)
			r.SetHTMLRenderer(func(w io.Writer, in HTMLInput) error { got = in; calls++; _, err := io.WriteString(w, "<html>"); return err })
			if dir != "" {
				r.SetOutputDir(dir)
			}
			if err := r.Report([]TestResult{{TestName: "t", Passed: true}}); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || got.OutputDir != dir {
				t.Errorf("%s: the renderer was called %d times with OutputDir %q, want once with %q", format, calls, got.OutputDir, dir)
			}
			if got.Detailed != (format == FormatHTMLDetailed) {
				t.Errorf("%s: Detailed = %v", format, got.Detailed)
			}
		}
	}
}
