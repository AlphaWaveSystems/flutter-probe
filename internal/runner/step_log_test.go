package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func ev(status StepStatus, desc string, depth int, d time.Duration, err error) StepEvent {
	return StepEvent{Description: desc, Status: status, Depth: depth, Duration: d, Error: err, Line: depth + 1}
}

func TestStepLog_OrderNestingAndArtifacts(t *testing.T) {
	var l stepLog
	var arts []string
	l.observe(ev(StepStarted, "run recipe", 0, 0, nil), arts)
	l.observe(ev(StepStarted, "take screenshot", 1, 0, nil), arts)
	arts = append(arts, "/device/shot1.png")
	l.observe(ev(StepPassed, "take screenshot", 1, 30*time.Millisecond, nil), arts)
	l.observe(ev(StepStarted, "tap \"Buy\"", 1, 0, nil), arts)
	l.observe(ev(StepFailed, "tap \"Buy\"", 1, 5*time.Millisecond, errors.New("not found")), arts)
	l.observe(ev(StepFailed, "run recipe", 0, 40*time.Millisecond, errors.New("not found")), arts)
	l.observe(ev(StepStarted, "see \"Home\"", 0, 0, nil), arts) // never ended: the attempt stopped

	steps, dropped := l.snapshot()
	if dropped != 0 || len(steps) != 4 {
		t.Fatalf("steps=%d dropped=%d", len(steps), dropped)
	}
	want := []struct {
		desc   string
		depth  int
		status StepStatus
		arts   int
	}{
		{"run recipe", 0, StepFailed, 1}, // a block's list includes its inner steps'
		{"take screenshot", 1, StepPassed, 1},
		{"tap \"Buy\"", 1, StepFailed, 0},
		{"see \"Home\"", 0, StepInterrupted, 0},
	}
	for i, w := range want {
		s := steps[i]
		if s.Description != w.desc || s.Depth != w.depth || s.Status != w.status || len(s.Artifacts) != w.arts {
			t.Errorf("step %d = %+v, want %+v", i, s, w)
		}
	}
	if steps[2].Error != "not found" || steps[1].Duration != 30*time.Millisecond {
		t.Errorf("error/duration lost: %+v", steps)
	}
}

func TestStepLog_CapCountsTheRest(t *testing.T) {
	var l stepLog
	for i := 0; i < MaxStepsPerTest+7; i++ {
		l.observe(ev(StepStarted, "step", 0, 0, nil), nil)
		l.observe(ev(StepPassed, "step", 0, time.Millisecond, nil), nil)
	}
	steps, dropped := l.snapshot()
	if len(steps) != MaxStepsPerTest || dropped != 7 {
		t.Fatalf("kept %d dropped %d", len(steps), dropped)
	}
	// An end event of a dropped step must not touch the kept ones.
	if steps[MaxStepsPerTest-1].Status != StepPassed {
		t.Errorf("last kept step = %+v", steps[MaxStepsPerTest-1])
	}
}

func TestStepLog_LongTextIsCut(t *testing.T) {
	var l stepLog
	long := strings.Repeat("é", maxStepTextRunes+50)
	l.observe(ev(StepStarted, long, 0, 0, nil), nil)
	l.observe(ev(StepFailed, long, 0, 0, errors.New(long)), nil)
	s, _ := l.snapshot()
	if n := len([]rune(s[0].Description)); n != maxStepTextRunes+3 {
		t.Errorf("description runes = %d", n)
	}
	if n := len([]rune(s[0].Error)); n != maxStepTextRunes+3 {
		t.Errorf("error runes = %d", n)
	}
}

func TestReportSteps_ArtifactsAreOnlyTheKeptOnes(t *testing.T) {
	dir := t.TempDir()
	kept := filepath.Join(dir, "shots", "a.png")
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{kept},
		Steps: []StepRecord{
			{Description: "take screenshot", Status: StepPassed, Artifacts: []string{"/data/local/tmp/a.png", "/data/local/tmp/refused.png"}},
			{Description: "tap\nx", Status: StepFailed, Error: "boom\tbad", Duration: 1500 * time.Microsecond},
		},
	}
	got := ReportSteps(res, dir)
	if len(got) != 2 || got[0].Index != 1 || got[1].Index != 2 {
		t.Fatalf("steps = %+v", got)
	}
	if !reflect.DeepEqual(got[0].Artifacts, []string{filepath.Join("shots", "a.png")}) {
		t.Errorf("artifacts = %v, want only the kept file, relative to the report dir", got[0].Artifacts)
	}
	if got[1].Description != "tap x" || got[1].Error != "boom bad" || got[1].DurationMs != 1.5 {
		t.Errorf("text not cleaned: %+v", got[1])
	}
	if ReportSteps(TestResult{}, dir) != nil {
		t.Error("a test with no steps must give no list")
	}
}

