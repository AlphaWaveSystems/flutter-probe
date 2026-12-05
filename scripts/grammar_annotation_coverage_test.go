package scripts

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// FP-225: the annotation DSL (probe_annotation step classes, written by probe_gen) must not drift behind the language.
// Every statement production of the ProbeScript grammar (website/src/content/docs/probescript/grammar.md, the "-step"
// productions that are not a plain choice between other productions) is either
//
//   - mapped to the step class or classes that write it, in probe_gen/test/grammar_annotation_map.txt
//     (`production | StepClass[, StepClass...]`), or
//   - listed with a reason in probe_gen/test/grammar_exclusions.txt (`production | reason`): a form with no class yet,
//     or a form a class covers only in part (the missing part is named).
//
// An entry that no longer matches the sources fails too: a mapped class that does not exist, a production that is not
// in the grammar any more, a production that is both mapped and excluded, a line without a reason, a repeated line.

const (
	grammarPageRel     = "website/src/content/docs/probescript/grammar.md"
	annotationStepsRel = "probe_annotation/lib/src/steps.dart"
	annotationSelsRel  = "probe_annotation/lib/src/selectors.dart" // FP-242: selector forms (match modes, scopes) are classes here
	annotationMapRel   = "probe_gen/test/grammar_annotation_map.txt"
	exclusionsRel      = "probe_gen/test/grammar_exclusions.txt"
)

var (
	ebnfFenceRe   = regexp.MustCompile("(?s)```ebnf\\n(.*?)```")
	ebnfCommentRe = regexp.MustCompile(`(?s)\(\*.*?\*\)`)
	ebnfSpecialRe = regexp.MustCompile(`\?[^?]*\?`)
	ebnfRuleRe    = regexp.MustCompile(`^([a-zA-Z][A-Za-z0-9-]*) =(.*)$`)
	ebnfChoiceRe  = regexp.MustCompile(`^\s*[a-z][a-z0-9-]*(?:\s*\|\s*[a-z][a-z0-9-]*)*\s*$`)
	dartClassRe   = regexp.MustCompile(`(?m)^(?:sealed |abstract )?class (\w+)`)
)

// grammarRules reads the productions of the ```ebnf blocks: name -> right-hand side.
func grammarRules(md string) (map[string]string, error) {
	var all strings.Builder
	for _, m := range ebnfFenceRe.FindAllStringSubmatch(md, -1) {
		all.WriteString(m[1])
		all.WriteString("\n")
	}
	text := ebnfCommentRe.ReplaceAllString(all.String(), " ")
	text = ebnfSpecialRe.ReplaceAllString(text, " ")
	text = strings.ReplaceAll(text, `'"'`, " ")
	rules := map[string]string{}
	for _, chunk := range strings.Split(text, ";") {
		chunk = strings.Join(strings.Fields(chunk), " ")
		if chunk == "" {
			continue
		}
		m := ebnfRuleRe.FindStringSubmatch(chunk)
		if m == nil {
			return nil, fmt.Errorf("cannot read the EBNF production that starts %q", chunk[:min(len(chunk), 60)])
		}
		if _, dup := rules[m[1]]; dup {
			return nil, fmt.Errorf("production %q is defined twice", m[1])
		}
		rules[m[1]] = m[2]
	}
	if len(rules) < 50 {
		return nil, fmt.Errorf("only %d productions were read: the grammar page layout changed", len(rules))
	}
	return rules, nil
}

// pairLines reads `left | right` lines (blank lines and # comments skipped). Repeated left parts are reported.
func pairLines(name, text string) (map[string]string, []string) {
	var problems []string
	out := map[string]string{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		left, right, ok := strings.Cut(line, "|")
		left, right = strings.TrimSpace(left), strings.TrimSpace(right)
		if !ok || left == "" || right == "" {
			problems = append(problems, fmt.Sprintf("%s:%d: %q is not `<production> | <value>` with both parts filled", name, i+1, line))
			continue
		}
		if _, dup := out[left]; dup {
			problems = append(problems, fmt.Sprintf("%s:%d: %q is listed twice", name, i+1, left))
			continue
		}
		out[left] = right
	}
	return out, problems
}

