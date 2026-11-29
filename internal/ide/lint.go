package ide

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
)

// maxLintText bounds the text of one lint_text call, as Studio's lint does.
const maxLintText = 1 << 20

// lintParams are the parameters of lint_text. Root is the workspace folder: an absolute path, and not a file system root. Path
// is the file the text belongs to, relative to Root or absolute inside it. It need not exist; it decides where `use` targets and
// CSV sources resolve. Without it the text is linted as untitled.probe in Root. Text is the editor's text.
type lintParams struct {
	Root string `json:"root"`
	Path string `json:"path"`
	Text string `json:"text"`
}

// finding is one problem in the answer. Line is 1-based; 0 means the finding has no line.
type finding struct {
	Line     int    `json:"line"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// lintResult is the result of lint_text. Findings is never null: a clean text has an empty list.
type lintResult struct {
	Findings []finding `json:"findings"`
}

// parseLine matches a parse error of the linted text. The parser starts each of its errors with the line it is about.
var parseLine = regexp.MustCompile(`^line ([0-9]+): (.*)$`)

// lintText answers lint_text. The lint is fenced to the workspace (runner.LintWithRoot), because the editor's text is not
// trusted to name files outside it, and it reads the probe.yaml of the workspace the way probe lint reads the one in its
// working directory.
func lintText(params json.RawMessage) (any, *rpcError) {
	var p lintParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{codeInvalidParams, "params must be an object with root, text and optionally path"}
	}
	root, path, err := workspaceAndPath(p.Root, p.Path)
	if err != nil {
		return nil, &rpcError{codeInvalidParams, err.Error()}
	}
	if len(p.Text) > maxLintText {
		return nil, &rpcError{codeInvalidParams, "text is larger than 1 MiB"}
	}
	cfg, err := config.Load(root)
	if err != nil {
		return nil, &rpcError{codeInternal, "probe.yaml cannot be read: " + err.Error()}
	}
	// The recipes folder is given relative to the workspace, as probe lint reads it when it runs there.
	if cfg.Recipes != "" && !filepath.IsAbs(cfg.Recipes) {
		cfg.Recipes = filepath.Join(root, cfg.Recipes)
	}
	rep, err := runner.LintSource(cfg, path, p.Text, runner.LintWithRoot(root))
	if err != nil {
		if m := parseLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ := strconv.Atoi(m[1])
			return lintResult{Findings: []finding{{Line: line, Severity: "error", Message: m[2]}}}, nil
		}
		return nil, &rpcError{codeInternal, "the text could not be checked: " + err.Error()}
	}
	return lintResult{Findings: findings(rep)}, nil
}

// workspaceAndPath checks the root and the path of a lint_text call and returns them cleaned, with the path made absolute. The
// root must be an absolute folder that is not a file system root, and the path must stay inside it.
func workspaceAndPath(root, path string) (string, string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", "", errors.New("root must be the absolute path of the workspace folder")
	}
	root = filepath.Clean(root)
	if filepath.Dir(root) == root {
		return "", "", errors.New("root is a file system root: open the project folder, not the disk")
	}
	if path == "" {
		path = "untitled.probe"
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path = filepath.Clean(path)
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path must be inside root")
	}
	return root, path, nil
}

// findings turns a lint report into the answer's findings, in the order probe lint prints them: the reference errors, then
// the program warnings, then the reference warnings.
func findings(rep runner.LintReport) []finding {
	out := make([]finding, 0, len(rep.Program)+len(rep.References))
	for _, f := range rep.References {
		if !f.Warning {
			out = append(out, finding{Line: f.Line, Severity: "error", Message: f.Message})
		}
	}
	for _, f := range rep.Program {
		out = append(out, finding{Line: f.Line, Severity: severity(f), Message: f.Message})
	}
	for _, f := range rep.References {
		if f.Warning {
			out = append(out, finding{Line: f.Line, Severity: "warning", Message: f.Message})
		}
	}
	return out
}

// severity names a finding that is a warning or an error.
func severity(f runner.LintFinding) string {
	if f.Warning {
		return "warning"
	}
	return "error"
}
