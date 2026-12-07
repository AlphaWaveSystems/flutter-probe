package report_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/report"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// The page shows the project name of probe.yaml and what the device and the app report about themselves. None of it is markup: a name that
// holds a tag is shown as text, in `probe test --format html|html-detailed` and in every page made by the same renderer.
func TestHTMLReport_HeaderValuesAreTextNotMarkup(t *testing.T) {
	const hostile = `</title><script>alert(1)</script><img src=x onerror=alert(2)>`
	fields := map[string]func(h *report.HTMLReport){
		"project name": func(h *report.HTMLReport) { h.ProjectName = hostile },
		"device name":  func(h *report.HTMLReport) { h.Metadata.DeviceName = hostile },
		"device id":    func(h *report.HTMLReport) { h.Metadata.DeviceID = hostile },
		"os version":   func(h *report.HTMLReport) { h.Metadata.OSVersion = hostile },
		"platform":     func(h *report.HTMLReport) { h.Metadata.Platform = hostile },
		"app id":       func(h *report.HTMLReport) { h.Metadata.AppID = hostile },
		"app version":  func(h *report.HTMLReport) { h.Metadata.AppVersion = hostile },
		"language":     func(h *report.HTMLReport) { h.Metadata.Locale = hostile },
	}
	results := []runner.TestResult{{TestName: "t", File: "a.probe", Passed: true}}
	plain := func() *report.HTMLReport {
		return &report.HTMLReport{ProjectName: "Shop", Now: fixedNow, Metadata: &runner.RunMetadata{DeviceName: "Phone", DeviceID: "id-1", OSVersion: "17", Platform: "ios", AppID: "com.example.app", AppVersion: "1.0", Locale: "en"}}
	}
	var normal bytes.Buffer
	if err := plain().Render(&normal, results, nil); err != nil {
		t.Fatal(err)
	}
	for name, set := range fields {
		t.Run(name, func(t *testing.T) {
			h := plain()
			set(h)
			var buf bytes.Buffer
			if err := h.Render(&buf, results, nil); err != nil {
				t.Fatal(err)
			}
			page := buf.String()
			for _, bad := range []string{"<script>alert(1)", "<img src=x", "</title><"} {
				if strings.Contains(page, bad) {
					t.Errorf("the %s reached the page as markup: it holds %q", name, bad)
				}
			}
			for _, tag := range []string{"<script", "</script>", "<title>", "</title>", "<img"} {
				if got, want := strings.Count(page, tag), strings.Count(normal.String(), tag); got != want {
					t.Errorf("the %s changed the number of %q in the page: %d, with plain values %d", name, tag, got, want)
				}
			}
			if !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;") {
				t.Errorf("the %s is not in the page as text", name)
			}
		})
	}
}

// A value without a character of markup is written as it was before, and a name with & or a quote is shown as that name.
func TestHTMLReport_HeaderValuesKeepPlainNames(t *testing.T) {
	h := &report.HTMLReport{ProjectName: `Tom & Anna's "Shop"`, Now: fixedNow, Metadata: &runner.RunMetadata{DeviceName: "Pixel 9 Pro", DeviceID: "emulator-5554", OSVersion: "15", Platform: "android", AppID: "com.example.app", AppVersion: "2.1.0+7", Locale: "de-DE"}}
	var buf bytes.Buffer
	if err := h.Render(&buf, []runner.TestResult{{TestName: "t", Passed: true}}, nil); err != nil {
		t.Fatal(err)
	}
	page := buf.String()
	for _, must := range []string{
		"<title>Tom &amp; Anna&#39;s &#34;Shop&#34; — FlutterProbe Report</title>",
		"Device: Pixel 9 Pro (emulator-5554) · OS: 15 · Platform: android · App: com.example.app v2.1.0+7 · Language: de-DE</div>",
		"Generated Fri Dec 04 2026 09:30:00 UTC · Total duration 0s</div>",
	} {
		if !strings.Contains(page, must) {
			t.Errorf("the page lacks %q", must)
		}
	}
}

