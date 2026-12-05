package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Structured results (FP-192).
//
// run_script, run_tests, start_tests and test_result return the CLI's terminal text by default. With format "json" they
// return one compact JSON document instead: a verdict, the counts and one entry per test, so an agent reads the outcome
// without parsing terminal output. The text mode is unchanged.

const (
	formatText = "text"
	formatJSON = "json"

	// structuredOutputTail bounds the raw output returned when the run produced no JSON report.
	structuredOutputTail = 4000
)

// resultFormat validates the format argument of a run tool. An empty value means the default text output.
func resultFormat(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", formatText:
		return formatText, nil
	case formatJSON:
		return formatJSON, nil
	}
	return "", fmt.Errorf("format must be %q (default) or %q, got %q", formatText, formatJSON, raw)
}

// withJSONFormat adds --format json to a probe test command line. A --format already present must be json: another
// value is a conflict the caller has to resolve, not something to override silently.
func withJSONFormat(cmdArgs []string) ([]string, error) {
	for i, a := range cmdArgs {
		var val string
		switch {
		case a == "--format" && i+1 < len(cmdArgs):
			val = cmdArgs[i+1]
		case strings.HasPrefix(a, "--format="):
			val = strings.TrimPrefix(a, "--format=")
		default:
			continue
		}
		if val == formatJSON {
			return cmdArgs, nil
		}
		return nil, fmt.Errorf("format json conflicts with --format %s in flags: leave --format out or set it to json", val)
	}
	return append(append([]string{}, cmdArgs...), "--format", formatJSON), nil
}

// structuredReport is the part of the CLI's --format json document that the structured result keeps.
type structuredReport struct {
	GeneratedAt string             `json:"generated_at"`
	TotalTests  int                `json:"total_tests"`
	Passed      int                `json:"passed"`
	Failed      int                `json:"failed"`
	Skipped     int                `json:"skipped"`
	Results     []structuredResult `json:"results"`
}

type structuredResult struct {
	Name       string   `json:"name"`
	File       string   `json:"file"`
	Passed     bool     `json:"passed"`
	Skipped    bool     `json:"skipped"`
	DurationMS float64  `json:"duration_ms"`
	Error      string   `json:"error"`
	DeviceID   string   `json:"device_id"`
	DeviceName string   `json:"device_name"`
	Shard      int      `json:"shard"` // 1-based device of a --shard-all run
	Attempts   int      `json:"attempts"`
	TimedOut   bool     `json:"timed_out"`
	SourceFile string   `json:"source_file"`
	SourceLine int      `json:"source_line"`
	Artifacts  []string `json:"artifacts"`
	// Frames says where each screenshot in Artifacts came from ("device": the whole screen; "app": the Flutter surface only, with a note), passed on as it is.
	Frames []map[string]any `json:"frames"`
	// Crash is the report's crash object of a failed test whose app died (--crash-evidence), passed on as it is.
	Crash map[string]any `json:"crash"`
}

// findJSONReport returns the run report in a run's output. Output can carry status lines before it and, with --stream,
// one ndjson event per test; the report is the document that has generated_at.
func findJSONReport(out string) (*structuredReport, bool) {
	for off := 0; off < len(out); {
		i := strings.Index(out[off:], "{")
		if i < 0 {
			return nil, false
		}
		start := off + i
		// A report starts at the beginning of a line.
		if start > 0 && out[start-1] != '\n' {
			off = start + 1
			continue
		}
		var rep structuredReport
		dec := json.NewDecoder(strings.NewReader(out[start:]))
		if err := dec.Decode(&rep); err == nil && rep.GeneratedAt != "" {
			return &rep, true
		}
		off = start + 1
	}
	return nil, false
}

