package mcp

import (
	"encoding/base64"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// FP-322: every tool that returns the text of a file goes through fileTextForAI. A picture inside the text (a data: URI, which the HTML report writes for its
// screenshots, taken before any redaction) is left out, and a file that is a picture is refused, when ai.redact rules apply to the project or when it
// is not known whether they do. With no rules in any config file of the project the text is returned as it always was.

// picURI is a data: URI of a picture, as the HTML report writes one.
func picURI(mime string) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString([]byte("not really a picture but long enough to be one, card 4111 1111 1111 1111"))
}

const picMarker = "bm90IHJlYWxseSBhIHBpY3R1cmU" // the start of the base64 of the text inside picURI

func htmlWithPictures() string {
	return "<html><img src=\"" + picURI("image/png") + "\"><p>failed</p><img src='" + picURI("image/jpeg") + "'></html>"
}

// guardCases are the states of the project's config files and what they do to the guard: the files to write, and whether pictures are kept out.
var guardCases = []struct {
	name  string
	files map[string]string
	on    bool
}{
	{"no config file", nil, false},
	{"probe.yaml without rules", map[string]string{"probe.yaml": "ai:\n  provider: local\n"}, false},
	{"rules in probe.yaml", map[string]string{"probe.yaml": rulesYAML}, true},
	{"an unreadable probe.yaml", map[string]string{"probe.yaml": "ai: [this is not\n"}, true},
	{"rules only in probe.ios.yaml", map[string]string{"probe.yaml": "ai:\n  provider: local\n", "probe.ios.yaml": rulesYAML}, true},
	{"rules only in probe.android.yaml", map[string]string{"probe.android.yaml": rulesYAML}, true},
	{"an unreadable probe.ios.yaml", map[string]string{"probe.ios.yaml": "ai: [this is not\n"}, true},
	{"platform files without rules", map[string]string{"probe.ios.yaml": "ai:\n  provider: local\n", "probe.android.yaml": "ai:\n  provider: local\n"}, false},
}

func writeGuardCase(t *testing.T, files map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("reports", 0o755); err != nil {
		t.Fatal(err)
	}
	for f, y := range files {
		writeConfig(t, f, y)
	}
}

// read_test returns any file; an HTML report with pictures in it comes back without them when rules apply, and as it is when they do not.
func TestReadTestLeavesOutEmbeddedPictures(t *testing.T) {
	for _, c := range guardCases {
		t.Run(c.name, func(t *testing.T) {
			writeGuardCase(t, c.files)
			report := htmlWithPictures()
			path := filepath.Join("reports", "report.html")
			if err := os.WriteFile(path, []byte(report), 0o644); err != nil {
				t.Fatal(err)
			}
			text, isErr, _ := shotAnswer((&Server{}).readTest(1, path))
			if isErr {
				t.Fatalf("error: %q", text)
			}
			if !c.on {
				if text != report {
					t.Errorf("without rules the file changed: %q", text)
				}
				return
			}
			if strings.Contains(text, picMarker) || strings.Count(text, embeddedPictureOmitted) != 2 || !strings.Contains(text, "<p>failed</p>") {
				t.Errorf("a picture was returned or the text was cut: %q", text)
			}
		})
	}
}

