package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/contract"
	"github.com/alphawavesystems/flutter-probe/internal/netredact"
	"github.com/alphawavesystems/flutter-probe/internal/pact"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/alphawavesystems/flutter-probe/internal/record"
	"github.com/alphawavesystems/flutter-probe/internal/runner"
	"github.com/alphawavesystems/flutter-probe/internal/sysdialog"
)

// http_log, contract_check and contract_export (FP-213): the app's recorded HTTP traffic and the two things FlutterProbe does with it
// against a contract (check it against OpenAPI, write it as a Pact file). They are the MCP side of `see response ... matches contract`
// (FP-211) and `probe test --contracts-out` (FP-212), run through the same code, and part of the free tier: no purchase gate. Every
// answer is JSON, every value that leaves the process is redacted with the redactor of `--record`, and every answer is bounded.

const (
	defaultHTTPLogLast   = 20
	maxHTTPLogLast       = 100
	maxBodyRunes         = 2000     // one body in an http_log answer
	maxHTTPLogBytes      = 48 << 10 // the whole http_log answer
	maxCheckResults      = 50       // the failures and unchecked exchanges a contract_check answer lists
	maxFindingsEach      = 5        // findings listed per exchange
	maxRecordedExchanges = 2000     // exchanges read from a recording folder
	maxRecordedBundles   = 200      // recording bundles read from a folder
	maxExchangeFileBytes = 1 << 20  // one recorded exchange file
	maxBundleDepth       = 4        // how deep below the given folder a recording bundle is looked for
	maxSpecFiles         = 20       // OpenAPI files of one contract_check
	agentLogTimeout      = 15 * time.Second
	maxInlineBodyBytes   = 256 << 10 // the body of a single exchange given to contract_check
)

