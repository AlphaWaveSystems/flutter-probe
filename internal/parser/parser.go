package parser

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Parser converts a token stream into a Program AST.
type Parser struct {
	tokens []Token
	pos    int
}

// NewParser creates a Parser from a token slice.
func NewParser(tokens []Token) *Parser {
	return &Parser{tokens: tokens}
}

// ParseFile is the top-level entry: lex + parse a .probe source string.
func ParseFile(src string) (*Program, error) {
	l := NewLexer(src)
	tokens, err := l.Tokenize()
	if err != nil {
		return nil, err
	}
	return NewParser(tokens).Parse()
}

// Parse produces the AST.
func (p *Parser) Parse() (*Program, error) {
	prog := &Program{}
	for !p.atEOF() {
		p.skipNewlines()
		if p.atEOF() {
			break
		}
		tok := p.peek()
		switch tok.Type {
		case TOKEN_USE:
			u, err := p.parseUse()
			if err != nil {
				return nil, err
			}
			prog.Uses = append(prog.Uses, u)
		case TOKEN_RECIPE:
			r, err := p.parseRecipe()
			if err != nil {
				return nil, err
			}
			prog.Recipes = append(prog.Recipes, r)
		case TOKEN_TEST:
			t, err := p.parseTest()
			if err != nil {
				return nil, err
			}
			prog.Tests = append(prog.Tests, t)
		case TOKEN_COMPOSITE:
			ct, err := p.parseCompositeTest()
			if err != nil {
				return nil, err
			}
			prog.CompositeTests = append(prog.CompositeTests, ct)
		case TOKEN_BEFORE, TOKEN_AFTER, TOKEN_ON:
			h, err := p.parseHook()
			if err != nil {
				return nil, err
			}
			prog.Hooks = append(prog.Hooks, h)
		case TOKEN_LIFECYCLE:
			h, err := p.parseHookFromLifecycle()
			if err != nil {
				return nil, err
			}
			prog.Hooks = append(prog.Hooks, h)
		default:
			p.advance() // skip unexpected tokens at top level
		}
	}
	return prog, nil
}

// ---- Top-level parsers ----

func (p *Parser) parseUse() (UseStmt, error) {
	line := p.peek().Line
	p.expect(TOKEN_USE)
	path := p.expectString("file path after 'use'")
	p.consumeNewline()
	return UseStmt{Path: path, Line: line}, nil
}

func (p *Parser) parseRecipe() (RecipeDef, error) {
	line := p.peek().Line
	p.expect(TOKEN_RECIPE)
	name := p.expectString("recipe name")
	var params []string
	// optional (param, param)
	if p.peekLiteral("(") {
		p.advance() // (
		for !p.peekLiteral(")") && !p.atEOF() {
			tok := p.advance()
			if tok.Literal == "," {
				continue
			}
			if tok.Type == TOKEN_IDENT || tok.Type == TOKEN_STRING {
				params = append(params, tok.Literal)
			}
		}
		p.advance() // )
	}
	p.consumeNewline()
	body, err := p.parseBody()
	if err != nil {
		return RecipeDef{}, err
	}
	return RecipeDef{Name: name, Params: params, Body: body, Line: line}, nil
}

func (p *Parser) parseTest() (TestDef, error) {
	line := p.peek().Line
	p.expect(TOKEN_TEST)
	name := p.expectString("test name")
	// optional @tag (may appear on same line or next indented line)
	var tags []string
	for p.peek().Type == TOKEN_IDENT && strings.HasPrefix(p.peek().Literal, "@") {
		tags = append(tags, strings.TrimPrefix(p.advance().Literal, "@"))
	}
	// Tags on the next line: peek past newline/indent to check for @tags.
	// If found, we consume INDENT here and parse body steps inline (since
	// tags and body share the same indent level — only one INDENT token).
	indentConsumed := false
	if len(tags) == 0 {
		saved := p.pos
		p.consumeNewline()
		if p.peek().Type == TOKEN_INDENT {
			p.advance() // consume INDENT
			for p.peek().Type == TOKEN_IDENT && strings.HasPrefix(p.peek().Literal, "@") {
				tags = append(tags, strings.TrimPrefix(p.advance().Literal, "@"))
			}
			if len(tags) == 0 {
				// No tags found after indent — rewind.
				p.pos = saved
				p.consumeNewline()
			} else {
				indentConsumed = true
			}
		} else {
			p.pos = saved
			p.consumeNewline()
		}
	} else {
		p.consumeNewline()
	}

	var body []Step
	var err error
	if indentConsumed {
		// INDENT was already consumed for tag scanning — parse steps directly until DEDENT.
		for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
			p.skipNewlines()
			if p.peek().Type == TOKEN_DEDENT || p.atEOF() {
				break
			}
			step, stepErr := p.parseStep()
			if stepErr != nil {
				return TestDef{}, stepErr
			}
			if step != nil {
				body = append(body, step)
			}
		}
		if p.peek().Type == TOKEN_DEDENT {
			p.advance() // consume DEDENT
		}
	} else {
		body, err = p.parseBody()
		if err != nil {
			return TestDef{}, err
		}
	}
	// "with examples:"
	var examples *ExamplesBlock
	if p.peek().Type == TOKEN_EXAMPLES || p.peekSeq(TOKEN_WITH, TOKEN_EXAMPLES) {
		statementLine := p.peek().Line
		if p.peek().Type == TOKEN_WITH {
			p.advance()
		}
		p.advance() // examples
		p.skipIf(TOKEN_COLON)

		// Check for "from" keyword → external CSV file
		if p.peek().Type == TOKEN_FROM || (p.peek().Type == TOKEN_IDENT && strings.ToLower(p.peek().Literal) == "from") {
			p.advance() // from
			p.skipFillers()
			source := ""
			if p.peek().Type == TOKEN_STRING {
				source = p.advance().Literal
			}
			p.consumeNewline()
			// The line of the with examples statement itself, not the line after it.
			examples = &ExamplesBlock{Source: source, Line: statementLine}
		} else {
			p.consumeNewline()
			ex, err := p.parseExamples()
			if err != nil {
				return TestDef{}, err
			}
			examples = ex
		}
	}
	return TestDef{Name: name, Tags: tags, Body: body, Examples: examples, Line: line}, nil
}

func (p *Parser) parseHook() (HookDef, error) {
	line := p.peek().Line
	tok := p.advance()
	var kind HookKind
	switch tok.Type {
	case TOKEN_BEFORE:
		p.skipFillers()
		// Check if next token is "all" to distinguish before all vs before each
		if p.peek().Type == TOKEN_ALL || (p.peek().Type == TOKEN_IDENT && strings.ToLower(p.peek().Literal) == "all") {
			p.advance()
			p.skipFillers()
			kind = HookBeforeAll
		} else {
			kind = HookBeforeEach
		}
	case TOKEN_AFTER:
		p.skipFillers()
		if p.peek().Type == TOKEN_ALL || (p.peek().Type == TOKEN_IDENT && strings.ToLower(p.peek().Literal) == "all") {
			p.advance()
			p.skipFillers()
			kind = HookAfterAll
		} else {
			kind = HookAfterEach
		}
	case TOKEN_ON:
		// on failure
		p.skipFillers()
		kind = HookOnFailure
	}
	p.consumeNewline()
	body, err := p.parseBody()
	if err != nil {
		return HookDef{}, err
	}
	return HookDef{Kind: kind, Body: body, Line: line}, nil
}

func (p *Parser) parseHookFromLifecycle() (HookDef, error) {
	line := p.peek().Line
	tok := p.advance() // TOKEN_LIFECYCLE
	lower := strings.ToLower(tok.Literal)
	var kind HookKind
	switch {
	case strings.Contains(lower, "before") && strings.Contains(lower, "all"):
		kind = HookBeforeAll
	case strings.Contains(lower, "after") && strings.Contains(lower, "all"):
		kind = HookAfterAll
	case strings.Contains(lower, "before"):
		kind = HookBeforeEach
	case strings.Contains(lower, "after"):
		kind = HookAfterEach
	default:
		kind = HookOnFailure
	}
	// "before all test" and "after all test" (singular) are refused. The lexer reads "before all" as one token, so the singular used to end the
	// hook with no body, and its indented steps then read as a test with no name. Any other word after a header is kept in Extra, and probe
	// lint warns about it; the header is otherwise read as it always was, so a file that parsed before still parses.
	if next := p.peek(); next.Type != TOKEN_STRING && strings.ToLower(next.Literal) == "test" && (kind == HookBeforeAll || kind == HookAfterAll) {
		return HookDef{}, fmt.Errorf("line %d: %q is not a hook: did you mean %q? Without the s, the line reads as a test with no name", line, lower+" test", lower+" tests")
	}
	extra, runsAsTest := p.headerWords()
	p.consumeNewline()
	body, err := p.parseBody()
	if err != nil {
		return HookDef{}, err
	}
	return HookDef{Kind: kind, Body: body, Line: line, Extra: extra, ExtraRunsAsTest: runsAsTest}, nil
}

// headerWords returns the words after a hook header on its line, without consuming them, and whether one of them is the keyword test. The
// parser reads the header as it always did: a test keyword starts a test with no name, and the other words are skipped. probe lint reports
// the words, and says which of the two happens to the steps under the header.
func (p *Parser) headerWords() ([]string, bool) {
	var words []string
	runsAsTest := false
	for i := p.pos; i < len(p.tokens) && p.tokens[i].Type != TOKEN_NEWLINE && p.tokens[i].Type != TOKEN_EOF; i++ {
		words = append(words, p.tokens[i].Literal)
		if p.tokens[i].Type == TOKEN_TEST {
			runsAsTest = true
		}
	}
	return words, runsAsTest
}

// ---- Body & step parsers ----

// parseBody reads an INDENT-delimited block of steps.
func (p *Parser) parseBody() ([]Step, error) {
	p.skipNewlines()
	if p.peek().Type != TOKEN_INDENT {
		return nil, nil // empty body
	}
	p.advance() // consume INDENT
	var steps []Step
	for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
		p.skipNewlines()
		if p.peek().Type == TOKEN_DEDENT || p.atEOF() {
			break
		}
		step, err := p.parseStep()
		if err != nil {
			return nil, err
		}
		if step != nil {
			steps = append(steps, step)
		}
	}
	if p.peek().Type == TOKEN_DEDENT {
		p.advance() // consume DEDENT
	}
	return steps, nil
}

func (p *Parser) parseStep() (Step, error) {
	p.skipFillers()
	line := p.peek().Line
	within, hasWithin := p.takeWithin()
	optional := p.takeOptionalOnWaitLine()
	step, err := p.parseStepInner()
	if err == nil && optional {
		switch w := step.(type) {
		case WaitStep:
			w.Optional = true
			step = w
		case HTTPStep:
			w.Optional = true
			step = w
		}
	}
	if err != nil || !hasWithin {
		return step, err
	}
	switch step.(type) {
	case ActionStep, AssertStep, AssertNoDefectsStep, WaitStep, SystemDialogStep, HTTPStep, PerfStep:
		return TimedStep{Inner: step, Within: within, Line: line}, nil
	}
	return nil, fmt.Errorf("line %d: \"within ...\" is not supported on this kind of step (use it on tap, type, see, wait, system dialog and response steps)", line)
}

// takeOptionalOnWaitLine removes a trailing `optional` from a `wait ...` or `see response ...` line and reports it (FP-180).
// Those forms skip the words they do not know, so the modifier is taken off the line before they are parsed and set on the step afterwards.
func (p *Parser) takeOptionalOnWaitLine() bool {
	first := p.peek()
	if first.Type == TOKEN_STRING {
		return false
	}
	isWait := strings.EqualFold(first.Literal, "wait")
	isSeeResp := strings.EqualFold(first.Literal, "see") && p.peekAt(1).Type != TOKEN_STRING && strings.EqualFold(p.peekAt(1).Literal, "response")
	if !isWait && !isSeeResp {
		return false
	}
	end := p.pos
	for end < len(p.tokens) && p.tokens[end].Type != TOKEN_NEWLINE && p.tokens[end].Type != TOKEN_EOF {
		end++
	}
	if end-p.pos < 2 || p.tokens[end-1].Type != TOKEN_OPTIONAL {
		return false
	}
	p.tokens = append(p.tokens[:end-1], p.tokens[end:]...)
	return true
}

// takeWithin removes a trailing `within N seconds|second|s|ms|milliseconds` from the
// current line and returns the duration.
func (p *Parser) takeWithin() (time.Duration, bool) {
	end := p.pos
	for end < len(p.tokens) {
		t := p.tokens[end].Type
		if t == TOKEN_NEWLINE || t == TOKEN_EOF || t == TOKEN_DEDENT || t == TOKEN_INDENT {
			break
		}
		end++
	}
	if end-p.pos < 4 { // at least one word of the step, then within N unit
		return 0, false
	}
	w, n, u := p.tokens[end-3], p.tokens[end-2], p.tokens[end-1]
	if w.Type == TOKEN_STRING || strings.ToLower(w.Literal) != "within" || (n.Type != TOKEN_INT && n.Type != TOKEN_FLOAT) {
		return 0, false
	}
	val, err := strconv.ParseFloat(n.Literal, 64)
	if err != nil || val <= 0 {
		return 0, false
	}
	var unit time.Duration
	switch strings.ToLower(u.Literal) {
	case "seconds", "second", "s":
		unit = time.Second
	case "ms", "milliseconds", "millisecond":
		unit = time.Millisecond
	default:
		return 0, false
	}
	p.tokens = append(p.tokens[:end-3], p.tokens[end:]...)
	return time.Duration(val * float64(unit)), true
}

