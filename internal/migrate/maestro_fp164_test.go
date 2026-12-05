package migrate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/migrate"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

func TestConvertYAML_InlineRunFlowFP164(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML("- runFlow:\n    label: Sign in\n    commands:\n      - tapOn: \"Login\"\n      - tapOn: \"Go\"\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Sign in", "tap on \"Login\"", "tap on \"Go\""} {
		if !strings.Contains(probe, want) {
			t.Errorf("missing %q:\n%s", want, probe)
		}
	}
	if strings.Contains(probe, "TODO") || len(warns) != 0 {
		t.Errorf("inline commands convert cleanly: %v\n%s", warns, probe)
	}
	if _, err := parser.ParseFile(probe); err != nil {
		t.Errorf("strict parse: %v\n%s", err, probe)
	}
	// FP-260: inline commands with env are no longer dropped with a warning; they become a recipe called with the env as named arguments
	probe, warns, _ = migrate.ConvertYAML("- runFlow:\n    env:\n      A: b\n    commands:\n      - tapOn: \"Go\"\n")
	if len(warns) != 0 || !strings.Contains(probe, `with A="b"`) {
		t.Errorf("inline env should be passed on without a warning: %v\n%s", warns, probe)
	}
}

func TestConvertYAML_FlowEnvWarnsFP164(t *testing.T) {
	probe, warns, err := migrate.ConvertYAML("appId: a.b\nenv:\n  USER: bob\n  PASS: secret1\n---\n- tapOn: \"${USER}\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(probe, "secret1") || strings.Contains(strings.Join(warns, ";"), "secret1") {
		t.Errorf("env values must not be copied")
	}
	if !strings.Contains(strings.Join(warns, ";"), "PASS, USER") {
		t.Errorf("warning should name the env keys: %v", warns)
	}
}

func TestConvertFile_SameNamedHelpersFP164(t *testing.T) {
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
	w("auth/login.yaml", "- tapOn: \"Auth\"\n")
	w("shop/login.yaml", "- tapOn: \"Shop\"\n")
	w("flows/a.yaml", "- runFlow: ../auth/login.yaml\n- runFlow: ../shop/login.yaml\n")
	files, err := migrate.DiscoverYAMLFiles([]string{filepath.Join(dir, "in")})
	if err != nil {
		t.Fatal(err)
	}
	opts := migrate.Options{RecipeFiles: migrate.RunFlowTargets(files)}
	out := filepath.Join(dir, "out")
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f.Path), ".yaml")
		if _, err := migrate.ConvertFileWith(f.Path, filepath.Join(out, f.RelDir, base+".probe"), opts); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	auth, shop, a := read("auth/login.probe"), read("shop/login.probe"), read("flows/a.probe")
	if !strings.Contains(auth, `recipe "flow auth login"`) || !strings.Contains(shop, `recipe "flow shop login"`) {
		t.Errorf("recipes must be qualified by folder:\n%s\n%s", auth, shop)
	}
	for _, want := range []string{"flow auth login\n", "flow shop login\n", `use "../auth/login.probe"`, `use "../shop/login.probe"`} {
		if !strings.Contains(a, want) {
			t.Errorf("caller missing %q:\n%s", want, a)
		}
	}
}

func TestConvertFile_SingleFileDanglingUseWarnsFP164(t *testing.T) {
	dir := t.TempDir()
	flow := filepath.Join(dir, "a.yaml")
	if err := os.WriteFile(flow, []byte("- runFlow: helper.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	r, wr, _ := os.Pipe()
	os.Stdout = wr
	_, err := migrate.ConvertFile(flow, filepath.Join(dir, "a.probe"))
	wr.Close()
	os.Stdout = old
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	if !strings.Contains(string(buf[:n]), "not converted by this run") {
		t.Errorf("single file with a runFlow should warn about the dangling use: %q", buf[:n])
	}
}
