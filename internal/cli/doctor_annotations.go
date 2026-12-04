package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// The annotation checks of probe doctor. A project whose tests are Dart annotations (flutter_probe_annotation and
// flutter_probe_gen) gets its .probe files from `dart run build_runner build`, so three things can go wrong that a
// project with hand-written tests never meets: the generator is not set up, the generated files were never made, and CI
// runs probe test on files that are stale or missing. Every line here is a warning, never a required failure: probe test
// runs fine on committed generated files. A project that does not use the packages gets none of these lines.

const (
	annotationPkg = "flutter_probe_annotation"
	generatorPkg  = "flutter_probe_gen"
	buildRunner   = "build_runner"

	generateCommand = "dart run build_runner build"
	generatedDir    = "tests/generated"
	ciGuide         = "https://flutterprobe.dev/probescript/annotations/#ci"
)

// ciConfigGlobs are the CI files looked at, relative to the project root: GitHub Actions workflows and the single-file
// configurations of GitLab CI, Bitbucket Pipelines, Codemagic and CircleCI.
var ciConfigGlobs = []string{
	".github/workflows/*.yml",
	".github/workflows/*.yaml",
	".gitlab-ci.yml",
	"bitbucket-pipelines.yml",
	"codemagic.yaml",
	".circleci/config.yml",
}

// checkAnnotations returns the annotation lines of the report, or nothing when pubspec.yaml does not use the packages
// (or cannot be read: the project check of Flutter itself reports that).
func checkAnnotations(env doctorEnv) []doctorCheck {
	if env.readFile == nil {
		return nil
	}
	raw, err := env.readFile("pubspec.yaml")
	if err != nil {
		return nil
	}
	deps := pubspecDependencies(raw)
	if !deps[annotationPkg] && !deps[generatorPkg] {
		return nil
	}
	checks := []doctorCheck{checkAnnotationSetup(deps), checkGeneratedTests(env)}
	if ci, ok := checkGenerateInCI(env); ok {
		checks = append(checks, ci)
	}
	return checks
}

// pubspecDependencies is the set of package names under dependencies, dev_dependencies and dependency_overrides. A
// pubspec that does not parse gives an empty set.
func pubspecDependencies(raw []byte) map[string]bool {
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	set := map[string]bool{}
	for _, section := range []string{"dependencies", "dev_dependencies", "dependency_overrides"} {
		if m, ok := doc[section].(map[string]any); ok {
			for name := range m {
				set[name] = true
			}
		}
	}
	return set
}

// checkAnnotationSetup names the packages a project that writes annotations still needs: the annotations, the builder
// and build_runner, which runs the builder.
func checkAnnotationSetup(deps map[string]bool) doctorCheck {
	c := doctorCheck{name: "gen-pkgs"}
	var missing, fixes []string
	if !deps[annotationPkg] {
		missing = append(missing, annotationPkg)
		fixes = append(fixes, "dart pub add "+annotationPkg)
	}
	if !deps[generatorPkg] {
		missing = append(missing, generatorPkg)
		fixes = append(fixes, "dart pub add --dev "+generatorPkg)
	}
	if !deps[buildRunner] {
		missing = append(missing, buildRunner)
		fixes = append(fixes, "dart pub add --dev "+buildRunner)
	}
	if len(missing) == 0 {
		c.status, c.detail = "ok", "pubspec.yaml has "+annotationPkg+", "+generatorPkg+" and "+buildRunner
		return c
	}
	c.status, c.detail = "warn", "pubspec.yaml is missing "+strings.Join(missing, ", ")+" (needed to generate tests from annotations)"
	c.hint = strings.Join(fixes, " && ")
	return c
}

// checkGeneratedTests looks for the files the builder writes. Having none means the builder has not run in this checkout
// (or no class has an annotation yet).
func checkGeneratedTests(env doctorEnv) doctorCheck {
	c := doctorCheck{name: "gen-files"}
	files, err := env.tests(generatedDir)
	if err != nil || len(files) == 0 {
		c.status, c.detail = "warn", "no .probe files under "+generatedDir+"/"
		c.hint = "run `" + generateCommand + "`; if it writes nothing, no class has a @ProbeSuite, @ProbeTest or @ProbeRecipe annotation yet"
		return c
	}
	c.status, c.detail = "ok", fmt.Sprintf("%d generated test file(s) under %s/", len(files), generatedDir)
	return c
}

// checkGenerateInCI reads the CI files of the project. It says nothing (ok false) when there are none, because a project
// that has no CI has nothing to fix here. The check is text only: it looks for build_runner and, when the generated files
// are committed, for a git diff or git status in the same file. It does not run or understand the workflow.
func checkGenerateInCI(env doctorEnv) (doctorCheck, bool) {
	if env.glob == nil {
		return doctorCheck{}, false
	}
	var files []string
	for _, pattern := range ciConfigGlobs {
		if m, err := env.glob(pattern); err == nil {
			files = append(files, m...)
		}
	}
	if len(files) == 0 {
		return doctorCheck{}, false
	}
	c := doctorCheck{name: "gen-ci"}

	var generating []string // CI files that run build_runner
	drift := false          // one of them also compares the generated files with what is committed
	for _, f := range files {
		b, err := env.readFile(f)
		if err != nil {
			continue
		}
		text := string(b)
		if !strings.Contains(text, buildRunner) {
			continue
		}
		generating = append(generating, filepath.ToSlash(f))
		if strings.Contains(text, "git diff") || strings.Contains(text, "git status") {
			drift = true
		}
	}

	if len(generating) == 0 {
		c.status, c.detail = "warn", fmt.Sprintf("no CI file runs %s (looked at %d)", buildRunner, len(files))
		c.hint = "add a step that runs `" + generateCommand + "` before probe test; see " + ciGuide
		return c, true
	}
	if !gitignores(env, generatedDir) && !drift {
		c.status, c.detail = "warn", fmt.Sprintf("%s runs %s, but nothing fails the build when committed %s/ differs from the generated files", generating[0], buildRunner, generatedDir)
		c.hint = "after the generate step, fail on `git status --porcelain -- " + generatedDir + "`, or add " + generatedDir + "/ to .gitignore; see " + ciGuide
		return c, true
	}
	c.status, c.detail = "ok", generating[0]+" runs "+buildRunner
	return c, true
}

// gitignores reports whether .gitignore lists dir itself (with or without a leading or trailing slash, or a wildcard
// for its contents). It does not evaluate the full gitignore syntax.
func gitignores(env doctorEnv, dir string) bool {
	b, err := env.readFile(".gitignore")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), "\r"))
		line = strings.TrimPrefix(line, "/")
		line = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(line, "*"), "*"), "/")
		if line == dir {
			return true
		}
	}
	return false
}
