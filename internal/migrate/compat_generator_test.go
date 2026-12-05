package migrate

import (
	"math/rand"
	"os"
	"regexp"
	"strings"
	"testing"
)

// splitCells splits one table row on its unescaped pipes; a pipe written as \| stays inside its cell. It is what a Markdown renderer does.
func splitCells(row string) []string {
	var cells []string
	var cur strings.Builder
	rs := []rune(row)
	for i := 0; i < len(rs); i++ {
		switch {
		case rs[i] == '\\' && i+1 < len(rs) && rs[i+1] == '|':
			cur.WriteString(`\|`)
			i++
		case rs[i] == '|':
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(rs[i])
		}
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	// the row starts and ends with a pipe, so the first and last piece are empty
	return cells[1 : len(cells)-1]
}

func measureOne(t *testing.T, c compatCase) compatRow {
	t.Helper()
	r, err := measureCompat(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A level is read off the converter's report: each of the five outcomes must come out of a real conversion.
func TestCompatMeasureLevels(t *testing.T) {
	tests := []struct {
		name  string
		c     compatCase
		level string
		probe string
	}{
		{"converted", compatCase{Group: "g", Command: "tapOn", YAML: "- tapOn: \"Go\"\n"}, levelConverted, `tap on "Go"`},
		{"warning", compatCase{Group: "g", Command: "pressKey", YAML: "- pressKey: Volume Up\n"}, levelWarning, "press volume up"},
		{"todo", compatCase{Group: "g", Command: "evalScript", YAML: "- evalScript: ${output.a = 1}\n"}, levelTODO, ""},
		{"failed lint", compatCase{Group: "g", Command: "runFlow", YAML: "- runFlow: missing.yaml\n"}, levelFailed, ""},
		{"a helper file is converted next to the flow", compatCase{Group: "g", Command: "runFlow", YAML: "- runFlow: h.yaml\n", Files: map[string]string{"h.yaml": "appId: a.b\n---\n- tapOn: \"X\"\n"}}, levelConverted, "flow h"},
		{"a header key", compatCase{Group: "g", Command: "jsEngine", Header: "appId: a.b\njsEngine: graaljs", YAML: "- launchApp\n"}, levelWarning, "restart the app"},
		{"a capability", compatCase{Group: "g", Command: "Maestro Cloud", Unsupported: "no hosted service"}, levelNone, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := measureOne(t, tc.c)
			if r.Level != tc.level {
				t.Fatalf("level = %q, want %q (probe %q, detail %q)", r.Level, tc.level, r.Probe, r.Detail)
			}
			if tc.probe != "" && !strings.Contains(strings.Join(r.Probe, "\n"), tc.probe) {
				t.Errorf("probe %q does not contain %q", r.Probe, tc.probe)
			}
			if r.Level == levelWarning && len(r.Detail) == 0 {
				t.Error("a warning row must carry the warning text")
			}
		})
	}
}

// A case is measured or declared, never both and never neither.
func TestCompatMeasureRejectsMalformedCases(t *testing.T) {
	if _, err := measureCompat(compatCase{Command: "x"}); err == nil {
		t.Error("a case with neither YAML nor a reason must be refused")
	}
	if _, err := measureCompat(compatCase{Command: "x", YAML: "- back\n", Unsupported: "because"}); err == nil {
		t.Error("a case with YAML and a declared reason must be refused: the level of a converted case is measured")
	}
}

// A new converter test case changes the table; the same cases give the same table (the generator is a pure function of the cases).
func TestCompatNewCaseChangesTable(t *testing.T) {
	base := []compatCase{
		{Group: "App lifecycle", Command: "stopApp", YAML: "- stopApp\n"},
		{Group: "Keys and navigation", Command: "back", YAML: "- back\n"},
	}
	before := renderCompatTable(measureAllCompat(t, base))
	if again := renderCompatTable(measureAllCompat(t, base)); again != before {
		t.Fatal("the same cases rendered two different tables")
	}
	extended := append(append([]compatCase(nil), base...), compatCase{Group: "Keys and navigation", Command: "hideKeyboard", YAML: "- hideKeyboard\n"})
	after := renderCompatTable(measureAllCompat(t, extended))
	if after == before {
		t.Fatal("a new case did not change the table")
	}
	if !strings.Contains(after, "`- hideKeyboard`") || !strings.Contains(after, "`close keyboard`") {
		t.Errorf("the new row is missing from the table:\n%s", after)
	}
	if !strings.Contains(before, "lists 2 Maestro forms") || !strings.Contains(after, "lists 3 Maestro forms") {
		t.Errorf("the summary count must follow the cases:\n%s\n%s", before, after)
	}
}

// The converter changing its output changes the row: the same case with a different conversion is a different table.
func TestCompatTableFollowsTheConverter(t *testing.T) {
	a := renderCompatTable(measureAllCompat(t, []compatCase{{Group: "g", Command: "pressKey", YAML: "- pressKey: Enter\n"}}))
	b := renderCompatTable(measureAllCompat(t, []compatCase{{Group: "g", Command: "pressKey", YAML: "- pressKey: Home\n"}}))
	if a == b || !strings.Contains(a, "press enter") || !strings.Contains(b, "press home") {
		t.Errorf("the ProbeScript column must be the converter's output:\n%s\n%s", a, b)
	}
}

// A page whose block differs from the generated table is reported as stale; an up-to-date page is not; the markers are required.
func TestCompatStaleTableIsDetected(t *testing.T) {
	rows := measureAllCompat(t, []compatCase{{Group: "g", Command: "back", YAML: "- back\n"}})
	table := renderCompatTable(rows)
	page := "intro\n" + compatBegin + "\n\n" + table + "\n" + compatEnd + "\noutro\n"
	_, changed, err := swapBlock(page, compatBegin, compatEnd, table)
	if err != nil || changed {
		t.Fatalf("an up-to-date page must not be reported as stale (changed=%v err=%v)", changed, err)
	}
	stale := strings.Replace(page, "go back", "go backwards", 1)
	fresh, changed, err := swapBlock(stale, compatBegin, compatEnd, table)
	if err != nil || !changed {
		t.Fatalf("a hand-edited table must be reported as stale (changed=%v err=%v)", changed, err)
	}
	if fresh != page {
		t.Errorf("regenerating must restore the page and keep the text around the markers:\n%s", fresh)
	}
	if _, _, err := swapBlock("no markers here", compatBegin, compatEnd, table); err == nil {
		t.Error("a page without the markers must be an error")
	}
	// markers in the wrong order
	if _, _, err := swapBlock(compatEnd+"\n"+compatBegin, compatBegin, compatEnd, table); err == nil {
		t.Error("markers in the wrong order must be an error")
	}
}

// A pipe or a backtick in a YAML step, a ProbeScript line or a message must not break the row.
func TestCompatEscaping(t *testing.T) {
	tests := []struct{ in, want string }{
		{"a|b", "`a\\|b`"},
		{"a`b", "``a`b``"},
		{"`start", "`` `start ``"},
		{"end`", "`` end` ``"},
		{"a``b`c", "```a``b`c```"},
		{"x", "`x`"},
	}
	for _, tc := range tests {
		if got := mdCode(tc.in); got != tc.want {
			t.Errorf("mdCode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := mdText("a | b\n<clipboard> & c"); got != `a \| b &lt;clipboard&gt; & c` {
		t.Errorf("mdText = %q", got)
	}

	// A whole row, converted for real: the YAML and the ProbeScript carry a pipe (an alternation) and the message carries backticks.
	c := compatCase{Group: "Assertions and waits", Command: "extendedWaitUntil", Variant: "a | b", Note: "uses `x` | y",
		YAML: "- extendedWaitUntil:\n    visible: \"Done|Finished\"\n    timeout: 5000\n"}
	table := renderCompatTable(measureAllCompat(t, []compatCase{c}))
	var row string
	for _, line := range strings.Split(table, "\n") {
		if strings.HasPrefix(line, "| a \\| b") {
			row = line
		}
	}
	if row == "" {
		t.Fatalf("no row for the case:\n%s", table)
	}
	cells := splitCells(row)
	if len(cells) != 5 {
		t.Fatalf("a row must have 5 cells whatever the text holds, got %d: %q", len(cells), cells)
	}
	if !strings.Contains(cells[0], `Done\|Finished`) || !strings.Contains(cells[4], `uses `+"`x`"+` \| y`) {
		t.Errorf("the pipes were not escaped: %q", cells)
	}
}

// Every row of the generated table, whatever its text, has the cell count of its heading.
func TestCompatEveryRowHasItsCellCount(t *testing.T) {
	table := renderCompatTable(measureAllCompat(t, compatCases()))
	want := 0
	for _, line := range strings.Split(table, "\n") {
		switch {
		case strings.HasPrefix(line, "### "):
			want = 0
		case strings.HasPrefix(line, "|---"):
		case strings.HasPrefix(line, "| Maestro ") || strings.HasPrefix(line, "| What Maestro has "):
			want = len(splitCells(line))
		case strings.HasPrefix(line, "| "):
			if got := len(splitCells(line)); got != want {
				t.Errorf("row has %d cells, its heading has %d: %s", got, want, line)
			}
		}
	}
	if want == 0 {
		t.Fatal("no table found")
	}
}

// The order does not depend on how the cases are written down: sections in the fixed order, rows by command, then variant.
func TestCompatOrderingIsStable(t *testing.T) {
	cases := compatCases()
	want := renderCompatTable(measureAllCompat(t, cases))
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 3; i++ {
		shuffled := append([]compatCase(nil), cases...)
		rng.Shuffle(len(shuffled), func(a, b int) { shuffled[a], shuffled[b] = shuffled[b], shuffled[a] })
		if got := renderCompatTable(measureAllCompat(t, shuffled)); got != want {
			t.Fatalf("shuffle %d changed the table", i)
		}
	}
	var seen []string
	for _, line := range strings.Split(want, "\n") {
		if strings.HasPrefix(line, "### ") {
			seen = append(seen, strings.TrimPrefix(line, "### "))
		}
	}
	for i := 1; i < len(seen); i++ {
		if compatGroupRank(seen[i-1]) >= compatGroupRank(seen[i]) {
			t.Errorf("section %q must come before %q", seen[i], seen[i-1])
		}
	}
	// an unknown section goes last, by name; two cases of one command keep a fixed order by variant
	rows := sortCompat([]compatRow{
		{compatCase: compatCase{Group: "Zeta", Command: "a"}},
		{compatCase: compatCase{Group: "Not supported", Command: "a"}},
		{compatCase: compatCase{Group: "Alpha", Command: "a"}},
		{compatCase: compatCase{Group: "App lifecycle", Command: "tapOn", Variant: "b"}},
		{compatCase: compatCase{Group: "App lifecycle", Command: "tapOn", Variant: "a"}},
		{compatCase: compatCase{Group: "App lifecycle", Command: "TapOn", Variant: "a0"}},
	})
	var got []string
	for _, r := range rows {
		got = append(got, r.Group+"/"+r.Command+"/"+r.Variant)
	}
	wantOrder := []string{"App lifecycle/tapOn/a", "App lifecycle/TapOn/a0", "App lifecycle/tapOn/b", "Not supported/a/", "Alpha/a/", "Zeta/a/"}
	if strings.Join(got, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("order = %v, want %v", got, wantOrder)
	}
}

// A conversion that gets worse is refused, even when the table is regenerated.
func TestCompatLevelCannotGetWorse(t *testing.T) {
	good := measureAllCompat(t, []compatCase{{Group: "g", Command: "pressKey", YAML: "- pressKey: Enter\n"}})
	committed := "| " + maestroCell(good[0]) + " | converted | `press enter` |  |  |\n"
	page := compatBegin + "\n" + committed + compatEnd
	levels := committedLevels(page)
	if levels[maestroCell(good[0])] != levelConverted {
		t.Fatalf("committedLevels = %v", levels)
	}
	if bad := worseLevels(levels, good); len(bad) != 0 {
		t.Errorf("the same level is not worse: %v", bad)
	}
	worse := append([]compatRow(nil), good...)
	worse[0].Level = levelTODO
	if bad := worseLevels(levels, worse); len(bad) != 1 || !strings.Contains(bad[0], "converted -> TODO") {
		t.Errorf("a drop from converted to TODO must be reported, got %v", bad)
	}
	better := append([]compatRow(nil), good...)
	levels[maestroCell(good[0])] = levelWarning
	if bad := worseLevels(levels, better); len(bad) != 0 {
		t.Errorf("an improvement is allowed: %v", bad)
	}
	// a row that is new is not compared
	if bad := worseLevels(map[string]string{}, worse); len(bad) != 0 {
		t.Errorf("a new row has nothing to be worse than: %v", bad)
	}
	// the multi-word level is read whole
	multi := "| `x`<br>`- y` | converted with a warning | a | b | c |"
	if got := committedLevels(compatBegin + "\n" + multi + "\n" + compatEnd); got["`x`<br>`- y`"] != levelWarning {
		t.Errorf("committedLevels read %v", got)
	}
}

// The cases are well formed: every section is known, no form is listed twice, and the capabilities Maestro has that FlutterProbe
// does not are on the page as unsupported, each with its reason.
func TestCompatCasesAreWellFormed(t *testing.T) {
	seen := map[string]bool{}
	groups := map[string]bool{}
	for _, g := range compatGroupOrder {
		groups[g] = true
	}
	unsupported := map[string]string{}
	for _, c := range compatCases() {
		if !groups[c.Group] {
			t.Errorf("case %q: unknown section %q", c.Command, c.Group)
		}
		key := c.Group + "|" + c.Command + "|" + c.Variant + "|" + c.YAML + "|" + c.Header
		if seen[key] {
			t.Errorf("case %q (%s) is listed twice", c.Command, c.Variant)
		}
		seen[key] = true
		if (c.Group == "Not supported") != (c.YAML == "") {
			t.Errorf("case %q: only the Not supported section has no YAML", c.Command)
		}
		if c.Unsupported != "" {
			unsupported[c.Command] = c.Unsupported
		}
	}
	for _, want := range []string{"JavaScript engine", "iOS native UI", "Agent-less mode", "Maestro Cloud", "WebView content"} {
		if len(strings.TrimSpace(unsupported[want])) < 40 {
			t.Errorf("the hold-back %q must be listed as unsupported with its reason, got %q", want, unsupported[want])
		}
	}
}

// Every Maestro command the converter has a case for must have a row, so a command added to the converter cannot be left out of the table.
func TestCompatEveryConverterCommandHasARow(t *testing.T) {
	src, err := os.ReadFile("maestro.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	start := strings.Index(text, "func (c *converter) convertStepInner")
	if start < 0 {
		t.Fatal("convertStepInner not found")
	}
	body := text[start:]
	if end := strings.Index(body[1:], "\nfunc "); end > 0 {
		body = body[:end+1]
	}
	// not given a row: accepted by the converter as an alias, not a command Maestro's reference lists
	aliases := map[string]bool{"closeKeyboard": true, "wait": true}
	var yamls strings.Builder
	for _, c := range compatCases() {
		yamls.WriteString(c.YAML)
	}
	rowOf := func(name string) bool {
		return regexp.MustCompile(`(?m)^- ` + regexp.QuoteMeta(name) + `\b`).MatchString(yamls.String())
	}
	caseLine := regexp.MustCompile(`(?m)^\t\tcase ((?:"[A-Za-z]+"(?:, )?)+):`)
	names := 0
	for _, m := range caseLine.FindAllStringSubmatch(body, -1) {
		for _, n := range regexp.MustCompile(`"([A-Za-z]+)"`).FindAllStringSubmatch(m[1], -1) {
			names++
			if aliases[n[1]] || rowOf(n[1]) {
				continue
			}
			t.Errorf("the converter handles %q but the compatibility table has no row for it (add a case in compat_cases_test.go)", n[1])
		}
	}
	if names < 40 {
		t.Fatalf("read only %d command names from the converter; the pattern no longer matches its source", names)
	}
}

// skipOn, onlyOn and ifdef used to print the Go value of the YAML node (`map[platform:iOS]`) into the ProbeScript; they are a TODO line.
func TestSkipOnIsATODOWithoutAGoValue(t *testing.T) {
	for _, key := range []string{"skipOn", "onlyOn", "ifdef"} {
		t.Run(key, func(t *testing.T) {
			r := measureOne(t, compatCase{Group: "g", Command: key, YAML: "- " + key + ":\n    platform: iOS\n"})
			text := strings.Join(r.Probe, "\n")
			if strings.Contains(text, "map[") {
				t.Errorf("a Go map reached the ProbeScript:\n%s", text)
			}
			if r.Level != levelTODO || !strings.Contains(text, "# TODO: "+key) || !strings.Contains(text, "if platform is ios") {
				t.Errorf("level %q, probe:\n%s", r.Level, text)
			}
		})
	}
}

// The docs pages that carry the generated blocks are in step with the converter (TestCompatTable) and are not claiming more than it
// does: no page may say the converter reaches full coverage, and the switching page may not repeat a paragraph or a table row.
func TestSwitchingPageHasNoRepeatedLines(t *testing.T) {
	seen := map[string]int{}
	inCode := false
	for i, line := range strings.Split(readDoc(t, switchingPageRel), "\n") {
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		line = strings.TrimSpace(line)
		if inCode || len(line) < 40 || strings.HasPrefix(line, "|---") {
			continue
		}
		if first, dup := seen[line]; dup {
			t.Errorf("line %d repeats line %d: %.80s", i+1, first, line)
		}
		seen[line] = i + 1
	}
}

func TestDocsDoNotClaimFullConverterCoverage(t *testing.T) {
	for _, rel := range []string{switchingPageRel, compatPageRel, "../../website/src/content/docs/index.mdx", "../../README.md"} {
		doc := readDoc(t, rel)
		for _, bad := range []string{"100% construct coverage", "100% coverage", "converts every Maestro command", "every Maestro command converts"} {
			if strings.Contains(doc, bad) {
				t.Errorf("%s claims %q; the coverage numbers come from the generated table", rel, bad)
			}
		}
	}
}