// The results and the run properties are data inside the page's script element. Whatever a test name, an error, a file name, a step, a tag or
// a property says, the script element ends once, where the page ends it.
func TestHTMLReport_DataCannotEndTheScript(t *testing.T) {
	const hostile = `</script><script>alert(1)</script><!--`
	results := []runner.TestResult{{
		TestName: hostile, File: hostile, Error: errors.New(hostile), Tags: []string{hostile}, SourceFile: hostile, SourceLine: 3,
		Artifacts: []string{hostile + ".png", hostile + ".txt"}, Frames: []runner.Frame{{Path: hostile + ".png", Note: hostile}},
		Steps: []runner.StepRecord{{Description: hostile, Status: runner.StepFailed, Error: hostile, Artifacts: []string{hostile + ".png"}}},
	}}
	for _, detailed := range []bool{false, true} {
		h := &report.HTMLReport{ProjectName: "P", Now: fixedNow, Detailed: detailed, Embed: true, Dir: t.TempDir(), Properties: map[string]string{"branch": hostile}}
		var buf bytes.Buffer
		if err := h.Render(&buf, results, nil); err != nil {
			t.Fatal(err)
		}
		page := buf.String()
		if n := strings.Count(page, "</script>"); n != 1 {
			t.Errorf("detailed=%v: the page ends a script element %d times, want 1", detailed, n)
		}
		if n := strings.Count(page, "<script"); n != 1 {
			t.Errorf("detailed=%v: the page starts a script element %d times, want 1", detailed, n)
		}
		if strings.Contains(page, "<!--") {
			t.Errorf("detailed=%v: the data opened a comment in the page", detailed)
		}
		if !strings.Contains(page, `</script>`) {
			t.Errorf("detailed=%v: the hostile text is not in the page's data", detailed)
		}
	}
}

// A link to a text file of a run is a path, never an address with a scheme or a host: a file name that looks like one ("javascript:...", a Windows drive, "//host/x")
// gets "./" in front of it, and ordinary names are encoded as paths.
func TestHTMLReport_FileLinksAreNeverAddressesWithASchemeOrAHost(t *testing.T) {
	for name, want := range map[string]string{
		"javascript:alert(1)":     "./javascript:alert%281%29",
		"JaVaScRiPt:alert(1)":     "./JaVaScRiPt:alert%281%29",
		"  javascript:alert(1)":   "./%20%20javascript:alert%281%29",
		"\tjavascript:alert(1)":   "./%09javascript:alert%281%29",
		"data:text/html,<script>": "./data:text/html,%3Cscript%3E",
		"C:\\logs\\a.txt":         "./C:%5Clogs%5Ca.txt",
		"//evil.example/x.txt":    ".///evil.example/x.txt",
		"https://evil.example/x":  "./https://evil.example/x",
		"reports/crash.txt":       "reports/crash.txt",
		"reports/a b#c?d.txt":     "reports/a%20b%23c%3Fd.txt",
		"/var/log/app.log":        "/var/log/app.log",
		"sub/dir/with:colon.txt":  "sub/dir/with:colon.txt",
		"crash.txt":               "crash.txt",
		"ünï/日本.log":              "%C3%BCn%C3%AF/%E6%97%A5%E6%9C%AC.log",
	} {
		got := report.FileHref(name)
		if got != want {
			t.Errorf("FileHref(%q) = %q, want %q", name, got, want)
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimLeft(got, " \t\r\n")), "javascript:") || strings.HasPrefix(got, "//") {
			t.Errorf("FileHref(%q) = %q is an address with a scheme or a host", name, got)
		}
	}
}

// The page carries the link of each text file next to its name, and the script uses it (it no longer builds one from the name).
func TestHTMLReport_TextFileLinksComeFromTheReportNotTheScript(t *testing.T) {
	results := []runner.TestResult{{TestName: "t", File: "a.probe", Error: errors.New("e"), Artifacts: []string{"javascript:alert(1).txt", "ok.log"}}}
	h := &report.HTMLReport{ProjectName: "P", Now: fixedNow, Dir: t.TempDir()}
	var buf bytes.Buffer
	if err := h.Render(&buf, results, nil); err != nil {
		t.Fatal(err)
	}
	page := buf.String()
	if !strings.Contains(page, `"file_hrefs":["./javascript:alert%281%29.txt","ok.log"]`) {
		t.Errorf("the page's data lacks the links: %.400q", page[strings.Index(page, "const RESULTS"):])
	}
	if strings.Contains(page, "encodeURI(f)") {
		t.Error("the script still builds a link from the name with encodeURI")
	}
}
