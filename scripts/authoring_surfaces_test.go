package scripts

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// docs/compat/AUTHORING.md says, for each production of the ProbeScript grammar, whether the grammar and parser, the annotation DSL
// (probe_annotation and probe_gen), the VS Code snippets, the Studio dictionary and the MCP cheat sheet have it. The file is written
// by this test from the sources, so it cannot drift:
//
//	go test ./scripts/ -run TestAuthoringSurfacesMatrix -update-authoring
//
// What is read: the production names from grammar.md; the parser examples from internal/parser/grammar_test.go; the unsupported
// productions from probe_gen/test/grammar_exclusions.txt; the step classes from probe_annotation/lib/src/steps.dart; the snippets of
// vscode/snippets; the commands of studio/frontend/src/probescript/dictionary.generated.ts; the cheat sheet embedded in the MCP server.
// The one thing kept by hand is docs/compat/authoring-map.txt: which classes write a production and how its forms read as text.

var updateAuthoring = flag.Bool("update-authoring", false, "rewrite docs/compat/AUTHORING.md from the sources")

const (
	authoringOut = "docs/compat/AUTHORING.md"
	authoringMap = "docs/compat/authoring-map.txt"
	notAssessed  = "not assessed"
)

// mapEntry is one line of authoring-map.txt.
type mapEntry struct {
	production string
	include    *regexp.Regexp // nil: the forms are not looked up
	exclude    *regexp.Regexp
	classes    []string // "-" and "?" stay as they are
	notes      map[string]string
	order      int
}

var (
	grammarProduction = regexp.MustCompile(`(?m)^([a-z][a-z0-9-]*)\s*=`)
	stepProduction    = regexp.MustCompile(`-step$`)
	exampleOf         = regexp.MustCompile(`production:\s*"([a-z0-9-]+)"`)
	classNote         = regexp.MustCompile(`^(\w+|-|\?)(?:\[(.*)\])?$`)
	snippetVar        = regexp.MustCompile(`\$\{\d+(?::([^}]*))?\}|\$\d+`)
	// A grammar production that only groups other productions has no form of its own.
	groupingOnly = map[string]bool{"line-step": true, "block-step": true, "wait-step": true, "wait-optional-step": true, "system-dialog-step": true}
)

func readAuthoringMap(t *testing.T) ([]mapEntry, []mapEntry) {
	t.Helper()
	var rows, loose []mapEntry
	for i, line := range strings.Split(readRepoFile(t, authoringMap), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "::")
		if len(parts) != 4 {
			t.Fatalf("%s line %d: want 4 fields separated by ::, got %d", authoringMap, i+1, len(parts))
		}
		e := mapEntry{production: strings.TrimSpace(parts[0]), notes: map[string]string{}, order: i}
		if inc := strings.TrimSpace(parts[1]); inc != "" && inc != "?" {
			e.include = regexp.MustCompile(inc)
		}
		if exc := strings.TrimSpace(parts[2]); exc != "" {
			e.exclude = regexp.MustCompile(exc)
		}
		for _, c := range strings.Split(parts[3], ",") {
			m := classNote.FindStringSubmatch(strings.TrimSpace(c))
			if m == nil {
				t.Fatalf("%s line %d: cannot read the class %q", authoringMap, i+1, c)
			}
			e.classes = append(e.classes, m[1])
			e.notes[m[1]] = m[2]
		}
		if e.production == "(none)" {
			loose = append(loose, e)
		} else {
			rows = append(rows, e)
		}
	}
	return rows, loose
}

func (e mapEntry) matches(forms []string) bool {
	if e.include == nil {
		return false
	}
	for _, f := range forms {
		if e.include.MatchString(f) && (e.exclude == nil || !e.exclude.MatchString(f)) {
			return true
		}
	}
	return false
}

// normalizeForm lower-cases a form and turns the tab stops of a snippet into their placeholder text.
func normalizeForm(s string) string {
	s = snippetVar.ReplaceAllString(s, "$1")
	return strings.ToLower(strings.TrimSpace(strings.SplitN(s, "\n", 2)[0]))
}

func snippetForms(t *testing.T) []string {
	t.Helper()
	var forms []string
	for _, rel := range []string{"vscode/snippets/probescript.json", "vscode/snippets/probescript.generated.json"} {
		var snippets map[string]struct {
			Prefix any `json:"prefix"`
			Body   any `json:"body"`
		}
		if err := json.Unmarshal([]byte(readRepoFile(t, rel)), &snippets); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		for _, s := range snippets {
			switch b := s.Body.(type) {
			case string:
				forms = append(forms, normalizeForm(b))
			case []any:
				if len(b) > 0 {
					forms = append(forms, normalizeForm(fmt.Sprint(b[0])))
				}
			}
		}
	}
	return forms
}

