// Package report generates interactive HTML test reports.
package report

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/alphawavesystems/flutter-probe/internal/perf"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// ReportMetadata is a type alias used to pass run metadata into the HTML template.
type ReportMetadata = runner.RunMetadata

// HTMLReport generates an interactive HTML dashboard from test results.
type HTMLReport struct {
	OutputPath  string
	ProjectName string
	Metadata    *ReportMetadata
	Properties  map[string]string // --property entries of the run; masked and cleaned when the page is written
	// Detailed lists the steps of every test (status, time, error, the screenshot a step made) under the test.
	Detailed bool
	// Embed writes the images of a test into the page as data: URIs, so the file can be mailed or uploaded alone. A failed test's images are always
	// embedded; the images of a passing or skipped test only with Detailed. An image over MaxEmbedImageBytes, or past MaxEmbedTotalBytes of
	// embedded data in the page, is linked by its path instead; a video is always linked.
	Embed bool
	// Dir is the directory image paths are relative to when OutputPath is empty (a page written to a stream); default: the working directory.
	Dir string
	// Now is the clock of the "generated" line; tests set it. Default: time.Now.
	Now func() time.Time
}

// Limits of an embedded page.
const (
	MaxEmbedImageBytes = 2 << 20  // one image
	MaxEmbedTotalBytes = 24 << 20 // all images of a page
)

// RenderRun is the runner.HTMLRenderer of `probe test --format html|html-detailed`: it writes the page of a run to w with the images embedded.
func RenderRun(projectName string) runner.HTMLRenderer {
	return func(w io.Writer, in runner.HTMLInput) error {
		h := &HTMLReport{ProjectName: projectName, Metadata: in.Metadata, Properties: in.Properties, Detailed: in.Detailed, Embed: true, Dir: in.OutputDir}
		return h.Render(w, in.Results, nil)
	}
}

// NewHTMLReport creates an HTMLReport.
func NewHTMLReport(outputPath, projectName string) *HTMLReport {
	return &HTMLReport{OutputPath: outputPath, ProjectName: projectName}
}