// A file that is a picture is refused, by its name and by what is in it, when rules apply; with no rules it is returned as it always was.
func TestReadTestRefusesAPictureFile(t *testing.T) {
	for _, c := range guardCases {
		t.Run(c.name, func(t *testing.T) {
			writeGuardCase(t, c.files)
			writePNG(t, filepath.Join("reports", "failure_x.png"), 20, 40, false)
			raw, err := os.ReadFile(filepath.Join("reports", "failure_x.png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join("reports", "frame.dat"), raw, 0o644); err != nil { // a picture under another name
				t.Fatal(err)
			}
			for _, name := range []string{"failure_x.png", "FAILURE.PNG", "frame.dat"} {
				p := filepath.Join("reports", name)
				if name == "FAILURE.PNG" {
					if err := os.WriteFile(p, []byte("not a png at all"), 0o644); err != nil { // by its name alone
						t.Fatal(err)
					}
				}
				text, isErr, _ := shotAnswer((&Server{}).readTest(1, p))
				if c.on {
					if !isErr || !strings.Contains(text, "is a picture") || !strings.Contains(text, "not returned to the AI session") || strings.Contains(text, "\x89PNG") {
						t.Errorf("%s: isErr %v, %q", name, isErr, text)
					}
				} else if isErr || text == "" {
					t.Errorf("%s: without rules the file is returned as before: isErr %v, %q", name, isErr, text)
				}
			}
		})
	}
}

// get_report with a path returns an HTML report or a JSON report; a JSON report names the config file its run used, and that file counts too.
func TestGetReportLeavesOutEmbeddedPicturesWhenRulesApply(t *testing.T) {
	for _, c := range guardCases {
		t.Run(c.name, func(t *testing.T) {
			writeGuardCase(t, c.files)
			report := htmlWithPictures()
			path := filepath.Join("reports", "r.html")
			if err := os.WriteFile(path, []byte(report), 0o644); err != nil {
				t.Fatal(err)
			}
			text, isErr, _ := shotAnswer((&Server{}).getReport(1, path))
			if isErr {
				t.Fatalf("error: %q", text)
			}
			if !c.on && text != report {
				t.Errorf("without rules the report changed: %q", text)
			}
			if c.on && (strings.Contains(text, picMarker) || strings.Count(text, embeddedPictureOmitted) != 2 || !strings.Contains(text, "<p>failed</p>")) {
				t.Errorf("a picture was returned or the text was cut: %q", text)
			}
		})
	}
}

// get_report without a path takes the newest JSON report. Its metadata names the config file the run used (--config), taken from there: rules in that file
// count, a file that is not there or cannot be read counts, and a report that names no file is judged by the config files of the folder.
func TestGetReportTakesTheConfigFileTheReportNames(t *testing.T) {
	jsonWith := func(cfg string) string {
		meta := ""
		if cfg != "" {
			meta = `"metadata":{"config_file":"` + cfg + `"},`
		}
		return `{` + meta + `"results":[{"name":"t","screenshot":"` + picURI("image/png") + `"}]}`
	}
	for _, c := range []struct {
		name   string
		files  map[string]string
		report string
		on     bool
	}{
		{"names a file with rules in a folder", map[string]string{"ci/rules.yaml": rulesYAML}, jsonWith("ci/rules.yaml"), true},
		{"names a file with rules by its full path", map[string]string{"ci/rules.yaml": rulesYAML}, "ABS", true},
		{"names a file that is not there", nil, jsonWith("ci/gone.yaml"), true},
		{"names a file that cannot be read", map[string]string{"ci/bad.yaml": "ai: [this is not\n"}, jsonWith("ci/bad.yaml"), true},
		{"names a file without rules, and the folder has none", map[string]string{"ci/plain.yaml": "ai:\n  provider: local\n"}, jsonWith("ci/plain.yaml"), false},
		{"names probe.yaml, which has none", map[string]string{"probe.yaml": "ai:\n  provider: local\n"}, jsonWith("probe.yaml"), false},
		{"names a file without rules, and probe.yaml has rules", map[string]string{"ci/plain.yaml": "ai:\n  provider: local\n", "probe.yaml": rulesYAML}, jsonWith("ci/plain.yaml"), true},
		{"names no file, and the folder has rules in a platform file", map[string]string{"probe.ios.yaml": rulesYAML}, jsonWith(""), true},
		{"names no file, and the folder has no rules", nil, jsonWith(""), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			writeGuardCase(t, nil)
			for f, y := range c.files {
				if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
					t.Fatal(err)
				}
				writeConfig(t, f, y)
			}
			report := c.report
			if report == "ABS" {
				abs, _ := filepath.Abs("ci/rules.yaml")
				report = jsonWith(abs)
			}
			if err := os.WriteFile(filepath.Join("reports", "r.json"), []byte(report), 0o644); err != nil {
				t.Fatal(err)
			}
			text, isErr, _ := shotAnswer((&Server{}).getReport(1, ""))
			if isErr {
				t.Fatalf("error: %q", text)
			}
			if c.on && (strings.Contains(text, picMarker) || !strings.Contains(text, embeddedPictureOmitted)) {
				t.Errorf("a picture was returned: %q", text)
			}
			if !c.on && text != report {
				t.Errorf("without rules the report changed: %q", text)
			}
		})
	}
}

