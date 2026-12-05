package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// loadAndSaveEnv loads the form of dir, lets edit change it, and saves with the loaded form as the base, the way the window does.
func loadAndSaveEnv(t *testing.T, a *App, dir string, edit func(*WorkspaceSettings)) error {
	t.Helper()
	loaded, err := a.LoadWorkspaceSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	form := loaded
	form.Environment = copyEnvironment(loaded.Environment)
	form.Base = &loaded
	edit(&form)
	return inWS(a, dir).SaveWorkspaceSettings(dir, form)
}

func writeEnvYAML(t *testing.T, dir, text string) string {
	t.Helper()
	p := filepath.Join(dir, "probe.yaml")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// The environment editor writes the environment: block of probe.yaml, and a run reads it back as the file layer of ${NAME}.
func TestEnvironmentEditorWritesTheBlockARunReads(t *testing.T) {
	dir := t.TempDir()
	p := writeEnvYAML(t, dir, "# my project\nagent:\n  port: 48686 # keep\n\nenvironment:\n  USER_NAME: alice # who\n  OLD: gone\n")
	a := &App{}
	err := loadAndSaveEnv(t, a, dir, func(s *WorkspaceSettings) {
		s.Environment["USER_NAME"] = "bob"
		s.Environment["API_URL"] = "https://staging.example.test/v1"
		s.Environment["FLAG"] = "true" // a string that YAML would read as a boolean stays a string
		delete(s.Environment, "OLD")
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	text := string(raw)
	for _, keep := range []string{"# my project", "port: 48686 # keep"} {
		if !strings.Contains(text, keep) {
			t.Errorf("the edit lost %q:\n%s", keep, text)
		}
	}
	if strings.Contains(text, "OLD") {
		t.Errorf("a removed name is still in the file:\n%s", text)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"USER_NAME": "bob", "API_URL": "https://staging.example.test/v1", "FLAG": "true"}
	if !reflect.DeepEqual(cfg.Env, want) {
		t.Errorf("the run reads %v, want %v", cfg.Env, want)
	}
	loaded, _ := a.LoadWorkspaceSettings(dir)
	if !reflect.DeepEqual(loaded.Environment, want) {
		t.Errorf("the form shows %v, want %v", loaded.Environment, want)
	}
}

func TestEnvironmentEditorCreatesAndEmptiesTheBlock(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	// no probe.yaml yet: the save creates it
	if err := loadAndSaveEnv(t, a, dir, func(s *WorkspaceSettings) { s.Environment = map[string]string{"A": "1"} }); err != nil {
		t.Fatal(err)
	}
	if cfg, err := config.Load(dir); err != nil || cfg.Env["A"] != "1" {
		t.Fatalf("created file: %v, %v", cfg.Env, err)
	}
	// the last name removed takes the empty block with it
	if err := loadAndSaveEnv(t, a, dir, func(s *WorkspaceSettings) { s.Environment = nil }); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "probe.yaml"))
	if strings.Contains(string(raw), "environment") {
		t.Errorf("an empty block is left behind:\n%s", raw)
	}
}

func TestEnvironmentEditorRefusesWhatARunCannotRead(t *testing.T) {
	cases := []struct {
		name, key, value, want string
	}{
		{"a name with a dash", "MY-VAR", "x", "not valid"},
		{"a name that starts with a digit", "1X", "x", "not valid"},
		{"an empty name", "", "x", "not valid"},
		{"a value with a line break", "A", "x\ny: z", "one line"},
		{"a huge value", "A", strings.Repeat("v", maxEnvValueRunes+1), "longer than"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := writeEnvYAML(t, dir, "environment:\n  KEEP: 1\n")
			err := loadAndSaveEnv(t, &App{}, dir, func(s *WorkspaceSettings) { s.Environment[tc.key] = tc.value })
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if tc.value != "" && strings.Contains(err.Error(), tc.value) {
				t.Errorf("the error repeats the value: %v", err)
			}
			if raw, _ := os.ReadFile(p); string(raw) != "environment:\n  KEEP: 1\n" {
				t.Errorf("probe.yaml was written:\n%s", raw)
			}
		})
	}
}

// A name written by hand that is outside the rules does not block the save of another one.
func TestEnvironmentEditorOnlyHoldsWhatItWritesToTheRules(t *testing.T) {
	dir := t.TempDir()
	writeEnvYAML(t, dir, "environment:\n  odd-name: x\n")
	err := loadAndSaveEnv(t, &App{}, dir, func(s *WorkspaceSettings) { s.Environment["B"] = "2" })
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load(dir)
	if cfg.Env["B"] != "2" || cfg.Env["odd-name"] != "x" {
		t.Errorf("env = %v", cfg.Env)
	}
}