// structuredRun builds the compact result of a run from its output (stdout holds the report; stderr, when it was kept
// apart, carries the status lines) and its exit code.
func structuredRun(out string, exitCode int, runErr error) map[string]any {
	res := map[string]any{"exit_code": exitCode}
	rep, ok := findJSONReport(out)
	if !ok {
		res["success"] = exitCode == 0 && runErr == nil
		res["error"] = "no JSON report in the output"
		if runErr != nil && exitCode < 0 {
			res["error"] = runErr.Error()
		}
		res["output"] = tailBytes(out, structuredOutputTail)
		return res
	}
	res["success"] = exitCode == 0 && rep.Failed == 0
	res["total"] = rep.TotalTests
	res["passed"] = rep.Passed
	res["failed"] = rep.Failed
	res["skipped"] = rep.Skipped
	var totalMS float64
	results := make([]map[string]any, 0, len(rep.Results))
	for _, r := range rep.Results {
		totalMS += r.DurationMS
		status := "failed"
		switch {
		case r.Skipped:
			status = "skipped"
		case r.Passed:
			status = "passed"
		}
		e := map[string]any{"name": r.Name, "status": status, "duration_ms": int64(r.DurationMS)}
		if r.File != "" {
			e["file"] = r.File
		}
		if r.Error != "" {
			e["error"] = r.Error
		}
		if r.DeviceName != "" {
			e["device"] = r.DeviceName
		} else if r.DeviceID != "" {
			e["device"] = r.DeviceID
		}
		if r.Shard > 0 {
			e["shard"] = r.Shard
		}
		if r.Attempts > 1 {
			e["attempts"] = r.Attempts
		}
		if r.TimedOut {
			e["timed_out"] = true
		}
		if r.SourceFile != "" && r.SourceLine > 0 {
			e["source"] = fmt.Sprintf("%s:%d", r.SourceFile, r.SourceLine)
		}
		if len(r.Artifacts) > 0 {
			e["artifacts"] = r.Artifacts
		}
		if len(r.Frames) > 0 {
			e["frames"] = r.Frames
		}
		if len(r.Crash) > 0 {
			e["crash"] = r.Crash
		}
		results = append(results, e)
	}
	res["duration_ms"] = int64(totalMS)
	res["results"] = results
	return res
}

// tailBytes keeps the last n bytes of s, on a line boundary when there is one.
func tailBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	t := s[len(s)-n:]
	if i := strings.IndexByte(t, '\n'); i >= 0 && i+1 < len(t) {
		t = t[i+1:]
	}
	return "...(earlier output cut)\n" + t
}

// exitCodeOf returns a process's exit code: 0 for no error, -1 when the process could not run.
func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// structuredResp returns a structured run result. A run that did not succeed is flagged isError, as the text mode does
// for a non-zero exit.
func structuredResp(id any, res map[string]any) *mcpResponse {
	resp := jsonResp(id, res)
	if ok, _ := res["success"].(bool); !ok {
		if r, isMap := resp.Result.(map[string]any); isMap {
			r["isError"] = true
		}
	}
	return resp
}

// runProbeSplit runs the probe binary and returns its standard output apart from its standard error, so status lines
// cannot get into a JSON document. The standard error is returned as well: the warnings in it (a tests.execution_order
// name that matches no file, ...) go into the structured result.
func (s *Server) runProbeSplit(args []string) (stdout, stderr string, err error) {
	var so, se bytes.Buffer
	cmd := s.command(args...)
	cmd.Env = os.Environ()
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	if err != nil && so.Len() == 0 {
		// Nothing on stdout: the stderr text is the only explanation there is.
		return se.String(), se.String(), err
	}
	return so.String(), se.String(), err
}

// ansiPattern matches the colour codes of the CLI's status lines.
var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// statusWarnings returns the warning lines (the ones the CLI marks with a warning sign) of a run's standard error, without
// colour codes, in order and once each. The text mode shows them because it returns both streams; the structured result
// would otherwise drop them.
func statusWarnings(stderr string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(ansiPattern.ReplaceAllString(line, ""))
		msg, ok := strings.CutPrefix(line, "\u26a0")
		if !ok {
			continue
		}
		msg = strings.TrimSpace(msg)
		if msg == "" || seen[msg] {
			continue
		}
		seen[msg] = true
		out = append(out, msg)
	}
	return out
}

// addWarnings puts the warning lines of a run's output into the result as "warnings", when there are any.
func addWarnings(res map[string]any, output string) {
	if w := statusWarnings(output); len(w) > 0 {
		res["warnings"] = w
	}
}

