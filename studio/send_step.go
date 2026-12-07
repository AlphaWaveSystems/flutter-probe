package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/httpcall"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// Saving a request typed in the Send panel as a ProbeScript step. The step is the existing `call METHOD "url" [with body "..."]`, nothing
// else: if the grammar cannot say the request exactly (a method it has no word for, a body with a control character), nothing is saved.
// Every value that the Network tab's redactor would hide, and every value that looks like a credential or a person's address, is written
// as ${NAME}, which `probe test` fills from the environment and masks in its output, and the step says which names to set. The methods are
// GET, POST, PUT, PATCH, DELETE, HEAD and OPTIONS (every one the grammar has a word for). Headers are written as `with header "Name: value"`:
// the whole value of a header under a credential name (Authorization, Cookie, an API key ...) is ${NAME}, never the value, and in any other
// header a token that looks like a credential, an email address or a card number is. It reads the typed request only: not an answer, not
// the allowed hosts, and it makes no request and writes nothing; the window inserts the lines into the open editor, and saving the file is
// the editor's own.

// SaveStepInput is the typed request.
type SaveStepInput struct {
	Method  string       `json:"method"`
	URL     string       `json:"url"`
	Headers []SendHeader `json:"headers"`
	Body    string       `json:"body"`
}

// SavedStep is what the window inserts.
type SavedStep struct {
	Lines []string `json:"lines"` // up to two comments (what to fill in; which header values are written as typed), then the call line
	Fill  []string `json:"fill"`  // the environment variable names the step uses
	Typed []string `json:"typed"` // the names of the headers whose values are written as typed, because the save cannot tell a secret from an ordinary value there
}

var stepEmail = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
var bodyToken = regexp.MustCompile(`[^\s"',;:{}\[\]()<>=&?/\\|]+`)

// BuildCallStep builds the step lines for a request typed in the panel.
func (a *App) BuildCallStep(in SaveStepInput) (SavedStep, error) { return buildCallStep(in) }

// placeholders hands out ${NAME}s: upper case, letters, digits and underscores, a name used once for one value.
type placeholders struct {
	used     map[string]bool
	order    []string
	overflow bool // more values to replace than a step may name: the save stops
}

// maxPlaceholders is the most values one step may replace. More is not a request somebody typed to check a backend, and the comment
// above the step would name every one of them.
const maxPlaceholders = 200

// savedPrefix is on every generated name, so a name can never be one the shell already has (USER, PATH, HOME) and so what to set is
// plain in the comment.
const savedPrefix = "PROBE_SAVED_"

// boundText cuts a name before it is read: only its start matters.
func boundText(s string) string {
	if len(s) > 400 {
		return s[:400]
	}
	return s
}

// nameBase turns what a value was called into letters, digits and underscores, at most 40 of them: every other character, of any kind
// (a line break, a space, a quote, a brace, a letter that is not ASCII), is an underscore, so a name can neither end the comment line
// nor open a placeholder of its own.
func nameBase(base string) string {
	// A name made from what a value was called must not carry a credential: a key such as "Bearer <hex>" has none of its text in the name.
	for _, tok := range regexp.MustCompile(`[^A-Za-z0-9]+`).Split(boundText(base), -1) {
		if looksSecret(tok) || hexRun.MatchString(tok) {
			return "VALUE"
		}
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(base) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= 200 { // enough: a longer name is cut below, and a very long one is not walked to its end
			break
		}
	}
	name := strings.Trim(b.String(), "_")
	if name == "" {
		return "VALUE"
	}
	if len(name) > 40 {
		name = strings.TrimRight(name[:40], "_")
	}
	return name
}

func (p *placeholders) next(base string) string {
	if len(p.order) >= maxPlaceholders {
		p.overflow = true
		return "${" + savedPrefix + "MORE}"
	}
	name := savedPrefix + nameBase(base)
	if p.used == nil {
		p.used = map[string]bool{}
	}
	cand := name
	for i := 2; p.used[cand]; i++ { // at most maxPlaceholders names exist, so this is short
		cand = fmt.Sprintf("%s_%d", name, i)
	}
	p.used[cand] = true
	p.order = append(p.order, cand)
	return "${" + cand + "}"
}

