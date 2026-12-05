package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/alphawavesystems/flutter-probe/internal/flowglob"
)

// Workspace is a Maestro workspace configuration (config.yaml or config.yml in the migrated
// directory). It decides which flows Maestro would run, and carries the tag filters, the
// execution order and the workspace-wide hooks.
type Workspace struct {
	Dir         string
	Flows       []string // globs relative to Dir; a "!" prefix excludes; empty means "*"
	IncludeTags []string
	ExcludeTags []string
	// ExecutionOrder is executionOrder.flowsOrder: flow file names (without .yaml) or flow names, run first in this order.
	ExecutionOrder []string
	// ContinueOnFailure is executionOrder.continueOnFailure; nil when the file does not set it (Maestro's default is true).
	ContinueOnFailure *bool
	// TestOutputDir is testOutputDir, the folder of the run's screenshots, logs and metadata.
	TestOutputDir  string
	OnFlowStart    []interface{}
	OnFlowComplete []interface{}
	// AppID is the appId shared by every selected flow ("" when they differ or none sets it); the config's own appId stands in for it.
	AppID string
	// configAppID is the appId key of config.yaml itself.
	configAppID string
	// unconverted lists, one per key, what config.yaml sets that probe.yaml cannot hold or does not know.
	unconverted []string
	// selected is the set Select returned, used to resolve flowsOrder names.
	selected []YAMLFile
}

// workspaceFileNames are the names Maestro reads the workspace configuration from.
var workspaceFileNames = []string{"config.yaml", "config.yml"}

// LoadWorkspace reads the workspace configuration in dir. ok is false when dir has none.
func LoadWorkspace(dir string) (w *Workspace, ok bool, err error) {
	for _, name := range workspaceFileNames {
		data, rerr := os.ReadFile(filepath.Join(dir, name))
		if rerr != nil {
			continue
		}
		var raw struct {
			Flows          []string    `yaml:"flows"`
			IncludeTags    []string    `yaml:"includeTags"`
			ExcludeTags    []string    `yaml:"excludeTags"`
			AppID          string      `yaml:"appId"`
			TestOutputDir  string      `yaml:"testOutputDir"`
			OnFlowStart    interface{} `yaml:"onFlowStart"`
			OnFlowComplete interface{} `yaml:"onFlowComplete"`
			Execution      struct {
				Order             []string `yaml:"flowsOrder"`
				ContinueOnFailure *bool    `yaml:"continueOnFailure"`
			} `yaml:"executionOrder"`
		}
		if uerr := yaml.Unmarshal(data, &raw); uerr != nil {
			return nil, false, fmt.Errorf("migrate: %s: %w", filepath.Join(dir, name), uerr)
		}
		var all map[string]interface{}
		_ = yaml.Unmarshal(data, &all)
		return &Workspace{
			Dir:               dir,
			Flows:             raw.Flows,
			IncludeTags:       raw.IncludeTags,
			ExcludeTags:       raw.ExcludeTags,
			ExecutionOrder:    raw.Execution.Order,
			ContinueOnFailure: raw.Execution.ContinueOnFailure,
			TestOutputDir:     strings.TrimSpace(raw.TestOutputDir),
			OnFlowStart:       hookSteps(raw.OnFlowStart),
			OnFlowComplete:    hookSteps(raw.OnFlowComplete),
			configAppID:       raw.AppID,
			unconverted:       unconvertedKeys(all),
		}, true, nil
	}
	return nil, false, nil
}

// handledWorkspaceKeys are the config.yaml keys the converter turns into probe.yaml keys (or into hooks); the rest is reported.
var handledWorkspaceKeys = map[string]bool{
	"flows": true, "includeTags": true, "excludeTags": true, "appId": true, "testOutputDir": true,
	"onFlowStart": true, "onFlowComplete": true,
	"executionOrder.flowsOrder": true, "executionOrder.continueOnFailure": true,
}

