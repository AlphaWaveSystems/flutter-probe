package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-251: Maestro conditions (`when:` of runFlow, `while:` of repeat) with a platform, combined with a screen condition, or with a script.
func TestConvertYAML_ConditionsAndLoops(t *testing.T) {
	for _, tc := range []struct {
		name      string
		yaml      string
		want      []string // each must appear in the ProbeScript
		wantWarn  string   // empty: no warning; else a warning that contains it
		wantTodos int
	}{
		{
			name: "platform and visible nest the two blocks",
			yaml: "- runFlow:\n    when:\n      platform: iOS\n      visible: \"Allow\"\n    commands:\n      - tapOn: \"Allow\"\n",
			want: []string{"if platform is ios\n    if \"Allow\" appears\n      tap on \"Allow\""},
		},
		{
			name: "platform and notVisible",
			yaml: "- runFlow:\n    when:\n      platform: Android\n      notVisible: \"Home\"\n    commands:\n      - tapOn: \"Skip\"\n",
			want: []string{"if platform is android\n    if \"Home\" appears\n      log \"skipped: Home is visible\"\n    otherwise\n      tap on \"Skip\""},
		},
		{
			name:      "script condition is a TODO with a warning",
			yaml:      "- runFlow:\n    when:\n      true: ${MY_FLAG == 'yes'}\n    commands:\n      - tapOn: \"Go\"\n",
			want:      []string{"# TODO: runFlow with a platform/script condition is not converted"},
			wantWarn:  "unsupported condition",
			wantTodos: 1,
		},
		{
			name:      "script condition next to a platform is still a TODO",
			yaml:      "- runFlow:\n    when:\n      platform: iOS\n      true: ${X}\n    commands:\n      - tapOn: \"Go\"\n",
			want:      []string{"# TODO: runFlow with a platform/script condition is not converted"},
			wantWarn:  "unsupported condition",
			wantTodos: 1,
		},
		{
			name: "repeat while visible on one platform",
			yaml: "- repeat:\n    while:\n      platform: Android\n      visible: \"More\"\n    times: 3\n    commands:\n      - tapOn: \"More\"\n",
			want: []string{"if platform is android\n    repeat while \"More\" appears up to 3 times\n      tap on \"More\""},
		},
		{
			name: "repeat while platform with times is a counted loop in the platform block",
			yaml: "- repeat:\n    while:\n      platform: iOS\n    times: 2\n    commands:\n      - tapOn: \"Next\"\n",
			want: []string{"if platform is ios\n    repeat 2 times\n      tap on \"Next\""},
		},
		{
			name:      "repeat while platform without times is a TODO",
			yaml:      "- repeat:\n    while:\n      platform: iOS\n    commands:\n      - tapOn: \"Next\"\n",
			want:      []string{"# TODO: repeat while platform"},
			wantWarn:  "without a times limit",
			wantTodos: 1,
		},
		{
			name:      "repeat while a script is a TODO and never repeat 1",
			yaml:      "- repeat:\n    while:\n      true: ${counter < 3}\n    commands:\n      - tapOn: \"Next\"\n",
			want:      []string{"# TODO: repeat while with a script or combined condition is not converted"},
			wantWarn:  "unsupported condition",
			wantTodos: 1,
		},
		{
			name:      "repeat while on the web platform is a TODO",
			yaml:      "- repeat:\n    while:\n      platform: Web\n      visible: \"X\"\n    commands:\n      - tapOn: \"Next\"\n",
			want:      []string{"# TODO: repeat while platform \"Web\""},
			wantWarn:  "Web",
			wantTodos: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(probe, w) {
					t.Errorf("missing %q in:\n%s", w, probe)
				}
			}
			if strings.Contains(probe, "repeat 1 times") {
				t.Errorf("a loop became `repeat 1 times`:\n%s", probe)
			}
			joined := strings.Join(warns, " | ")
			if tc.wantWarn == "" && strings.Contains(joined, "not converted") {
				t.Errorf("unexpected warning: %v", warns)
			}
			if tc.wantWarn != "" && !strings.Contains(joined, tc.wantWarn) {
				t.Errorf("warnings %v do not contain %q", warns, tc.wantWarn)
			}
			if got := strings.Count(probe, "# TODO"); got != tc.wantTodos {
				t.Errorf("%d TODO lines, want %d:\n%s", got, tc.wantTodos, probe)
			}
			if _, err := parser.ParseFile(probe); err != nil {
				t.Errorf("generated file must parse: %v\n%s", err, probe)
			}
		})
	}
}