func (p *Parser) parseStepInner() (Step, error) {
	// Skip filler words at step start
	p.skipFillers()
	tok := p.peek()

	// FP-16: system-dialog steps are recognized by their trailing phrase
	// ("... in system dialog", "... into system field ...", "see system
	// dialog ...") before the generic verb handling, so a quoted label can
	// never be mistaken for a Flutter selector.
	if p.lineIsSystemDialog() {
		return p.parseSystemDialog()
	}

	// "start measuring "checkout"" / "stop measuring": performance windows
	if tok.Type != TOKEN_STRING && (strings.EqualFold(tok.Literal, "start") || strings.EqualFold(tok.Literal, "stop")) &&
		p.peekAt(1).Type != TOKEN_STRING && strings.EqualFold(p.peekAt(1).Literal, "measuring") {
		if strings.EqualFold(tok.Literal, "start") {
			return p.parsePerfStart()
		}
		p.advance()
		p.advance()
		p.consumeNewline()
		return PerfStep{Kind: PerfStop, Line: tok.Line}, nil
	}

	if p.eraseLine() {
		return p.parseErase()
	}

	switch tok.Type {
	case TOKEN_OPEN:
		// PT-23: "open" is also a legal first word of a user-defined recipe
		// name (e.g. a recipe literally named "open most recent post").
		// Only claim it for the built-in open verb when what follows
		// actually looks like "the app" or a link — the only two
		// documented forms — otherwise let it fall through to a recipe
		// call so the whole phrase is preserved as the call's name.
		if p.looksLikeOpenVerb() {
			return p.parseActionOpen()
		}
		return p.parseRecipeCall()
	case TOKEN_TAP:
		return p.parseActionTap()
	case TOKEN_TYPE:
		return p.parseActionType()
	case TOKEN_SEE:
		return p.parseAssertSee(false)
	case TOKEN_DONT_SEE:
		return p.parseAssertSee(true)
	case TOKEN_ASSERT:
		if p.assertValueLine() {
			return p.parseAssertValue()
		}
		return p.parseAssertNoDefects()
	case TOKEN_WAIT:
		return p.parseWait()
	case TOKEN_SWIPE:
		return p.parseActionSwipe()
	case TOKEN_SCROLL:
		return p.parseActionScroll()
	case TOKEN_GO_BACK:
		p.advance()
		p.consumeNewline()
		return ActionStep{Verb: VerbGoBack, Line: tok.Line}, nil
	case TOKEN_PRESS:
		if p.pressHomeLine() {
			p.advance() // press
			p.advance() // home
			p.consumeNewline()
			return ActionStep{Verb: VerbPressHome, Line: tok.Line}, nil
		}
		if p.pressKeyLine() {
			return p.parseActionPressKey()
		}
		if key, n := p.pressDeviceKeyLine(); n > 0 {
			p.advance() // press
			for i := 0; i < n; i++ {
				p.advance()
			}
			p.consumeNewline()
			return ActionStep{Verb: VerbPressDeviceKey, Name: key, Line: tok.Line}, nil
		}
		return p.parseRecipeCall()
	case TOKEN_PRESS_ENTER:
		p.advance()
		p.consumeNewline()
		return ActionStep{Verb: VerbPressEnter, Line: tok.Line}, nil
	case TOKEN_LONG_PRESS:
		return p.parseActionLongPress()
	case TOKEN_DOUBLE_TAP:
		return p.parseActionDoubleTap()
	case TOKEN_CLEAR:
		if (p.peekAt(1).Type != TOKEN_STRING && strings.EqualFold(p.peekAt(1).Literal, "recorded")) &&
			(strings.EqualFold(p.peekAt(2).Literal, "requests") || strings.EqualFold(p.peekAt(2).Literal, "request")) {
			p.advance()
			p.advance()
			p.advance()
			p.consumeNewline()
			return HTTPStep{Kind: HTTPClearRequests, Line: tok.Line}, nil
		}
		// FP-178: `clear keychain` resets only the keychain (iOS simulator); `clear app data` stays the full wipe.
		if p.peekAt(1).Type != TOKEN_STRING && strings.EqualFold(p.peekAt(1).Literal, "keychain") {
			p.advance()
			p.advance()
			p.consumeNewline()
			return ActionStep{Verb: VerbClearKeychain, Line: tok.Line}, nil
		}
		// FP-20: "clear" followed by a bare word (not a quoted text, #id or
		// ordinal) is a recipe whose name starts with "clear" (e.g. "clear
		// search"), the same collision "open" and "add" guard against.
		if p.clearTakesBareWord() {
			return p.parseRecipeCall()
		}
		return p.parseActionClear()
	case TOKEN_CLOSE:
		return p.parseActionClose()
	case TOKEN_DRAG:
		return p.parseActionDrag()
	case TOKEN_IF:
		return p.parseConditional()
	case TOKEN_REPEAT:
		return p.parseLoop()
	case TOKEN_RETRY:
		return p.parseRetry()
	case TOKEN_RUN:
		return p.parseDartBlock()
	case TOKEN_WHEN:
		return p.parseMockBlock()
	case TOKEN_TAKE:
		return p.parseActionTakeShot()
	case TOKEN_COMPARE:
		return p.parseActionCompareShot()
	case TOKEN_DUMP:
		return p.parseActionDumpTree()
	case TOKEN_SAVE:
		return p.parseActionSaveLogs()
	case TOKEN_PAUSE:
		p.advance()
		p.consumeNewline()
		return ActionStep{Verb: VerbPause, Line: tok.Line}, nil
	case TOKEN_LOG:
		return p.parseLog()
	case TOKEN_SHAKE:
		p.advance()
		p.consumeNewline()
		return ActionStep{Verb: VerbShake, Line: tok.Line}, nil
	case TOKEN_ROTATE:
		return p.parseActionRotate()
	case TOKEN_TOGGLE:
		return p.parseActionToggle()
	case TOKEN_RESTART:
		return p.parseActionRestart()
	case TOKEN_CLEAR_DATA:
		p.advance()
		appID := p.optionalAppID()
		p.consumeNewline()
		return ActionStep{Verb: VerbClearAppData, AppID: appID, Line: tok.Line}, nil
	case TOKEN_ALLOW:
		return p.parsePermissionAction(VerbAllowPermission)
	case TOKEN_DENY:
		return p.parsePermissionAction(VerbDenyPermission)
	case TOKEN_GRANT:
		return p.parseGrantRevokeAll(VerbGrantAllPerms)
	case TOKEN_REVOKE:
		return p.parseGrantRevokeAll(VerbRevokeAllPerms)
	case TOKEN_UNSET:
		return p.parseUnsetPermission()
	case TOKEN_KILL:
		return p.parseActionKill()
	case TOKEN_COPY:
		return p.parseActionCopy()
	case TOKEN_PASTE:
		return p.parseActionPaste()
	case TOKEN_SET_LOCATION:
		return p.parseActionSetLocation()
	case TOKEN_SET_LANGUAGE:
		return p.parseActionSetLanguage()
	case TOKEN_SET_APPEARANCE:
		return p.parseActionSetAppearance()
	case TOKEN_SET_AIRPLANE:
		return p.parseActionSetAirplaneMode()
	case TOKEN_SET_DARK_MODE:
		return p.parseActionSetDarkMode()
	case TOKEN_SET_ORIENTATION:
		return p.parseActionSetOrientation()
	case TOKEN_SET_FONT_SCALE:
		return p.parseActionSetFontScale()
	case TOKEN_TOGGLE_APPEARANCE:
		return p.parseActionBareDevice(VerbToggleAppearance)
	case TOKEN_TOGGLE_AIRPLANE:
		return p.parseActionBareDevice(VerbToggleAirplaneMode)
	case TOKEN_START_RECORDING:
		return p.parseActionStartRecording()
	case TOKEN_STOP_RECORDING:
		return p.parseActionBareDevice(VerbStopRecording)
	case TOKEN_TRAVEL:
		return p.parseTravel()
	case TOKEN_VERIFY_BROWSER:
		return p.parseActionVerifyBrowser()
	case TOKEN_CALL:
		return p.parseHTTPCall()
	case TOKEN_STORE:
		return p.parseStore()
	case TOKEN_BIOMETRIC:
		return p.parseBiometric()
	case TOKEN_ENROLL:
		return p.parseEnrollBiometric()
	case TOKEN_DELIVER:
		return p.parseDeliverSignal()
	case TOKEN_READ:
		return p.parseActionRead()
	case TOKEN_ADD_MEDIA:
		return p.parseActionAddMedia()
	case TOKEN_NEWLINE:
		p.advance()
		return nil, nil
	default:
		if p.backgroundLine() {
			return p.parseBackgroundApp()
		}
		if p.foregroundLine() {
			return p.parseForegroundApp()
		}
		if p.failLine() {
			return p.parseFail()
		}
		// Treat as potential recipe call
		return p.parseRecipeCall()
	}
}

// checkIfVisible checks for a trailing "if visible" / "if present" suffix before the newline.
// Returns true if the suffix was consumed.
func (p *Parser) checkIfVisible() bool {
	if p.peek().Type != TOKEN_IF {
		return false
	}
	saved := p.pos
	p.advance() // if
	lit := p.peek().Literal
	if lit == "visible" || lit == "present" {
		p.advance()
		return true
	}
	p.pos = saved // restore — this was a regular "if", not "if visible/present"
	return false
}

// checkOptional checks for a trailing "optional" suffix before the newline.
// Unlike "if visible" (a pre-check that skips the step entirely when the
// target isn't found), "optional" always attempts the step — it only
// changes what happens if that attempt fails: the error is logged as a
// warning and swallowed instead of failing the test.
func (p *Parser) checkOptional() bool {
	if p.peek().Type == TOKEN_OPTIONAL {
		p.advance()
		return true
	}
	return false
}

// checkWithAI checks for a trailing "with ai" suffix before the newline.
// Returns true if the suffix was consumed.
func (p *Parser) checkWithAI() bool {
	if p.peek().Type != TOKEN_WITH {
		return false
	}
	saved := p.pos
	p.advance() // with
	if p.peek().Literal == "ai" {
		p.advance()
		return true
	}
	p.pos = saved // restore — this was "with" used some other way
	return false
}

// looksLikeOpenVerb reports whether the tokens following "open" match one
// of the two documented forms — "open the app" / "open app", or "open link
// <url>" — without consuming anything. Anything else (including a bare
// selector) is left for parseRecipeCall to claim as a recipe name, since an
// undocumented "open <selector>" fallback would otherwise swallow any
// recipe whose name happens to start with "open" (PT-23).
func (p *Parser) looksLikeOpenVerb() bool {
	saved := p.pos
	defer func() { p.pos = saved }()

	p.advance() // open
	p.skipFillers()
	if p.peek().Type == TOKEN_APP || p.peekLiteral("app") {
		return true
	}
	return p.peek().Type == TOKEN_LINK
}

// clearTakesBareWord reports whether the token after "clear" is a bare word
// instead of a quoted text, #id or ordinal. The built-in verb needs one of
// those, so a bare word means a recipe name. Consumes nothing.
func (p *Parser) clearTakesBareWord() bool {
	saved := p.pos
	defer func() { p.pos = saved }()
	p.advance() // clear
	p.skipFillers()
	return p.peek().Type == TOKEN_IDENT && !p.atMatchMode()
}

// ---- Action parsers ----

// optionalAppID reads an optional quoted app id after kill / clear app data / open the app (FP-178). "" when there is none.
func (p *Parser) optionalAppID() string {
	p.skipFillers()
	if p.peek().Type == TOKEN_STRING {
		return p.advance().Literal
	}
	return ""
}

func (p *Parser) parseActionOpen() (Step, error) {
	line := p.peek().Line
	p.advance() // open
	p.skipFillers()
	if p.peek().Type == TOKEN_APP || p.peekLiteral("app") {
		p.advance()
		// FP-178: `open the app "com.other.app" with "-flag" "value"`: another app's id and the launch arguments.
		appID := p.optionalAppID()
		var args []string
		if p.peek().Type == TOKEN_WITH {
			p.advance()
			for p.peek().Type == TOKEN_STRING {
				args = append(args, p.advance().Literal)
			}
			if len(args) == 0 {
				return nil, fmt.Errorf("line %d: open the app with needs at least one quoted launch argument, for example: open the app with \"-flag\" \"value\"", line)
			}
		}
		p.consumeNewline()
		return ActionStep{Verb: VerbOpen, AppID: appID, Args: args, Line: line}, nil
	}
	if p.peek().Type == TOKEN_LINK {
		p.advance()
		p.skipFillers()
		url := p.expectString("URL to open")
		// Optional "in/into the app" suffix: routes the URL through the OS's
		// own intent/URL handling (DeviceContext.OpenDeepLink) instead of the
		// Dart agent's url_launcher call, which always opens an external
		// browser/app. "in"/"into"/"the" are all filler words already
		// stripped by skipFillers() — TOKEN_APP surviving that strip is what
		// actually signals the suffix was written, in any of its forms
		// ("in the app", "into the app", "in app").
		p.skipFillers()
		deepLink := false
		if p.peek().Type == TOKEN_APP {
			p.advance()
			deepLink = true
		}
		p.consumeNewline()
		return ActionStep{Verb: VerbOpenLink, Name: url, DeepLink: deepLink, Line: line}, nil
	}
	sel := p.parseSelector()
	p.consumeNewline()
	return ActionStep{Verb: VerbOpen, Sel: &sel, Line: line}, nil
}

func (p *Parser) parseActionTap() (Step, error) {
	line := p.peek().Line
	p.advance() // tap
	if p.peekLiteral("native") {
		p.advance() // native
		p.skipFillers()
		query := p.expectString("native UI element to tap")
		p.consumeNewline()
		return ActionStep{Verb: VerbTapNative, Name: query, Line: line}, nil
	}
	// tap "text" in webview / tap css:"..." in webview ["page"]
	if t, err := p.tryWebViewTarget(false, line); err != nil {
		return nil, err
	} else if t != nil {
		p.consumeNewline()
		return ActionStep{Verb: VerbTapWebView, WebView: t, Line: line}, nil
	}
	if st, err := p.parseScreenPoint(VerbTap, "tap", line); err != nil || st != nil {
		return st, err
	}
	p.skipFillers()
	sel := p.parseActionSelector()
	at, err := p.parseElementPoint(line, "tap")
	if err != nil {
		return nil, err
	}
	times, every, err := p.parseRepeat(line, "tap")
	if err != nil {
		return nil, err
	}
	ifVis := p.checkIfVisible()
	opt := p.checkOptional()
	p.consumeNewline()
	return ActionStep{Verb: VerbTap, Sel: &sel, At: at, Repeat: times, EveryMs: every, IfVisible: ifVis, Optional: opt, Line: line}, nil
}

func (p *Parser) parseActionType() (Step, error) {
	line := p.peek().Line
	p.advance() // type
	if p.peekLiteral("native") {
		p.advance() // native
		p.skipFillers()
		text := p.expectString("text to type")
		p.skipFillers() // consumes "into"
		query := p.expectString("native UI element to type into")
		p.consumeNewline()
		return ActionStep{Verb: VerbTypeNative, Text: text, Name: query, Line: line}, nil
	}
	text := p.expectString("text to type")
	p.skipFillers()
	// type "x" into "text" in webview / type "x" into css:"..." in webview ["page"]
	if t, err := p.tryWebViewTarget(false, line); err != nil {
		return nil, err
	} else if t != nil {
		p.consumeNewline()
		return ActionStep{Verb: VerbTypeWebView, Text: text, WebView: t, Line: line}, nil
	}
	var sel *Selector
	// "into the 'Field' field"
	if p.atTargetStart() {
		s := p.parseActionSelector()
		sel = &s
	}
	// Skip trailing noise like "field", "button"
	for p.peek().Type == TOKEN_FIELD || p.peek().Type == TOKEN_BUTTON {
		p.advance()
	}
	// `type "x" into "Email" field focused`: the state may also follow the noise word.
	if sel != nil {
		p.parseStateFilter(sel)
	}
	ifVis := p.checkIfVisible()
	opt := p.checkOptional()
	p.consumeNewline()
	return ActionStep{Verb: VerbType, Text: text, Sel: sel, IfVisible: ifVis, Optional: opt, Line: line}, nil
}

func (p *Parser) parseActionSwipe() (Step, error) {
	line := p.peek().Line
	p.advance() // swipe
	// "from" starts a swipe's start point only after a target, so a swipe with no target cannot have it. It is checked before
	// the fillers are skipped, since "from" is a filler where it is not a clause.
	if p.peek().Type == TOKEN_FROM && (p.peekAt(1).Type == TOKEN_INT || p.peekAt(1).Type == TOKEN_FLOAT) {
		return p.parsePointSwipe(line)
	}
	if p.peek().Type == TOKEN_FROM {
		return nil, fmt.Errorf("line %d: swipe from needs a target before it, for example: swipe right on \"Menu\" from 2 percent", line)
	}
	p.skipFillers()
	// The direction slot holds a direction, or nothing. The next token may also start the target (a quoted name or #id), start the distance
	// (over), or end the line. Any other token is refused: parseDirection would run the swipe down and leave the token to parse as the next
	// step, a silent down swipe.
	if t := p.peek(); !swipeSlotAccepts(t) {
		return nil, fmt.Errorf(`line %d: swipe %q is not a direction: write up, down, left or right, or nothing (a bare swipe runs down); an element name goes in quotes, for example: swipe up on "Menu"`, line, t.Literal)
	}
	dir := p.parseDirection()
	if p.peek().Type == TOKEN_FROM {
		return nil, fmt.Errorf("line %d: swipe from needs a target before it, for example: swipe right on \"Menu\" from 2 percent", line)
	}
	p.skipFillers()
	var sel *Selector
	if p.atTargetStart() {
		s := p.parseSelector()
		sel = &s
	}
	// A name without quotes is not a target, so a `from` after it would silently become a centre swipe and a recipe call on
	// the name. Refuse it, and say how to write it.
	if sel == nil && p.peek().Type != TOKEN_FROM && p.peekAt(1).Type == TOKEN_FROM {
		return nil, fmt.Errorf("line %d: swipe from needs the element name in quotes, for example: swipe right on \"%s\" from 2 percent", line, p.peek().Literal)
	}
	// "from N percent" sets where the swipe starts, counted from the edge it starts at (the bottom for up, the top for
	// down, the right for left, the left for right). It is a whole number from 1 to 100, it needs a target before it, and
	// it comes before "over": `swipe right on "Menu" from 2 percent over 40 percent`. Without it the swipe starts at the centre.
	startPercent := 0
	if p.peek().Type == TOKEN_FROM {
		p.advance() // from
		if p.peek().Type != TOKEN_INT {
			return nil, fmt.Errorf("line %d: swipe from needs a whole number from 1 to 100 written with ASCII digits, for example: swipe right on \"Menu\" from 2 percent", line)
		}
		lit := p.advance().Literal
		n, err := strconv.Atoi(lit)
		if err != nil || n < 1 || n > 100 {
			return nil, fmt.Errorf("line %d: swipe from %s percent is out of range: use a whole percentage from 1 to 100", line, lit)
		}
		if !p.peekLiteral("percent") {
			return nil, fmt.Errorf("line %d: swipe from %s needs the word percent after the number", line, lit)
		}
		p.advance() // percent
		if t := p.peek().Type; t != TOKEN_OVER && t != TOKEN_NEWLINE && t != TOKEN_DEDENT && t != TOKEN_EOF {
			return nil, fmt.Errorf("line %d: swipe from %d percent must be followed by over N percent or the end of the line; %q is not part of a swipe", line, n, p.peek().Literal)
		}
		startPercent = n
	}
	// "over N percent" sets how far the swipe travels, as a percent of the element or the screen. It is a whole number
	// from 1 to 100, and it ends the line; without it the swipe travels 50 percent.
	percent := 0
	if p.peek().Type == TOKEN_OVER {
		p.advance() // over
		if p.peek().Type != TOKEN_INT {
			return nil, fmt.Errorf("line %d: swipe over needs a whole percentage from 1 to 100, for example: swipe up over 40 percent", line)
		}
		lit := p.advance().Literal
		n, err := strconv.Atoi(lit)
		if err != nil || n < 1 || n > 100 {
			return nil, fmt.Errorf("line %d: swipe over %s percent is out of range: use a whole percentage from 1 to 100", line, lit)
		}
		if !p.peekLiteral("percent") {
			return nil, fmt.Errorf("line %d: swipe over %s needs the word percent after the number", line, lit)
		}
		p.advance() // percent
		if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_DEDENT && t != TOKEN_EOF {
			return nil, fmt.Errorf("line %d: swipe over %d percent must end the line; %q is not part of a swipe", line, n, p.peek().Literal)
		}
		percent = n
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbSwipe, Direction: dir, Sel: sel, Percent: percent, StartPercent: startPercent, Line: line}, nil
}