// unconvertedReasons say why a Maestro setting has no probe.yaml key; any other key is "not a key probe knows".
var unconvertedReasons = map[string]string{
	"platform.ios.disableAnimations":          "a Maestro Cloud setting (iOS Reduce Motion); probe.yaml has no such key, and defaults.disable_animations slows Flutter's own animations, which is not the same",
	"platform.android.disableAnimations":      "a Maestro Cloud setting (Android system animations); probe.yaml has no such key, and defaults.disable_animations slows Flutter's own animations, which is not the same",
	"platform.ios.snapshotKeyHonorModalViews": "probe reads the Flutter widget tree, not the iOS accessibility snapshot this setting shapes, so it has no equivalent",
	"baselineBranch":                          "a Maestro Cloud setting for pull-request comparisons; probe.yaml has no such key",
	"notifications.email.enabled":             "a Maestro Cloud setting; probe.yaml has no notification keys",
	"notifications.email.recipients":          "a Maestro Cloud setting; probe.yaml has no notification keys",
	"notifications.slack.endpoint":            "a Maestro Cloud setting; probe.yaml has no notification keys",
}

// unconvertedKeys flattens a parsed config.yaml to dotted key paths and lists, in key order, every one the converter does not handle,
// each with the reason. A key is never dropped without a line.
func unconvertedKeys(all map[string]interface{}) []string {
	var paths []string
	var walk func(prefix string, v interface{})
	walk = func(prefix string, v interface{}) {
		if m, ok := v.(map[string]interface{}); ok && len(m) > 0 {
			for k, child := range m {
				p := k
				if prefix != "" {
					p = prefix + "." + k
				}
				walk(p, child)
			}
			return
		}
		paths = append(paths, prefix)
	}
	walk("", all)
	sort.Strings(paths)
	var out []string
	for _, p := range paths {
		if p == "" || handledWorkspaceKeys[p] {
			continue
		}
		reason, ok := unconvertedReasons[p]
		if !ok {
			reason = "not a key probe knows"
		}
		out = append(out, fmt.Sprintf("config.yaml %s was not converted: %s", p, reason))
	}
	return out
}

// hookSteps turns an onFlowStart / onFlowComplete value (a list of steps, or a map with
// `commands:`) into the list of steps.
func hookSteps(v interface{}) []interface{} {
	switch t := v.(type) {
	case []interface{}:
		return t
	case map[string]interface{}:
		if c, ok := t["commands"].([]interface{}); ok {
			return c
		}
	}
	return nil
}