var contractTools = []mcpTool{
	{
		Name: "http_log",
		Description: `Read the HTTP exchanges the app made (dart:io traffic the agent records), as JSON, newest last: method, url, status, duration, whether a test mock answered it, headers and (include_bodies) bodies. Read-only, bounded and redacted: at most 100 exchanges (default 20), every body cut at 2000 characters, the whole answer at 48 KiB; credential headers, credential query parameters, secret-looking values in bodies and any token of the run are masked with the same redactor as ` + "`--record`" + `.
Say where the traffic comes from with exactly one of: session_id (a held session from session_open: the agent's live log, which keeps the newest 300 exchanges and starts over when the app restarts) or recording (a folder written by probe test --record: one recording bundle, or a folder that holds several, such as reports/recordings; an exchange is named by its bundle and number). Narrow it with filter (text in the url), method, status (200, or a class such as 5xx) and mocked (true: only mocked, false: only real), and since (session only: only exchanges after this sequence number, to read what a step just did).
Returns {source, available, matched, shown, truncated, exchanges:[...]}. A mocked exchange is the test's own answer, not the backend's.`,
		InputSchema: mcpSchema{Type: "object", Properties: mergeProps(sourceProps(), map[string]mcpProp{
			"filter":         {Type: "string", Description: "Only exchanges whose url contains this text (case-insensitive)"},
			"method":         {Type: "string", Description: "Only this HTTP method, e.g. POST"},
			"status":         {Type: "string", Description: "Only this status (200) or class (5xx)"},
			"mocked":         {Type: "string", Description: "\"true\": only exchanges a test mock answered; \"false\": only real ones; default both"},
			"since":          {Type: "string", Description: "Session only: only exchanges with a sequence number above this"},
			"last":           {Type: "string", Description: "How many of the newest matches to return (default 20, at most 100)"},
			"include_bodies": {Type: "string", Description: "\"true\" adds the request and response bodies (each cut at 2000 characters); default: sizes only"},
		})},
	},
	{
		Name: "contract_check",
		Description: `Check the app's real HTTP responses against an OpenAPI 3.x contract, with the same checker as the ` + "`see response ... matches contract`" + ` step and ` + "`probe lint --contract`" + `: the operation by method and path template, a declared status and content type, and a JSON body against the response schema. Read-only and redacted; JSON answer.
Give the contract in spec (one OpenAPI file, or several separated by commas) or leave it out to use contracts.openapi of probe.yaml. Give the exchanges as exactly one of: session_id (a held session: the agent's live log), recording (a folder written by probe test --record), or one exchange of your own with method, url, status, content_type and body. filter, method, status, since and last narrow session and recording exchanges as in http_log; mocked exchanges (a test's own answer) are skipped and counted.
Returns {ok, checked, matched, mismatched, not_checked, skipped_mocked, results:[...]}. ok is true only when at least one exchange was checked and every one matches. A response that cannot be checked (the request failed, a url the contract does not declare, a body the agent cut at 64 KiB) counts as not_checked, never as a match. results lists the mismatches (the operation, the contract file, the place in the body such as $.items[0].id, and the sentence) and the unchecked ones, at most 50 (include_matches: "true" lists the matches too); a mismatch is a normal result, not a tool error.`,
		InputSchema: mcpSchema{Type: "object", Properties: mergeProps(sourceProps(), map[string]mcpProp{
			"spec":            {Type: "string", Description: "OpenAPI 3.x file(s), comma-separated (default: contracts.openapi of probe.yaml)"},
			"config":          {Type: "string", Description: "Path to probe.yaml, for contracts.openapi (default: probe.yaml in the working directory)"},
			"filter":          {Type: "string", Description: "Only exchanges whose url contains this text (case-insensitive)"},
			"method":          {Type: "string", Description: "Recorded exchanges: only this HTTP method. With an exchange of your own: its method (required)"},
			"status":          {Type: "string", Description: "Recorded exchanges: only this status (200) or class (5xx). With an exchange of your own: its status (required)"},
			"since":           {Type: "string", Description: "Session only: only exchanges with a sequence number above this"},
			"last":            {Type: "string", Description: "Check only the newest N matching exchanges (default: all that were read)"},
			"url":             {Type: "string", Description: "An exchange of your own: the url or path of the request"},
			"content_type":    {Type: "string", Description: "An exchange of your own: the content type of the response"},
			"body":            {Type: "string", Description: "An exchange of your own: the response body (at most 256 KiB)"},
			"include_matches": {Type: "string", Description: "\"true\" lists the matching exchanges in results too"},
		})},
	},
	{
		Name: "contract_export",
		Description: `Write the app's real HTTP traffic as a Pact v3 contract (one JSON file per provider, the host the app called), with the same code as ` + "`probe test --contracts-out DIR`" + `. Hand the files to the pact-broker CLI or a provider verifier. Credentials are redacted; response values are synthetic examples checked by type, exact only where a test compared them (this tool compares nothing, so none are exact). Mocked exchanges, failed requests and bodies that are not JSON or were cut are left out or written without a body, and counted in the answer.
Unlike the --contracts-out flag, which keeps only the tests that passed, this tool exports whatever the source holds, so check the exchanges with http_log first. Give dir (the output folder, created when missing; files of the same name are replaced) and exactly one source: session_id (a held session: the agent's live log) or recording (a folder written by probe test --record). consumer names the app (default: project.name or project.app of probe.yaml, else app). filter, method, status and since narrow the exchanges as in http_log.
Returns {written:[{path, provider, interactions}], skipped, skipped_text, pact_spec}; with nothing to write it writes no file.`,
		InputSchema: mcpSchema{Type: "object", Required: []string{"dir"}, Properties: mergeProps(sourceProps(), map[string]mcpProp{
			"dir":      {Type: "string", Description: "Folder to write the pact files into"},
			"consumer": {Type: "string", Description: "The consumer name in the pact (default: project.name or project.app of probe.yaml, else app)"},
			"config":   {Type: "string", Description: "Path to probe.yaml, for the consumer name (default: probe.yaml in the working directory)"},
			"filter":   {Type: "string", Description: "Only exchanges whose url contains this text (case-insensitive)"},
			"method":   {Type: "string", Description: "Only this HTTP method, e.g. POST"},
			"status":   {Type: "string", Description: "Only this status (200) or class (2xx)"},
			"since":    {Type: "string", Description: "Session only: only exchanges with a sequence number above this"},
		})},
	},
}

func init() { tools = append(tools, contractTools...) }

