package migrate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// FP-260: runFlow env becomes the named arguments of the recipe call, and inline commands that get env become a recipe of their own.
func TestConvertYAML_RunFlowEnvFP260(t *testing.T) {
	tests := []struct {
		name      string
		yaml      string
		want      []string // each must appear in the output
		wantNot   []string
		wantWarns []string // each must appear in the joined warnings
		noWarns   bool
	}{
		{
			name: "inline commands with env become a recipe called with named arguments",
			yaml: "- runFlow:\n    env:\n      USER: bob\n      PASS: \"${SECRET}\"\n    commands:\n      - tapOn: \"${USER}\"\n",
			want: []string{
				"recipe \"inline flow",
				"tap on \"${USER}\"",
				"with PASS=\"${SECRET}\" USER=\"bob\"",
			},
			wantNot: []string{"dropped"},
			noWarns: true,
		},
		{
			name:    "inline commands without env stay inline",
			yaml:    "- runFlow:\n    commands:\n      - tapOn: \"Go\"\n",
			want:    []string{"tap on \"Go\""},
			wantNot: []string{"recipe \"inline"},
			noWarns: true,
		},
		{
			name: "a label stays a comment before the call",
			yaml: "- runFlow:\n    label: Sign in\n    env:\n      A: b\n    commands:\n      - tapOn: \"Go\"\n",
			want: []string{"# Sign in\n  inline flow 1 with A=\"b\""},
		},
		{
			name: "numbers and booleans are passed as text",
			yaml: "- runFlow:\n    env:\n      N: 3\n      OK: true\n    commands:\n      - tapOn: \"Go\"\n",
			want: []string{"with N=\"3\" OK=\"true\""},
		},
		{
			name:      "an env name a recipe argument cannot have is dropped with a warning",
			yaml:      "- runFlow:\n    env:\n      bad-name: x\n      GOOD: y\n    commands:\n      - tapOn: \"Go\"\n",
			want:      []string{"with GOOD=\"y\""},
			wantNot:   []string{"bad-name="},
			wantWarns: []string{"bad-name"},
		},
		{
			name:      "an env value that is not text is dropped with a warning",
			yaml:      "- runFlow:\n    env:\n      L:\n        - a\n    commands:\n      - tapOn: \"Go\"\n",
			wantWarns: []string{"L is not text"},
		},
		{
			name: "a conditional runFlow with commands keeps its env",
			yaml: "- runFlow:\n    when:\n      visible: \"Login\"\n    env:\n      USER: bob\n    commands:\n      - tapOn: \"${USER}\"\n",
			want: []string{"if \"Login\" appears\n    inline flow 1 with USER=\"bob\""},
		},
	}
	for _, tc := range tests {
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
			for _, w := range tc.wantNot {
				if strings.Contains(probe, w) || strings.Contains(strings.Join(warns, ";"), w) {
					t.Errorf("must not contain %q:\n%s\nwarnings: %v", w, probe, warns)
				}
			}
			for _, w := range tc.wantWarns {
				if !strings.Contains(strings.Join(warns, ";"), w) {
					t.Errorf("warning missing %q: %v", w, warns)
				}
			}
			if tc.noWarns {
				for _, w := range warns {
					if strings.Contains(w, "runFlow") {
						t.Errorf("unexpected runFlow warning: %q", w)
					}
				}
			}
			if _, err := parser.ParseFile(probe); err != nil {
				t.Errorf("the output must parse with the strict parser: %v\n%s", err, probe)
			}
		})
	}
}

