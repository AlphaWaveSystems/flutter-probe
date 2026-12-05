package migrate_test

import (
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-257: the permissions page of the Maestro docs (flow-control-and-logic/permissions) lists the permission names and the values allow,
// deny, unset, location always|inuse|never, photos limited and the key `all`. Each converts to a ProbeScript step that parses with the strict
// parser, or to a TODO and a warning when no tool can set it.
func TestConvertYAML_PermissionsFP257(t *testing.T) {
	const head = "appId: com.example.app\n---\n"
	for _, cmd := range []string{"setPermissions", "launchApp"} {
		cases := []struct {
			name   string
			perms  string
			want   []string
			todo   bool
			warnIn string
		}{
			{name: "unset", perms: "      camera: unset\n", want: []string{`unset permission "camera"`}},
			{name: "all unset", perms: "      all: unset\n", want: []string{"unset all permissions"}},
			{name: "all allow", perms: "      all: allow\n", want: []string{"grant all permissions"}},
			{name: "all deny then allow one", perms: "      all: deny\n      camera: allow\n", want: []string{"revoke all permissions", `allow permission "camera"`}},
			{name: "location always", perms: "      location: always\n", want: []string{`allow permission "location always"`}},
			{name: "location inuse", perms: "      location: inuse\n", want: []string{`allow permission "location inuse"`}},
			{name: "location never is deny", perms: "      location: never\n", want: []string{`deny permission "location"`}},
			{name: "raw android id", perms: "      android.permission.READ_CONTACTS: allow\n", want: []string{`allow permission "android.permission.READ_CONTACTS"`}},
			{name: "extra names", perms: "      medialibrary: allow\n      motion: deny\n      reminders: unset\n      siri: allow\n", want: []string{`allow permission "medialibrary"`, `deny permission "motion"`, `unset permission "reminders"`, `allow permission "siri"`}},
			{name: "photos limited has no tool", perms: "      photos: limited\n", want: []string{"# TODO"}, todo: true, warnIn: "photos"},
			{name: "health has no tool", perms: "      health: allow\n", want: []string{"# TODO"}, todo: true, warnIn: "health"},
			{name: "speech has no tool", perms: "      speech: allow\n", want: []string{"# TODO"}, todo: true, warnIn: "speech"},
			{name: "level on the wrong permission", perms: "      camera: always\n", want: []string{"# TODO"}, todo: true, warnIn: "camera"},
			{name: "all with a level", perms: "      all: always\n", want: []string{"# TODO"}, todo: true, warnIn: "all"},
		}
		for _, tc := range cases {
			t.Run(cmd+" "+tc.name, func(t *testing.T) {
				yaml := head + "- " + cmd + ":\n    permissions:\n" + tc.perms
				probe, warns, err := migrate.ConvertYAML(yaml)
				if err != nil {
					t.Fatalf("convert: %v", err)
				}
				for _, w := range tc.want {
					if !strings.Contains(probe, w) {
						t.Errorf("output lacks %q:\n%s", w, probe)
					}
				}
				if _, err := parser.ParseFile(probe); err != nil {
					t.Fatalf("converted output does not parse: %v\n%s", err, probe)
				}
				joined := strings.Join(warns, "\n")
				if tc.todo && (joined == "" || !strings.Contains(joined, tc.warnIn)) {
					t.Errorf("want a warning naming %q, got %q", tc.warnIn, warns)
				}
				if !tc.todo && joined != "" {
					t.Errorf("unexpected warnings: %q", warns)
				}
			})
		}
	}
}

// Every permission name of the Maestro docs either converts to a step the runner understands on at least one platform, or the converter
// refuses it: the converter's list of names without tooling matches what internal/device reports for both platforms.
func TestConvertYAML_PermissionNamesMatchTheDeviceTables(t *testing.T) {
	const head = "appId: com.example.app\n---\n"
	for _, name := range device.MaestroPermissionNames {
		_, _, aerr := device.ResolveAndroid(name, device.PermAllow)
		_, ierr := device.ResolveIOSPermission(name, device.PermAllow)
		neither := aerr != nil && ierr != nil && name != "notifications"
		probe, warns, err := migrate.ConvertYAML(head + "- setPermissions:\n    permissions:\n      " + name + ": allow\n")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if neither != strings.Contains(probe, "# TODO") || neither != (len(warns) > 0) {
			t.Errorf("%s: no platform can set it = %v, but the converter wrote\n%s\nwarnings %q", name, neither, probe, warns)
		}
	}
}