// checkAnnotationCoverage returns every way the four sources disagree; none means they agree.
func checkAnnotationCoverage(grammarMD, stepsDart, mapText, exclusionText string) []string {
	rules, err := grammarRules(grammarMD)
	if err != nil {
		return []string{"grammar.md: " + err.Error()}
	}
	classes := map[string]bool{}
	for _, m := range dartClassRe.FindAllStringSubmatch(stepsDart, -1) {
		classes[m[1]] = true
	}
	if len(classes) < 40 {
		return []string{fmt.Sprintf("steps.dart: only %d classes were read: the pattern no longer matches", len(classes))}
	}

	mapped, problems := pairLines(annotationMapRel, mapText)
	excluded, more := pairLines(exclusionsRel, exclusionText)
	problems = append(problems, more...)

	for prod, list := range mapped {
		if _, ok := rules[prod]; !ok {
			problems = append(problems, fmt.Sprintf("%s: %q is not a production of grammar.md any more (remove or rename the line)", annotationMapRel, prod))
		}
		for _, c := range strings.Split(list, ",") {
			c = strings.TrimSpace(c)
			if !classes[c] {
				problems = append(problems, fmt.Sprintf("%s: %q maps to %q, which is not a class in steps.dart or selectors.dart", annotationMapRel, prod, c))
			}
		}
	}
	for prod := range excluded {
		if _, ok := rules[prod]; !ok {
			problems = append(problems, fmt.Sprintf("%s: %q is not a production of grammar.md any more (remove the line)", exclusionsRel, prod))
		}
		if _, both := mapped[prod]; both {
			problems = append(problems, fmt.Sprintf("%q is both mapped in %s and excluded in %s: keep one (a part that is missing is its own exclusion entry)", prod, annotationMapRel, exclusionsRel))
		}
	}
	for prod, rhs := range rules {
		if !strings.HasSuffix(prod, "-step") || ebnfChoiceRe.MatchString(rhs) {
			continue // not a statement, or a plain choice between other productions (its alternatives are checked)
		}
		_, isMapped := mapped[prod]
		_, isExcluded := excluded[prod]
		if !isMapped && !isExcluded {
			problems = append(problems, fmt.Sprintf("production %q has no annotation form: map it to a step class in %s, or list it with a reason in %s", prod, annotationMapRel, exclusionsRel))
		}
	}
	sort.Strings(problems)
	return problems
}

func TestEveryGrammarProductionHasAnAnnotationFormOrAnExclusion(t *testing.T) {
	grammar := readRepoFile(t, grammarPageRel)
	steps := readRepoFile(t, annotationStepsRel) + "\n" + readRepoFile(t, annotationSelsRel)
	mapText := readRepoFile(t, annotationMapRel)
	excl := readRepoFile(t, exclusionsRel)
	for _, p := range checkAnnotationCoverage(grammar, steps, mapText, excl) {
		t.Error(p)
	}
}

