package mcp

import (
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

const rulesYAML = "ai:\n  provider: local\n  redact:\n    - selector: \"#card\"\n"

// writeConfig writes a config file in the working directory.
func writeConfig(t *testing.T, name, yaml string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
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

// With ai.redact rules in probe.yaml the tool asks the run to redact, and what it says about the picture comes from the run's own line.
func TestTakeScreenshotAsksTheRunToRedactAndSaysSo(t *testing.T) {
	dir := shotsDir(t)
	writeConfig(t, "probe.yaml", rulesYAML)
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
	writeConfig(t, "probe.yaml", rulesYAML)
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		// an unredacted picture of that name is in the folder, newer than the start (a failure frame of the run, say)
		writePNG(t, filepath.Join(dir, "mcp_capture_9.png"), 20, 40, false)
		return "    take screenshot: redact screenshot: the selector \"#card\" matches 2 widgets: " + runner.RedactNotReturned + "\n", os.ErrInvalid
	}}
	text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
	if !isErr || hasImage {
		t.Fatalf("a picture came back: isErr %v, image %v, %q", isErr, hasImage, text)
	}
	if !strings.Contains(text, "could not redact the picture") || !strings.Contains(text, "matches 2 widgets") {
		t.Errorf("text = %q", text)
	}
}

// A failed run leaves a failure frame named after the test, which a client can choose as the name of its picture; the frame is not redacted, so a failed run
// never returns a picture.
func TestTakeScreenshotReturnsNoPictureFromAFailedRun(t *testing.T) {
	dir := shotsDir(t)
	writeConfig(t, "probe.yaml", rulesYAML)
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
	writeConfig(t, "probe.yaml", rulesYAML)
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

// With no ai.redact rules in any config file of the folder the run is started as it was before FP-322: no flag, so an older probe binary (which does not know
// --redact-screenshots) takes the picture, and a run that prints no camera line (an older probe) returns the newest file as it always did.
func TestTakeScreenshotWithNoRulesRunsAsBefore(t *testing.T) {
	dir := shotsDir(t)
	for name, yaml := range map[string]string{"no config file": "", "a config file without rules": "ai:\n  provider: local\n"} {
		os.Remove("probe.yaml")
		if yaml != "" {
			writeConfig(t, "probe.yaml", yaml)
		}
		var flags string
		s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
			flags = f
			writePNG(t, filepath.Join(dir, "mcp_capture_3.png"), 20, 40, false)
			return "ok\n", nil // an older probe: no camera line
		}}
		text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
		if flags != "" || isErr || !hasImage {
			t.Errorf("%s: flags %q, isErr %v, image %v, %q", name, flags, isErr, hasImage, text)
		}
	}
}

// A run that was asked to redact must say which file it saved, and a missing line is no picture (a run that did not redact, such as an older probe that
// ignored the flag, would have left an unredacted file under the name).
func TestTakeScreenshotThatAskedForRedactionNeedsTheLineOfTheRun(t *testing.T) {
	dir := shotsDir(t)
	writeConfig(t, "probe.yaml", rulesYAML)
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		writePNG(t, filepath.Join(dir, "mcp_capture_4.png"), 20, 40, false)
		return "ok\n", nil
	}}
	text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
	if !isErr || hasImage || !strings.Contains(text, "Screenshot not found") {
		t.Errorf("a picture came back without the run's line: isErr %v, image %v, %q", isErr, hasImage, text)
	}
}

// An unreadable probe.yaml turns redaction on: the run is the one that fails, and no picture comes back that it did not say it saved.
func TestTakeScreenshotWithAnUnreadableConfigAsksForRedaction(t *testing.T) {
	dir := shotsDir(t)
	writeConfig(t, "probe.yaml", "ai: [this is not\n")
	var flags string
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
		flags = f
		writePNG(t, filepath.Join(dir, "mcp_capture_4.png"), 20, 40, false)
		return "reading probe.yaml: parse error\n", os.ErrInvalid
	}}
	text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
	if !strings.Contains(flags, "--redact-screenshots") || !isErr || hasImage {
		t.Errorf("flags %q, isErr %v, image %v, %q", flags, isErr, hasImage, text)
	}
}

// The capture run reads probe.yaml and nothing else (take_screenshot passes no --config, and probe uses probe.<platform>.yaml only when it is given --config):
// rules, or a file that cannot be read, in another config file of the folder are rules the run would not apply, so no run is started and no picture is taken.
func TestTakeScreenshotWithRulesOnlyInAnotherConfigFileIsRefusedBeforeTheRun(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"rules in probe.ios.yaml":       {"probe.ios.yaml": rulesYAML},
		"rules in probe.android.yaml":   {"probe.yaml": "ai:\n  provider: local\n", "probe.android.yaml": rulesYAML},
		"an unreadable probe.ios.yaml":  {"probe.ios.yaml": "ai: [this is not\n"},
		"a platform file next to rules": {"probe.yaml": "ai:\n  provider: local\n", "probe.ios.yaml": rulesYAML, "probe.android.yaml": "ai:\n  provider: local\n"},
	} {
		t.Run(name, func(t *testing.T) {
			shotsDir(t)
			for f, y := range files {
				writeConfig(t, f, y)
			}
			ran := false
			s := &Server{inlineRunner: func(sc, f, dev string) (string, error) { ran = true; return "", nil }}
			text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", "", ""))
			if ran || !isErr || hasImage || !strings.Contains(text, "probe.yaml") || !strings.Contains(text, "--config") {
				t.Errorf("ran %v, isErr %v, image %v, %q", ran, isErr, hasImage, text)
			}
		})
	}
	// and rules in probe.yaml itself win: the run is started and asked to redact, whatever the platform files say
	shotsDir(t)
	writeConfig(t, "probe.yaml", rulesYAML)
	writeConfig(t, "probe.ios.yaml", rulesYAML)
	var flags string
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) { flags = f; return "", os.ErrInvalid }}
	s.takeScreenshot(1, "", "", "", "")
	if !strings.Contains(flags, "--redact-screenshots") {
		t.Errorf("flags = %q", flags)
	}
}

// The whole screen of the device has native layers the rules cannot select: with rules it is refused before any run, and the answer says that, not that the
// rules could not be applied. Without rules the source is passed on as it was.
func TestTakeScreenshotOfTheDeviceScreenWithRulesSaysWhy(t *testing.T) {
	dir := shotsDir(t)
	writeConfig(t, "probe.yaml", rulesYAML)
	ran := false
	s := &Server{inlineRunner: func(sc, f, dev string) (string, error) { ran = true; return "", nil }}
	for _, src := range []string{"device", " Device "} {
		text, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", src, ""))
		if ran || !isErr || hasImage || !strings.Contains(text, "native layers") || strings.Contains(text, "could not redact") {
			t.Errorf("source %q: ran %v, isErr %v, image %v, %q", src, ran, isErr, hasImage, text)
		}
	}
	// auto and app are taken, and redacted
	for _, src := range []string{"auto", "app", ""} {
		var flags string
		s := &Server{inlineRunner: func(sc, f, dev string) (string, error) {
			flags = f
			writePNG(t, filepath.Join(dir, "mcp_capture_2.png"), 20, 40, false)
			return "  \U0001F4F7  screenshot mcp_capture_2.png: the app surface only\n", nil
		}}
		if _, isErr, hasImage := shotAnswer(s.takeScreenshot(1, "", "", src, "")); isErr || !hasImage || !strings.Contains(flags, "--redact-screenshots") {
			t.Errorf("source %q: flags %q, isErr %v, image %v", src, flags, isErr, hasImage)
		}
	}
}