func sourceProps() map[string]mcpProp {
	return map[string]mcpProp{
		"session_id": {Type: "string", Description: "The session_id of a held session from session_open: reads the agent's live HTTP log"},
		"recording":  {Type: "string", Description: "A folder written by probe test --record (a recording bundle, or a folder of them such as reports/recordings)"},
	}
}

func mergeProps(a, b map[string]mcpProp) map[string]mcpProp {
	for k, v := range b {
		a[k] = v
	}
	return a
}

// exchange is one recorded exchange with the name a reader can quote.
type exchange struct {
	ID    string // "12" for a session, "bundle/0003" for a recording
	Entry probelink.HTTPEntry
}

// exchangeSet is what a source holds.
type exchangeSet struct {
	Source    string
	Exchanges []exchange
	// Cut says the source holds more than it handed over (the recording limits).
	Cut bool
	// Latest is the newest sequence number of a session log.
	Latest int
}

// filters narrow an exchangeSet; every field is optional.
type exchangeFilters struct {
	text      string
	method    string
	status    int    // exact, 0 when not set
	class     int    // 2..5 for 2xx..5xx, 0 when not set
	mocked    string // "", "true" or "false"
	since     int
	statusSet bool
}

func parseFilters(args map[string]string) (exchangeFilters, error) {
	f := exchangeFilters{text: strings.ToLower(strings.TrimSpace(args["filter"])), method: strings.ToUpper(strings.TrimSpace(args["method"]))}
	if st := strings.ToLower(strings.TrimSpace(args["status"])); st != "" {
		f.statusSet = true
		if len(st) == 3 && st[1:] == "xx" && st[0] >= '1' && st[0] <= '5' {
			f.class = int(st[0] - '0')
		} else if n, err := strconv.Atoi(st); err == nil && n >= 100 && n <= 599 {
			f.status = n
		} else {
			return f, fmt.Errorf("status must be a code such as 404 or a class such as 5xx")
		}
	}
	switch m := strings.ToLower(strings.TrimSpace(args["mocked"])); m {
	case "", "true", "false":
		f.mocked = m
	default:
		return f, fmt.Errorf("mocked must be \"true\" or \"false\"")
	}
	if s := strings.TrimSpace(args["since"]); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return f, fmt.Errorf("since must be a sequence number (0 or more)")
		}
		f.since = n
	}
	return f, nil
}

func (f exchangeFilters) match(en probelink.HTTPEntry) bool {
	switch {
	case f.text != "" && !strings.Contains(strings.ToLower(en.URL), f.text):
		return false
	case f.method != "" && strings.ToUpper(en.Method) != f.method:
		return false
	case f.status != 0 && en.Status != f.status:
		return false
	case f.class != 0 && en.Status/100 != f.class:
		return false
	case f.mocked == "true" && !en.Mocked:
		return false
	case f.mocked == "false" && en.Mocked:
		return false
	}
	return true
}

// parseLast reads a count of at most max; def when the argument is empty.
func parseLast(raw string, def, max int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("last must be a number from 1 to %d", max)
	}
	if n > max {
		n = max
	}
	return n, nil
}

// loadExchanges reads the exchanges of the one source the arguments name. since applies to a session only.
func (s *Server) loadExchanges(args map[string]string, since int) (*exchangeSet, error) {
	sid := strings.TrimSpace(args["session_id"])
	rec := strings.TrimSpace(args["recording"])
	switch {
	case sid != "" && rec != "":
		return nil, fmt.Errorf("give one source: session_id or recording, not both")
	case sid != "":
		return s.sessionExchanges(sid, since)
	case rec != "":
		return readRecording(rec)
	}
	return nil, fmt.Errorf("give the traffic to read: session_id (a held session from session_open) or recording (a folder written by probe test --record)")
}

