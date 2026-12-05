package parser

import (
	"github.com/alphawavesystems/flutter-probe/internal/l10n"
	"fmt"
	"strings"
	"unicode"
)

// Lexer tokenises a .probe source file.
type Lexer struct {
	src    []rune
	pos    int
	line   int
	col    int
	tokens []Token

	// indent stack for INDENT/DEDENT tracking
	indentStack []int
}

// NewLexer creates a lexer for the given source text.
func NewLexer(src string) *Lexer {
	return &Lexer{
		src:         []rune(src),
		line:        1,
		col:         1,
		indentStack: []int{0},
	}
}

// Tokenize runs the full lexer and returns all tokens.
func (l *Lexer) Tokenize() ([]Token, error) {
	for l.pos < len(l.src) {
		if err := l.nextLine(); err != nil {
			return nil, err
		}
	}
	// Close any open indents
	for len(l.indentStack) > 1 {
		l.indentStack = l.indentStack[:len(l.indentStack)-1]
		l.emit(TOKEN_DEDENT, "<DEDENT>")
	}
	l.emit(TOKEN_EOF, "")
	return l.tokens, nil
}

func (l *Lexer) nextLine() error {
	// Measure indentation at line start
	indent := 0
	for l.pos < len(l.src) && (l.src[l.pos] == ' ' || l.src[l.pos] == '\t') {
		if l.src[l.pos] == '\t' {
			indent += 4
		} else {
			indent++
		}
		l.pos++
		l.col++
	}

	// Blank line or comment-only line — skip
	if l.pos >= len(l.src) {
		return nil
	}
	if l.src[l.pos] == '\n' || l.src[l.pos] == '\r' {
		l.consumeNewline()
		return nil
	}
	if l.src[l.pos] == '#' {
		l.skipToEOL()
		return nil
	}

	// Emit INDENT / DEDENT
	cur := l.indentStack[len(l.indentStack)-1]
	if indent > cur {
		l.indentStack = append(l.indentStack, indent)
		l.emit(TOKEN_INDENT, "<INDENT>")
	} else {
		for indent < cur && len(l.indentStack) > 1 {
			l.indentStack = l.indentStack[:len(l.indentStack)-1]
			cur = l.indentStack[len(l.indentStack)-1]
			l.emit(TOKEN_DEDENT, "<DEDENT>")
		}
	}

	// Lex tokens on this line
	for l.pos < len(l.src) && l.src[l.pos] != '\n' && l.src[l.pos] != '\r' {
		ch := l.src[l.pos]

		switch {
		case ch == '#':
			// #id selector if immediately followed by letter/underscore; otherwise inline comment
			if l.pos+1 < len(l.src) && (unicode.IsLetter(l.src[l.pos+1]) || l.src[l.pos+1] == '_' || l.atEnvRef(l.pos+1)) {
				l.lexIDSelector()
			} else {
				l.skipToEOL()
			}
		case ch == '"':
			if err := l.lexString(); err != nil {
				return err
			}
		case ch == '<':
			// lexBarePlaceholder has no success path — an unquoted '<' is
			// always a parse error (see its doc comment) — so there's
			// nothing to fall through to here.
			return l.lexBarePlaceholder()
		case ch == ':':
			l.emit(TOKEN_COLON, ":")
			l.pos++
			l.col++
		case ch == '(' || ch == ')' || ch == ',' || ch == '-' || ch == '%':
			l.emit(TOKEN_IDENT, string(ch))
			l.pos++
			l.col++
		case unicode.IsDigit(ch):
			l.lexNumber()
		case ch == ' ' || ch == '\t':
			l.pos++
			l.col++
		case ch == '\'':
			// handle don't
			l.lexIdent()
		case ch == '@':
			// @tag — include the @ prefix so the parser can recognize it
			l.lexTag()
		default:
			if ch == 'l' && l.atL10nString() {
				if err := l.lexL10nString(); err != nil {
					return err
				}
			} else if unicode.IsLetter(ch) || ch == '_' {
				l.lexIdent()
			} else {
				l.pos++
				l.col++
			}
		}
	}

	l.emit(TOKEN_NEWLINE, "\n")
	l.consumeNewline()
	return nil
}

