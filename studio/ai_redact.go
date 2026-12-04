package main

import (
	"regexp"
	"strings"
)

// A text input as the widget dump names it. The capture groups keep the indentation and the widget type. It is a pattern on the
// class name, not a list of classes, so a field a newer Flutter adds, a subclass (a private _TextField or an app's own
// PasswordTextField) and the search and autocomplete inputs are covered: the framework's text-entry widgets are TextField,
// TextFormField, EditableText, the Cupertino fields (CupertinoTextField, CupertinoSearchTextField, CupertinoTextFormFieldRow),
// SearchBar and SearchAnchor, DropdownMenu and its form field, and Autocomplete and RawAutocomplete. A name that merely looks like
// one is covered too (it costs a line of "obscured" in the tree sent to the provider, never a leak). The test reads
// docs/compat/catalog.json and fails when a catalog widget with such a name is neither covered nor reviewed as not an input.
var editableWidgetLine = regexp.MustCompile(`^(\s*)(_?\w*(?:TextField|TextFormField|SearchField|SearchBar|SearchAnchor|EditableText|Autocomplete|DropdownMenu|InputDatePickerFormField|PasswordField|PinField|PinCode)\w*)\b`)

// obscuredMarker is what an agent writes on a dump line for a field whose text is hidden. The current agent writes no
// such marker, so the secret-field rule below is what applies today.
var obscuredMarker = regexp.MustCompile(`(?i)\bobscure(d|s|text)?\b`)

// secretFieldName matches a key that names a secret field (password, PIN, token and similar) as a whole word or word part.
var secretFieldName = regexp.MustCompile(`(?i)(^|[^a-z])(pass(word|code|wd)?|pin|secret|token|otp|cvv|api[_-]?key|credential)([^a-z]|$)`)

// redactTree prepares the device's widget tree for sending. An editable field that is obscured, or whose key names a
// secret, loses its key and is marked as obscured, and credential-looking text is redacted on every line. The dump holds
// widget types and keys, not the text typed into fields, so this never adds a value that was not there.
func redactTree(tree string) string {
	lines := strings.Split(tree, "\n")
	for i, line := range lines {
		if m := editableWidgetLine.FindStringSubmatch(line); m != nil && (obscuredMarker.MatchString(line) || secretFieldName.MatchString(line)) {
			line = m[1] + m[2] + "(key=[redacted], obscured)"
		}
		lines[i] = redactCredentials(line)
	}
	return strings.Join(lines, "\n")
}