// Select returns the YAML files Maestro would run for this workspace: every file under Dir that
// matches a `flows` glob and no `!` glob (default "*", the top level only), minus non-flow YAML,
// plus the helper flows those files pull in with runFlow, so they convert to recipes too.
func (w *Workspace) Select() ([]YAMLFile, error) {
	includes, excludes := splitGlobs(w.Flows)
	if len(includes) == 0 {
		includes = []*regexp.Regexp{globRegexp("*")}
	}
	var out []YAMLFile
	seen := map[string]bool{}
	add := func(p string) {
		abs, _ := filepath.Abs(p)
		if seen[abs] {
			return
		}
		seen[abs] = true
		rel, err := filepath.Rel(w.Dir, filepath.Dir(p))
		if err != nil {
			rel = "."
		}
		out = append(out, YAMLFile{Path: p, RelDir: rel})
	}
	err := filepath.WalkDir(w.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !isYAMLName(d.Name()) {
			return nil
		}
		rel, rerr := filepath.Rel(w.Dir, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if isWorkspaceFile(rel) || !matchAny(includes, rel) || matchAny(excludes, rel) || !IsFlowYAML(p) {
			return nil
		}
		add(p)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	// Helper flows pulled in with runFlow (to any depth) are converted too.
	for i := 0; i < len(out); i++ {
		for target := range RunFlowTargets(out[i : i+1]) {
			if _, serr := os.Stat(target); serr == nil && isYAMLName(target) && !isWorkspaceFile(filepath.Base(target)) {
				add(target)
			}
		}
	}
	w.AppID = sharedAppID(out)
	if w.AppID == "" {
		w.AppID = w.configAppID
	}
	w.selected = out
	return out, nil
}

func isWorkspaceFile(rel string) bool {
	for _, n := range workspaceFileNames {
		if rel == n {
			return true
		}
	}
	return false
}

func isYAMLName(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

func splitGlobs(globs []string) (includes, excludes []*regexp.Regexp) {
	for _, g := range globs {
		g = strings.TrimSpace(g)
		if strings.HasPrefix(g, "!") {
			excludes = append(excludes, globRegexp(strings.TrimPrefix(g, "!")))
		} else if g != "" {
			includes = append(includes, globRegexp(g))
		}
	}
	return
}

func matchAny(res []*regexp.Regexp, rel string) bool {
	for _, re := range res {
		if re.MatchString(rel) {
			return true
		}
	}
	return false
}

// globRegexp compiles a workspace glob (see internal/flowglob): `*` and `?` stay inside one path segment, `**` crosses
// segments. A pattern naming a directory matches the flows directly inside it.
func globRegexp(g string) *regexp.Regexp {
	return flowglob.Pattern(g, []string{".yaml", ".yml"})
}

// flowHeaderKeys are the keys a Maestro flow header can hold; a YAML map with none of them is
// not a flow (a stray config or data file).
var flowHeaderKeys = []string{"appId", "url", "name", "tags", "env", "onFlowStart", "onFlowComplete", "properties", "jsEngine"}

// IsFlowYAML reports whether the file looks like a Maestro flow: a list of steps, or a document
// whose header holds a flow key. Unreadable files count as flows so the conversion reports them.
func IsFlowYAML(path string) bool {
	src, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	first := strings.SplitN(string(src), "\n---", 2)[0]
	var raw interface{}
	if yaml.Unmarshal([]byte(first), &raw) != nil {
		return true
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		return true
	}
	for _, k := range flowHeaderKeys {
		if _, has := m[k]; has {
			return true
		}
	}
	return false
}

func sharedAppID(files []YAMLFile) string {
	id := ""
	for _, f := range files {
		src, err := os.ReadFile(f.Path)
		if err != nil {
			continue
		}
		var h struct {
			AppID string `yaml:"appId"`
		}
		_ = yaml.Unmarshal([]byte(strings.SplitN(string(src), "\n---", 2)[0]), &h)
		if h.AppID == "" {
			continue
		}
		if id != "" && id != h.AppID {
			return ""
		}
		id = h.AppID
	}
	return id
}

// Notes lists what the workspace configuration asks for that probe.yaml cannot hold, one line per key, and what the converter
// had to change to write the key it has (a flow name resolved to its file).
func (w *Workspace) Notes() []string {
	_, notes := w.executionOrder()
	return append(notes, w.unconverted...)
}

// executionOrder turns flowsOrder into names `probe test` matches: Maestro names a flow by its file name or by the name its header
// sets, probe.yaml tests.execution_order names a file (without .probe, or a path ending in it). An entry that is a file name stays;
// one that is a flow name becomes the path of its file; one that matches no converted flow stays and is reported.
func (w *Workspace) executionOrder() (names, notes []string) {
	for _, e := range w.ExecutionOrder {
		e = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(e), ".yaml"), ".yml")
		if e == "" {
			continue
		}
		if len(w.selected) == 0 || w.selectedByPath(e) {
			names = append(names, e)
			continue
		}
		if p := w.pathOfFlowNamed(e); p != "" {
			notes = append(notes, fmt.Sprintf("config.yaml flowsOrder entry %q is a flow name: written as the file %q", e, p))
			names = append(names, p)
			continue
		}
		notes = append(notes, fmt.Sprintf("config.yaml flowsOrder entry %q matches no converted flow: written as it is, and probe warns when no test file matches it", e))
		names = append(names, e)
	}
	return names, notes
}

// flowPath is the path of a converted flow without its extension, with forward slashes.
func flowPath(f YAMLFile) string {
	base := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
	if f.RelDir == "" || f.RelDir == "." {
		return base
	}
	return filepath.ToSlash(filepath.Join(f.RelDir, base))
}

func (w *Workspace) selectedByPath(e string) bool {
	for _, f := range w.selected {
		if p := flowPath(f); p == e || strings.HasSuffix(p, "/"+e) {
			return true
		}
	}
	return false
}

// pathOfFlowNamed returns the path of the selected flow whose header name is name ("" when none, or the first by path).
func (w *Workspace) pathOfFlowNamed(name string) string {
	for _, f := range w.selected {
		src, err := os.ReadFile(f.Path)
		if err != nil {
			continue
		}
		var h struct {
			Name string `yaml:"name"`
		}
		_ = yaml.Unmarshal([]byte(strings.SplitN(string(src), "\n---", 2)[0]), &h)
		if h.Name == name {
			return flowPath(f)
		}
	}
	return ""
}

// probeGlob turns a Maestro `flows` glob into the one for the converted tree: a pattern that names .yaml or .yml files names .probe files.
func probeGlob(g string) string {
	g = strings.TrimSpace(g)
	for _, ext := range []string{".yaml", ".yml"} {
		if strings.HasSuffix(g, ext) {
			return strings.TrimSuffix(g, ext) + ".probe"
		}
	}
	return g
}

// probeInclude is tests.include: the flows globs, converted. A list of only `!` globs (Maestro refuses it) gets the default "*" in front.
func (w *Workspace) probeInclude() []string {
	var out []string
	positive := false
	for _, g := range w.Flows {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if strings.HasPrefix(g, "!") {
			out = append(out, "!"+probeGlob(g[1:]))
			continue
		}
		positive = true
		out = append(out, probeGlob(g))
	}
	if len(out) > 0 && !positive {
		out = append([]string{"*"}, out...)
	}
	return out
}

// ProbeYAML renders the probe.yaml for the workspace: the app id when every flow shares one, the flows globs as tests.include, the
// execution order as tests.execution_order and tests.continue_on_failure, the tag filters as defaults.include_tags and
// defaults.exclude_tags, testOutputDir as reports_folder, and one comment line for every key that has no probe.yaml equivalent.
func (w *Workspace) ProbeYAML() string {
	type testsBlock struct {
		Include           []string `yaml:"include,omitempty"`
		ExecutionOrder    []string `yaml:"execution_order,omitempty"`
		ContinueOnFailure *bool    `yaml:"continue_on_failure,omitempty"`
	}
	type defaultsBlock struct {
		IncludeTags []string `yaml:"include_tags,omitempty"`
		ExcludeTags []string `yaml:"exclude_tags,omitempty"`
	}
	type projectBlock struct {
		App string `yaml:"app"`
	}
	var doc struct {
		Project       *projectBlock  `yaml:"project,omitempty"`
		ReportsFolder string         `yaml:"reports_folder,omitempty"`
		Defaults      *defaultsBlock `yaml:"defaults,omitempty"`
		Tests         *testsBlock    `yaml:"tests,omitempty"`
	}
	if w.AppID != "" {
		doc.Project = &projectBlock{App: w.AppID}
	}
	doc.ReportsFolder = w.TestOutputDir
	if len(w.IncludeTags) > 0 || len(w.ExcludeTags) > 0 {
		doc.Defaults = &defaultsBlock{IncludeTags: w.IncludeTags, ExcludeTags: w.ExcludeTags}
	}
	order, _ := w.executionOrder()
	if t := (testsBlock{Include: w.probeInclude(), ExecutionOrder: order, ContinueOnFailure: w.ContinueOnFailure}); len(t.Include) > 0 || len(t.ExecutionOrder) > 0 || t.ContinueOnFailure != nil {
		doc.Tests = &t
	}
	var b strings.Builder
	b.WriteString("# Written by `probe migrate maestro` from the Maestro workspace config.yaml.\n")
	if doc.Project != nil || doc.ReportsFolder != "" || doc.Defaults != nil || doc.Tests != nil {
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(doc); err == nil {
			_ = enc.Close()
		}
	}
	for _, n := range w.Notes() {
		fmt.Fprintf(&b, "# %s\n", n)
	}
	return b.String()
}