func (p *Parser) parseActionScroll() (Step, error) {
	line := p.peek().Line
	p.advance() // scroll
	p.skipFillers()
	dir := p.parseDirection()
	p.skipFillers()
	var sel *Selector
	if p.atTargetStart() {
		s := p.parseSelector()
		sel = &s
	}
	// FP-13: `scroll [dir] [list] until <target> [appears|is visible]` — keep
	// scrolling until the target is on screen. Replaces hand-counted
	// `scroll down` runs, and (unlike them) can't get the direction wrong
	// silently: it either reaches the target or fails with a clear error.
	var until *Selector
	if p.peek().Type == TOKEN_UNTIL {
		p.advance()
		p.skipFillers()
		if !p.atTargetStart() {
			return nil, fmt.Errorf("line %d: \"scroll ... until\" needs a target: scroll down until \"Text\" appears, or until #id appears", line)
		}
		u := p.parseSelector()
		until = &u
		p.skipFillers()
		if p.peek().Type == TOKEN_APPEARS || p.peekLiteral("visible") || p.peekLiteral("present") {
			p.advance()
		}
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbScroll, Direction: dir, Sel: sel, Until: until, Line: line}, nil
}

func (p *Parser) parseActionLongPress() (Step, error) {
	line := p.peek().Line
	p.advance() // long press
	if st, err := p.parseScreenPoint(VerbLongPress, "long press", line); err != nil || st != nil {
		return st, err
	}
	p.skipFillers()
	sel := p.parseActionSelector()
	at, err := p.parseElementPoint(line, "long press")
	if err != nil {
		return nil, err
	}
	if err := p.refuseRepeat(line, "long press"); err != nil {
		return nil, err
	}
	ifVis := p.checkIfVisible()
	opt := p.checkOptional()
	p.consumeNewline()
	return ActionStep{Verb: VerbLongPress, Sel: &sel, At: at, IfVisible: ifVis, Optional: opt, Line: line}, nil
}

func (p *Parser) parseActionDoubleTap() (Step, error) {
	line := p.peek().Line
	p.advance() // double tap
	if st, err := p.parseScreenPoint(VerbDoubleTap, "double tap", line); err != nil || st != nil {
		return st, err
	}
	p.skipFillers()
	sel := p.parseActionSelector()
	at, err := p.parseElementPoint(line, "double tap")
	if err != nil {
		return nil, err
	}
	if err := p.refuseRepeat(line, "double tap"); err != nil {
		return nil, err
	}
	ifVis := p.checkIfVisible()
	opt := p.checkOptional()
	p.consumeNewline()
	return ActionStep{Verb: VerbDoubleTap, Sel: &sel, At: at, IfVisible: ifVis, Optional: opt, Line: line}, nil
}

// pressKeys are the keys `press <key>` takes. The agent presses each one through the focus system or the focused text field;
// `press enter` is a step of its own.
var pressKeys = []string{"tab", "escape", "backspace", "space", "up", "down", "left", "right"}

// PressKeys returns the keys `press <key>` takes, for the lint that suggests them.
func PressKeys() []string { return append([]string(nil), pressKeys...) }

func isPressKey(word string) bool {
	for _, k := range pressKeys {
		if k == word {
			return true
		}
	}
	return false
}

// pressKeyLine reports whether the line at the cursor is `press <key>` and nothing else: press directly followed by one of
// pressKeys, then the end of the line. Every other line that starts with press is a recipe call, as it always was, so a
// recipe named "press the tab" or "press tba" keeps working. Only a recipe named exactly one of the keys loses to the step.
// It consumes nothing.
func (p *Parser) pressKeyLine() bool {
	key := p.peekAt(1)
	if key.Type == TOKEN_STRING || !isPressKey(strings.ToLower(key.Literal)) {
		return false
	}
	end := p.peekAt(2).Type
	return end == TOKEN_NEWLINE || end == TOKEN_DEDENT || end == TOKEN_EOF
}

// pressHomeLine reports whether the line at the cursor is exactly `press home` (FP-179). Any other line that starts with press stays a
// recipe call, so only a recipe named exactly "press home" loses to the step. It consumes nothing.
func (p *Parser) pressHomeLine() bool {
	key := p.peekAt(1)
	if key.Type == TOKEN_STRING || strings.ToLower(key.Literal) != "home" {
		return false
	}
	end := p.peekAt(2).Type
	return end == TOKEN_NEWLINE || end == TOKEN_DEDENT || end == TOKEN_EOF
}

// deviceKeys are the hardware keys of the device that `press <key>` takes (FP-256), spelled as the step names them. The value is
// the words after press. They are pressed from the host, not by the agent.
var deviceKeys = map[string][]string{
	"lock":        {"lock"},
	"power":       {"power"},
	"volume up":   {"volume", "up"},
	"volume down": {"volume", "down"},
}

// DeviceKeys returns the hardware keys `press <key>` takes besides home, for the lint and the docs.
func DeviceKeys() []string { return []string{"lock", "power", "volume up", "volume down"} }

// pressDeviceKeyLine reports whether the line at the cursor is `press lock`, `press power`, `press volume up` or `press
// volume down` and nothing else, and returns the key and how many words follow press. Every other line that starts with press
// stays a recipe call, so only a recipe named exactly like one of these loses to the step. It consumes nothing.
func (p *Parser) pressDeviceKeyLine() (string, int) {
	for key, words := range deviceKeys {
		ok := true
		for i, w := range words {
			t := p.peekAt(i + 1)
			if t.Type == TOKEN_STRING || strings.ToLower(t.Literal) != w {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		end := p.peekAt(len(words) + 1).Type
		if end == TOKEN_NEWLINE || end == TOKEN_DEDENT || end == TOKEN_EOF {
			return key, len(words)
		}
	}
	return "", 0
}

// backgroundLine reports whether the line is `background [the] app ...` (FP-179): the first word, then optional fillers, then the word app.
// A recipe called "background colour" keeps working. It consumes nothing.
func (p *Parser) backgroundLine() bool {
	first := p.peek()
	if first.Type == TOKEN_STRING || strings.ToLower(first.Literal) != "background" {
		return false
	}
	i := 1
	for IsFiller(p.peekAt(i).Type) {
		i++
	}
	t := p.peekAt(i)
	return t.Type == TOKEN_APP || (t.Type != TOKEN_STRING && strings.ToLower(t.Literal) == "app")
}

// foregroundWords reads the words of a line after its first word, up to the end of the line: the fillers and the word "to" are dropped, each
// word is lower-cased, and a quoted string makes the line not a match (ok false). It consumes nothing.
func (p *Parser) foregroundWords() (words []string, ok bool) {
	for i := 1; ; i++ {
		t := p.peekAt(i)
		switch t.Type {
		case TOKEN_NEWLINE, TOKEN_DEDENT, TOKEN_EOF:
			return words, true
		case TOKEN_STRING:
			return nil, false
		}
		if IsFiller(t.Type) {
			continue
		}
		w := strings.ToLower(t.Literal)
		if w == "to" || w == "the" {
			continue
		}
		words = append(words, w)
	}
}

// foregroundLine reports whether the line is `bring [the] app [to the] foreground` or `... front` (FP-262). A recipe called "bring ..." with other
// words keeps working. It consumes nothing.
func (p *Parser) foregroundLine() bool {
	first := p.peek()
	if first.Type == TOKEN_STRING || strings.ToLower(first.Literal) != "bring" {
		return false
	}
	words, ok := p.foregroundWords()
	return ok && len(words) == 2 && words[0] == "app" && (words[1] == "foreground" || words[1] == "front")
}

// parseForegroundApp handles `bring the app to the foreground`: the app under test comes to the front without a restart. Nothing else changes: the
// agent connection and the app's state stay.
func (p *Parser) parseForegroundApp() (Step, error) {
	line := p.peek().Line
	for t := p.peek(); t.Type != TOKEN_NEWLINE && t.Type != TOKEN_DEDENT && t.Type != TOKEN_EOF; t = p.peek() {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbForegroundApp, Line: line}, nil
}

// parseBackgroundApp handles `background the app [for N seconds]`: Home, a pause of N seconds (default 1), then the app returns to the front.
func (p *Parser) parseBackgroundApp() (Step, error) {
	line := p.peek().Line
	p.advance() // background
	p.skipFillers()
	p.advance() // app
	ms := 1000
	if t := p.peek(); t.Type != TOKEN_STRING && strings.ToLower(t.Literal) == "for" {
		p.advance()
		n := p.peek()
		if n.Type != TOKEN_INT && n.Type != TOKEN_FLOAT {
			return nil, fmt.Errorf("line %d: \"background the app for\" needs a number of seconds, for example: background the app for 3 seconds", line)
		}
		val, err := strconv.ParseFloat(p.advance().Literal, 64)
		if err != nil || val < 0 || val > 600 {
			return nil, fmt.Errorf("line %d: background time must be from 0 to 600 seconds", line)
		}
		ms = int(val * 1000)
		if p.peek().Type == TOKEN_SECONDS || p.peek().Type == TOKEN_SECOND {
			p.advance()
		}
	}
	if t := p.peek(); t.Type != TOKEN_NEWLINE && t.Type != TOKEN_DEDENT && t.Type != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: unexpected %q after \"background the app\" (use: background the app [for N seconds])", line, t.Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbBackgroundApp, DurationMs: ms, Line: line}, nil
}

// parseActionPressKey handles `press <key>` once pressKeyLine has said the line is one: it consumes the two words and the line.
func (p *Parser) parseActionPressKey() (Step, error) {
	line := p.peek().Line
	p.advance() // press
	word := strings.ToLower(p.advance().Literal)
	p.consumeNewline()
	return ActionStep{Verb: VerbPressKey, Name: word, Line: line}, nil
}

func (p *Parser) parseActionClear() (Step, error) {
	line := p.peek().Line
	p.advance() // clear
	p.skipFillers()
	sel := p.parseActionSelector()
	ifVis := p.checkIfVisible()
	opt := p.checkOptional()
	p.consumeNewline()
	return ActionStep{Verb: VerbClear, Sel: &sel, IfVisible: ifVis, Optional: opt, Line: line}, nil
}

func (p *Parser) parseActionClose() (Step, error) {
	line := p.peek().Line
	p.advance() // close
	p.skipFillers()
	name := ""
	if p.peek().Type == TOKEN_APP || p.peekLiteral("app") {
		p.advance()
	} else if p.peek().Type == TOKEN_IDENT || p.peek().Type == TOKEN_STRING {
		name = p.advance().Literal
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbClose, Name: name, Line: line}, nil
}

func (p *Parser) parseActionDrag() (Step, error) {
	line := p.peek().Line
	p.advance() // drag
	p.skipFillers()
	from := p.parseSelector()
	p.skipFillers()
	// "to" "Done column"
	to := p.parseSelector()
	p.consumeNewline()
	return ActionStep{Verb: VerbDrag, Sel: &from, To: &to, Line: line}, nil
}

func (p *Parser) parseActionTakeShot() (Step, error) {
	line := p.peek().Line
	p.advance() // take
	p.skipFillers()
	// screenshot
	if p.peek().Type == TOKEN_SCREENSHOT {
		p.advance()
	}
	name := ""
	if p.peek().Type == TOKEN_CALLED {
		p.advance()
		name = p.expectString("screenshot name")
	} else if p.peek().Type == TOKEN_STRING {
		name = p.expectString("screenshot name")
	}
	// FP-263: an optional "of <selector>" crops the picture to that widget (Maestro's takeScreenshot cropOn).
	var scope *Selector
	if p.peek().Type == TOKEN_OF {
		p.advance() // of
		s := p.parseSelector()
		scope = &s
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbTakeShot, Name: name, Sel: scope, Line: line}, nil
}

func (p *Parser) parseActionCompareShot() (Step, error) {
	line := p.peek().Line
	p.advance() // compare
	p.skipFillers()
	// screenshot
	if p.peek().Type == TOKEN_SCREENSHOT {
		p.advance()
	}
	p.skipFillers()
	name := ""
	if p.peek().Type == TOKEN_STRING {
		name = p.expectString("screenshot name")
	} else if p.peek().Type == TOKEN_CALLED {
		p.advance()
		name = p.expectString("screenshot name")
	}
	if name == "" {
		return nil, fmt.Errorf("line %d: compare screenshot requires a name", line)
	}
	// Optional "of <selector>" suffix scopes the comparison to a single
	// widget instead of the full screen. TOKEN_OF is a filler word (see
	// fillerWords in token.go) and would otherwise have already been
	// silently consumed by skipFillers() elsewhere — it's only meaningful
	// here because we check for it explicitly, before any filler-skip.
	var scope *Selector
	if p.peek().Type == TOKEN_OF {
		p.advance() // of
		s := p.parseSelector()
		scope = &s
	}
	// FP-263: an optional `against "path/to/baseline.png"` names the reference image (Maestro's assertScreenshot path),
	// and an optional `within N percent` is how much of the picture must be unchanged (Maestro's thresholdPercentage).
	// Both end the step, in this order.
	baseline := ""
	if p.peek().Type != TOKEN_STRING && p.peekLiteral("against") {
		p.advance() // against
		if p.peek().Type != TOKEN_STRING {
			return nil, fmt.Errorf("line %d: compare screenshot against needs the baseline image path in quotes, for example: compare screenshot \"home\" against \"baselines/home.png\"", line)
		}
		baseline = p.expectString("baseline path")
		if baseline == "" {
			return nil, fmt.Errorf("line %d: compare screenshot against needs a baseline path, not an empty text", line)
		}
	}
	match := 0.0
	if p.peek().Type != TOKEN_STRING && p.peekLiteral("within") {
		p.advance() // within
		if t := p.peek().Type; t != TOKEN_INT && t != TOKEN_FLOAT {
			return nil, fmt.Errorf("line %d: compare screenshot within needs a percentage above 0 up to 100, for example: compare screenshot \"home\" within 95 percent", line)
		}
		lit := p.advance().Literal
		n, err := strconv.ParseFloat(lit, 64)
		if err != nil || n <= 0 || n > 100 {
			return nil, fmt.Errorf("line %d: compare screenshot within %s percent is out of range: use a percentage above 0 up to 100 (the share of the picture that must be unchanged)", line, lit)
		}
		if !p.peekLiteral("percent") && !p.peekLiteral("%") {
			return nil, fmt.Errorf("line %d: compare screenshot within %s needs the word percent after the number", line, lit)
		}
		p.advance() // percent
		match = n
	}
	if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_DEDENT && t != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: compare screenshot: %q is not part of the step; the order is: compare screenshot \"name\" [of <selector>] [against \"baseline.png\"] [within N percent]", line, p.peek().Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbCompareShot, Name: name, Sel: scope, BaselinePath: baseline, MatchPercent: match, Line: line}, nil
}

// parseActionDumpTree accepts both documented forms — "dump tree" and
// "dump the widget tree" — by explicitly consuming TOKEN_WIDGET/TOKEN_TREE
// if present, the same way parseActionClose explicitly checks for TOKEN_APP.
// Without this, skipFillers()+consumeNewline() left "tree"/"widget tree"
// completely unconsumed, so both documented forms misparsed as a second,
// stray "unknown recipe call" on the same line.
func (p *Parser) parseActionDumpTree() (Step, error) {
	line := p.peek().Line
	p.advance() // dump
	p.skipFillers()
	if p.peek().Type == TOKEN_WIDGET {
		p.advance()
	}
	if p.peek().Type == TOKEN_TREE {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbDumpTree, Line: line}, nil
}

// parseActionSaveLogs explicitly consumes TOKEN_DEVICE/TOKEN_LOGS — see
// parseActionDumpTree's comment for why this is needed at all.
func (p *Parser) parseActionSaveLogs() (Step, error) {
	line := p.peek().Line
	p.advance() // save
	p.skipFillers()
	if p.peek().Type == TOKEN_DEVICE {
		p.advance()
	}
	if p.peek().Type == TOKEN_LOGS {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbSaveLogs, Line: line}, nil
}

func (p *Parser) parseLog() (Step, error) {
	line := p.peek().Line
	p.advance() // log
	msg := ""
	if p.peek().Type == TOKEN_STRING {
		msg = p.advance().Literal
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbLog, Name: msg, Line: line}, nil
}

