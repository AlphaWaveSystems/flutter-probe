package netredact

// The exported surface of the redactor. Studio and the other consumers call these; the rules themselves stay unexported in this package,
// so a consumer cannot reach one half of a rule.

// Header is one header as it is shown: the name, and the value unless the name is in a secret family.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Body is a body as it is shown. Kind is "empty", "text", "binary" (the size only), "large" (over 1 MB: the size only) or "limit"
// (the budget of the exchange was spent: the size only).
type Body struct {
	Kind      string `json:"kind"`
	Text      string `json:"text,omitempty"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Budget is the work allowance of one exchange: what its headers and bodies may cost in all. See NewBudget.
type Budget = netBudget

// NewBudget returns the allowance for one exchange.
func NewBudget() *Budget { return newNetBudget() }

// The bounds the display form applies, for a caller that names them in its own limits.
const (
	MaxMethod  = netMaxMethod
	MaxError   = netMaxError
	MaxHeaders = netMaxHeaders
	MaxURL     = netMaxURL
	// BodyShown is how many characters of a text body are shown.
	BodyShown = netBodyShown
	// NotShown is the value of a header that did not fit in the budget of its exchange.
	NotShown = netNotShown
)

// RedactHeaders returns the headers sorted by name, at most 100 of them, with the number that were not shown.
func RedactHeaders(h map[string]string) ([]Header, int) { return redactHeaders(h) }

// RedactHeadersBudget is RedactHeaders within the budget of one exchange.
func RedactHeadersBudget(h map[string]string, b *Budget) ([]Header, int) {
	return redactHeadersBudget(h, b)
}

// RedactBody makes a body fit to show. reported is the size the agent recorded, which can be larger than the text it kept.
func RedactBody(body string, reported int64, contentType string) Body {
	return redactBody(body, reported, contentType)
}

// RedactBodyBudget is RedactBody within the budget of one exchange.
func RedactBodyBudget(body string, reported int64, contentType string, b *Budget) Body {
	return redactBodyBudget(body, reported, contentType, b)
}

// RedactURL shows a URL without the user name and password, the fragment and every query value.
func RedactURL(raw string) string { return redactURL(raw) }

// RedactErrorText makes an error text from the app fit to show, cut to max characters.
func RedactErrorText(s string, max int) string { return redactErrorText(s, max) }

// RedactShapes replaces the credential shapes (a JWT, a long token, a card number) in s.
func RedactShapes(s string) string { return redactShapes(s) }

// ShortText is s with hidden characters dropped and cut to max characters.
func ShortText(s string, max int) string { return shortText(s, max) }

// HeaderValue returns the value of the header called name, compared without regard to case.
func HeaderValue(h map[string]string, name string) string { return headerValue(h, name) }

// HideLongNames hides an assignment or element whose name is long enough to be an attack on the reading.
func HideLongNames(s string) string { return hideLongNames(s) }

// IsSecretName says whether a header, query, form or JSON name is one whose value is never shown.
func IsSecretName(name string) bool { return isSecretName(name) }

// Luhn says whether a run of digits passes the card number check.
func Luhn(digits string) bool { return luhn(digits) }