// runTestsStructured runs `probe test` with --format json and returns the compact result. The warnings of the run
// (see statusWarnings) are in "warnings" when there are any.
func (s *Server) runTestsStructured(id any, cmdArgs []string) *mcpResponse {
	out, errOut, err := s.runProbeSplit(cmdArgs)
	res := structuredRun(out, exitCodeOf(err), err)
	addWarnings(res, errOut)
	return structuredResp(id, res)
}

// runScriptStructured is run_script with format json.
func (s *Server) runScriptStructured(id any, script, flags, deviceID string) *mcpResponse {
	if script == "" {
		return errResp(id, -32602, "script is required")
	}
	if err := refusedHostedFlag(flags); err != nil {
		return textResp(id, err.Error(), err)
	}
	if err := refusedConsentFlag(flags, deviceID); err != nil {
		return textResp(id, err.Error(), err)
	}
	tmp, err := os.CreateTemp("", "probe-mcp-*.probe")
	if err != nil {
		return textResp(id, "create temp file: "+err.Error(), err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(script); err != nil {
		tmp.Close()
		return textResp(id, "write temp file: "+err.Error(), err)
	}
	tmp.Close()
	cmdArgs := []string{"test", tmp.Name()}
	if flags != "" {
		cmdArgs = append(cmdArgs, strings.Fields(flags)...)
	}
	if deviceID != "" {
		cmdArgs = append(cmdArgs, "--device", deviceID)
	}
	cmdArgs, err = withJSONFormat(cmdArgs)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	return s.runTestsStructured(id, cmdArgs)
}

// ---- Compact widget tree ----

// compactTreeTypes are widget classes kept in a compact tree although they carry no key: the controls and text an
// agent selects by what they say or do. Every widget with a key is kept as well.
var compactTreeTypes = map[string]bool{
	"Text": true, "TextField": true, "TextFormField": true, "ElevatedButton": true, "TextButton": true,
	"OutlinedButton": true, "FilledButton": true, "IconButton": true, "FloatingActionButton": true,
	"Checkbox": true, "Switch": true, "Radio": true, "Slider": true, "DropdownButton": true,
	"ListTile": true, "AppBar": true, "BottomNavigationBar": true, "NavigationBar": true, "TabBar": true,
	"Scaffold": true, "AlertDialog": true, "SnackBar": true,
}

// compactWidgetTree reduces the agent's text dump (one "Type(key=...)" line per widget, two spaces per level) to the
// widgets an agent can build a selector from: the keyed ones and the controls in compactTreeTypes. A dropped widget's
// children move up a level, a default "key=null" is not printed, so the indentation shows nesting among the kept
// widgets only. A line that is not in the dump's shape is dropped. When nothing is kept the input is returned as is.
func compactWidgetTree(tree string) string {
	var b strings.Builder
	var stack []int // original depth of each kept ancestor
	for _, line := range strings.Split(tree, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		depth := (len(line) - len(trimmed)) / 2
		typ, key, ok := splitTreeLine(trimmed)
		if !ok {
			continue
		}
		base := typ
		if i := strings.IndexByte(base, '<'); i >= 0 {
			base = base[:i]
		}
		keyed := key != "null"
		if !keyed && !compactTreeTypes[base] {
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1] >= depth {
			stack = stack[:len(stack)-1]
		}
		b.WriteString(strings.Repeat("  ", len(stack)))
		b.WriteString(typ)
		if keyed {
			b.WriteString(" key=")
			b.WriteString(key)
		}
		b.WriteByte('\n')
		stack = append(stack, depth)
	}
	if b.Len() == 0 {
		return tree
	}
	return strings.TrimRight(b.String(), "\n")
}

// splitTreeLine splits "Type(key=value)" into its type and key value.
func splitTreeLine(s string) (typ, key string, ok bool) {
	if !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	i := strings.Index(s, "(key=")
	if i <= 0 {
		return "", "", false
	}
	return s[:i], s[i+len("(key=") : len(s)-1], true
}