// lexBarePlaceholder handles an unquoted '<' encountered outside a string
// literal. PT-02(b): angle brackets have no meaning anywhere in ProbeScript
// grammar except as a placeholder marker (<email>, <random.uuid>, etc.), and
// that marker only survives lexing when quoted (type "<email>") — the
// resolver substitutes placeholders found inside string literals. An
// unquoted <email> previously had both angle brackets silently dropped
// character-by-character here, leaving the bare identifier "email" to be
// typed/matched as ordinary literal text with no indication anything was
// wrong. This is now a parse error pointing the author at the fix.
func (l *Lexer) lexBarePlaceholder() error {
	startCol := l.col
	start := l.pos
	l.pos++ // skip '<'
	l.col++
	for l.pos < len(l.src) && l.src[l.pos] != '>' && l.src[l.pos] != '\n' {
		l.pos++
		l.col++
	}
	if l.pos >= len(l.src) || l.src[l.pos] == '\n' {
		// No matching '>' on this line — not placeholder-shaped, just a
		// stray character with no meaning in this grammar.
		return fmt.Errorf("line %d: unexpected character '<' at col %d", l.line, startCol)
	}
	name := string(l.src[start+1 : l.pos])
	return fmt.Errorf(
		"line %d: unquoted placeholder <%s> at col %d — placeholders must be quoted to be substituted (write \"<%s>\" instead of <%s>); an unquoted placeholder is silently typed/matched as literal text",
		l.line, name, startCol, name, name)
}

// atL10nString reports whether the input continues with `l10n "`: the word l10n,
// blanks, and an opening quote. Anything else (an ident like l10nKey, or l10n
// alone) is an ordinary word.
func (l *Lexer) atL10nString() bool {
	const w = "l10n"
	for i, r := range w {
		if l.pos+i >= len(l.src) || l.src[l.pos+i] != r {
			return false
		}
	}
	p := l.pos + len(w)
	if p >= len(l.src) || (l.src[p] != ' ' && l.src[p] != '\t') {
		return false
	}
	for p < len(l.src) && (l.src[p] == ' ' || l.src[p] == '\t') {
		p++
	}
	return p < len(l.src) && l.src[p] == '"'
}

// lexL10nString lexes `l10n "key"` as one STRING token whose text is the
// l10n marker for key; the executor swaps it for the ARB text at run time.
func (l *Lexer) lexL10nString() error {
	l.pos += len("l10n")
	l.col += len("l10n")
	for l.src[l.pos] == ' ' || l.src[l.pos] == '\t' {
		l.pos++
		l.col++
	}
	if err := l.lexString(); err != nil {
		return err
	}
	last := &l.tokens[len(l.tokens)-1]
	if strings.TrimSpace(last.Literal) == "" {
		return fmt.Errorf("line %d: l10n needs a key: l10n \"saveButton\"", l.line)
	}
	last.Literal = l10n.Marker(last.Literal)
	return nil
}

func (l *Lexer) lexString() error {
	start := l.pos
	startCol := l.col
	l.pos++ // skip opening "
	l.col++
	var buf strings.Builder
	for l.pos < len(l.src) && l.src[l.pos] != '"' {
		if l.src[l.pos] == '\n' {
			return fmt.Errorf("line %d: unterminated string", l.line)
		}
		if l.src[l.pos] == '\\' && l.pos+1 < len(l.src) {
			l.pos++
			l.col++
			switch l.src[l.pos] {
			case '"':
				buf.WriteRune('"')
			case 'n':
				buf.WriteRune('\n')
			case 't':
				buf.WriteRune('\t')
			default:
				buf.WriteRune(l.src[l.pos])
			}
		} else {
			buf.WriteRune(l.src[l.pos])
		}
		l.pos++
		l.col++
	}
	if l.pos >= len(l.src) {
		return fmt.Errorf("line %d: unterminated string starting at col %d", l.line, startCol)
	}
	l.pos++ // skip closing "
	l.col++
	_ = start
	tok := Token{Type: TOKEN_STRING, Literal: buf.String(), Line: l.line, Col: startCol}
	l.tokens = append(l.tokens, tok)
	return nil
}

