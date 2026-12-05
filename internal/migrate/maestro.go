// Package migrate converts Maestro YAML flows to ProbeScript .probe files.
package migrate

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"gopkg.in/yaml.v3"
)

// MaestroFlow represents a parsed Maestro YAML test flow.
type MaestroFlow struct {
	AppID string            `yaml:"appId"`
	Env   map[string]string `yaml:"env"`
	Steps []MaestroStep
}

// MaestroStep is one action in a Maestro flow.
// Maestro supports both map and string forms.
type MaestroStep map[string]interface{}

// convertSeq converts a list of steps. `inputText` becomes a plain `type "x"`, which inserts at the caret of the focused field, as Maestro's inputText
// does (FP-279): the tap before it (kept as `tap on ...`) has focused the field, and `erase N characters` then `type "x"` leaves what is left plus x.
// `type "x" into #id` is not written, since it replaces the whole text of the field, which a flow that types into a field that already holds text
// does not expect.
func (c *converter) convertSeq(steps []MaestroStep) ([]string, []string) {
	var lines, warns []string
	lastField := ""          // selector of the field tapped just before, e.g. #email_field
	tapNotConverted := false // the previous tapOn became a TODO: nothing is focused
	for i, step := range steps {
		line, warn := c.convertStep(step)
		optWarns := c.unconsumedOptions(step)
		if _, ok := step["tapOn"]; ok {
			lastField = tapFieldSelector(step["tapOn"])
			if _, indexed := indexedSelector(step["tapOn"]); indexed {
				lastField = "" // `type ... into` takes a text or an #id, not an ordinal: the text goes to the focused field
			}
			tapNotConverted = strings.HasPrefix(line, "# TODO")
		} else if tapNotConverted && (step["inputText"] != nil || step["eraseText"] != nil || step["_cmd"] == "eraseText") {
			// a text-entry step after a tap that could not be converted has no field to act on
			line = "# TODO: the previous tapOn was not converted, so no field is focused: " + strings.ReplaceAll(line, "\n", " ")
			lastField = ""
		} else if _, ok := step["inputText"].(string); ok && lastField != "" {
			// the text goes to the field the tap focused: the line stays `type "..."` and the field stays the one of the text entries that follow
		} else if _, ok := step["eraseText"]; (ok || step["_cmd"] == "eraseText") && lastField != "" {
			// `erase N characters` acts on the focus the tap gave; the field stays the target of the text entry that follows
		} else {
			lastField = ""
		}
		if fixed, fw := fixExpressions(line); len(fw) > 0 || fixed != line {
			line = fixed
			if len(fw) > 0 {
				warn = ""
				warns = append(warns, fw...)
			}
		}
		if warn != "" {
			warns = append(warns, warn)
		}
		warns = append(warns, optWarns...)
		lines = append(lines, line)
		// The soft keyboard stays open after text entry and can cover the button the
		// flow taps next (Maestro's own scroll or tap dismisses it implicitly). Close it
		// when the text entry is followed by an action on something that is not another
		// field.
		if _, typed := step["inputText"]; typed && i+1 < len(steps) && needsKeyboardClosed(steps, i+1) {
			lines = append(lines, "close keyboard")
		}
	}
	return lines, warns
}

// needsKeyboardClosed reports whether the step at i, which follows text entry, acts on
// something other than another text field.
func needsKeyboardClosed(steps []MaestroStep, i int) bool {
	next := steps[i]
	if _, ok := next["scrollUntilVisible"]; ok {
		return true
	}
	if _, ok := next["tapOn"]; ok {
		// a tap on a field that is then typed into keeps the keyboard
		if i+1 < len(steps) {
			if _, ok := steps[i+1]["inputText"]; ok {
				return false
			}
			if _, ok := steps[i+1]["eraseText"]; ok || steps[i+1]["_cmd"] == "eraseText" {
				return false
			}
		}
		return true
	}
	return false
}

// tapFieldSelector returns the ProbeScript selector for a tapOn target that can
// name a field: an id (`#id`) or a plain text; "" for points and other forms.
func tapFieldSelector(v interface{}) string {
	switch t := v.(type) {
	case string:
		return quoteVal(t)
	case map[string]interface{}:
		if _, point := t["point"]; point {
			return ""
		}
		if id, ok := t["id"].(string); ok {
			clean, ok := cleanID(id)
			if !ok {
				return ""
			}
			return "#" + clean
		}
		if text, ok := t["text"].(string); ok {
			return fmt.Sprintf("%q", text)
		}
	}
	return ""
}

// plainEnvRef is a ${NAME} whose name is a plain identifier.
var plainEnvRef = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// androidIDPrefix is the `package:id/` resource prefix Maestro ids carry on Android.
var androidIDPrefix = regexp.MustCompile(`^[A-Za-z0-9_.]+:id/`)

// cleanID turns a Maestro id into the name of a ProbeScript `#id` selector. It
// strips a leading `pkg:id/`. ok is false when what is left is not a plain
// identifier (letters, digits, underscore): ids with - . : / and regular
// expressions cannot be written as `#id` (it would fail lint, parse as another
// selector, or never match), so the caller emits a TODO instead.
func cleanID(id string) (string, bool) {
	id = androidIDPrefix.ReplaceAllString(id, "")
	if id == "" {
		return "", false
	}
	// FP-241: a ${NAME} in an id stays, `#card_${N}`; the value is put in when the test runs. Only a plain variable name counts (not `${output.x}`).
	for _, r := range plainEnvRef.ReplaceAllString(id, "") {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return "", false
		}
	}
	return id, true
}

// normalizeStepIDs rewrites the `id:` of the step's selector (and of an element,
// visible or notVisible selector inside it) to its clean form, in place. When an
// id cannot be written as `#id` it returns the TODO line and a warning that name
// it, and the step is not converted.
func normalizeStepIDs(step MaestroStep) (string, string) {
	keys := make([]string, 0, len(step))
	for k := range step {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		m, ok := step[key].(map[string]interface{})
		if !ok {
			continue
		}
		sels := []map[string]interface{}{m}
		for _, sub := range []string{"element", "visible", "notVisible"} {
			if sm, ok := m[sub].(map[string]interface{}); ok {
				sels = append(sels, sm)
			}
		}
		for _, sel := range sels {
			id, ok := sel["id"].(string)
			if !ok {
				continue
			}
			clean, ok := cleanID(id)
			if !ok {
				return fmt.Sprintf("# TODO: %s id %q cannot be written as a ProbeScript #id (ids hold only letters, digits and _; an id with - . : / or a regular expression does not match) — rename the widget's Semantics identifier or select it by text", key, id),
					fmt.Sprintf("%s id %q cannot be converted: ProbeScript #id holds only letters, digits and _", key, id)
			}
			sel["id"] = clean
		}
	}
	return "", ""
}

// converter carries the state of converting one flow file: where it lives (to
// resolve `runFlow` targets) and the recipe files it needs.
type converter struct {
	baseDir string   // directory of the source YAML; "" when converting a string
	uses    []string // `use` paths (relative to the output file) for runFlow targets
	// converted holds the absolute paths of every YAML converted in this run; nil = unknown.
	converted map[string]bool
	// appID is the flow's own appId (from the top-level `appId:` document); used to tell
	// a killApp/stopApp on the flow's own app (supported) from one on another app (not).
	appID string
	// recipeNames maps the absolute path of a helper flow to its recipe name when the plain
	// name would collide with another helper (same file name in two folders).
	recipeNames map[string]string
	// selfRecipe is the recipe name chosen for the file being converted as a recipe.
	selfRecipe string
	// flowEnv holds the names of the flow-level `env:` entries.
	flowEnv []string
	// recipeFiles are the helper flows this run converts (a directory run); nil for a single file.
	recipeFiles map[string]bool
	// workspace is the Maestro workspace config, nil when there is none.
	workspace *Workspace
	// inlineRecipes are the recipes made for `runFlow` blocks that pass `env` to inline commands (FP-260); convertDoc writes them before the test.
	inlineRecipes []string
	// docName is the name of the flow being converted, for the names of its inline recipes.
	docName string
	// probing is set while unconsumedOptions converts a step again with one option removed; it keeps that conversion from probing in turn.
	probing bool
}

// Options tunes ConvertFileWith.
type Options struct {
	// RecipeFiles holds the absolute paths of YAML files that other flows pull in with
	// `runFlow`; they are converted to recipe files instead of tests.
	RecipeFiles map[string]bool
	// Converted holds the absolute paths of every YAML file being converted in this
	// run; a runFlow target outside it gets a warning (it will not exist as .probe).
	Converted map[string]bool
	// Workspace carries the Maestro workspace config; its onFlowStart/onFlowComplete hooks
	// become `before each test`/`after each test` hooks in every converted flow.
	Workspace *Workspace
}

// recipeNameFor is the recipe name a helper flow file gets: "flow <file name>".
func recipeNameFor(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	base = strings.NewReplacer("-", " ", "_", " ").Replace(base)
	return "flow " + strings.ToLower(strings.TrimSpace(base))
}

var bareExprLineRE = regexp.MustCompile(`^(\s*(?:-\s+)?[A-Za-z0-9_.]+:\s+)(\$\{.*\})\s*$`)

// quoteBareExpressions wraps `key: ${...}` values in single quotes.
func quoteBareExpressions(doc string) string {
	lines := strings.Split(doc, "\n")
	for i, l := range lines {
		if m := bareExprLineRE.FindStringSubmatch(l); m != nil {
			lines[i] = m[1] + "'" + strings.ReplaceAll(m[2], "'", "''") + "'"
		}
	}
	return strings.Join(lines, "\n")
}

// copyTarget describes what a copyTextFrom value selects.
func copyTarget(val interface{}) string {
	switch v := val.(type) {
	case string:
		return v
	case map[string]interface{}:
		if id, ok := v["id"].(string); ok {
			return "#" + id
		}
		if t, ok := v["text"].(string); ok {
			return strconv.Quote(t)
		}
	}
	return "(selector)"
}

// copyTextFromStep converts copyTextFrom with an id or a text selector (nothing else on it) to `copy text of <selector> to clipboard`: the text goes on the
// clipboard and into <clipboard>, which is what maestro.copiedText holds in Maestro. A selector with more keys (below, index, regex, ...) would be read
// as something it is not, so it stays a TODO.
func copyTextFromStep(val interface{}) (string, bool) {
	switch v := val.(type) {
	case string:
		if lit, ok := literalText(v); ok && !strings.Contains(lit, "${") && strings.TrimSpace(lit) != "" {
			return "copy text of " + fmt.Sprintf("%q", lit) + " to clipboard", true
		}
	case map[string]interface{}:
		// FP-241: an id or text that sits inside another widget (childOf, at any depth) or holds others (containsChild, containsDescendants) is written as the
		// scoped selector, which the copy resolves like any other. below, above, leftOf and rightOf stay a TODO: they depend on where the widgets are drawn.
		if sel, key, ok := scopedSelector(v); ok && (key == "childOf" || key == "containsChild" || key == "containsDescendants") && !strings.Contains(sel, "${") {
			for k := range v {
				if k != "id" && k != "text" && k != key {
					return "", false // one more key (index, enabled, ...) would be lost
				}
			}
			return "copy text of " + sel + " to clipboard", true
		}
		if len(v) != 1 {
			return "", false
		}
		if id, ok := v["id"].(string); ok && plainIDRE.MatchString(id) {
			return "copy text of #" + id + " to clipboard", true
		}
		if t, ok := v["text"].(string); ok {
			if lit, ok := literalText(t); ok && !strings.Contains(lit, "${") && strings.TrimSpace(lit) != "" {
				return "copy text of " + fmt.Sprintf("%q", lit) + " to clipboard", true
			}
		}
	}
	return "", false
}

// plainIDRE is an id the `#id` form can carry: letters, digits, underscore, dash and dot.
var plainIDRE = regexp.MustCompile(`^[A-Za-z0-9_.\-]+$`)

// eraseTextStep converts eraseText. Maestro backspaces N characters (default 50, at most 100) from the focused field, which is `erase N characters`. A
// count above 100 is cut to 100 with a warning, as Maestro cuts it; a count that is not a plain number stays a TODO.
func eraseTextStep(val interface{}) (string, string) {
	n := 0
	switch v := val.(type) {
	case nil:
	case int:
		n = v
	case float64:
		n = int(v)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Sprintf("# TODO: eraseText %s — erase takes a plain number of characters (erase 5 characters)", v), "eraseText with a computed count requires manual conversion"
		}
		n = parsed
	default:
		return "# TODO: eraseText — erase takes a plain number of characters (erase 5 characters)", "eraseText requires manual conversion"
	}
	switch {
	case n <= 0 && val == nil:
		return "erase characters", ""
	case n < 1:
		return "erase characters", "eraseText with a count below 1 is erased as the default 50 characters, as Maestro does"
	case n > parser.MaxEraseCount:
		return fmt.Sprintf("erase %d characters", parser.MaxEraseCount), fmt.Sprintf("eraseText %d is cut to %d characters, the most Maestro erases in one step", n, parser.MaxEraseCount)
	}
	return fmt.Sprintf("erase %d characters", n), ""
}

// httpCallHint says what to write for the HTTP requests (`http.get`, `http.post`, `http.request`, ...) a Maestro script makes.
const httpCallHint = "an `http.*` request becomes `call GET|POST|PUT|PATCH|DELETE \"url\" with header \"Name: value\" and body \"...\"` (`with field`/`with file` for multipartForm, `and store json \"path\" as name` keeps a value of the JSON response)"

var httpScriptRe = regexp.MustCompile(`\bhttp\s*\.\s*(get|post|put|patch|delete|request)\b`)

// httpScriptHint is the hint to append to the TODO of a script that makes an HTTP request, and nothing for a script that does not.
func httpScriptHint(src string) string {
	if httpScriptRe.MatchString(src) {
		return "; " + httpCallHint
	}
	return ""
}

// scriptTarget names the file of a runScript value (`runScript: a.js` or `{file: a.js}`).
func scriptTarget(val interface{}) string {
	switch v := val.(type) {
	case string:
		return v
	case map[string]interface{}:
		if f, ok := v["file"].(string); ok {
			return f
		}
	}
	return ""
}

// recipeNameMap gives the helper flows whose plain recipe name is shared by more than one file a
// name qualified with the folder ("flow auth login" / "flow shop login"), adding folder levels
// until every name is unique. Files with a unique name are not in the map.
func recipeNameMap(files map[string]bool) map[string]string {
	groups := map[string][]string{}
	for p := range files {
		n := recipeNameFor(p)
		groups[n] = append(groups[n], p)
	}
	out := map[string]string{}
	for _, paths := range groups {
		if len(paths) < 2 {
			continue
		}
		sort.Strings(paths)
		for depth := 1; ; depth++ {
			seen := map[string]bool{}
			names := make([]string, len(paths))
			dup := false
			maxed := true
			for i, p := range paths {
				names[i] = qualifiedRecipeName(p, depth)
				if seen[names[i]] {
					dup = true
				}
				seen[names[i]] = true
				if strings.Count(filepath.ToSlash(p), "/") > depth {
					maxed = false
				}
			}
			if !dup || maxed {
				for i, p := range paths {
					out[p] = names[i]
				}
				break
			}
		}
	}
	return out
}