func (p *Parser) parseActionRotate() (Step, error) {
	line := p.peek().Line
	p.advance() // rotate
	p.skipFillers()
	name := "portrait"
	if p.peek().Type == TOKEN_IDENT || p.peek().Type == TOKEN_STRING {
		name = strings.ToLower(p.advance().Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbRotate, Name: name, Line: line}, nil
}

func (p *Parser) parseActionRestart() (Step, error) {
	line := p.peek().Line
	p.advance() // restart
	p.skipFillers()
	if p.peek().Type == TOKEN_APP || p.peekLiteral("app") {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbRestart, Line: line}, nil
}

// parsePermissionAction handles: allow permission "notifications" / deny permission "camera"
func (p *Parser) parsePermissionAction(verb ActionVerb) (Step, error) {
	line := p.peek().Line
	p.advance() // allow/deny (compound already consumed "permission")
	p.skipFillers()
	// Optionally skip "permission" if it wasn't consumed by compound
	if p.peek().Type == TOKEN_PERMISSION {
		p.advance()
	}
	p.skipFillers()
	// Read the permission name — must be a quoted string
	if p.peek().Type != TOKEN_STRING {
		return nil, fmt.Errorf("line %d: expected permission name (quoted string) after %s", line, verb)
	}
	name := p.peek().Literal
	p.advance()
	p.skipFillers()
	// Skip trailing "permission" if present
	if p.peek().Type == TOKEN_PERMISSION {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: verb, Name: name, Line: line}, nil
}

// parseUnsetPermission handles: unset permission "camera" / unset all permissions (FP-257). The lexer reads both as one compound
// token, so the literal tells them apart.
func (p *Parser) parseUnsetPermission() (Step, error) {
	tok := p.peek()
	if strings.HasPrefix(tok.Literal, "unset all") {
		p.advance()
		p.consumeNewline()
		return ActionStep{Verb: VerbUnsetAllPerms, Line: tok.Line}, nil
	}
	return p.parsePermissionAction(VerbUnsetPermission)
}

// parseGrantRevokeAll handles: grant all permissions / revoke all permissions
func (p *Parser) parseGrantRevokeAll(verb ActionVerb) (Step, error) {
	line := p.peek().Line
	p.advance() // grant/revoke (compound already consumed "all permissions")
	p.skipFillers()
	// Skip "all" and "permissions" if not already consumed by compound
	if p.peek().Type == TOKEN_ALL {
		p.advance()
	}
	p.skipFillers()
	if p.peek().Type == TOKEN_PERMISSION {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: verb, Line: line}, nil
}

func (p *Parser) parseActionToggle() (Step, error) {
	line := p.peek().Line
	p.advance() // toggle
	p.skipFillers()
	// Full-feature campaign finding: this used to accept only a bare ident or
	// quoted string into Name — `toggle #id` left the #id token dangling to
	// misparse as a junk recipe call (the PT-26/R-5 dangling-token class),
	// and Name was then sent to the agent's `toggle` DeviceAction, which is
	// a no-op — so even the accepted forms never actually toggled anything.
	// Parse a real selector (text, #id, ordinal, ...) instead; the executor
	// dispatches it as a tap, which is how a Switch actually toggles.
	sel := p.parseActionSelector()
	p.consumeNewline()
	return ActionStep{Verb: VerbToggle, Sel: &sel, Line: line}, nil
}

// ---- Assert ----

func (p *Parser) parseAssertSee(negated bool) (Step, error) {
	line := p.peek().Line
	p.advance() // see / don't see

	// "see native ..." / "don't see native ..." — a native (non-Flutter) UI
	// element matched by uiautomator, not the Dart agent. Deliberately a
	// much simpler grammar than the Flutter `see` (no exactly-N, no state
	// checks, no regex/AI) — uiautomator matching doesn't support any of
	// that, so exposing the syntax would just be a promise probe can't keep.
	if p.peekLiteral("native") {
		p.advance() // native
		p.skipFillers()
		query := p.expectString("native UI element")
		p.consumeNewline()
		return AssertStep{Negated: negated, Native: true, Sel: Selector{Kind: SelectorText, Text: query}, Line: line}, nil
	}

	// see appearance dark|light / don't see appearance dark: the platform brightness (FP-175). "appearance" is a word only here, right after
	// see, and only when dark or light follows, so `see appearance` of a recipe or a quoted "appearance" keeps its meaning.
	if p.peekLiteral("appearance") && p.peek().Type != TOKEN_STRING && p.peekAt(1).Type != TOKEN_STRING {
		mode := strings.ToLower(p.peekAt(1).Literal)
		switch mode {
		case "auto":
			return nil, fmt.Errorf("line %d: see appearance takes dark or light: the device reports one of the two (auto is only a setting for set appearance)", line)
		case "dark", "light":
			p.advance() // appearance
			p.advance() // dark | light
			optional := p.checkOptional()
			p.consumeNewline()
			return AssertStep{Negated: negated, Appearance: mode, Optional: optional, Line: line}, nil
		}
	}

	// see dark mode / see light mode / don't see dark mode: the Maestro spelling of see appearance dark|light (FP-255). Only the unquoted
	// words, which were an unknown-step error before, so a quoted "dark mode" text keeps its meaning.
	if (p.peekLiteral("dark") || p.peekLiteral("light")) && p.peek().Type != TOKEN_STRING &&
		p.peekAt(1).Type != TOKEN_STRING && strings.EqualFold(p.peekAt(1).Literal, "mode") {
		mode := strings.ToLower(p.peek().Literal)
		p.advance() // dark | light
		p.advance() // mode
		optional := p.checkOptional()
		p.consumeNewline()
		return AssertStep{Negated: negated, Appearance: mode, Optional: optional, Line: line}, nil
	}

	// see "text" in webview / don't see css:"..." in webview ["page"]
	if t, err := p.tryWebViewTarget(false, line); err != nil {
		return nil, err
	} else if t != nil {
		p.consumeNewline()
		return AssertStep{Negated: negated, WebView: t, Line: line}, nil
	}

	p.skipFillers()

	// "see any of "A", "B"" / "don't see any of "A", "B""
	if p.peekLiteral("any") {
		p.advance()
		p.skipFillers()
		if p.peekLiteral("of") {
			p.advance()
			p.skipFillers()
		}
		var alts []string
		for {
			p.skipFillers()
			if p.peek().Type == TOKEN_STRING {
				alts = append(alts, p.advance().Literal)
			} else if p.peekLiteral(",") || p.peekLiteral("or") {
				p.advance()
			} else {
				break
			}
		}
		if len(alts) < 2 {
			return nil, fmt.Errorf("line %d: \"see any of\" needs at least two quoted alternatives", line)
		}
		optional := p.checkOptional()
		p.consumeNewline()
		return AssertStep{Negated: negated, Any: alts, Optional: optional, Line: line}, nil
	}

	// "see memory below 300 MB" / "see cpu below 60 percent" / "see slow frames below 5 percent" ...
	if metric, n := p.perfMetricAhead(); metric != "" {
		return p.parsePerfCheck(line, metric, n)
	}

	// "see response GET "/api/me" status 200" / "see exactly 2 requests "/api/orders"" / "see no requests "/x""
	if p.atResponseWord("response") {
		return p.parseSeeResponse(line)
	}
	if p.peekLiteral("no") && p.requestsAhead(1) {
		return p.parseSeeRequests(line)
	}
	if p.peek().Type == TOKEN_EXACTLY && p.peekAt(1).Type == TOKEN_INT && p.requestsAhead(2) {
		return p.parseSeeRequests(line)
	}

	// "see exactly N ..."
	count := 0
	if p.peek().Type == TOKEN_EXACTLY {
		p.advance()
		if p.peek().Type == TOKEN_INT {
			count, _ = strconv.Atoi(p.advance().Literal)
		}
		p.skipFillers()
	}

	sel := p.parseSelector()

	// Skip trailing filler like "button", "field", "is", "are" before state check
	for {
		tt := p.peek().Type
		if tt == TOKEN_BUTTON || tt == TOKEN_FIELD {
			p.advance()
			continue
		}
		if IsFiller(tt) {
			p.advance()
			continue
		}
		break
	}

	// state check
	check := StateNone
	checkVal := ""
	switch p.peek().Type {
	case TOKEN_ENABLED:
		p.advance()
		check = StateEnabled
	case TOKEN_DISABLED:
		p.advance()
		check = StateDisabled
	case TOKEN_CHECKED:
		p.advance()
		check = StateChecked
	case TOKEN_CONTAINS:
		p.advance()
		checkVal = p.expectString("value to check")
		check = StateContains
	case TOKEN_FOCUSED:
		p.advance()
		check = StateFocused
	default:
		// "filled" and "empty" are words only here, right after the selector: they are not reserved, so a variable or a
		// recipe called `empty` keeps its meaning everywhere else (`store "" as empty`).
		if p.peekLiteral("selected") && p.peek().Type != TOKEN_STRING {
			p.advance()
			check = StateSelected
		} else if p.peekLiteral("filled") {
			p.advance()
			check = StateFilled
		} else if p.peekLiteral("empty") {
			p.advance()
			check = StateEmpty
		}
	}

	// regex pattern "matching ..."
	pattern := ""
	if p.peek().Type == TOKEN_MATCHING {
		p.advance()
		pattern = p.expectString("regex pattern")
		if check == StateFilled || check == StateEmpty {
			return nil, fmt.Errorf("line %d: \"is filled\" and \"is empty\" only say whether the field holds a character: they never read its text, so they cannot be combined with \"matching\"", line)
		}
	}

	withAI := p.checkWithAI()
	if negated && withAI {
		return nil, fmt.Errorf("line %d: \"don't see ... with ai\" is not supported — AI assertions cannot be negated", line)
	}
	optional := p.checkOptional()

	p.consumeNewline()
	return AssertStep{
		Negated:  negated,
		Sel:      sel,
		Count:    count,
		Check:    check,
		CheckVal: checkVal,
		Pattern:  pattern,
		WithAI:   withAI,
		Optional: optional,
		Line:     line,
	}, nil
}

// parseAssertNoDefects handles "assert no [visual] defects with ai" — a
// fixed AI-powered visual-defect smoke check. Unlike "see ... with ai",
// there is no non-AI form here: "with ai" is mandatory, not optional.
func (p *Parser) parseAssertNoDefects() (Step, error) {
	line := p.peek().Line
	p.advance() // assert
	p.skipFillers()

	if p.peek().Literal != "no" {
		return nil, fmt.Errorf(`line %d: expected "no" after "assert" — only "assert no [visual] defects with ai" is supported`, line)
	}
	p.advance()
	p.skipFillers()

	if p.peek().Literal == "visual" {
		p.advance()
		p.skipFillers()
	}

	if p.peek().Literal != "defects" {
		return nil, fmt.Errorf(`line %d: expected "defects" — only "assert no [visual] defects with ai" is supported`, line)
	}
	p.advance()

	if !p.checkWithAI() {
		return nil, fmt.Errorf(`line %d: "assert no visual defects" requires "with ai" — there is no non-AI equivalent`, line)
	}

	opt := p.checkOptional()
	p.consumeNewline()
	return AssertNoDefectsStep{Optional: opt, Line: line}, nil
}

// ---- Wait ----

func (p *Parser) parseWait() (Step, error) {
	line := p.peek().Line
	p.advance() // wait
	p.skipFillers()

	tok := p.peek()

	// "wait for response GET "/api/orders" [status 200]"
	if p.atResponseWord("response") {
		return p.parseWaitResponse(line)
	}

	// "wait until ..."
	if tok.Type == TOKEN_UNTIL {
		p.advance()
		p.skipFillers()
		// "wait until network is idle"
		if p.peek().Type == TOKEN_NETWORK {
			p.advance()
			p.skipFillers()
			p.consumeNewline()
			return WaitStep{Kind: WaitNetworkIdle, Line: line}, nil
		}
		// FP-13: "wait until idle"
		if p.peek().Type == TOKEN_IDLE {
			p.advance()
			p.consumeNewline()
			return WaitStep{Kind: WaitIdle, Line: line}, nil
		}
		// wait until "text" appears in webview / wait until css:"..." appears in webview ["page"]
		if t, err := p.tryWebViewTarget(true, line); err != nil {
			return nil, err
		} else if t != nil {
			p.consumeNewline()
			return WaitStep{Kind: WaitWebView, WebView: t, Line: line}, nil
		}
		// "wait until any of "A", "B", "C" appears" — also what a Maestro
		// regex alternation ("A|B|C") migrates to.
		if p.peekLiteral("any") {
			p.advance()
			p.skipFillers() // "of"
			if p.peekLiteral("of") {
				p.advance()
				p.skipFillers()
			}
			var alts []string
			for {
				p.skipFillers()
				switch {
				case p.peek().Type == TOKEN_STRING:
					alts = append(alts, p.advance().Literal)
				case p.peekLiteral(",") || p.peekLiteral("or"):
					p.advance()
				default:
					goto doneAlts
				}
			}
		doneAlts:
			if len(alts) < 2 {
				return nil, fmt.Errorf("line %d: \"wait until any of\" needs at least two quoted alternatives", line)
			}
			p.skipFillers()
			if p.peek().Type == TOKEN_APPEARS {
				p.advance()
			}
			p.consumeNewline()
			return WaitStep{Kind: WaitAny, Any: alts, Line: line}, nil
		}
		target := p.expectString("condition target")
		p.skipFillers()
		switch p.peek().Type {
		case TOKEN_APPEARS:
			p.advance()
			p.skipFillers()
			pattern := ""
			if p.peek().Type == TOKEN_MATCHING {
				p.advance()
				pattern = p.expectString("regex pattern")
			}
			p.consumeNewline()
			return WaitStep{Kind: WaitAppears, Target: target, Pattern: pattern, Line: line}, nil
		case TOKEN_DISAPPEARS:
			p.advance()
			p.consumeNewline()
			return WaitStep{Kind: WaitDisappears, Target: target, Line: line}, nil
		default:
			p.consumeNewline()
			return WaitStep{Kind: WaitAppears, Target: target, Line: line}, nil
		}
	}

	// "wait [for] animations to end" — TOKEN_FOR_KW (and "the") are fillers,
	// so the skipFillers() call above already consumed them; check
	// TOKEN_ANIMATIONS/TOKEN_NETWORK/TOKEN_PAGE directly instead of testing
	// for "for" itself, which can never match here again. (PT-20: a
	// preceding branch here used to test `tok.Type == TOKEN_FOR_KW` — always
	// false, since "for" is always gone by this point — leaving "network
	// idle"/"page to load" completely unconsumed and misparsed as a
	// separate, unrelated statement. Present since the very first commit,
	// not a v0.10.0 regression, despite v0.10.0 being where this surfaced.)
	// FP-13: "wait for idle" / "wait for the app to be idle" — everything has
	// stopped moving: modal/route transitions done, no pending frames,
	// animations or HTTP requests.
	if tok.Type == TOKEN_IDLE {
		p.advance()
		for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
			p.advance()
		}
		p.consumeNewline()
		return WaitStep{Kind: WaitIdle, Line: line}, nil
	}

	if tok.Type == TOKEN_ANIMATIONS {
		p.advance()
		// consume trailing words ("to end", "to finish") up to the newline
		for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
			p.advance()
		}
		p.consumeNewline()
		return WaitStep{Kind: WaitAnimations, Line: line}, nil
	}

	// "wait for network idle"
	if tok.Type == TOKEN_NETWORK {
		p.advance()
		for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
			p.advance()
		}
		p.consumeNewline()
		return WaitStep{Kind: WaitNetworkIdle, Line: line}, nil
	}

	// "wait for the page to load" / "wait for page to load"
	if tok.Type == TOKEN_PAGE {
		p.advance()
		for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
			p.advance()
		}
		p.consumeNewline()
		return WaitStep{Kind: WaitPageLoad, Line: line}, nil
	}

	// "wait N seconds"
	if tok.Type == TOKEN_INT || tok.Type == TOKEN_FLOAT {
		val, _ := strconv.ParseFloat(p.advance().Literal, 64)
		p.skipFillers() // seconds / second
		if p.peek().Type == TOKEN_SECONDS || p.peek().Type == TOKEN_SECOND {
			p.advance()
		}
		p.consumeNewline()
		return WaitStep{Kind: WaitDuration, Duration: val, Line: line}, nil
	}

	// "wait until #id appears"  — selector-based
	if tok.Type == TOKEN_ID {
		target := p.advance().Literal
		p.skipFillers()
		kind := WaitAppears
		if p.peek().Type == TOKEN_DISAPPEARS {
			kind = WaitDisappears
			p.advance()
		} else if p.peek().Type == TOKEN_APPEARS {
			p.advance()
		}
		p.consumeNewline()
		return WaitStep{Kind: kind, Target: target, Line: line}, nil
	}

	// Defensive: consume any remaining tokens before the newline so an
	// unrecognized "wait ..." phrasing never leaks leftover words as a
	// separate, misparsed statement (the same class of bug just fixed
	// above for "wait for ...").
	for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
		p.advance()
	}
	p.consumeNewline()
	return WaitStep{Kind: WaitPageLoad, Line: line}, nil
}

// ---- Conditional ----

func (p *Parser) parseConditional() (Step, error) {
	line := p.peek().Line
	p.advance() // if
	p.skipFillers()
	if p.atResponseWord("response") {
		p.advance() // response
		p.skipFillers()
		ref := p.parseResponseRef()
		chk, err := p.parseResponseCheck(line)
		if err != nil {
			return nil, err
		}
		p.consumeNewline()
		then, err := p.parseBody()
		if err != nil {
			return nil, err
		}
		var elseBody []Step
		if p.peek().Type == TOKEN_OTHERWISE {
			p.advance()
			p.consumeNewline()
			elseBody, err = p.parseBody()
			if err != nil {
				return nil, err
			}
		}
		return ConditionalStep{Response: &ResponseCond{Ref: ref, Check: chk}, Then: then, Else: elseBody, Line: line}, nil
	}
	if p.atPlatformWord() {
		p.advance() // platform
		p.skipFillers()
		t := p.advance()
		plat := strings.ToLower(t.Literal)
		if plat != "android" && plat != "ios" {
			return nil, fmt.Errorf("line %d: \"if platform\" expects android or ios, got %q", line, t.Literal)
		}
		p.consumeNewline()
		then, err := p.parseBody()
		if err != nil {
			return nil, err
		}
		var elseBody []Step
		if p.peek().Type == TOKEN_OTHERWISE {
			p.advance()
			p.consumeNewline()
			elseBody, err = p.parseBody()
			if err != nil {
				return nil, err
			}
		}
		return ConditionalStep{Platform: plat, Then: then, Else: elseBody, Line: line}, nil
	}
	leftIsText := p.peek().Type == TOKEN_STRING
	cond := p.expectString("condition text")
	p.skipFillers()
	var val *ValueCond
	if leftIsText && p.valueCheckAhead() {
		// `if "<n>" equals "3"`: a comparison of text the script holds, not a text on the screen
		var err error
		if val, err = p.parseValueCondition(cond, line); err != nil {
			return nil, err
		}
		cond = ""
	} else if p.peek().Type == TOKEN_APPEARS {
		// "appears" optional
		p.advance()
	}
	p.consumeNewline()
	then, err := p.parseBody()
	if err != nil {
		return nil, err
	}
	var elseBody []Step
	if p.peek().Type == TOKEN_OTHERWISE {
		p.advance()
		p.consumeNewline()
		elseBody, err = p.parseBody()
		if err != nil {
			return nil, err
		}
	}
	return ConditionalStep{Condition: cond, Value: val, Then: then, Else: elseBody, Line: line}, nil
}

