package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

// FP-249: a tapOn with a point next to a selector, and tapOn repeat / delay. The Maestro facts are those of
// https://docs.maestro.dev/reference/commands-available/tapon: `point` is "50%,50%" or "100,200" on the screen or inside the selected element,
// `repeat` is how many taps, `delay` the wait between two in ms (100 when left out).
func TestConvertYAML_PointAndRepeatFP249(t *testing.T) {
	const head = "appId: com.example.app\n---\n"
	cases := []struct {
		name string
		yaml string
		want []string
		warn []string // substrings of the warnings; none means there must be no warning
	}{
		{"screen point", head + "- tapOn:\n    point: \"50%,50%\"\n", []string{"tap at 50%,50%"}, nil},
		{"point inside a text element", head + "- tapOn:\n    text: \"Map\"\n    point: \"80%,20%\"\n", []string{`tap on "Map" at 80%,20%`}, nil},
		{"point inside an id element", head + "- tapOn:\n    id: map_view\n    point: \"90%,50%\"\n", []string{`tap on #map_view at 90%,50%`}, nil},
		{"long press inside an element", head + "- longPressOn:\n    text: \"Map\"\n    point: \"10%,10%\"\n", []string{`long press on "Map" at 10%,10%`}, nil},
		{"double tap inside an element", head + "- doubleTapOn:\n    text: \"Map\"\n    point: \"10%,10%\"\n", []string{`double tap on "Map" at 10%,10%`}, nil},
		{"repeat and delay", head + "- tapOn:\n    id: add\n    repeat: 3\n    delay: 200\n", []string{"tap on #add 3 times every 200 ms"}, nil},
		{"repeat without delay keeps the default wait", head + "- tapOn:\n    text: \"Add\"\n    repeat: 2\n", []string{`tap on "Add" 2 times`}, nil},
		{"repeat of a point", head + "- tapOn:\n    point: \"50%,50%\"\n    repeat: 4\n    delay: 50\n", []string{"tap at 50%,50% 4 times every 50 ms"}, nil},
		{"repeat and a point inside an element", head + "- tapOn:\n    text: \"Map\"\n    point: \"80%,20%\"\n    repeat: 3\n", []string{`tap on "Map" at 80%,20% 3 times`}, nil},
		{"repeat 1 is one tap", head + "- tapOn:\n    text: \"Add\"\n    repeat: 1\n    delay: 500\n", []string{`tap on "Add"`}, nil},
		{"delay 0 is the least wait", head + "- tapOn:\n    text: \"Add\"\n    repeat: 2\n    delay: 0\n", []string{`tap on "Add" 2 times every 1 ms`}, nil},
		{"repeat of a scoped selector", head + "- tapOn:\n    text: \"Add\"\n    below: \"Cart\"\n    repeat: 2\n", []string{`tap on "Add" below "Cart" 2 times`}, nil},
		{"optional tap with a repeat", head + "- tapOn:\n    text: \"Add\"\n    repeat: 2\n    optional: true\n", []string{`tap on "Add" 2 times if visible`}, nil},
		{"pixel point inside an element is a TODO", head + "- tapOn:\n    text: \"Map\"\n    point: \"100,200\"\n- assertVisible: \"Done\"\n", []string{"TODO", `see "Done"`}, []string{"pixel point inside an element"}},
		{"repeat above the limit is a TODO", head + "- tapOn:\n    text: \"Add\"\n    repeat: 51\n- assertVisible: \"Done\"\n", []string{"TODO", `see "Done"`}, []string{"out of range"}},
		{"long press repeat is dropped with a warning", head + "- longPressOn:\n    text: \"Add\"\n    repeat: 3\n", []string{`long press on "Add"`}, []string{"repeat was not preserved"}},
		{"swipe points with a duration", head + "- swipe:\n    start: \"90%,50%\"\n    end: \"10%,50%\"\n    duration: 300\n", []string{"swipe from 90%,50% to 10%,50% over 300 ms"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, l := range stepLines(probe) {
				if strings.HasPrefix(l, "# TODO") {
					l = "TODO"
				}
				got = append(got, l)
			}
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("steps:\n%s\nwant:\n%s\nfull output:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"), probe)
			}
			all := strings.Join(warnings, "\n")
			for _, w := range tc.warn {
				if !strings.Contains(all, w) {
					t.Errorf("no warning holds %q: %v", w, warnings)
				}
			}
			if len(tc.warn) == 0 && len(warnings) > 0 {
				t.Errorf("unexpected warnings: %v", warnings)
			}
			assertStrictAndLint(t, probe)
		})
	}
}