// qualifiedRecipeName is recipeNameFor with the last depth folder names in front.
func qualifiedRecipeName(path string, depth int) string {
	parts := strings.Split(filepath.ToSlash(filepath.Dir(path)), "/")
	if depth > len(parts) {
		depth = len(parts)
	}
	var words []string
	for _, d := range parts[len(parts)-depth:] {
		if d != "" {
			words = append(words, strings.ToLower(strings.NewReplacer("-", " ", "_", " ").Replace(d)))
		}
	}
	base := strings.TrimPrefix(recipeNameFor(path), "flow ")
	return "flow " + strings.TrimSpace(strings.Join(append(words, base), " "))
}

// recipeNameOf is the recipe name of the helper flow at path (relative to the converting file's
// directory, or absolute).
func (c *converter) recipeNameOf(path string) string {
	if c.baseDir != "" && c.recipeNames != nil {
		abs := path
		if !filepath.IsAbs(abs) {
			abs, _ = filepath.Abs(filepath.Join(c.baseDir, path))
		}
		if n, ok := c.recipeNames[abs]; ok {
			return n
		}
	}
	return recipeNameFor(path)
}

// ConvertFile reads a Maestro YAML file and writes a .probe file.
func ConvertFile(inputPath, outputPath string) (string, error) {
	return ConvertFileWith(inputPath, outputPath, Options{})
}

// ConvertFileWith is ConvertFile with options (see Options). The conversion warnings are printed
// to stdout; a caller that must keep stdout clean (the MCP server speaks JSON-RPC on it) uses
// ConvertFileCollect.
func ConvertFileWith(inputPath, outputPath string, opts Options) (string, error) {
	out, warnings, err := ConvertFileCollect(inputPath, outputPath, opts)
	if err != nil {
		return "", err
	}
	for _, w := range warnings {
		fmt.Printf("  \033[33m⚠\033[0m  %s: %s\n", filepath.Base(inputPath), w)
	}
	return out, nil
}

// ConvertFileCollect converts one file like ConvertFileWith but returns the warnings instead of
// printing them, and writes nothing to stdout.
func ConvertFileCollect(inputPath, outputPath string, opts Options) (string, []string, error) {
	probe, outPath, warnings, err := ConvertFileText(inputPath, outputPath, opts)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(outPath, []byte(probe), 0644); err != nil {
		return "", nil, err
	}
	return outPath, warnings, nil
}

// ConvertFileText converts one file and returns the ProbeScript, the path it would be written to
// (outputPath, or next to the source when empty) and the warnings. It writes nothing.
func ConvertFileText(inputPath, outputPath string, opts Options) (probe, outPath string, warnings []string, err error) {
	src, err := os.ReadFile(inputPath)
	if err != nil {
		return "", "", nil, fmt.Errorf("migrate: read %s: %w", inputPath, err)
	}

	abs, _ := filepath.Abs(inputPath)
	c := &converter{baseDir: filepath.Dir(inputPath), converted: opts.Converted, recipeNames: recipeNameMap(opts.RecipeFiles), recipeFiles: opts.RecipeFiles, workspace: opts.Workspace}
	c.selfRecipe = c.recipeNames[abs]
	name := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	probe, warnings, err = c.convertDoc(string(src), name, opts.RecipeFiles[abs])
	if err != nil {
		return "", "", nil, fmt.Errorf("migrate: convert %s: %w", inputPath, err)
	}
	if outputPath == "" {
		outputPath = filepath.Join(filepath.Dir(inputPath), name+".probe")
	}
	return probe, outputPath, warnings, nil
}

// OptionsFor builds the Options for converting a set of discovered files together: the helper
// flows that others pull in with `runFlow` become recipe files, and the files of the run are
// known so a target outside it can be flagged. The CLI and the MCP tool both use it, so they
// produce the same output for the same input.
func OptionsFor(files []YAMLFile) Options {
	converted := map[string]bool{}
	for _, f := range files {
		abs, _ := filepath.Abs(f.Path)
		converted[abs] = true
	}
	opts := Options{RecipeFiles: RunFlowTargets(files), Converted: converted}
	for _, f := range files {
		if f.Workspace != nil {
			opts.Workspace = f.Workspace
			break
		}
	}
	return opts
}

// RunFlowTargets returns the absolute paths of every YAML file the given flows
// pull in with `runFlow`, so they can be converted to recipe files.
func RunFlowTargets(files []YAMLFile) map[string]bool {
	targets := map[string]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f.Path)
		if err != nil {
			continue
		}
		for _, doc := range strings.Split(string(src), "---") {
			var raw interface{}
			if yaml.Unmarshal([]byte(doc), &raw) != nil {
				continue
			}
			collectRunFlow(raw, filepath.Dir(f.Path), targets)
		}
	}
	return targets
}

func collectRunFlow(node interface{}, dir string, out map[string]bool) {
	switch v := node.(type) {
	case []interface{}:
		for _, it := range v {
			collectRunFlow(it, dir, out)
		}
	case map[string]interface{}:
		for k, val := range v {
			if k == "runFlow" {
				if p := runFlowPath(val); p != "" {
					abs, _ := filepath.Abs(filepath.Join(dir, p))
					out[abs] = true
				}
				continue
			}
			collectRunFlow(val, dir, out)
		}
	}
}

// runFlowPath extracts the target file of a runFlow value (`runFlow: a.yaml` or
// `runFlow: {file: a.yaml, ...}`); "" when it has none.
func runFlowPath(val interface{}) string {
	switch v := val.(type) {
	case string:
		return v
	case map[string]interface{}:
		if f, ok := v["file"].(string); ok {
			return f
		}
	}
	return ""
}

// ConvertYAML converts a Maestro YAML string to a ProbeScript string.
func ConvertYAML(yamlSrc string) (string, []string, error) {
	c := &converter{}
	return c.convertDoc(yamlSrc, "", false)
}

// convertDoc converts a Maestro document. asRecipe emits `recipe "flow <name>"`
// (a helper pulled in by runFlow) instead of a test.
func (c *converter) convertDoc(yamlSrc, name string, asRecipe bool) (string, []string, error) {
	// Split on YAML document separator ---
	docs := strings.Split(yamlSrc, "---")

	var appID string
	var steps []MaestroStep
	var warnings []string
	var flowName string
	var tags []string
	var startHook, completeHook []interface{}
	if c.workspace != nil && !asRecipe {
		startHook = append(startHook, c.workspace.OnFlowStart...)
		completeHook = append(completeHook, c.workspace.OnFlowComplete...)
	}

	for _, doc := range docs {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}

		var raw interface{}
		if err := yaml.Unmarshal([]byte(doc), &raw); err != nil {
			// An unquoted `key: ${...}` whose body holds `: ` or `#` is not valid YAML; Maestro
			// accepts it, so quote those values and try again.
			if err2 := yaml.Unmarshal([]byte(quoteBareExpressions(doc)), &raw); err2 != nil {
				return "", nil, err
			}
		}

		switch v := raw.(type) {
		case map[string]interface{}:
			warnings = append(warnings, headerWarnings(v)...)
			if id, ok := v["appId"].(string); ok {
				appID = id
			}
			if n, ok := v["name"].(string); ok && strings.TrimSpace(n) != "" {
				flowName = strings.TrimSpace(n)
			}
			if ts, ok := v["tags"].(string); ok {
				if ts = tagWord(ts); ts != "" {
					tags = append(tags, ts)
				}
			}
			if tl, ok := v["tags"].([]interface{}); ok {
				for _, t := range tl {
					if ts, ok := t.(string); ok {
						if ts = tagWord(ts); ts != "" {
							tags = append(tags, ts)
						}
					}
				}
			}
			if !asRecipe {
				startHook = append(startHook, hookSteps(v["onFlowStart"])...)
				completeHook = append(completeHook, hookSteps(v["onFlowComplete"])...)
			}
			if env, ok := v["env"].(map[string]interface{}); ok {
				for k := range env {
					c.flowEnv = append(c.flowEnv, k)
				}
				sort.Strings(c.flowEnv)
			}
		case []interface{}:
			for _, item := range v {
				switch s := item.(type) {
				case map[string]interface{}:
					steps = append(steps, MaestroStep(s))
				case string:
					steps = append(steps, MaestroStep{"_cmd": s})
				}
			}
		}
	}

	c.appID = appID
	c.docName = name

	var body strings.Builder
	seqLines, seqWarns := c.convertSeq(steps)
	warnings = append(warnings, seqWarns...)
	for _, line := range seqLines {
		writeIndented(&body, "  ", line)
	}

	var sb strings.Builder

	// File header
	if appID != "" {
		sb.WriteString(fmt.Sprintf("# Converted from Maestro — app: %s\n\n", appID))
	}
	for _, u := range c.uses {
		sb.WriteString(fmt.Sprintf("use %q\n", u))
	}
	if len(c.uses) > 0 {
		sb.WriteString("\n")
	}

	if strings.Contains(yamlSrc, "MAESTRO_SHARD_INDEX") {
		warnings = append(warnings, "MAESTRO_SHARD_INDEX (counts from 0) became ${PROBE_SHARD_INDEX:-1}, which counts from 1 (1..N, as in --shard-split N / --shard-all N); the value is one higher than in Maestro but still distinct per device")
	}

	// ${VAR} placeholders are Maestro env interpolation; they stay literal text.
	if names := envPlaceholders(body.String()); len(names) > 0 {
		warnings = append(warnings, fmt.Sprintf("uses Maestro env variables (%s) — ProbeScript expands ${NAME} from the environment at run time, so export them before `probe test` (values never appear in step lines or errors)", strings.Join(names, ", ")))
	}

	if len(c.flowEnv) > 0 {
		warnings = append(warnings, fmt.Sprintf("flow-level env (%s) was not copied — the values may be secrets; pass them with `probe test -e NAME=VALUE` (or probe.yaml environment:, or ${NAME:-default} in the step) and ProbeScript expands ${NAME}", strings.Join(c.flowEnv, ", ")))
	}

	for _, h := range []struct {
		header string
		steps  []interface{}
	}{{"before each test", startHook}, {"after each test", completeHook}} {
		if len(h.steps) == 0 {
			continue
		}
		var hs []MaestroStep
		for _, item := range h.steps {
			switch s := item.(type) {
			case map[string]interface{}:
				hs = append(hs, MaestroStep(s))
			case string:
				hs = append(hs, MaestroStep{"_cmd": s})
			}
		}
		lines, hw := c.convertSeq(hs)
		warnings = append(warnings, hw...)
		sb.WriteString(h.header + "\n")
		for _, line := range lines {
			writeIndented(&sb, "  ", line)
		}
		sb.WriteString("\n")
	}

	for _, r := range c.inlineRecipes {
		sb.WriteString(r + "\n")
	}
	c.inlineRecipes = nil

	if asRecipe {
		rn := c.selfRecipe
		if rn == "" {
			rn = recipeNameFor(name)
		}
		sb.WriteString(fmt.Sprintf("recipe %q\n", rn))
	} else if name != "" {
		if flowName != "" {
			name = flowName
		}
		sb.WriteString(fmt.Sprintf("test %q\n", name))
		if len(tags) > 0 {
			sb.WriteString("  @" + strings.Join(tags, " @") + "\n")
		}
	} else {
		sb.WriteString("test \"migrated flow\"\n")
	}
	sb.WriteString(body.String())

	return sb.String(), warnings, nil
}

// envPlaceholders lists the distinct ${NAME} placeholders in s.
func envPlaceholders(text string) []string {
	seen := map[string]bool{}
	var names []string
	var kept []string
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			kept = append(kept, l)
		}
	}
	s := strings.Join(kept, "\n")
	for {
		i := strings.Index(s, "${")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "}")
		if j < 0 {
			break
		}
		n := s[i+2 : i+j]
		if !plainIdentRE.MatchString(n) {
			s = s[i+j+1:]
			continue
		}
		if !seen[n] && !probeBuiltinEnv[n] {
			seen[n] = true
			names = append(names, n)
		}
		s = s[i+j+1:]
	}
	return names
}

var plainIdentRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// exprRE matches a ${...} reference.
var exprRE = regexp.MustCompile(`\$\{([^}]*)\}`)

// literalExprRE matches a JavaScript literal inside ${...}: 'text', "text" or a number.
var literalExprRE = regexp.MustCompile(`^\s*(?:'([^']*)'|"([^"]*)"|(-?[0-9]+(?:\.[0-9]+)?))\s*$`)

// maestroBuiltinEnv maps the built-in parameters Maestro sets for a flow that runs on a shard to the built-ins `probe test` sets (FP-267).
// A run that is not sharded has no ${PROBE_SHARD_INDEX}, so the shard number defaults to 1, which is what Maestro's MAESTRO_SHARD_ID is without
// sharding. MAESTRO_SHARD_INDEX counts from 0 in Maestro and PROBE_SHARD_INDEX counts from 1, so it maps to the same value and ConvertYAML warns
// (the shards stay distinct, which is what a file or screenshot name uses it for).
var maestroBuiltinEnv = map[string]string{
	"MAESTRO_SHARD_ID":    "${PROBE_SHARD_INDEX:-1}",
	"MAESTRO_SHARD_INDEX": "${PROBE_SHARD_INDEX:-1}",
	"MAESTRO_DEVICE_UDID": "${PROBE_DEVICE_ID}",
}

// probeBuiltinEnv are the ${NAME}s a run provides itself, so they are not variables to export before the run.
var probeBuiltinEnv = map[string]bool{"PROBE_DEVICE_ID": true, "PROBE_SHARD_INDEX": true, "PROBE_SHARD_COUNT": true}

// fixExpressions handles ${...} references that are not plain environment names. A literal
// ('abc', 42) is folded to its value, and maestro.copiedText becomes <clipboard>. Anything else is JavaScript (output.x,
// 'a' + Math.random()), which ProbeScript cannot evaluate, so its line becomes a TODO instead of
// a literal environment lookup that would never match.
func fixExpressions(line string) (string, []string) {
	var warns []string
	parts := strings.Split(line, "\n")
	for i, l := range parts {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		bad := ""
		l = exprRE.ReplaceAllStringFunc(l, func(m string) string {
			inner := m[2 : len(m)-1]
			inner = strings.ReplaceAll(inner, `\"`, `"`) // quoted in a generated string
			if plainIdentRE.MatchString(inner) {
				if to, ok := maestroBuiltinEnv[inner]; ok {
					return to
				}
				return m
			}
			if strings.TrimSpace(inner) == "maestro.copiedText" {
				return "<clipboard>" // FP-250: what copyTextFrom copied is what `copy text of ...` leaves in <clipboard>
			}
			if g := literalExprRE.FindStringSubmatch(inner); g != nil {
				return g[1] + g[2] + g[3]
			}
			if bad == "" {
				bad = m
			}
			return m
		})
		if bad != "" {
			indent := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
			l = indent + "# TODO: " + bad + " is a JavaScript expression, which ProbeScript does not evaluate — compute the value in a `run dart:` block or store it with `store \"...\" as name`: " + strings.TrimSpace(l)
			warns = append(warns, fmt.Sprintf("JavaScript expression %s is not supported; the step was left as a TODO", bad))
		}
		parts[i] = l
	}
	return strings.Join(parts, "\n"), warns
}