func (s *Server) sessionExchanges(sid string, since int) (*exchangeSet, error) {
	reg := s.sessionReg()
	reg.mu.Lock()
	h, ok := reg.byID[sid]
	reg.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("no open session %q (it may have closed after its idle time); open one with session_open", sid)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, fmt.Errorf("session %s was closed", sid)
	}
	h.timer.Reset(h.idle)
	ctx, cancel := context.WithTimeout(s.context(), agentLogTimeout)
	defer cancel()
	res, err := h.client.HTTPLog(ctx, probelink.HTTPLogParams{Since: since})
	if err != nil {
		return nil, fmt.Errorf("cannot read the agent's HTTP log: %s", sysdialog.ScrubKnown(err.Error()))
	}
	set := &exchangeSet{Source: "session " + sid, Latest: res.Latest}
	for _, en := range res.Entries {
		set.Exchanges = append(set.Exchanges, exchange{ID: strconv.Itoa(en.Seq), Entry: en})
	}
	return set, nil
}

// readRecording reads the http/*.json exchanges of a recording bundle, or of every bundle below a folder.
func readRecording(dir string) (*exchangeSet, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("recording %q is not a folder (give a folder written by probe test --record)", dir)
	}
	root := filepath.Clean(dir)
	var bundles []string
	more := false
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if rel != "." && strings.Count(rel, string(filepath.Separator)) >= maxBundleDepth {
			return filepath.SkipDir
		}
		if d.Name() == "http" {
			if len(bundles) >= maxRecordedBundles {
				more = true
				return filepath.SkipAll
			}
			bundles = append(bundles, filepath.Dir(p))
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %v", dir, err)
	}
	if len(bundles) == 0 {
		return nil, fmt.Errorf("%s holds no recorded HTTP exchanges (no http/ folder): record a run with probe test --record", dir)
	}
	sort.Strings(bundles)
	set := &exchangeSet{Source: "recording " + dir, Cut: more}
	for _, b := range bundles {
		name, _ := filepath.Rel(root, b)
		if name == "." {
			name = filepath.Base(root)
		}
		name = filepath.ToSlash(name)
		files, _ := filepath.Glob(filepath.Join(b, "http", "*.json"))
		sort.Strings(files)
		for _, f := range files {
			if len(set.Exchanges) >= maxRecordedExchanges {
				set.Cut = true
				return set, nil
			}
			if fi, err := os.Stat(f); err != nil || fi.Size() > maxExchangeFileBytes {
				set.Cut = true // an unreadable or oversized file is not silently dropped
				continue
			}
			data, err := os.ReadFile(f)
			if err != nil {
				set.Cut = true
				continue
			}
			var ex record.Exchange
			if json.Unmarshal(data, &ex) != nil {
				set.Cut = true
				continue
			}
			set.Exchanges = append(set.Exchanges, exchange{ID: name + "/" + ex.ID, Entry: entryOf(ex)})
		}
	}
	return set, nil
}

// entryOf turns a recorded exchange into the agent's entry shape. A recording keeps no byte count, so a body of the agent's limit or
// more is marked as cut.
func entryOf(ex record.Exchange) probelink.HTTPEntry {
	en := probelink.HTTPEntry{Seq: ex.Seq, Method: ex.Method, URL: ex.URL, Status: ex.Status, DurationMs: ex.DurationMs, Mocked: ex.Mocked, Error: ex.Error,
		RequestHeaders: ex.RequestHeaders, ResponseHeaders: ex.ResponseHeaders, RequestBody: ex.RequestBody, ResponseBody: ex.ResponseBody,
		RequestBytes: int64(len(ex.RequestBody)), ResponseBytes: int64(len(ex.ResponseBody))}
	if len(ex.ResponseBody) >= runner.BodyCutAt {
		en.ResponseBytes = int64(len(ex.ResponseBody)) + 1
	}
	return en
}

// pick returns the exchanges that pass the filters, in the order they were read.
func (set *exchangeSet) pick(f exchangeFilters) []exchange {
	var out []exchange
	for _, x := range set.Exchanges {
		if f.match(x.Entry) {
			out = append(out, x)
		}
	}
	return out
}

// ---- redaction ----

// What the tools return of an exchange passes through internal/netredact, the redactor Studio shows an exchange with and the recordings and
// the Pact file are written with, and then has the resolved environment values masked.
func redactText(s string) string { return sysdialog.ScrubKnown(netredact.ExportText(s)) }