// Two kept files of one name in different folders: a step that names one of them (by the path the test lists) shows that file, not the other. A step that names a
// path the test does not list, by a file name that two kept files share, shows neither; by a file name only one kept file has, it still shows that file (the on-device
// path of a file the run pulled).
// A result with no record of what was pulled (a cloud run, a report file read back, a result Studio loaded) is matched by file name, and only when one kept
// file has that name.
func TestReportSteps_WithNoRecordTwoKeptFilesOfOneNameAreNotMixedUp(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a", "shot.png"), filepath.Join(dir, "b", "shot.png")
	only := filepath.Join(dir, "c", "only.png")
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{a, b, only},
		Steps: []StepRecord{
			{Description: "first", Status: StepPassed, Artifacts: []string{a}},
			{Description: "second", Status: StepPassed, Artifacts: []string{b}},
			{Description: "device path of an ambiguous name", Status: StepPassed, Artifacts: []string{"/data/local/tmp/shot.png"}},
			{Description: "device path of a name one file has", Status: StepPassed, Artifacts: []string{"/data/local/tmp/only.png"}},
		},
	}
	got := ReportSteps(res, dir)
	want := [][]string{{filepath.Join("a", "shot.png")}, {filepath.Join("b", "shot.png")}, nil, {filepath.Join("c", "only.png")}}
	for i, w := range want {
		if !reflect.DeepEqual(got[i].Artifacts, w) {
			t.Errorf("step %d artifacts = %v, want %v", i+1, got[i].Artifacts, w)
		}
	}
}

// The same file listed twice is one file, not two of one name: a device path of that name is that file.
func TestReportSteps_TheSameFileListedTwiceIsNotAmbiguous(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "out", "shot.png")
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{shot, shot},
		Steps:     []StepRecord{{Description: "shot", Status: StepPassed, Artifacts: []string{"/data/local/tmp/shot.png"}}},
	}
	got := ReportSteps(res, dir)
	if want := []string{filepath.Join("out", "shot.png")}; !reflect.DeepEqual(got[0].Artifacts, want) {
		t.Errorf("step artifacts = %v, want %v", got[0].Artifacts, want)
	}
}

// With the record of what was pulled, a step whose own file was not kept shows nothing, even when a kept file has the same name.
func TestReportSteps_AStepWhoseFileWasNotPulledShowsNothing(t *testing.T) {
	dir := t.TempDir()
	kept := filepath.Join(dir, "out", "shot.png")
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{kept},
		Pulled:    map[string]string{"/data/local/tmp/a/shot.png": kept},
		Steps: []StepRecord{
			{Description: "pulled", Status: StepPassed, Artifacts: []string{"/data/local/tmp/a/shot.png"}},
			{Description: "not pulled", Status: StepPassed, Artifacts: []string{"/data/local/tmp/b/shot.png"}},
		},
	}
	got := ReportSteps(res, dir)
	if want := []string{filepath.Join("out", "shot.png")}; !reflect.DeepEqual(got[0].Artifacts, want) {
		t.Errorf("step 1 artifacts = %v, want %v", got[0].Artifacts, want)
	}
	if len(got[1].Artifacts) != 0 {
		t.Errorf("step 2 shows %v: its file was not pulled", got[1].Artifacts)
	}
}