// writeIndented writes line to sb, prefixing every line of a (possibly
// multi-line, e.g. a converted retry/repeat block or evalScript) step
// with indent. A plain fmt.Sprintf("%s%s", indent, line) would only
// indent the first line — everything after an embedded "\n" would keep
// whatever indentation its producer already baked in, which breaks
// ProbeScript's indentation-sensitive block parsing for nested steps.
func writeIndented(sb *strings.Builder, indent, line string) {
	if line == "" {
		return
	}
	for _, l := range strings.Split(line, "\n") {
		if l == "" {
			continue
		}
		sb.WriteString(indent + l + "\n")
	}
}

// convertNestedSteps converts the `commands` list inside a Maestro `retry`
// or `repeat` block into an indented ProbeScript body, for nesting inside
// the retry/repeat block's own line. Recurses naturally: a nested step that
// is itself a retry/repeat block returns its own multi-line body, which
// writeIndented re-indents relative to whatever indent this call was given,
// so arbitrarily nested blocks compound their indentation correctly.
func (c *converter) convertNestedSteps(commands interface{}) (string, []string) {
	var nested []MaestroStep
	if list, ok := commands.([]interface{}); ok {
		for _, c := range list {
			switch cs := c.(type) {
			case map[string]interface{}:
				nested = append(nested, MaestroStep(cs))
			case string:
				nested = append(nested, MaestroStep{"_cmd": cs})
			}
		}
	}
	var sb strings.Builder
	lines, warnings := c.convertSeq(nested)
	for _, line := range lines {
		writeIndented(&sb, "  ", line)
	}
	return strings.TrimSuffix(sb.String(), "\n"), warnings
}

// convertStep converts one Maestro step map to a ProbeScript line.
// stateFilter reports the first of enabled/checked/focused keys in an
// assertVisible selector map whose value is a bool, so ProbeScript can check
// that one state. It returns ok=false when there is nothing to convert.
func stateFilter(step MaestroStep) (key string, on bool, ok bool) {
	m, ok := step["assertVisible"].(map[string]interface{})
	if !ok {
		return "", false, false
	}
	_, hasID := m["id"].(string)
	_, hasText := m["text"].(string)
	if !hasID && !hasText {
		return "", false, false
	}
	for _, key := range []string{"enabled", "checked", "focused", "selected"} {
		if v, ok := m[key].(bool); ok {
			return key, v, true
		}
	}
	return "", false, false
}

func (c *converter) convertStep(step MaestroStep) (string, string) {
	if todo, warn := normalizeStepIDs(step); todo != "" {
		return todo, warn
	}
	if todo, warn := unsupportedSelectorTODO(step); todo != "" {
		return todo, warn
	}
	normalizeStepText(step)
	if line, ok := seeAnyLine(step); ok {
		return applyOptional(step, line), ""
	}
	var line string
	var warn string
	if key, on, ok := stateFilter(step); ok {
		sel := selectorVal(step["assertVisible"])
		switch key {
		case "enabled":
			if on {
				line = fmt.Sprintf("see %s is enabled", sel)
			} else {
				line = fmt.Sprintf("see %s is disabled", sel)
			}
		case "checked":
			if on {
				line = fmt.Sprintf("see %s is checked", sel)
			} else {
				line = fmt.Sprintf("don't see %s is checked", sel)
			}
		case "focused":
			if on {
				line = fmt.Sprintf("see %s is focused", sel)
			} else {
				line = fmt.Sprintf("don't see %s is focused", sel)
			}
		case "selected":
			if on {
				line = fmt.Sprintf("see %s is selected", sel)
			} else {
				line = fmt.Sprintf("don't see %s is selected", sel)
			}
		}
		warn = ""
	} else {
		line, warn = c.convertStepInner(step)
	}
	line = applyOptional(step, line)
	if keys := droppedSelectorKeys(step); len(keys) > 0 {
		joined := strings.Join(keys, ", ")
		note := fmt.Sprintf("# TODO: selector key(s) %s not converted: the step uses only its text or id", joined)
		line = note + "\n" + line
		w := fmt.Sprintf("selector key(s) %s dropped", joined)
		if warn != "" {
			w = warn + "; " + w
		}
		warn = w
	}
	if pat := regexSelector(step); pat != "" && !isPlainWaitAlternation(step) {
		if withMode, ok := regexModeLine(step, line, pat); ok {
			// FP-258: the text selector is a regular expression in Maestro, and `regex "..."` compares the whole text the same way.
			return withMode, warn
		}
		note := fmt.Sprintf("# TODO: Maestro matches %q as a regular expression; ProbeScript matches text literally here — rewrite it to one literal text (or use `see regex \"...\"`)", pat)
		line = note + "\n" + line
		w := fmt.Sprintf("selector %q is a regex in Maestro and a literal text in ProbeScript", pat)
		if warn != "" {
			w = warn + "; " + w
		}
		warn = w
	}
	return line, warn
}

// defaultRepeatWhileBound mirrors parser.DefaultLoopMax, the bound of a conditional loop that does not write one.
const defaultRepeatWhileBound = 10

// conditionMap reads a Maestro condition (`when:` / `while:`) as a map with string keys. YAML reads the key `true:` of a script condition as a
// boolean, so the map comes as map[interface{}]interface{} and its keys are turned into their text here.
func conditionMap(v interface{}) map[string]interface{} {
	switch m := v.(type) {
	case map[string]interface{}:
		return m
	case map[interface{}]interface{}:
		out := make(map[string]interface{}, len(m))
		for k, val := range m {
			out[fmt.Sprint(k)] = val
		}
		return out
	}
	return nil
}

// maestroPlatform reads the platform of a Maestro condition (`platform: iOS`) as ProbeScript spells it. ok is false when the value is
// neither iOS nor Android (Maestro also knows Web).
func maestroPlatform(raw string) (plat string, ok bool) {
	plat = strings.ToLower(strings.TrimSpace(raw))
	return plat, plat == "android" || plat == "ios"
}

// indentBlock indents every line of a converted block by one level, to nest it in an `if platform is ...` block.
func indentBlock(block string) string {
	return "  " + strings.ReplaceAll(block, "\n", "\n  ")
}

// convertRepeatWhile converts `repeat: {while: {visible|notVisible: "X"}, times: N, commands: [...]}` into
// `repeat while "X" appears` / `repeat until "X" appears` with an upper bound (`times`, or ProbeScript's default
// when Maestro gave none, which is said in a warning). A `platform: iOS|Android` in the condition (Maestro ANDs the
// keys) wraps the loop in `if platform is ...`; on its own it becomes `repeat N times` inside that block, which needs `times`.
// Regex and script (`true:`, JavaScript) conditions stay TODOs with a warning.
func (c *converter) convertRepeatWhile(m map[string]interface{}) (string, string) {
	cond := conditionMap(m["while"])
	var word, raw, key string
	for _, k := range []string{"visible", "notVisible"} {
		if v, ok := cond[k].(string); ok {
			key, raw = k, v
		}
	}
	rawPlat, hasPlat := cond["platform"].(string)
	known := len(cond) == boolInt(hasPlat)+boolInt(key != "")
	if !known || (key == "" && !hasPlat) {
		return "# TODO: repeat while with a script or combined condition is not converted: rewrite it with \"repeat while \\\"X\\\" appears\" or \"repeat N times\"",
			"repeat while was not converted (unsupported condition)"
	}
	plat := ""
	if hasPlat {
		var ok bool
		if plat, ok = maestroPlatform(rawPlat); !ok {
			return fmt.Sprintf("# TODO: repeat while platform %q has no ProbeScript equivalent (only android and ios) — rewrite the loop by hand", rawPlat),
				"repeat while for platform " + rawPlat + " was not converted"
		}
	}
	var warns []string
	var line string
	times, _ := m["times"].(int)
	if key == "" {
		// platform only: the condition never changes, so the loop is a fixed count that only runs on that platform
		if times < 1 {
			return fmt.Sprintf("# TODO: repeat while platform %q never changes and Maestro gave no times limit: write \"repeat N times\" inside \"if platform is %s\" by hand", rawPlat, plat),
				"repeat while platform without a times limit was not converted"
		}
		line = fmt.Sprintf("repeat %d times", times)
	} else {
		text, lit := literalText(raw)
		if !lit {
			return fmt.Sprintf("# TODO: repeat while %s %q uses a regular expression: rewrite the condition by hand", key, raw),
				"repeat while with a regex condition was not converted"
		}
		word = "while"
		if key == "notVisible" {
			word = "until"
		}
		line = fmt.Sprintf("repeat %s %q appears", word, text)
		if times > 0 {
			line += fmt.Sprintf(" up to %d times", times)
		} else {
			warns = append(warns, fmt.Sprintf("repeat while has no times limit in Maestro; bounded to %d iterations", defaultRepeatWhileBound))
		}
	}
	body, ws := c.convertNestedSteps(m["commands"])
	warns = append(warns, ws...)
	if body != "" {
		line += "\n" + body
	}
	if plat != "" {
		line = "if platform is " + plat + "\n" + indentBlock(line)
	}
	return line, strings.Join(warns, "; ")
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// convertConditionalRunFlow converts `runFlow: {when: {visible|notVisible: "X"},
// commands: [...]}` (or `file:` instead of `commands:`) into an `if "X" appears`
// block (`otherwise` for notVisible), and `when: {platform: iOS|Android}` into `if platform is ios|android`.
// Maestro ANDs the keys of `when`, so platform with visible or notVisible becomes the one block inside the other.
// A script condition (`true:`, JavaScript), a Web platform and other combinations stay TODOs with a warning.
func (c *converter) convertConditionalRunFlow(mp map[string]interface{}) (string, string) {
	when := conditionMap(mp["when"])
	var body string
	var warns []string
	if _, hasFile := mp["file"]; hasFile {
		inner, w := c.convertStepInner(MaestroStep{"runFlow": map[string]interface{}{"file": mp["file"], "env": mp["env"]}})
		body, warns = "  "+strings.ReplaceAll(inner, "\n", "\n  "), appendNonEmpty(warns, w)
	} else if mp["env"] != nil {
		inner, w := c.convertInlineRunFlow(map[string]interface{}{"commands": mp["commands"], "env": mp["env"]})
		body, warns = "  "+strings.ReplaceAll(inner, "\n", "\n  "), appendNonEmpty(warns, w)
	} else {
		var ws []string
		body, ws = c.convertNestedSteps(mp["commands"])
		warns = append(warns, ws...)
	}
	if body == "" {
		body = "  log \"nothing to do\""
	}
	plat := ""
	rawPlat, hasPlat := when["platform"].(string)
	if hasPlat {
		var ok bool
		if plat, ok = maestroPlatform(rawPlat); !ok {
			return fmt.Sprintf("# TODO: runFlow when platform %q has no ProbeScript equivalent (only android and ios) — inline the commands by hand", rawPlat),
				"conditional runFlow for platform " + rawPlat + " was not converted"
		}
	}
	visible, hasVisible := when["visible"].(string)
	notVisible, hasNotVisible := when["notVisible"].(string)
	if len(when) != boolInt(hasPlat)+boolInt(hasVisible)+boolInt(hasNotVisible) || (hasVisible && hasNotVisible) || len(when) == 0 {
		return "# TODO: runFlow with a platform/script condition is not converted — inline the steps by hand",
			"conditional runFlow was not converted (unsupported condition)"
	}
	if !hasVisible && !hasNotVisible {
		return fmt.Sprintf("if platform is %s\n%s", plat, body), strings.Join(warns, "; ")
	}
	key, raw := "visible", visible
	if hasNotVisible {
		key, raw = "notVisible", notVisible
	}
	text, lit := literalText(raw)
	if !lit {
		return fmt.Sprintf("# TODO: runFlow when %s %q uses a regular expression — rewrite the condition and inline the commands by hand", key, raw),
			"conditional runFlow with a regex condition was not converted"
	}
	var line string
	if key == "visible" {
		line = fmt.Sprintf("if %q appears\n%s", text, body)
	} else {
		line = fmt.Sprintf("if %q appears\n  log %q\notherwise\n%s", text, "skipped: "+text+" is visible", body)
	}
	if plat != "" {
		line = "if platform is " + plat + "\n" + indentBlock(line)
	}
	return line, strings.Join(warns, "; ")
}

// convertInlineRunFlow converts `runFlow: {commands: [...]}` (no file) by inlining its steps. A
// label becomes a comment; env is dropped with a warning.
func (c *converter) convertInlineRunFlow(val interface{}) (string, string) {
	mp, _ := val.(map[string]interface{})
	cmds, ok := mp["commands"].([]interface{})
	if !ok || len(cmds) == 0 {
		return "# TODO: runFlow without a file or commands is not converted — inline the steps by hand",
			"runFlow without a file target was not converted"
	}
	var nested []MaestroStep
	for _, it := range cmds {
		switch cs := it.(type) {
		case map[string]interface{}:
			nested = append(nested, MaestroStep(cs))
		case string:
			nested = append(nested, MaestroStep{"_cmd": cs})
		}
	}
	lines, warns := c.convertSeq(nested)
	if mp["env"] != nil {
		// FP-260: the commands become a recipe of their own, called with the env values as named arguments, so ${NAME} inside them reads the call's value
		// and nothing leaks into the flow around them
		suffix, ew := envCallArgs(mp["env"])
		warns = append(warns, ew...)
		if suffix != "" {
			name := c.inlineRecipeName()
			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("recipe %q\n", name))
			for _, l := range lines {
				writeIndented(&sb, "  ", l)
			}
			if !c.probing { // unconsumedOptions converts the step again to see what an option changes; that must not define the recipe twice
				c.inlineRecipes = append(c.inlineRecipes, sb.String())
			}
			lines = []string{name + suffix}
		}
	}
	if label, ok := mp["label"].(string); ok && label != "" {
		lines = append([]string{"# " + strings.ReplaceAll(label, "\n", " ")}, lines...)
	}
	return strings.Join(lines, "\n"), strings.Join(warns, "; ")
}