// probeString writes s as a ProbeScript string: the lexer reads \" \n \t and a backslash before anything else as that character.
func probeString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// envForm is the runner's own pattern (envRef in internal/runner): ${NAME} and ${NAME:-default}, the default being any text up to the
// first }. A test runs a table of forms through the runner and through this pattern, so the two cannot drift apart unseen.
var envForm = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*(?::-[^}]*)?\}`)

// varForm says whether s holds a < with a > anywhere after it. The runner replaces <k> for every variable k it holds, and a test file
// can name a variable with any text (`store "x" as "any text"`, a CSV column, a recipe parameter, an Examples header), so every such
// pair is one that some variable would fill: <name>, <response.body>, <random.number(1,5)>, and also `a < b > c` (a variable named
// " b ") or a tag such as <b> (a variable named "b"). A < alone, a > alone and a > before a < are text no variable can match.
func varForm(s string) bool {
	i := strings.IndexByte(s, '<')
	return i >= 0 && strings.IndexByte(s[i+1:], '>') >= 0
}

// interpolatedForm names what in s the runner would replace when the step runs, or returns "".
func interpolatedForm(s string) string {
	switch {
	case envForm.MatchString(s):
		return "a ${NAME} (an environment variable)"
	case varForm(s):
		return "a < with a > after it (a <name>: a variable or generator)"
	}
	return ""
}

// unsentHeaders are the headers `probe test` does not send as typed: its HTTP client writes its own Content-Length and
// Transfer-Encoding and drops a typed Trailer. A step that held one would say something the request does not, so the save stops.
var unsentHeaders = map[string]bool{"content-length": true, "transfer-encoding": true, "trailer": true}

// aMethod is the method with its article: "an OPTIONS", "a GET".
func aMethod(method string) string {
	if strings.HasPrefix(method, "O") {
		return "an " + method
	}
	return "a " + method
}

// digitRun is digits with a separator of one or two characters (a space, a hyphen, a slash, an underscore or a dot) between groups.
var digitRun = regexp.MustCompile(`\d(?:[ \-/_.]{0,2}\d)*`)

// cardRuns are the spans of s that hold a card number: a run of digit groups separated by one or two spaces, hyphens, slashes, underscores
// or dots (or one solid group) in
// which some window of consecutive groups has 13 to 19 digits that pass the card number check, in any layout (4-4-4-4, 4-6-5, 4-4-4-1,
// 1-4-4-4-4 and the rest). The whole run is the span, because where the card ends inside a run is not known: the groups next to a valid
// window may be the rest of the number, and a replacement that stopped at the window could leave the last four digits of a real card in the
// text. So `6 4111 1111 1111 1111` is one span, and so is a list of short numbers in which some stretch of 13 to 19 digits happens to
// pass the check (about one stretch in ten does). The search has no size limit and is linear: from each group it looks at most 19 digits
// ahead, so at most 19 groups, and it stops at the first window that passes. A window starts and ends at a group, never inside one.
func cardRuns(s string) [][2]int {
	var out [][2]int
	for _, m := range digitRun.FindAllStringIndex(s, -1) {
		run := s[m[0]:m[1]]
		type group struct{ a, b int } // offsets in run
		var groups []group
		for i := 0; i < len(run); {
			if run[i] < '0' || run[i] > '9' {
				i++
				continue
			}
			j := i
			for j < len(run) && run[j] >= '0' && run[j] <= '9' {
				j++
			}
			groups = append(groups, group{i, j})
			i = j
		}
		found := false
		for a := 0; a < len(groups) && !found; a++ {
			digits := 0
			var d strings.Builder
			for z := a; z < len(groups); z++ {
				digits += groups[z].b - groups[z].a
				if digits > cardMaxDigits {
					break
				}
				d.WriteString(run[groups[z].a:groups[z].b])
				if digits >= cardMinDigits && luhn(d.String()) {
					found = true
					break
				}
			}
		}
		if found {
			out = append(out, [2]int{m[0], m[1]})
		}
	}
	return out
}

const (
	cardMinDigits = 13
	cardMaxDigits = 19
)

func buildCallStep(in SaveStepInput) (SavedStep, error) {
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
	case "":
		return SavedStep{}, errors.New("there is no method to save")
	default:
		// What was typed in the method box is not repeated: it could be anything.
		return SavedStep{}, errors.New("the call step knows GET, POST, PUT, PATCH, DELETE, HEAD and OPTIONS, so this request cannot be saved as a step")
	}
	if len(in.Headers) > httpcall.MaxHeaders {
		return SavedStep{}, fmt.Errorf("the request has more than %d headers, so nothing was saved", httpcall.MaxHeaders)
	}
	u, _, _, err := splitTarget(in.URL)
	if err != nil {
		return SavedStep{}, err
	}
	// Invisible and control characters are not dropped (the step would say another body than the one typed) and not written: the save stops.
	// A header is one line: a line break or a tab in a name or a value is refused too.
	type typedText struct {
		text      string
		multiline bool
	}
	texts := []typedText{{in.URL, true}, {in.Body, true}}
	for _, h := range in.Headers {
		texts = append(texts, typedText{h.Name, false}, typedText{h.Value, false})
	}
	for _, tt := range texts {
		runes := []rune(tt.text)
		for i, r := range runes {
			if tt.multiline && (r == '\n' || r == '\t' || (r == '\r' && i+1 < len(runes) && runes[i+1] == '\n')) {
				continue
			}
			if r < 0x20 || hiddenRune(r) {
				return SavedStep{}, errors.New("the request has an invisible or control character that a step cannot hold exactly, so nothing was saved")
			}
		}
	}
	// A step is one line of the file and the lexer has no escape for a carriage return, so a CRLF is written as one line break (\n). A
	// carriage return alone is a control character and was refused above.
	body := strings.ReplaceAll(in.Body, "\r\n", "\n")
	for _, h := range in.Headers {
		if unsentHeaders[strings.ToLower(strings.TrimSpace(h.Name))] {
			return SavedStep{}, errors.New("probe test does not send a Content-Length, Transfer-Encoding or Trailer header as typed (its HTTP client sets them), so nothing was saved")
		}
	}
	// `probe test` fills ${NAME} and ${NAME:-default} from the environment and <name> and <random.*> from its variables whenever a step runs, and there is no way
	// to write them literally: a step that held one would do something other than what was typed (and could put an environment value into the
	// request). So the save stops, naming the form and nothing else.
	checked := []string{in.URL, body}
	for _, h := range in.Headers {
		checked = append(checked, h.Name, h.Value)
	}
	for _, text := range checked {
		if form := interpolatedForm(text); form != "" {
			return SavedStep{}, fmt.Errorf("the request has %s, which probe test fills in when the step runs, so it cannot be saved as typed", form)
		}
	}
	if body != "" && !bodyMethods[method] {
		return SavedStep{}, fmt.Errorf("%s request has no body to save", aMethod(method))
	}
	var ph placeholders
	savedURL, err := safeURL(u, &ph)
	if err != nil {
		return SavedStep{}, err
	}
	savedHeaders, typedHeaders, err := safeHeaders(in.Headers, &ph)
	if err != nil {
		return SavedStep{}, err
	}
	savedBody, err := safeBody(body, &ph)
	if err != nil {
		return SavedStep{}, err
	}
	if ph.overflow {
		return SavedStep{}, fmt.Errorf("the request has more than %d values to replace, so nothing was saved", maxPlaceholders)
	}
	line := "call " + method + " " + probeString(savedURL)
	for i, h := range savedHeaders {
		if i == 0 {
			line += " with header " + probeString(h)
		} else {
			line += " and header " + probeString(h)
		}
	}
	if savedBody != "" {
		line += " with body " + probeString(savedBody)
	}
	if corruptLineForTest != nil {
		line = corruptLineForTest(line)
	}
	if err := checkSavedLine(line, in.URL, in.Headers, body, method, savedURL, savedHeaders, savedBody, &ph); err != nil {
		return SavedStep{}, err
	}
	out := SavedStep{Lines: []string{line}, Fill: ph.order, Typed: typedHeaders}
	if out.Fill == nil {
		out.Fill = []string{}
	}
	if out.Typed == nil {
		out.Typed = []string{}
	}
	var notes []string
	if len(ph.order) > 0 {
		notes = append(notes, "# set before running probe test: "+strings.Join(ph.order, ", ")+" (environment variables). Review this step before you save the file: values the save could not recognise are written as typed.")
	}
	if len(typedHeaders) > 0 {
		// Names only: a value is never repeated in a comment.
		notes = append(notes, "# check before you save the file: the values of these headers are written as typed, because the save cannot tell a secret from an ordinary value there: "+strings.Join(typedHeaders, ", "))
	}
	out.Lines = append(notes, line)
	return out, nil
}

// corruptLineForTest lets a test change the finished line before it is checked, to show that the checks cannot be skipped. It is nil.
var corruptLineForTest func(line string) string

// checkSavedLine is every check on the finished line, in one place that the build always goes through: nothing typed that the saver
// recognises is left in it (the same heuristics as the echo scrubber, plus emails and card numbers), the only ${...} in it are the
// placeholders it made, no <name> is in it, and the ProbeScript parser reads it back as exactly this request.
func checkSavedLine(line, rawURL string, rawHeaders []SendHeader, body, method, savedURL string, savedHeaders []string, savedBody string, ph *placeholders) error {
	if leftover(line, rawURL, rawHeaders, body) {
		return errors.New("a value that looks like a credential could not be hidden, so nothing was saved")
	}
	parts := append(append([]string{savedURL}, savedHeaders...), savedBody)
	for _, part := range parts {
		// A generated placeholder has no default, so a ${NAME:-default} is never one of them.
		for _, m := range envForm.FindAllString(part, -1) {
			if !ph.used[strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}")] {
				return errors.New("the step would hold a ${NAME} that is not one it generated, so nothing was saved")
			}
		}
		// Each part is its own string in the step, and the runner fills each one alone.
		if varForm(part) {
			return errors.New("the step would hold a <name> that probe test fills in, so nothing was saved")
		}
	}
	return verifyCall(line, method, savedURL, savedHeaders, savedBody)
}

// leftover says whether any value found in the typed request is still in the line, whatever the code that built it did: a typed value
// the echo scrubber would remember, an email address, or a card number. It uses the same heuristics as the saver, so it catches a bug
// in the saver and not a shape the heuristics do not know.
func leftover(line, rawURL string, headers []SendHeader, body string) bool {
	low := strings.ToLower(line)
	typed := collectTyped(rawURL, nil, body).items
	for _, h := range headers { // one at a time: two headers of one name are both typed values
		name := strings.TrimSpace(h.Name)
		if isSecretName(name) {
			for v := range collectTyped("", map[string]string{name: h.Value}, "").items {
				typed[v] = true
			}
			continue
		}
		// Any other header is read the way it is written: an address in it by the rule of the address box (its query values and path segments), and
		// the rest of the text word by word (a value such as "de-DE,de;q=0.9" is not one token).
		rest := headerURL.ReplaceAllStringFunc(h.Value, func(addr string) string {
			for v := range collectTyped(addr, nil, "").items {
				typed[v] = true
			}
			return " "
		})
		for _, tok := range bodyToken.FindAllString(rest, -1) {
			if looksSecret(tok) {
				typed[tok] = true
			}
		}
	}
	for v := range typed {
		if strings.Contains(low, strings.ToLower(v)) {
			return true
		}
	}
	return stepEmail.MatchString(line) || len(cardRuns(line)) > 0
}

// verifyCall parses the line with the real parser and compares what it reads with what was meant.
func verifyCall(line, method, wantURL string, wantHeaders []string, wantBody string) error {
	prog, err := parser.ParseFile("test \"x\"\n  " + line + "\n")
	if err != nil || len(prog.Tests) != 1 || len(prog.Tests[0].Body) != 1 {
		return errors.New("ProbeScript cannot read this request back as a call step, so nothing was saved")
	}
	step, ok := prog.Tests[0].Body[0].(parser.HTTPCallStep)
	if !ok || step.Method != method || step.URL != wantURL || step.Body != wantBody || !equalStrings(step.Headers, wantHeaders) {
		return errors.New("ProbeScript cannot say this request exactly as a call step, so nothing was saved")
	}
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// bodyMethods are the methods whose request may have a body, as in the Send panel.
var bodyMethods = map[string]bool{"POST": true, "PUT": true, "PATCH": true, "DELETE": true}

// headerName is an HTTP token: what a header name may be made of.
var headerName = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

// structuralHeaders are the standard headers whose values say how to answer or which representation is meant: media types, languages, encodings, cache
// and conditional validators, and the like. A value there is not written with the "written as typed" note, when it also passes structuralValue (a name
// on this list is not enough). Any other header, a custom one above all (X-Trace, X-Session, ...), can carry anything, and the save cannot tell a secret
// with no shape from an ordinary value, so its value gets the note.
// Authorization, Cookie and the other credential names are not here: they are replaced as a whole before this list is looked at.
var structuralHeaders = map[string]bool{
	"accept": true, "accept-language": true, "accept-encoding": true, "accept-charset": true, "content-type": true, "content-language": true,
	"cache-control": true, "pragma": true, "user-agent": true, "if-none-match": true, "if-match": true, "if-modified-since": true,
	"if-unmodified-since": true, "range": true, "connection": true, "dnt": true, "upgrade-insecure-requests": true, "x-requested-with": true,
	"prefer": true, "expect": true, "te": true,
}

// structuralValue says whether the value of a structural header looks like what the header holds: a short list of short words, numbers and version
// tokens. It holds when all of these hold, and nothing else is looked at:
//   - the value is at most 200 characters;
//   - every word of it (split at spaces, commas, semicolons, brackets, slashes and equals signs) is at most 16 characters, has no run of more than
//     6 digits, and does not look like a credential (a letter and a digit, 8 characters or more, as in a build id);
//   - the long words of the value, the words of 9 characters or more that contain a letter, total at most 24 characters. (A browser's User-Agent has
//     two or three: `Macintosh`, `AppleWebKit`. Words made only of digits and dots, such as `120.0.0.0`, are version tokens and are not counted.)
//
// So `MyApp/2.1 QWERTYUIOPASDFGHJKLMNOP`, `no-cache, 7364829105647382910`, five words of 16 letters and `QWERTYUIOPASDFGH/JKLMNOPQRSTUVWXY` are not
// structural and get the same treatment as a custom header (the note names the header), while the User-Agent of a browser and of okhttp are. What
// still passes silently is one word of 16 characters or fewer in a value with no other long word, or long words that total 24 characters or fewer
// (a base64 string of 12 characters, for example), and six digits or fewer: that is the limit of the list, stated in the docs.
func structuralValue(v string) bool {
	if len(v) > 200 {
		return false
	}
	longTotal := 0
	for _, piece := range strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune(" \t,;()[]/=", r) }) {
		if len(piece) > 16 || looksSecret(piece) {
			return false
		}
		run, letter := 0, false
		for _, r := range piece {
			switch {
			case r >= '0' && r <= '9':
				run++
				if run > 6 {
					return false
				}
			default:
				run = 0
				if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
					letter = true
				}
			}
		}
		if len(piece) >= 9 && letter {
			longTotal += len(piece)
		}
	}
	return longTotal <= 24
}

// userinfoShaped finds text that looks like a user name and password in front of a host (`name:password@host`), in any spelling: with or without a
// scheme or slashes, with a space in the name. An address that parses has been through splitTarget, which refuses one; this is for the text that
// does not parse as an address.
var userinfoShaped = regexp.MustCompile(`[^\s@/]+:[^\s@/]*@[^\s@/]+`)

// headerURL finds an address inside a header value (Referer, Origin, Location, a custom one).
var headerURL = regexp.MustCompile(`(?i)https?://[^\s"'<>,;]+`)

