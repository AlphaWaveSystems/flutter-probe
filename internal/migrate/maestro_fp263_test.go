package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

// FP-263: takeScreenshot / assertScreenshot keep cropOn, path and thresholdPercentage as `of`, `against` and `within N percent`.
func TestConvertYAML_ScreenshotStepsFP263(t *testing.T) {
	const head = "appId: com.example.app\n---\n"
	cases := []struct {
		name   string
		yaml   string
		want   []string
		warn   []string
		noWarn bool
	}{
		{"take cropOn id", "- takeScreenshot:\n    path: card\n    cropOn:\n      id: price\n", []string{`take screenshot "card" of #price`}, nil, true},
		{"take cropOn text", "- takeScreenshot:\n    path: card\n    cropOn:\n      text: Total\n", []string{`take screenshot "card" of "Total"`}, nil, true},
		{"take cropOn a relational selector warns", "- takeScreenshot:\n    path: card\n    cropOn:\n      text: Total\n      below: Price\n", []string{`take screenshot "card"`}, []string{"takeScreenshot cropOn was not preserved"}, false},
		{"assert default threshold is Maestro's 95", "- assertScreenshot: splash.png\n", []string{`compare screenshot "splash" against "splash.png" within 95 percent`}, nil, true},
		{"assert threshold", "- assertScreenshot:\n    path: screen.png\n    thresholdPercentage: 99.5\n", []string{`compare screenshot "screen" against "screen.png" within 99.5 percent`}, nil, true},
		{"assert crop id", "- assertScreenshot:\n    path: banner.png\n    cropOn:\n      id: banner\n", []string{`compare screenshot "banner" of #banner against "banner.png" within 95 percent`}, nil, true},
		{"assert a leading dot-slash is dropped", "- assertScreenshot: ./shots/home.png\n", []string{`compare screenshot "home" against "shots/home.png" within 95 percent`}, []string{"read from the project folder"}, false},
		{"assert path without extension", "- assertScreenshot:\n    path: home\n", []string{`compare screenshot "home" against "home.png" within 95 percent`}, nil, true},
		{"assert threshold of 0 is not read", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: 0\n", []string{`compare screenshot "a" against "a.png" within 95 percent`}, []string{"is not a number from above 0 to 100"}, false},
		{"assert threshold above 100 is not read", "- assertScreenshot:\n    path: a.png\n    thresholdPercentage: 120\n", []string{`compare screenshot "a" against "a.png" within 95 percent`}, []string{"is not a number from above 0 to 100"}, false},
		{"assert a parent folder path falls back to a named baseline", "- assertScreenshot: ../shots/a.png\n", []string{`compare screenshot "a" within 95 percent`}, []string{"cannot be used as a baseline path"}, false},
		{"assert an absolute path falls back to a named baseline", "- assertScreenshot: /tmp/a.png\n", []string{`compare screenshot "a" within 95 percent`}, []string{"cannot be used as a baseline path"}, false},
		{"assert a jpg falls back to a named baseline", "- assertScreenshot: a.jpg\n", []string{`compare screenshot "a.jpg" within 95 percent`}, []string{"cannot be used as a baseline path"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(head + tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			got := stepLines(probe)
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("steps:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
			all := strings.Join(warnings, "\n")
			for _, w := range tc.warn {
				if !strings.Contains(all, w) {
					t.Errorf("no warning holds %q: %v", w, warnings)
				}
			}
			if tc.noWarn && len(warnings) > 0 {
				t.Errorf("unexpected warnings: %v", warnings)
			}
			assertStrictAndLint(t, probe)
		})
	}
}
