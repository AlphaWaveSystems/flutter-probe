package cli

import (
	"context"
	"os"
	"path"
	"sort"
	"strings"
	"testing"
)

// annotationEnv is a healthy project (see healthyDoctorFixture) with a fake file tree for pubspec.yaml, .gitignore and the
// CI files, and with the given .probe files under tests/generated/.
func annotationEnv(files map[string]string, generated []string) doctorEnv {
	env := healthyDoctorFixture().env()
	env.readFile = func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, os.ErrNotExist
	}
	env.glob = func(pattern string) ([]string, error) {
		var out []string
		for p := range files {
			if ok, _ := path.Match(pattern, p); ok {
				out = append(out, p)
			}
		}
		sort.Strings(out)
		return out, nil
	}
	env.tests = func(dir string) ([]string, error) {
		if dir == generatedDir {
			return generated, nil
		}
		return []string{"tests/login.probe"}, nil
	}
	return env
}

const (
	pubspecReady = "name: app\ndependencies:\n  flutter_probe_annotation: ^0.9.9\ndev_dependencies:\n  flutter_probe_gen: ^0.9.9\n  build_runner: ^2.15.0\n"
	ciGenerate   = "steps:\n  - run: dart run build_runner build\n"
	ciGenDrift   = ciGenerate + "  - run: git status --porcelain -- tests/generated\n"
)

// Every annotation line, by name, for a project. A project that does not use the packages gets none; one that does gets
// a line for the setup, the generated files and (when it has CI files) the CI step, each with a fix when it is not ok.
func TestDoctorAnnotationChecks(t *testing.T) {
	generated := []string{"tests/generated/login.probe"}
	cases := []struct {
		name      string
		files     map[string]string
		generated []string
		want      map[string]string // check name -> status; a name that is absent from want must not be in the report
	}{
		{"no pubspec", map[string]string{}, nil, map[string]string{}},
		{"pubspec without the packages", map[string]string{"pubspec.yaml": "name: app\ndependencies:\n  flutter:\n    sdk: flutter\n"}, nil, map[string]string{}},
		{"pubspec that does not parse", map[string]string{"pubspec.yaml": "dependencies: [unclosed"}, nil, map[string]string{}},
		{"set up, generated, no CI files", map[string]string{"pubspec.yaml": pubspecReady}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok"}},
		{"build_runner missing", map[string]string{"pubspec.yaml": "dependencies:\n  flutter_probe_annotation: ^0.9.9\ndev_dependencies:\n  flutter_probe_gen: ^0.9.9\n"}, generated,
			map[string]string{"gen-pkgs": "warn", "gen-files": "ok"}},
		{"only the generator named", map[string]string{"pubspec.yaml": "dev_dependencies:\n  flutter_probe_gen: ^0.9.9\n"}, generated,
			map[string]string{"gen-pkgs": "warn", "gen-files": "ok"}},
		{"a package under dependency_overrides counts", map[string]string{"pubspec.yaml": "dependencies:\n  flutter_probe_annotation: ^0.9.9\ndev_dependencies:\n  flutter_probe_gen: ^0.9.9\n  build_runner: any\ndependency_overrides:\n  flutter_probe_annotation:\n    path: ../probe_annotation\n"}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok"}},
		{"nothing generated yet", map[string]string{"pubspec.yaml": pubspecReady}, nil,
			map[string]string{"gen-pkgs": "ok", "gen-files": "warn"}},
		{"CI that never runs build_runner", map[string]string{"pubspec.yaml": pubspecReady, ".github/workflows/ci.yml": "steps:\n  - run: probe test tests/\n"}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "warn"}},
		{"CI generates, committed files, no comparison", map[string]string{"pubspec.yaml": pubspecReady, ".github/workflows/ci.yml": ciGenerate}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "warn"}},
		{"CI generates and compares with git status", map[string]string{"pubspec.yaml": pubspecReady, ".github/workflows/ci.yml": ciGenDrift}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "ok"}},
		{"CI generates and compares with git diff", map[string]string{"pubspec.yaml": pubspecReady, ".github/workflows/ci.yaml": ciGenerate + "  - run: git diff --exit-code tests/generated\n"}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "ok"}},
		{"generated folder is git-ignored, CI generates", map[string]string{"pubspec.yaml": pubspecReady, ".gitignore": "build/\n/tests/generated/\n", ".github/workflows/ci.yml": ciGenerate}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "ok"}},
		{"generated folder is git-ignored with a wildcard, CI generates", map[string]string{"pubspec.yaml": pubspecReady, ".gitignore": "tests/generated/**\r\n", ".gitlab-ci.yml": ciGenerate}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "ok"}},
		{"another folder is git-ignored", map[string]string{"pubspec.yaml": pubspecReady, ".gitignore": "tests/generated_old/\n", ".github/workflows/ci.yml": ciGenerate}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "warn"}},
		{"one of two CI files generates", map[string]string{"pubspec.yaml": pubspecReady, ".github/workflows/a.yml": "steps:\n  - run: probe test\n", ".github/workflows/b.yml": ciGenDrift}, generated,
			map[string]string{"gen-pkgs": "ok", "gen-files": "ok", "gen-ci": "ok"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checks := runDoctorChecks(context.Background(), annotationEnv(c.files, c.generated), "")
			got := map[string]doctorCheck{}
			for _, ch := range checks {
				got[ch.name] = ch
			}
			for _, name := range []string{"gen-pkgs", "gen-files", "gen-ci"} {
				want, expected := c.want[name]
				ch, present := got[name]
				switch {
				case expected && !present:
					t.Errorf("no %q line, want %q (checks: %+v)", name, want, checks)
				case !expected && present:
					t.Errorf("unexpected %q line: %+v", name, ch)
				case expected && ch.status != want:
					t.Errorf("%s = %q (%s), want %q", name, ch.status, ch.detail, want)
				case expected && ch.status != "ok" && ch.hint == "":
					t.Errorf("%s is %q and has no fix", name, ch.status)
				}
			}
			if n := doctorFailures(checks); n != 0 {
				t.Errorf("annotation lines are warnings and must not fail the command, got %d failure(s): %+v", n, checks)
			}
		})
	}
}

