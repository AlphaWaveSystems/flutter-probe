package runner

import (
	"encoding/json"
	"strings"
	"testing"
)

// FP-278: the JSON report says where each screenshot came from, with paths relative to the report folder like the artifacts.
func TestJSONReportCarriesTheFrames(t *testing.T) {
	r := &Reporter{outputDir: "/work/reports"}
	res := []TestResult{
		{TestName: "a", Artifacts: []string{"/work/reports/screenshots/f_1.png"}, Frames: []Frame{
			{Path: "/work/reports/screenshots/f_1.png", Source: ShotSourceDevice},
			{Path: "/elsewhere/g.png", Source: ShotSourceApp, Note: "the on-screen keyboard is up"},
		}},
		{TestName: "b", Passed: true}, // no frames: the key is absent, an older reader sees no change
	}
	raw, err := json.Marshal(r.buildJSONReport(res))
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Results []struct {
			Name   string `json:"name"`
			Frames []struct {
				Path, Source, Note string
			} `json:"frames"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Results[0].Frames) != 2 {
		t.Fatalf("frames = %+v", back.Results[0].Frames)
	}
	f0, f1 := back.Results[0].Frames[0], back.Results[0].Frames[1]
	if f0.Path != "screenshots/f_1.png" || f0.Source != "device" || f0.Note != "" {
		t.Errorf("frame 0 = %+v; want a relative path and the device source", f0)
	}
	if f1.Path != "../../elsewhere/g.png" && f1.Path != "/elsewhere/g.png" || f1.Source != "app" || !strings.Contains(f1.Note, "keyboard") {
		t.Errorf("frame 1 = %+v", f1)
	}
	if len(back.Results[1].Frames) != 0 || strings.Contains(string(raw), `"name":"b"`) && strings.Count(string(raw), `"frames"`) != 1 {
		t.Errorf("a test with no frames has a frames key: %s", raw)
	}
	if r.metadata != nil || JSONSchemaVersion != 1 {
		t.Errorf("a new optional field must not raise the schema version (%d)", JSONSchemaVersion)
	}
}
