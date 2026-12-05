package migrate

import (
	"strings"
	"testing"
)

// FP-280: thresholdPercentage 95 is Maestro's default and the converter writes `within 95 percent`, so it is no ignored
// option and gets no warning. Any other value is read; a value the converter cannot read still warns.
func TestConvertYAML_AssertScreenshotThresholdWarningFP280(t *testing.T) {
	cases := []struct {
		name     string
		yaml     string
		want     string // the converted step
		wantWarn string // substring of a warning; "" = no warning at all
	}{
		{"95 is the default", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: 95\n", `within 95 percent`, ""},
		{"95.0 is the default", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: 95.0\n", `within 95 percent`, ""},
		// A quoted number is not read (the converter takes YAML numbers only): that is said, not hidden.
		{"95 as a quoted string is not read", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: \"95\"\n", `within 95 percent`, "thresholdPercentage 95"},
		{"threshold 95 (the short key)", "- assertScreenshot:\n    path: a.png\n    threshold: 95\n", `within 95 percent`, ""},
		{"80 is honoured", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: 80\n", `within 80 percent`, ""},
		{"100 is honoured", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: 100\n", `within 100 percent`, ""},
		{"no threshold", "- assertScreenshot:\n    path: a.png\n", `within 95 percent`, ""},
		{"an unreadable value warns", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: 250\n", `within 95 percent`, "thresholdPercentage 250"},
		// takeScreenshot has no threshold in Maestro: the option really is ignored there, with or without 95.
		{"takeScreenshot has no threshold", "- takeScreenshot:\n    path: shot\n    thresholdPercentage: 95\n", `take screenshot "shot"`, `option "thresholdPercentage" is not supported`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := ConvertYAML("appId: com.example\n---\n" + tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(probe, tc.want) {
				t.Errorf("want %q in the output:\n%s", tc.want, probe)
			}
			all := strings.Join(warns, "\n")
			if tc.wantWarn == "" && all != "" {
				t.Errorf("want no warning, got:\n%s", all)
			}
			if tc.wantWarn != "" && !strings.Contains(all, tc.wantWarn) {
				t.Errorf("want a warning with %q, got:\n%s", tc.wantWarn, all)
			}
		})
	}
}
