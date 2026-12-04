// Package netredact is the one redactor for recorded backend traffic: a header, a query value, a URL, an error text and a body of
// an HTTP exchange. Studio shows an exchange only after it passed through here, in Go, before it reaches the page, and the CLI, the
// recorder, the pact and contract checks and the MCP server redact an exchange with the same rules, so there is one list of
// credential words and one set of shapes, not several that drift. The package holds no state, writes nothing to disk or to a log, and
// sends nothing anywhere.
//
// It is layered on the redactor the recorder and the agent already share (internal/record): that one is run first on bodies, URLs and
// header names, and the rules here are added to it.
//
// The order is: hidden characters are dropped first (HiddenRune), so a name, a key or a token split by one is whole again; then the
// structure-aware rules (header names, query values, JSON keys, form keys); then the home-path and email scrub and the
// credential-shape redactor over every string that is shown; and the cut last.
package netredact