// A probe.yaml that changed under an open form is not overwritten for the names the form touches.
func TestEnvironmentEditorRefusesAChangeMadeElsewhere(t *testing.T) {
	dir := t.TempDir()
	p := writeEnvYAML(t, dir, "environment:\n  A: one\n")
	a := &App{}
	loaded, _ := a.LoadWorkspaceSettings(dir)
	writeEnvYAML(t, dir, "environment:\n  A: two\n") // an editor, git or another window
	form := loaded
	form.Environment = map[string]string{"A": "three"}
	form.Base = &loaded
	err := inWS(a, dir).SaveWorkspaceSettings(dir, form)
	if err == nil || !strings.Contains(err.Error(), "changed on disk") || !strings.Contains(err.Error(), "A") {
		t.Fatalf("err = %v", err)
	}
	if raw, _ := os.ReadFile(p); string(raw) != "environment:\n  A: two\n" {
		t.Errorf("probe.yaml was written:\n%s", raw)
	}
	// a name the form did not touch does not need the reload
	form.Environment = map[string]string{"A": "one", "B": "2"}
	form.Base = &loaded
	if err := inWS(a, dir).SaveWorkspaceSettings(dir, form); err != nil {
		t.Errorf("an untouched name blocked the save: %v", err)
	}
}

func TestEnvironmentChanges(t *testing.T) {
	set, drop, err := environmentChanges(
		map[string]string{"KEEP": "1", "NEW": "2", "CHANGED": "b"},
		map[string]string{"KEEP": "1", "CHANGED": "a", "GONE": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(set, map[string]string{"NEW": "2", "CHANGED": "b"}) || !reflect.DeepEqual(drop, []string{"GONE"}) {
		t.Errorf("set = %v, drop = %v", set, drop)
	}
}

// Values that YAML would read as something else, or that look like syntax, come back from the engine exactly as the form wrote them.
func TestEnvironmentEditorValuesSurviveYAML(t *testing.T) {
	values := []string{
		"a: b", "# not a comment", " leading", "trailing ", "'single'", `"double"`, "null", "~", "true", "0123", "1e3", "0x1F",
		"https://example.test/p?a=b&c=d#frag", "-", "- item", "[1, 2]", "{a: b}", "*alias", "&anchor", "!tag", "@at", "%pct", "|", ">", "",
		"päivää 日本語 😀", `back\slash`, "tab\there",
	}
	dir := t.TempDir()
	form := map[string]string{}
	for i, v := range values {
		form["V"+strings.Repeat("x", i%3)+string(rune('A'+i%26))+string(rune('a'+i/26))] = v
	}
	if err := loadAndSaveEnv(t, &App{}, dir, func(s *WorkspaceSettings) { s.Environment = form }); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Env, form) {
		for k, want := range form {
			if got := cfg.Env[k]; got != want {
				t.Errorf("%s: wrote %q, the run reads %q", k, want, got)
			}
		}
	}
}

// An environment: written as a flow mapping cannot be edited line by line: the save is refused and the file is left alone.
func TestEnvironmentEditorRefusesAFlowMapping(t *testing.T) {
	dir := t.TempDir()
	const text = "environment: {A: one}\n"
	p := writeEnvYAML(t, dir, text)
	err := loadAndSaveEnv(t, &App{}, dir, func(s *WorkspaceSettings) { s.Environment["B"] = "2" })
	if err == nil {
		t.Fatal("a flow mapping was edited")
	}
	if raw, _ := os.ReadFile(p); string(raw) != text {
		t.Errorf("probe.yaml was written:\n%s", raw)
	}
}

// A form that carries no Base (an older caller) is compared with the file as it is now: only the real difference is written.
func TestEnvironmentEditorWithoutABase(t *testing.T) {
	dir := t.TempDir()
	p := writeEnvYAML(t, dir, "environment:\n  A: one # keep\n  B: two\n")
	a := &App{}
	err := inWS(a, dir).SaveWorkspaceSettings(dir, WorkspaceSettings{AgentPort: 0, Environment: map[string]string{"A": "one", "B": "three"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "A: one # keep") || !strings.Contains(string(raw), "B: three") {
		t.Errorf("file:\n%s", raw)
	}
}

// The save of other fields leaves the environment block alone, and an environment save leaves the other fields alone.
func TestEnvironmentAndOtherFieldsDoNotTouchEachOther(t *testing.T) {
	dir := t.TempDir()
	p := writeEnvYAML(t, dir, "defaults:\n  timeout: 30s\nenvironment:\n  A: one\n")
	a := &App{}
	if err := loadAndSaveEnv(t, a, dir, func(s *WorkspaceSettings) { s.RetryFailedTests = 2 }); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := config.Load(dir); cfg.Env["A"] != "one" || cfg.Defaults.RetryFailedTests != 2 {
		t.Errorf("env %v retries %d", cfg.Env, cfg.Defaults.RetryFailedTests)
	}
	if err := loadAndSaveEnv(t, a, dir, func(s *WorkspaceSettings) { s.Environment["A"] = "two" }); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "timeout: 30s") || !strings.Contains(string(raw), "retry_failed_tests: 2") || !strings.Contains(string(raw), "A: two") {
		t.Errorf("file:\n%s", raw)
	}
}