// The call the converter writes reaches the recipe it defines: the parser reads the name and the named arguments, and the recipe is in the same file.
func TestConvertYAML_InlineRecipeIsCalledByItsNameFP260(t *testing.T) {
	probe, _, err := migrate.ConvertYAML("- runFlow:\n    env:\n      USER: bob\n    commands:\n      - tapOn: \"Go\"\n- runFlow:\n    env:\n      USER: eve\n    commands:\n      - tapOn: \"Stop\"\n")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := parser.ParseFile(probe)
	if err != nil {
		t.Fatalf("%v\n%s", err, probe)
	}
	if len(prog.Recipes) != 2 || prog.Recipes[0].Name == prog.Recipes[1].Name {
		t.Fatalf("want two recipes with different names, got %+v", prog.Recipes)
	}
	var calls []parser.RecipeCall
	for _, s := range prog.Tests[0].Body {
		if rc, ok := s.(parser.RecipeCall); ok {
			calls = append(calls, rc)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("want two recipe calls, got %d:\n%s", len(calls), probe)
	}
	for i, rc := range calls {
		if len(rc.Named) != 1 || rc.Named[0].Name != "USER" {
			t.Errorf("call %d: named = %+v", i, rc.Named)
		}
		stripped := strings.TrimSuffix(rc.Name, " with")
		if stripped != prog.Recipes[i].Name {
			t.Errorf("call %d name %q does not reach recipe %q", i, rc.Name, prog.Recipes[i].Name)
		}
	}
}

// runFlow of a file with env passes the values to the converted helper, which reads them as ${NAME}.
func TestConvertFile_RunFlowFileEnvFP260(t *testing.T) {
	dir := t.TempDir()
	w := func(rel, body string) {
		p := filepath.Join(dir, "in", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("helpers/login.yaml", "- tapOn: \"${USER}\"\n")
	w("flows/a.yaml", "- runFlow:\n    file: ../helpers/login.yaml\n    env:\n      USER: bob\n- runFlow:\n    when:\n      visible: \"Welcome\"\n    file: ../helpers/login.yaml\n    env:\n      USER: eve\n")
	files, err := migrate.DiscoverYAMLFiles([]string{filepath.Join(dir, "in")})
	if err != nil {
		t.Fatal(err)
	}
	opts := migrate.OptionsFor(files)
	out := filepath.Join(dir, "out")
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f.Path), ".yaml")
		if _, err := migrate.ConvertFileWith(f.Path, filepath.Join(out, f.RelDir, base+".probe"), opts); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(out, "flows", "a.probe"))
	if err != nil {
		t.Fatal(err)
	}
	flow := string(b)
	for _, want := range []string{"flow login with USER=\"bob\"", "if \"Welcome\" appears\n    flow login with USER=\"eve\""} {
		if !strings.Contains(flow, want) {
			t.Errorf("missing %q in:\n%s", want, flow)
		}
	}
	if strings.Contains(flow, "dropped") {
		t.Errorf("env must not be reported as dropped:\n%s", flow)
	}
	if _, err := parser.ParseFile(flow); err != nil {
		t.Errorf("strict parse: %v\n%s", err, flow)
	}
}

// A ${NAME} reference in a selector is text to fill in, not a regular expression: it is written as the plain text step it is.
func TestConvertYAML_EnvReferenceInSelectorIsNotARegexFP260(t *testing.T) {
	for _, in := range []string{"${USER}", "Hi ${USER}!"} {
		probe, warns, err := migrate.ConvertYAML("- tapOn: \"" + in + "\"\n")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(probe, "tap on \""+in+"\"") || strings.Contains(probe, "regex") || strings.Contains(probe, "TODO") {
			t.Errorf("%q should stay a plain text selector:\n%s", in, probe)
		}
		for _, w := range warns {
			if strings.Contains(w, "regex") {
				t.Errorf("%q: unexpected regex warning %q", in, w)
			}
		}
	}
	// a real regex character next to a reference is still a regex
	probe, _, _ := migrate.ConvertYAML("- tapOn: \"${USER}.*Done|x\"\n")
	if strings.Contains(probe, "tap on \"${USER}") && !strings.Contains(probe, "TODO") && !strings.Contains(probe, "regex") {
		t.Errorf("an alternation must not become plain text:\n%s", probe)
	}
}