func (l *Lexer) lexNumber() {
	start := l.pos
	startCol := l.col
	for l.pos < len(l.src) && unicode.IsDigit(l.src[l.pos]) {
		l.pos++
		l.col++
	}

	// Check for decimal point → float
	isFloat := false
	if l.pos < len(l.src) && l.src[l.pos] == '.' && l.pos+1 < len(l.src) && unicode.IsDigit(l.src[l.pos+1]) {
		isFloat = true
		l.pos++ // consume '.'
		l.col++
		for l.pos < len(l.src) && unicode.IsDigit(l.src[l.pos]) {
			l.pos++
			l.col++
		}
	}

	raw := string(l.src[start:l.pos])

	if isFloat {
		l.tokens = append(l.tokens, Token{Type: TOKEN_FLOAT, Literal: raw, Line: l.line, Col: startCol})
		return
	}

	// Check ordinal suffix: 1st 2nd 3rd 4th
	if l.pos < len(l.src) {
		suffix := ""
		p := l.pos
		for p < len(l.src) && unicode.IsLetter(l.src[p]) {
			suffix += string(l.src[p])
			p++
		}
		if suffix == "st" || suffix == "nd" || suffix == "rd" || suffix == "th" {
			l.pos = p
			l.col += len(suffix)
			l.tokens = append(l.tokens, Token{Type: TOKEN_ORDINAL, Literal: raw + suffix, Line: l.line, Col: startCol})
			return
		}
	}

	l.tokens = append(l.tokens, Token{Type: TOKEN_INT, Literal: raw, Line: l.line, Col: startCol})
}

func (l *Lexer) lexIdent() {
	start := l.pos
	startCol := l.col

	// #id selector
	if l.src[l.pos] == '#' {
		l.pos++
		l.col++
		idStart := l.pos
		l.scanName(true)
		raw := "#" + string(l.src[idStart:l.pos])
		l.tokens = append(l.tokens, Token{Type: TOKEN_ID, Literal: raw, Line: l.line, Col: startCol})
		return
	}

	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '_' || ch == '\'' {
			l.pos++
			l.col++
		} else if ch == '-' && l.pos+1 < len(l.src) &&
			(unicode.IsLetter(l.src[l.pos+1]) || unicode.IsDigit(l.src[l.pos+1])) {
			// PT-24: a word-internal hyphen (e.g. "looking-for") stays part
			// of the identifier rather than splitting into its own token —
			// otherwise a hyphenated recipe name tokenizes differently at
			// the call site (bare words rejoined with spaces around the
			// hyphen) than at its quoted-string definition site (hyphen
			// preserved as-is), and the two never match. A standalone "-"
			// (e.g. the negative sign in `set location -33.8, 151.2`) is
			// unaffected: it's only ever reached here when it directly
			// follows another identifier character, never at the start of
			// a token — a leading "-" is lexed separately (see the
			// '-' case in nextToken), on its own.
			l.pos++
			l.col++
		} else {
			break
		}
	}

	raw := string(l.src[start:l.pos])
	lower := strings.ToLower(raw)

	// FP-260: NAME="text" or NAME=3, with nothing between the name, the = and the value, is a named argument of a recipe call. The = is not kept;
	// the value is lexed next as the string or number it is. Anything else with an = in it is read as before (the = is skipped).
	if isArgName(raw) && l.pos+1 < len(l.src) && l.src[l.pos] == '=' && (l.src[l.pos+1] == '"' || unicode.IsDigit(l.src[l.pos+1])) {
		l.pos++
		l.col++
		l.tokens = append(l.tokens, Token{Type: TOKEN_ARGNAME, Literal: raw, Line: l.line, Col: startCol})
		return
	}

	// Multi-word compound checks (peek ahead for space + next word)
	compound := l.tryCompound(lower)
	if compound != TOKEN_EOF {
		// consumed extra words in tryCompound — use the full span as literal
		full := strings.ToLower(string(l.src[start:l.pos]))
		l.tokens = append(l.tokens, Token{Type: compound, Literal: full, Line: l.line, Col: startCol})
		return
	}

	if tt, ok := keywords[lower]; ok {
		l.tokens = append(l.tokens, Token{Type: tt, Literal: raw, Line: l.line, Col: startCol})
	} else {
		l.tokens = append(l.tokens, Token{Type: TOKEN_IDENT, Literal: raw, Line: l.line, Col: startCol})
	}
}

