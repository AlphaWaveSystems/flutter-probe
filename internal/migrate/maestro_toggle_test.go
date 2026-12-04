package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

// toggleDarkMode, toggleAirplaneMode, startRecording and stopRecording convert to the ProbeScript steps of the same
// meaning, without a TODO and without a warning, and the output is accepted by the strict parser (FP-240).
func TestConvertYAML_ToggleAndRecordingSteps(t *testing.T) {
	cases := []struct{ name, yaml, want string }{
		{"toggle dark mode", "- toggleDarkMode\n", "toggle appearance"},
		{"toggle airplane mode", "- toggleAirplaneMode\n", "toggle airplane mode"},
		{"start recording with a name", "- startRecording: checkout\n", `start recording "checkout"`},
		{"start recording with an extension", "- startRecording: checkout.mp4\n", `start recording "checkout"`},
		{"start recording without a name", "- startRecording\n", "start recording\n"},
		{"stop recording", "- stopRecording\n", "stop recording"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			assertContains(t, probe, tc.want)
			if strings.Contains(probe, "TODO") {
				t.Errorf("output must not hold a TODO:\n%s", probe)
			}
			if len(warns) != 0 {
				t.Errorf("warnings = %v, want none", warns)
			}
			mustParseProbe(t, probe)
		})
	}
}

// A recording is started and stopped around steps of the flow: the order is kept and the whole flow parses.
func TestConvertYAML_RecordingAroundSteps(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("- startRecording: run\n- tapOn: Login\n- stopRecording\n")
	if err != nil {
		t.Fatal(err)
	}
	start, stop := strings.Index(probe, "start recording"), strings.Index(probe, "stop recording")
	if start < 0 || stop < start {
		t.Errorf("start recording must come before stop recording:\n%s", probe)
	}
	mustParseProbe(t, probe)
}

// A folder in the path of startRecording is not carried over (the video goes to the run's video folder), and says so.
func TestConvertYAML_StartRecordingFolderWarns(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML("- startRecording: out/clips/login\n")
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, probe, `start recording "login"`)
	if len(warns) != 1 || !strings.Contains(warns[0], "folder") {
		t.Errorf("warnings = %v, want one about the folder", warns)
	}
	mustParseProbe(t, probe)
}