func dictionaryForms(t *testing.T) []string {
	t.Helper()
	src := readRepoFile(t, "studio/frontend/src/probescript/dictionary.generated.ts")
	i := strings.Index(src, "export const COMMANDS = ")
	if i < 0 {
		t.Fatal("dictionary.generated.ts: no COMMANDS array")
	}
	var commands []struct{ Command, Syntax string }
	if err := json.NewDecoder(strings.NewReader(src[i+len("export const COMMANDS = "):])).Decode(&commands); err != nil {
		t.Fatalf("dictionary.generated.ts: %v", err)
	}
	var forms []string
	for _, c := range commands {
		forms = append(forms, normalizeForm(c.Command))
		for _, part := range strings.Split(c.Syntax, " or ") {
			forms = append(forms, normalizeForm(part))
		}
	}
	return forms
}

func cheatSheetForms(t *testing.T) []string {
	t.Helper()
	var forms []string
	in := false
	for _, line := range strings.Split(readRepoFile(t, "internal/mcp/cheat_sheet.md"), "\n") {
		switch {
		case strings.HasPrefix(line, "```probe"):
			in = true
		case strings.HasPrefix(line, "```"):
			in = false
		case in && strings.TrimSpace(line) != "":
			forms = append(forms, normalizeForm(line))
		}
	}
	return forms
}

// exclusions reads grammar_exclusions.txt: production -> reason.
func exclusions(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(readRepoFile(t, "probe_gen/test/grammar_exclusions.txt"), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, reason, ok := strings.Cut(line, " | ")
		if !ok {
			t.Fatalf("grammar_exclusions.txt: want \"<production> | <reason>\", got %q", line)
		}
		out[strings.TrimSpace(name)] = strings.TrimSpace(reason)
	}
	return out
}

func stepClasses(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, m := range concreteClass.FindAllString(readRepoFile(t, "probe_annotation/lib/src/steps.dart"), -1) {
		out[strings.Fields(m)[1]] = true
	}
	return out
}