// safeHeaderValue writes a header value: every address in it goes through safeURL, the rule of the address box (every query value a placeholder, the
// fragment dropped, a user name or password refused), and the text around the addresses through safeText. typed says the value holds text outside any
// address that the save wrote as it was, with nothing to say it is safe.
func safeHeaderValue(value string, ph *placeholders) (out string, typed bool, err error) {
	var b strings.Builder
	at := 0
	text := func(t string) {
		if userinfoShaped.MatchString(t) {
			err = errors.New("a header value has a user name and password in front of a host (name:password@host), so nothing was saved")
		}
		written := safeText(t, ph)
		// Typed is what is left once the placeholders are taken out: a value that was replaced as a whole (an email address) holds nothing as typed.
		if strings.TrimSpace(envForm.ReplaceAllString(written, "")) != "" {
			typed = true
		}
		b.WriteString(written)
	}
	for _, m := range headerURL.FindAllStringIndex(value, -1) {
		text(value[at:m[0]])
		if err != nil {
			return "", false, err
		}
		u, _, _, uerr := splitTarget(value[m[0]:m[1]])
		if uerr != nil {
			return "", false, errors.New("an address in a header cannot be saved (" + uerr.Error() + "), so nothing was saved")
		}
		saved, uerr := safeURL(u, ph)
		if uerr != nil {
			return "", false, uerr
		}
		b.WriteString(saved)
		at = m[1]
	}
	text(value[at:])
	if err != nil {
		return "", false, err
	}
	return b.String(), typed, nil
}

