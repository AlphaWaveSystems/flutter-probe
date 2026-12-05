package mcp

import (
	"errors"
	"strings"
	"testing"
)

const dumpsysDeclaring = `Packages:
  Package [com.example.app] (abc):
    userId=10200
    requested permissions:
      android.permission.INTERNET
      android.permission.CAMERA: restricted=false
      com.example.app.PRIVATE
    install permissions:
      android.permission.INTERNET: granted=true
    User 0: ceDataInode=1
      runtime permissions:
        android.permission.RECORD_AUDIO: granted=false
`

// FP-280: the permission is declared when it is in the "requested permissions:" block, and not when it only shows up elsewhere in
// the dump (a runtime-permission row of another section, a longer name that starts the same).
func TestDeclaredPermissions(t *testing.T) {
	got, ok := declaredPermissions(dumpsysDeclaring)
	if !ok {
		t.Fatal("the block was not found")
	}
	for name, want := range map[string]bool{
		"android.permission.INTERNET":     true,
		"android.permission.CAMERA":       true, // with a ": restricted" suffix
		"com.example.app.PRIVATE":         true,
		"android.permission.RECORD_AUDIO": false, // only in the runtime permissions, which the block ends before
		"android.permission.CAM":          false,
	} {
		if got[name] != want {
			t.Errorf("declared[%q] = %v, want %v", name, got[name], want)
		}
	}
	for _, in := range []string{"", "Unable to find package: com.example.app\n", "requested permissions:\n"} {
		d, ok := declaredPermissions(in)
		if in == "requested permissions:\n" {
			if !ok || len(d) != 0 {
				t.Errorf("an empty block: %v, %v", d, ok)
			}
			continue
		}
		if ok {
			t.Errorf("declaredPermissions(%q) found a block", in)
		}
	}
}

func TestAndroidResetNote(t *testing.T) {
	tests := []struct {
		name    string
		labels  []string
		dump    string
		want    []string
		notWant []string
	}{
		{"declared: only the promise that is true", []string{"CAMERA"}, dumpsysDeclaring,
			[]string{`"not asked yet"`, "asked the next time it requests it"}, []string{"does not declare", "never asked", "OS asks again"}},
		{"not declared: says nothing will ask", []string{"RECORD_AUDIO"}, dumpsysDeclaring,
			[]string{"com.example.app does not declare RECORD_AUDIO", "the OS will not ask"}, nil},
		{"two, one declared", []string{"CAMERA", "RECORD_AUDIO"}, dumpsysDeclaring,
			[]string{"does not declare RECORD_AUDIO"}, []string{"declare CAMERA"}},
		{"a full custom id", []string{"com.example.app.PRIVATE"}, dumpsysDeclaring, []string{`"not asked yet"`}, []string{"does not declare"}},
		{"no dump: claims nothing about the manifest", []string{"CAMERA"}, "",
			[]string{"was not checked", "never requests a permission is never asked"}, []string{"does not declare CAMERA"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := androidResetNote("com.example.app", tc.labels, tc.dump)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("note lacks %q:\n%s", w, got)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(got, w) {
					t.Errorf("note has %q:\n%s", w, got)
				}
			}
		})
	}
}

// set_permissions reset end to end: the handler asks the device for the manifest and the answer shows in the text; grant and deny
// stay as they were, and `all` makes no manifest call.
func TestSetPermissionsResetSaysWhatIsKnown(t *testing.T) {
	dumpHost := func() *fakeHost {
		return &fakeHost{reply: func(name string, args []string) ([]byte, error) {
			if len(args) > 4 && args[3] == "dumpsys" {
				return []byte(dumpsysDeclaring), nil
			}
			return nil, nil
		}}
	}
	run := func(h *fakeHost, args map[string]any) string {
		t.Helper()
		text, isErr := resultOf(t, (&Server{hostRunner: h}).setPermissions(1, rawArgs(t, args)))
		if isErr {
			t.Fatalf("error: %s", text)
		}
		return text
	}
	base := func(perm, action string) map[string]any {
		return map[string]any{"device": "emulator-5554", "app": "com.example.app", "permission": perm, "action": action}
	}

	t.Run("android, not declared", func(t *testing.T) {
		text := run(dumpHost(), base("microphone", "reset"))
		if strings.Contains(text, "the OS asks again") || !strings.Contains(text, "reset: RECORD_AUDIO") ||
			!strings.Contains(text, "com.example.app does not declare RECORD_AUDIO") {
			t.Errorf("text:\n%s", text)
		}
	})
	t.Run("android, declared", func(t *testing.T) {
		text := run(dumpHost(), base("camera", "reset"))
		if strings.Contains(text, "does not declare") || !strings.Contains(text, "asked the next time it requests it") {
			t.Errorf("text:\n%s", text)
		}
	})
	t.Run("android, the manifest cannot be read", func(t *testing.T) {
		h := &fakeHost{reply: func(name string, args []string) ([]byte, error) {
			if len(args) > 4 && args[3] == "dumpsys" {
				return nil, errors.New("adb: device offline")
			}
			return nil, nil
		}}
		text := run(h, base("camera", "reset"))
		if !strings.Contains(text, "was not checked") || strings.Contains(text, "does not declare") {
			t.Errorf("text:\n%s", text)
		}
	})
	t.Run("android all makes no manifest call", func(t *testing.T) {
		h := dumpHost()
		run(h, base("all", "reset"))
		for _, c := range h.calls {
			if strings.Contains(c, "dumpsys") {
				t.Errorf("all asked for the manifest: %s", c)
			}
		}
	})
	t.Run("a failed reset adds no promise", func(t *testing.T) {
		h := &fakeHost{reply: func(name string, args []string) ([]byte, error) {
			return []byte("Exception occurred while executing 'revoke': SecurityException"), nil
		}}
		text, _ := resultOf(t, (&Server{hostRunner: h}).setPermissions(1, rawArgs(t, base("camera", "reset"))))
		if strings.Contains(text, "not asked yet") {
			t.Errorf("a reset that did not apply promised something:\n%s", text)
		}
	})
	t.Run("grant has no reset note", func(t *testing.T) {
		text := run(dumpHost(), base("camera", "grant"))
		if strings.Contains(text, "not asked yet") {
			t.Errorf("text:\n%s", text)
		}
	})
	t.Run("ios states the condition", func(t *testing.T) {
		text := run(&fakeHost{}, map[string]any{"device": testUDID, "app": "com.example.app", "permission": "camera", "action": "reset"})
		if strings.Contains(text, "the OS asks again") || !strings.Contains(text, "iOS asks the next time com.example.app requests it, and never if it does not") {
			t.Errorf("text:\n%s", text)
		}
	})
}

// set_permissions' description no longer promises that the OS prompts again.
func TestSetPermissionsDescriptionDoesNotOverpromiseReset(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "set_permissions" {
			continue
		}
		if strings.Contains(tool.Description, "prompts again") || !strings.Contains(tool.Description, "never if it does not") {
			t.Errorf("description:\n%s", tool.Description)
		}
		return
	}
	t.Fatal("set_permissions is not in tools")
}