// selectorClasses are the classes of probe_annotation/lib/src/selectors.dart (FP-242): a production may be written by one (match-mode by TextSel,
// containing-suffix by ScopedSel), but no selector class has to be named by a production of its own.
func selectorClasses(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, m := range dartClassRe.FindAllStringSubmatch(readRepoFile(t, "probe_annotation/lib/src/selectors.dart"), -1) {
		out[m[1]] = true
	}
	return out
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// buildAuthoringMatrix checks the map against the sources and returns the text of AUTHORING.md.
func buildAuthoringMatrix(t *testing.T) string {
	t.Helper()
	grammar := readRepoFile(t, "website/src/content/docs/probescript/grammar.md")
	defined := map[string]bool{}
	for _, m := range grammarProduction.FindAllStringSubmatch(grammar, -1) {
		defined[m[1]] = true
	}
	rows, loose := readAuthoringMap(t)
	excl := exclusions(t)
	classes := stepClasses(t)
	examples := map[string]int{}
	for _, m := range exampleOf.FindAllStringSubmatch(readRepoFile(t, "internal/parser/grammar_test.go"), -1) {
		examples[m[1]]++
	}

	// The map and the sources must agree.
	var problems []string
	mapped := map[string]bool{}
	named := map[string]bool{}
	for _, e := range append(append([]mapEntry{}, rows...), loose...) {
		for _, c := range e.classes {
			if c == "-" || c == "?" {
				continue
			}
			named[c] = true
			if !classes[c] && !selectorClasses(t)[c] {
				problems = append(problems, fmt.Sprintf("authoring-map.txt: %s names the class %s, which steps.dart and selectors.dart do not define", e.production, c))
			}
		}
	}
	for _, e := range rows {
		if mapped[e.production] {
			problems = append(problems, "authoring-map.txt: "+e.production+" appears twice")
		}
		mapped[e.production] = true
		if !defined[e.production] {
			problems = append(problems, "authoring-map.txt: "+e.production+" is not a production of grammar.md")
		}
		if e.classes[0] == "-" {
			if _, ok := excl[e.production]; !ok {
				problems = append(problems, "authoring-map.txt: "+e.production+" has no class, so grammar_exclusions.txt must list it")
			}
		}
	}
	for name := range defined {
		if stepProduction.MatchString(name) && !groupingOnly[name] && !mapped[name] {
			problems = append(problems, "grammar.md defines "+name+", which authoring-map.txt does not list (add a line)")
		}
	}
	for name := range excl {
		if !mapped[name] {
			problems = append(problems, "grammar_exclusions.txt lists "+name+", which authoring-map.txt does not list")
		}
	}
	for c := range classes {
		if !named[c] {
			problems = append(problems, "steps.dart defines the class "+c+", which authoring-map.txt does not name")
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		t.Fatalf("authoring-map.txt is out of step with the sources:\n  %s", strings.Join(problems, "\n  "))
	}

	snippets, dictionary, cheat := snippetForms(t), dictionaryForms(t), cheatSheetForms(t)
	var b bytes.Buffer
	b.WriteString("# Authoring surfaces\n\n")
	b.WriteString("<!-- Generated by `go test ./scripts/ -run TestAuthoringSurfacesMatrix -update-authoring`. Do not edit by hand. -->\n\n")
	b.WriteString("Which of the places where a ProbeScript test is written has each production of the grammar. A test (`scripts/authoring_surfaces_test.go`) rebuilds this\n")
	b.WriteString("file from the sources and fails when it differs, so a new grammar production, step class, snippet or dictionary row shows up here or the build fails.\n\n")
	b.WriteString("| Column | Read from | Cell |\n|---|---|---|\n")
	b.WriteString("| Grammar | `website/src/content/docs/probescript/grammar.md`, `internal/parser/grammar_test.go` | the production is defined; the number of examples the parser conformance test holds for it |\n")
	b.WriteString("| Annotation DSL | `probe_annotation/lib/src/steps.dart`, `probe_gen/test/grammar_exclusions.txt` | the step classes that write it; **partial** or **none** with the reason from the exclusions file |\n")
	b.WriteString("| VS Code | `vscode/snippets/*.json` | a snippet whose first line is a form of the production |\n")
	b.WriteString("| Studio | `studio/frontend/src/probescript/dictionary.generated.ts` | a dictionary command or syntax that is a form of the production |\n")
	b.WriteString("| MCP | `internal/mcp/cheat_sheet.md` (the `cheat_sheet` tool; `write_test` points to it) | a line of a `probe` example that is a form of the production |\n\n")
	b.WriteString("\"yes\" means a form was found by the patterns of `authoring-map.txt`; \"no\" means none was. \"not assessed\" means the map does not say.\n")
	b.WriteString("A cell is a fact about presence, not about quality: a snippet, a dictionary row or a cheat sheet line may show only part of a production.\n\n")
	b.WriteString("| Production | Grammar | Annotation DSL | VS Code | Studio | MCP |\n|---|---|---|---|---|---|\n")

	sorted := append([]mapEntry{}, rows...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].production < sorted[j].production })
	for _, e := range sorted {
		gram := "defined; no parser example of its own"
		if n := examples[e.production]; n > 0 {
			gram = fmt.Sprintf("yes (%d example%s)", n, map[bool]string{true: "", false: "s"}[n == 1])
		}
		var ann []string
		for _, c := range e.classes {
			switch c {
			case "?":
				ann = append(ann, notAssessed)
			case "-":
				ann = append(ann, "none: "+excl[e.production])
			default:
				s := "`" + c + "`"
				if n := e.notes[c]; n != "" {
					s += " (" + n + ")"
				}
				ann = append(ann, s)
			}
		}
		annCell := strings.Join(ann, ", ")
		if reason, ok := excl[e.production]; ok && e.classes[0] != "-" {
			annCell += "; partial: " + reason
		}
		cell := func(forms []string) string {
			if e.include == nil {
				return notAssessed
			}
			return yesNo(e.matches(forms))
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", e.production, gram,
			strings.ReplaceAll(annCell, "|", "\\|"), cell(snippets), cell(dictionary), cell(cheat))
	}
	b.WriteString("\n## Annotation classes that no production writes\n\n")
	for _, e := range loose {
		for _, c := range e.classes {
			fmt.Fprintf(&b, "- `%s`", c)
			if n := e.notes[c]; n != "" {
				fmt.Fprintf(&b, " (%s)", n)
			}
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "\n%d productions are listed: every `-step` production of the grammar except the ones that only group others (%s), and the\nmodifier, suffix and composite productions the exclusions file names.\n",
		len(sorted), groupList())
	return b.String()
}

func groupList() string {
	var names []string
	for n := range groupingOnly {
		names = append(names, "`"+n+"`")
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func TestAuthoringSurfacesMatrix(t *testing.T) {
	want := buildAuthoringMatrix(t)
	path := filepath.Join(snippetRoot, authoringOut)
	if *updateAuthoring {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v: run go test ./scripts/ -run TestAuthoringSurfacesMatrix -update-authoring", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of date with its sources: run go test ./scripts/ -run TestAuthoringSurfacesMatrix -update-authoring and review the diff", authoringOut)
	}
}

// The patterns of the map must tell neighbouring forms apart: a tap on a native element is not a plain tap.
func TestAuthoringMapPatternsAreSpecific(t *testing.T) {
	rows, _ := readAuthoringMap(t)
	cases := []struct {
		form, production string
		want             bool
	}{
		{`tap "x"`, "tap-step", true},
		{`tap native "x"`, "tap-step", false},
		{`tap native "x"`, "tap-native-step", true},
		{`see "x" in webview`, "see-step", false},
		{`see "x" in webview`, "see-webview-step", true},
		{`don't see "x"`, "dont-see-step", true},
		{`assert no visual defects with ai`, "assert-value-step", false},
		{`clear app data`, "clear-step", false},
		{`clear app data`, "clear-data-step", true},
		{`wait 5 seconds`, "wait-duration-step", true},
		{`wait until "x" appears`, "wait-until-step", true},
		{`wait until any of "a", "b" appears`, "wait-until-step", false},
	}
	byName := map[string]mapEntry{}
	for _, e := range rows {
		byName[e.production] = e
	}
	for _, c := range cases {
		e, ok := byName[c.production]
		if !ok {
			t.Fatalf("no map line for %s", c.production)
		}
		if got := e.matches([]string{c.form}); got != c.want {
			t.Errorf("%s on %q = %v, want %v", c.production, c.form, got, c.want)
		}
	}
}