// safeHeaders writes each header as "Name: value", in the order typed. The whole value of a header under a credential name (Authorization,
// Proxy-Authorization, Cookie, an API key or a token header) is a placeholder, scheme word included: the environment variable holds what the
// header should say ("Bearer ..."). In any other header an address in the value is written by the rule of the address box, and a token that looks
// like a credential, an email address or a card number is a placeholder. A value the save cannot classify is not written silently: the names of
// the headers whose values are written as typed (and are not structural, see structuralHeaders) are returned for the note. A name that is not a
// token or that looks like a credential stops the save.
func safeHeaders(headers []SendHeader, ph *placeholders) (written, typedNames []string, err error) {
	seen := map[string]bool{}
	for _, h := range headers {
		name := strings.TrimSpace(h.Name)
		if name == "" || len(name) > 200 || !headerName.MatchString(name) {
			return nil, nil, errors.New("a header name is not one a step can hold, so nothing was saved")
		}
		if looksSecret(name) || keyHoldsCredential(name) || stepEmail.MatchString(name) || len(cardRuns(name)) > 0 {
			return nil, nil, errors.New("a header name looks like a credential, so nothing was saved")
		}
		value := strings.TrimSpace(h.Value)
		switch {
		case value == "":
		case isSecretName(name):
			value = ph.next(name)
		default:
			v, typed, err := safeHeaderValue(value, ph)
			if err != nil {
				return nil, nil, err
			}
			value = v
			silent := structuralHeaders[strings.ToLower(name)] && structuralValue(strings.TrimSpace(h.Value))
			if typed && !silent && !seen[strings.ToLower(name)] {
				seen[strings.ToLower(name)] = true
				typedNames = append(typedNames, name)
			}
		}
		written = append(written, name+": "+value)
	}
	return written, typedNames, nil
}