// ---- Loop ----

func (p *Parser) parseLoop() (Step, error) {
	line := p.peek().Line
	p.advance() // repeat
	if p.peek().Type == TOKEN_UNTIL || (p.peek().Type != TOKEN_STRING && p.peekLiteral("while")) {
		return p.parseConditionalLoop(line)
	}
	count := 1
	if p.peek().Type == TOKEN_INT {
		count, _ = strconv.Atoi(p.advance().Literal)
	}
	p.skipFillers()
	if p.peek().Type == TOKEN_TIMES {
		p.advance()
	}
	p.consumeNewline()
	body, err := p.parseBody()
	if err != nil {
		return nil, err
	}
	return LoopStep{Count: count, Body: body, Line: line}, nil
}

// parseConditionalLoop parses the rest of `repeat while "X" [appears] [up to N times]`
// and `repeat until "X" [appears] [up to N times]` (the repeat keyword is consumed).
// The bound is always set: DefaultLoopMax when it is not written.
func (p *Parser) parseConditionalLoop(line int) (Step, error) {
	until := p.advance().Type == TOKEN_UNTIL
	word := "while"
	if until {
		word = "until"
	}
	p.skipFillers()
	switch p.peek().Type {
	case TOKEN_STRING, TOKEN_ID:
	default:
		return nil, fmt.Errorf("line %d: \"repeat %s\" expects a quoted text or #id condition", line, word)
	}
	leftIsText := p.peek().Type == TOKEN_STRING
	cond := p.advance().Literal
	p.skipFillers()
	var val *ValueCond
	if leftIsText && p.valueCheckAhead() {
		// `repeat until "<n>" equals "3"`: a comparison of text the script holds, checked before every iteration
		var err error
		if val, err = p.parseValueCondition(cond, line); err != nil {
			return nil, err
		}
		cond = ""
	} else if p.peek().Type == TOKEN_APPEARS {
		p.advance()
	}
	max := DefaultLoopMax
	if p.peek().Type != TOKEN_STRING && p.peekLiteral("up") {
		p.advance()
		if p.peek().Type != TOKEN_TO {
			return nil, fmt.Errorf("line %d: expected \"up to N times\"", line)
		}
		p.advance()
		if p.peek().Type != TOKEN_INT {
			return nil, fmt.Errorf("line %d: \"up to\" expects a number of times", line)
		}
		max, _ = strconv.Atoi(p.advance().Literal)
		if max < 1 {
			return nil, fmt.Errorf("line %d: \"up to %d times\": the bound must be at least 1", line, max)
		}
		p.skipFillers()
		if p.peek().Type == TOKEN_TIMES {
			p.advance()
		}
	}
	if t := p.peek(); t.Type != TOKEN_NEWLINE && t.Type != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: unexpected %q after the \"repeat %s\" condition", line, t.Literal, word)
	}
	p.consumeNewline()
	body, err := p.parseBody()
	if err != nil {
		return nil, err
	}
	return LoopStep{Condition: cond, Value: val, Until: until, Max: max, Body: body, Line: line}, nil
}

// ---- Retry ----

func (p *Parser) parseRetry() (Step, error) {
	line := p.peek().Line
	p.advance() // retry
	count := 1
	if p.peek().Type == TOKEN_INT {
		count, _ = strconv.Atoi(p.advance().Literal)
	}
	p.skipFillers()
	if p.peek().Type == TOKEN_TIMES {
		p.advance()
	}
	p.consumeNewline()
	body, err := p.parseBody()
	if err != nil {
		return nil, err
	}
	return RetryStep{Count: count, Body: body, Line: line}, nil
}

// ---- Travel ----

// parseTravel parses a GPS route/travel block:
//
//	travel to
//	  37.7749, -122.4194
//	  37.7849, -122.4094
//	over 10 seconds
//
// The waypoint list is an INDENT-delimited block of raw "lat, lng" lines
// (parseWaypoints), matching parseDartBlock's approach of hand-collecting
// lines rather than routing them through parseStep/parseBody — a bare
// coordinate isn't a recognized statement start, so the generic step parser
// doesn't apply here.
//
// The trailing "over N seconds" clause is a sibling of "travel to" at the
// same indent level, not part of the indented block — the same
// after-the-body trailing-clause shape parseTest uses for "with examples:".
// It's optional; parseTravel does not require it (0 = unspecified, and the
// executor picks a sane default).
func (p *Parser) parseTravel() (Step, error) {
	line := p.peek().Line
	p.advance() // travel
	p.skipFillers()
	p.consumeNewline()

	waypoints, err := p.parseWaypoints()
	if err != nil {
		return nil, err
	}

	duration := 0.0
	p.skipNewlines()
	if p.peek().Type == TOKEN_OVER {
		p.advance()
		if p.peek().Type == TOKEN_INT || p.peek().Type == TOKEN_FLOAT {
			duration, _ = strconv.ParseFloat(p.advance().Literal, 64)
		}
		p.skipFillers()
		if p.peek().Type == TOKEN_SECONDS || p.peek().Type == TOKEN_SECOND {
			p.advance()
		}
		p.consumeNewline()
	}

	return TravelStep{Waypoints: waypoints, Duration: duration, Line: line}, nil
}

// parseWaypoints reads an INDENT-delimited block of raw "lat, lng" lines.
func (p *Parser) parseWaypoints() ([]Waypoint, error) {
	if p.peek().Type != TOKEN_INDENT {
		return nil, nil
	}
	p.advance() // INDENT
	var points []Waypoint
	for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
		p.skipNewlines()
		if p.peek().Type == TOKEN_DEDENT || p.atEOF() {
			break
		}
		lineNo := p.peek().Line
		raw := p.parseCoordinateLine()
		parts := strings.SplitN(raw, ",", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("line %d: expected a waypoint as \"lat, lng\", got %q", lineNo, raw)
		}
		points = append(points, Waypoint{
			Lat: strings.TrimSpace(parts[0]),
			Lng: strings.TrimSpace(parts[1]),
		})
	}
	if p.peek().Type == TOKEN_DEDENT {
		p.advance() // consume DEDENT
	}
	return points, nil
}

// ---- Dart block ----

func (p *Parser) parseDartBlock() (Step, error) {
	line := p.peek().Line
	p.advance() // run
	p.skipFillers()
	if p.peek().Type == TOKEN_DART {
		p.advance()
	}
	p.skipIf(TOKEN_COLON)
	p.consumeNewline()
	// Collect raw code lines until DEDENT
	if p.peek().Type != TOKEN_INDENT {
		return DartBlock{Line: line}, nil
	}
	p.advance() // INDENT
	var lines []string
	for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
		if p.peek().Type == TOKEN_NEWLINE {
			lines = append(lines, "")
			p.advance()
			continue
		}
		// Reconstruct the line from tokens until NEWLINE
		var row []string
		for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
			t := p.advance()
			if t.Type == TOKEN_STRING {
				row = append(row, `"`+t.Literal+`"`)
			} else {
				row = append(row, t.Literal)
			}
		}
		lines = append(lines, strings.Join(row, " "))
		if p.peek().Type == TOKEN_NEWLINE {
			p.advance()
		}
	}
	if p.peek().Type == TOKEN_DEDENT {
		p.advance()
	}
	return DartBlock{Code: strings.Join(lines, "\n"), Line: line}, nil
}

// ---- Mock block ----

func (p *Parser) parseMockBlock() (Step, error) {
	line := p.peek().Line
	p.advance() // when
	// Skip everything ("the app calls") until we reach the HTTP method or a string/newline
	for {
		tt := p.peek().Type
		if tt == TOKEN_GET || tt == TOKEN_POST || tt == TOKEN_PUT || tt == TOKEN_DELETE ||
			tt == TOKEN_STRING || tt == TOKEN_NEWLINE || tt == TOKEN_EOF || tt == TOKEN_ID ||
			(tt == TOKEN_IDENT && (p.peekLiteral("patch") || p.peekLiteral("head") || p.peekLiteral("options"))) {
			break
		}
		p.advance()
	}
	// "the app calls GET /path"
	method := "GET"
	if p.peek().Type == TOKEN_GET || p.peek().Type == TOKEN_POST ||
		p.peek().Type == TOKEN_PUT || p.peek().Type == TOKEN_DELETE {
		method = strings.ToUpper(p.advance().Literal)
	} else if lit := strings.ToLower(p.peek().Literal); p.peek().Type == TOKEN_IDENT && (lit == "patch" || lit == "head" || lit == "options") {
		method = strings.ToUpper(p.advance().Literal)
	}
	path := ""
	if p.peek().Type == TOKEN_STRING {
		path = p.advance().Literal
	} else if p.peek().Type == TOKEN_IDENT {
		path = p.advance().Literal
	}
	p.consumeNewline()
	// body: respond with STATUS [and body JSON]
	status := 200
	body := ""
	delayMs := 0
	fail := false
	if p.peek().Type == TOKEN_INDENT {
		p.advance()
		if p.peek().Type == TOKEN_RESPOND {
			p.advance()
			p.skipFillers()
			if p.peek().Type == TOKEN_WITH {
				p.advance()
			}
			if p.peek().Type == TOKEN_INT {
				status, _ = strconv.Atoi(p.advance().Literal)
			} else if p.peek().Type == TOKEN_NETWORK {
				// respond with network failure: the connection is dropped instead of answered
				p.advance()
				p.skipFillers()
				if p.peekLiteral("failure") {
					p.advance()
				}
				fail = true
			}
			p.skipFillers()
			if p.peek().Type == TOKEN_AND {
				p.advance()
			}
			if p.peek().Type == TOKEN_BODY {
				p.advance()
			}
			if p.peek().Type == TOKEN_STRING {
				body = p.advance().Literal
			}
			// after N seconds: the answer (or the failure) comes late
			if p.peekLiteral("after") && p.peekAt(1).Type == TOKEN_INT {
				p.advance()
				secs, _ := strconv.Atoi(p.advance().Literal)
				delayMs = secs * 1000
				if p.peekLiteral("seconds") || p.peekLiteral("second") {
					p.advance()
				} else if p.peekLiteral("ms") || p.peekLiteral("milliseconds") {
					delayMs = secs
					p.advance()
				}
			}
		}
		p.consumeNewline()
		if p.peek().Type == TOKEN_DEDENT {
			p.advance()
		}
	}
	return MockBlock{Method: method, Path: path, Status: status, Body: body, DelayMs: delayMs, Fail: fail, Line: line}, nil
}

// ---- Recipe call ----

func (p *Parser) parseRecipeCall() (Step, error) {
	line := p.peek().Line
	// collect idents / strings until newline
	var parts, numParts []string
	var args, numArgs []string
	var named []NamedArg
	hasNum := false
	for p.peek().Type != TOKEN_NEWLINE && !p.atEOF() && p.peek().Type != TOKEN_DEDENT {
		tok := p.advance()
		switch tok.Type {
		case TOKEN_ARGNAME:
			// FP-260: NAME="value" / NAME=3; the lexer only makes the token when a string or a number follows
			val := p.advance()
			for _, n := range named {
				if n.Name == tok.Literal {
					return nil, fmt.Errorf("line %d: the argument %s is given twice in this recipe call", line, tok.Literal)
				}
			}
			named = append(named, NamedArg{Name: tok.Literal, Value: val.Literal})
		case TOKEN_STRING:
			args = append(args, tok.Literal)
			numArgs = append(numArgs, tok.Literal)
			parts = append(parts, "<arg>")
			numParts = append(numParts, "<arg>")
		case TOKEN_INT:
			// A bare number is part of the recipe's name ("step 2 of onboarding") or
			// an argument (`increment counter "x" 3`): keep both readings.
			hasNum = true
			numArgs = append(numArgs, tok.Literal)
			parts = append(parts, strings.ToLower(tok.Literal))
			numParts = append(numParts, "<arg>")
		default:
			parts = append(parts, strings.ToLower(tok.Literal))
			numParts = append(numParts, strings.ToLower(tok.Literal))
		}
	}
	p.consumeNewline()
	rc := RecipeCall{Name: strings.Join(parts, " "), Args: args, Named: named, Line: line}
	if hasNum {
		rc.NumName, rc.NumArgs = strings.Join(numParts, " "), numArgs
	}
	return rc, nil
}

// ---- Examples block ----

func (p *Parser) parseExamples() (*ExamplesBlock, error) {
	line := p.peek().Line
	if p.peek().Type != TOKEN_INDENT {
		return nil, fmt.Errorf("line %d: expected indented examples table", line)
	}
	p.advance() // INDENT
	ex := &ExamplesBlock{Line: line}
	// Header row
	headerDone := false
	for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
		p.skipNewlines()
		if p.peek().Type == TOKEN_DEDENT {
			break
		}
		var cells []string
		for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
			tok := p.advance()
			if tok.Type == TOKEN_STRING {
				cells = append(cells, tok.Literal)
			} else if tok.Type != TOKEN_NEWLINE {
				cells = append(cells, tok.Literal)
			}
		}
		if p.peek().Type == TOKEN_NEWLINE {
			p.advance()
		}
		if len(cells) == 0 {
			continue
		}
		if !headerDone {
			ex.Headers = cells
			headerDone = true
		} else {
			ex.Rows = append(ex.Rows, cells)
		}
	}
	if p.peek().Type == TOKEN_DEDENT {
		p.advance()
	}
	return ex, nil
}

// ---- Selector parsing ----

func (p *Parser) parseSelector() Selector {
	p.skipFillers()
	tok := p.peek()

	// Ordinal: "1st", "2nd"
	if tok.Type == TOKEN_ORDINAL {
		p.advance()
		p.skipFillers()
		text := ""
		match := p.parseMatchMode()
		if p.peek().Type == TOKEN_STRING {
			text = p.advance().Literal
		} else if p.peek().Type == TOKEN_ID {
			// PT-26: "1st #card_id" — an id-selector combined with an
			// ordinal. Literal keeps its "#" prefix; the Dart-side finder
			// checks for that prefix to decide whether to match by key
			// instead of by text (mirroring the plain "id" selector kind).
			text = p.advance().Literal
		} else if p.peek().Type == TOKEN_IDENT {
			text = p.advance().Literal
		}
		ord := parseOrdinal(tok.Literal)
		// "in the 'Container' list"
		container := ""
		if p.peek().Type == TOKEN_IN {
			p.advance()
			p.skipFillers()
			if p.peek().Type == TOKEN_STRING {
				container = p.advance().Literal
			}
		}
		_ = container
		return Selector{Kind: SelectorOrdinal, Text: text, Ordinal: ord, Match: match}
	}

	// FP-258: `exact "Item 1"` / `regex "Item \\d+"` before a quoted text says how it is compared.
	match := p.parseMatchMode()
	tok = p.peek()

	// #id selector, alone or scoped (FP-173): #id in "List", #id below "Title", #id containing "Name"
	if tok.Type == TOKEN_ID {
		p.advance()
		if sel, ok := p.parseScopedSuffix(strings.TrimPrefix(tok.Literal, "#"), true, false); ok {
			return sel
		}
		return Selector{Kind: SelectorID, Text: tok.Literal}
	}

	// Quoted string
	if tok.Type == TOKEN_STRING {
		p.advance()
		text := tok.Literal
		// "in the 'Container'"
		if p.peek().Type == TOKEN_IN {
			p.advance()
			p.skipFillers()
			if p.peek().Type == TOKEN_STRING {
				container := p.advance().Literal
				sel := Selector{Kind: SelectorPositional, Text: text, Container: container, Match: match}
				p.parseScopeChain(&sel)
				return sel
			}
			if p.peek().Type == TOKEN_ID {
				container := strings.TrimPrefix(p.advance().Literal, "#")
				sel := Selector{Kind: SelectorPositional, Text: text, Container: container, RefID: true, Match: match}
				p.parseScopeChain(&sel)
				return sel
			}
		}
		if sel, ok := p.parseScopedSuffix(text, false, true); ok {
			sel.Match = match
			return sel
		}
		return Selector{Kind: SelectorText, Text: text, Match: match}
	}

	// Bare ident (widget type or keyword)
	if tok.Type == TOKEN_IDENT {
		p.advance()
		return Selector{Kind: SelectorType, Text: tok.Literal}
	}

	// Fallback
	return Selector{Kind: SelectorText, Text: ""}
}

// parseActionSelector reads the selector of an action step and then the state the widget has to be in, if one is written (FP-259): `tap "Save" enabled`,
// `tap #agree checked`, `type "x" into "Email" focused`. Only the actions that act on one widget use it: `see` keeps its own `is <state>` check, which asserts
// instead of filtering.
func (p *Parser) parseActionSelector() Selector {
	sel := p.parseSelector()
	p.parseStateFilter(&sel)
	return sel
}

// parseStateFilter reads one state word (enabled, disabled, checked, focused, selected, filled, empty) that follows a selector into sel.State, and consumes
// nothing when the next token is not one. Before FP-259 such a word after an action's selector was a stray recipe call (an error at lint), so no script that
// worked reads differently.
func (p *Parser) parseStateFilter(sel *Selector) {
	if sel.State != "" {
		return
	}
	state := ""
	switch p.peek().Type {
	case TOKEN_ENABLED:
		state = "enabled"
	case TOKEN_DISABLED:
		state = "disabled"
	case TOKEN_CHECKED:
		state = "checked"
	case TOKEN_FOCUSED:
		state = "focused"
	case TOKEN_IDENT:
		switch strings.ToLower(p.peek().Literal) {
		case "selected", "filled", "empty":
			state = strings.ToLower(p.peek().Literal)
		}
	}
	if state == "" {
		return
	}
	p.advance()
	sel.State = state
}

