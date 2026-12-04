package parser

import (
	"fmt"
	"strings"
)

// tryStoreText reads `store text of <selector> as name` after the word store (FP-170): the text a widget shows goes into the variable. It consumes nothing and
// returns nil when the tokens are not this form (`store text as x` and every other store line parse as they always have). Once `text of` is read, a missing selector,
// "as" or name is an error, so the line is never cut short and the rest read as another step.
func (p *Parser) tryStoreText(line int) (Step, error) {
	saved := p.pos
	restore := func() (Step, error) { p.pos = saved; return nil, nil }
	if t := p.peek(); t.Type != TOKEN_IDENT || !strings.EqualFold(t.Literal, "text") {
		return restore()
	}
	p.advance()
	if p.peek().Type != TOKEN_OF {
		return restore()
	}
	p.advance()
	p.skipFillers()
	// An #id after `text of` is new in this form, so a line that goes wrong after it says so. Any other line that does not fit the form whole keeps the
	// reading it always had (store_webview_compat_test.go pins them).
	committed := p.peek().Type == TOKEN_ID
	fail := func(format string, args ...any) (Step, error) {
		if !committed {
			return restore()
		}
		return nil, fmt.Errorf("line %d: "+format, append([]any{line}, args...)...)
	}
	if t := p.peek(); t.Type == TOKEN_AS || t.Type == TOKEN_NEWLINE || t.Type == TOKEN_EOF {
		return restore()
	}
	sel := p.parseSelector()
	p.skipFillers()
	if p.peek().Type != TOKEN_AS {
		return fail("store text of ... needs \"as <name>\" for the variable")
	}
	p.advance()
	p.skipFillers()
	t := p.peek()
	if t.Type != TOKEN_IDENT && t.Type != TOKEN_STRING {
		return fail("store text of ... as ... needs a variable name")
	}
	name := p.advance().Literal
	if strings.TrimSpace(name) == "" {
		return fail("store text of ... as ... needs a variable name that is not empty")
	}
	if managedVariable(name) {
		return fail("%s is a variable another step manages (the clipboard, a response); store text of ... needs a name of its own", shownName(name))
	}
	if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_EOF {
		return fail("after \"as %s\" nothing may follow on a store text of ... line", shownName(name))
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbStoreText, Sel: &sel, Name: name, Line: line}, nil
}