// safeURL writes the address with every path segment that looks like a credential and every query value as a placeholder. The query
// values are all replaced, as the Network tab hides all of them; the fragment is not sent and is dropped.
func safeURL(u *url.URL, ph *placeholders) (string, error) {
	var b strings.Builder
	b.WriteString(strings.ToLower(u.Scheme) + "://" + u.Host)
	segs := strings.Split(u.EscapedPath(), "/")
	// A card number can be split by real slashes (`/4412/6082/6097/70/`), so the segments are searched as one text, and every segment a
	// card run touches is replaced.
	plains := make([]string, len(segs))
	starts := make([]int, len(segs))
	var joined strings.Builder
	for i, seg := range segs {
		plain, err := url.PathUnescape(seg)
		if err != nil {
			plain = seg
		}
		plains[i] = plain
		starts[i] = joined.Len()
		joined.WriteString(plain)
		joined.WriteByte('/')
	}
	spans := cardRuns(joined.String())
	touchesCard := func(i int) bool {
		a, z := starts[i], starts[i]+len(plains[i])
		for _, sp := range spans {
			if sp[0] < z && sp[1] > a {
				return true
			}
		}
		return false
	}
	for i, seg := range segs {
		if i == 0 && seg == "" {
			continue
		}
		b.WriteByte('/')
		plain := plains[i]
		if looksSecret(plain) || stepEmail.MatchString(plain) || touchesCard(i) {
			b.WriteString(ph.next(fmt.Sprintf("path_%d", i)))
		} else {
			b.WriteString(seg)
		}
	}
	if u.RawQuery != "" {
		b.WriteByte('?')
		for i, pair := range strings.Split(u.RawQuery, "&") {
			if i > 0 {
				b.WriteByte('&')
			}
			name, value, hasValue := strings.Cut(pair, "=")
			plainName, err := url.QueryUnescape(name)
			if err != nil {
				plainName = name
			}
			if hasValue && (looksSecret(plainName) || stepEmail.MatchString(plainName) || len(cardRuns(plainName)) > 0) {
				return "", errors.New("a query name looks like a credential, so nothing was saved")
			}
			switch {
			case !hasValue && name == "":
			case !hasValue:
				// A bare component is a value with no name.
				b.WriteString(ph.next("query_" + fmt.Sprint(i+1)))
			case value == "":
				b.WriteString(name + "=")
			default:
				b.WriteString(name + "=" + ph.next(plainName))
			}
		}
	}
	return b.String(), nil
}