// lexTag lexes a @tag token (e.g. @smoke, @critical, @ui).
func (l *Lexer) lexTag() {
	startCol := l.col
	start := l.pos
	l.pos++ // skip @
	l.col++
	l.scanName(false)
	raw := string(l.src[start:l.pos]) // includes @
	l.tokens = append(l.tokens, Token{Type: TOKEN_IDENT, Literal: raw, Line: l.line, Col: startCol})
}

// tryCompound peeks for multi-word keywords like "don't see", "go back", "long press", "double tap".
func (l *Lexer) tryCompound(first string) TokenType {
	type compound struct {
		words []string
		tt    TokenType
	}
	// We check from current position (after first word was consumed).
	compounds := []compound{
		{[]string{"don't", "see"}, TOKEN_DONT_SEE},
		// FP-13: "dont see" (no apostrophe) is an alias — it's what people type
		// when the apostrophe is awkward, and without it the line fell through
		// to an "unknown recipe call" error.
		{[]string{"dont", "see"}, TOKEN_DONT_SEE},
		{[]string{"go", "back"}, TOKEN_GO_BACK},
		{[]string{"press", "enter"}, TOKEN_PRESS_ENTER},
		{[]string{"long", "press"}, TOKEN_LONG_PRESS},
		{[]string{"double", "tap"}, TOKEN_DOUBLE_TAP},
		{[]string{"before", "all", "tests"}, TOKEN_LIFECYCLE},
		{[]string{"after", "all", "tests"}, TOKEN_LIFECYCLE},
		{[]string{"before", "all"}, TOKEN_LIFECYCLE},
		{[]string{"after", "all"}, TOKEN_LIFECYCLE},
		{[]string{"before", "each", "test"}, TOKEN_LIFECYCLE},
		{[]string{"after", "each", "test"}, TOKEN_LIFECYCLE},
		// "before each" / "after each" without "test" are what the docs show; the
		// parser used to accept them and silently drop the hook body.
		{[]string{"before", "each"}, TOKEN_LIFECYCLE},
		{[]string{"after", "each"}, TOKEN_LIFECYCLE},
		{[]string{"on", "failure"}, TOKEN_LIFECYCLE},
		{[]string{"with", "examples"}, TOKEN_EXAMPLES},
		{[]string{"go", "back"}, TOKEN_GO_BACK},
		{[]string{"clear", "app", "data"}, TOKEN_CLEAR_DATA},
		{[]string{"grant", "all", "permissions"}, TOKEN_GRANT},
		{[]string{"revoke", "all", "permissions"}, TOKEN_REVOKE},
		{[]string{"unset", "all", "permissions"}, TOKEN_UNSET},
		{[]string{"unset", "permission"}, TOKEN_UNSET},
		{[]string{"allow", "permission"}, TOKEN_ALLOW},
		{[]string{"deny", "permission"}, TOKEN_DENY},
		{[]string{"set", "location"}, TOKEN_SET_LOCATION},
		{[]string{"set", "language"}, TOKEN_SET_LANGUAGE},
		{[]string{"set", "appearance"}, TOKEN_SET_APPEARANCE},
		{[]string{"set", "airplane", "mode"}, TOKEN_SET_AIRPLANE},
		{[]string{"set", "dark", "mode"}, TOKEN_SET_DARK_MODE},
		{[]string{"set", "orientation"}, TOKEN_SET_ORIENTATION},
		{[]string{"set", "font", "scale"}, TOKEN_SET_FONT_SCALE},
		{[]string{"toggle", "appearance"}, TOKEN_TOGGLE_APPEARANCE},
		{[]string{"toggle", "airplane", "mode"}, TOKEN_TOGGLE_AIRPLANE},
		{[]string{"start", "recording"}, TOKEN_START_RECORDING},
		{[]string{"stop", "recording"}, TOKEN_STOP_RECORDING},
		{[]string{"verify", "external", "browser"}, TOKEN_VERIFY_BROWSER},
		{[]string{"add", "media"}, TOKEN_ADD_MEDIA},
	}

	for _, c := range compounds {
		if c.words[0] != first {
			continue
		}
		// Try to match remaining words
		saved := l.pos
		savedCol := l.col
		matched := true
		for i := 1; i < len(c.words); i++ {
			// skip spaces
			for l.pos < len(l.src) && l.src[l.pos] == ' ' {
				l.pos++
				l.col++
			}
			wStart := l.pos
			for l.pos < len(l.src) && (unicode.IsLetter(l.src[l.pos]) || l.src[l.pos] == '\'') {
				l.pos++
				l.col++
			}
			word := strings.ToLower(string(l.src[wStart:l.pos]))
			if word != c.words[i] {
				matched = false
				break
			}
		}
		if matched {
			return c.tt
		}
		// restore
		l.pos = saved
		l.col = savedCol
	}
	return TOKEN_EOF
}

