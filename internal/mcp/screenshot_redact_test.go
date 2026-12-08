package mcp

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// FP-322: the picture take_screenshot returns goes to the AI session that called the tool, so the capture run redacts it with the ai.redact rules
// (--redact-screenshots) and the tool returns a picture only from a run that succeeded and only the file that run says it saved.

func shotAnswer(resp *mcpResponse) (text string, isErr, hasImage bool) {
	res := resp.Result.(map[string]any)
	isErr, _ = res["isError"].(bool)
	for _, c := range res["content"].([]map[string]any) {
		if c["type"] == "image" {
			hasImage = true
		}
		if s, ok := c["text"].(string); ok {
			text += s
		}
	}
	return text, isErr, hasImage
}

func shotsDir(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	dir := filepath.Join("reports", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The tool always asks the run to redact, and what it says about the picture comes from the run's own line.
func TestTakeScreenshotAsksTheRunToRedactAndSaysSo(t *testing.T) {
	dir := shotsDir(t)
	var flags string
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		flags = f
		writePNG(t, filepath.Join(dir, "mcp_capture_7.png"), 20, 40, false)
		return "  \x1b[36m\U0001F4F7\x1b[0m  screenshot mcp_capture_7.png: the app surface only; the ai.redact regions of probe.yaml are blacked out, and the picture is the Flutter surface only\n", nil
	}}
	text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
	if !strings.Contains(flags, "--redact-screenshots") {
		t.Errorf("flags = %q, want --redact-screenshots", flags)
	}
	if isErr || !hasImage || !strings.Contains(text, "ai.redact regions of probe.yaml are blacked out") {
		t.Errorf("isErr %v, image %v, text %q", isErr, hasImage, text)
	}
}

// A run that refused to redact saved no picture; whatever else is in the folder under the name is not returned, and the answer says why.
func TestTakeScreenshotReturnsNoPictureWhenTheRedactionWasRefused(t *testing.T) {
	dir := shotsDir(t)
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		// an unredacted picture of that name is in the folder, newer than the start (a failure frame of the run, say)
		writePNG(t, filepath.Join(dir, "mcp_capture_9.png"), 20, 40, false)
		return "    take screenshot: redact screenshot: the selector \"#card\" matches 2 widgets: " + runner.RedactNotReturned + "\n", os.ErrInvalid
	}}
	text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
	if !isErr || hasImage {
		t.Fatalf("a picture came back: isErr %v, image %v, %q", isErr, hasImage, text)
	}
	if !strings.Contains(text, "ai.redact rules of probe.yaml could not be applied") || !strings.Contains(text, "matches 2 widgets") {
		t.Errorf("text = %q", text)
	}
}

// A failed run leaves a failure frame named after the test, which a client can choose as the name of its picture; the frame is not redacted, so a failed run
// never returns a picture.
func TestTakeScreenshotReturnsNoPictureFromAFailedRun(t *testing.T) {
	dir := shotsDir(t)
	name := "failure_mcp_screenshot"
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		writePNG(t, filepath.Join(dir, name+"_123.png"), 20, 40, false)
		return "test failed\n", os.ErrInvalid
	}}
	text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, name, "", "", ""))
	if !isErr || hasImage || !strings.Contains(text, "capture run failed") {
		t.Fatalf("isErr %v, image %v, %q", isErr, hasImage, text)
	}
}

// The run says which file it saved; a picture of the same name from another run in the folder is not the one returned.
func TestTakeScreenshotReturnsOnlyTheFileTheRunSaid(t *testing.T) {
	dir := shotsDir(t)
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		writePNG(t, filepath.Join(dir, "mcp_capture_5.png"), 20, 40, false)
		writePNG(t, filepath.Join(dir, "mcp_capture_6.png"), 20, 40, false) // the newest, but not the run's
		return "  \U0001F4F7  screenshot mcp_capture_5.png: the app surface only\n", nil
	}}
	text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
	if !isErr || hasImage {
		t.Fatalf("a picture came back: isErr %v, image %v, %q", isErr, hasImage, text)
	}
	// and when the file is the one it said, it is returned
	s2 := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		writePNG(t, filepath.Join(dir, "mcp_capture_8.png"), 20, 40, false)
		return "  \U0001F4F7  screenshot mcp_capture_8.png: the app surface only\n", nil
	}}
	if text, isErr, hasImage := shotAnswer(s2.takeScreenshot(2, "", "", "", "")); isErr || !hasImage || !strings.Contains(text, "mcp_capture_8.png") {
		t.Errorf("isErr %v, image %v, %q", isErr, hasImage, text)
	}
}

// The words the MCP looks for in the output of a refused run are the words the runner writes.
func TestTheRefusalTheToolLooksForIsTheRunnersOwn(t *testing.T) {
	if redactRefusal != runner.RedactNotReturned {
		t.Fatalf("redactRefusal = %q, runner says %q", redactRefusal, runner.RedactNotReturned)
	}
}

// get_report returns text. An HTML report has its pictures inside as data: URIs, from before any redaction: with ai.redact rules (or a probe.yaml that cannot
// be read) they are not returned; without rules the report is returned as it is.
func TestGetReportLeavesOutEmbeddedPicturesWhenRulesAreSet(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("reports", 0o755); err != nil {
		t.Fatal(err)
	}
	pic := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("not really a picture but long enough to be one"))
	report := "<html><img src=\"" + pic + "\"><p>failed</p><img src='" + strings.Replace(pic, "png", "jpeg", 1) + "'></html>"
	path := filepath.Join("reports", "r.html")
	if err := os.WriteFile(path, []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	get := func() string {
		text, isErr, _ := shotAnswer(s.getReport(1, path))
		if isErr {
			t.Fatalf("error: %q", text)
		}
		return text
	}
	if got := get(); got != report {
		t.Errorf("without rules the report changed: %q", got)
	}
	for name, yaml := range map[string]string{
		"rules":      "ai:\n  provider: local\n  redact:\n    - selector: \"#card\"\n",
		"unreadable": "ai: [this is not\n",
	} {
		if err := os.WriteFile("probe.yaml", []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		got := get()
		if strings.Contains(got, "base64,bm90") || strings.Count(got, embeddedPictureOmitted) != 2 || !strings.Contains(got, "<p>failed</p>") {
			t.Errorf("%s: pictures were returned or the text was cut: %q", name, got)
		}
	}
}