// inlineRecipeName is the name of the next recipe made for an inline runFlow with env: "inline <flow name> <n>", with the words of the flow's name so two
// converted files never define the same recipe.
func (c *converter) inlineRecipeName() string {
	words := strings.Fields(strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, c.docName)))
	if len(words) == 0 {
		words = []string{"flow"}
	}
	return fmt.Sprintf("inline %s %d", strings.Join(words, " "), len(c.inlineRecipes)+1)
}

// argNameRE is the name of a recipe argument (see isArgName in the parser).
var argNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envCallArgs writes the `env:` of a runFlow as the named arguments of a recipe call: ` with A="x" B="y"`, in name order (empty when there is nothing to pass).
// A value that is not text, a number or a boolean, and a name a recipe argument cannot have, are left out with a warning. Values are written as they are in the flow,
// so a secret belongs in `${NAME}` (passed with `probe test -e`), not in the flow.
func envCallArgs(env interface{}) (string, []string) {
	m, ok := env.(map[string]interface{})
	if !ok {
		return "", []string{"runFlow env is not a list of NAME: value entries and was dropped"}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts, warns []string
	for _, k := range keys {
		if !argNameRE.MatchString(k) {
			warns = append(warns, fmt.Sprintf("runFlow env %q is not a valid argument name (letters, digits and underscores) and was dropped", k))
			continue
		}
		var val string
		switch v := m[k].(type) {
		case string:
			val = v
		case nil:
			val = ""
		case bool, int, int64, uint64, float64:
			val = fmt.Sprint(v)
		default:
			warns = append(warns, fmt.Sprintf("runFlow env %s is not text and was dropped", k))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%q", k, val))
	}
	if len(parts) == 0 {
		return "", warns
	}
	return " with " + strings.Join(parts, " "), warns
}

func appendNonEmpty(s []string, v string) []string {
	if v != "" {
		s = append(s, v)
	}
	return s
}

// literalText turns a Maestro text selector (a regular expression) into the
// literal text it stands for when it has no real regex semantics: escaped
// characters are unescaped (`time\\.` -> `time.`), a leading/trailing `.*` is
// dropped (ProbeScript text selectors already match substrings), and parentheses
// are literal. ok is false for anything else (alternation, classes, quantifiers,
// a wildcard in the middle).
func literalText(s string) (string, bool) {
	s = strings.TrimPrefix(s, ".*")
	s = strings.TrimSuffix(s, ".*")
	var sb strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; r {
		case '\\':
			if i+1 >= len(rs) {
				return "", false
			}
			i++
			sb.WriteRune(rs[i])
		case '$':
			// a ${NAME} or ${NAME:-default} environment reference is text to fill in (FP-260), not a regex end anchor: it stays as written
			if end := envRefEnd(rs, i); end > 0 {
				sb.WriteString(string(rs[i : end+1]))
				i = end
				continue
			}
			return "", false
		case '|', '[', ']', '{', '}', '*', '+', '?', '^':
			return "", false
		case '.':
			if i+1 < len(rs) && (rs[i+1] == '*' || rs[i+1] == '+') {
				return "", false
			}
			sb.WriteRune(r)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String(), true
}

// envRefEnd returns the index of the closing brace of the ${NAME} or ${NAME:-default} reference that starts at rs[i], or -1 when none starts there.
func envRefEnd(rs []rune, i int) int {
	if i+2 >= len(rs) || rs[i] != '$' || rs[i+1] != '{' {
		return -1
	}
	j := i + 2
	for j < len(rs) && (rs[j] == '_' || unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j])) {
		j++
	}
	if j == i+2 || j >= len(rs) {
		return -1
	}
	if rs[j] == '}' {
		return j
	}
	if rs[j] == ':' && j+1 < len(rs) && rs[j+1] == '-' {
		for k := j + 2; k < len(rs); k++ {
			if rs[k] == '}' {
				return k
			}
		}
	}
	return -1
}

// stepText returns a pointer-like accessor to the selector text of a step that
// carries one (tapOn / assertVisible / assertNotVisible text, extendedWaitUntil
// visible / notVisible), plus a setter.
func stepText(step MaestroStep) (text string, set func(string)) {
	for key, val := range step {
		switch key {
		case "tapOn", "assertVisible", "assertNotVisible":
			if t, ok := val.(string); ok {
				k := key
				return t, func(n string) { step[k] = n }
			}
			if m, ok := val.(map[string]interface{}); ok {
				if t, ok := m["text"].(string); ok {
					return t, func(n string) { m["text"] = n }
				}
			}
		case "extendedWaitUntil":
			if m, ok := val.(map[string]interface{}); ok {
				for _, f := range []string{"visible", "notVisible"} {
					if t, ok := m[f].(string); ok {
						ff := f
						return t, func(n string) { m[ff] = n }
					}
				}
			}
		}
	}
	return "", nil
}

// normalizeStepText rewrites a regex-looking selector to the literal text it
// stands for, when there is one.
func normalizeStepText(step MaestroStep) {
	text, set := stepText(step)
	if set == nil || text == "" || plainAlternation(text) != nil {
		return
	}
	if oneSidedWildcard(text) {
		return // `Item.*` keeps its anchor: the converter writes it as a `regex` selector
	}
	if lit, ok := literalText(text); ok && lit != text {
		set(lit)
	}
}

// unsupportedSelectorTODO catches the selector forms of tapOn / assertVisible / ... that have
// no ProbeScript equivalent (relative selectors: below, above, leftOf, rightOf, childOf,
// containsChild, index, traits, ...). They used to print as a Go map ("tap on \"map[below:...]\"").
func unsupportedSelectorTODO(step MaestroStep) (string, string) {
	for _, key := range []string{"tapOn", "longPressOn", "doubleTapOn", "assertVisible", "assertNotVisible"} {
		m, ok := step[key].(map[string]interface{})
		if !ok {
			continue
		}
		if _, point := m["point"]; point {
			continue // handled by its own TODO
		}
		_, hasID := m["id"].(string)
		_, hasText := m["text"].(string)
		if hasID || hasText {
			continue
		}
		var parts []string
		for k, v := range m {
			parts = append(parts, fmt.Sprintf("%s: %v", k, v))
		}
		sort.Strings(parts)
		return fmt.Sprintf("# TODO: %s with a selector ProbeScript cannot express (%s) — pick an id or text selector", key, strings.Join(parts, ", ")),
			fmt.Sprintf("%s selector (%s) has no ProbeScript equivalent", key, strings.Join(parts, ", "))
	}
	return "", ""
}

// scopedSelectorKeys maps the Maestro selector keys that scope a selector to another one onto the ProbeScript word that writes it (FP-173). childOf reads as `in`:
// Maestro means a direct child and `in` matches at any depth.
var scopedSelectorKeys = map[string]string{
	"below": "below", "above": "above", "leftOf": "left of", "rightOf": "right of",
	"childOf": "in", "containsChild": "containing", "containsDescendants": "containing",
}

// scopedOperand writes the id or text a Maestro selector (a map with id or text, or a plain text) names, and false when it names neither or
// the id cannot be written as a ProbeScript #id.
func scopedOperand(v interface{}) (string, bool) {
	switch o := v.(type) {
	case string:
		return fmt.Sprintf("%q", o), o != ""
	case map[string]interface{}:
		for k := range o {
			if k != "id" && k != "text" {
				return "", false // a selector of its own with more keys is not written as one operand
			}
		}
		if id, ok := o["id"].(string); ok {
			clean, ok := cleanID(id)
			return "#" + clean, ok
		}
		if text, ok := o["text"].(string); ok {
			return fmt.Sprintf("%q", text), text != ""
		}
	}
	return "", false
}

// scopedSelector converts a tapOn / assertVisible selector map that has an id or text and one scoping key (below, above, leftOf, rightOf, childOf, containsChild,
// containsDescendants) into the ProbeScript selector, `"Buy" in #card` for instance. key is the Maestro key it consumed; ok is false when the selector is not of that
// form (more than one scoping key, a scoping selector of more than an id or text, a list of several descendants), and the step then converts as it did before.
func scopedSelector(v interface{}) (sel string, key string, ok bool) {
	m, isMap := v.(map[string]interface{})
	if !isMap {
		return "", "", false
	}
	for k := range m {
		if _, scoped := scopedSelectorKeys[k]; scoped {
			if key != "" {
				return "", "", false
			}
			key = k
		}
	}
	if key == "" {
		return "", "", false
	}
	var tgt string
	if id, has := m["id"].(string); has {
		clean, good := cleanID(id)
		if !good {
			return "", "", false
		}
		tgt = "#" + clean
	} else if text, has := m["text"].(string); has && text != "" {
		tgt = fmt.Sprintf("%q", text)
	} else {
		return "", "", false
	}
	ref := m[key]
	if list, isList := ref.([]interface{}); isList {
		if key != "containsDescendants" || len(list) == 0 {
			return "", "", false
		}
		// FP-241: several descendants are all required, `#card containing "A" and "B"`.
		ops := make([]string, 0, len(list))
		for _, item := range list {
			op, good := scopedOperand(item)
			if !good {
				return "", "", false
			}
			ops = append(ops, op)
		}
		return tgt + " containing " + strings.Join(ops, " and "), key, true
	}
	if key == "childOf" {
		// FP-241: a childOf inside a childOf is a chain of containers, `"Buy" in #row in #list`.
		ops, good := scopedChain(ref)
		if !good {
			return "", "", false
		}
		return tgt + " in " + strings.Join(ops, " in "), key, true
	}
	op, good := scopedOperand(ref)
	if !good {
		return "", "", false
	}
	return tgt + " " + scopedSelectorKeys[key] + " " + op, key, true
}

// scopedChain writes the operands of a childOf selector that may hold another childOf (any depth), nearest first: {id: row, childOf: {id: list}} is
// ["#row", "#list"]. ok is false when a level has more than an id or a text and its childOf.
func scopedChain(v interface{}) ([]string, bool) {
	var ops []string
	for depth := 0; depth < 16; depth++ {
		m, isMap := v.(map[string]interface{})
		if !isMap {
			op, ok := scopedOperand(v)
			if !ok {
				return nil, false
			}
			return append(ops, op), true
		}
		level := map[string]interface{}{}
		for k, val := range m {
			if k != "childOf" {
				level[k] = val
			}
		}
		op, ok := scopedOperand(level)
		if !ok {
			return nil, false
		}
		ops = append(ops, op)
		next, nested := m["childOf"]
		if !nested {
			return ops, true
		}
		v = next
	}
	return nil, false
}

// selectorOnlyKeys are the Maestro selector keys that narrow which element matches; a ProbeScript step that takes only an id or a text loses them.
var selectorOnlyKeys = map[string]bool{
	"index": true, "enabled": true, "checked": true, "focused": true, "selected": true, "below": true, "above": true, "leftOf": true, "rightOf": true,
	"childOf": true, "containsChild": true, "containsDescendants": true, "traits": true, "width": true, "height": true, "tolerance": true, "css": true,
}

// droppedSelectorKeys lists selector keys that are silently lost when a step
// converts using only its text or id. It returns nil when there is nothing to
// report.
func droppedSelectorKeys(step MaestroStep) []string {
	convertedKey := ""
	if key, _, ok := stateFilter(step); ok {
		convertedKey = key
	}
	dropped := map[string]bool{}
	for _, key := range []string{"tapOn", "longPressOn", "doubleTapOn", "assertVisible", "assertNotVisible"} {
		m, ok := step[key].(map[string]interface{})
		if !ok {
			continue
		}
		if stateKey, _, isState := actionStateKey(m); isState && key != "assertVisible" && key != "assertNotVisible" {
			convertedKey = stateKey // FP-259: written as a state word after the selector
		}
		_, hasID := m["id"].(string)
		_, hasText := m["text"].(string)
		if !hasID && !hasText {
			continue
		}
		_, scopedKey, _ := scopedSelector(m)
		_, indexed := indexedSelector(m)
		for k := range m {
			if k == scopedKey {
				continue // converted into the selector (FP-173)
			}
			if k == "index" && indexed {
				continue // converted into an ordinal selector (FP-252)
			}
			if selectorOnlyKeys[k] && k != convertedKey {
				dropped[k] = true
			}
		}
	}
	// The selectors nested in a step (the wait, scroll and swipe targets) take an id or a text only: every other key is lost.
	for _, nest := range []struct{ step, key string }{
		{"extendedWaitUntil", "visible"}, {"extendedWaitUntil", "notVisible"}, {"scrollUntilVisible", "element"}, {"swipe", "from"},
	} {
		outer, ok := step[nest.step].(map[string]interface{})
		if !ok {
			continue
		}
		m, ok := outer[nest.key].(map[string]interface{})
		if !ok {
			continue
		}
		if _, hasID := m["id"].(string); !hasID {
			if _, hasText := m["text"].(string); !hasText {
				continue
			}
		}
		for k := range m {
			if selectorOnlyKeys[k] {
				dropped[k] = true
			}
		}
	}
	if len(dropped) == 0 {
		return nil
	}
	keys := make([]string, 0, len(dropped))
	for k := range dropped {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// applyOptional carries Maestro's `optional: true` over: a tap/long press/double
// tap becomes `... if visible` (skipped when the target is absent), an assertion
// gets the `optional` modifier. It only touches single-line converted steps.
func applyOptional(step MaestroStep, line string) string {
	if strings.Contains(line, "\n") || strings.HasPrefix(line, "#") {
		return line
	}
	for key, val := range step {
		m, ok := val.(map[string]interface{})
		if !ok {
			continue
		}
		if opt, _ := m["optional"].(bool); !opt {
			continue
		}
		switch key {
		case "tapOn", "longPressOn", "doubleTapOn":
			return line + " if visible"
		case "assertVisible", "assertNotVisible":
			return line + " optional"
		}
	}
	return line
}

// seeAnyLine converts assertVisible / assertNotVisible with a plain "A|B" alternation to
// `see any of` / `don't see any of`. ok is false when it does not apply.
func seeAnyLine(step MaestroStep) (string, bool) {
	for key, neg := range map[string]bool{"assertVisible": false, "assertNotVisible": true} {
		val, present := step[key]
		if !present {
			continue
		}
		text, _ := val.(string)
		if m, isMap := val.(map[string]interface{}); isMap {
			text, _ = m["text"].(string)
		}
		alts := plainAlternation(text)
		if len(alts) < 2 {
			continue
		}
		quoted := make([]string, len(alts))
		for i, a := range alts {
			quoted[i] = fmt.Sprintf("%q", a)
		}
		prefix := "see any of "
		if neg {
			prefix = "don't see any of "
		}
		return prefix + strings.Join(quoted, ", "), true
	}
	return "", false
}

// regexSelector returns the selector text of a step when it still uses regex
// syntax that cannot be reduced to a literal (alternation outside waits,
// classes, quantifiers, a wildcard in the middle).
func regexSelector(step MaestroStep) string {
	text, _ := stepText(step)
	if !isRegexText(text) {
		return ""
	}
	return text
}

// isRegexText reports whether a Maestro text selector means more than the literal text it shows. Maestro compares the whole text with the
// expression, so a leading and a trailing `.*` together (`.*Continue.*`) are the same as a substring and are not regex here, but `Item.*` (starts with)
// and `.*Item` (ends with) are, as is anything with a class, an alternation or a quantifier.
func isRegexText(text string) bool {
	if text == "" || strings.HasPrefix(text, "#") {
		return false
	}
	if _, ok := literalText(text); !ok {
		return true
	}
	return oneSidedWildcard(text)
}

// oneSidedWildcard reports whether a text has a `.*` at one end only (an unescaped one). That is a "starts with" or "ends with", which a substring
// match would widen.
func oneSidedWildcard(text string) bool {
	lead := strings.HasPrefix(text, ".*")
	trail := strings.HasSuffix(text, ".*") && !strings.HasSuffix(text, `\.*`) && len(text) > 2
	return lead != trail && text != ".*"
}

// regexModeLine writes the `regex` mode before the quoted text of a converted tapOn / assertVisible / assertNotVisible line. ok is false when the
// step is not one of these or the line does not hold the quoted pattern, and the caller keeps its TODO.
func regexModeLine(step MaestroStep, line, pat string) (string, bool) {
	switch {
	case step["tapOn"] != nil, step["assertVisible"] != nil, step["assertNotVisible"] != nil:
	default:
		return "", false
	}
	quoted := fmt.Sprintf("%q", pat)
	i := strings.Index(line, quoted)
	if i < 0 {
		return "", false
	}
	return line[:i] + "regex " + line[i:], true
}

// plainAlternation splits "A|B|C" into its alternatives when every alternative
// reduces to literal text, else returns nil.
func plainAlternation(s string) []string {
	if !strings.Contains(s, "|") {
		return nil
	}
	var alts []string
	for _, a := range strings.Split(s, "|") {
		a = strings.TrimSpace(a)
		lit, ok := literalText(a)
		if !ok || lit == "" {
			return nil
		}
		alts = append(alts, lit)
	}
	return alts
}

// isPlainWaitAlternation: an extendedWaitUntil whose text is a plain A|B|C
// alternation, which converts to `wait until any of ...` without a TODO.
func isPlainWaitAlternation(step MaestroStep) bool {
	m, ok := step["extendedWaitUntil"].(map[string]interface{})
	if !ok {
		return false
	}
	v, _ := m["visible"].(string)
	return len(plainAlternation(v)) > 1
}

func (c *converter) convertStepInner(step MaestroStep) (string, string) {
	// Handle simple string command
	if cmd, ok := step["_cmd"].(string); ok {
		return convertStringStep(cmd)
	}

	for key, val := range step {
		switch key {
		case "launchApp":
			return c.convertLaunchApp(val)

		case "stopApp":
			return c.convertKillOrStop("stopApp", val)

		case "killApp":
			return c.convertKillOrStop("killApp", val)

		case "tapOn":
			if line, warn, handled := tapPointOrRepeat("tapOn", "tap", val); handled {
				return line, warn
			}
			if point, ok := relativePoint(val); ok {
				if pt, valid := probePoint(point); valid && onlyKey(val, "point") {
					return "tap at " + pt, ""
				}
				return fmt.Sprintf("# TODO: tapOn used a relative point (%s) — ProbeScript is selector-only, no coordinate-tap equivalent; pick a real selector for this element", point),
					"tapOn used a relativePoint selector (no coordinate-tap equivalent in ProbeScript)"
			}
			return fmt.Sprintf("tap on %s", actionSelectorVal(val)), ""

		case "longPressOn":
			if line, warn, handled := tapPointOrRepeat("longPressOn", "long press", val); handled {
				return line, warn
			}
			if point, ok := relativePoint(val); ok {
				if pt, valid := probePoint(point); valid && onlyKey(val, "point") {
					return "long press at " + pt, ""
				}
				return fmt.Sprintf("# TODO: longPressOn used a relative point (%s) — ProbeScript is selector-only, no coordinate-tap equivalent; pick a real selector for this element", point),
					"longPressOn used a relativePoint selector (no coordinate-tap equivalent in ProbeScript)"
			}
			return fmt.Sprintf("long press on %s", actionSelectorVal(val)), ""

		case "doubleTapOn":
			if line, warn, handled := tapPointOrRepeat("doubleTapOn", "double tap", val); handled {
				return line, warn
			}
			if point, ok := relativePoint(val); ok {
				if pt, valid := probePoint(point); valid && onlyKey(val, "point") {
					return "double tap at " + pt, ""
				}
				return fmt.Sprintf("# TODO: doubleTapOn used a relative point (%s) — ProbeScript is selector-only, no coordinate-tap equivalent; pick a real selector for this element", point),
					"doubleTapOn used a relativePoint selector (no coordinate-tap equivalent in ProbeScript)"
			}
			return fmt.Sprintf("double tap on %s", actionSelectorVal(val)), ""

		case "inputText":
			return fmt.Sprintf("type %s", quoteVal(val)), ""

		case "clearState":
			return c.convertClearState(val)

		case "assertVisible":
			return fmt.Sprintf("see %s", selectorVal(val)), ""

		case "assertNotVisible":
			return fmt.Sprintf("don't see %s", selectorVal(val)), ""

		case "scroll", "scrollDown":
			return "scroll down", ""

		case "scrollUp":
			return "scroll up", ""

		case "scrollUntilVisible":
			// `scroll <direction> until <target> appears` scrolls toward the target, like
			// Maestro's step, and (as a real scroll) also leaves a soft keyboard behind.
			dir := "down"
			target := ""
			warn := ""
			if m, ok := val.(map[string]interface{}); ok {
				if d, ok := m["direction"].(string); ok && d != "" {
					dir = strings.ToLower(d)
				}
				target = tapFieldSelector(m["element"])
				if _, hasTimeout := m["timeout"]; hasTimeout {
					warn = "scrollUntilVisible timeout/speed/visibility options were not carried over"
				}
			}
			if target == "" {
				return fmt.Sprintf("scroll %s", dir),
					"scrollUntilVisible without an id or text element — approximated as a single scroll"
			}
			return fmt.Sprintf("scroll %s until %s appears", dir, target), warn

		case "eraseText":
			return eraseTextStep(val)

		case "extendedWaitUntil":
			m, ok := val.(map[string]interface{})
			if !ok {
				break
			}
			// helper to compute timeout clause
			timeoutSec := ""
			if tval, hasTimeout := m["timeout"]; hasTimeout {
				if tnum, ok := toFloat64(tval); ok && tnum > 0 {
					sec := int(tnum / 1000.0)
					if float64(sec)*1000 < tnum {
						sec++
					}
					if sec < 1 {
						sec = 1
					}
					timeoutSec = fmt.Sprintf(" within %d seconds", sec)
				}
			}
			var warnParts []string
			if opt, _ := m["optional"].(bool); opt {
				warnParts = append(warnParts, "'optional: true' not preserved — `wait until` has no optional variant, this step will now fail the test if the target never appears")
			}
			// visible forms
			if v, ok := m["visible"]; ok {
				switch vv := v.(type) {
				case string:
					if alts := plainAlternation(vv); len(alts) > 1 {
						quoted := make([]string, len(alts))
						for i, a := range alts {
							quoted[i] = fmt.Sprintf("%q", a)
						}
						return "wait until any of " + strings.Join(quoted, ", ") + " appears" + timeoutSec, strings.Join(warnParts, "; ")
					}
					return fmt.Sprintf("wait until %q appears%s", vv, timeoutSec), strings.Join(warnParts, "; ")
				case map[string]interface{}:
					if id, ok := vv["id"].(string); ok && id != "" {
						return fmt.Sprintf("wait until #%s appears%s", id, timeoutSec), strings.Join(warnParts, "; ")
					}
					if txt, ok := vv["text"].(string); ok && txt != "" {
						if alts := plainAlternation(txt); len(alts) > 1 {
							quoted := make([]string, len(alts))
							for i, a := range alts {
								quoted[i] = fmt.Sprintf("%q", a)
							}
							return "wait until any of " + strings.Join(quoted, ", ") + " appears" + timeoutSec, strings.Join(warnParts, "; ")
						}
						return fmt.Sprintf("wait until %q appears%s", txt, timeoutSec), strings.Join(warnParts, "; ")
					}
					// selector not supported
					return "# TODO: extendedWaitUntil selector not converted", "extendedWaitUntil selector not converted"
				}
			}
			// notVisible forms
			if nv, ok := m["notVisible"]; ok {
				switch vv := nv.(type) {
				case string:
					return fmt.Sprintf("wait until %q disappears%s", vv, timeoutSec), strings.Join(warnParts, "; ")
				case map[string]interface{}:
					if id, ok := vv["id"].(string); ok && id != "" {
						return fmt.Sprintf("wait until #%s disappears%s", id, timeoutSec), strings.Join(warnParts, "; ")
					}
					if txt, ok := vv["text"].(string); ok && txt != "" {
						return fmt.Sprintf("wait until %q disappears%s", txt, timeoutSec), strings.Join(warnParts, "; ")
					}
					return "# TODO: extendedWaitUntil selector not converted", "extendedWaitUntil selector not converted"
				}
			}
			// no recognizable selector
			return "# TODO: extendedWaitUntil selector not converted", "extendedWaitUntil selector not converted"

		case "swipe":
			if m, ok := val.(map[string]interface{}); ok {
				if m["start"] != nil || m["end"] != nil {
					if step, ok := pointSwipe(m); ok {
						return step, ""
					}
					// A point swipe that is not two valid points has no ProbeScript form; `swipe down` would swipe the wrong way.
					return "# TODO: swipe start/end points have no ProbeScript equivalent — use `swipe up|down|left|right`, optionally `on \"target\"`",
						"swipe with start/end points was not converted (ProbeScript has no coordinate swipe)"
				}
				dir, _ := m["direction"].(string)
				dir = strings.ToLower(dir)
				switch dir {
				case "up", "down", "left", "right":
				default:
					return fmt.Sprintf("# TODO: swipe needs a direction (up, down, left or right), got %q", dir),
						"swipe without a usable direction was not converted"
				}
				var warns []string
				if _, has := m["duration"]; has {
					warns = append(warns, "swipe duration was not preserved (a direction swipe has no duration; `swipe from P to P over N ms` takes one)")
				}
				if from, ok := m["from"]; ok {
					target := from
					if fm, isMap := from.(map[string]interface{}); isMap && fm["point"] != nil {
						// The point inside the element has no form next to a direction: the swipe starts at the element's centre, which is Maestro's default.
						trimmed := make(map[string]interface{}, len(fm))
						for k, v := range fm {
							if k != "point" {
								trimmed[k] = v
							}
						}
						target = trimmed
						warns = append(warns, "swipe from: point was not preserved — the swipe starts at the centre of the element")
					}
					if sel := tapFieldSelector(target); sel != "" {
						return fmt.Sprintf("swipe %s on %s", dir, sel), strings.Join(warns, "; ")
					}
					warns = append(warns, "swipe from: selector has no id or text; the start element was not kept")
					return fmt.Sprintf("swipe %s", dir), strings.Join(warns, "; ")
				}
				return fmt.Sprintf("swipe %s", dir), strings.Join(warns, "; ")
			}
			return "swipe down", ""

		case "back":
			return "go back", ""

		case "pressKey":
			key, _ := val.(string)
			switch k := pressKeyName(key); k {
			case "back":
				return "go back", ""
			case "enter":
				return "press enter", ""
			case "home":
				return "press home", "" // FP-179
			case "tab", "escape", "backspace", "space", "up", "down", "left", "right":
				return "press " + k, ""
			case "lock", "power", "volume up", "volume down":
				// FP-256: a hardware key, pressed from the host. Android takes all four, an iOS simulator takes lock only.
				if k == "lock" {
					return "press lock", ""
				}
				return "press " + k, "press " + k + " runs on Android only; an iOS simulator has no " + k + " key and the step fails there"
			default:
				// ProbeScript has no other key steps (the Android TV remote keys among them); a made-up step would fail as an
				// unknown recipe call at runtime.
				return fmt.Sprintf("# TODO: pressKey %s has no ProbeScript equivalent (ProbeScript has `go back`, `press enter`, `press home`, `press lock`, `press power`, `press volume up`, `press volume down`, and `press` with tab, escape, backspace, space, up, down, left or right)", key),
					fmt.Sprintf("pressKey %s was not converted", key)
			}

		case "hideKeyboard", "closeKeyboard":
			return "close keyboard", ""

		case "waitForAnimationToEnd":
			return "wait for idle", ""

		case "wait":
			if m, ok := val.(map[string]interface{}); ok {
				if ms, ok := m["for"].(int); ok {
					secs := float64(ms) / 1000.0
					return fmt.Sprintf("wait %.1f seconds", secs), ""
				}
			}
			return "wait 1 seconds", ""

		case "runFlow":
			if mp, ok := val.(map[string]interface{}); ok && mp["when"] != nil {
				return c.convertConditionalRunFlow(mp)
			}
			path := runFlowPath(val)
			if path == "" {
				return c.convertInlineRunFlow(val)
			}
			recipe := c.recipeNameOf(path)
			use := strings.TrimSuffix(path, filepath.Ext(path)) + ".probe"
			if c.baseDir == "" {
				return fmt.Sprintf("# TODO: runFlow %s — convert that flow to a recipe (%q) and `use` it", path, recipe),
					fmt.Sprintf("runFlow %s was not converted (no source directory)", path)
			}
			if c.converted != nil {
				target, _ := filepath.Abs(filepath.Join(c.baseDir, path))
				if !c.converted[target] {
					c.uses = append(c.uses, use)
					return "# TODO: runFlow " + path + " is outside the migrate root and was not converted\n" + recipe,
						fmt.Sprintf("runFlow target %s is outside the migrate root and was not converted — migrate the parent directory (it holds both flows and helpers), or convert that file by hand", path)
				}
			}
			known := false
			for _, u := range c.uses {
				if u == use {
					known = true
				}
			}
			if !known {
				c.uses = append(c.uses, use)
			}
			warn := ""
			if c.converted == nil {
				target, _ := filepath.Abs(filepath.Join(c.baseDir, path))
				if c.recipeFiles[target] {
					// converted by this run
				} else if _, err := os.Stat(filepath.Join(c.baseDir, use)); err != nil {
					warn = fmt.Sprintf("runFlow %s: the helper is not converted by this run, so `use %q` will not resolve until it is — migrate its directory too (probe migrate maestro <dir>)", path, use)
				}
			}
			if m, ok := val.(map[string]interface{}); ok && m["env"] != nil {
				// FP-260: the env values go to the recipe as named arguments; ${NAME} inside it reads them
				suffix, ew := envCallArgs(m["env"])
				recipe += suffix
				for _, w := range ew {
					if warn != "" {
						warn += "; "
					}
					warn += fmt.Sprintf("runFlow %s: %s", path, w)
				}
			}
			return recipe, warn

		case "takeScreenshot":
			name := ""
			var warns []string
			of := ""
			switch v := val.(type) {
			case string:
				name = v
			case map[string]interface{}:
				name, _ = v["path"].(string)
				if name == "" {
					name, _ = v["name"].(string)
				}
				var w string
				of, w = cropOnClause("takeScreenshot", v["cropOn"])
				warns = appendNonEmpty(warns, w)
				if v["label"] != nil {
					warns = append(warns, "takeScreenshot label was not preserved")
				}
			}
			if name == "" {
				name = "screenshot"
			}
			return fmt.Sprintf("take screenshot %q%s", name, of), strings.Join(warns, "; ")

		case "evalScript":
			src, _ := val.(string)
			src = strings.Join(strings.Fields(src), " ")
			return fmt.Sprintf("# TODO: evalScript (JavaScript) is not converted — ProbeScript has no JavaScript: keep a constant with `store \"value\" as name`, or compute it in a `run dart:` block%s: %s", httpScriptHint(src), src),
				"evalScript requires manual conversion"

		case "runScript":
			return fmt.Sprintf("# TODO: runScript %s runs JavaScript, which ProbeScript does not — port it to ProbeScript steps or a `run dart:` block", scriptTarget(val)),
				"runScript requires manual conversion"

		case "assertTrue":
			src, _ := val.(string)
			src = strings.Join(strings.Fields(src), " ")
			if line, ok := simpleAssertTrue(src); ok {
				return line, ""
			}
			return fmt.Sprintf("# TODO: assertTrue %s is a JavaScript condition — use `see`/`if` on what is on screen, or compare values with `assert \"<a>\" equals \"<b>\"` / `assert \"<a>\" is not empty` (read a widget with `store text of ... as name` first)", src),
				"assertTrue requires manual conversion"

		case "copyTextFrom":
			if line, ok := copyTextFromStep(val); ok {
				return line, ""
			}
			return fmt.Sprintf("# TODO: copyTextFrom %s — read the text with `run dart:` and keep it with `store \"...\" as name`", copyTarget(val)),
				"copyTextFrom requires manual conversion"

		case "setAirplaneMode":
			state, ok := airplaneState(val)
			if !ok {
				return airplaneTODO(val),
					"setAirplaneMode takes enabled or disabled; left as a TODO comment"
			}
			return fmt.Sprintf("set airplane mode %s", state), ""

		case "repeat":
			if m, ok := val.(map[string]interface{}); ok {
				if _, hasWhile := m["while"]; hasWhile {
					return c.convertRepeatWhile(m)
				}
				times, _ := m["times"].(int)
				if times == 0 {
					times = 1
				}
				body, warns := c.convertNestedSteps(m["commands"])
				line := fmt.Sprintf("repeat %d times", times)
				if body != "" {
					line += "\n" + body
				}
				return line, strings.Join(warns, "; ")
			}

		case "retry":
			// Maestro's maxRetries counts the repeats after the first run (default 1, at most 3: its loop is `while (attempt <= maxRetries)`),
			// so maxRetries: 3 runs the commands up to 4 times. ProbeScript's `retry N times` counts every attempt, so N is maxRetries + 1.
			if m, ok := val.(map[string]interface{}); ok {
				maxRetries, retryWarns := maestroMaxRetries(m["maxRetries"])
				commands := m["commands"]
				if file, ok := m["file"].(string); ok {
					if _, hasCommands := m["commands"]; !hasCommands {
						commands = []interface{}{map[string]interface{}{"runFlow": file}}
					}
				}
				body, warns := c.convertNestedSteps(commands)
				warns = append(retryWarns, warns...)
				line := fmt.Sprintf("retry %d times", maxRetries+1)
				if body != "" {
					line += "\n" + body
				}
				return line, strings.Join(warns, "; ")
			}

		case "setPermissions":
			m, ok := val.(map[string]interface{})
			if !ok {
				break
			}
			perms, ok := m["permissions"].(map[string]interface{})
			if !ok {
				break
			}
			if other := c.otherAppID(m); other != "" {
				// allow/deny permission act on the app under test only: the other app's permissions would be set on the wrong app.
				return fmt.Sprintf("# TODO: setPermissions for %s — ProbeScript permission steps only act on the app under test", other),
					fmt.Sprintf("setPermissions for another app (%s) was not converted", other)
			}
			lines, warns := convertPermissions(perms)
			return strings.Join(lines, "\n"), strings.Join(warns, "; ")

		case "assertScreenshot":
			// Maestro's path is the reference image and thresholdPercentage the percentage that must match (default 95);
			// cropOn narrows both pictures to an element. They become `of`, `against` and `within` (FP-263).
			name := "screenshot"
			ref := ""
			of := ""
			threshold := defaultScreenshotThreshold
			var warns []string
			switch v := val.(type) {
			case string:
				ref = v
			case map[string]interface{}:
				if n, ok := v["path"].(string); ok && n != "" {
					ref = n
				} else if n, ok := v["name"].(string); ok && n != "" {
					name = n
				}
				var w string
				of, w = cropOnClause("assertScreenshot", v["cropOn"])
				warns = appendNonEmpty(warns, w)
				for _, k := range []string{"thresholdPercentage", "threshold"} {
					raw, has := v[k]
					if !has {
						continue
					}
					if f, ok := toFloat64(raw); ok && f > 0 && f <= 100 {
						threshold = f
					} else {
						warns = append(warns, fmt.Sprintf("assertScreenshot %s %v is not a number from above 0 to 100 (a variable or an expression is not read), so it was not preserved — Maestro's default of 95 percent is used", k, raw))
					}
				}
			}
			against := ""
			if ref != "" {
				stem := strings.TrimSuffix(filepath.Base(filepath.FromSlash(ref)), ".png")
				if stem != "" && stem != "." {
					name = stem
				}
				if rel, ok := baselineRef(ref); ok {
					against = fmt.Sprintf(" against %q", rel)
					if strings.Contains(rel, "/") {
						warns = append(warns, fmt.Sprintf("assertScreenshot path %q is read from the project folder (Maestro reads it from the flow's folder); move the image or change the path", ref))
					}
				} else {
					warns = append(warns, fmt.Sprintf("assertScreenshot path %q cannot be used as a baseline path (it is absolute, leaves the project folder or is not a .png file), so the baseline is named %q and kept in visual-baselines", ref, name))
				}
			}
			return fmt.Sprintf("compare screenshot %q%s%s within %s percent", name, of, against, strconv.FormatFloat(threshold, 'f', -1, 64)), strings.Join(warns, "; ")

		case "ifdef", "skipOn", "onlyOn":
			// A TODO line, never the Go value of the YAML node (it printed as map[platform:iOS]).
			return fmt.Sprintf("# TODO: %s is a platform condition on a whole flow, which ProbeScript has no step for — put `if platform is ios` inside the test, or use tags", key),
				fmt.Sprintf("'%s' requires manual platform condition", key)

		case "openLink":
			link := ""
			warn := ""
			switch v := val.(type) {
			case string:
				link = v
			case map[string]interface{}:
				link, _ = v["link"].(string)
				for _, k := range []string{"autoVerify", "browser"} {
					if v[k] != nil {
						warn = "openLink " + k + " was not preserved"
					}
				}
			}
			if link == "" {
				return "# TODO: openLink without a link was not converted", "openLink without a link was not converted"
			}
			return fmt.Sprintf("open link %q", link), warn

		case "setLocation":
			m, ok := val.(map[string]interface{})
			if !ok {
				break
			}
			lat, latOK := numToStr(m["latitude"])
			lng, lngOK := numToStr(m["longitude"])
			if latOK && lngOK {
				return fmt.Sprintf("set location %s, %s", lat, lng), ""
			}

		case "addMedia":
			var files []string
			switch v := val.(type) {
			case []interface{}:
				for _, f := range v {
					if str, ok := f.(string); ok && str != "" {
						files = append(files, str)
					}
				}
			case map[string]interface{}:
				if l, ok := v["files"].([]interface{}); ok {
					for _, f := range l {
						if str, ok := f.(string); ok && str != "" {
							files = append(files, str)
						}
					}
				}
			case string:
				if v != "" {
					files = append(files, v)
				}
			}
			if len(files) == 0 {
				return "# TODO: addMedia without files was not converted", "addMedia without files was not converted"
			}
			lines := make([]string, len(files))
			for i, f := range files {
				lines[i] = fmt.Sprintf("add media %q", f)
			}
			return strings.Join(lines, "\n"), ""

		case "assertWithAI":
			m, _ := val.(map[string]interface{})
			text, _ := m["assertion"].(string)
			if text == "" {
				return "# TODO: assertWithAI without an assertion was not converted", "assertWithAI without an assertion was not converted"
			}
			line := fmt.Sprintf("see %q with ai", text)
			if opt, _ := m["optional"].(bool); opt {
				line += " optional"
			}
			return line, ""

		case "assertNoDefectsWithAI":
			return "assert no defects with ai", ""

		case "extractTextWithAI":
			m, _ := val.(map[string]interface{})
			query, _ := m["query"].(string)
			name, _ := m["outputVariable"].(string)
			if name == "" {
				name = "aiOutput" // Maestro's default outputVariable
			}
			if query == "" {
				return "# TODO: extractTextWithAI needs a query and was not converted", "extractTextWithAI without a query was not converted"
			}
			return fmt.Sprintf("read %q with ai into %q", query, name), ""

		case "inputRandomText", "inputRandomNumber", "inputRandomEmail", "inputRandomPersonName":
			return randomTypeStep(key, val)

		case "setClipboard":
			text, _ := val.(string)
			if m, ok := val.(map[string]interface{}); ok {
				text, _ = m["text"].(string)
			}
			return fmt.Sprintf("copy %q to clipboard", text), ""

		case "setDarkMode":
			switch fmt.Sprint(val) {
			case "true", "enabled", "dark", "on":
				return "set appearance dark", ""
			case "false", "disabled", "light", "off":
				return "set appearance light", ""
			}
			return fmt.Sprintf("# TODO: setDarkMode %q — expected enabled or disabled", fmt.Sprint(val)), "setDarkMode value was not converted"

		case "setOrientation":
			o := val
			if m, ok := val.(map[string]interface{}); ok {
				o = m["orientation"]
			}
			switch strings.ToUpper(fmt.Sprint(o)) {
			case "PORTRAIT":
				return "rotate portrait", ""
			case "LANDSCAPE_LEFT", "LANDSCAPE":
				return "rotate landscape", ""
			case "LANDSCAPE_RIGHT":
				return "rotate reverse-landscape", ""
			case "UPSIDE_DOWN":
				return "rotate reverse-portrait", ""
			}
			return fmt.Sprintf("# TODO: setOrientation %q has no ProbeScript equivalent (portrait, landscape, reverse-landscape or reverse-portrait)", fmt.Sprint(o)), "setOrientation value was not converted"

		case "travel":
			m, _ := val.(map[string]interface{})
			pts, _ := m["points"].([]interface{})
			var lines []string
			for _, p := range pts {
				parts := strings.Split(fmt.Sprint(p), ",")
				if len(parts) != 2 {
					lines = nil
					break
				}
				lat, e1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
				lng, e2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				if e1 != nil || e2 != nil {
					lines = nil
					break
				}
				lines = append(lines, fmt.Sprintf("  %s, %s", strconv.FormatFloat(lat, 'f', -1, 64), strconv.FormatFloat(lng, 'f', -1, 64)))
			}
			if len(lines) == 0 {
				return "# TODO: travel needs points of the form \"lat, lng\" and was not converted", "travel without usable points was not converted"
			}
			warn := ""
			if m["speed"] != nil {
				warn = "travel speed was not carried over (ProbeScript takes a duration with `over N seconds`)"
			}
			return "travel to\n" + strings.Join(lines, "\n"), warn

		case "startRecording":
			return startRecordingStep(val)

		case "stopRecording":
			return "stop recording", ""

		case "toggleDarkMode":
			return "toggle appearance", ""

		case "toggleAirplaneMode":
			return "toggle airplane mode", ""

		default:
			return fmt.Sprintf("# TODO: migrate '%s' — not automatically convertible", key),
				fmt.Sprintf("unknown Maestro command: %s", key)
		}
	}
	return "", ""
}

// permissionsWithoutTooling are the Maestro permission names no platform lets FlutterProbe set from outside the app: `health` has no
// service on Android or iOS, and simctl privacy has no speech, HomeKit or tracking service. They convert to a TODO and a warning
// (FP-257); internal/device refuses them with the reason when a hand-written step names one.
var permissionsWithoutTooling = map[string]bool{"health": true, "speech": true, "homekit": true, "usertracking": true}

// permissionLevelValues are the values Maestro takes on top of allow, deny and unset, per permission (iOS only): location
// always|inuse|never and photos limited.
var permissionLevelValues = map[string][]string{"location": {"always", "inuse", "never"}, "photos": {"limited"}}

// convertPermissions converts a Maestro `permissions` map (from `setPermissions` or `launchApp`'s own `permissions` option) to
// ProbeScript permission lines. The special name "all" maps to grant, revoke or unset all permissions; any other name maps to
// allow, deny or unset permission "<name>" (a full Android id passes through). The iOS levels become a name with a level
// (location: always -> "location always", never -> deny). A value or name with no ProbeScript equivalent becomes a TODO and a warning.
func convertPermissions(perms map[string]interface{}) ([]string, []string) {
	// Deterministic order: map iteration order is randomized in Go, which would
	// make repeated conversions of the same input produce different (if
	// equivalent) output — sort so the migration is reproducible.
	names := make([]string, 0, len(perms))
	for name := range perms {
		names = append(names, name)
	}
	sort.Strings(names)
	var lines []string
	var warns []string
	todo := func(name string, raw interface{}, why string) {
		lines = append(lines, fmt.Sprintf("# TODO: permission %q set to %v — %s", name, raw, why))
		warns = append(warns, fmt.Sprintf("permission %q value %v has no direct equivalent (%s)", name, raw, why))
	}
	for _, name := range names {
		raw := perms[name]
		val := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", raw)))
		if name == "all" {
			switch val {
			case "allow":
				lines = append(lines, "grant all permissions")
			case "deny":
				lines = append(lines, "revoke all permissions")
			case "unset":
				lines = append(lines, "unset all permissions")
			default:
				todo(name, raw, "only allow, deny and unset convert")
			}
			continue
		}
		if permissionsWithoutTooling[name] {
			todo(name, raw, "FlutterProbe cannot set this permission on Android or an iOS simulator")
			continue
		}
		switch val {
		case "allow":
			lines = append(lines, fmt.Sprintf("allow permission %q", name))
		case "deny":
			lines = append(lines, fmt.Sprintf("deny permission %q", name))
		case "unset":
			lines = append(lines, fmt.Sprintf("unset permission %q", name))
		default:
			levelOK := false
			for _, l := range permissionLevelValues[name] {
				levelOK = levelOK || l == val
			}
			switch {
			case !levelOK:
				todo(name, raw, "only allow, deny and unset convert")
			case name == "location" && val == "never":
				lines = append(lines, `deny permission "location"`)
			case name == "photos" && val == "limited":
				todo(name, raw, "simctl privacy cannot grant limited photo access, only full (allow)")
			default:
				lines = append(lines, fmt.Sprintf("allow permission %q", name+" "+val))
			}
		}
	}
	return lines, warns
}

// otherAppID is the app id a step names when it is another app than the flow's own (appId), "" when it is the flow's app, names none, or is not
// an id the runner would accept (FP-178).
func (c *converter) otherAppID(val interface{}) string {
	id := extractAppID(val)
	if id == "" || id == c.appID || !maestroAppIDPattern.MatchString(id) {
		return ""
	}
	return id
}

var maestroAppIDPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.]*$`)

// withAppID appends a quoted app id to a step when there is one.
func withAppID(step, id string) string {
	if id == "" {
		return step
	}
	return fmt.Sprintf("%s %q", step, id)
}

// convertClearState converts `clearState` (bare, a string appId, or a map with appId): another app than the flow's own keeps its id.
func (c *converter) convertClearState(val interface{}) (string, string) {
	return withAppID("clear app data", c.otherAppID(val)), ""
}

// convertLaunchApp converts `launchApp` (bare, a string appId, or a map of options) to `open the app` (with the app id when it is another
// app than the flow's own). Every documented option is handled (FP-239): clearState gives `clear app data`, clearKeychain `clear keychain`,
// permissions the allow/deny lines, stopApp: false the plain `open the app` (which never force-stops a running app), and arguments
// `open the app with ...` (see convertLaunchArguments). A value or option that has no equivalent becomes a TODO line and a warning.
func (c *converter) convertLaunchApp(val interface{}) (string, string) {
	m, ok := val.(map[string]interface{})
	if !ok {
		if _, isStr := val.(string); val != nil && !isStr {
			return strings.Join(relaunchLines(""), "\n"), fmt.Sprintf("launchApp value %v was not understood and was ignored", val)
		}
		return strings.Join(relaunchLines(c.otherAppID(val)), "\n"), ""
	}
	var lines []string
	var warns []string
	other := c.otherAppID(m)
	flag := func(key string) bool {
		v, present := m[key]
		if !present {
			return false
		}
		b, isBool := v.(bool)
		if !isBool {
			lines = append(lines, fmt.Sprintf("# TODO: launchApp %s: %v is not true or false", key, v))
			warns = append(warns, fmt.Sprintf("launchApp %s value %v is not true or false and was not converted", key, v))
		}
		return b
	}
	clearState := flag("clearState")
	if clearState {
		lines = append(lines, withAppID("clear app data", other))
	}
	if flag("clearKeychain") {
		lines = append(lines, "clear keychain")
	}
	if rawPerms, present := m["permissions"]; present {
		if perms, isMap := rawPerms.(map[string]interface{}); isMap {
			pLines, pWarns := convertPermissions(perms)
			lines = append(lines, pLines...)
			warns = append(warns, pWarns...)
		} else {
			lines = append(lines, fmt.Sprintf("# TODO: launchApp permissions: %v is not a map of permission names to allow or deny", rawPerms))
			warns = append(warns, "launchApp permissions is not a map of permission names and was not converted")
		}
	}
	stopApp := true
	if raw, present := m["stopApp"]; present {
		if b, isBool := raw.(bool); isBool {
			stopApp = b
		} else {
			lines = append(lines, fmt.Sprintf("# TODO: launchApp stopApp: %v is not true or false", raw))
			warns = append(warns, fmt.Sprintf("launchApp stopApp value %v is not true or false and was not converted", raw))
		}
	}
	_, hasPerms := m["permissions"]
	clearKeychain := false
	if b, isBool := m["clearKeychain"].(bool); isBool {
		clearKeychain = b
	}
	var openLines, openWarns []string
	var hasArgs bool
	switch {
	case m["arguments"] != nil:
		openLines, openWarns, hasArgs = c.convertLaunchArguments(m["arguments"], withAppID("open the app", other))
	case !stopApp:
		// stopApp: false brings a backgrounded app forward without a restart, which is the plain open.
		openLines = []string{withAppID("open the app", other)}
	case clearState && other == "" && !hasPerms && !clearKeychain:
		// `clear app data` of the app under test already launches it again and reconnects the agent.
	case clearState && other != "":
		openLines = []string{withAppID("open the app", other)}
	default:
		// Maestro stops a running app before it launches it (stopApp defaults to true): that is `restart the app`.
		openLines = relaunchLines(other)
	}
	lines = append(lines, openLines...)
	warns = append(warns, openWarns...)
	if !stopApp && clearState {
		warns = append(warns, "launchApp stopApp false with clearState true: clearing the app data stops the app, so the app is not kept running")
	}
	if !stopApp && hasArgs {
		warns = append(warns, "launchApp stopApp false with arguments: launch arguments only take effect on a launch, so `open the app with` restarts the app")
	}
	known := map[string]bool{"appId": true, "clearState": true, "clearKeychain": true, "permissions": true, "stopApp": true, "arguments": true}
	var unknown []string
	for key := range m {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	for _, key := range unknown {
		lines = append(lines, fmt.Sprintf("# TODO: launchApp %s is not supported", key))
		warns = append(warns, fmt.Sprintf("launchApp %s was not converted", key))
	}
	return strings.Join(lines, "\n"), strings.Join(warns, "; ")
}

// maestroMaxRetries reads retry's maxRetries: Maestro defaults a missing or non-numeric value to 1 and caps it at 3. A value it cannot read as
// a number is the default with a warning; a value over the cap, or below zero, is clamped with one.
func maestroMaxRetries(v interface{}) (int, []string) {
	const defaultRetries, capRetries = 1, 3
	if v == nil {
		return defaultRetries, nil
	}
	n, ok := toFloat64(v)
	if str, isStr := v.(string); isStr {
		if i, err := strconv.Atoi(strings.TrimSpace(str)); err == nil {
			n, ok = float64(i), true
		}
	}
	if !ok {
		return defaultRetries, []string{fmt.Sprintf("retry maxRetries %v is not a number; Maestro uses its default of %d", v, defaultRetries)}
	}
	switch {
	case n > capRetries:
		return capRetries, []string{fmt.Sprintf("retry maxRetries %v is above Maestro's limit of %d, which it applies too", v, capRetries)}
	case n < 0:
		return 0, []string{fmt.Sprintf("retry maxRetries %v is below 0 and was read as 0", v)}
	}
	return int(n), nil
}

// relaunchLines is Maestro's default launchApp (stopApp: true): the running app is stopped and started again. For the app under test that is
// `restart the app`; `restart the app` takes no app id, so another app is killed and then opened.
func relaunchLines(other string) []string {
	if other == "" {
		return []string{"restart the app"}
	}
	return []string{withAppID("kill the app", other), withAppID("open the app", other)}
}

// convertLaunchArguments converts the `arguments` option of launchApp to `open the app with ...`. The two platforms read launch arguments in
// different forms (Maestro's docs: an iOS app reads `-key value` process arguments through UserDefaults, and a bare flag with
// ProcessInfo.arguments; an Android app reads intent extras), so the step is written once per platform inside `if platform is ios` /
// `otherwise` when the forms differ. A string is `-key value` on iOS and the string extra key=value on Android; true is the bare flag key on
// both; false is no argument at all (an app that reads it as a missing flag sees the same); a number is written as a string and warned about,
// since an Android extra here is a string or a true boolean. What cannot be written becomes a TODO line and a warning. open is the plain step
// (with the app id) that is returned alone when there are no arguments; hasArgs reports that `with` arguments were written.
func (c *converter) convertLaunchArguments(raw interface{}, open string) (lines, warns []string, hasArgs bool) {
	if raw == nil {
		return []string{open}, nil, false
	}
	args, isMap := raw.(map[string]interface{})
	if !isMap {
		lines = append(lines, fmt.Sprintf("# TODO: launchApp arguments: %v is not a map of names to values", raw))
		return append(lines, open), []string{"launchApp arguments is not a map and was not converted"}, false
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var ios, android []string
	var asString, falseArgs, androidSkipped []string
	for _, k := range keys {
		v := args[k]
		var text string
		switch t := v.(type) {
		case string:
			text = t
		case bool:
			if !t {
				falseArgs = append(falseArgs, k)
				continue
			}
			if !launchArgKeyOK(k, false) {
				lines = append(lines, fmt.Sprintf("# TODO: launchApp arguments %q cannot be written as a launch argument", k))
				warns = append(warns, fmt.Sprintf("launchApp argument %q was not converted (its name cannot be a launch argument)", k))
				continue
			}
			ios = append(ios, k)
			if launchArgKeyOK(k, true) {
				android = append(android, k)
			} else {
				androidSkipped = append(androidSkipped, k)
			}
			continue
		case int, int64, uint64, float64:
			if f, isF := t.(float64); isF {
				text = strconv.FormatFloat(f, 'f', -1, 64)
			} else {
				text = fmt.Sprintf("%d", t)
			}
			asString = append(asString, k)
		default:
			lines = append(lines, fmt.Sprintf("# TODO: launchApp arguments %q: %v is not a string, number or boolean", k, v))
			warns = append(warns, fmt.Sprintf("launchApp argument %q was not converted (its value is not a string, number or boolean)", k))
			continue
		}
		if !launchArgKeyOK(k, false) || text == "" || hasControl(text) {
			lines = append(lines, fmt.Sprintf("# TODO: launchApp arguments %q cannot be written as a launch argument (an empty value, a control character or a name that is empty or holds = or a space)", k))
			warns = append(warns, fmt.Sprintf("launchApp argument %q was not converted", k))
			continue
		}
		ios = append(ios, "-"+k, text)
		if launchArgKeyOK(k, true) {
			android = append(android, k+"="+text)
		} else {
			androidSkipped = append(androidSkipped, k)
		}
	}
	if len(asString) > 0 {
		warns = append(warns, fmt.Sprintf("launchApp arguments %s are numbers and are passed as strings (an Android app reading a number extra with getInt or getDouble sees none)", strings.Join(asString, ", ")))
	}
	if len(falseArgs) > 0 {
		warns = append(warns, fmt.Sprintf("launchApp arguments %s are false and were left out (a launch argument is a flag that is present or absent)", strings.Join(falseArgs, ", ")))
	}
	if len(androidSkipped) > 0 {
		warns = append(warns, fmt.Sprintf("launchApp arguments %s were written for iOS only (an Android extra name is letters, digits, _ and . and starts with a letter or _)", strings.Join(androidSkipped, ", ")))
	}
	step := func(list []string) string {
		if len(list) == 0 {
			return open
		}
		quoted := make([]string, len(list))
		for i, a := range list {
			quoted[i] = strconv.Quote(a)
		}
		return open + " with " + strings.Join(quoted, " ")
	}
	hasArgs = len(ios) > 0 || len(android) > 0
	switch {
	case !hasArgs:
		lines = append(lines, open)
	case strings.Join(ios, "\x00") == strings.Join(android, "\x00"):
		lines = append(lines, step(ios))
	default:
		lines = append(lines, "if platform is ios", "  "+step(ios), "otherwise", "  "+step(android))
	}
	return lines, warns, hasArgs
}

// launchArgKeyOK reports whether name can be the name of a launch argument: not empty, no "=" and no space or control character; for an Android
// extra it is also letters, digits, "_" and "." starting with a letter or "_".
func launchArgKeyOK(name string, android bool) bool {
	if name == "" || strings.ContainsAny(name, "= \t") || hasControl(name) {
		return false
	}
	return !android || androidExtraKeyPattern.MatchString(name)
}

var androidExtraKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0
}

// convertKillOrStop converts `killApp`/`stopApp` (bare, a string appId, or a map with appId) to `kill the app`, with the app id when it is
// another app than the flow's own (appId).
func (c *converter) convertKillOrStop(key string, val interface{}) (string, string) {
	if id := extractAppID(val); id != "" && id != c.appID && !maestroAppIDPattern.MatchString(id) {
		return fmt.Sprintf("# TODO: %s %q is not a bundle id or package name", key, id),
			fmt.Sprintf("%s for %q was not converted", key, id)
	}
	return withAppID("kill the app", c.otherAppID(val)), ""
}

// extractAppID returns the app id named by a killApp/stopApp value: "" for bare
// (nil), the string itself, or a map's "appId" field.
func extractAppID(val interface{}) string {
	switch v := val.(type) {
	case string:
		return v
	case map[string]interface{}:
		id, _ := v["appId"].(string)
		return id
	}
	return ""
}

// toFloat64 reads a YAML number (an int or a float) as a float64; ok is false for anything else.
func toFloat64(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func convertStringStep(cmd string) (string, string) {
	switch cmd {
	case "launchApp":
		return "restart the app", ""
	case "stopApp", "killApp":
		return "kill the app", ""
	case "clearState":
		return "clear app data", ""
	case "clearKeychain":
		return "clear keychain", ""
	case "back":
		return "go back", ""
	case "hideKeyboard":
		return "close keyboard", ""
	case "waitForAnimationToEnd":
		return "wait for idle", ""
	case "assertScreenshot":
		return `compare screenshot "screenshot"`, ""
	case "scroll", "scrollDown":
		return "scroll down", ""
	case "scrollUp":
		return "scroll up", ""
	case "eraseText":
		return eraseTextStep(nil)
	case "pasteText":
		return pasteTextLines, ""
	case "assertNoDefectsWithAI":
		return "assert no defects with ai", ""
	case "inputRandomText", "inputRandomNumber", "inputRandomEmail", "inputRandomPersonName":
		return randomTypeStep(cmd, nil)
	case "startRecording":
		return startRecordingStep(nil)
	case "stopRecording":
		return "stop recording", ""
	case "assertDarkMode":
		return "see appearance dark", ""
	case "assertLightMode":
		return "see appearance light", ""
	case "toggleDarkMode":
		return "toggle appearance", ""
	case "toggleAirplaneMode":
		return "toggle airplane mode", ""
	default:
		return fmt.Sprintf("# TODO: migrate '%s' — not automatically convertible", cmd), "unknown string command: " + cmd
	}
}

// selectorVal writes a step's selector: the scoped form when it has one (FP-173), the text inside the id when it has both (FP-259), else what quoteVal
// writes.
func selectorVal(v interface{}) string {
	if sel, _, ok := scopedSelector(v); ok {
		return sel
	}
	if sel, ok := indexedSelector(v); ok {
		return sel
	}
	if sel, ok := textAndIDSelector(v); ok {
		return sel
	}
	return quoteVal(v)
}

// textAndIDSelector writes a Maestro selector that names a text and an id (`{text: Save, id: save}`, both must hold for one element) as `"Save" in #save`: the
// text of a widget at or inside the one with that key. ok is false for any other selector. Before FP-259 the text was dropped and the id alone was written.
func textAndIDSelector(v interface{}) (string, bool) {
	m, isMap := v.(map[string]interface{})
	if !isMap {
		return "", false
	}
	text, hasText := m["text"].(string)
	id, hasID := m["id"].(string)
	if !hasText || text == "" || !hasID {
		return "", false
	}
	clean, ok := cleanID(id)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%q in #%s", text, clean), true
}

// stateSelectorWords maps the Maestro state selectors of tapOn, longPressOn and doubleTapOn onto the ProbeScript state word that filters a selector by it
// (FP-259), for the value that has a word. `enabled: false` is `disabled`; `checked`, `focused` and `selected` have a word for true only.
func stateSelectorWord(key string, on bool) (string, bool) {
	switch key {
	case "enabled":
		if on {
			return "enabled", true
		}
		return "disabled", true
	case "checked", "focused", "selected":
		return key, on
	}
	return "", false
}

// actionStateKey returns the one Maestro state key (enabled, checked, focused, selected) of an action selector map that ProbeScript writes as a state word,
// and the word. ok is false when the map holds none, more than one (a step has one state word), a value that is not a boolean, or a boolean with no word.
func actionStateKey(v interface{}) (key, word string, ok bool) {
	m, isMap := v.(map[string]interface{})
	if !isMap {
		return "", "", false
	}
	if _, hasID := m["id"].(string); !hasID {
		if t, hasText := m["text"].(string); !hasText || t == "" {
			return "", "", false
		}
	}
	for _, k := range []string{"enabled", "checked", "focused", "selected"} {
		if _, present := m[k]; !present {
			continue
		}
		if key != "" {
			return "", "", false
		}
		b, isBool := m[k].(bool)
		if !isBool {
			return "", "", false
		}
		w, has := stateSelectorWord(k, b)
		if !has {
			return "", "", false
		}
		key, word = k, w
	}
	return key, word, key != ""
}

// actionSelectorVal writes the selector of a tapOn, longPressOn or doubleTapOn: selectorVal, then the state word of its enabled, checked, focused or selected key
// (FP-259), so `tapOn: {text: Save, enabled: true}` is `tap on "Save" enabled`.
func actionSelectorVal(v interface{}) string {
	sel := selectorVal(v)
	if _, word, ok := actionStateKey(v); ok {
		return sel + " " + word
	}
	return sel
}

// pasteTextLines is Maestro's pasteText: `paste from clipboard` only reads the device clipboard into <clipboard> (it types nothing), so the
// text is then typed into the focused field.
const pasteTextLines = "paste from clipboard\ntype \"<clipboard>\""

// ordinalWord writes n (1-based) as a ProbeScript ordinal: 1st, 2nd, 3rd, 4th, 11th, 21st.
func ordinalWord(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

// mapIndex reads a Maestro selector `index` (0-based; YAML gives an int, or a text such as "2") as a non-negative whole number.
func mapIndex(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, n >= 0
	case int64:
		return int(n), n >= 0 && n < 1<<30
	case float64:
		i := int(n)
		return i, n >= 0 && n < 1<<30 && float64(i) == n
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		return i, err == nil && i >= 0
	}
	return 0, false
}

// indexedSelector converts a selector map that has an id or text and a plain `index` into the ordinal selector: Maestro counts from 0, ProbeScript from 1
// (`index: 0` is `1st`). A selector that also has a scoping key (below, childOf, ...) or a state key (enabled, ...) has no single ProbeScript form, since the ordinal
// selector does not take a relational suffix (a trailing `in` is ignored by the parser), so it is not converted here and `index` stays a reported, dropped key.
func indexedSelector(v interface{}) (string, bool) {
	m, ok := v.(map[string]interface{})
	if !ok {
		return "", false
	}
	raw, has := m["index"]
	if !has {
		return "", false
	}
	n, ok := mapIndex(raw)
	if !ok {
		return "", false
	}
	for k := range m {
		if _, scoped := scopedSelectorKeys[k]; scoped {
			return "", false
		}
		switch k {
		case "enabled", "checked", "focused", "selected", "point":
			return "", false
		}
	}
	var tgt string
	if id, has := m["id"].(string); has {
		clean, good := cleanID(id)
		if !good {
			return "", false
		}
		tgt = "#" + clean
	} else if text, has := m["text"].(string); has && text != "" {
		tgt = fmt.Sprintf("%q", text)
	} else {
		return "", false
	}
	return ordinalWord(n+1) + " " + tgt, true
}

func quoteVal(v interface{}) string {
	switch s := v.(type) {
	case string:
		if strings.HasPrefix(s, "#") {
			return s // test ID selector
		}
		return fmt.Sprintf("%q", s)
	case map[string]interface{}:
		if id, ok := s["id"].(string); ok {
			return "#" + id
		}
		if text, ok := s["text"].(string); ok {
			return fmt.Sprintf("%q", text)
		}
	}
	return fmt.Sprintf("%q", fmt.Sprintf("%v", v))
}

// relativePoint reports whether a tapOn/longPressOn/doubleTapOn selector is
// Maestro's percentage-based "point" form (e.g. {point: "47%,83%"}) rather
// than a real element selector (id/text). ProbeScript is selector-only —
// deliberately, it's the one design principle probe hasn't compromised on
// anywhere else — so this can't be converted into a coordinate tap; the
// caller uses this to emit a TODO instead of silently mangling the step.
func relativePoint(v interface{}) (string, bool) {
	m, ok := v.(map[string]interface{})
	if !ok {
		return "", false
	}
	point, ok := m["point"].(string)
	if !ok || point == "" {
		return "", false
	}
	return point, true
}

// airplaneTODO is the comment that keeps a setAirplaneMode value that is not enabled or disabled out of the probe as a
// step. The value is printed quoted on one line, and the comment is cut to 200 characters with an ellipsis, so a long or
// multi-line value stays readable and cannot start a new line of the probe.
func airplaneTODO(v interface{}) string {
	line := fmt.Sprintf("# TODO: setAirplaneMode %q — Maestro takes enabled or disabled", fmt.Sprint(v))
	if utf8.RuneCountInString(line) > 200 {
		line = string([]rune(line)[:199]) + "…"
	}
	return line
}

// airplaneState maps the argument of Maestro's setAirplaneMode (enabled or disabled) to the state `set airplane mode`
// takes. Any other value is not a state, so the caller keeps a TODO comment for it.
func airplaneState(v interface{}) (string, bool) {
	s, _ := v.(string)
	switch s {
	case "enabled":
		return "on", true
	case "disabled":
		return "off", true
	}
	return "", false
}

// numToStr converts a YAML-decoded numeric value (int or float64,
// depending on whether the source literal had a decimal point) to its
// string form, for coordinate-style fields like setLocation's
// latitude/longitude.
func numToStr(v interface{}) (string, bool) {
	switch n := v.(type) {
	case float64:
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%f", n), "0"), "."), true
	case int:
		return fmt.Sprintf("%d", n), true
	default:
		return "", false
	}
}

// YAMLFile is a discovered Maestro flow file paired with its directory
// relative to whichever search root it was found under, so migration
// output can mirror the source layout instead of flattening everything
// into one directory.
type YAMLFile struct {
	Path   string
	RelDir string
	// Workspace is the Maestro workspace config (config.yaml) of the directory the file was
	// found under; nil when there is none.
	Workspace *Workspace
}

// DiscoverYAMLFiles resolves a set of [dir|file] arguments into concrete
// Maestro YAML files, walking directories recursively — real Maestro suites
// commonly organize flows into feature subdirectories, and a single-level
// listing silently finds nothing for them (the G-3 finding). Shared by the
// CLI's `probe migrate maestro` and the MCP server's migrate_maestro tool.
func DiscoverYAMLFiles(args []string) ([]YAMLFile, error) {
	var yamlFiles []YAMLFile
	for _, path := range args {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("migrate: %w", err)
		}
		if !info.IsDir() {
			yamlFiles = append(yamlFiles, YAMLFile{Path: path, RelDir: "."})
			continue
		}
		// A directory with a config.yaml is a Maestro workspace: its `flows` globs decide
		// which files Maestro runs, so the same set is converted.
		ws, ok, werr := LoadWorkspace(path)
		if werr != nil {
			return nil, werr
		}
		if ok {
			sel, serr := ws.Select()
			if serr != nil {
				return nil, serr
			}
			for _, f := range sel {
				f.Workspace = ws
				yamlFiles = append(yamlFiles, f)
			}
			continue
		}
		err = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if !strings.HasSuffix(d.Name(), ".yaml") && !strings.HasSuffix(d.Name(), ".yml") {
				return nil
			}
			if !IsFlowYAML(p) {
				return nil // a stray config or data file, not a flow
			}
			relDir, relErr := filepath.Rel(path, filepath.Dir(p))
			if relErr != nil {
				relDir = "."
			}
			yamlFiles = append(yamlFiles, YAMLFile{Path: p, RelDir: relDir})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	return yamlFiles, nil
}

// pressKeyName normalises a Maestro pressKey name ("Arrow Up", "Backspace", "Enter") to the lower-case ProbeScript key.
func pressKeyName(key string) string {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.TrimPrefix(k, "arrow ")
	k = strings.TrimPrefix(k, "arrow_")
	k = strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(k)), " ")
	switch k {
	case "return":
		return "enter"
	case "esc":
		return "escape"
	}
	return k
}