// Write renders the report to the output path.
// Artifact paths are converted to relative paths from the report's directory
// so that the HTML file and its assets remain portable together.
func (h *HTMLReport) Write(results []runner.TestResult, artifacts map[string][]string) error {
	if err := os.MkdirAll(filepath.Dir(h.OutputPath), 0755); err != nil {
		return err
	}
	f, err := os.Create(h.OutputPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return h.Render(f, results, artifacts)
}

// reportDir is the directory the page's relative paths are relative to.
func (h *HTMLReport) reportDir() string {
	dir := h.Dir
	if h.OutputPath != "" {
		dir = filepath.Dir(h.OutputPath)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	return abs
}

// embedImage returns the data: URI of the image at path (relative paths are taken from dir), or "" when it is not an image this page may embed:
// not a regular file, not a png, jpeg, gif or webp (by content, not by name), over the per-image or the page budget.
func embedImage(dir, path string, budget *int) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > MaxEmbedImageBytes || int64(*budget) < fi.Size() {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > MaxEmbedImageBytes {
		return ""
	}
	switch mt := http.DetectContentType(data); mt {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		*budget -= len(data)
		return "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	return ""
}

// Render writes the page to w.
func (h *HTMLReport) Render(w io.Writer, results []runner.TestResult, artifacts map[string][]string) error {
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	reportDir := h.reportDir()
	embedBudget := MaxEmbedTotalBytes
	// shot turns the path of an image or video into what the page shows: a data: URI when embedding is on and allowed for this test, else the path
	// relative to the page.
	shot := func(p string, embed bool) string {
		if embed {
			if uri := embedImage(reportDir, p, &embedBudget); uri != "" {
				return uri
			}
		}
		return p
	}

	// Build JSON data for charts
	passed, failed, skipped := 0, 0, 0
	var totalDur time.Duration
	type resultJSON struct {
		Name         string         `json:"name"`
		File         string         `json:"file"`
		Passed       bool           `json:"passed"`
		Skipped      bool           `json:"skipped"`
		DurMs        int64          `json:"dur_ms"`
		Error        string         `json:"error,omitempty"`
		Crash        string         `json:"crash,omitempty"`      // why the app died, one line (--crash-evidence)
		Files        []string       `json:"files,omitempty"`      // text artifacts (crash text, device log), shown as links
		FileHrefs    []string       `json:"file_hrefs,omitempty"` // the link of each of Files (fileHref), in the same order
		Shots        []string       `json:"shots,omitempty"`
		FrameNotes   []string       `json:"frame_notes,omitempty"` // where each frame came from: the device screen, or the app surface only and what that leaves out (FP-278)
		Tags         []string       `json:"tags,omitempty"`
		Perf         []perf.Metrics `json:"perf,omitempty"`
		TimedOut     bool           `json:"timed_out,omitempty"`          // the test ran past its limit
		Source       string         `json:"source,omitempty"`             // file:line of the Dart annotation a generated test comes from
		TimeLimit    float64        `json:"time_limit_seconds,omitempty"` // the limit it ran under, only when set
		Steps        []stepJSON     `json:"steps,omitempty"`              // html-detailed only
		StepsDropped int            `json:"steps_dropped,omitempty"`
	}
	var rows []resultJSON
	for _, r := range results {
		embed := h.Embed && (h.Detailed || (!r.Passed && !r.Skipped))
		totalDur += r.Duration
		switch {
		case r.Skipped:
			skipped++
		case r.Passed:
			passed++
		default:
			failed++
		}
		rj := resultJSON{
			Name:    r.TestName,
			File:    r.File,
			Passed:  r.Passed,
			Skipped: r.Skipped,
			DurMs:   r.Duration.Milliseconds(),
			Perf:    r.Perf,
			Tags:    runner.ReportTags(r.Tags),
		}
		if r.Error != nil {
			rj.Error = r.Error.Error()
		}
		if r.Crash != nil {
			rj.Crash = r.Crash.Line()
		}
		rj.TimedOut = r.TimedOut
		rj.Source = r.SourceRef()
		if r.TimeLimit > 0 {
			rj.TimeLimit = r.TimeLimit.Seconds()
		}
		// Convert absolute artifact paths to relative paths from the report directory
		arts := artifacts[r.TestName]
		if artifacts == nil {
			arts = r.Artifacts // a run's own results carry their artifacts
		}
		for _, art := range arts {
			shown := art
			if filepath.IsAbs(art) {
				if rel, err := filepath.Rel(reportDir, art); err == nil {
					shown = rel
				}
			}
			if ext := strings.ToLower(filepath.Ext(art)); ext == ".txt" || ext == ".log" {
				rj.Files = append(rj.Files, shown) // text is a link, not an image
				rj.FileHrefs = append(rj.FileHrefs, fileHref(shown))
			} else {
				rj.Shots = append(rj.Shots, shot(shown, embed))
			}
		}
		for _, f := range r.Frames {
			rj.FrameNotes = append(rj.FrameNotes, FrameLine(f))
		}
		if h.Detailed {
			rj.StepsDropped = r.StepsDropped
			for _, st := range runner.ReportSteps(r, reportDir) {
				sj := stepJSON{Index: st.Index, Line: st.Line, Depth: st.Depth, Description: st.Description, Status: st.Status, DurMs: st.DurationMs, Error: st.Error}
				for _, a := range st.Artifacts {
					sj.Shots = append(sj.Shots, shot(a, embed))
				}
				rj.Steps = append(rj.Steps, sj)
			}
		}
		rows = append(rows, rj)
	}

	resultsJSON, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	// The run properties go to the page as data too; json.Marshal escapes <, > and & so the value cannot close the script.
	type propJSON struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	props := []propJSON{}
	for _, kv := range runner.ReportProperties(h.Properties) {
		props = append(props, propJSON{kv.Name, kv.Value})
	}
	propsJSON, err := json.Marshal(props)
	if err != nil {
		return err
	}

	// Build metadata display strings
	metaDevice, metaPlatform, metaOS, metaApp, metaLocale, metaBrowser := "", "", "", "", "", ""
	if h.Metadata != nil {
		m := h.Metadata
		if m.DeviceName != "" {
			metaDevice = m.DeviceName
			if m.DeviceID != "" && m.DeviceID != m.DeviceName {
				metaDevice += " (" + m.DeviceID + ")"
			}
		} else if m.DeviceID != "" {
			metaDevice = m.DeviceID
		}
		metaPlatform = m.Platform
		metaLocale = m.Locale
		metaOS = m.OSVersion
		metaBrowser = m.Browser
		if m.AppID != "" {
			metaApp = m.AppID
			if m.AppVersion != "" {
				metaApp += " v" + m.AppVersion
			}
		}
	}

	data := struct {
		ProjectName  string
		GeneratedAt  string
		TotalDur     string
		Passed       int
		Failed       int
		Skipped      int
		Total        int
		ResultsJSON  string
		PropsJSON    string
		Detailed     bool
		MetaDevice   string
		MetaLocale   string
		MetaPlatform string
		MetaOS       string
		MetaBrowser  string
		MetaApp      string
	}{
		ProjectName:  h.ProjectName,
		GeneratedAt:  now().Format("Mon Jan 02 2006 15:04:05 MST"),
		TotalDur:     totalDur.Round(time.Millisecond).String(),
		Passed:       passed,
		Failed:       failed,
		Skipped:      skipped,
		Total:        len(results),
		ResultsJSON:  string(resultsJSON),
		PropsJSON:    string(propsJSON),
		Detailed:     h.Detailed,
		MetaDevice:   metaDevice,
		MetaLocale:   metaLocale,
		MetaPlatform: metaPlatform,
		MetaOS:       metaOS,
		MetaBrowser:  metaBrowser,
		MetaApp:      metaApp,
	}

	// The page is a text/template: nothing is escaped unless the template says so. Every string the page shows from the run (the project name of
	// probe.yaml, the device's name and id, the OS, the platform, the app id and version, the language) goes through `escape`; the two data values go in as
	// JSON, in which json.Marshal writes <, > and & as \u003c, \u003e and \u0026, so neither can end the script element; the rest are numbers and a bool.
	tmpl, err := template.New("report").Funcs(template.FuncMap{
		"escape":  html.EscapeString,
		"join":    strings.Join,
		"sprintf": fmt.Sprintf,
	}).Parse(reportTemplate)
	if err != nil {
		return err
	}

	return tmpl.Execute(w, data)
}

// stepJSON is one step of a test in the page's data (html-detailed).
type stepJSON struct {
	Index       int      `json:"index"`
	Line        int      `json:"line,omitempty"`
	Depth       int      `json:"depth,omitempty"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	DurMs       float64  `json:"dur_ms"`
	Error       string   `json:"error,omitempty"`
	Shots       []string `json:"shots,omitempty"`
}

// Open opens the HTML report in the default browser.
func (h *HTMLReport) Open() error {
	var cmd *exec.Cmd
	switch {
	case commandExists("xdg-open"):
		cmd = exec.Command("xdg-open", h.OutputPath)
	case commandExists("open"):
		cmd = exec.Command("open", h.OutputPath)
	default:
		fmt.Printf("Open %s in your browser\n", h.OutputPath)
		return nil
	}
	return cmd.Start()
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

const reportTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{escape .ProjectName}} — FlutterProbe Report</title>
<style>
*{box-sizing:border-box;margin:0;padding:0}
body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;background:#0f0f0f;color:#e0e0e0;min-height:100vh}
header{background:linear-gradient(135deg,#1a1a2e,#0f0f1e);padding:32px 40px;border-bottom:1px solid #1e1e3e}
.header-top{display:flex;align-items:center;gap:12px;margin-bottom:8px}
.logo{font-size:22px;font-weight:800;color:#7c6af7}
.project{font-size:16px;color:#aaa}
.meta{font-size:13px;color:#555;margin-top:4px}
.summary{display:grid;grid-template-columns:repeat(4,1fr);gap:16px;padding:24px 40px;background:#111;border-bottom:1px solid #1a1a1a}
.stat{background:#181828;border:1px solid #222;border-radius:10px;padding:16px 20px;text-align:center}
.stat .num{font-size:36px;font-weight:800;line-height:1}
.stat .lbl{font-size:12px;color:#666;margin-top:4px;text-transform:uppercase;letter-spacing:.5px}
.pass .num{color:#4caf81}.fail .num{color:#f44}.skip .num{color:#888}.dur .num{color:#7c6af7;font-size:28px}
.container{max-width:1200px;margin:0 auto;padding:32px 40px}
.filter-bar{display:flex;gap:8px;margin-bottom:24px;align-items:center}
.filter-btn{background:#1a1a1a;border:1px solid #333;color:#aaa;padding:6px 16px;border-radius:20px;cursor:pointer;font-size:13px;transition:.15s}
.filter-btn:hover,.filter-btn.active{background:#2a1a4e;border-color:#7c6af7;color:#7c6af7}
.search{flex:1;background:#1a1a1a;border:1px solid #333;color:#e0e0e0;padding:7px 14px;border-radius:20px;font-size:13px;outline:none}
.search:focus{border-color:#7c6af7}
.test-card{background:#161616;border:1px solid #222;border-radius:8px;margin-bottom:8px;overflow:hidden;transition:.15s}
.test-card:hover{border-color:#333}
.test-header{display:flex;align-items:center;padding:12px 16px;cursor:pointer;gap:12px}
.status-dot{width:8px;height:8px;border-radius:50%;flex-shrink:0}
.pass-dot{background:#4caf81}.fail-dot{background:#f44}.skip-dot{background:#888}
.test-name{flex:1;font-size:14px;font-weight:500}
.test-file{font-size:12px;color:#555;font-family:monospace}
.test-dur{font-size:12px;color:#555;font-family:monospace;min-width:60px;text-align:right}
.test-detail{padding:0 16px 14px;display:none;border-top:1px solid #1a1a1a;margin-top:0}
.test-detail.open{display:block}
.error-msg{background:#1a0808;border:1px solid #3a1818;border-radius:6px;padding:12px;font-family:monospace;font-size:13px;color:#f88;margin-top:10px;white-space:pre-wrap}
.shots{display:flex;gap:8px;margin-top:10px;flex-wrap:wrap}
.tags{margin-left:8px}.tag{display:inline-block;font-size:11px;padding:1px 8px;margin-right:4px;border-radius:10px;background:#2a2f3a;color:#9db4d6}.tag.timeout{background:#3d2a10;color:#f0b35a}
#run-props{margin:0 0 12px;font-size:12px;color:#888}.prop{display:inline-block;margin-right:14px}
.shots img{max-height:160px;border-radius:6px;border:1px solid #333}
.frame-note{font-size:12px;color:#999;margin-top:4px}
.shots video{max-height:160px;border-radius:6px;border:1px solid #333}
.steps{width:100%;border-collapse:collapse;margin-top:12px;font-size:13px}
.steps td{padding:4px 8px;border-top:1px solid #2a2a2a;vertical-align:top}
.steps .st-n{color:#666;width:32px;text-align:right}
.steps .st-t{color:#888;white-space:nowrap;text-align:right;width:70px}
.steps .st-passed .st-s{color:#4ade80}
.steps .st-failed .st-s{color:#f87171}
.steps .st-skipped .st-s,.steps .st-interrupted .st-s{color:#fbbf24}
.steps .st-e{color:#f87171;font-size:12px;margin-top:2px;white-space:pre-wrap;word-break:break-word}
.steps img{max-height:120px;border-radius:4px;border:1px solid #333;margin-top:4px;margin-right:6px}
.perf{margin-top:10px;border:1px solid #2a2a2a;border-radius:6px;padding:10px 12px;font-size:13px}
.perf h4{margin:0 0 6px;font-size:13px;color:#9ad}
.perf table{border-collapse:collapse;width:100%}
.perf td{padding:2px 12px 2px 0;font-family:monospace;color:#bbb}
.perf td:first-child{color:#777;width:200px}
.bar{height:4px;background:#1a1a1a;border-radius:2px;margin-bottom:32px;overflow:hidden}
.bar-pass{height:100%;background:#4caf81;transition:width .5s}
.empty{text-align:center;color:#444;padding:60px;font-size:16px}
</style>
</head>
<body>
<header>
  <div class="header-top">
    <span class="logo">⬡ FlutterProbe</span>
    <span class="project">/ {{escape .ProjectName}}</span>
  </div>
  <div class="meta">Generated {{escape .GeneratedAt}} · Total duration {{escape .TotalDur}}</div>
{{if or .MetaDevice .MetaOS .MetaApp .MetaBrowser}}  <div class="meta" style="margin-top:4px">{{if .MetaDevice}}Device: {{escape .MetaDevice}}{{end}}{{if .MetaOS}} · OS: {{escape .MetaOS}}{{end}}{{if .MetaBrowser}} · Browser: {{escape .MetaBrowser}}{{end}}{{if .MetaPlatform}} · Platform: {{escape .MetaPlatform}}{{end}}{{if .MetaApp}} · App: {{escape .MetaApp}}{{end}}{{if .MetaLocale}} · Language: {{escape .MetaLocale}}{{end}}</div>
{{end}}</header>

<div class="summary">
  <div class="stat pass"><div class="num">{{.Passed}}</div><div class="lbl">Passed</div></div>
  <div class="stat fail"><div class="num">{{.Failed}}</div><div class="lbl">Failed</div></div>
  <div class="stat skip"><div class="num">{{.Skipped}}</div><div class="lbl">Skipped</div></div>
  <div class="stat dur"><div class="num">{{escape .TotalDur}}</div><div class="lbl">Total Time</div></div>
</div>

<div class="container">
  <div class="bar">
    <div class="bar-pass" id="bar-pass"></div>
  </div>

  <div class="filter-bar">
    <button class="filter-btn active" onclick="filter('all',this)">All ({{.Total}})</button>
    <button class="filter-btn" onclick="filter('pass',this)">Passed ({{.Passed}})</button>
    <button class="filter-btn" onclick="filter('fail',this)">Failed ({{.Failed}})</button>
    <button class="filter-btn" onclick="filter('skip',this)">Skipped ({{.Skipped}})</button>
    <input class="search" id="search" placeholder="Search tests..." oninput="search(this.value)">
  </div>

  <div id="run-props"></div>
  <div id="test-list"></div>
</div>

<script>
const RESULTS = {{.ResultsJSON}};
const PROPS = {{.PropsJSON}};
const DETAILED = {{.Detailed}};
let currentFilter = 'all';

function render(results) {
  const list = document.getElementById('test-list');
  if (!results.length) {
    list.innerHTML = '<div class="empty">No tests match</div>';
    return;
  }
  list.innerHTML = results.map((r, i) => {
    const cls = r.skipped ? 'skip' : r.passed ? 'pass' : 'fail';
    const dot = cls + '-dot';
    const shots = (r.shots||[]).map(s => {
      const src = s;
      const ext = s.split('.').pop().toLowerCase();
      if (ext === 'mp4' || ext === 'webm' || ext === 'mov') {
        return '<video controls src="'+escHtml(src)+'" loading="lazy"></video>';
      }
      return '<img src="'+escHtml(src)+'" loading="lazy">';
    }).join('');
    const src = r.source && !r.passed ? '<div class="error-msg">at '+escHtml(r.source)+'</div>' : '';
    const err = r.error ? '<div class="error-msg">'+escHtml(r.error)+'</div>'+src : '';
    const crashHtml = r.crash && !r.passed ? '<div class="error-msg">'+escHtml(r.crash)+'</div>' : '';
    const filesHtml = (r.files||[]).map((f, i) => '<div class="error-msg"><a href="'+escHtml((r.file_hrefs||[])[i]||'')+'">'+escHtml(f)+'</a></div>').join('');
    const frameNotesHtml = (r.frame_notes||[]).map(n => '<div class="frame-note">'+escHtml(n)+'</div>').join('');
    const shotsHtml = shots ? '<div class="shots">'+shots+'</div>'+frameNotesHtml : '';
    const stepsHtml = (DETAILED && (r.steps||[]).length) ? renderSteps(r) : '';
    const perfHtml = (r.perf||[]).map(m => {
      const rows = [
        ['Memory (peak / growth)', m.mem_peak_mb.toFixed(1)+' MB / '+(m.mem_growth_mb>=0?'+':'')+m.mem_growth_mb.toFixed(1)+' MB'],
        m.cpu_available ? ['CPU (avg / peak)', m.cpu_avg_pct.toFixed(0)+'% / '+m.cpu_peak_pct.toFixed(0)+'%'] : null,
        m.frames ? ['Frames', m.frames+' ('+m.slow_frame_pct.toFixed(1)+'% slow, p95 '+m.frame_p95_ms.toFixed(1)+' ms, max '+m.frame_max_ms.toFixed(0)+' ms)'] : null,
        m.requests ? ['Network', m.requests+' requests, '+m.data_kb.toFixed(0)+' KB, slowest '+m.slowest_request_ms+' ms'] : null,
        ['Duration', m.duration_ms+' ms'],
      ].filter(Boolean).map(x => '<tr><td>'+x[0]+'</td><td>'+escHtml(x[1])+'</td></tr>').join('');
      return '<div class="perf"><h4>Performance: '+escHtml(m.name||'measurement')+'</h4><table>'+rows+'</table></div>';
    }).join('');
    return '<div class="test-card '+cls+'" data-name="'+escHtml(r.name)+'" data-status="'+cls+'">' +
      '<div class="test-header" onclick="toggle('+i+')">' +
        '<span class="status-dot '+dot+'"></span>' +
        '<span class="test-name">'+escHtml(r.name)+'</span>' +
        (r.timed_out ? '<span class="tag timeout">timed out after '+r.time_limit_seconds+'s</span>' : '') +
        '<span class="tags" id="tags-'+i+'"></span>' +
        '<span class="test-file">'+escHtml(r.file)+'</span>' +
        '<span class="test-dur">'+r.dur_ms+'ms</span>' +
      '</div>' +
      '<div class="test-detail" id="detail-'+i+'">' +
        (err||crashHtml||filesHtml||shotsHtml||perfHtml||stepsHtml ? err+crashHtml+stepsHtml+filesHtml+perfHtml+shotsHtml : '<div style="color:#555;font-size:13px;padding-top:8px">No additional details</div>') +
      '</div>' +
    '</div>';
  }).join('');

  // Tags are filled as text nodes, never as markup
  results.forEach((r, i) => {
    const holder = document.getElementById('tags-'+i);
    (r.tags||[]).forEach(t => {
      const chip = document.createElement('span');
      chip.className = 'tag';
      chip.textContent = t;
      holder.appendChild(chip);
    });
  });

  // Pass bar
  const pct = RESULTS.length ? (RESULTS.filter(r=>r.passed).length / RESULTS.length * 100) : 0;
  document.getElementById('bar-pass').style.width = pct + '%';
}

// The step list of a test (html-detailed). Every text is escaped; the status is one of a fixed set, but is escaped as well.
function renderSteps(r) {
  const rows = r.steps.map(s => {
    const imgs = (s.shots||[]).map(u => '<img src="'+escHtml(u)+'" loading="lazy">').join('');
    const err = s.error ? '<div class="st-e">'+escHtml(s.error)+'</div>' : '';
    return '<tr class="st-'+escHtml(s.status)+'">' +
      '<td class="st-n">'+s.index+'</td>' +
      '<td class="st-s">'+escHtml(s.status)+'</td>' +
      '<td style="padding-left:'+(8+14*(s.depth||0))+'px">'+escHtml(s.description)+(s.line ? ' <span style="color:#666">(line '+s.line+')</span>' : '')+err+imgs+'</td>' +
      '<td class="st-t">'+s.dur_ms+' ms</td></tr>';
  }).join('');
  const more = r.steps_dropped ? '<div class="st-e">'+r.steps_dropped+' more steps are not listed</div>' : '';
  return '<table class="steps">'+rows+'</table>'+more;
}

function renderProps() {
  const holder = document.getElementById('run-props');
  PROPS.forEach(p => {
    const item = document.createElement('span');
    item.className = 'prop';
    const k = document.createElement('b');
    k.textContent = p.name;
    const v = document.createElement('span');
    v.textContent = ' ' + p.value;
    item.appendChild(k);
    item.appendChild(v);
    holder.appendChild(item);
  });
}
renderProps();

function toggle(i) {
  const el = document.getElementById('detail-'+i);
  el.classList.toggle('open');
}

function filter(type, btn) {
  currentFilter = type;
  document.querySelectorAll('.filter-btn').forEach(b => b.classList.remove('active'));
  btn.classList.add('active');
  applyFilters();
}

function search(q) {
  applyFilters(q);
}

function applyFilters(q) {
  q = q || document.getElementById('search').value.toLowerCase();
  let filtered = RESULTS;
  if (currentFilter === 'pass') filtered = filtered.filter(r => r.passed && !r.skipped);
  if (currentFilter === 'fail') filtered = filtered.filter(r => !r.passed && !r.skipped);
  if (currentFilter === 'skip') filtered = filtered.filter(r => r.skipped);
  if (q) filtered = filtered.filter(r => r.name.toLowerCase().includes(q) || r.file.toLowerCase().includes(q));
  render(filtered);
}

function escHtml(s) {
  return (s||'').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

render(RESULTS);
</script>
</body>
</html>
`

// FrameLine is one line for a frame in a report: the file name and where the picture came from. A picture of the app surface only says so, and why when a
// note has it (a keyboard that is up is not in it). The folder is left out: the line is shown beside the picture.
func FrameLine(f runner.Frame) string {
	name := filepath.Base(f.Path)
	if f.Source == runner.ShotSourceBrowser {
		return name + ": the browser page (the whole window of the headless Chrome the run used)"
	}
	if f.Source == runner.ShotSourceDevice {
		return name + ": the device's whole screen (keyboard, status bar and system dialogs are in it)"
	}
	if f.Note != "" {
		return name + ": the app surface only: " + f.Note
	}
	return name + ": the app surface only (the keyboard, the status bar and system dialogs are not in it)"
}

// fileHref is the address a report's link to a text file of a run gets: the path, percent-encoded, as a relative or an absolute path and never as an address with a
// scheme or a host. A name that starts like one (`javascript:alert(1)`, `C:\\logs\\a.txt`, `//host/share`) gets "./" in front of it, so a click goes to a file, not
// to a script or another server. (The page used encodeURI, which leaves the scheme of such a name in place.)
func fileHref(name string) string {
	p := (&url.URL{Path: name}).EscapedPath()
	first, _, _ := strings.Cut(p, "/")
	if strings.HasPrefix(p, "//") || strings.Contains(first, ":") {
		return "./" + p
	}
	return p
}
