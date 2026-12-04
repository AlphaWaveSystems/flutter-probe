package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

// FP-239: every documented launchApp option (appId, clearState, clearKeychain, stopApp, permissions, arguments) converts to ProbeScript or
// becomes a TODO line with a warning. Nothing is dropped without a trace.

// stepLines is the trimmed, non-empty body lines of a converted flow after the `test` header.
func stepLines(probe string) []string {
	var out []string
	for _, l := range strings.Split(probe, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "test ") || strings.HasPrefix(l, "# Converted") || strings.HasPrefix(l, "# Maestro") {
			continue
		}
		out = append(out, l)
	}
	return out
}

func TestConvertYAML_LaunchAppOptionsFP239(t *testing.T) {
	const head = "appId: com.example.app\n---\n"
	cases := []struct {
		name string
		yaml string
		// want is the converted steps, in order, with each "# TODO" line replaced by "TODO" (the text of a TODO is checked in wantTodo).
		want     []string
		wantTodo []string // substrings, each of which must be in a TODO line
		warn     []string // substrings, each of which must be in the warnings
		noWarn   bool     // no warning at all
	}{
		{name: "bare", yaml: head + "- launchApp\n", want: []string{"restart the app"}, noWarn: true},
		{name: "string app id", yaml: head + "- launchApp: com.other.app\n", want: []string{`kill the app "com.other.app"`, `open the app "com.other.app"`}, noWarn: true},
		{name: "appId of the flow's own app", yaml: head + "- launchApp:\n    appId: com.example.app\n", want: []string{"restart the app"}, noWarn: true},
		{name: "appId of another app", yaml: head + "- launchApp:\n    appId: com.other.app\n", want: []string{`kill the app "com.other.app"`, `open the app "com.other.app"`}, noWarn: true},
		{name: "clearState true", yaml: head + "- launchApp:\n    clearState: true\n", want: []string{"clear app data"}, noWarn: true},
		{name: "clearState false", yaml: head + "- launchApp:\n    clearState: false\n", want: []string{"restart the app"}, noWarn: true},
		{name: "clearState of another app", yaml: head + "- launchApp:\n    appId: com.other.app\n    clearState: true\n", want: []string{`clear app data "com.other.app"`, `open the app "com.other.app"`}, noWarn: true},
		{name: "clearState not a boolean", yaml: head + "- launchApp:\n    clearState: maybe\n", want: []string{"TODO", "restart the app"}, wantTodo: []string{"clearState"}, warn: []string{"launchApp clearState"}},
		{name: "clearKeychain true", yaml: head + "- launchApp:\n    clearKeychain: true\n", want: []string{"clear keychain", "restart the app"}, noWarn: true},
		{name: "clearKeychain false", yaml: head + "- launchApp:\n    clearKeychain: false\n", want: []string{"restart the app"}, noWarn: true},
		{name: "clearKeychain not a boolean", yaml: head + "- launchApp:\n    clearKeychain: 3\n", want: []string{"TODO", "restart the app"}, wantTodo: []string{"clearKeychain"}, warn: []string{"launchApp clearKeychain"}},
		{name: "clearState and clearKeychain", yaml: head + "- launchApp:\n    clearState: true\n    clearKeychain: true\n", want: []string{"clear app data", "clear keychain", "restart the app"}, noWarn: true},
		{name: "stopApp true is the default", yaml: head + "- launchApp:\n    stopApp: true\n", want: []string{"restart the app"}, noWarn: true},
		{name: "stopApp false brings the app forward", yaml: head + "- launchApp:\n    stopApp: false\n", want: []string{"open the app"}, noWarn: true},
		{name: "stopApp not a boolean", yaml: head + "- launchApp:\n    stopApp: sometimes\n", want: []string{"TODO", "restart the app"}, wantTodo: []string{"stopApp"}, warn: []string{"launchApp stopApp"}},
		{name: "stopApp false with clearState", yaml: head + "- launchApp:\n    stopApp: false\n    clearState: true\n", want: []string{"clear app data", "open the app"}, warn: []string{"stopApp false with clearState"}},
		{name: "permissions allow and deny", yaml: head + "- launchApp:\n    permissions:\n      camera: allow\n      location: deny\n", want: []string{`allow permission "camera"`, `deny permission "location"`, "restart the app"}, noWarn: true},
		{name: "permissions all deny", yaml: head + "- launchApp:\n    permissions:\n      all: deny\n", want: []string{"revoke all permissions", "restart the app"}, noWarn: true},
		{name: "permissions all allow", yaml: head + "- launchApp:\n    permissions:\n      all: allow\n", want: []string{"grant all permissions", "restart the app"}, noWarn: true},
		{name: "permission unset has no ProbeScript step", yaml: head + "- launchApp:\n    permissions:\n      notifications: unset\n", want: []string{"TODO", "restart the app"}, wantTodo: []string{"notifications"}, warn: []string{"notifications"}},
		{name: "permissions not a map", yaml: head + "- launchApp:\n    permissions: all\n", want: []string{"TODO", "restart the app"}, wantTodo: []string{"permissions"}, warn: []string{"launchApp permissions"}},
		{
			name:   "arguments: a string, written per platform",
			yaml:   head + "- launchApp:\n    arguments:\n      foo: bar\n",
			want:   []string{"if platform is ios", `open the app with "-foo" "bar"`, "otherwise", `open the app with "foo=bar"`},
			noWarn: true,
		},
		{
			name:   "arguments: true is a bare flag on both platforms",
			yaml:   head + "- launchApp:\n    arguments:\n      isFooEnabled: true\n",
			want:   []string{`open the app with "isFooEnabled"`},
			noWarn: true,
		},
		{
			name: "arguments: false is left out and warned about",
			yaml: head + "- launchApp:\n    arguments:\n      isFooEnabled: false\n",
			want: []string{"open the app"},
			warn: []string{"isFooEnabled are false and were left out"},
		},
		{
			name: "arguments: numbers are written as strings and warned about",
			yaml: head + "- launchApp:\n    arguments:\n      fooInt: 3\n      fooValue: 3.24\n",
			want: []string{"if platform is ios", `open the app with "-fooInt" "3" "-fooValue" "3.24"`, "otherwise", `open the app with "fooInt=3" "fooValue=3.24"`},
			warn: []string{"fooInt, fooValue are numbers"},
		},
		{
			name: "arguments: all four types, sorted by name",
			yaml: head + "- launchApp:\n    arguments:\n      foo: bar\n      isFooEnabled: true\n      fooValue: 3.24\n      fooInt: 3\n",
			want: []string{"if platform is ios", `open the app with "-foo" "bar" "-fooInt" "3" "-fooValue" "3.24" "isFooEnabled"`, "otherwise", `open the app with "foo=bar" "fooInt=3" "fooValue=3.24" "isFooEnabled"`},
			warn: []string{"fooInt, fooValue are numbers"},
		},
		{
			name:   "arguments with another app id",
			yaml:   head + "- launchApp:\n    appId: com.other.app\n    arguments:\n      foo: bar\n",
			want:   []string{"if platform is ios", `open the app "com.other.app" with "-foo" "bar"`, "otherwise", `open the app "com.other.app" with "foo=bar"`},
			noWarn: true,
		},
		{
			name: "arguments: a name that is no Android extra key is written for iOS only",
			yaml: head + "- launchApp:\n    arguments:\n      my-flag: on\n      foo: bar\n",
			want: []string{"if platform is ios", `open the app with "-foo" "bar" "-my-flag" "on"`, "otherwise", `open the app with "foo=bar"`},
			warn: []string{"my-flag were written for iOS only"},
		},
		{
			name: "arguments: a value with a quote and an env placeholder",
			yaml: head + "- launchApp:\n    arguments:\n      url: 'say \"hi\" ${HOST}'\n",
			want: []string{"if platform is ios", `open the app with "-url" "say \"hi\" ${HOST}"`, "otherwise", `open the app with "url=say \"hi\" ${HOST}"`},
			warn: []string{"HOST"},
		},
		{
			name: "arguments: an empty value cannot be a launch argument",
			yaml: head + "- launchApp:\n    arguments:\n      foo: ''\n",
			want: []string{"TODO", "open the app"}, wantTodo: []string{`"foo"`}, warn: []string{`launchApp argument "foo"`},
		},
		{
			name: "arguments: a list value cannot be a launch argument",
			yaml: head + "- launchApp:\n    arguments:\n      foo: [1, 2]\n",
			want: []string{"TODO", "open the app"}, wantTodo: []string{`"foo"`}, warn: []string{`launchApp argument "foo"`},
		},
		{
			name: "arguments: a name with = cannot be a launch argument",
			yaml: head + "- launchApp:\n    arguments:\n      'a=b': c\n",
			want: []string{"TODO", "open the app"}, wantTodo: []string{`"a=b"`}, warn: []string{`launchApp argument "a=b"`},
		},
		{
			name: "arguments: not a map",
			yaml: head + "- launchApp:\n    arguments: foo\n",
			want: []string{"TODO", "open the app"}, wantTodo: []string{"launchApp arguments"}, warn: []string{"launchApp arguments is not a map"},
		},
		{name: "arguments: an empty map has nothing to pass", yaml: head + "- launchApp:\n    arguments: {}\n", want: []string{"open the app"}, noWarn: true},
		{
			name: "arguments with stopApp false: the restart is warned about",
			yaml: head + "- launchApp:\n    stopApp: false\n    arguments:\n      isFooEnabled: true\n",
			want: []string{`open the app with "isFooEnabled"`},
			warn: []string{"stopApp false with arguments"},
		},
		{
			name:   "every option together",
			yaml:   head + "- launchApp:\n    appId: com.other.app\n    clearState: true\n    clearKeychain: true\n    stopApp: true\n    permissions:\n      all: deny\n    arguments:\n      foo: bar\n",
			want:   []string{`clear app data "com.other.app"`, "clear keychain", "revoke all permissions", "if platform is ios", `open the app "com.other.app" with "-foo" "bar"`, "otherwise", `open the app "com.other.app" with "foo=bar"`},
			noWarn: true,
		},
		{name: "an option Maestro does not document", yaml: head + "- launchApp:\n    launchUrl: x\n", want: []string{"restart the app", "TODO"}, wantTodo: []string{"launchUrl"}, warn: []string{"launchApp launchUrl"}},
		{name: "a value that is neither a string nor a map", yaml: head + "- launchApp: [a]\n", want: []string{"restart the app"}, warn: []string{"launchApp value"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warnings, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			var got []string
			var todos []string
			for _, l := range stepLines(probe) {
				if strings.HasPrefix(l, "# TODO") {
					todos = append(todos, l)
					got = append(got, "TODO")
					continue
				}
				got = append(got, l)
			}
			// Warnings that are about the flow's env placeholders are checked only when asked for; the other warnings are all from launchApp.
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("steps:\n%s\nwant:\n%s\nfull output:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"), probe)
			}
			for _, w := range tc.wantTodo {
				if !strings.Contains(strings.Join(todos, "\n"), w) {
					t.Errorf("no TODO line holds %q: %v", w, todos)
				}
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
			if strings.Contains(probe, "map[") {
				t.Errorf("a Go map must never leak into the output:\n%s", probe)
			}
			mustParseProbe(t, probe)
		})
	}
}

// The `with` arguments written for each platform reach the parsed step as written (the strict parser reads them back).
func TestConvertYAML_LaunchAppArgumentsParseBackFP239(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("appId: com.example.app\n---\n- launchApp:\n    arguments:\n      foo: bar\n      isFooEnabled: true\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"if platform is ios", `open the app with "-foo" "bar" "isFooEnabled"`, "otherwise", `open the app with "foo=bar" "isFooEnabled"`} {
		assertContains(t, probe, want)
	}
	mustParseProbe(t, probe)
}