// startRecordingStep converts Maestro's startRecording, which takes the path of the video file (a string, or a map with a
// path key), to `start recording "<name>"`. ProbeScript keeps the file name without its extension and writes the video to
// the run's video folder (reports/videos, or --video-dir), so a folder in the Maestro path is dropped and warned about.
func startRecordingStep(val interface{}) (string, string) {
	path := ""
	switch v := val.(type) {
	case string:
		path = v
	case map[string]interface{}:
		path, _ = v["path"].(string)
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "start recording", ""
	}
	base := filepath.Base(filepath.FromSlash(path))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" || stem == "." || stem == string(filepath.Separator) {
		return "start recording", ""
	}
	warn := ""
	if strings.ContainsAny(path, "/\\") {
		warn = "startRecording path: the folder was not carried over; the video is written to the run's video folder as " + stem
	}
	return fmt.Sprintf("start recording %q", stem), warn
}

// randomTypeStep converts inputRandomText, inputRandomNumber, inputRandomEmail and inputRandomPersonName to a `type` of the
// matching <random.*> placeholder. length (text, number) is carried over: text length is the placeholder argument, a number of
// n digits is the range 10^(n-1) to 10^n-1 (n up to 9).
func randomTypeStep(cmd string, val interface{}) (string, string) {
	length := 0
	if m, ok := val.(map[string]interface{}); ok {
		if f, ok := toFloat64(m["length"]); ok && f > 0 {
			length = int(f)
		}
	}
	switch cmd {
	case "inputRandomEmail":
		return `type "<random.email>"`, ""
	case "inputRandomPersonName":
		return `type "<random.name>"`, ""
	case "inputRandomNumber":
		if length < 1 || length > 9 {
			return `type "<random.number>"`, ""
		}
		lo := 1
		for i := 1; i < length; i++ {
			lo *= 10
		}
		hi := lo*10 - 1
		if length == 1 {
			lo = 0
		}
		return fmt.Sprintf(`type "<random.number(%d,%d)>"`, lo, hi), ""
	}
	if length > 0 {
		return fmt.Sprintf(`type "<random.text(%d)>"`, length), ""
	}
	return `type "<random.text>"`, ""
}