func (l *Lexer) skipToEOL() {
	for l.pos < len(l.src) && l.src[l.pos] != '\n' && l.src[l.pos] != '\r' {
		l.pos++
		l.col++
	}
}

func (l *Lexer) consumeNewline() {
	if l.pos < len(l.src) && l.src[l.pos] == '\r' {
		l.pos++
	}
	if l.pos < len(l.src) && l.src[l.pos] == '\n' {
		l.pos++
	}
	l.line++
	l.col = 1
}

// scanName advances over the name of an #id (ids true) or @tag. A name is letters, digits and
// "_", and may also hold "-" (both) and "." and ":" (ids only) between name characters, so
// #submit-btn, #user.name, #screen:login and @pull-request are one token. A joiner counts only
// when a name character follows it, so a trailing "." ":" or "-" stays punctuation.
func (l *Lexer) scanName(ids bool) {
	isName := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ids {
			// FP-241: an #id may hold ${NAME} (#${ROW_ID}, #card_${N}); the value is put in at run time like in a quoted text.
			if n := l.envRefLen(l.pos); n > 0 {
				l.pos += n
				l.col += n
				continue
			}
		}
		switch {
		case isName(ch):
		case (ch == '-' || (ids && (ch == '.' || ch == ':'))) && l.pos+1 < len(l.src) && (isName(l.src[l.pos+1]) || (ids && l.atEnvRef(l.pos+1))):
		default:
			return
		}
		l.pos++
		l.col++
	}
}

// envRefLen is the length of the ${NAME} (or ${NAME:-default}) that starts at pos, or 0 when none does. The name holds no space, quote or line break.
func (l *Lexer) envRefLen(pos int) int {
	if pos+2 >= len(l.src) || l.src[pos] != '$' || l.src[pos+1] != '{' {
		return 0
	}
	for i := pos + 2; i < len(l.src); i++ {
		switch r := l.src[i]; {
		case r == '}':
			if i == pos+2 {
				return 0
			}
			return i - pos + 1
		case r == ' ' || r == '\t' || r == '"' || r == '\n' || r == '\r' || r == '{' || r == '#':
			return 0
		}
	}
	return 0
}

// atEnvRef reports whether a ${NAME} starts at pos.
func (l *Lexer) atEnvRef(pos int) bool { return l.envRefLen(pos) > 0 }

func (l *Lexer) lexIDSelector() {
	startCol := l.col
	l.pos++ // skip #
	l.col++
	idStart := l.pos
	l.scanName(true)
	raw := "#" + string(l.src[idStart:l.pos])
	l.tokens = append(l.tokens, Token{Type: TOKEN_ID, Literal: raw, Line: l.line, Col: startCol})
}

func (l *Lexer) emit(tt TokenType, lit string) {
	l.tokens = append(l.tokens, Token{Type: tt, Literal: lit, Line: l.line, Col: l.col})
}

// isArgName says whether a word can name a recipe argument: a letter or underscore, then letters, digits and underscores (so USER, user_name, token2).
func isArgName(w string) bool {
	if w == "" {
		return false
	}
	for i, r := range w {
		if r == '_' || (r < unicode.MaxASCII && unicode.IsLetter(r)) || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}