// redactBody redacts a body by its content type, so a form, JSON and markup are read as what they are.
func redactBody(body string, headers map[string]string) string {
	return sysdialog.ScrubKnown(netredact.ExportBody(body, netredact.HeaderValue(headers, "content-type")))
}

func redactHeaders(h map[string]string) map[string]string {
	out := netredact.ExportHeaders(h)
	for k, v := range out {
		out[k] = sysdialog.ScrubKnown(v)
	}
	return out
}

func redactURL(u string) string { return sysdialog.ScrubKnown(netredact.ExportURL(u)) }

// cutRunes shortens s to max characters and says how much was cut.
func cutRunes(s string, max int) (string, bool) {
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	r := []rune(s)
	return string(r[:max]), true
}

// ---- http_log ----

type loggedExchange struct {
	ID              string            `json:"id"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Status          int               `json:"status"`
	DurationMs      int               `json:"duration_ms"`
	Mocked          bool              `json:"mocked"`
	Error           string            `json:"error,omitempty"`
	RequestHeaders  map[string]string `json:"request_headers,omitempty"`
	ResponseHeaders map[string]string `json:"response_headers,omitempty"`
	RequestBytes    int64             `json:"request_bytes"`
	ResponseBytes   int64             `json:"response_bytes"`
	RequestBody     *string           `json:"request_body,omitempty"`
	ResponseBody    *string           `json:"response_body,omitempty"`
	BodyCut         bool              `json:"body_cut,omitempty"` // a body above is shorter than what the app sent
}

func (s *Server) httpLog(id any, args map[string]string) *mcpResponse {
	f, err := parseFilters(args)
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	last, err := parseLast(args["last"], defaultHTTPLogLast, maxHTTPLogLast)
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	set, err := s.loadExchanges(args, f.since)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	bodies := strings.EqualFold(strings.TrimSpace(args["include_bodies"]), "true")
	matched := set.pick(f)
	var shown []loggedExchange
	size, truncated := 0, false
	for i := len(matched) - 1; i >= 0 && len(shown) < last; i-- { // the newest first, so the budget goes to them
		le := logExchange(matched[i], bodies)
		b, _ := json.Marshal(le)
		if size+len(b) > maxHTTPLogBytes && len(shown) > 0 {
			truncated = true
			break
		}
		size += len(b)
		shown = append(shown, le)
	}
	if len(shown) < len(matched) {
		truncated = true
	}
	for i, j := 0, len(shown)-1; i < j; i, j = i+1, j-1 {
		shown[i], shown[j] = shown[j], shown[i]
	}
	if shown == nil {
		shown = []loggedExchange{}
	}
	out := map[string]any{
		"source": set.Source, "available": len(set.Exchanges), "matched": len(matched), "shown": len(shown),
		"truncated": truncated, "exchanges": shown,
	}
	if set.Latest > 0 {
		out["latest_seq"] = set.Latest
	}
	if set.Cut {
		out["source_cut"] = "the folder holds more than the tool reads (" + strconv.Itoa(maxRecordedExchanges) + " exchanges, " + strconv.Itoa(maxRecordedBundles) + " bundles); narrow recording to one bundle"
	}
	return jsonResp(id, out)
}

func logExchange(x exchange, bodies bool) loggedExchange {
	en := x.Entry
	le := loggedExchange{ID: x.ID, Method: en.Method, URL: redactURL(en.URL), Status: en.Status, DurationMs: en.DurationMs, Mocked: en.Mocked,
		Error: redactText(en.Error), RequestHeaders: redactHeaders(en.RequestHeaders), ResponseHeaders: redactHeaders(en.ResponseHeaders),
		RequestBytes: en.RequestBytes, ResponseBytes: en.ResponseBytes}
	if bodies {
		rq, c1 := cutRunes(redactBody(en.RequestBody, en.RequestHeaders), maxBodyRunes)
		rs, c2 := cutRunes(redactBody(en.ResponseBody, en.ResponseHeaders), maxBodyRunes)
		le.RequestBody, le.ResponseBody, le.BodyCut = &rq, &rs, c1 || c2
	}
	return le
}

// ---- contract_check ----

type checkFinding struct {
	Severity  string `json:"severity"`
	Operation string `json:"operation,omitempty"`
	Spec      string `json:"spec,omitempty"`
	Pointer   string `json:"pointer,omitempty"`
	Message   string `json:"message"`
}

type checkResult struct {
	ID       string         `json:"id"`
	Method   string         `json:"method"`
	URL      string         `json:"url"`
	Status   int            `json:"status"`
	Verdict  string         `json:"verdict"`
	Reason   string         `json:"reason,omitempty"` // why an exchange was not checked
	Findings []checkFinding `json:"findings,omitempty"`
	More     int            `json:"more_findings,omitempty"`
}

// loadSpec reads the contract: spec, else contracts.openapi of probe.yaml.
func loadSpec(args map[string]string) (*contract.Spec, error) {
	var files []string
	for _, p := range strings.Split(args["spec"], ",") {
		if p = strings.TrimSpace(p); p != "" {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		path := strings.TrimSpace(args["config"])
		if path == "" {
			path = "probe.yaml"
		}
		cfg, err := config.LoadFile(path)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s for contracts.openapi: %v", path, err)
		}
		files = cfg.ContractPaths()
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no contract: give spec (an OpenAPI 3.x file) or set contracts.openapi in probe.yaml")
	}
	if len(files) > maxSpecFiles {
		return nil, fmt.Errorf("%d contract files (at most %d)", len(files), maxSpecFiles)
	}
	spec, err := contract.Load(files)
	if err != nil {
		return nil, fmt.Errorf("%s", sysdialog.ScrubKnown(err.Error()))
	}
	if spec.Empty() {
		return nil, fmt.Errorf("%s declares no operations, so there is nothing to check a response against", strings.Join(spec.Files(), ", "))
	}
	return spec, nil
}

// ownExchange reads the one exchange given as arguments (method, url, status, content_type, body).
func ownExchange(args map[string]string) (*exchangeSet, error) {
	method, u, st := strings.TrimSpace(args["method"]), strings.TrimSpace(args["url"]), strings.TrimSpace(args["status"])
	if method == "" || u == "" || st == "" {
		return nil, fmt.Errorf("give the traffic to check: session_id, recording, or one exchange of your own (method, url and status, with content_type and body)")
	}
	status, err := strconv.Atoi(st)
	if err != nil || status < 100 || status > 599 {
		return nil, fmt.Errorf("status must be a code such as 200")
	}
	body := args["body"]
	if len(body) > maxInlineBodyBytes {
		return nil, fmt.Errorf("body is %d bytes (at most %d)", len(body), maxInlineBodyBytes)
	}
	en := probelink.HTTPEntry{Method: method, URL: u, Status: status, ResponseBody: body, ResponseBytes: int64(len(body))}
	if ct := strings.TrimSpace(args["content_type"]); ct != "" {
		en.ResponseHeaders = map[string]string{"Content-Type": ct}
	}
	return &exchangeSet{Source: "the exchange given", Exchanges: []exchange{{ID: "given", Entry: en}}}, nil
}

func (s *Server) contractCheck(id any, args map[string]string) *mcpResponse {
	own := strings.TrimSpace(args["session_id"]) == "" && strings.TrimSpace(args["recording"]) == ""
	var f exchangeFilters
	if !own { // method and status name an exchange of your own, or filter the recorded ones
		var err error
		if f, err = parseFilters(args); err != nil {
			return errResp(id, -32602, err.Error())
		}
	}
	last, err := parseLast(args["last"], 0, maxRecordedExchanges)
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	spec, err := loadSpec(args)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	var set *exchangeSet
	if own {
		set, err = ownExchange(args)
	} else {
		set, err = s.loadExchanges(args, f.since)
	}
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	picked := set.pick(f)
	if last > 0 && len(picked) > last {
		picked = picked[len(picked)-last:]
	}
	includeMatches := own || strings.EqualFold(strings.TrimSpace(args["include_matches"]), "true")

	counts := map[string]int{}
	skippedMocked := 0
	var results []checkResult
	listed, unlisted := 0, 0
	for _, x := range picked {
		if x.Entry.Mocked {
			skippedMocked++
			continue
		}
		v := runner.CheckExchange(spec, x.Entry)
		counts[v.State]++
		if v.State == runner.VerdictMatch && !includeMatches {
			continue
		}
		if listed >= maxCheckResults {
			unlisted++
			continue
		}
		listed++
		results = append(results, checkResultOf(x, v))
	}
	checked := len(picked) - skippedMocked
	out := map[string]any{
		"ok":      checked > 0 && counts[runner.VerdictMismatch] == 0 && counts[runner.VerdictNotChecked] == 0,
		"source":  set.Source,
		"spec":    spec.Files(),
		"checked": checked, "matched": counts[runner.VerdictMatch], "mismatched": counts[runner.VerdictMismatch],
		"not_checked": counts[runner.VerdictNotChecked], "skipped_mocked": skippedMocked,
		"results": nonNil(results),
	}
	if unlisted > 0 {
		out["results_truncated"] = unlisted
	}
	if checked == 0 {
		out["note"] = "no real (non-mocked) exchange matched, so nothing was checked"
	}
	if set.Cut {
		out["source_cut"] = "the folder holds more than the tool reads; narrow recording to one bundle"
	}
	return jsonResp(id, out)
}

func nonNil(r []checkResult) []checkResult {
	if r == nil {
		return []checkResult{}
	}
	return r
}

func checkResultOf(x exchange, v runner.ExchangeVerdict) checkResult {
	r := checkResult{ID: x.ID, Method: x.Entry.Method, URL: redactURL(x.Entry.URL), Status: x.Entry.Status, Verdict: v.State}
	switch v.State {
	case runner.VerdictNotChecked:
		r.Reason = sysdialog.ScrubKnown(strings.Join(v.Unchecked, "; "))
	case runner.VerdictMismatch:
		for i, p := range v.Problems {
			if i >= maxFindingsEach {
				r.More = len(v.Problems) - maxFindingsEach
				break
			}
			r.Findings = append(r.Findings, checkFinding{Severity: p.Severity.String(), Operation: p.Operation, Spec: p.Spec, Pointer: p.Pointer, Message: redactText(p.Message)})
		}
	}
	return r
}

// ---- contract_export ----

func (s *Server) contractExport(id any, args map[string]string) *mcpResponse {
	dir := strings.TrimSpace(args["dir"])
	if dir == "" {
		return errResp(id, -32602, "dir is required (the folder the pact files go into)")
	}
	f, err := parseFilters(args)
	if err != nil {
		return errResp(id, -32602, err.Error())
	}
	set, err := s.loadExchanges(args, f.since)
	if err != nil {
		return textResp(id, err.Error(), err)
	}
	consumer := strings.TrimSpace(args["consumer"])
	if consumer == "" {
		path := strings.TrimSpace(args["config"])
		if path == "" {
			path = "probe.yaml"
		}
		if cfg, cerr := config.LoadFile(path); cerr == nil {
			if consumer = strings.TrimSpace(cfg.Project.Name); consumer == "" {
				consumer = strings.TrimSpace(cfg.Project.App)
			}
		}
	}
	b := pact.New(consumer) // empty: "app"
	for _, x := range set.pick(f) {
		b.Add(x.Entry, nil)
	}
	paths, werr := b.Write(dir)
	if werr != nil {
		return textResp(id, sysdialog.ScrubKnown(werr.Error()), werr)
	}
	files, _ := b.Files()
	type written struct {
		Path         string `json:"path"`
		Provider     string `json:"provider"`
		Interactions int    `json:"interactions"`
	}
	w := []written{}
	for i, p := range paths {
		w = append(w, written{Path: p, Provider: files[i].Provider, Interactions: files[i].Interactions})
	}
	sk := b.Skipped()
	out := map[string]any{"source": set.Source, "written": w, "skipped": sk, "skipped_text": sk.Text(), "pact_spec": pact.SpecVersion}
	if len(w) == 0 {
		out["note"] = "no real exchange with a response and an http(s) host was found, so no pact was written"
	}
	if set.Cut {
		out["source_cut"] = "the folder holds more than the tool reads; narrow recording to one bundle"
	}
	return jsonResp(id, out)
}