// atMatchMode reports whether the next tokens are a match mode word (`exact` or `regex`) followed by a quoted text. Consumes nothing.
func (p *Parser) atMatchMode() bool {
	t := p.peek()
	if t.Type != TOKEN_IDENT || p.peekAt(1).Type != TOKEN_STRING {
		return false
	}
	switch strings.ToLower(t.Literal) {
	case MatchExact, MatchRegex:
		return true
	}
	return false
}

// atTargetStart reports whether the next token starts the target of a type, swipe or scroll step: a quoted text, an #id, or a match mode word and a quoted text.
func (p *Parser) atTargetStart() bool {
	return p.peek().Type == TOKEN_STRING || p.peek().Type == TOKEN_ID || p.atMatchMode()
}

// parseMatchMode reads the word before a quoted text that says how it is compared (FP-258): `exact` (the whole text) or `regex` (a regular expression that
// must match the whole text). It consumes the word only when a quoted text follows it, so a widget type or a recipe word that happens to be spelled
// `regex` or `exact` reads as it always did. It returns "" and consumes nothing otherwise.
func (p *Parser) parseMatchMode() string {
	if !p.atMatchMode() {
		return ""
	}
	t := p.peek()
	switch strings.ToLower(t.Literal) {
	case MatchExact:
		p.advance()
		return MatchExact
	case MatchRegex:
		p.advance()
		return MatchRegex
	}
	return ""
}

// parseScopeRef reads the quoted text or #id that is the operand of a scope, after any filler words. It returns false and consumes nothing else when neither follows.
func (p *Parser) parseScopeRef() (ScopeRef, bool) {
	p.skipFillers()
	switch p.peek().Type {
	case TOKEN_STRING:
		return ScopeRef{Text: p.advance().Literal}, true
	case TOKEN_ID:
		return ScopeRef{Text: strings.TrimPrefix(p.advance().Literal, "#"), ID: true}, true
	}
	return ScopeRef{}, false
}

// parseScopeChain reads the further containers of a positional selector (FP-241): `"Buy" in #row in #list`. Each `in` counts only when a quoted text or an #id
// follows, so `see "x" in "Page" in webview` and every line that has no second container read as they always did.
func (p *Parser) parseScopeChain(sel *Selector) {
	for p.peek().Type == TOKEN_IN {
		saved := p.pos
		p.advance()
		r, ok := p.parseScopeRef()
		if !ok {
			p.pos = saved
			return
		}
		sel.Ancestors = sel.Ancestors.With(r)
	}
}

// parseScopeAlso reads the further operands of a containing selector (FP-241): `#card containing "A" and "B"`. An `and` counts only when a quoted text or an
// #id follows it, so a line that continues with any other `and` reads as it always did.
func (p *Parser) parseScopeAlso(sel *Selector) {
	for p.peek().Type == TOKEN_AND {
		saved := p.pos
		p.advance()
		r, ok := p.parseScopeRef()
		if !ok {
			p.pos = saved
			return
		}
		sel.Also = sel.Also.With(r)
	}
}

// parseScopedSuffix reads what may follow a selector's first operand (FP-173): `in <ref>`, `below|above|left of|right of <ref>` or `containing <ref>`, where <ref> is a
// quoted text or an #id. It returns ok false and consumes nothing when the tokens are not one of these forms with a ref, so `see #x in webview` and `... below 5 ms`
// read as they always have. relationalOnly is set for a quoted first operand, whose `in` form is read by the caller.
func (p *Parser) parseScopedSuffix(text string, targetID, relationalOnly bool) (Selector, bool) {
	saved := p.pos
	restore := func() (Selector, bool) { p.pos = saved; return Selector{}, false }
	ref := func() (string, bool, bool) {
		p.skipFillers()
		switch p.peek().Type {
		case TOKEN_STRING:
			return p.advance().Literal, false, true
		case TOKEN_ID:
			return strings.TrimPrefix(p.advance().Literal, "#"), true, true
		}
		return "", false, false
	}
	sel := Selector{Text: text, TargetID: targetID}
	t := p.peek()
	switch {
	case t.Type == TOKEN_IN && !relationalOnly:
		p.advance()
		c, isID, ok := ref()
		if !ok {
			return restore()
		}
		sel.Kind, sel.Container, sel.RefID = SelectorPositional, c, isID
		p.parseScopeChain(&sel)
		return sel, true
	case t.Type == TOKEN_IDENT && strings.EqualFold(t.Literal, "containing"):
		p.advance()
		c, isID, ok := ref()
		if !ok {
			return restore()
		}
		sel.Kind, sel.Anchor, sel.RefID = SelectorContaining, c, isID
		p.parseScopeAlso(&sel)
		return sel, true
	case t.Type == TOKEN_BELOW, t.Type == TOKEN_ABOVE, t.Type == TOKEN_LEFT, t.Type == TOKEN_RIGHT:
		p.advance()
		switch t.Type {
		case TOKEN_BELOW:
			sel.Relation = "below"
		case TOKEN_ABOVE:
			sel.Relation = "above"
		case TOKEN_LEFT:
			p.skipIf(TOKEN_OF)
			sel.Relation = "left_of"
		case TOKEN_RIGHT:
			p.skipIf(TOKEN_OF)
			sel.Relation = "right_of"
		}
		c, isID, ok := ref()
		if !ok {
			if relationalOnly {
				// The behaviour before FP-173: a relation word with no anchor still makes a relational selector, and the lint reports the missing anchor.
				sel.Kind = SelectorRelational
				return sel, true
			}
			return restore()
		}
		sel.Kind, sel.Anchor, sel.RefID = SelectorRelational, c, isID
		return sel, true
	}
	return Selector{}, false
}

// swipeSlotAccepts reports whether a token may stand where a swipe's direction goes. Left and right have tokens of their own, and up and
// down are words. A quoted name, an #id, over or the end of the line may come there instead of a direction.
func swipeSlotAccepts(t Token) bool {
	switch t.Type {
	case TOKEN_LEFT, TOKEN_RIGHT, TOKEN_STRING, TOKEN_ID, TOKEN_OVER, TOKEN_NEWLINE, TOKEN_DEDENT, TOKEN_EOF:
		return true
	case TOKEN_IDENT:
		switch strings.ToLower(t.Literal) {
		case "up", "down":
			return true
		}
	}
	return false
}

func (p *Parser) parseDirection() SwipeDirection {
	tok := p.peek()
	switch strings.ToLower(tok.Literal) {
	case "up":
		p.advance()
		return SwipeUp
	case "down":
		p.advance()
		return SwipeDown
	case "left":
		p.advance()
		return SwipeLeft
	case "right":
		p.advance()
		return SwipeRight
	}
	return SwipeDown
}

// ---- Helpers ----

func (p *Parser) peek() Token {
	if p.pos >= len(p.tokens) {
		return Token{Type: TOKEN_EOF}
	}
	return p.tokens[p.pos]
}

func (p *Parser) peekAt(n int) Token {
	if p.pos+n >= len(p.tokens) {
		return Token{Type: TOKEN_EOF}
	}
	return p.tokens[p.pos+n]
}

func (p *Parser) advance() Token {
	tok := p.peek()
	p.pos++
	return tok
}

func (p *Parser) atEOF() bool {
	return p.peek().Type == TOKEN_EOF
}

func (p *Parser) expect(tt TokenType) Token {
	tok := p.advance()
	if tok.Type != tt {
		// soft mismatch — just return what we got
	}
	return tok
}

func (p *Parser) expectString(context string) string {
	// Accept either a quoted string, a bare ident, or a #id as a string value
	tok := p.peek()
	if tok.Type == TOKEN_STRING {
		p.advance()
		return tok.Literal
	}
	if tok.Type == TOKEN_IDENT {
		p.advance()
		return tok.Literal
	}
	if tok.Type == TOKEN_ID {
		p.advance()
		return tok.Literal
	}
	_ = context
	return ""
}

func (p *Parser) skipFillers() {
	for IsFiller(p.peek().Type) {
		p.advance()
	}
}

func (p *Parser) skipNewlines() {
	for p.peek().Type == TOKEN_NEWLINE {
		p.advance()
	}
}

func (p *Parser) skipIf(tt TokenType) {
	if p.peek().Type == tt {
		p.advance()
	}
}

func (p *Parser) consumeNewline() {
	for p.peek().Type == TOKEN_NEWLINE {
		p.advance()
	}
}

func (p *Parser) peekLiteral(lit string) bool {
	return strings.ToLower(p.peek().Literal) == lit
}

func (p *Parser) peekSeq(types ...TokenType) bool {
	for i, tt := range types {
		if p.pos+i >= len(p.tokens) {
			return false
		}
		if p.tokens[p.pos+i].Type != tt {
			return false
		}
	}
	return true
}

func parseOrdinal(s string) int {
	// strip suffix
	num := strings.TrimRight(s, "stndrh")
	n, _ := strconv.Atoi(num)
	return n
}

// ---- New E2E command parsers (v0.4.0) ----

func (p *Parser) parseActionKill() (Step, error) {
	line := p.peek().Line
	p.advance() // kill
	p.skipFillers()
	// skip "app" if present
	if p.peek().Type == TOKEN_APP {
		p.advance()
	}
	appID := p.optionalAppID() // FP-178: `kill the app "com.other.app"`
	p.consumeNewline()
	return ActionStep{Verb: VerbKill, AppID: appID, Line: line}, nil
}

func (p *Parser) parseActionCopy() (Step, error) {
	line := p.peek().Line
	p.advance() // copy
	p.skipFillers()
	if step, err := p.tryCopyText(line); step != nil || err != nil {
		return step, err
	}
	text := ""
	if p.peek().Type == TOKEN_STRING {
		text = p.advance().Literal
	}
	p.skipFillers()
	// skip "to", "clipboard" etc.
	for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbCopyClipboard, Text: text, Line: line}, nil
}

func (p *Parser) parseActionPaste() (Step, error) {
	line := p.peek().Line
	p.advance() // paste
	p.skipFillers()
	// skip "from", "clipboard" etc.
	for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbPasteClipboard, Line: line}, nil
}

func (p *Parser) parseActionSetLocation() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "set location"
	p.skipFillers()
	raw := p.parseCoordinateLine()
	return ActionStep{Verb: VerbSetLocation, Name: raw, Line: line}, nil
}

// parseActionSetLanguage handles: set language "de" / set language "pt-BR" / set language "system"
func (p *Parser) parseActionSetLanguage() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "set language"
	p.skipFillers()
	if p.peek().Type != TOKEN_STRING {
		return nil, fmt.Errorf("line %d: expected a language tag (quoted string, e.g. \"de\" or \"pt-BR\") after set language", line)
	}
	tag := p.peek().Literal
	p.advance()
	p.consumeNewline()
	return ActionStep{Verb: VerbSetLanguage, Name: tag, Line: line}, nil
}

// appearanceModes are the values `set appearance` takes. auto is accepted on every platform here; the run refuses it
// on iOS, because the parser does not know which device the test runs on.
var appearanceModes = map[string]bool{"light": true, "dark": true, "auto": true}

// parseActionSetAppearance handles: set appearance dark / set appearance to light / set appearance "auto"
func (p *Parser) parseActionSetAppearance() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "set appearance"
	p.skipFillers()
	tok := p.peek()
	if (tok.Type != TOKEN_STRING && tok.Type != TOKEN_IDENT) || !appearanceModes[tok.Literal] {
		return nil, fmt.Errorf("line %d: expected light, dark or auto after set appearance", line)
	}
	p.advance()
	p.consumeNewline()
	return ActionStep{Verb: VerbSetAppearance, Name: tok.Literal, Line: line}, nil
}

// airplaneStates are the values `set airplane mode` takes. "on" is a filler-class keyword in the lexer, so the value is
// read directly, without skipping fillers first.
var airplaneStates = map[string]bool{"on": true, "off": true}

// parseActionSetAirplaneMode handles: set airplane mode on / set airplane mode to off / set airplane mode "on"
func (p *Parser) parseActionSetAirplaneMode() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "set airplane mode"
	if p.peek().Type == TOKEN_TO {
		p.advance()
	}
	tok := p.peek()
	if (tok.Type != TOKEN_STRING && tok.Type != TOKEN_IDENT && tok.Type != TOKEN_ON_KW) || !airplaneStates[tok.Literal] {
		return nil, fmt.Errorf("line %d: expected on or off after set airplane mode", line)
	}
	p.advance()
	p.consumeNewline()
	return ActionStep{Verb: VerbSetAirplaneMode, Name: tok.Literal, Line: line}, nil
}

// parseActionSetDarkMode handles the Maestro spelling of set appearance (FP-255): set dark mode on / set dark mode to off.
// It produces the step `set appearance dark` or `set appearance light`, so nothing downstream knows the spelling.
func (p *Parser) parseActionSetDarkMode() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "set dark mode"
	if p.peek().Type == TOKEN_TO {
		p.advance()
	}
	tok := p.peek()
	if (tok.Type != TOKEN_STRING && tok.Type != TOKEN_IDENT && tok.Type != TOKEN_ON_KW) || !airplaneStates[tok.Literal] {
		return nil, fmt.Errorf("line %d: expected on or off after set dark mode", line)
	}
	p.advance()
	if next := p.peek(); next.Type != TOKEN_NEWLINE && next.Type != TOKEN_EOF && next.Type != TOKEN_DEDENT {
		return nil, fmt.Errorf("line %d: unexpected %q after set dark mode", line, next.Literal)
	}
	p.consumeNewline()
	mode := "light"
	if tok.Literal == "on" {
		mode = "dark"
	}
	return ActionStep{Verb: VerbSetAppearance, Name: mode, Line: line}, nil
}

// parseActionSetOrientation handles the Maestro spelling of rotate (FP-255): set orientation landscape / set orientation to
// "reverse-portrait". It produces the same step as `rotate`, whose value the run checks; here a value is required, because
// `rotate` alone means portrait but `set orientation` alone is almost certainly an unfinished line.
func (p *Parser) parseActionSetOrientation() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "set orientation"
	p.skipFillers()
	tok := p.peek()
	if tok.Type != TOKEN_IDENT && tok.Type != TOKEN_STRING {
		return nil, fmt.Errorf("line %d: expected an orientation (portrait, landscape, reverse-portrait or reverse-landscape) after set orientation", line)
	}
	p.advance()
	if next := p.peek(); next.Type != TOKEN_NEWLINE && next.Type != TOKEN_EOF && next.Type != TOKEN_DEDENT {
		return nil, fmt.Errorf("line %d: unexpected %q after set orientation", line, next.Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbRotate, Name: strings.ToLower(tok.Literal), Line: line}, nil
}

// parseActionSetFontScale handles: set font scale 1.3 / set font scale to "1.5" / set font scale accessibility-large (FP-255).
// The value is an Android factor (0.5 to 3.0) or an iOS content size category; which one fits is checked when the step runs,
// because the parser does not know the device. A number may be written bare or quoted.
func (p *Parser) parseActionSetFontScale() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "set font scale"
	p.skipFillers()
	tok := p.peek()
	if tok.Type != TOKEN_INT && tok.Type != TOKEN_FLOAT && tok.Type != TOKEN_STRING && tok.Type != TOKEN_IDENT {
		return nil, fmt.Errorf("line %d: expected a factor such as 1.3 or an iOS content size such as accessibility-large after set font scale", line)
	}
	p.advance()
	if next := p.peek(); next.Type != TOKEN_NEWLINE && next.Type != TOKEN_EOF && next.Type != TOKEN_DEDENT {
		return nil, fmt.Errorf("line %d: unexpected %q after set font scale", line, next.Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbSetFontScale, Name: tok.Literal, Line: line}, nil
}

// parseActionBareDevice handles the device steps that take no argument: toggle appearance, toggle airplane mode and
// stop recording. Anything after the words is an error, so a typo such as `toggle appearance dark` is not dropped.
func (p *Parser) parseActionBareDevice(verb ActionVerb) (Step, error) {
	tok := p.peek()
	p.advance() // the compound words
	if next := p.peek(); next.Type != TOKEN_NEWLINE && next.Type != TOKEN_EOF && next.Type != TOKEN_DEDENT {
		return nil, fmt.Errorf("line %d: %s takes no argument, found %q", tok.Line, tok.Literal, next.Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: verb, Line: tok.Line}, nil
}

// parseActionStartRecording handles: start recording / start recording "login-flow". The optional name is the stem of the
// video file; without one the file is named after the test.
func (p *Parser) parseActionStartRecording() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "start recording"
	name := ""
	if p.peek().Type == TOKEN_STRING {
		name = p.peek().Literal
		p.advance()
	}
	if next := p.peek(); next.Type != TOKEN_NEWLINE && next.Type != TOKEN_EOF && next.Type != TOKEN_DEDENT {
		return nil, fmt.Errorf("line %d: expected an optional quoted name after start recording, found %q", line, next.Literal)
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbStartRecording, Name: name, Line: line}, nil
}