// tagWord makes a Maestro tag usable as a ProbeScript @tag: letters, digits, "-" and "_".
func tagWord(t string) string {
	t = strings.TrimPrefix(strings.TrimSpace(t), "@")
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, t)
}

// assertTrueOperand reads one side of a simple assertTrue condition: a quoted text ('a' or "a"), a number, or a plain name (an environment reference, as
// everywhere else in the converter). A dotted name (output.x, maestro.copiedText) or anything with an operator is not simple.
func assertTrueOperand(op string) (string, bool) {
	op = strings.TrimSpace(op)
	if len(op) >= 2 && (op[0] == '\'' || op[0] == '"') && op[len(op)-1] == op[0] {
		inner := op[1 : len(op)-1]
		if strings.ContainsAny(inner, "\\'\"`$<>\n") {
			return "", false
		}
		return inner, true
	}
	if op == "" {
		return "", false
	}
	if _, err := strconv.ParseFloat(op, 64); err == nil {
		return op, true
	}
	for i, r := range op {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')) {
			return "", false
		}
	}
	switch op {
	case "output", "maestro", "true", "false", "null", "undefined":
		return "", false
	}
	return "${" + op + "}", true
}

// simpleAssertTrue converts `${A == B}` and `${A != B}` (FP-171), where each side is a quoted text, a number or a plain name, to an assert step. Everything else
// is JavaScript and stays a TODO.
func simpleAssertTrue(src string) (string, bool) {
	src = strings.TrimSpace(src)
	if !strings.HasPrefix(src, "${") || !strings.HasSuffix(src, "}") {
		return "", false
	}
	body := src[2 : len(src)-1]
	for _, cmp := range []struct{ op, verb string }{{"===", "equals"}, {"!==", "does not equal"}, {"==", "equals"}, {"!=", "does not equal"}} {
		i := strings.Index(body, cmp.op)
		if i < 0 {
			continue
		}
		left, ok1 := assertTrueOperand(body[:i])
		right, ok2 := assertTrueOperand(body[i+len(cmp.op):])
		if !ok1 || !ok2 {
			return "", false
		}
		return fmt.Sprintf("assert %q %s %q", left, cmp.verb, right), true
	}
	return "", false
}

// cropOnClause is the ` of <selector>` of a takeScreenshot / assertScreenshot cropOn. A selector with more than an id or a text, or none, gives no clause and a
// warning that the whole screen is used.
func cropOnClause(cmd string, v interface{}) (clause, warn string) {
	if v == nil {
		return "", ""
	}
	if op, ok := scopedOperand(v); ok {
		return " of " + op, ""
	}
	return "", fmt.Sprintf("%s cropOn was not preserved — only an id or a text selector can crop (`of \"text\"` or `of #id`), so the whole screen is used", cmd)
}

// baselineRef is the path of an assertScreenshot reference image as `against` takes it: relative, inside the project folder, a .png.
// A leading "./" is dropped. A path that does not qualify gives ok false.
func baselineRef(p string) (string, bool) {
	p = strings.ReplaceAll(p, `\`, "/")
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, ":") || strings.Contains(p, "${") || hasControl(p) {
		return "", false
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	if path.Ext(clean) == "" {
		clean += ".png"
	}
	if strings.ToLower(path.Ext(clean)) != ".png" {
		return "", false
	}
	return clean, true
}