// safeBody writes the body with the values that look like credentials, are under a credential name, or are an email address as
// placeholders. JSON keeps its order and is written on one line (a step cannot hold a raw line break); a form keeps its pairs; any other
// text keeps its words and replaces the ones that look like a credential.
func safeBody(body string, ph *placeholders) (string, error) {
	if strings.TrimSpace(body) == "" {
		return "", nil
	}
	trimmed := strings.TrimSpace(body)
	if (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid([]byte(trimmed)) {
		var out bytes.Buffer
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		if err := copyJSON(dec, &out, "body", false, ph); err != nil {
			if errors.Is(err, errKeyLooksSecret) || errors.Is(err, errKeyTooLong) {
				return "", err
			}
			return "", errors.New("the JSON body could not be read, so nothing was saved")
		}
		return out.String(), nil
	}
	if !strings.ContainsAny(trimmed, " \n\t") && strings.Contains(trimmed, "=") {
		parts := strings.Split(trimmed, "&")
		for i, pair := range parts {
			name, value, hasValue := strings.Cut(pair, "=")
			if !hasValue || value == "" {
				continue
			}
			plainName, _ := url.QueryUnescape(name)
			plainValue, _ := url.QueryUnescape(value)
			if isSecretName(plainName) || looksSecret(plainValue) || stepEmail.MatchString(plainValue) || len(cardRuns(plainValue)) > 0 {
				parts[i] = name + "=" + ph.next(plainName)
			}
		}
		return strings.Join(parts, "&"), nil
	}
	return safeText(body, ph), nil
}

var (
	// <password type="x">value</password>: an element named for a credential, with or without attributes
	stepXMLElement = regexp.MustCompile(`<([A-Za-z_][A-Za-z0-9_.\-]*)(?:\s[^<>]*)?>([^<]+)</([A-Za-z_][A-Za-z0-9_.\-]*)>`)
	// Authorization: Bearer abc, as it may be pasted into a body: the scheme word stays, the credential goes
	stepAuthLine = regexp.MustCompile(`(?i)\b(?:proxy-)?authorization\s*[:=]\s*(?:(?:bearer|basic|token|digest|negotiate|ntlm|apikey|hmac)\s+)?([^\s"',;]+)`)
	// password: my secret phrase: a credential name, a colon and the rest of the line
	stepNameLine = regexp.MustCompile(`(?m)([A-Za-z0-9_.\-]+)[ \t]*:[ \t]+([^\n]+)$`)
)

// isAuthName is an Authorization name, whose scheme word is kept and whose credential is replaced by its own rule.
func isAuthName(n string) bool {
	n = strings.ToLower(n)
	return n == "authorization" || n == "proxy-authorization"
}

// safeText replaces, in free text, the value of a credential-named assignment (the whole rest of the line after `name:`), the credential
// in an Authorization line, the text of an element named for a credential, each email address, each card number and each token that
// looks like a credential.
func safeText(s string, ph *placeholders) string {
	type span struct {
		a, b int
		name string
	}
	var spans []span
	for _, m := range assignment.FindAllStringSubmatchIndex(s, -1) {
		if isSecretName(s[m[2]:m[3]]) && !isAuthName(s[m[2]:m[3]]) {
			spans = append(spans, span{m[4], m[5], s[m[2]:m[3]]})
		}
	}
	for _, m := range stepNameLine.FindAllStringSubmatchIndex(s, -1) {
		if isSecretName(s[m[2]:m[3]]) && !isAuthName(s[m[2]:m[3]]) {
			spans = append(spans, span{m[4], m[5], s[m[2]:m[3]]})
		}
	}
	for _, m := range stepAuthLine.FindAllStringSubmatchIndex(s, -1) {
		spans = append(spans, span{m[2], m[3], "authorization"})
	}
	for _, m := range stepXMLElement.FindAllStringSubmatchIndex(s, -1) {
		if s[m[2]:m[3]] == s[m[6]:m[7]] && isSecretName(s[m[2]:m[3]]) {
			spans = append(spans, span{m[4], m[5], s[m[2]:m[3]]})
		}
	}
	for _, m := range stepEmail.FindAllStringIndex(s, -1) {
		spans = append(spans, span{m[0], m[1], "email"})
	}
	for _, m := range cardRuns(s) {
		spans = append(spans, span{m[0], m[1], "card"})
	}
	for _, m := range bodyToken.FindAllStringIndex(s, -1) {
		if looksSecret(s[m[0]:m[1]]) {
			spans = append(spans, span{m[0], m[1], "token"})
		}
	}
	// Earliest first, the longer first on a tie; a span inside an earlier one is skipped.
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].a != spans[j].a {
			return spans[i].a < spans[j].a
		}
		return spans[i].b > spans[j].b
	})
	var b strings.Builder
	at := 0
	for _, sp := range spans {
		if sp.a < at {
			continue
		}
		b.WriteString(s[at:sp.a])
		b.WriteString(ph.next(sp.name))
		at = sp.b
	}
	b.WriteString(s[at:])
	return b.String()
}

