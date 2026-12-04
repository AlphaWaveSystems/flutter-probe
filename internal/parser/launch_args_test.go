package parser_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-178: kill / clear app data / open the app name another app, open the app takes launch arguments, clear keychain is its own step.
func TestLaunchArgsAndAppTargetsParse(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		verb      parser.ActionVerb
		appID     string
		args      []string
	}{
		{"open plain", `open the app`, parser.VerbOpen, "", nil},
		{"open with one argument", `open the app with "-ui_test"`, parser.VerbOpen, "", []string{"-ui_test"}},
		{"open with several arguments", `open the app with "-flag" "value" "k=v"`, parser.VerbOpen, "", []string{"-flag", "value", "k=v"}},
		{"open another app", `open the app "com.other.app"`, parser.VerbOpen, "com.other.app", nil},
		{"open another app with arguments", `open the app "com.other.app" with "-x"`, parser.VerbOpen, "com.other.app", []string{"-x"}},
		{"open app shorthand with arguments", `open app with "a"`, parser.VerbOpen, "", []string{"a"}},
		{"kill plain", `kill the app`, parser.VerbKill, "", nil},
		{"kill bare", `kill`, parser.VerbKill, "", nil},
		{"kill another app", `kill the app "com.other.app"`, parser.VerbKill, "com.other.app", nil},
		{"clear app data plain", `clear app data`, parser.VerbClearAppData, "", nil},
		{"clear app data of another app", `clear app data "com.other.app"`, parser.VerbClearAppData, "com.other.app", nil},
		{"clear keychain", `clear keychain`, parser.VerbClearKeychain, "", nil},
		{"clear keychain upper case", `CLEAR KEYCHAIN`, parser.VerbClearKeychain, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := firstTest(t, "  "+tc.src+"\n  tap \"After\"\n")
			if len(steps) != 2 {
				t.Fatalf("want 2 steps (the line ends at its newline), got %d: %+v", len(steps), steps)
			}
			a, ok := steps[0].(parser.ActionStep)
			if !ok || a.Verb != tc.verb || a.AppID != tc.appID || !reflect.DeepEqual(a.Args, tc.args) {
				t.Fatalf("step = %+v, want verb %q app %q args %v", steps[0], tc.verb, tc.appID, tc.args)
			}
		})
	}
}

func TestLaunchArgsErrors(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"with and no argument", `open the app with`, "at least one quoted launch argument"},
		{"with and another app and no argument", `open the app "com.x" with`, "at least one quoted launch argument"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parser.ParseFile("test \"t\"\n  " + tc.src + "\n")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// `clear` before a bare word is still a recipe call, and `clear` before a quoted text is still the clear-field step.
func TestClearKeychainKeepsOtherClearForms(t *testing.T) {
	prog, err := parser.ParseFile("recipe \"clear search\"\n  tap \"X\"\n\ntest \"t\"\n  clear search\n  clear \"Name\"\n  clear keychain\n")
	if err != nil {
		t.Fatal(err)
	}
	body := prog.Tests[0].Body
	if _, ok := body[0].(parser.RecipeCall); !ok {
		t.Errorf("clear search = %T, want a recipe call", body[0])
	}
	if a, ok := body[2].(parser.ActionStep); !ok || a.Verb != parser.VerbClearKeychain {
		t.Errorf("clear keychain = %+v", body[2])
	}
}