// A report names its config file, and a name is not trusted: a file that is not a regular file, or is large, is not read and counts as unreadable.
func TestGetReportDoesNotReadWhatAReportNamesUnlessItIsAConfigFile(t *testing.T) {
	writeGuardCase(t, nil)
	if err := os.MkdirAll("ci/dir.yaml", 0o755); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("# padding\n", maxConfigBytes/8)
	writeConfig(t, "ci/big.yaml", big)
	for _, named := range []string{"ci/dir.yaml", "ci/big.yaml"} {
		report := `{"metadata":{"config_file":"` + named + `"},"shot":"` + picURI("image/png") + `"}`
		if err := os.WriteFile(filepath.Join("reports", "r.json"), []byte(report), 0o644); err != nil {
			t.Fatal(err)
		}
		text, _, _ := shotAnswer((&Server{}).getReport(1, ""))
		if strings.Contains(text, picMarker) {
			t.Errorf("%s: a picture was returned", named)
		}
	}
}

// The data: URIs that are left out are those of every form a report or a client's file may hold a picture in: any image type, upper case, wrapped over
// lines, written with \n escapes in JSON, and percent-encoded; text around them is kept.
func TestEmbeddedPicturesAreLeftOutInEveryForm(t *testing.T) {
	writeGuardCase(t, map[string]string{"probe.yaml": rulesYAML})
	b64 := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("picture bytes ", 40)))
	wrapped := b64[:60] + "\n" + b64[60:120] + "\r\n" + b64[120:]
	for name, in := range map[string]string{
		"png":                `<img src="data:image/png;base64,` + b64 + `">`,
		"svg with a charset": `<img src="data:image/svg+xml;charset=utf-8;base64,` + b64 + `">`,
		"upper case":         `<img src="DATA:IMAGE/PNG;BASE64,` + b64 + `">`,
		"wrapped over lines": `<img src="data:image/png;base64,` + wrapped + `">`,
		"escaped in JSON":    `{"shot":"data:image/png;base64,` + strings.Replace(wrapped, "\n", `\n`, -1) + `"}`,
		"percent-encoded":    `<img src="data:image/png,%89PNG%0D%0A%1A%0A%00%00">`,
		"in a css url":       `a{background:url(data:image/webp;base64,` + b64 + `)}`,
		"url-safe base64":    `<img src="data:image/png;base64,` + strings.NewReplacer("+", "-", "/", "_").Replace(b64) + `">`,
	} {
		out, err := fileTextForAI("x.html", []byte("before "+in+" after"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out, "before ") || !strings.HasSuffix(out, " after") || !strings.Contains(out, embeddedPictureOmitted) {
			t.Errorf("%s: %q", name, out)
		}
		for _, leak := range []string{b64[:40], b64[100:140], "%89PNG", "picture bytes"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s: part of the picture is left: %q", name, out)
			}
		}
	}
	// text that merely mentions a data URI of another kind is not touched
	if out, _ := fileTextForAI("x.txt", []byte("see data:text/plain;base64,aGVsbG8= and data:image is a prefix")); !strings.Contains(out, "aGVsbG8=") {
		t.Errorf("a text data URI was changed: %q", out)
	}
}