// The check must itself fail for each kind of drift. Each case edits an in-memory copy of one source and names the text
// the failure has to contain; the unedited sources pass (TestEvery... above), so a case that does not fail means the
// check has gone blind.
func TestGrammarAnnotationCoverageCatchesDrift(t *testing.T) {
	grammar := readRepoFile(t, grammarPageRel)
	steps := readRepoFile(t, annotationStepsRel) + "\n" + readRepoFile(t, annotationSelsRel)
	mapText := readRepoFile(t, annotationMapRel)
	excl := readRepoFile(t, exclusionsRel)

	if p := checkAnnotationCoverage(grammar, steps, mapText, excl); len(p) != 0 {
		t.Fatalf("the repository sources must pass before the mutations mean anything: %v", p)
	}
	// A new statement production added to the first ebnf block of the page.
	withFake := strings.Replace(grammar, "```ebnf\n", "```ebnf\nfake-gesture-step = \"gesture\" , NEWLINE ;\n", 1)

	cases := []struct {
		name                       string
		grammar, steps, mapT, excl string
		want                       string
	}{
		{"a new production with neither form", withFake, steps, mapText, excl, `"fake-gesture-step" has no annotation form`},
		{"a mapped production that left the grammar", grammar, steps, mapText + "gone-step | Tap\n", excl, `"gone-step" is not a production`},
		{"a mapped class that does not exist", grammar, steps, strings.Replace(mapText, "tap-step | Tap\n", "tap-step | NoSuchTapClass\n", 1), excl, `"NoSuchTapClass", which is not a class`},
		{"a class that does not exist in a list", grammar, steps, strings.Replace(mapText, "| See, SeeAnyOf", "| See, Missing", 1), excl, `"Missing", which is not a class`},
		{"an exclusion that left the grammar", grammar, steps, mapText, excl + "gone-step | no class\n", `"gone-step" is not a production`},
		{"an exclusion that is also mapped", grammar, steps, mapText, excl + "tap-step | no class\n", `"tap-step" is both mapped`},
		{"an exclusion without a reason", grammar, steps, mapText, excl + "fail-step |\n", "not `<production> | <value>`"},
		{"a repeated mapping", grammar, steps, mapText + "tap-step | Tap\n", excl, `"tap-step" is listed twice`},
		{"a mapped step is dropped", grammar, steps, strings.Replace(mapText, "toggle-step | Toggle\n", "", 1), excl, `"toggle-step" has no annotation form`},
		{"a class is removed from the sources", grammar, strings.Replace(steps, "class Toggle extends Step", "class Flip extends Step", 1), mapText, excl, `"Toggle", which is not a class`},
		{"a production moved from the map to the exclusions", grammar, steps, strings.Replace(mapText, "travel-step | Travel\n", "", 1), excl, `"travel-step" has no annotation form`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			problems := checkAnnotationCoverage(c.grammar, c.steps, c.mapT, c.excl)
			for _, p := range problems {
				if strings.Contains(p, c.want) {
					return
				}
			}
			t.Errorf("the check did not report %q; it reported %v", c.want, problems)
		})
	}
}

// FP-242: the exclusions file is empty now, so the one path that lets a production without a class pass must be tested on a copy.
func TestAnExclusionWithAReasonStillCoversAProduction(t *testing.T) {
	grammar := readRepoFile(t, grammarPageRel)
	steps := readRepoFile(t, annotationStepsRel) + "\n" + readRepoFile(t, annotationSelsRel)
	mapText := readRepoFile(t, annotationMapRel)
	excl := readRepoFile(t, exclusionsRel)
	without := strings.Replace(mapText, "travel-step | Travel\n", "", 1)
	if p := checkAnnotationCoverage(grammar, steps, without, excl+"travel-step | no class yet\n"); len(p) != 0 {
		t.Errorf("a production with a reason in the exclusions must pass: %v", p)
	}
}

func TestGrammarAnnotationCoverageReadsTheExpectedShape(t *testing.T) {
	rules, err := grammarRules(readRepoFile(t, grammarPageRel))
	if err != nil {
		t.Fatal(err)
	}
	// The plain-choice productions are the groupings, not statements of their own.
	for _, agg := range []string{"line-step", "block-step", "wait-step", "system-dialog-step"} {
		if !ebnfChoiceRe.MatchString(rules[agg]) {
			t.Errorf("%s is no longer a plain choice between productions, so it now needs its own form or exclusion", agg)
		}
	}
	for _, stmt := range []string{"tap-step", "see-step", "timed-step"} {
		if ebnfChoiceRe.MatchString(rules[stmt]) {
			t.Errorf("%s is read as a plain choice: the pattern is too wide", stmt)
		}
	}
}