// parseCoordinateLine consumes all remaining tokens up to the next NEWLINE
// (or DEDENT/EOF) and rebuilds them into a single "lat,lng" string,
// preserving negative signs and decimal points — the lexer emits "-", ",",
// and digit groups as separate TOKEN_IDENT/TOKEN_INT/TOKEN_FLOAT tokens, so
// they need to be glued back together in source order. Shared by
// parseActionSetLocation (single-point `set location lat, lng`) and
// parseWaypoints (each line of a `travel to` block uses the exact same
// coordinate syntax).
func (p *Parser) parseCoordinateLine() string {
	var parts []string
	for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF && p.peek().Type != TOKEN_DEDENT {
		parts = append(parts, p.advance().Literal)
	}
	p.consumeNewline()

	raw := ""
	for i, part := range parts {
		if part == "," {
			raw += ","
		} else if part == "-" {
			raw += "-"
		} else if len(raw) > 0 && raw[len(raw)-1] == ',' {
			raw += part
		} else if len(raw) > 0 && raw[len(raw)-1] == '-' {
			raw += part
		} else if i == 0 {
			raw += part
		} else {
			raw += "," + part
		}
	}
	return strings.TrimSpace(raw)
}

// parseActionAddMedia parses: add media "path/to/file.jpg"
func (p *Parser) parseActionAddMedia() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "add media"
	p.skipFillers()
	path := p.expectString("file path to add")
	p.consumeNewline()
	return ActionStep{Verb: VerbAddMedia, Name: path, Line: line}, nil
}

func (p *Parser) parseActionVerifyBrowser() (Step, error) {
	line := p.peek().Line
	p.advance() // compound "verify external browser"
	p.skipFillers()
	// skip trailing words like "opened"
	for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbVerifyBrowser, Line: line}, nil
}

func (p *Parser) parseHTTPCall() (Step, error) {
	line := p.peek().Line
	p.advance() // call
	p.skipFillers()

	// Parse HTTP method
	method := "GET"
	switch p.peek().Type {
	case TOKEN_GET:
		method = "GET"
		p.advance()
	case TOKEN_POST:
		method = "POST"
		p.advance()
	case TOKEN_PUT:
		method = "PUT"
		p.advance()
	case TOKEN_DELETE:
		method = "DELETE"
		p.advance()
	default:
		if lit := strings.ToLower(p.peek().Literal); p.peek().Type == TOKEN_IDENT && (lit == "patch" || lit == "head" || lit == "options") {
			method = strings.ToUpper(p.advance().Literal)
		}
	}
	p.skipFillers()

	// Parse URL
	url := ""
	if p.peek().Type == TOKEN_STRING {
		url = p.advance().Literal
	}

	step := HTTPCallStep{Method: method, URL: url, Line: line}
	hasBody := false
	// Parts: `with body "..."`, `with header "Name: value"`, `with field "name" "value"`, `with file "name" "path"`,
	// `and store json "path" as name`; `and` or `with` before each, in any order.
	for {
		p.skipFillers()
		if p.peek().Type != TOKEN_WITH && p.peek().Type != TOKEN_AND {
			break
		}
		p.advance()
		p.skipFillers()
		switch {
		case p.peek().Type == TOKEN_BODY || p.peek().Type == TOKEN_STRING:
			if p.peek().Type == TOKEN_BODY {
				p.advance()
				p.skipFillers()
			}
			if p.peek().Type != TOKEN_STRING {
				return nil, fmt.Errorf("line %d: expected a quoted body after \"body\" (call POST \"url\" with body \"{}\")", line)
			}
			if hasBody {
				return nil, fmt.Errorf("line %d: a call has one body", line)
			}
			hasBody = true
			step.Body = p.advance().Literal
		case p.peekLiteral("header") && p.peek().Type != TOKEN_STRING:
			p.advance()
			p.skipFillers()
			if p.peek().Type != TOKEN_STRING {
				return nil, fmt.Errorf("line %d: expected a quoted \"Name: value\" after \"header\" (call GET \"url\" with header \"Accept: text/plain\")", line)
			}
			h := p.advance().Literal
			if i := strings.Index(h, ":"); i < 1 || strings.TrimSpace(h[:i]) == "" {
				return nil, fmt.Errorf("line %d: a header is written \"Name: value\", got a header without a name or a colon", line)
			}
			step.Headers = append(step.Headers, h)
		case (p.peekLiteral("field") || p.peekLiteral("file")) && p.peek().Type != TOKEN_STRING:
			isFile := p.peekLiteral("file")
			word := strings.ToLower(p.advance().Literal)
			p.skipFillers()
			if p.peek().Type != TOKEN_STRING {
				return nil, fmt.Errorf("line %d: expected the form field name in quotes after %q (call POST \"url\" with %s \"name\" \"...\")", line, word, word)
			}
			name := p.advance().Literal
			p.skipFillers()
			if p.peek().Type != TOKEN_STRING {
				what := "the value"
				if isFile {
					what = "the path of the file"
				}
				return nil, fmt.Errorf("line %d: expected %s in quotes after the %s name %q", line, what, word, name)
			}
			step.Form = append(step.Form, CallField{Name: name, Value: p.advance().Literal, File: isFile})
		case p.peek().Type == TOKEN_STORE:
			p.advance()
			p.skipFillers()
			if !p.peekLiteral("json") || p.peek().Type == TOKEN_STRING {
				return nil, fmt.Errorf("line %d: expected json \"path\" after store (call GET \"url\" and store json \"data.id\" as id)", line)
			}
			p.advance()
			p.skipFillers()
			if p.peek().Type != TOKEN_STRING {
				return nil, fmt.Errorf("line %d: expected a quoted JSON path after \"json\"", line)
			}
			path := p.advance().Literal
			p.skipFillers()
			if p.peek().Type == TOKEN_AS {
				p.advance()
			}
			p.skipFillers()
			if p.peek().Type != TOKEN_IDENT && p.peek().Type != TOKEN_STRING {
				return nil, fmt.Errorf("line %d: expected a variable name after \"as\"", line)
			}
			step.Stores = append(step.Stores, CallStore{Path: path, Var: p.advance().Literal})
		default:
			return nil, fmt.Errorf("line %d: after \"with\" or \"and\" a call takes body, header, field, file or store json (got %q)", line, p.peek().Literal)
		}
	}
	if hasBody && len(step.Form) > 0 {
		return nil, fmt.Errorf("line %d: a call sends a body or form parts (field, file), not both", line)
	}

	p.consumeNewline()
	return step, nil
}

// ---- Composite test parsers ----

// parseCompositeTest parses a "composite test ..." definition.
// Syntax:
//
//	composite test "name"
//	  devices            (optional block)
//	    A: iPhone 15 Simulator
//	    B: Pixel 9 Emulator
//	  A:
//	    tap "Login"
//	  B:
//	    tap "Login"
//	  sync "both logged in"
//	  ...
func (p *Parser) parseCompositeTest() (CompositeTestDef, error) {
	line := p.peek().Line
	p.advance() // consume TOKEN_COMPOSITE
	p.skipIf(TOKEN_TEST)
	name := p.expectString("composite test name")

	var tags []string
	for p.peek().Type == TOKEN_IDENT && strings.HasPrefix(p.peek().Literal, "@") {
		tags = append(tags, strings.TrimPrefix(p.advance().Literal, "@"))
	}
	p.consumeNewline()

	if p.peek().Type != TOKEN_INDENT {
		return CompositeTestDef{Name: name, Tags: tags, Line: line}, nil
	}
	p.advance() // consume INDENT

	// Optional "devices" block — detected by the literal "devices" at this indent level.
	var decls []DeviceDecl
	if strings.ToLower(p.peek().Literal) == "devices" {
		p.advance() // consume "devices"
		p.skipIf(TOKEN_COLON)
		p.consumeNewline()
		if p.peek().Type == TOKEN_INDENT {
			p.advance() // INDENT into device declarations
			for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
				p.skipNewlines()
				if p.peek().Type == TOKEN_DEDENT || p.atEOF() {
					break
				}
				// Any token followed by COLON is a device declaration.
				if p.pos+1 < len(p.tokens) && p.tokens[p.pos+1].Type == TOKEN_COLON {
					alias := p.advance().Literal
					p.advance() // COLON
					// Collect the rest of the line as the optional target.
					var parts []string
					for p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
						parts = append(parts, p.advance().Literal)
					}
					p.consumeNewline()
					decls = append(decls, DeviceDecl{
						Alias:  alias,
						Target: strings.Join(parts, " "),
						Line:   line,
					})
				} else {
					p.advance()
				}
			}
			if p.peek().Type == TOKEN_DEDENT {
				p.advance()
			}
		}
	}

	body, err := p.parseCompositeBody()
	if err != nil {
		return CompositeTestDef{}, err
	}

	if p.peek().Type == TOKEN_DEDENT {
		p.advance()
	}

	return CompositeTestDef{Name: name, Tags: tags, Devices: decls, Body: body, Line: line}, nil
}

// parseCompositeBody parses the step body of a composite test. Already inside
// the INDENT block. Produces DeviceStep and SyncStep nodes interleaved.
func (p *Parser) parseCompositeBody() ([]Step, error) {
	var steps []Step
	for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
		p.skipNewlines()
		if p.peek().Type == TOKEN_DEDENT || p.atEOF() {
			break
		}

		tok := p.peek()

		// sync "label" — cross-device barrier
		if tok.Type == TOKEN_SYNC {
			p.advance()
			label := p.expectString("sync label")
			p.consumeNewline()
			steps = append(steps, SyncStep{Label: label, Line: tok.Line})
			continue
		}

		// <ALIAS>: device block — any token immediately followed by COLON.
		if p.pos+1 < len(p.tokens) && p.tokens[p.pos+1].Type == TOKEN_COLON {
			alias := p.advance().Literal
			p.advance() // COLON
			p.consumeNewline()
			if p.peek().Type == TOKEN_INDENT {
				p.advance() // INDENT into device steps
				for p.peek().Type != TOKEN_DEDENT && !p.atEOF() {
					p.skipNewlines()
					if p.peek().Type == TOKEN_DEDENT || p.atEOF() {
						break
					}
					inner, err := p.parseStep()
					if err != nil {
						return nil, err
					}
					if inner != nil {
						steps = append(steps, DeviceStep{Alias: alias, Step: inner, Line: inner.GetLine()})
					}
				}
				if p.peek().Type == TOKEN_DEDENT {
					p.advance()
				}
			}
			continue
		}

		// Skip unknown tokens at composite body level.
		p.advance()
	}
	return steps, nil
}

// parseStore parses: store "value" as varName
func (p *Parser) parseStore() (Step, error) {
	line := p.peek().Line
	p.advance() // store
	p.skipFillers()
	if p.atResponseWord("response") {
		return p.parseStoreResponse(line)
	}
	if step, err := p.tryStoreWebView(line); step != nil || err != nil {
		return step, err
	}
	if step, err := p.tryStoreText(line); step != nil || err != nil {
		return step, err
	}
	value := p.expectString("value to store")
	p.skipFillers()
	if p.peek().Type == TOKEN_AS {
		p.advance()
	}
	p.skipFillers()
	varName := ""
	if p.peek().Type == TOKEN_IDENT || p.peek().Type == TOKEN_STRING {
		varName = p.advance().Literal
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbStore, Text: value, Name: varName, Line: line}, nil
}

// parseActionRead parses: read "<query>" with ai into <var>
// Unlike "see", there is no non-AI form — "with ai" is mandatory.
func (p *Parser) parseActionRead() (Step, error) {
	line := p.peek().Line
	p.advance() // read
	p.skipFillers()
	query := p.expectString("text to read")
	p.skipFillers()

	if !p.checkWithAI() {
		return nil, fmt.Errorf(`line %d: "read ... into <var>" requires "with ai" — there is no non-AI equivalent`, line)
	}

	// Note: no skipFillers() here — TOKEN_INTO is itself a filler word
	// (see fillerWords in token.go), so skipping fillers before checking
	// for it would silently consume it.
	if p.peek().Type != TOKEN_INTO {
		return nil, fmt.Errorf(`line %d: expected "into <variable>" after "read %q with ai"`, line, query)
	}
	p.advance()
	p.skipFillers()

	varName := ""
	if p.peek().Type == TOKEN_IDENT || p.peek().Type == TOKEN_STRING {
		varName = p.advance().Literal
	}
	if varName == "" {
		return nil, fmt.Errorf(`line %d: expected a variable name after "into"`, line)
	}

	opt := p.checkOptional()
	p.consumeNewline()
	return ActionStep{Verb: VerbReadWithAI, Text: query, Name: varName, Optional: opt, Line: line}, nil
}

// parseDeliverSignal parses:
//
//	deliver signal "name"
//	deliver signal "name" "value"
//
// Resolves a pending awaitSignal(name) call in the Flutter app.
// If value is omitted it defaults to "true".
func (p *Parser) parseDeliverSignal() (Step, error) {
	line := p.peek().Line
	p.advance() // deliver
	p.skipFillers()
	if p.peek().Type != TOKEN_SIGNAL {
		return nil, fmt.Errorf("line %d: expected 'signal' after 'deliver'", line)
	}
	p.advance() // signal
	p.skipFillers()
	name := p.expectString("signal name")
	p.skipFillers()
	value := "true"
	if p.peek().Type == TOKEN_STRING {
		value = p.advance().Literal
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbDeliverSignal, Name: name, Text: value, Line: line}, nil
}

// parseBiometric parses one of:
//
//	biometric match
//	biometric no match
//
// Simulator/emulator only — `xcrun simctl spawn booted notifyutil ...`
// on iOS and `adb emu finger touch <id>` on Android.
func (p *Parser) parseBiometric() (Step, error) {
	line := p.peek().Line
	p.advance() // biometric
	p.skipFillers()
	verb := VerbBiometricMatch
	// "no match" — the lexer emits "no" as TOKEN_IDENT (not a keyword).
	if p.peek().Type == TOKEN_IDENT && strings.ToLower(p.peek().Literal) == "no" {
		p.advance()
		p.skipFillers()
		verb = VerbBiometricNoMatch
	}
	// Match is optional after `no` to allow either `no match` or `no-match`-ish
	// patterns. Consume it if present.
	if p.peek().Type == TOKEN_IDENT && strings.ToLower(p.peek().Literal) == "match" {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: verb, Line: line}, nil
}

// parseEnrollBiometric parses:
//
//	enroll biometric
//
// Sets the simulator/emulator's biometric enrollment state to "enrolled"
// so subsequent `biometric match` / `biometric no match` operations
// satisfy a pending biometric prompt in the app under test.
func (p *Parser) parseEnrollBiometric() (Step, error) {
	line := p.peek().Line
	p.advance() // enroll
	p.skipFillers()
	if p.peek().Type == TOKEN_BIOMETRIC {
		p.advance()
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbEnrollBiometric, Line: line}, nil
}

// ---- System dialogs (FP-16) ----

// lineTokens returns the tokens of the current statement line without consuming them.
func (p *Parser) lineTokens() []Token {
	var out []Token
	for i := p.pos; i < len(p.tokens); i++ {
		switch p.tokens[i].Type {
		case TOKEN_NEWLINE, TOKEN_EOF, TOKEN_INDENT, TOKEN_DEDENT:
			return out
		}
		out = append(out, p.tokens[i])
	}
	return out
}

func isWord(t Token, w string) bool {
	return t.Type != TOKEN_STRING && strings.EqualFold(t.Literal, w)
}

// lineIsSystemDialog reports whether the statement is one of the system-dialog
// forms. Quoted strings are never inspected, only the bare words around them.
func (p *Parser) lineIsSystemDialog() bool {
	toks := p.lineTokens()
	for i := 0; i+1 < len(toks); i++ {
		if isWord(toks[i], "system") && (isWord(toks[i+1], "dialog") || isWord(toks[i+1], "field")) {
			return true
		}
		if i+3 < len(toks) && isWord(toks[i], "sign") && isWord(toks[i+1], "in") &&
			isWord(toks[i+2], "sandbox") && isWord(toks[i+3], "tester") {
			return true
		}
	}
	return false
}

func (p *Parser) parseSystemDialog() (Step, error) {
	toks := p.lineTokens()
	line := toks[0].Line
	var strs []string
	optional, disappears := false, false
	for _, t := range toks {
		switch {
		case t.Type == TOKEN_STRING:
			strs = append(strs, t.Literal)
		case isWord(t, "optional"):
			optional = true
		case t.Type == TOKEN_DISAPPEARS || isWord(t, "disappears"):
			disappears = true
		}
	}
	for range toks { // consume the whole line
		p.advance()
	}
	p.consumeNewline()

	arg := func(i int) string {
		if i < len(strs) {
			return strs[i]
		}
		return ""
	}
	first := toks[0]
	step := SystemDialogStep{Line: line, Optional: optional}
	switch {
	case first.Type == TOKEN_TAP:
		if arg(0) == "" {
			return nil, fmt.Errorf("line %d: tap needs a button label: tap \"Allow\" in system dialog", line)
		}
		step.Op, step.Button, step.Title = SysTap, arg(0), arg(1)
	case first.Type == TOKEN_TYPE:
		if len(strs) < 2 {
			return nil, fmt.Errorf("line %d: type needs a value and a field: type \"$PROBE_SANDBOX_PASSWORD\" into system field \"Password\"", line)
		}
		step.Op, step.Text, step.Field, step.Title = SysType, arg(0), arg(1), arg(2)
	case first.Type == TOKEN_SEE || first.Type == TOKEN_DONT_SEE:
		step.Op, step.Title, step.Negated = SysSee, arg(0), first.Type == TOKEN_DONT_SEE
	case first.Type == TOKEN_WAIT:
		step.Op, step.Title, step.Appear = SysWait, arg(0), !disappears
	case isWord(first, "dismiss"):
		step.Op, step.Title = SysDismiss, arg(0)
	case isWord(first, "sign"):
		step.Op = SysSandbox
	default:
		return nil, fmt.Errorf("line %d: unrecognized system dialog step — use: tap \"X\" in system dialog | type \"$ENV\" into system field \"F\" | see system dialog \"T\" | wait for system dialog \"T\" appears | dismiss system dialog | sign in sandbox tester", line)
	}
	return step, nil
}