// With the record, two pulled files of one name are told apart by the path each step recorded.
func TestReportSteps_PulledFilesOfOneNameEachStepShowsItsOwn(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a", "shot.png"), filepath.Join(dir, "b", "shot.png")
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{a, b},
		Pulled:    map[string]string{"/data/local/tmp/a/shot.png": a, "/data/local/tmp/b/shot.png": b},
		Steps: []StepRecord{
			{Description: "first", Status: StepPassed, Artifacts: []string{"/data/local/tmp/a/shot.png"}},
			{Description: "second", Status: StepPassed, Artifacts: []string{"/data/local/tmp/b/shot.png"}},
		},
	}
	got := ReportSteps(res, dir)
	for i, w := range []string{filepath.Join("a", "shot.png"), filepath.Join("b", "shot.png")} {
		if want := []string{w}; !reflect.DeepEqual(got[i].Artifacts, want) {
			t.Errorf("step %d artifacts = %v, want %v", i+1, got[i].Artifacts, want)
		}
	}
}

// A path a step recorded that is itself one of the test's kept paths (a crash file, a video kept where it was, a cloud screenshot) is that file, record or not.
func TestReportSteps_APathOfTheListIsThatFileWhateverTheRecordSays(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "videos", "run.mp4")
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{video},
		Pulled:    map[string]string{},
		Steps:     []StepRecord{{Description: "record", Status: StepPassed, Artifacts: []string{video}}},
	}
	if got, want := ReportSteps(res, dir)[0].Artifacts, []string{filepath.Join("videos", "run.mp4")}; !reflect.DeepEqual(got, want) {
		t.Errorf("step artifacts = %v, want %v", got, want)
	}
}

// An empty record is a record: nothing was copied, so a device path shows nothing even though a kept file has its name. Only no record at all
// (nil) falls back to the name.
func TestReportSteps_AnEmptyRecordIsNotNoRecord(t *testing.T) {
	dir := t.TempDir()
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{filepath.Join(dir, "out", "shot.png")},
		Pulled:    map[string]string{},
		Steps:     []StepRecord{{Description: "shot", Status: StepPassed, Artifacts: []string{"/data/local/tmp/shot.png"}}},
	}
	if got := ReportSteps(res, dir); len(got[0].Artifacts) != 0 {
		t.Errorf("step shows %v: nothing was copied", got[0].Artifacts)
	}
	res.Pulled = nil
	if got, want := ReportSteps(res, dir)[0].Artifacts, []string{filepath.Join("out", "shot.png")}; !reflect.DeepEqual(got, want) {
		t.Errorf("with no record the step artifacts = %v, want %v", got, want)
	}
}

// The record is never serialized, whatever encoder a caller points at a result.
func TestTestResult_PulledIsNeverSerialized(t *testing.T) {
	res := TestResult{TestName: "t", Pulled: map[string]string{"/data/local/tmp/shot.png": "/reports/screenshots/shot.png"}}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"Pulled", "/data/local/tmp/shot.png", "/reports/screenshots/shot.png"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("the JSON of a result contains %q: %s", bad, b)
		}
	}
}

// An entry of the record whose copy is not in the test's list is not shown (the list is what the report keeps).
func TestReportSteps_ARecordedCopyThatIsNotKeptIsNotShown(t *testing.T) {
	dir := t.TempDir()
	res := TestResult{
		TestName:  "t",
		Artifacts: []string{filepath.Join(dir, "out", "other.png")},
		Pulled:    map[string]string{"/data/local/tmp/shot.png": filepath.Join(dir, "out", "shot.png")},
		Steps:     []StepRecord{{Description: "shot", Status: StepPassed, Artifacts: []string{"/data/local/tmp/shot.png"}}},
	}
	if got := ReportSteps(res, dir); len(got[0].Artifacts) != 0 {
		t.Errorf("step shows %v: its copy is not in the test's list", got[0].Artifacts)
	}
}

func TestParseFormat(t *testing.T) {
	for _, c := range []struct {
		in      string
		want    Format
		wantErr bool
	}{
		{"terminal", FormatTerminal, false}, {"junit", FormatJUnit, false}, {"json", FormatJSON, false},
		{"html", FormatHTML, false}, {"html-detailed", FormatHTMLDetailed, false},
		{"HTML", "", true}, {"", "", true}, {"xml", "", true},
	} {
		got, err := ParseFormat(c.in)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("ParseFormat(%q) = %q, %v", c.in, got, err)
		}
	}
	if FormatTerminal.IsStructured() || !FormatHTML.IsStructured() || !FormatJSON.IsStructured() {
		t.Error("IsStructured")
	}
}