var (
	hexRun            = regexp.MustCompile(`^[0-9A-Fa-f]{16,}$`)
	jwtShape          = regexp.MustCompile(`^eyJ[A-Za-z0-9_\-]{4,}\.[A-Za-z0-9_\-]{4,}\.`)
	paddedBase64      = regexp.MustCompile(`^[A-Za-z0-9+/_\-]{14,}={1,2}$`)
	errKeyLooksSecret = errors.New("an object key in the body looks like a credential, so nothing was saved")
	errKeyTooLong     = errors.New("an object key in the body is longer than " + strconv.Itoa(maxKeyBytes) + " bytes, too long to check for a credential, so nothing was saved")
)

// maxKeyBytes is the longest object key a step is saved with: the whole key is read for a credential, never a part of it.
const maxKeyBytes = 1024

var hexBounded = regexp.MustCompile(`(?:^|[^0-9A-Fa-f])([0-9A-Fa-f]{16,})(?:[^0-9A-Fa-f]|$)`)

// keyHoldsCredential says whether an object key is, or contains, a credential in a shape no ordinary key has: a run of 16 or more hex
// digits bounded by anything that is not a hex digit (`<hex>`, `password=<hex>`, `0x<hex>`, `x_<hex>`, `<hex>.pem`, ` <hex> `), a JWT, or
// padded base64, as the whole key, as a word of it, or after any of `= : ; , | /`. What is not refused: hex written in short groups
// (`9f86d081-884c7d65-...`: a UUID-like id is an ordinary key), unpadded base64 that is not hex, and a credential with no shape.
func keyHoldsCredential(name string) bool {
	for _, m := range hexBounded.FindAllStringSubmatch(name, -1) {
		if strings.ContainsAny(m[1], "abcdefABCDEF") { // digits only is an id or a card number, handled as a value
			return true
		}
	}
	candidates := []string{name, strings.TrimSpace(name)}
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '"' || r == '\'' }) {
		candidates = append(candidates, word)
		for i := 0; i < len(word); i++ {
			if strings.IndexByte("=:;,|/", word[i]) >= 0 && i+1 < len(word) {
				candidates = append(candidates, word[i+1:])
			}
		}
	}
	for _, c := range candidates {
		if strongSecretShape(c) {
			return true
		}
	}
	return false
}

