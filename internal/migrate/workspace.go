package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Workspace is a Maestro workspace configuration (config.yaml or config.yml in the migrated
// directory). It decides which flows Maestro would run, and carries the tag filters, the
// execution order and the workspace-wide hooks.
type Workspace struct {
	Dir            string
	Flows          []string // globs relative to Dir; a "!" prefix excludes; empty means "*"
	IncludeTags    []string
	ExcludeTags    []string
	ExecutionOrder string
	OnFlowStart    []interface{}
	OnFlowComplete []interface{}
	// AppID is the appId shared by every selected flow ("" when they differ or none sets it).
	AppID string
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
			OnFlowStart    interface{} `yaml:"onFlowStart"`
			OnFlowComplete interface{} `yaml:"onFlowComplete"`
			Execution      struct {
				Order []string `yaml:"flowsOrder"`
			} `yaml:"executionOrder"`
		}
		if uerr := yaml.Unmarshal(data, &raw); uerr != nil {
			return nil, false, fmt.Errorf("migrate: %s: %w", filepath.Join(dir, name), uerr)
		}
		return &Workspace{
			Dir:            dir,
			Flows:          raw.Flows,
			IncludeTags:    raw.IncludeTags,
			ExcludeTags:    raw.ExcludeTags,
			ExecutionOrder: strings.Join(raw.Execution.Order, ", "),
			OnFlowStart:    hookSteps(raw.OnFlowStart),
			OnFlowComplete: hookSteps(raw.OnFlowComplete),
		}, true, nil
	}
	return nil, false, nil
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

// globRegexp compiles a workspace glob: `*` and `?` stay inside one path segment, `**` crosses
// segments. A pattern naming a directory matches the flows directly inside it.
func globRegexp(g string) *regexp.Regexp {
	g = strings.TrimPrefix(filepath.ToSlash(g), "./")
	g = strings.TrimSuffix(g, "/")
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(g); i++ {
		switch c := g[i]; c {
		case '*':
			if i+1 < len(g) && g[i+1] == '*' {
				i++
				if i+1 < len(g) && g[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	// "dir" selects the flows inside dir, "dir/*.yaml" selects by pattern.
	if !strings.ContainsAny(g, "*?") && !isYAMLName(g) {
		b.WriteString("/[^/]*")
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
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

// Notes lists what the workspace configuration asks for that probe.yaml cannot hold.
func (w *Workspace) Notes() []string {
	var n []string
	if len(w.IncludeTags) > 0 {
		n = append(n, fmt.Sprintf("config.yaml includeTags %s: run only those with `probe test --tag %s`", strings.Join(w.IncludeTags, ", "), strings.Join(w.IncludeTags, ",")))
	}
	if len(w.ExcludeTags) > 0 {
		n = append(n, fmt.Sprintf("config.yaml excludeTags %s: skip them with `probe test --exclude-tags %s`", strings.Join(w.ExcludeTags, ", "), strings.Join(w.ExcludeTags, ",")))
	}
	if w.ExecutionOrder != "" {
		n = append(n, fmt.Sprintf("config.yaml executionOrder %q was not converted: probe runs files in name order", w.ExecutionOrder))
	}
	return n
}

// ProbeYAML renders the probe.yaml for the workspace: the app id when every flow shares one,
// and the tag filters and execution order as comments (probe.yaml has no such keys).
func (w *Workspace) ProbeYAML() string {
	var b strings.Builder
	b.WriteString("# Written by `probe migrate maestro` from the Maestro workspace config.yaml.\n")
	if w.AppID != "" {
		fmt.Fprintf(&b, "project:\n  app: %s\n", w.AppID)
	}
	for _, n := range w.Notes() {
		fmt.Fprintf(&b, "# %s\n", n)
	}
	return b.String()
}