func TestReporter_HTMLUsesTheRenderer(t *testing.T) {
	for _, c := range []struct {
		f        Format
		detailed bool
	}{{FormatHTML, false}, {FormatHTMLDetailed, true}} {
		var buf bytes.Buffer
		r := NewReporter(c.f, &buf, false)
		r.SetMetadata(RunMetadata{DeviceName: "Pixel"})
		r.SetProperties(map[string]string{"k": "v"})
		var got HTMLInput
		r.SetHTMLRenderer(func(w io.Writer, in HTMLInput) error { got = in; _, err := io.WriteString(w, "<html>"); return err })
		if err := r.Report([]TestResult{{TestName: "a", Passed: true}}); err != nil {
			t.Fatal(err)
		}
		if buf.String() != "<html>" || got.Detailed != c.detailed || len(got.Results) != 1 || got.Metadata.DeviceName != "Pixel" || got.Properties["k"] != "v" {
			t.Errorf("%s: out=%q in=%+v", c.f, buf.String(), got)
		}
	}
	if err := NewReporter(FormatHTML, io.Discard, false).Report(nil); err == nil {
		t.Error("an HTML report with no renderer must say so, not write nothing")
	}
}

func TestJSONReport_StepsAreAdditiveAndBackwardCompatible(t *testing.T) {
	dir := t.TempDir()
	r := NewReporter(FormatJSON, io.Discard, false)
	r.outputDir = dir
	shot := filepath.Join(dir, "fail.png")
	raw, err := r.JSONBytes([]TestResult{
		{TestName: "ok", File: "a.probe", Passed: true, Row: -1},
		{
			TestName: "bad", File: "a.probe", Row: -1, Error: errors.New("x"), Artifacts: []string{shot}, StepsDropped: 3,
			Steps: []StepRecord{
				{Line: 4, Description: "tap \"Go\"", Status: StepFailed, Duration: 12 * time.Millisecond, Error: "x", Artifacts: []string{"/dev/fail.png"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A reader written before the step list existed still reads the document.
	var old struct {
		TotalTests int `json:"total_tests"`
		Results    []struct {
			Name      string   `json:"name"`
			Error     string   `json:"error"`
			Artifacts []string `json:"artifacts"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.TotalTests != 2 || old.Results[1].Error != "x" {
		t.Fatalf("old reader: %v %+v", err, old)
	}
	var doc struct {
		SchemaVersion int `json:"schema_version"`
		Results       []map[string]json.RawMessage
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != JSONSchemaVersion {
		t.Errorf("schema_version = %d", doc.SchemaVersion)
	}
	if _, has := doc.Results[0]["steps"]; has {
		t.Error("a test with no steps must not write a steps key")
	}
	var steps []ReportStep
	if err := json.Unmarshal(doc.Results[1]["steps"], &steps); err != nil || len(steps) != 1 {
		t.Fatalf("steps: %v %s", err, doc.Results[1]["steps"])
	}
	s := steps[0]
	if s.Index != 1 || s.Line != 4 || s.Status != "failed" || s.DurationMs != 12 || s.Error != "x" || !reflect.DeepEqual(s.Artifacts, []string{"fail.png"}) {
		t.Errorf("step = %+v", s)
	}
	if string(doc.Results[1]["steps_dropped"]) != "3" {
		t.Errorf("steps_dropped = %s", doc.Results[1]["steps_dropped"])
	}
}

// The JSON schema is documented on the Reports page. This test keeps the page and the writer in step: every key the JSON
// report can write (read off the struct tags, so a new field cannot be added without a row in the table) is named there.
func TestJSONSchemaIsDocumented(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "..", "website", "src", "content", "docs", "ci-cd", "reports.md"))
	if err != nil {
		t.Skipf("docs page not readable: %v", err)
	}
	doc := string(page)
	keys := map[string]bool{}
	for _, typ := range []reflect.Type{reflect.TypeOf(jsonReport{}), reflect.TypeOf(jsonResult{}), reflect.TypeOf(ReportStep{}), reflect.TypeOf(RunMetadata{}), reflect.TypeOf(jsonCrash{})} {
		for i := 0; i < typ.NumField(); i++ {
			if tag := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]; tag != "" && tag != "-" {
				keys[tag] = true
			}
		}
	}
	var missing []string
	for k := range keys {
		if !strings.Contains(doc, "`"+k+"`") {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("website/src/content/docs/ci-cd/reports.md does not document these JSON report keys (write each as `key` in the schema tables): %v", missing)
	}
}

func TestJUnit_TestSuiteName(t *testing.T) {
	results := []TestResult{
		{TestName: "a", File: "tests/one.probe", Passed: true, Row: -1, Duration: time.Second},
		{TestName: "b", File: "tests/two.probe", Row: -1, Error: errors.New("assert"), Duration: 2 * time.Second},
	}
	render := func(o JUnitOptions) (string, junitSuites) {
		var buf bytes.Buffer
		r := NewReporter(FormatJUnit, &buf, false)
		r.SetJUnitOptions(o)
		if err := r.Report(results); err != nil {
			t.Fatal(err)
		}
		var out junitSuites
		if err := xml.Unmarshal(buf.Bytes(), &out); err != nil {
			t.Fatalf("not xml: %v\n%s", err, buf.String())
		}
		return buf.String(), out
	}

	// Default: one suite per file, no name on the root. The report is what it was.
	text, def := render(JUnitOptions{})
	if len(def.Suites) != 2 || def.Name != "" || strings.Contains(text, "<testsuites name") {
		t.Errorf("default changed: %s", text)
	}

	// With a name: one suite of that name, the files stay on the testcases.
	text, named := render(JUnitOptions{SuiteName: "  Nightly smoke\n"})
	if named.Name != "Nightly smoke" || len(named.Suites) != 1 {
		t.Fatalf("named suites: %s", text)
	}
	s := named.Suites[0]
	if s.Name != "Nightly smoke" || s.Tests != 2 || s.Failures != 1 || s.File != "" {
		t.Errorf("suite = %+v", s)
	}
	if s.Time != "3.000" || named.Time != "3.000" || named.Tests != 2 {
		t.Errorf("totals: suite %s root %s tests %d", s.Time, named.Time, named.Tests)
	}
	if s.Cases[0].Classname != "tests/one.probe" || s.Cases[1].File != "tests/two.probe" {
		t.Errorf("testcases lost their file: %+v", s.Cases)
	}

	// The name is bounded and cleaned like other report text.
	long := strings.Repeat("n", MaxSuiteNameRunes+40)
	if _, o := render(JUnitOptions{SuiteName: long}); len([]rune(o.Name)) != MaxSuiteNameRunes {
		t.Errorf("name length = %d", len([]rune(o.Name)))
	}
	// A name of only blanks is no name.
	if _, o := render(JUnitOptions{SuiteName: " \t "}); o.Name != "" || len(o.Suites) != 2 {
		t.Errorf("blank name: %+v", o)
	}
	// A name that tries to close the attribute stays text.
	text, _ = render(JUnitOptions{SuiteName: `x" injected="1`})
	if strings.Contains(text, `injected="1"`) {
		t.Errorf("attribute injection: %s", text)
	}
}

// A real attempt records its steps: the passing one, then the failing one with its error, in the order they ran, and the
// result reaches the JSON report with them.
func TestRunSingleAttempt_RecordsTheSteps(t *testing.T) {
	cfg := &config.Config{}
	r := New(cfg, &httpFake{}, nil, RunOptions{Timeout: 200_000_000})
	prog, err := parser.ParseFile("test \"t\"\n  see exactly 0 requests \"/never\"\n  see exactly 5 requests \"/never\"\n")
	if err != nil {
		t.Fatal(err)
	}
	res := r.runSingleTest(context.Background(), prog, prog.Tests[0], "x.probe", nil, -1)
	if res.Passed || len(res.Steps) != 2 {
		t.Fatalf("passed=%v steps=%+v", res.Passed, res.Steps)
	}
	if res.Steps[0].Status != StepPassed || res.Steps[1].Status != StepFailed || res.Steps[1].Error == "" {
		t.Errorf("steps = %+v", res.Steps)
	}
	if res.Steps[0].Line != 2 || res.Steps[1].Line != 3 {
		t.Errorf("lines = %d, %d", res.Steps[0].Line, res.Steps[1].Line)
	}
	raw, err := NewReporter(FormatJSON, io.Discard, false).JSONBytes([]TestResult{res})
	if err != nil || !strings.Contains(string(raw), `"status": "failed"`) {
		t.Errorf("the step list did not reach the JSON report: %v\n%s", err, raw)
	}
}
