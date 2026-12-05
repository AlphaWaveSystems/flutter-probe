package report

import (
	"fmt"
	htmltemplate "html/template"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/ai"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// AnalysisOptions describes the page of `probe test --analyze`.
type AnalysisOptions struct {
	ProjectName string
	// Dir is the directory relative image paths are taken from; default: the working directory.
	Dir string
	// Now is the clock of the "generated" line; tests set it. Default: time.Now.
	Now func() time.Time
}

// AnalysisCounts is what an AI review found over a run, for the one-line summary in the terminal.
type AnalysisCounts struct {
	Tests    int // passing tests that have a review
	Screens  int // screens the model reviewed
	Findings int
	Errors   int // screens that could not be reviewed
}

// CountAnalysis totals the AI review of the passing tests in results.
func CountAnalysis(results []runner.TestResult) AnalysisCounts {
	var c AnalysisCounts
	for _, r := range results {
		if len(r.Analysis) == 0 {
			continue
		}
		c.Tests++
		for _, s := range r.Analysis {
			if s.Err != "" {
				c.Errors++
				continue
			}
			c.Screens++
			c.Findings += len(s.Findings)
		}
	}
	return c
}

type analysisScreenView struct {
	Label    string
	Image    htmltemplate.URL // a data: URI the report built from the image's own bytes (embedImage checks the content type), or empty
	Findings []analysisFindingView
	Err      string
}

type analysisFindingView struct {
	Category string
	Text     string
}

type analysisTestView struct {
	Name, File string
	Screens    []analysisScreenView
	Issues     int
}

type analysisPage struct {
	Project   string
	Generated string
	Counts    AnalysisCounts
	Tests     []analysisTestView
	ByKind    map[string]int
}

// RenderAnalysis writes the self-contained HTML page of the AI review of a run's passing tests: for each test, the screens
// the model looked at (embedded, as the model saw them: redacted per ai.redact) and what it found, grouped by spelling,
// layout and UI. The page links nothing external and every model text is HTML-escaped.
func RenderAnalysis(w io.Writer, results []runner.TestResult, opts AnalysisOptions) error {
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	budget := MaxEmbedTotalBytes
	page := analysisPage{
		Project:   opts.ProjectName,
		Generated: now().Format("2006-01-02 15:04:05"),
		Counts:    CountAnalysis(results),
		ByKind:    map[string]int{},
	}
	for _, r := range results {
		if len(r.Analysis) == 0 {
			continue
		}
		tv := analysisTestView{Name: r.TestName, File: r.File}
		for _, s := range r.Analysis {
			sv := analysisScreenView{Label: s.Label, Err: s.Err}
			if s.Image != "" {
				sv.Image = htmltemplate.URL(embedImage(dir, s.Image, &budget))
			}
			for _, f := range s.Findings {
				sv.Findings = append(sv.Findings, analysisFindingView{Category: f.Category, Text: f.Text})
				page.ByKind[f.Category]++
				tv.Issues++
			}
			tv.Screens = append(tv.Screens, sv)
		}
		page.Tests = append(page.Tests, tv)
	}
	return analysisTemplate.Execute(w, page)
}

// WriteAnalysis writes the page to path, creating its directory. The file is created exclusively readable by the owner: it
// holds screenshots of the app.
func WriteAnalysis(path string, results []runner.TestResult, opts AnalysisOptions) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := RenderAnalysis(f, results, opts); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// AnalysisCategoryLabel is the heading a category is shown under.
func AnalysisCategoryLabel(c string) string {
	switch c {
	case ai.CategorySpelling:
		return "Spelling"
	case ai.CategoryLayout:
		return "Layout"
	}
	return "UI"
}

var analysisTemplate = htmltemplate.Must(htmltemplate.New("analysis").Funcs(htmltemplate.FuncMap{
	"label": AnalysisCategoryLabel,
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	},
}).Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>AI review - {{if .Project}}{{.Project}}{{else}}FlutterProbe{{end}}</title>
<style>
:root{--bg:#fff;--fg:#1b1f24;--muted:#5b6672;--card:#f6f8fa;--line:#d8dee4;--bad:#b42318;--warn:#9a6700;--ok:#1a7f37}
@media (prefers-color-scheme: dark){:root{--bg:#0f1318;--fg:#e6edf3;--muted:#9aa6b2;--card:#171c23;--line:#2d343d;--bad:#ff7b72;--warn:#e3b341;--ok:#56d364}}
body{margin:0;padding:24px 16px;background:var(--bg);color:var(--fg);font:15px/1.5 system-ui,-apple-system,Segoe UI,sans-serif}
main{max-width:980px;margin:0 auto}
h1{font-size:22px;margin:0 0 4px}h2{font-size:17px;margin:28px 0 8px}
.muted{color:var(--muted)}
.cards{display:flex;flex-wrap:wrap;gap:12px;margin:16px 0}
.card{background:var(--card);border:1px solid var(--line);border-radius:8px;padding:10px 14px;min-width:120px}
.card b{display:block;font-size:22px}
.screen{display:flex;flex-wrap:wrap;gap:16px;background:var(--card);border:1px solid var(--line);border-radius:8px;padding:12px;margin:10px 0}
.screen img{max-width:220px;max-height:440px;border:1px solid var(--line);border-radius:6px;background:#fff}
.body{flex:1;min-width:240px}
ul{margin:6px 0 0;padding-left:20px}
.tag{display:inline-block;font-size:12px;font-weight:600;border-radius:10px;padding:0 8px;margin-right:6px;border:1px solid currentColor}
.spelling{color:var(--bad)}.layout{color:var(--warn)}.ui{color:var(--warn)}
.clean{color:var(--ok)}
.err{color:var(--bad)}
.note{font-size:13px;margin-top:28px}
</style>
</head>
<body>
<main>
<h1>AI review of passing tests</h1>
<div class="muted">{{if .Project}}{{.Project}} - {{end}}generated {{.Generated}}</div>
<div class="cards">
<div class="card"><b>{{.Counts.Tests}}</b>tests reviewed</div>
<div class="card"><b>{{.Counts.Screens}}</b>screens</div>
<div class="card"><b>{{.Counts.Findings}}</b>findings</div>
<div class="card"><b>{{index .ByKind "spelling"}}</b>spelling</div>
<div class="card"><b>{{index .ByKind "layout"}}</b>layout</div>
<div class="card"><b>{{index .ByKind "ui"}}</b>UI</div>
{{if .Counts.Errors}}<div class="card"><b class="err">{{.Counts.Errors}}</b>not reviewed</div>{{end}}
</div>
{{if not .Tests}}<p class="muted">No passing test was reviewed.</p>{{end}}
{{range .Tests}}
<h2>{{.Name}} <span class="muted">({{plural .Issues "finding" "findings"}})</span></h2>
{{if .File}}<div class="muted">{{.File}}</div>{{end}}
{{range .Screens}}
<div class="screen">
{{if .Image}}<img src="{{.Image}}" alt="Screenshot: {{.Label}}">{{end}}
<div class="body">
<strong>{{.Label}}</strong>
{{if .Err}}<p class="err">Not reviewed: {{.Err}}</p>
{{else if .Findings}}<ul>{{range .Findings}}<li><span class="tag {{.Category}}">{{label .Category}}</span>{{.Text}}</li>{{end}}</ul>
{{else}}<p class="clean">No spelling, layout or UI problem found.</p>{{end}}
</div>
</div>
{{end}}
{{end}}
<p class="note muted">Advisory only: a model reviewed these screenshots and can be wrong or miss problems. It never changes a test result. Screenshots were sent only to the model endpoint configured in probe.yaml, with the ai.redact regions blacked out; the images shown here are the ones the model saw.</p>
</main>
</body>
</html>
`))
