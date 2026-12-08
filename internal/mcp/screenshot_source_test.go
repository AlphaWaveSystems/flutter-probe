package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FP-278: take_screenshot has a source parameter and says what the picture shows; run_tests and mcp.md describe --screenshot-source.

func TestScreenshotSourceFlag(t *testing.T) {
	for _, c := range []struct {
		in, want string
		bad      bool
	}{
		{"", "", false},
		{"auto", "--screenshot-source auto", false},
		{"device", "--screenshot-source device", false},
		{" APP ", "--screenshot-source app", false},
		{"screen", "", true},
		{"device --video", "", true}, // another flag cannot ride along in the value
		{"app\n--yes", "", true},
	} {
		got, err := screenshotSourceFlag(c.in)
		if c.bad {
			if err == nil || !strings.Contains(err.Error(), "auto, device or app") {
				t.Errorf("screenshotSourceFlag(%q) = %q, %v; want an error", c.in, got, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("screenshotSourceFlag(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestScreenshotSourceCaption(t *testing.T) {
	cam := "\U0001F4F7"
	for _, c := range []struct {
		name, out, want string
	}{
		{"device", "  \x1b[36m" + cam + "\x1b[0m  screenshot kb_1.png: the device screen\n  ok", " - this picture is the device screen"},
		{"surface with the keyboard note", "x\n    " + cam + "  screenshot kb_1.png: the app surface only; the on-screen keyboard (about 300 logical pixels high) is up and is not in this picture\n",
			" - this picture is the app surface only; the on-screen keyboard (about 300 logical pixels high) is up and is not in this picture"},
		{"an older probe prints nothing", "  ok\n", ""},
		{"empty", "", ""},
	} {
		if got := screenshotSourceCaption(c.out); got != c.want {
			t.Errorf("%s: caption = %q; want %q", c.name, got, c.want)
		}
	}
}

func TestTakeScreenshotPassesTheSourceAndSaysWhatItShows(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	shots := filepath.Join("reports", "screenshots")
	if err := os.MkdirAll(shots, 0o755); err != nil {
		t.Fatal(err)
	}
	var gotFlags string
	s := &Server{inlineRunner: func(sc, flags, dev string) (string, error) {
		gotFlags = flags
		writePNG(t, filepath.Join(shots, "mcp_capture_5.png"), 20, 40, false)
		return "  \x1b[36m\U0001F4F7\x1b[0m  screenshot mcp_capture_5.png: the device screen\n", nil
	}}
	resp := s.takeScreenshot(1, "", "", "device", "")
	content := resp.Result.(map[string]any)["content"].([]map[string]any)
	text, _ := content[0]["text"].(string)
	if gotFlags != "--screenshot-source device" { // no ai.redact rules in this folder: the run is started as before, so any probe binary takes it
		t.Errorf("flags = %q; want --screenshot-source device", gotFlags)
	}
	if !strings.Contains(text, "mcp_capture_5.png") || !strings.Contains(text, "this picture is the device screen") {
		t.Errorf("answer = %q; want the file and what it shows", text)
	}

	// No source: no flag (the default applies), and an invalid source is refused before anything runs.
	gotFlags = "unset"
	s.takeScreenshot(2, "", "", "", "")
	if gotFlags != "" {
		t.Errorf("flags = %q; want none for the default source", gotFlags)
	}
	ran := false
	s2 := &Server{inlineRunner: func(sc, flags, dev string) (string, error) { ran = true; return "", nil }}
	resp = s2.takeScreenshot(3, "", "", "both", "")
	res := resp.Result.(map[string]any)
	if isErr, _ := res["isError"].(bool); !isErr || ran {
		t.Errorf("an invalid source: isError %v, ran %v; want a refusal before the run", isErr, ran)
	}
	if text := res["content"].([]map[string]any)[0]["text"].(string); !strings.Contains(text, "auto, device or app") {
		t.Errorf("refusal text = %q", text)
	}
}

func TestMCPDescribesTheScreenshotSource(t *testing.T) {
	var shot, run string
	var hasSourceParam bool
	for _, tool := range tools {
		switch tool.Name {
		case "take_screenshot":
			shot = tool.Description
			_, hasSourceParam = tool.InputSchema.Properties["source"]
		case "run_tests":
			run = tool.Description
		}
	}
	if !hasSourceParam {
		t.Error("take_screenshot has no source parameter")
	}
	for _, want := range []string{"device's whole screen", "keyboard", "Flutter surface"} {
		if !strings.Contains(shot, want) {
			t.Errorf("take_screenshot description lacks %q", want)
		}
	}
	for _, want := range []string{"--screenshot-source", "device", "frames", ".meta.json"} {
		if !strings.Contains(run, want) {
			t.Errorf("run_tests description lacks %q", want)
		}
	}
	raw, err := os.ReadFile("../../website/src/content/docs/tools/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--screenshot-source", "source", "device's whole screen"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("mcp.md lacks %q", want)
		}
	}
}