// The fix for a missing package is a command that adds exactly the missing ones, and the CI fixes name the example file and
// the generate command, so the report alone says what to do.
func TestDoctorAnnotationFixesNameTheCommand(t *testing.T) {
	missing := runDoctorChecks(context.Background(), annotationEnv(map[string]string{"pubspec.yaml": "dev_dependencies:\n  flutter_probe_gen: ^0.9.9\n"}, nil), "")
	var setup, gen doctorCheck
	for _, c := range missing {
		switch c.name {
		case "gen-pkgs":
			setup = c
		case "gen-files":
			gen = c
		}
	}
	if !strings.Contains(setup.hint, "dart pub add flutter_probe_annotation") || !strings.Contains(setup.hint, "dart pub add --dev build_runner") || strings.Contains(setup.hint, "dart pub add --dev flutter_probe_gen") {
		t.Errorf("setup fix = %q", setup.hint)
	}
	if !strings.Contains(gen.hint, generateCommand) {
		t.Errorf("generated fix = %q", gen.hint)
	}

	ci := runDoctorChecks(context.Background(), annotationEnv(map[string]string{"pubspec.yaml": pubspecReady, ".github/workflows/ci.yml": "steps: []\n"}, []string{"tests/generated/a.probe"}), "")
	for _, c := range ci {
		if c.name == "gen-ci" && (!strings.Contains(c.hint, generateCommand) || !strings.Contains(c.hint, ciGuide)) {
			t.Errorf("CI fix = %q", c.hint)
		}
	}
}

// A project that does not use the packages keeps the report it had: the five checks, no annotation line.
func TestDoctorWithoutAnnotationsKeepsTheReport(t *testing.T) {
	checks := runDoctorChecks(context.Background(), healthyDoctorFixture().env(), "")
	if len(checks) != 5 {
		t.Errorf("want the 5 existing checks, got %d: %+v", len(checks), checks)
	}
}

func TestGitignoresMatchesOnlyTheFolder(t *testing.T) {
	cases := []struct {
		gitignore string
		want      bool
	}{
		{"tests/generated\n", true},
		{"tests/generated/\n", true},
		{"/tests/generated/\n", true},
		{"tests/generated/*\n", true},
		{"tests/generated/**\n", true},
		{"  tests/generated  \n", true},
		{"tests/generated_old/\n", false},
		{"tests/\n", false},
		{"# tests/generated\n", false},
		{"", false},
	}
	for _, c := range cases {
		env := doctorEnv{readFile: func(string) ([]byte, error) { return []byte(c.gitignore), nil }}
		if got := gitignores(env, generatedDir); got != c.want {
			t.Errorf("gitignores(%q) = %v, want %v", c.gitignore, got, c.want)
		}
	}
}
