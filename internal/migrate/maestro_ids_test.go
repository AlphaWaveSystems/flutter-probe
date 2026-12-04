package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
)

func TestConvertYAML_IDSelectors(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		want    []string
		notWant []string
		warnHas string // substring of a warning; "" = no warning
	}{
		{"plain id", "- tapOn:\n    id: login_button\n", []string{"tap on #login_button"}, nil, ""},
		{"android prefix stripped", "- tapOn:\n    id: com.example.app:id/show_name\n", []string{"tap on #show_name"}, []string{"com.example"}, ""},
		{"prefix assertVisible", "- assertVisible:\n    id: com.example:id/title\n", []string{"see #title"}, nil, ""},
		{"prefix in wait", "- extendedWaitUntil:\n    visible:\n      id: pkg:id/done\n    timeout: 5000\n", []string{"wait until #done appears"}, nil, ""},
		{"prefix in notVisible wait", "- extendedWaitUntil:\n    notVisible:\n      id: pkg:id/spinner\n", []string{"wait until #spinner disappears"}, nil, ""},
		{"hyphen id", "- tapOn:\n    id: sign-in\n", []string{"# TODO: tapOn id \"sign-in\""}, []string{"tap on #sign-in"}, "sign-in"},
		{"dotted id", "- assertVisible:\n    id: a.b.c\n", []string{"# TODO: assertVisible id \"a.b.c\""}, []string{"see #a.b.c"}, "a.b.c"},
		{"colon id", "- tapOn:\n    id: foo:bar\n", []string{"# TODO: tapOn id \"foo:bar\""}, nil, "foo:bar"},
		{"regex id", "- tapOn:\n    id: .*fab.*\n", []string{"# TODO: tapOn id \".*fab.*\""}, []string{"tap on #"}, ".*fab.*"},
		{"regex id in wait", "- extendedWaitUntil:\n    visible:\n      id: row_[0-9]+\n", []string{"# TODO: extendedWaitUntil id"}, []string{"wait until #"}, "row_[0-9]+"},
		{"empty after prefix", "- tapOn:\n    id: pkg:id/\n", []string{"# TODO: tapOn id"}, nil, "pkg:id/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe, warns, err := migrate.ConvertYAML(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				assertContains(t, probe, w)
			}
			for _, w := range tc.notWant {
				if strings.Contains(probe, w) {
					t.Errorf("output must not contain %q:\n%s", w, probe)
				}
			}
			joined := strings.Join(warns, "\n")
			if tc.warnHas == "" && len(warns) > 0 {
				t.Errorf("unexpected warnings: %v", warns)
			}
			if tc.warnHas != "" && !strings.Contains(joined, tc.warnHas) {
				t.Errorf("warnings %v must name the id %q", warns, tc.warnHas)
			}
			mustParseProbe(t, probe)
		})
	}
}

func TestConvertYAML_BadIDDoesNotFocusField(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("- tapOn:\n    id: user-name\n- inputText: bob\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(probe, "#user-name") {
		t.Errorf("a bad id must not reach the output:\n%s", probe)
	}
	mustParseProbe(t, probe)
}