// ---- Performance ----

// perfPhrases are the words after `see` of each performance assertion, longest first.
var perfPhrases = []struct {
	words  []string
	metric string
}{
	{[]string{"memory", "growth", "below"}, "memory_growth"},
	{[]string{"memory", "below"}, "memory"},
	{[]string{"cpu", "peak", "below"}, "cpu_peak"},
	{[]string{"cpu", "below"}, "cpu"},
	{[]string{"slow", "frames", "below"}, "slow_frames"},
	{[]string{"frame", "time", "below"}, "frame_time"},
	{[]string{"slowest", "frame", "below"}, "frame_max"},
	{[]string{"data", "transferred", "below"}, "data"},
}

// perfMetricAhead recognises `memory below N`, `cpu peak below N`, ... at the current position and
// returns the metric and how many tokens its phrase takes (0 / "" when it is something else).
func (p *Parser) perfMetricAhead() (string, int) {
	for _, ph := range perfPhrases {
		ok := true
		for i, w := range ph.words {
			t := p.peekAt(i)
			if t.Type == TOKEN_STRING || !strings.EqualFold(t.Literal, w) {
				ok = false
				break
			}
		}
		if ok {
			if n := p.peekAt(len(ph.words)); n.Type == TOKEN_INT || n.Type == TOKEN_FLOAT {
				return ph.metric, len(ph.words)
			}
		}
	}
	return "", 0
}

func (p *Parser) parsePerfStart() (Step, error) {
	line := p.peek().Line
	p.advance() // start
	p.advance() // measuring
	p.skipFillers()
	name := ""
	if p.peek().Type == TOKEN_STRING {
		name = p.advance().Literal
	}
	p.consumeNewline()
	return PerfStep{Kind: PerfStart, Name: name, Line: line}, nil
}

// parsePerfCheck: `memory below 300 MB`, `cpu below 60 percent`, `frame time below 16 ms`, ... (see consumed).
func (p *Parser) parsePerfCheck(line int, metric string, words int) (Step, error) {
	for i := 0; i < words; i++ {
		p.advance()
	}
	limit, err := strconv.ParseFloat(p.advance().Literal, 64)
	if err != nil {
		return nil, fmt.Errorf("line %d: expected a number after \"below\"", line)
	}
	// optional unit word: MB, KB, ms, percent, %
	if u := strings.ToLower(p.peek().Literal); p.peek().Type != TOKEN_STRING && p.peek().Type != TOKEN_NEWLINE && p.peek().Type != TOKEN_EOF {
		switch u {
		case "mb", "megabytes", "ms", "milliseconds", "percent", "%":
			p.advance()
		case "kb", "kilobytes":
			p.advance()
		case "gb":
			p.advance()
			limit *= 1024
		default:
			return nil, fmt.Errorf("line %d: unknown unit %q (use MB, KB, ms or percent)", line, p.peek().Literal)
		}
		if metric == "data" && (u == "mb" || u == "megabytes") {
			limit *= 1024 // data is checked in KB
		}
	}
	p.consumeNewline()
	return PerfStep{Kind: PerfCheck, Metric: metric, Limit: limit, Line: line}, nil
}

// ---- Backend responses ----

var httpMethodWords = map[string]bool{"get": true, "post": true, "put": true, "delete": true, "patch": true, "head": true, "options": true}

// atResponseRef reports whether the tokens from offset are `[METHOD] STRING`,
// the reference form every response statement uses.
func (p *Parser) atResponseRef(offset int) bool {
	i := p.pos + offset
	if i >= len(p.tokens) {
		return false
	}
	if httpMethodWords[strings.ToLower(p.tokens[i].Literal)] && p.tokens[i].Type != TOKEN_STRING {
		i++
	}
	return i < len(p.tokens) && p.tokens[i].Type == TOKEN_STRING
}

// atResponseWord reports whether the next token is the contextual word lit
// followed by a response reference.
func (p *Parser) atResponseWord(lit string) bool {
	return p.peek().Type != TOKEN_STRING && p.peekLiteral(lit) && p.atResponseRef(1)
}

// atPlatformWord reports whether the next token is the bare word `platform`
// (the `if platform is android|ios` form; a quoted "platform" stays a text condition).
func (p *Parser) atPlatformWord() bool {
	return p.peek().Type != TOKEN_STRING && p.peekLiteral("platform")
}

func (p *Parser) parseResponseRef() ResponseRef {
	ref := ResponseRef{}
	if t := p.peek(); t.Type != TOKEN_STRING && httpMethodWords[strings.ToLower(t.Literal)] {
		ref.Method = strings.ToUpper(t.Literal)
		p.advance()
	}
	p.skipFillers()
	ref.Pattern = p.advance().Literal
	return ref
}

// parseResponseCheck parses `status N`, `matches contract`, `contains "x"`, `json "path" equals "v"`, `json "path" exists`,
// `json "path" is [not] number|string|boolean|array|object|null`.
func (p *Parser) parseResponseCheck(line int) (ResponseCheck, error) {
	p.skipFillers()
	switch {
	case p.peekLiteral("status"):
		p.advance()
		p.skipFillers()
		if p.peek().Type != TOKEN_INT {
			return ResponseCheck{}, fmt.Errorf("line %d: expected a status code after \"status\" (e.g. status 200)", line)
		}
		n, _ := strconv.Atoi(p.advance().Literal)
		return ResponseCheck{Kind: CheckStatus, Status: n}, nil
	case p.peek().Type == TOKEN_CONTAINS:
		p.advance()
		p.skipFillers()
		if p.peek().Type != TOKEN_STRING {
			return ResponseCheck{}, fmt.Errorf("line %d: expected quoted text after \"contains\"", line)
		}
		return ResponseCheck{Kind: CheckContains, Text: p.advance().Literal}, nil
	case p.peekLiteral("below") && (p.peekAt(1).Type == TOKEN_INT || p.peekAt(1).Type == TOKEN_FLOAT):
		p.advance()
		ms, _ := strconv.Atoi(strings.SplitN(p.advance().Literal, ".", 2)[0])
		if u := strings.ToLower(p.peek().Literal); u == "ms" || u == "milliseconds" {
			p.advance()
		} else if u == "seconds" || u == "second" || u == "s" {
			p.advance()
			ms *= 1000
		}
		return ResponseCheck{Kind: CheckTime, Status: ms}, nil
	case p.peekLiteral("matches") && strings.EqualFold(p.peekAt(1).Literal, "contract"):
		p.advance() // matches
		p.advance() // contract
		return ResponseCheck{Kind: CheckContract}, nil
	case p.peekLiteral("json"):
		p.advance()
		p.skipFillers()
		if p.peek().Type != TOKEN_STRING {
			return ResponseCheck{}, fmt.Errorf("line %d: expected a quoted JSON path after \"json\" (e.g. json \"data.plan\" equals \"pro\")", line)
		}
		path := p.advance().Literal
		p.skipFillers()
		if p.peekLiteral("exists") {
			p.advance()
			return ResponseCheck{Kind: CheckJSONExists, Text: path}, nil
		}
		not := false
		if p.peekLiteral("not") {
			p.advance()
			not = true
			p.skipFillers()
		}
		if t := strings.ToLower(p.peek().Literal); p.peek().Type != TOKEN_STRING && slices.Contains(ResponseJSONTypes, t) {
			p.advance()
			return ResponseCheck{Kind: CheckJSONType, Text: path, Equals: t, Not: not}, nil
		}
		if not {
			return ResponseCheck{}, fmt.Errorf("line %d: expected a JSON type (%s) after \"is not\"", line, strings.Join(ResponseJSONTypes, ", "))
		}
		if !p.peekLiteral("equals") {
			return ResponseCheck{}, fmt.Errorf("line %d: expected \"equals \\\"value\\\"\", \"exists\" or \"is %s\" after the JSON path", line, strings.Join(ResponseJSONTypes, "|"))
		}
		p.advance()
		p.skipFillers()
		if p.peek().Type != TOKEN_STRING && p.peek().Type != TOKEN_INT && p.peek().Type != TOKEN_FLOAT {
			return ResponseCheck{}, fmt.Errorf("line %d: expected the expected value after \"equals\" (a quoted string or a number)", line)
		}
		return ResponseCheck{Kind: CheckJSONEquals, Text: path, Equals: p.advance().Literal}, nil
	}
	return ResponseCheck{}, fmt.Errorf("line %d: expected status N, contains \"text\", json \"path\" equals \"value\", json \"path\" is <type> or matches contract after the response", line)
}

// parseWaitResponse: `wait for response GET "/api/orders" [status 200]` (wait + fillers consumed).
func (p *Parser) parseWaitResponse(line int) (Step, error) {
	p.advance() // response
	p.skipFillers()
	step := HTTPStep{Kind: HTTPWaitResponse, Ref: p.parseResponseRef(), Line: line}
	p.skipFillers()
	if p.peekLiteral("status") {
		chk, err := p.parseResponseCheck(line)
		if err != nil {
			return nil, err
		}
		step.Check = chk
	}
	p.consumeNewline()
	return step, nil
}

// parseSeeResponse: `see response GET "/api/me" status 200 | contains "x" | json "a.b" equals "v"` (see consumed).
func (p *Parser) parseSeeResponse(line int) (Step, error) {
	p.advance() // response
	p.skipFillers()
	step := HTTPStep{Kind: HTTPSeeResponse, Ref: p.parseResponseRef(), Line: line}
	chk, err := p.parseResponseCheck(line)
	if err != nil {
		return nil, err
	}
	step.Check = chk
	p.consumeNewline()
	return step, nil
}

// parseStoreResponse: `store response "/api/me" json "data.plan" as plan` (store consumed).
func (p *Parser) parseStoreResponse(line int) (Step, error) {
	p.advance() // response
	p.skipFillers()
	step := HTTPStep{Kind: HTTPStoreResponse, Ref: p.parseResponseRef(), Line: line}
	p.skipFillers()
	if !p.peekLiteral("json") {
		return nil, fmt.Errorf("line %d: expected json \"path\" after the response (store response \"/api/me\" json \"data.plan\" as plan)", line)
	}
	p.advance()
	p.skipFillers()
	if p.peek().Type != TOKEN_STRING {
		return nil, fmt.Errorf("line %d: expected a quoted JSON path after \"json\"", line)
	}
	step.Path = p.advance().Literal
	p.skipFillers()
	if p.peek().Type == TOKEN_AS {
		p.advance()
	}
	p.skipFillers()
	if p.peek().Type != TOKEN_IDENT && p.peek().Type != TOKEN_STRING {
		return nil, fmt.Errorf("line %d: expected a variable name after \"as\"", line)
	}
	step.Var = p.advance().Literal
	p.consumeNewline()
	return step, nil
}

// requestsAhead reports whether the tokens from offset are `request|requests <ref>`.
func (p *Parser) requestsAhead(offset int) bool {
	i := p.pos + offset
	if i >= len(p.tokens) {
		return false
	}
	lit := strings.ToLower(p.tokens[i].Literal)
	return p.tokens[i].Type != TOKEN_STRING && (lit == "request" || lit == "requests") && p.atResponseRef(offset+1)
}

// parseSeeRequests: `see exactly N requests GET "/x"` / `see no requests "/x"` (see consumed, at "exactly" or "no").
func (p *Parser) parseSeeRequests(line int) (Step, error) {
	count := 0
	if p.peek().Type == TOKEN_EXACTLY {
		p.advance()
		count, _ = strconv.Atoi(p.advance().Literal)
	} else {
		p.advance() // no
	}
	p.skipFillers()
	p.advance() // request(s)
	p.skipFillers()
	step := HTTPStep{Kind: HTTPSeeRequests, Count: count, Ref: p.parseResponseRef(), Line: line}
	p.consumeNewline()
	return step, nil
}

// tryWebViewTarget reads the operand of a WebView step at the current position: a quoted text or css:"..." (and, when wantAppears, the word "appears"), then `in webview` and an optional quoted page name, which
// must end the step. It consumes nothing and returns nil when the tokens are not that form, so every other line, including `tap "x" in "Container"` and a line that merely mentions webview, parses as it always has.
// Once `in webview` has been recognised, anything else after it (a modifier, a stray word) is an error: the step would otherwise be cut short and the rest would parse as a different step.
func (p *Parser) tryWebViewTarget(wantAppears bool, line int) (*WebViewTarget, error) {
	saved := p.pos
	p.skipFillers()
	kind := WebViewText
	if t := p.peek(); t.Type == TOKEN_IDENT && strings.EqualFold(t.Literal, "css") && p.peekAt(1).Type == TOKEN_COLON && p.peekAt(2).Type == TOKEN_STRING {
		kind = WebViewCSS
		p.advance() // css
		p.advance() // :
	}
	if p.peek().Type != TOKEN_STRING {
		p.pos = saved
		return nil, nil
	}
	value := p.advance().Literal
	if wantAppears {
		if p.peek().Type != TOKEN_APPEARS {
			p.pos = saved
			return nil, nil
		}
		p.advance()
	}
	if p.peek().Type != TOKEN_IN {
		p.pos = saved
		return nil, nil
	}
	p.advance()
	if w := p.peek(); w.Type != TOKEN_IDENT || !strings.EqualFold(w.Literal, "webview") {
		p.pos = saved
		return nil, nil
	}
	p.advance()
	page := ""
	if p.peek().Type == TOKEN_STRING {
		page = p.advance().Literal
	}
	if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: after \"in webview\" only a quoted page name may follow (no \"if visible\", \"optional\" or other words)", line)
	}
	return &WebViewTarget{Kind: kind, Value: value, Page: page}, nil
}

// tryStoreWebView reads `store text of css:"..." in webview ["page"] as name` after the word store. The element is read by a CSS selector only: with a quoted text
// the stored value would be the operand itself, so that form is an error that says so. It consumes nothing and returns nil when the tokens are not this form (so
// `store text as x`, `store "text of" as y` and every other store line parse as they always have); once the form is recognised (`text of css:"..."` or `text of "..."`
// followed by `in webview`) a missing or extra part is an error, so the line is never cut short and the rest read as another step.
func (p *Parser) tryStoreWebView(line int) (Step, error) {
	saved := p.pos
	restore := func() (Step, error) { p.pos = saved; return nil, nil }
	if t := p.peek(); t.Type != TOKEN_IDENT || !strings.EqualFold(t.Literal, "text") {
		return restore()
	}
	p.advance()
	p.skipFillers() // "of"
	if p.peek().Type == TOKEN_OF {
		p.advance()
	}
	p.skipFillers()
	isCSS := false
	if t := p.peek(); t.Type == TOKEN_IDENT && strings.EqualFold(t.Literal, "css") && p.peekAt(1).Type == TOKEN_COLON && p.peekAt(2).Type == TOKEN_STRING {
		isCSS = true
		p.advance() // css
		p.advance() // :
	} else if p.peek().Type != TOKEN_STRING {
		return restore()
	}
	value := p.advance().Literal
	if p.peek().Type != TOKEN_IN {
		return restore()
	}
	p.advance()
	if w := p.peek(); w.Type != TOKEN_IDENT || !strings.EqualFold(w.Literal, "webview") {
		return restore()
	}
	p.advance()
	if !isCSS {
		return nil, fmt.Errorf("line %d: store text of ... in webview reads an element by css:\"...\"; a quoted text would only give back itself", line)
	}
	page := ""
	if p.peek().Type == TOKEN_STRING {
		page = p.advance().Literal
	}
	if p.peek().Type != TOKEN_AS {
		return nil, fmt.Errorf("line %d: store text of css:\"...\" in webview needs \"as <name>\" for the variable", line)
	}
	p.advance()
	p.skipFillers()
	t := p.peek()
	if t.Type != TOKEN_IDENT && t.Type != TOKEN_STRING {
		return nil, fmt.Errorf("line %d: store text of css:\"...\" in webview as ... needs a variable name", line)
	}
	name := p.advance().Literal
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("line %d: store text of css:\"...\" in webview as ... needs a variable name that is not empty", line)
	}
	if managedVariable(name) {
		return nil, fmt.Errorf("line %d: %s is a variable another step manages (the clipboard, a response); store text ... in webview needs a name of its own", line, shownName(name))
	}
	if t := p.peek().Type; t != TOKEN_NEWLINE && t != TOKEN_EOF {
		return nil, fmt.Errorf("line %d: after \"as %s\" nothing may follow on a store text of ... in webview line", line, shownName(name))
	}
	p.consumeNewline()
	return ActionStep{Verb: VerbStoreWebView, Name: name, WebView: &WebViewTarget{Kind: WebViewCSS, Value: value, Page: page}, Line: line}, nil
}

// managedVariable says whether name is one a step fills in by itself: the clipboard variable of a paste, and the response variables of `call`. A read from a page
// may not write them, because their taint is decided by the step that owns them.
func managedVariable(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "clipboard" || n == "response" || strings.HasPrefix(n, "response.")
}

// shownName is a variable name made safe to repeat in an error: quoted (so a new line shows as \n) and cut at 60 characters.
func shownName(name string) string {
	r := []rune(name)
	if len(r) > 60 {
		return strconv.Quote(string(r[:60])) + "..."
	}
	return strconv.Quote(name)
}