// strongSecretShape says whether a name is a hex string of 16 or more digits, a JWT, or base64 with padding: shapes an ordinary key
// does not have, so a name of one of them is a value written where a name goes.
func strongSecretShape(name string) bool {
	return (hexRun.MatchString(name) && strings.ContainsAny(name, "abcdefABCDEF")) || jwtShape.MatchString(name) || paddedBase64.MatchString(name)
}

// copyJSON copies one JSON value, replacing a string or number that is under a credential name, a string that looks like a
// credential, and an email address. Keys are kept; they are names, not values.
func copyJSON(dec *json.Decoder, out *bytes.Buffer, key string, secret bool, ph *placeholders) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	enc := func(v any) string {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(v)
		return strings.TrimRight(b.String(), "\n")
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			out.WriteByte('{')
			first := true
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return err
				}
				name, _ := k.(string)
				if !first {
					out.WriteByte(',')
				}
				first = false
				if len(name) > maxKeyBytes {
					return errKeyTooLong
				}
				if keyHoldsCredential(name) {
					return errKeyLooksSecret // a name that is a hex string, a JWT or padded base64 is a value written as a name
				}
				if stepEmail.MatchString(name) || len(cardRuns(name)) > 0 {
					out.WriteString(enc(ph.next("key")) + ":") // a name that carries an address or a card number is a value too
				} else {
					out.WriteString(enc(name) + ":")
				}
				if err := copyJSON(dec, out, name, isSecretName(name), ph); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			out.WriteByte('}')
		case '[':
			out.WriteByte('[')
			first := true
			for dec.More() {
				if !first {
					out.WriteByte(',')
				}
				first = false
				if err := copyJSON(dec, out, key, secret, ph); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			out.WriteByte(']')
		}
	case string:
		if secret || looksSecret(t) || stepEmail.MatchString(t) || len(cardRuns(t)) > 0 {
			out.WriteString(enc(ph.next(key)))
		} else {
			out.WriteString(enc(t))
		}
	case json.Number:
		if secret || len(cardRuns(t.String())) > 0 {
			out.WriteString(enc(ph.next(key)))
		} else {
			out.WriteString(t.String())
		}
	case bool:
		out.WriteString(fmt.Sprint(t))
	case nil:
		out.WriteString("null")
	}
	return nil
}
