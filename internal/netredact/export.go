package netredact

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/record"
)

// The recording form. A recording, the exchanges the MCP server reads back and the Pact file of `--contracts-out` hold an exchange in
// full, to be read by a tool, so they cannot use the display form's cuts (500 characters of a header value, 4,096 of a body, 100
// headers) and keep the shape of what was recorded: header names as they were, a map of headers, a body as one string. They apply the
// same rules, the same functions, in the same order, with three differences that change no decision about what is a secret:
//   - the mark is record.Placeholder ("<redacted>"), the spelling every recording, every Pact file and every document of the tools
//     already uses, so a file written by an earlier version and one written now read alike;
//   - JSON is written compact, not indented;
//   - a query value whose name is not a secret is kept (after its credential shapes, emails and home folders are scrubbed), because a
//     contract that lost `?page=2` would not be one. Studio shows none of the values.
//
// Nothing is weaker than the display form: whatever it hides, these hide, and the test that compares the two on one corpus fails when
// they differ in anything but those three.

// Placeholder is the mark of the recording form.
const Placeholder = record.Placeholder

// recording turns a text redacted in the display form into the recording form's spelling of the mark.
func recording(s string) string { return strings.ReplaceAll(s, redactedMark, Placeholder) }

// ExportURL is a URL for a recording: the user name, the password and the fragment are removed, the value of a query parameter named
// like a secret and any component with no name are replaced, and the path and the other values are scrubbed.
func ExportURL(raw string) string { return recording(redactURLKeeping(raw, true)) }

// ExportHeaders returns an independent copy of the headers with every value redacted by the rules of the display form: a name in a
// secret family loses its value, a header that holds a URL loses what its query carries, and any other value is read for credentials.
// The names are kept as they were. The result is never nil.
func ExportHeaders(h map[string]string) map[string]string {
	out := make(map[string]string, len(h))
	for n, v := range h {
		switch {
		case isSecretName(n):
			out[n] = Placeholder
		case urlHeaders[normalizeName(n)]:
			out[n] = ExportURL(v)
		default:
			out[n] = recording(redactHeaderValue(v, netRawHeaderValue))
		}
	}
	return out
}

// ExportBody is the body of an exchange as a recording keeps it: redacted by what it is (a form by name, JSON by key, markup by element
// and attribute, anything else by assignment and shape), up to the 64 KB the agent keeps. A body that is not text, or that is over
// 1 MB, is replaced by a note of its size, because there is nothing to read in it for a secret.
func ExportBody(body, contentType string) string {
	switch {
	case body == "":
		return ""
	case len(body) > netBodyMax:
		return "<body of " + strconv.Itoa(len(body)) + " bytes not recorded>"
	case binaryType(contentType) || looksBinary([]byte(body)):
		return "<binary body of " + strconv.Itoa(len(body)) + " bytes not recorded>"
	}
	text, _ := bodyText(body, contentType)
	return recording(compactJSON(text))
}

// ExportText is a text from the app or the tools that can carry a credential, such as an error message: every URL in it, then the
// rules of a body, bounded to 4,096 characters.
func ExportText(s string) string { return recording(redactErrorText(s, netRawError)) }

// ExportValue is a short value that was asserted exactly, such as a field of a contract: credential shapes, assignments and card numbers
// are replaced, and nothing else is changed (no whitespace, no email, no folder), because the value is compared with what a server
// sends.
func ExportValue(s string) string {
	s = strings.ReplaceAll(record.RedactBody(s), record.Placeholder, redactedMark)
	return recording(redactShapes(RedactCredentials(s)))
}

// compactJSON writes s without indentation when it is one complete JSON value, and returns it unchanged otherwise.
func compactJSON(s string) string {
	t := strings.TrimSpace(s)
	if t == "" || (t[0] != '{' && t[0] != '[') {
		return s
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(t)); err != nil {
		return s
	}
	return buf.String()
}

// ForRecorder is the redactor a recording of an exchange uses (see record.Options).
func ForRecorder() record.ExchangeRedactor {
	return record.ExchangeRedactor{URL: ExportURL, Headers: ExportHeaders, Body: ExportBody, Text: ExportText}
}