// record returns the file the CLI wrote, and the output path is the client's: a file that was there already (an HTML report, a PNG) goes through the same
// function. The probe binary is not on the PATH, so the file is the pre-existing one.
func TestRecordReturnsTheFileThroughTheSharedFunction(t *testing.T) {
	for _, c := range guardCases {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			if err := os.MkdirAll("reports", 0o755); err != nil {
				t.Fatal(err)
			}
			for f, y := range c.files {
				writeConfig(t, f, y)
			}
			report := htmlWithPictures()
			html := filepath.Join("reports", "r.html")
			if err := os.WriteFile(html, []byte(report), 0o644); err != nil {
				t.Fatal(err)
			}
			text, _, _ := shotAnswer((&Server{}).record(1, html, "", "1s", false))
			if c.on && (strings.Contains(text, picMarker) || strings.Count(text, embeddedPictureOmitted) != 2) {
				t.Errorf("a picture was returned: %q", text)
			}
			if !c.on && !strings.Contains(text, report) {
				t.Errorf("without rules the file changed: %q", text)
			}
			png := filepath.Join("reports", "frame.png")
			writePNG(t, png, 20, 40, false)
			text, isErr, _ := shotAnswer((&Server{}).record(2, png, "", "1s", false))
			if c.on && (!isErr || !strings.Contains(text, "is a picture")) {
				t.Errorf("a PNG as the output: isErr %v, %q", isErr, text)
			}
			if !c.on && isErr {
				t.Errorf("without rules a file is returned as before: %q", text)
			}
		})
	}
}

// Every read of a file in this package is one of those in the table below, with the reason it is not a tool that returns file text to the AI session. A new
// read fails this test until it goes through fileTextForAI or is put in the table with its reason; the tools that do return file text must call
// fileTextForAI.
func TestEveryToolThatReturnsFileTextUsesTheSharedFunction(t *testing.T) {
	notFileText := map[string]string{
		"annotation_tools.go:listAnnotatedTests": "reads pubspec.yaml and .dart files for counts of annotations; no file content is returned",
		"annotation_tools.go:generatorMissing":   "reads pubspec.yaml for a dependency; no file content is returned",
		"annotation_tools.go:checkGenerated":     "parses .probe files and returns whether they parse",
		"contract_tools.go:readRecording":        "reads recorded HTTP exchanges (JSON of requests and responses, redacted by netredact), which are not screenshots",
		"http.go:ServeHTTP":                      "the request body of the MCP endpoint itself",
		"screenshot.go:findMCPScreenshot":        "opens the picture take_screenshot returns, which the capture run redacted (screenshotPlan, takeScreenshot)",
		"screenshot.go:readAtMost":               "reads that picture, bounded",
		"studio.go:loadStudioDiscovery":          "the file Studio writes to say where its automation interface is",
		"studio.go:studioCall":                   "the answer of Studio's automation interface (studio_screenshot is redacted by Studio; studio_read_file reads only .probe files)",
		"screenshot_open_unix.go:openNoBlock":    "opens the picture file that take_screenshot checked",
		"screenshot_open_windows.go:openNoBlock": "opens the picture file that take_screenshot checked",
	}
	returnsFileText := map[string]bool{"readTest": false, "getReport": false, "record": false}
	fset := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	var found []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			reads, shared := false, false
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fn := call.Fun.(type) {
				case *ast.SelectorExpr:
					switch fn.Sel.Name {
					case "ReadFile", "Open", "OpenFile", "ReadAll", "ReadDir":
						reads = true
					}
				case *ast.Ident:
					if fn.Name == "fileTextForAI" {
						shared = true
					}
				}
				return true
			})
			if _, tracked := returnsFileText[fd.Name.Name]; tracked && shared {
				returnsFileText[fd.Name.Name] = true
			}
			if reads && !shared {
				found = append(found, f+":"+fd.Name.Name)
			}
		}
	}
	sort.Strings(found)
	for _, k := range found {
		if _, ok := notFileText[k]; !ok {
			t.Errorf("%s reads a file and does not call fileTextForAI: if it returns the text to the AI session it must, and otherwise it goes in the table with the reason", k)
		}
	}
	for fn, ok := range returnsFileText {
		if !ok {
			t.Errorf("%s returns the text of a file and does not call fileTextForAI", fn)
		}
	}
}
