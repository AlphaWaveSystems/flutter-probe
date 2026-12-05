package parser_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// ---- Helpers ----

func mustParse(t *testing.T, src string) *parser.Program {
	t.Helper()
	prog, err := parser.ParseFile(src)
	if err != nil {
		t.Fatalf("parse error: %v\nsource:\n%s", err, src)
	}
	return prog
}

func assertTestCount(t *testing.T, prog *parser.Program, want int) {
	t.Helper()
	if got := len(prog.Tests); got != want {
		t.Errorf("test count: got %d, want %d", got, want)
	}
}

func assertStepCount(t *testing.T, steps []parser.Step, want int) {
	t.Helper()
	if got := len(steps); got != want {
		t.Errorf("step count: got %d, want %d", got, want)
	}
}

func firstAction(t *testing.T, steps []parser.Step) parser.ActionStep {
	t.Helper()
	for _, s := range steps {
		if a, ok := s.(parser.ActionStep); ok {
			return a
		}
	}
	t.Fatal("no ActionStep found")
	return parser.ActionStep{}
}

func firstAssert(t *testing.T, steps []parser.Step) parser.AssertStep {
	t.Helper()
	for _, s := range steps {
		if a, ok := s.(parser.AssertStep); ok {
			return a
		}
	}
	t.Fatal("no AssertStep found")
	return parser.AssertStep{}
}

func firstAssertNoDefects(t *testing.T, steps []parser.Step) parser.AssertNoDefectsStep {
	t.Helper()
	for _, s := range steps {
		if a, ok := s.(parser.AssertNoDefectsStep); ok {
			return a
		}
	}
	t.Fatal("no AssertNoDefectsStep found")
	return parser.AssertNoDefectsStep{}
}

// ---- Lexer tests ----

func TestLexer_BasicTokens(t *testing.T) {
	src := `test "simple test"
  open the app
  tap on "Sign In"
  see "Dashboard"
`
	l := parser.NewLexer(src)
	tokens, err := l.Tokenize()
	if err != nil {
		t.Fatalf("lexer error: %v", err)
	}
	// Should have tokens for: test, "simple test", NEWLINE, INDENT, open, the, app, NEWLINE, tap, on, "Sign In", NEWLINE, see, "Dashboard", NEWLINE, DEDENT, EOF
	if len(tokens) < 5 {
		t.Errorf("expected more tokens, got %d", len(tokens))
	}
}

func TestLexer_StringWithEscape(t *testing.T) {
	src := `test "it's a \"quoted\" test"`
	l := parser.NewLexer(src)
	tokens, err := l.Tokenize()
	if err != nil {
		t.Fatalf("lexer error: %v", err)
	}
	// Find the string token
	found := false
	for _, tok := range tokens {
		if tok.Type == parser.TOKEN_STRING && tok.Literal == `it's a "quoted" test` {
			found = true
		}
	}
	if !found {
		t.Errorf("escaped string not parsed correctly")
	}
}

func TestLexer_IDSelector(t *testing.T) {
	src := `test "id test"
  tap #login_button
`
	l := parser.NewLexer(src)
	tokens, err := l.Tokenize()
	if err != nil {
		t.Fatalf("lexer error: %v", err)
	}
	found := false
	for _, tok := range tokens {
		if tok.Type == parser.TOKEN_ID && tok.Literal == "#login_button" {
			found = true
		}
	}
	if !found {
		t.Error("#id selector not tokenised")
	}
}

func TestLexer_Ordinals(t *testing.T) {
	src := `test "ordinal"
  tap the 1st "Add" button
  tap the 2nd "Add" button
  tap the 3rd "Add" button
  tap the 4th "Add" button
`
	l := parser.NewLexer(src)
	tokens, _ := l.Tokenize()
	ordinals := 0
	for _, tok := range tokens {
		if tok.Type == parser.TOKEN_ORDINAL {
			ordinals++
		}
	}
	if ordinals != 4 {
		t.Errorf("expected 4 ordinal tokens, got %d", ordinals)
	}
}

func TestLexer_Comments(t *testing.T) {
	src := `# this is a comment
test "test with comments" # inline comment
  open the app # another comment
  see "Home"
`
	prog := mustParse(t, src)
	assertTestCount(t, prog, 1)
}

// ---- Parser: top-level tests ----

func TestParser_MinimalTest(t *testing.T) {
	src := `test "the app launches"
  open the app
  see "Welcome"
`
	prog := mustParse(t, src)
	assertTestCount(t, prog, 1)

	test := prog.Tests[0]
	if test.Name != "the app launches" {
		t.Errorf("test name: got %q, want %q", test.Name, "the app launches")
	}
	assertStepCount(t, test.Body, 2)
}

func TestParser_MultipleTests(t *testing.T) {
	src := `test "first test"
  open the app
  see "Home"

test "second test"
  open the app
  see "Dashboard"

test "third test"
  open the app
  see "Profile"
`
	prog := mustParse(t, src)
	assertTestCount(t, prog, 3)
	if prog.Tests[1].Name != "second test" {
		t.Errorf("second test name: %q", prog.Tests[1].Name)
	}
}

func TestParser_UseStatement(t *testing.T) {
	src := `use "recipes/login.probe"
test "dashboard test"
  open the app
  see "Dashboard"
`
	prog := mustParse(t, src)
	if len(prog.Uses) != 1 {
		t.Errorf("expected 1 use stmt, got %d", len(prog.Uses))
	}
	if prog.Uses[0].Path != "recipes/login.probe" {
		t.Errorf("use path: got %q", prog.Uses[0].Path)
	}
}

func TestParser_RecipeDefinition(t *testing.T) {
	src := `recipe "sign in as" (email, password)
  open the app
  tap "Sign In"
  type email into the "Email" field
  type password into the "Password" field
  tap "Continue"
  see "Dashboard"
`
	prog := mustParse(t, src)
	if len(prog.Recipes) != 1 {
		t.Fatalf("expected 1 recipe, got %d", len(prog.Recipes))
	}
	r := prog.Recipes[0]
	if r.Name != "sign in as" {
		t.Errorf("recipe name: %q", r.Name)
	}
	if len(r.Params) != 2 {
		t.Errorf("recipe params: got %d, want 2", len(r.Params))
	}
	assertStepCount(t, r.Body, 6)
}

// ---- Parser: actions ----

func TestParser_OpenApp(t *testing.T) {
	src := `test "t"
  open the app
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbOpen {
		t.Errorf("verb: got %q, want open", a.Verb)
	}
}

// TestParser_OpenLink covers the other documented "open" form, to make sure
// the PT-23 fix's lookahead doesn't regress it.
func TestParser_OpenLink(t *testing.T) {
	src := `test "t"
  open link "https://example.com"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbOpenLink {
		t.Errorf("verb: got %q, want open_link", a.Verb)
	}
	if a.Name != "https://example.com" {
		t.Errorf("url: got %q", a.Name)
	}
	if a.DeepLink {
		t.Error("expected DeepLink to default to false — no \"in the app\" suffix was written")
	}
}

// TestParser_OpenLink_IntoApp covers E-3: the "in/into the app" suffix
// routes the URL through the OS's own intent handling instead of the
// external-browser url_launcher path, and must be captured even though
// "in"/"into"/"the" are otherwise silently-stripped filler words.
func TestParser_OpenLink_IntoApp(t *testing.T) {
	cases := []string{
		`open link "myapp://profile/42" in the app`,
		`open link "myapp://profile/42" into the app`,
		`open link "myapp://profile/42" in app`,
	}
	for _, src := range cases {
		prog := mustParse(t, "test \"t\"\n  "+src+"\n")
		a := firstAction(t, prog.Tests[0].Body)
		if a.Verb != parser.VerbOpenLink {
			t.Errorf("%q: verb: got %q, want open_link", src, a.Verb)
		}
		if a.Name != "myapp://profile/42" {
			t.Errorf("%q: url: got %q", src, a.Name)
		}
		if !a.DeepLink {
			t.Errorf("%q: expected DeepLink to be true", src)
		}
	}
}

// TestParser_AddMedia covers E-4: `add media "path"` seeds a local file into
// the device's camera roll/gallery.
func TestParser_AddMedia(t *testing.T) {
	src := `test "t"
  add media "testdata/photo.jpg"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbAddMedia {
		t.Errorf("verb: got %q, want add_media", a.Verb)
	}
	if a.Name != "testdata/photo.jpg" {
		t.Errorf("path: got %q", a.Name)
	}
}

// TestParser_TapNative covers N-1: `tap native "..."` reaches outside the
// Flutter widget tree via uiautomator, dispatched through DeviceContext
// instead of the Dart agent.
func TestParser_TapNative(t *testing.T) {
	src := `test "t"
  tap native "Choose from Gallery"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbTapNative {
		t.Errorf("verb: got %q, want tap_native", a.Verb)
	}
	if a.Name != "Choose from Gallery" {
		t.Errorf("query: got %q", a.Name)
	}
}

// TestParser_TapNotNative is the regression guard: a plain `tap "X"` (no
// "native") must still parse as the ordinary Flutter-agent tap, proving the
// "native" lookahead doesn't accidentally claim the normal case.
func TestParser_TapNotNative(t *testing.T) {
	src := `test "t"
  tap "Ordinary Button"
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbTap {
		t.Errorf("verb: got %q, want tap", a.Verb)
	}
	if a.Sel == nil || a.Sel.Text != "Ordinary Button" {
		t.Errorf("selector: got %+v", a.Sel)
	}
}

// TestParser_TypeNative covers `type native "text" into "query"`.
func TestParser_TypeNative(t *testing.T) {
	src := `test "t"
  type native "search term" into "Search"
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbTypeNative {
		t.Errorf("verb: got %q, want type_native", a.Verb)
	}
	if a.Text != "search term" {
		t.Errorf("text: got %q", a.Text)
	}
	if a.Name != "Search" {
		t.Errorf("query: got %q", a.Name)
	}
}

// TestParser_TypeNotNative is the regression guard for `type`, mirroring
// TestParser_TapNotNative.
func TestParser_TypeNotNative(t *testing.T) {
	src := `test "t"
  type "hello" into "Message"
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbType {
		t.Errorf("verb: got %q, want type", a.Verb)
	}
}

// TestParser_SeeNative covers `see native "..."` / `don't see native "..."`.
func TestParser_SeeNative(t *testing.T) {
	src := `test "t"
  see native "IMG_0001.jpg"
  don't see native "IMG_9999.jpg"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 2)

	pos := firstAssert(t, prog.Tests[0].Body)
	if !pos.Native {
		t.Error("expected Native to be true")
	}
	if pos.Negated {
		t.Error("expected Negated to be false for plain \"see native\"")
	}
	if pos.Sel.Text != "IMG_0001.jpg" {
		t.Errorf("query: got %q", pos.Sel.Text)
	}

	neg, ok := prog.Tests[0].Body[1].(parser.AssertStep)
	if !ok {
		t.Fatalf("step 2: got %T, want parser.AssertStep", prog.Tests[0].Body[1])
	}
	if !neg.Native || !neg.Negated {
		t.Errorf("expected Native=true, Negated=true, got %+v", neg)
	}
}

// TestParser_SeeNotNative is the regression guard for `see`, mirroring
// TestParser_TapNotNative.
func TestParser_SeeNotNative(t *testing.T) {
	src := `test "t"
  see "Ordinary Label"
`
	prog := mustParse(t, src)
	a := firstAssert(t, prog.Tests[0].Body)
	if a.Native {
		t.Error("expected Native to be false for a plain \"see\"")
	}
	if a.Sel.Text != "Ordinary Label" {
		t.Errorf("query: got %q", a.Sel.Text)
	}
}

// TestParser_RecipeCallStartingWithAdd covers the same PT-23-style collision
// risk "open" already had to guard against: a recipe whose name happens to
// start with "add" (but isn't followed by "media") must fall through to a
// normal recipe call rather than misparsing.
func TestParser_RecipeCallStartingWithAdd(t *testing.T) {
	src := `recipe "add item to cart"
  tap "Add to Cart"

test "t"
  add item to cart
`
	prog := mustParse(t, src)
	if len(prog.Recipes) != 1 || prog.Recipes[0].Name != "add item to cart" {
		t.Fatalf("recipe: got %+v", prog.Recipes)
	}
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("body: got %d steps, want exactly 1: %+v",
			len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	call, ok := prog.Tests[0].Body[0].(parser.RecipeCall)
	if !ok {
		t.Fatalf("step: got %T, want parser.RecipeCall", prog.Tests[0].Body[0])
	}
	if call.Name != "add item to cart" {
		t.Errorf("call name: got %q", call.Name)
	}
}

// TestParser_RecipeCallStartingWithOpen covers PT-23: a recipe named
// "open ..." used to be swallowed by the built-in open verb's undocumented
// bare-selector fallback (only "the app"/"app"/a link are actually
// documented forms), consuming just the next bare word as a selector and
// leaving the rest of the line to misparse as a second, stray, unknown
// recipe call.
func TestParser_RecipeCallStartingWithOpen(t *testing.T) {
	src := `recipe "open most recent post"
  tap "Feed"

test "t"
  open most recent post
`
	prog := mustParse(t, src)
	if len(prog.Recipes) != 1 || prog.Recipes[0].Name != "open most recent post" {
		t.Fatalf("recipe: got %+v", prog.Recipes)
	}
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("body: got %d steps, want exactly 1: %+v",
			len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	call, ok := prog.Tests[0].Body[0].(parser.RecipeCall)
	if !ok {
		t.Fatalf("step: got %T, want parser.RecipeCall", prog.Tests[0].Body[0])
	}
	if call.Name != "open most recent post" {
		t.Errorf("recipe call name: got %q, want %q", call.Name, "open most recent post")
	}
}

// TestParser_HyphenatedRecipeCall covers PT-24: a recipe defined with a
// hyphenated name used to tokenize differently at the call site (bare
// words, hyphen lexed as its own token and rejoined with surrounding
// spaces: "looking - for") than at the definition site (a quoted string,
// hyphen preserved as-is: "looking-for") — so the two could never match.
func TestParser_HyphenatedRecipeCall(t *testing.T) {
	src := `recipe "create looking-for post" (title, description)
  log title

test "t"
  create looking-for post "X" "Y"
`
	prog := mustParse(t, src)
	if len(prog.Recipes) != 1 || prog.Recipes[0].Name != "create looking-for post" {
		t.Fatalf("recipe: got %+v", prog.Recipes)
	}
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("body: got %d steps, want exactly 1: %+v",
			len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	call, ok := prog.Tests[0].Body[0].(parser.RecipeCall)
	if !ok {
		t.Fatalf("step: got %T, want parser.RecipeCall", prog.Tests[0].Body[0])
	}
	if call.Name != "create looking-for post <arg> <arg>" {
		t.Errorf("recipe call name: got %q", call.Name)
	}
	if len(call.Args) != 2 || call.Args[0] != "X" || call.Args[1] != "Y" {
		t.Errorf("recipe call args: got %+v", call.Args)
	}
}

// TestParser_SetLocationNegativeCoordinates guards against a regression in
// the PT-24 fix above: a standalone "-" (the negative sign in `set
// location`) must still lex as its own token, since it's preceded by a
// space, not another identifier character.
func TestParser_SetLocationNegativeCoordinates(t *testing.T) {
	src := `test "t"
  set location -33.8688, 151.2093
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbSetLocation {
		t.Fatalf("verb: got %q, want set_location", a.Verb)
	}
	if a.Name != "-33.8688,151.2093" {
		t.Errorf("coordinates: got %q", a.Name)
	}
}

func TestParser_TapTextSelector(t *testing.T) {
	src := `test "t"
  tap on "Sign In"
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbTap {
		t.Errorf("verb: got %q, want tap", a.Verb)
	}
	if a.Sel == nil || a.Sel.Text != "Sign In" {
		t.Errorf("selector text: got %v", a.Sel)
	}
}

func TestParser_TapIDSelector(t *testing.T) {
	src := `test "t"
  tap #login_btn
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Sel == nil || a.Sel.Kind != parser.SelectorID {
		t.Errorf("expected ID selector, got %v", a.Sel)
	}
}

func TestParser_TapOrdinalSelector(t *testing.T) {
	src := `test "t"
  tap the 3rd "Add to Cart" button
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Sel == nil || a.Sel.Kind != parser.SelectorOrdinal {
		t.Errorf("expected ordinal selector")
	}
	if a.Sel.Ordinal != 3 {
		t.Errorf("ordinal: got %d, want 3", a.Sel.Ordinal)
	}
	if a.Sel.Text != "Add to Cart" {
		t.Errorf("ordinal text: %q", a.Sel.Text)
	}
}

// TestParser_TapOrdinalIDSelector covers PT-26: an ordinal combined with an
// id-selector (rather than quoted text) used to leave the "#id" token
// completely unconsumed — parseSelector's ordinal branch only checked for
// TOKEN_STRING/TOKEN_IDENT after the ordinal, never TOKEN_ID — so the
// dangling "#id" token misparsed as a second, stray, unknown recipe call.
func TestParser_TapOrdinalIDSelector(t *testing.T) {
	src := `test "t"
  tap 1st #post_list_card
`
	prog := mustParse(t, src)
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("body: got %d steps, want exactly 1: %+v",
			len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	a := firstAction(t, prog.Tests[0].Body)
	if a.Sel == nil || a.Sel.Kind != parser.SelectorOrdinal {
		t.Fatalf("expected ordinal selector, got %v", a.Sel)
	}
	if a.Sel.Ordinal != 1 {
		t.Errorf("ordinal: got %d, want 1", a.Sel.Ordinal)
	}
	if a.Sel.Text != "#post_list_card" {
		t.Errorf("ordinal text: got %q, want %q", a.Sel.Text, "#post_list_card")
	}
}

func TestParser_TypeIntoField(t *testing.T) {
	src := `test "t"
  type "hello@test.com" into the "Email" field
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbType {
		t.Errorf("verb: %q", a.Verb)
	}
	if a.Text != "hello@test.com" {
		t.Errorf("text: %q", a.Text)
	}
	if a.Sel == nil || a.Sel.Text != "Email" {
		t.Errorf("sel: %v", a.Sel)
	}
}

func TestParser_Swipe(t *testing.T) {
	tests := []struct {
		src string
		dir parser.SwipeDirection
	}{
		{`test "t"
  swipe up
`, parser.SwipeUp},
		{`test "t"
  swipe down on the "Feed" list
`, parser.SwipeDown},
		{`test "t"
  swipe left on "Card"
`, parser.SwipeLeft},
	}
	for _, tc := range tests {
		prog := mustParse(t, tc.src)
		a := firstAction(t, prog.Tests[0].Body)
		if a.Verb != parser.VerbSwipe {
			t.Errorf("verb: got %q", a.Verb)
		}
		if a.Direction != tc.dir {
			t.Errorf("direction: got %q, want %q", a.Direction, tc.dir)
		}
	}
}

// TestParser_PressKey checks `press <key>`: each key in pressKeys is a press_key step with the key as its name, `press enter`
// stays its own step, and any other line that starts with press is a recipe call, as it always was.
func TestParser_PressKey(t *testing.T) {
	for _, key := range []string{"tab", "escape", "backspace", "space", "up", "down", "left", "right"} {
		a := firstAction(t, mustParse(t, testBody("press "+key)).Tests[0].Body)
		if a.Verb != parser.VerbPressKey || a.Name != key {
			t.Errorf("press %s: verb %q, name %q; want press_key %s", key, a.Verb, a.Name, key)
		}
	}
	if a := firstAction(t, mustParse(t, testBody("press Tab")).Tests[0].Body); a.Verb != parser.VerbPressKey || a.Name != "tab" {
		t.Errorf("press Tab: verb %q, name %q; want the key in lower case", a.Verb, a.Name)
	}
	if a := firstAction(t, mustParse(t, testBody("press enter")).Tests[0].Body); a.Verb != parser.VerbPressEnter {
		t.Errorf("press enter: verb %q, want press_enter", a.Verb)
	}
	// Anything else that starts with press is a recipe call, as it always was: a word that is not a key, a string, a key
	// with more words after it, or no word at all.
	for _, src := range []string{"press home screen", "press", `press "Tab"`, "press tab now", "press the tab"} {
		prog := mustParse(t, testBody(src))
		if _, ok := prog.Tests[0].Body[0].(parser.RecipeCall); !ok {
			t.Errorf("%q: got %#v, want a recipe call", src, prog.Tests[0].Body[0])
		}
	}
	// FP-179: exactly `press home` is the Home step.
	if a := firstAction(t, mustParse(t, testBody("press home")).Tests[0].Body); a.Verb != parser.VerbPressHome {
		t.Errorf("press home: verb %q, want press_home", a.Verb)
	}
}

// TestParser_SwipeOverPercent checks the distance of a swipe: "over N percent" is a whole number from 1 to 100 that ends the
// line, and a swipe without it keeps the default (0 in the AST, which the agent runs as 50 percent).
func TestParser_SwipeOverPercent(t *testing.T) {
	for _, tc := range []struct {
		src     string
		percent int
	}{
		{`swipe up over 40 percent`, 40},
		{`swipe left on "Card" over 100 percent`, 100},
		{`swipe down over 1 percent`, 1},
		{`swipe down`, 0},
	} {
		prog := mustParse(t, testBody(tc.src))
		a := firstAction(t, prog.Tests[0].Body)
		if a.Verb != parser.VerbSwipe || a.Percent != tc.percent {
			t.Errorf("%q: verb %q, percent %d; want swipe, %d", tc.src, a.Verb, a.Percent, tc.percent)
		}
	}
	for _, src := range []string{
		`swipe up over 0 percent`,
		`swipe up over 101 percent`,
		`swipe up over 40.5 percent`,
		`swipe up over 40`,
		`swipe up over percent`,
		`swipe up over 40 percent on "Card"`,
	} {
		if _, err := parser.ParseFile(testBody(src)); err == nil {
			t.Errorf("%q: want a parse error", src)
		}
	}
}

// TestParser_SwipeFrom checks the start of a swipe: "from N percent" is a whole number from 1 to 100 that comes after a
// target, before "over", and it is a parse error anywhere else. A swipe without it starts at the centre (StartPercent 0).
func TestParser_SwipeFrom(t *testing.T) {
	for _, tc := range []struct {
		src       string
		startPct  int
		percent   int
		direction parser.SwipeDirection
	}{
		{`swipe right on "Menu" from 2 percent`, 2, 0, parser.SwipeRight},
		{`swipe up on "Card" from 80 percent`, 80, 0, parser.SwipeUp},
		{`swipe left on #drawer from 100 percent`, 100, 0, parser.SwipeLeft},
		{`swipe down on "Sheet" from 1 percent over 60 percent`, 1, 60, parser.SwipeDown},
		{`swipe up on "Card"`, 0, 0, parser.SwipeUp},
		{`swipe up on Menu`, 0, 0, parser.SwipeUp}, // no from: the unquoted name is read as it always was
	} {
		a := firstAction(t, mustParse(t, testBody(tc.src)).Tests[0].Body)
		if a.Verb != parser.VerbSwipe || a.StartPercent != tc.startPct || a.Percent != tc.percent || a.Direction != tc.direction {
			t.Errorf("%q: verb %q, start %d, percent %d, direction %q; want swipe, start %d, percent %d, direction %q",
				tc.src, a.Verb, a.StartPercent, a.Percent, a.Direction, tc.startPct, tc.percent, tc.direction)
		}
	}
	for _, src := range []string{
		`swipe right from 2 percent`,
		`swipe from 2 percent`,
		`swipe right on "Menu" from 0 percent`,
		`swipe right on "Menu" from 101 percent`,
		`swipe right on "Menu" from 2.5 percent`,
		`swipe right on "Menu" from 2`,
		`swipe right on "Menu" from percent`,
		`swipe right on "Menu" over 40 percent from 2 percent`,
		`swipe right on "Menu" from 2 percent over 40 percent now`,
		`swipe right on "Menu" from 2 percent now`,
		`swipe right on "Menu" from ٥ percent`,
		`swipe right on "Menu" from ５ percent`,
		`swipe up on Menu from 5 percent`,
		`swipe up on Login from 5 percent`,
	} {
		if _, err := parser.ParseFile(testBody(src)); err == nil {
			t.Errorf("%q: want a parse error", src)
		}
	}
}

// TestParser_SwipeDirectionWord checks the token where a swipe's direction goes: up, down, left or right in any case, or nothing, which is a
// down swipe. A quoted name, an #id, over or the end of the line may come there instead. Any other token is a parse error that lists the
// four directions. It is not read as the next step: before, `swipe sideways` and `swipe 5` ran a down swipe and the token became a step of
// its own. An element name must be quoted, so a bare name is refused the same way.
func TestParser_SwipeDirectionWord(t *testing.T) {
	for _, tc := range []struct {
		src       string
		direction parser.SwipeDirection
	}{
		{`swipe`, parser.SwipeDown},
		{`swipe up`, parser.SwipeUp},
		{`swipe Up`, parser.SwipeUp},
		{`swipe DOWN`, parser.SwipeDown},
		{`swipe Left`, parser.SwipeLeft},
		{`swipe RIGHT on "Menu"`, parser.SwipeRight},
		{`swipe down over 30 percent`, parser.SwipeDown},
		{`swipe over 40 percent`, parser.SwipeDown},
		{`swipe "Menu"`, parser.SwipeDown},
		{`swipe #pager`, parser.SwipeDown},
	} {
		a := firstAction(t, mustParse(t, testBody(tc.src)).Tests[0].Body)
		if a.Verb != parser.VerbSwipe || a.Direction != tc.direction {
			t.Errorf("%q: verb %q, direction %q; want swipe, %q", tc.src, a.Verb, a.Direction, tc.direction)
		}
	}
	// A bare swipe as the last line of a file has no newline after it. The lexer still ends that line with a newline token, so the slot sees
	// the end of the line; this input keeps that path covered.
	prog, err := parser.ParseFile("test \"t\"\n  swipe")
	if err != nil {
		t.Fatalf("a bare swipe at the end of the file must parse: %v", err)
	}
	if a := firstAction(t, prog.Tests[0].Body); a.Verb != parser.VerbSwipe || a.Direction != parser.SwipeDown {
		t.Errorf("a bare swipe at the end of the file: verb %q, direction %q; want swipe, %q", a.Verb, a.Direction, parser.SwipeDown)
	}
	// Each of these is a token that used to run a down swipe and parse as the next step, or a word that is not a direction. Numbers, keywords
	// and a word followed by a target are all refused in the direction slot.
	for _, src := range []string{
		`swipe sideways`,
		`swipe sideways on "x"`,
		`swipe sideways "x"`,
		`swipe upward`,
		`swipe Menu`,
		`swipe login`,
		`swipe 5`,
		`swipe 5 3 times`,
		`swipe 1st`,
		`swipe back`,
		`swipe tap`,
		`swipe scroll`,
		`swipe if`,
		`swipe until "x"`,
	} {
		_, err := parser.ParseFile(testBody(src))
		if err == nil {
			t.Errorf("%q: want a parse error", src)
			continue
		}
		if !strings.Contains(err.Error(), "is not a direction") || !strings.Contains(err.Error(), "up, down, left or right") {
			t.Errorf("%q: the error must say the token is not a direction and list the four, got %v", src, err)
		}
	}
}

// TestParser_Scroll mirrors TestParser_Swipe — scroll's grammar was
// previously untested even though it shares the same parse function shape
// (direction + optional selector-scoping via "in"/"on").
func TestParser_Scroll(t *testing.T) {
	tests := []struct {
		src string
		dir parser.SwipeDirection
	}{
		{`test "t"
  scroll down
`, parser.SwipeDown},
		{`test "t"
  scroll down in #my_list
`, parser.SwipeDown},
		{`test "t"
  scroll up on the "Feed" list
`, parser.SwipeUp},
	}
	for _, tc := range tests {
		prog := mustParse(t, tc.src)
		a := firstAction(t, prog.Tests[0].Body)
		if a.Verb != parser.VerbScroll {
			t.Errorf("verb: got %q", a.Verb)
		}
		if a.Direction != tc.dir {
			t.Errorf("direction: got %q, want %q", a.Direction, tc.dir)
		}
	}
}

func TestParser_GoBack(t *testing.T) {
	src := `test "t"
  go back
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbGoBack {
		t.Errorf("verb: got %q", a.Verb)
	}
}

func TestParser_LongPress(t *testing.T) {
	src := `test "t"
  long press on "Photo"
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbLongPress {
		t.Errorf("verb: got %q", a.Verb)
	}
}

// ---- Parser: assertions ----

func TestParser_SeeText(t *testing.T) {
	src := `test "t"
  see "Dashboard"
`
	prog := mustParse(t, src)
	a := firstAssert(t, prog.Tests[0].Body)
	if a.Negated {
		t.Error("should not be negated")
	}
	if a.Sel.Text != "Dashboard" {
		t.Errorf("sel text: %q", a.Sel.Text)
	}
}

func TestParser_DontSee(t *testing.T) {
	src := `test "t"
  don't see "Loading..."
`
	prog := mustParse(t, src)
	a := firstAssert(t, prog.Tests[0].Body)
	if !a.Negated {
		t.Error("should be negated")
	}
}

// FP-13: `dont see` (no apostrophe) is an alias for `don't see`.
func TestParser_DontSee_NoApostropheAlias(t *testing.T) {
	src := `test "t"
  dont see "Loading..."
  dont see #spinner
`
	prog := mustParse(t, src)
	if len(prog.Tests[0].Body) != 2 {
		t.Fatalf("want 2 steps, got %d", len(prog.Tests[0].Body))
	}
	a := firstAssert(t, prog.Tests[0].Body)
	if !a.Negated {
		t.Error("`dont see` should be negated")
	}
	if a.Sel.Text != "Loading..." {
		t.Errorf("sel text: %q", a.Sel.Text)
	}
}

// FP-13: `scroll [dir] until <target> [appears]` and `wait for idle`.
func TestParser_ScrollUntil(t *testing.T) {
	cases := []struct {
		line      string
		dir       parser.SwipeDirection
		untilText string
	}{
		{`scroll down until "Rate this app" appears`, parser.SwipeDown, "Rate this app"},
		{`scroll until "Share streak" is visible`, parser.SwipeDown, "Share streak"},
		{`scroll up until "Top" appears`, parser.SwipeUp, "Top"},
		{`scroll down until #share_streak_button appears`, parser.SwipeDown, "#share_streak_button"},
	}
	for _, c := range cases {
		prog := mustParse(t, "test \"t\"\n  "+c.line+"\n")
		if len(prog.Tests[0].Body) != 1 {
			t.Fatalf("%q: want 1 step, got %d (trailing words leaked into a second step?)", c.line, len(prog.Tests[0].Body))
		}
		a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
		if !ok || a.Verb != parser.VerbScroll {
			t.Fatalf("%q: want scroll action, got %#v", c.line, prog.Tests[0].Body[0])
		}
		if a.Direction != c.dir {
			t.Errorf("%q: direction %q, want %q", c.line, a.Direction, c.dir)
		}
		if a.Until == nil || a.Until.Text != c.untilText {
			t.Errorf("%q: until %+v, want text %q", c.line, a.Until, c.untilText)
		}
	}
}

func TestParser_PlainScrollHasNoUntil(t *testing.T) {
	prog := mustParse(t, "test \"t\"\n  scroll down\n")
	a := prog.Tests[0].Body[0].(parser.ActionStep)
	if a.Until != nil {
		t.Errorf("plain scroll must not set Until, got %+v", a.Until)
	}
}

func TestParser_ScrollUntilRequiresTarget(t *testing.T) {
	if _, err := parser.ParseFile("test \"t\"\n  scroll down until\n"); err == nil {
		t.Fatal("expected a parse error for `scroll down until` with no target")
	}
}

func TestParser_WaitForIdle(t *testing.T) {
	for _, line := range []string{"wait for idle", "wait until idle"} {
		prog := mustParse(t, "test \"t\"\n  "+line+"\n")
		if len(prog.Tests[0].Body) != 1 {
			t.Fatalf("%q: want 1 step, got %d", line, len(prog.Tests[0].Body))
		}
		w, ok := prog.Tests[0].Body[0].(parser.WaitStep)
		if !ok || w.Kind != parser.WaitIdle {
			t.Errorf("%q: want WaitIdle step, got %#v", line, prog.Tests[0].Body[0])
		}
	}
}

func TestParser_SeeExactly(t *testing.T) {
	src := `test "t"
  see exactly 3 "Product" cards
`
	prog := mustParse(t, src)
	a := firstAssert(t, prog.Tests[0].Body)
	if a.Count != 3 {
		t.Errorf("count: got %d, want 3", a.Count)
	}
}

func TestParser_SeeEnabled(t *testing.T) {
	src := `test "t"
  see the "Submit" button is enabled
`
	prog := mustParse(t, src)
	a := firstAssert(t, prog.Tests[0].Body)
	if a.Check != parser.StateEnabled {
		t.Errorf("check: got %v, want enabled", a.Check)
	}
}

func TestParser_SeeWithAI(t *testing.T) {
	src := `test "t"
  see "checkout total looks correct" with ai
`
	prog := mustParse(t, src)
	a := firstAssert(t, prog.Tests[0].Body)
	if !a.WithAI {
		t.Error("should have WithAI set")
	}
	if a.Sel.Text != "checkout total looks correct" {
		t.Errorf("sel text: %q", a.Sel.Text)
	}
}

// TestParser_SeeWithoutAISuffixUnaffected confirms plain "see" steps are
// unaffected by the new "with ai" suffix — WithAI stays false and nothing
// about ordinary parsing regresses.
func TestParser_SeeWithoutAISuffixUnaffected(t *testing.T) {
	src := `test "t"
  see "Dashboard"
`
	prog := mustParse(t, src)
	a := firstAssert(t, prog.Tests[0].Body)
	if a.WithAI {
		t.Error("should not have WithAI set")
	}
}

// TestParser_DontSeeWithAIIsParseError: AI assertions cannot be negated —
// "assert this natural-language claim is false" isn't a coherent primitive,
// so this must fail to parse rather than silently ignoring the "with ai"
// suffix or the negation.
func TestParser_DontSeeWithAIIsParseError(t *testing.T) {
	src := `test "t"
  don't see "checkout total looks correct" with ai
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for \"don't see ... with ai\", got nil")
	}
	if !strings.Contains(err.Error(), "with ai") {
		t.Errorf("error should mention \"with ai\", got: %v", err)
	}
}

func TestParser_AssertNoVisualDefectsWithAI(t *testing.T) {
	src := `test "t"
  assert no visual defects with ai
`
	prog := mustParse(t, src)
	firstAssertNoDefects(t, prog.Tests[0].Body) // fatals if not found
}

// TestParser_AssertNoDefectsWithAI_VisualIsOptional confirms "visual" is an
// optional filler word — "assert no defects with ai" parses the same as
// "assert no visual defects with ai".
func TestParser_AssertNoDefectsWithAI_VisualIsOptional(t *testing.T) {
	src := `test "t"
  assert no defects with ai
`
	prog := mustParse(t, src)
	firstAssertNoDefects(t, prog.Tests[0].Body)
}

// TestParser_AssertNoDefectsWithoutWithAIIsParseError: unlike "see", there
// is no non-AI form of "assert no visual defects" — omitting "with ai" must
// be a parse error, not a silent no-op.
func TestParser_AssertNoDefectsWithoutWithAIIsParseError(t *testing.T) {
	src := `test "t"
  assert no visual defects
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for \"assert no visual defects\" without \"with ai\", got nil")
	}
	if !strings.Contains(err.Error(), "with ai") {
		t.Errorf("error should mention \"with ai\", got: %v", err)
	}
}

// TestParser_AssertWrongWordIsParseError confirms only the documented
// "assert no [visual] defects with ai" phrase is accepted — anything else
// after "assert" errors instead of silently matching as a recipe call or
// similar.
func TestParser_AssertWrongWordIsParseError(t *testing.T) {
	src := `test "t"
  assert no such thing with ai
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for an unsupported \"assert\" phrase, got nil")
	}
}

func TestProgram_UsesAI_TrueForAssertNoDefects(t *testing.T) {
	src := `test "t"
  assert no visual defects with ai
`
	prog := mustParse(t, src)
	if !prog.UsesAI() {
		t.Error("UsesAI() should be true for a program containing assert no visual defects with ai")
	}
}

func TestProgram_UsesAI_TrueForSeeWithAI(t *testing.T) {
	src := `test "t"
  see "x" with ai
`
	prog := mustParse(t, src)
	if !prog.UsesAI() {
		t.Error("UsesAI() should be true for a program containing see ... with ai")
	}
}

func TestProgram_UsesAI_FalseWithoutAI(t *testing.T) {
	src := `test "t"
  see "Dashboard"
  tap "Sign In"
`
	prog := mustParse(t, src)
	if prog.UsesAI() {
		t.Error("UsesAI() should be false for a program with no AI-backed steps")
	}
}

// ---- Parser: read "..." with ai into <var> (Phase 4) ----

func TestParser_ReadWithAIIntoVar(t *testing.T) {
	src := `test "t"
  read "the 6-digit OTP code" with ai into otp
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbReadWithAI {
		t.Fatalf("verb = %v, want VerbReadWithAI", a.Verb)
	}
	if a.Text != "the 6-digit OTP code" {
		t.Errorf("query text = %q, want %q", a.Text, "the 6-digit OTP code")
	}
	if a.Name != "otp" {
		t.Errorf("target var = %q, want %q", a.Name, "otp")
	}
}

// TestParser_ReadWithoutWithAIIsParseError: no non-AI form of "read ... into"
// exists — omitting "with ai" must be a parse error, not a silent no-op.
func TestParser_ReadWithoutWithAIIsParseError(t *testing.T) {
	src := `test "t"
  read "the OTP code" into otp
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for \"read ... into\" without \"with ai\", got nil")
	}
	if !strings.Contains(err.Error(), "with ai") {
		t.Errorf("error should mention \"with ai\", got: %v", err)
	}
}

// TestParser_ReadWithAIWithoutIntoIsParseError confirms a missing "into
// <var>" clause is also a parse error, not silently dropped.
func TestParser_ReadWithAIWithoutIntoIsParseError(t *testing.T) {
	src := `test "t"
  read "the OTP code" with ai
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for \"read ... with ai\" missing \"into <var>\", got nil")
	}
	if !strings.Contains(err.Error(), "into") {
		t.Errorf("error should mention \"into\", got: %v", err)
	}
}

func TestProgram_UsesAI_TrueForReadWithAI(t *testing.T) {
	src := `test "t"
  read "the OTP code" with ai into otp
`
	prog := mustParse(t, src)
	if !prog.UsesAI() {
		t.Error("UsesAI() should be true for a program containing read ... with ai into")
	}
}

// ---- Parser: wait steps ----

// TestParser_Drag covers PT-19: "to" was never actually consumable anywhere
// in the grammar (missing from fillerWords, and used nowhere else), so
// `drag <sel> to <sel>` — the documented syntax — always failed to parse
// the second selector correctly.
func TestParser_Drag(t *testing.T) {
	src := `test "t"
  drag #drag_source to #drag_target
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbDrag {
		t.Fatalf("verb: got %q, want %q", a.Verb, parser.VerbDrag)
	}
	if a.Sel == nil || a.Sel.Kind != parser.SelectorID || a.Sel.Text != "#drag_source" {
		t.Errorf("from selector: got %+v", a.Sel)
	}
	if a.To == nil || a.To.Kind != parser.SelectorID || a.To.Text != "#drag_target" {
		t.Errorf("to selector: got %+v", a.To)
	}
}

func TestParser_WaitUntilAppears(t *testing.T) {
	src := `test "t"
  wait until "Home" appears
`
	prog := mustParse(t, src)
	var w parser.WaitStep
	for _, s := range prog.Tests[0].Body {
		if ws, ok := s.(parser.WaitStep); ok {
			w = ws
		}
	}
	if w.Kind != parser.WaitAppears {
		t.Errorf("wait kind: got %v", w.Kind)
	}
	if w.Target != "Home" {
		t.Errorf("wait target: %q", w.Target)
	}
}

// TestParser_WaitUntilIDAppears mirrors TestParser_WaitUntilAppears but for
// an id target — locks in that the '#' prefix survives parsing intact
// (PT-06: the Dart agent detects the prefix at runtime to dispatch an id
// selector instead of a text one; if the parser ever stripped or mangled it,
// that detection would silently break again).
func TestParser_WaitUntilIDAppears(t *testing.T) {
	src := `test "t"
  wait until #refresh_button appears
`
	prog := mustParse(t, src)
	var w parser.WaitStep
	for _, s := range prog.Tests[0].Body {
		if ws, ok := s.(parser.WaitStep); ok {
			w = ws
		}
	}
	if w.Kind != parser.WaitAppears {
		t.Errorf("wait kind: got %v", w.Kind)
	}
	if w.Target != "#refresh_button" {
		t.Errorf("wait target: got %q, want %q", w.Target, "#refresh_button")
	}
}

func TestParser_WaitDuration(t *testing.T) {
	src := `test "t"
  wait 2 seconds
`
	prog := mustParse(t, src)
	for _, s := range prog.Tests[0].Body {
		if w, ok := s.(parser.WaitStep); ok {
			if w.Kind != parser.WaitDuration {
				t.Errorf("kind: got %v", w.Kind)
			}
			if w.Duration != 2.0 {
				t.Errorf("duration: got %f", w.Duration)
			}
		}
	}
}

func TestParser_WaitPageLoad(t *testing.T) {
	src := `test "t"
  wait for the page to load
`
	prog := mustParse(t, src)
	// PT-20: this used to also pass with the bug present, because it only
	// asserted the Kind of whatever WaitStep happened to appear — it never
	// checked that "for the page to load" was fully consumed as PART of
	// that one step, rather than leaking "page to load" as a second, stray
	// statement. Assert the body has exactly one step.
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("body: got %d steps, want exactly 1 (leftover tokens leaking "+
			"into a stray statement?): %+v", len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	w, ok := prog.Tests[0].Body[0].(parser.WaitStep)
	if !ok {
		t.Fatalf("step: got %T, want parser.WaitStep", prog.Tests[0].Body[0])
	}
	if w.Kind != parser.WaitPageLoad {
		t.Errorf("kind: got %v, want page_load", w.Kind)
	}
}

// TestParser_WaitForPageToLoadNoThe covers PT-20: the same verb without
// "the" ("wait for page to load", also documented on flutterprobe.dev).
func TestParser_WaitForPageToLoadNoThe(t *testing.T) {
	src := `test "t"
  wait for page to load
`
	prog := mustParse(t, src)
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("body: got %d steps, want exactly 1: %+v", len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	w, ok := prog.Tests[0].Body[0].(parser.WaitStep)
	if !ok {
		t.Fatalf("step: got %T, want parser.WaitStep", prog.Tests[0].Body[0])
	}
	if w.Kind != parser.WaitPageLoad {
		t.Errorf("kind: got %v, want page_load", w.Kind)
	}
}

// TestParser_WaitForNetworkIdle covers PT-20: "wait for network idle" used
// to produce a WaitPageLoad step (wrong kind) plus a stray, unconsumed
// "network idle" statement that failed at runtime as an unknown recipe
// call — invisible to `probe lint`, since both halves parse as
// individually-valid syntax.
func TestParser_WaitForNetworkIdle(t *testing.T) {
	src := `test "t"
  wait for network idle
`
	prog := mustParse(t, src)
	if len(prog.Tests[0].Body) != 1 {
		t.Fatalf("body: got %d steps, want exactly 1: %+v", len(prog.Tests[0].Body), prog.Tests[0].Body)
	}
	w, ok := prog.Tests[0].Body[0].(parser.WaitStep)
	if !ok {
		t.Fatalf("step: got %T, want parser.WaitStep", prog.Tests[0].Body[0])
	}
	if w.Kind != parser.WaitNetworkIdle {
		t.Errorf("kind: got %v, want network_idle", w.Kind)
	}
}

// ---- Parser: control flow ----

func TestParser_Conditional(t *testing.T) {
	src := `test "t"
  open the app
  if "Allow Notifications" appears
    tap "Not Now"
  see "Home"
`
	prog := mustParse(t, src)
	hasConditional := false
	for _, s := range prog.Tests[0].Body {
		if c, ok := s.(parser.ConditionalStep); ok {
			hasConditional = true
			if c.Condition != "Allow Notifications" {
				t.Errorf("condition: %q", c.Condition)
			}
			if len(c.Then) == 0 {
				t.Error("then branch is empty")
			}
		}
	}
	if !hasConditional {
		t.Error("no conditional step found")
	}
}

// TestParser_ElseIsAcceptedAsOtherwiseAlias covers PT-02(d): "else" previously
// lexed as a plain identifier, was silently treated as an unknown recipe
// call (a sibling step of the "if", not nested inside it), and its body ran
// unconditionally regardless of the "if" condition. "else" must now behave
// exactly like "otherwise".
func TestParser_ElseIsAcceptedAsOtherwiseAlias(t *testing.T) {
	src := `test "t"
  open the app
  if "Allow Notifications" appears
    tap "Not Now"
  else
    tap "Continue"
  see "Home"
`
	prog := mustParse(t, src)
	var cond *parser.ConditionalStep
	for _, s := range prog.Tests[0].Body {
		if c, ok := s.(parser.ConditionalStep); ok {
			cond = &c
		}
	}
	if cond == nil {
		t.Fatal("no conditional step found")
	}
	if len(cond.Then) == 0 {
		t.Error("then branch is empty")
	}
	if len(cond.Else) == 0 {
		t.Fatal("else branch is empty — 'else' was not recognized as an alias for 'otherwise'")
	}
}

// TestParser_UnquotedPlaceholderIsParseError covers PT-02(b): an unquoted
// <email>-style placeholder previously had both angle brackets silently
// dropped by the lexer, leaving a bare identifier that gets typed/matched as
// literal text with zero indication anything went wrong.
func TestParser_UnquotedPlaceholderIsParseError(t *testing.T) {
	src := `test "t"
  open the app
  type <email> into the "Email" field
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for an unquoted placeholder, got nil")
	}
	if !strings.Contains(err.Error(), "<email>") {
		t.Errorf("error should name the placeholder, got: %v", err)
	}
	if !strings.Contains(err.Error(), "quot") {
		t.Errorf("error should suggest quoting the placeholder, got: %v", err)
	}
}

// TestParser_QuotedPlaceholderStillWorks confirms the fix for (b) didn't
// break the correct, already-documented quoted-placeholder pattern.
func TestParser_QuotedPlaceholderStillWorks(t *testing.T) {
	src := `test "t"
  open the app
  type "<email>" into the "Email" field
`
	mustParse(t, src)
}

// TestParser_LoneAngleBracketIsParseError covers the case where '<' isn't
// placeholder-shaped at all (no matching '>' on the line) — it should still
// be a clear parse error rather than a silently-dropped character.
func TestParser_LoneAngleBracketIsParseError(t *testing.T) {
	src := `test "t"
  open the app
  tap < "Something"
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for a lone '<' with no matching '>', got nil")
	}
}

func TestParser_Loop(t *testing.T) {
	src := `test "t"
  open the app
  repeat 3 times
    tap "Heart"
    wait 1 seconds
  see "3 items"
`
	prog := mustParse(t, src)
	hasLoop := false
	for _, s := range prog.Tests[0].Body {
		if l, ok := s.(parser.LoopStep); ok {
			hasLoop = true
			if l.Count != 3 {
				t.Errorf("loop count: got %d, want 3", l.Count)
			}
			if len(l.Body) < 1 {
				t.Error("loop body is empty")
			}
		}
	}
	if !hasLoop {
		t.Error("no loop step found")
	}
}

func TestParser_Retry(t *testing.T) {
	src := `test "t"
  open the app
  retry 3 times
    tap "Flaky Button"
    see "Success"
  see "Done"
`
	prog := mustParse(t, src)
	hasRetry := false
	for _, s := range prog.Tests[0].Body {
		if r, ok := s.(parser.RetryStep); ok {
			hasRetry = true
			if r.Count != 3 {
				t.Errorf("retry count: got %d, want 3", r.Count)
			}
			if len(r.Body) != 2 {
				t.Errorf("retry body: got %d steps, want 2", len(r.Body))
			}
		}
	}
	if !hasRetry {
		t.Error("no retry step found")
	}
}

func TestParser_Retry_DefaultCountIsOne(t *testing.T) {
	src := `test "t"
  retry
    tap "X"
`
	prog := mustParse(t, src)
	r, ok := prog.Tests[0].Body[0].(parser.RetryStep)
	if !ok {
		t.Fatal("expected RetryStep")
	}
	if r.Count != 1 {
		t.Errorf("default retry count: got %d, want 1", r.Count)
	}
}

func TestParser_ActionOptional(t *testing.T) {
	src := `test "t"
  tap "Maybe There" optional
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if !a.Optional {
		t.Error("expected Optional to be true")
	}
	if a.IfVisible {
		t.Error("expected IfVisible to be false — only \"optional\" was written")
	}
}

func TestParser_ActionWithoutOptional_DefaultsFalse(t *testing.T) {
	src := `test "t"
  tap "Always There"
`
	prog := mustParse(t, src)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Optional {
		t.Error("expected Optional to default to false")
	}
}

func TestParser_AssertOptional(t *testing.T) {
	src := `test "t"
  see "Maybe There" optional
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.AssertStep)
	if !ok {
		t.Fatal("expected AssertStep")
	}
	if !a.Optional {
		t.Error("expected Optional to be true")
	}
}

func TestParser_CompareShot_NoScope(t *testing.T) {
	src := `test "t"
  compare screenshot "home_screen"
`
	prog := mustParse(t, src)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbCompareShot {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbCompareShot)
	}
	if a.Name != "home_screen" {
		t.Errorf("name: got %q, want %q", a.Name, "home_screen")
	}
	if a.Sel != nil {
		t.Errorf("expected no scope selector, got %+v", a.Sel)
	}
}

// TestParser_CompareShot_ElementScoped covers E-2: `compare screenshot "x"
// of "Widget"` must parse the trailing "of <selector>" as a scope, even
// though "of" is normally a filler word silently stripped everywhere else.
func TestParser_CompareShot_ElementScoped(t *testing.T) {
	src := `test "t"
  compare screenshot "price_tag" of "Price Label"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Name != "price_tag" {
		t.Errorf("name: got %q, want %q", a.Name, "price_tag")
	}
	if a.Sel == nil {
		t.Fatal("expected a scope selector, got nil")
	}
	if a.Sel.Text != "Price Label" {
		t.Errorf("scope selector text: got %q, want %q", a.Sel.Text, "Price Label")
	}
}

func TestParser_CompareShot_ElementScopedByID(t *testing.T) {
	src := `test "t"
  compare screenshot "avatar" of #user_avatar
`
	prog := mustParse(t, src)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Sel == nil {
		t.Fatal("expected a scope selector, got nil")
	}
	if a.Sel.Kind != parser.SelectorID || a.Sel.Text != "#user_avatar" {
		t.Errorf("scope selector: got kind=%v text=%q, want id #user_avatar", a.Sel.Kind, a.Sel.Text)
	}
}

// ---- Parser: dart blocks ----

func TestParser_DartBlock(t *testing.T) {
	src := `test "t"
  open the app
  run dart:
    final count = agent.findAll(type: "Card").length;
    expect(count > 0, "expected cards");
  see "Dashboard"
`
	prog := mustParse(t, src)
	hasDart := false
	for _, s := range prog.Tests[0].Body {
		if d, ok := s.(parser.DartBlock); ok {
			hasDart = true
			if d.Code == "" {
				t.Error("dart block code is empty")
			}
		}
	}
	if !hasDart {
		t.Error("no dart block found")
	}
}

// ---- Parser: data-driven tests ----

func TestParser_DataDrivenTest(t *testing.T) {
	src := `test "login validation"
  open the app
  tap "Sign In"
  type "<email>" into the "Email" field
  type "<password>" into the "Password" field
  tap "Continue"
  see "<expected>"

with examples:
  email               password   expected
  "valid@test.com"    "pass123"  "Dashboard"
  ""                  "pass123"  "Email is required"
  "valid@test.com"    ""         "Password is required"
`
	prog := mustParse(t, src)
	assertTestCount(t, prog, 1)
	test := prog.Tests[0]
	if test.Examples == nil {
		t.Fatal("examples block is nil")
	}
	if len(test.Examples.Headers) < 3 {
		t.Errorf("headers: got %d, want 3", len(test.Examples.Headers))
	}
	if len(test.Examples.Rows) != 3 {
		t.Errorf("rows: got %d, want 3", len(test.Examples.Rows))
	}
}

// ---- Parser: hooks ----

func TestParser_Hooks(t *testing.T) {
	src := `before each test
  open the app

on failure
  take a screenshot called "failure"
  dump the widget tree

after each test
  close the app

test "profile test"
  tap "Profile"
  see "Account Settings"
`
	prog := mustParse(t, src)
	if len(prog.Hooks) < 2 {
		t.Errorf("hooks: got %d, want ≥2", len(prog.Hooks))
	}
	assertTestCount(t, prog, 1)
}

// ---- Parser: mock blocks ----

func TestParser_MockBlock(t *testing.T) {
	src := `test "error handling"
  when the app calls GET "/api/products"
    respond with 500 and body "{ \"error\": \"Server Down\" }"
  open the app
  see "Something went wrong"
`
	prog := mustParse(t, src)
	hasMock := false
	for _, s := range prog.Tests[0].Body {
		if m, ok := s.(parser.MockBlock); ok {
			hasMock = true
			if m.Method != "GET" {
				t.Errorf("method: %q", m.Method)
			}
			if m.Status != 500 {
				t.Errorf("status: %d", m.Status)
			}
		}
	}
	if !hasMock {
		t.Error("no mock block found")
	}
}

// ---- Parser: forgiving parser ----

func TestParser_ForgivingParser(t *testing.T) {
	// All of these should parse to tap actions
	cases := []string{
		`test "t"
  tap "Sign In"
`,
		`test "t"
  tap on "Sign In"
`,
		`test "t"
  tap on the "Sign In" button
`,
	}
	for _, src := range cases {
		prog := mustParse(t, src)
		a := firstAction(t, prog.Tests[0].Body)
		if a.Verb != parser.VerbTap {
			t.Errorf("forgiving tap: got %q\nsource: %s", a.Verb, src)
		}
		if a.Sel == nil || a.Sel.Text != "Sign In" {
			t.Errorf("forgiving tap selector: %v\nsource: %s", a.Sel, src)
		}
	}
}

// ---- Parser: full flow ----

func TestParser_FullLoginFlow(t *testing.T) {
	src := `test "a user can sign in with valid credentials"
  open the app
  wait until "Welcome" appears
  tap on "Sign In"
  type "user@example.com" into the "Email" field
  type "mypassword" into the "Password" field
  tap on "Continue"
  see "Dashboard"
  see "Hello, Alex" in the greeting area
`
	prog := mustParse(t, src)
	assertTestCount(t, prog, 1)
	steps := prog.Tests[0].Body
	if len(steps) < 7 {
		t.Errorf("expected ≥7 steps, got %d", len(steps))
	}
}

func TestParser_FullRecipeFlow(t *testing.T) {
	src := `use "recipes/login.probe"

test "user can add item to cart"
  sign in as "shopper@test.com" with password "shop123"
  tap "Products"
  tap the 1st "Add to Cart" button
  tap "View Cart"
  see "1 item" in the cart summary
  see "Checkout" button is enabled
`
	prog := mustParse(t, src)
	assertTestCount(t, prog, 1)
	if len(prog.Uses) == 0 {
		t.Error("no use statements")
	}
}

func TestParser_EmptyFile(t *testing.T) {
	prog := mustParse(t, "")
	assertTestCount(t, prog, 0)
}

func TestParser_CommentsOnly(t *testing.T) {
	prog := mustParse(t, `# just comments
# nothing here
`)
	assertTestCount(t, prog, 0)
}

// ---- Parser: beforeAll / afterAll hooks ----

func TestParser_BeforeAllHook(t *testing.T) {
	src := `before all
  open the app

test "t"
  see "Home"
`
	prog := mustParse(t, src)
	if len(prog.Hooks) != 1 {
		t.Fatalf("hooks: got %d, want 1", len(prog.Hooks))
	}
	if prog.Hooks[0].Kind != parser.HookBeforeAll {
		t.Errorf("hook kind: got %q, want %q", prog.Hooks[0].Kind, parser.HookBeforeAll)
	}
	if len(prog.Hooks[0].Body) == 0 {
		t.Error("beforeAll body is empty")
	}
}

func TestParser_AfterAllHook(t *testing.T) {
	src := `after all tests
  take a screenshot called "final"

test "t"
  see "Home"
`
	prog := mustParse(t, src)
	if len(prog.Hooks) != 1 {
		t.Fatalf("hooks: got %d, want 1", len(prog.Hooks))
	}
	if prog.Hooks[0].Kind != parser.HookAfterAll {
		t.Errorf("hook kind: got %q, want %q", prog.Hooks[0].Kind, parser.HookAfterAll)
	}
}

// ---- Parser: new E2E commands (v0.4.0) ----

func TestParser_KillApp(t *testing.T) {
	src := `test "t"
  kill the app
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbKill {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbKill)
	}
}

// TestParser_DumpTree_Short and TestParser_DumpTree_Long cover R-5: neither
// documented form of dump-tree consumed its trailing words ("tree" /
// "widget tree"), so both misparsed into a second, stray "unknown recipe
// call" step on the same line — this asserts exactly one step, which the
// pre-fix parser could not produce for either form.
func TestParser_DumpTree_Short(t *testing.T) {
	src := `test "t"
  dump tree
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbDumpTree {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbDumpTree)
	}
}

func TestParser_DumpTree_Long(t *testing.T) {
	src := `test "t"
  dump the widget tree
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbDumpTree {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbDumpTree)
	}
}

// TestParser_SaveDeviceLogs covers R-5's second half: "device logs" was
// left unconsumed after "save", misparsing into a stray "unknown recipe
// call" step.
func TestParser_SaveDeviceLogs(t *testing.T) {
	src := `test "t"
  save device logs
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbSaveLogs {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbSaveLogs)
	}
}

func TestParser_CopyClipboard(t *testing.T) {
	src := `test "t"
  copy "hello@test.com" to clipboard
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbCopyClipboard {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbCopyClipboard)
	}
	if a.Text != "hello@test.com" {
		t.Errorf("text: got %q, want %q", a.Text, "hello@test.com")
	}
}

func TestParser_PasteClipboard(t *testing.T) {
	src := `test "t"
  paste from clipboard
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbPasteClipboard {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbPasteClipboard)
	}
}

func TestParser_SetLocation(t *testing.T) {
	src := `test "t"
  set location 37.7749, -122.4194
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbSetLocation {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbSetLocation)
	}
	if a.Name != "37.7749,-122.4194" {
		t.Errorf("location: got %q, want %q", a.Name, "37.7749,-122.4194")
	}
}

// TestParser_SetAppearance covers `set appearance` with the filler word and both quote styles, and refuses any other
// value when the file is parsed, so a typo fails before a device is touched.
func TestParser_SetAppearance(t *testing.T) {
	for _, tc := range []struct {
		name string
		step string
		want string // the mode; "" means the line must not parse
	}{
		{name: "dark", step: "set appearance dark", want: "dark"},
		{name: "light with the filler to", step: "set appearance to light", want: "light"},
		{name: "auto quoted", step: `set appearance "auto"`, want: "auto"},
		{name: "dark quoted", step: `set appearance "dark"`, want: "dark"},
		{name: "unknown value", step: "set appearance blue", want: ""},
		{name: "capital letter", step: "set appearance Dark", want: ""},
		{name: "no value", step: "set appearance", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + tc.step + "\n")
			if tc.want == "" {
				if err == nil {
					t.Fatalf("%q parsed, want a parse error", tc.step)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse error: %v", err)
			}
			a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
			if !ok || a.Verb != parser.VerbSetAppearance || a.Name != tc.want {
				t.Errorf("step = %+v, want set_appearance %q", prog.Tests[0].Body[0], tc.want)
			}
		})
	}
}

// TestParser_SetAppearanceTrailingTextIsAStepOfItsOwn pins what text after the value does: it is not rejected, the
// line ends after the value, and the rest is read as the next statement, the same as after set language.
func TestParser_SetAppearanceTrailingTextIsAStepOfItsOwn(t *testing.T) {
	prog := mustParse(t, "test \"t\"\n  set appearance dark extra words\n")
	assertStepCount(t, prog.Tests[0].Body, 2)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok || a.Verb != parser.VerbSetAppearance || a.Name != "dark" {
		t.Errorf("first step = %+v, want set_appearance dark", prog.Tests[0].Body[0])
	}
}

// TestParser_SetAirplaneMode covers `set airplane mode` with bare, quoted and `to` forms, and refuses any other value when
// the file is parsed. enabled and disabled are Maestro's words, not ProbeScript's, so they are refused too.
func TestParser_SetAirplaneMode(t *testing.T) {
	for _, tc := range []struct {
		name string
		step string
		want string // the state; "" means the line must not parse
	}{
		{name: "on", step: "set airplane mode on", want: "on"},
		{name: "off", step: "set airplane mode off", want: "off"},
		{name: "off with the filler to", step: "set airplane mode to off", want: "off"},
		{name: "on quoted", step: `set airplane mode "on"`, want: "on"},
		{name: "enabled is Maestro's word", step: "set airplane mode enabled", want: ""},
		{name: "disabled is Maestro's word", step: "set airplane mode disabled", want: ""},
		{name: "unknown value", step: "set airplane mode maybe", want: ""},
		{name: "capital letter", step: "set airplane mode On", want: ""},
		{name: "no value", step: "set airplane mode", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := parser.ParseFile("test \"t\"\n  " + tc.step + "\n")
			if tc.want == "" {
				if err == nil {
					t.Fatalf("%q parsed, want a parse error", tc.step)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse error: %v", err)
			}
			a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
			if !ok || a.Verb != parser.VerbSetAirplaneMode || a.Name != tc.want {
				t.Errorf("step = %+v, want set_airplane_mode %q", prog.Tests[0].Body[0], tc.want)
			}
		})
	}
}

// TestParser_Travel covers the FP-6 `travel to ... over N seconds` block:
// an indented list of waypoints followed by a sibling duration clause at the
// same indent level as "travel to" (the same trailing-clause shape as `test
// "..." ... with examples:`). Also confirms a step following the whole
// block still parses as a normal sibling, not swallowed into the route.
func TestParser_Travel(t *testing.T) {
	src := `test "t"
  travel to
    37.7749, -122.4194
    37.7849, -122.4094
  over 10 seconds
  see "Arrived"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 2)

	tr, ok := prog.Tests[0].Body[0].(parser.TravelStep)
	if !ok {
		t.Fatalf("step 0: got %T, want parser.TravelStep", prog.Tests[0].Body[0])
	}
	if len(tr.Waypoints) != 2 {
		t.Fatalf("waypoints: got %d, want 2", len(tr.Waypoints))
	}
	if tr.Waypoints[0].Lat != "37.7749" || tr.Waypoints[0].Lng != "-122.4194" {
		t.Errorf("waypoint 0: got %+v", tr.Waypoints[0])
	}
	if tr.Waypoints[1].Lat != "37.7849" || tr.Waypoints[1].Lng != "-122.4094" {
		t.Errorf("waypoint 1: got %+v", tr.Waypoints[1])
	}
	if tr.Duration != 10 {
		t.Errorf("duration: got %v, want 10", tr.Duration)
	}

	if _, ok := prog.Tests[0].Body[1].(parser.AssertStep); !ok {
		t.Fatalf("step 1: got %T, want parser.AssertStep (sibling after the travel block)", prog.Tests[0].Body[1])
	}
}

// TestParser_Travel_NoOverClause confirms "over N seconds" is optional —
// Duration stays 0 (unspecified) when it's omitted, leaving the executor to
// pick a sane default rather than the parser rejecting a route with no
// explicit pace.
func TestParser_Travel_NoOverClause(t *testing.T) {
	src := `test "t"
  travel to
    37.7749, -122.4194
    37.7849, -122.4094
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	tr, ok := prog.Tests[0].Body[0].(parser.TravelStep)
	if !ok {
		t.Fatalf("step 0: got %T, want parser.TravelStep", prog.Tests[0].Body[0])
	}
	if len(tr.Waypoints) != 2 {
		t.Fatalf("waypoints: got %d, want 2", len(tr.Waypoints))
	}
	if tr.Duration != 0 {
		t.Errorf("duration: got %v, want 0 (unspecified)", tr.Duration)
	}
}

// TestParser_Travel_NegativeCoordinates guards the same PT-24-class
// regression TestParser_SetLocationNegativeCoordinates guards for `set
// location` — travel waypoints reuse the exact same coordinate-line parsing
// (parseCoordinateLine), so a standalone "-" must still lex as its own
// token and reattach to the number that follows it.
func TestParser_Travel_NegativeCoordinates(t *testing.T) {
	src := `test "t"
  travel to
    -33.8688, 151.2093
    -33.8788, 151.2193
  over 4 seconds
`
	prog := mustParse(t, src)
	tr, ok := prog.Tests[0].Body[0].(parser.TravelStep)
	if !ok {
		t.Fatalf("step 0: got %T, want parser.TravelStep", prog.Tests[0].Body[0])
	}
	if tr.Waypoints[0].Lat != "-33.8688" || tr.Waypoints[0].Lng != "151.2093" {
		t.Errorf("waypoint 0: got %+v", tr.Waypoints[0])
	}
	if tr.Waypoints[1].Lat != "-33.8788" || tr.Waypoints[1].Lng != "151.2193" {
		t.Errorf("waypoint 1: got %+v", tr.Waypoints[1])
	}
}

// TestParser_Travel_ThreeWaypoints confirms waypoint order is preserved for
// routes with more than one leg.
func TestParser_Travel_ThreeWaypoints(t *testing.T) {
	src := `test "t"
  travel to
    37.7749, -122.4194
    37.7849, -122.4094
    37.7949, -122.3994
  over 20 seconds
`
	prog := mustParse(t, src)
	tr, ok := prog.Tests[0].Body[0].(parser.TravelStep)
	if !ok {
		t.Fatalf("step 0: got %T, want parser.TravelStep", prog.Tests[0].Body[0])
	}
	if len(tr.Waypoints) != 3 {
		t.Fatalf("waypoints: got %d, want 3", len(tr.Waypoints))
	}
	wantLat := []string{"37.7749", "37.7849", "37.7949"}
	for i, w := range wantLat {
		if tr.Waypoints[i].Lat != w {
			t.Errorf("waypoint %d lat: got %q, want %q", i, tr.Waypoints[i].Lat, w)
		}
	}
	if tr.Duration != 20 {
		t.Errorf("duration: got %v, want 20", tr.Duration)
	}
}

// TestParser_Travel_MalformedWaypointIsParseError confirms a line inside the
// block that isn't a "lat, lng" pair (here, a single bare number) is
// rejected at parse time rather than silently producing a garbage waypoint.
func TestParser_Travel_MalformedWaypointIsParseError(t *testing.T) {
	src := `test "t"
  travel to
    37.7749
  over 5 seconds
`
	_, err := parser.ParseFile(src)
	if err == nil {
		t.Fatal("expected a parse error for a waypoint missing its longitude, got nil")
	}
}

func TestParser_VerifyBrowser(t *testing.T) {
	src := `test "t"
  verify external browser opened
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a, ok := prog.Tests[0].Body[0].(parser.ActionStep)
	if !ok {
		t.Fatal("expected ActionStep")
	}
	if a.Verb != parser.VerbVerifyBrowser {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbVerifyBrowser)
	}
}

func TestParser_HTTPCallGET(t *testing.T) {
	src := `test "t"
  call GET "https://api.example.com/health"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	h, ok := prog.Tests[0].Body[0].(parser.HTTPCallStep)
	if !ok {
		t.Fatal("expected HTTPCallStep")
	}
	if h.Method != "GET" {
		t.Errorf("method: %q", h.Method)
	}
	if h.URL != "https://api.example.com/health" {
		t.Errorf("url: %q", h.URL)
	}
	if h.Body != "" {
		t.Errorf("body should be empty: %q", h.Body)
	}
}

func TestParser_HTTPCallPOSTWithBody(t *testing.T) {
	src := `test "t"
  call POST "https://api.example.com/users" with body "{\"name\":\"test\"}"
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	h, ok := prog.Tests[0].Body[0].(parser.HTTPCallStep)
	if !ok {
		t.Fatal("expected HTTPCallStep")
	}
	if h.Method != "POST" {
		t.Errorf("method: %q", h.Method)
	}
	if h.Body == "" {
		t.Error("body should not be empty")
	}
}

func TestParser_HTTPCallDELETE(t *testing.T) {
	src := `test "t"
  call DELETE "https://api.example.com/users/1"
`
	prog := mustParse(t, src)
	h, ok := prog.Tests[0].Body[0].(parser.HTTPCallStep)
	if !ok {
		t.Fatal("expected HTTPCallStep")
	}
	if h.Method != "DELETE" {
		t.Errorf("method: %q", h.Method)
	}
}

func TestParser_HTTPCallParts(t *testing.T) {
	tests := []struct {
		name string
		line string
		want parser.HTTPCallStep
	}{
		{"patch", `call PATCH "u" with body "{}"`, parser.HTTPCallStep{Method: "PATCH", URL: "u", Body: "{}"}},
		{"patch lower case", `call patch "u"`, parser.HTTPCallStep{Method: "PATCH", URL: "u"}},
		{"head", `call HEAD "u"`, parser.HTTPCallStep{Method: "HEAD", URL: "u"}},
		{"options", `call OPTIONS "u"`, parser.HTTPCallStep{Method: "OPTIONS", URL: "u"}},
		{"no method is GET", `call "u"`, parser.HTTPCallStep{Method: "GET", URL: "u"}},
		{"bare body", `call POST "u" with "x"`, parser.HTTPCallStep{Method: "POST", URL: "u", Body: "x"}},
		{"headers in order", `call GET "u" with header "A: 1" and header "B: x: y"`,
			parser.HTTPCallStep{Method: "GET", URL: "u", Headers: []string{"A: 1", "B: x: y"}}},
		{"header, body, header", `call POST "u" with header "A: 1" with body "b" and header "C: 3"`,
			parser.HTTPCallStep{Method: "POST", URL: "u", Body: "b", Headers: []string{"A: 1", "C: 3"}}},
		{"multipart", `call POST "u" with field "t" "v" and file "f" "a/b.png" and field "u" "w"`,
			parser.HTTPCallStep{Method: "POST", URL: "u", Form: []parser.CallField{{Name: "t", Value: "v"}, {Name: "f", Value: "a/b.png", File: true}, {Name: "u", Value: "w"}}}},
		{"store json", `call GET "u" and store json "data.id" as id and store json "x[0]" as "y"`,
			parser.HTTPCallStep{Method: "GET", URL: "u", Stores: []parser.CallStore{{Path: "data.id", Var: "id"}, {Path: "x[0]", Var: "y"}}}},
		{"everything", `call POST "u" with header "A: 1" and field "t" "v" and store json "k" as k`,
			parser.HTTPCallStep{Method: "POST", URL: "u", Headers: []string{"A: 1"}, Form: []parser.CallField{{Name: "t", Value: "v"}}, Stores: []parser.CallStore{{Path: "k", Var: "k"}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prog := mustParse(t, "test \"t\"\n  "+tc.line+"\n")
			assertStepCount(t, prog.Tests[0].Body, 1)
			got, ok := prog.Tests[0].Body[0].(parser.HTTPCallStep)
			if !ok {
				t.Fatalf("got %T, want HTTPCallStep", prog.Tests[0].Body[0])
			}
			got.Line = 0
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// A part the call cannot read is an error, never a part that is silently dropped (a header lost that way sends a request the test did not ask for).
func TestParser_HTTPCallPartErrors(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{"unknown part", `call GET "u" with cookie "a=b"`, "after \"with\" or \"and\""},
		{"header without a string", `call GET "u" with header`, "Name: value"},
		{"header without a colon", `call GET "u" with header "Accept"`, "Name: value"},
		{"header without a name", `call GET "u" with header ": x"`, "Name: value"},
		{"field without a value", `call POST "u" with field "a"`, "after the field name"},
		{"file without a path", `call POST "u" with file "a"`, "path of the file"},
		{"field without a name", `call POST "u" with field`, "form field name"},
		{"body and form", `call POST "u" with body "x" and field "a" "b"`, "not both"},
		{"form and body", `call POST "u" with field "a" "b" and body "x"`, "not both"},
		{"two bodies", `call POST "u" with body "x" and body "y"`, "one body"},
		{"body without a string", `call POST "u" with body`, "quoted body"},
		{"store without json", `call GET "u" and store "x" as y`, "json"},
		{"store json without a path", `call GET "u" and store json as y`, "JSON path"},
		{"store json without a name", `call GET "u" and store json "a" as`, "variable name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parser.ParseFile("test \"t\"\n  " + tc.line + "\n")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestParser_ExamplesFromCSV(t *testing.T) {
	src := `test "t"
  type "<email>" into "Email"

with examples from "data/users.csv"
`
	prog := mustParse(t, src)
	if prog.Tests[0].Examples == nil {
		t.Fatal("examples is nil")
	}
	if prog.Tests[0].Examples.Source != "data/users.csv" {
		t.Errorf("source: %q", prog.Tests[0].Examples.Source)
	}
}

func TestParser_BeforeAllAndBeforeEach(t *testing.T) {
	src := `before all
  open the app

before each test
  see "Home"

after all
  close the app

test "t1"
  tap "Button"

test "t2"
  tap "Other"
`
	prog := mustParse(t, src)
	if len(prog.Hooks) != 3 {
		t.Fatalf("hooks: got %d, want 3", len(prog.Hooks))
	}
	kinds := map[parser.HookKind]int{}
	for _, h := range prog.Hooks {
		kinds[h.Kind]++
	}
	if kinds[parser.HookBeforeAll] != 1 {
		t.Errorf("beforeAll count: %d", kinds[parser.HookBeforeAll])
	}
	if kinds[parser.HookBeforeEach] != 1 {
		t.Errorf("beforeEach count: %d", kinds[parser.HookBeforeEach])
	}
	if kinds[parser.HookAfterAll] != 1 {
		t.Errorf("afterAll count: %d", kinds[parser.HookAfterAll])
	}
	assertTestCount(t, prog, 2)
}

// ---- Composite test parser tests ----

func TestComposite_BasicParse(t *testing.T) {
	src := `composite test "two devices"
  devices
    A: iPhone 15 Simulator
    B: Pixel 9 Emulator

  A:
    tap "Login"
    see "Dashboard"

  B:
    tap "Login"

  sync "both logged in"

  A:
    tap "Send"

  B:
    see "Message"
`
	prog := mustParse(t, src)

	if len(prog.CompositeTests) != 1 {
		t.Fatalf("composite test count: got %d, want 1", len(prog.CompositeTests))
	}
	ct := prog.CompositeTests[0]
	if ct.Name != "two devices" {
		t.Errorf("name: got %q, want %q", ct.Name, "two devices")
	}

	// Device declarations
	if len(ct.Devices) != 2 {
		t.Fatalf("device decls: got %d, want 2", len(ct.Devices))
	}
	if ct.Devices[0].Alias != "A" {
		t.Errorf("device[0] alias: got %q", ct.Devices[0].Alias)
	}
	if ct.Devices[1].Alias != "B" {
		t.Errorf("device[1] alias: got %q", ct.Devices[1].Alias)
	}

	// Body should have: 2 DeviceSteps for A (Login+Dashboard), 1 DeviceStep for B (Login),
	// SyncStep, 1 DeviceStep for A (Send), 1 DeviceStep for B (see Message) = 6 steps
	if len(ct.Body) != 6 {
		t.Errorf("body step count: got %d, want 6", len(ct.Body))
		for i, s := range ct.Body {
			t.Logf("  [%d] %T", i, s)
		}
	}

	// Verify sync step is in the right position
	syncIdx := -1
	for i, step := range ct.Body {
		if _, ok := step.(parser.SyncStep); ok {
			syncIdx = i
			break
		}
	}
	if syncIdx != 3 {
		t.Errorf("sync step index: got %d, want 3", syncIdx)
	}
	if s, ok := ct.Body[syncIdx].(parser.SyncStep); ok {
		if s.Label != "both logged in" {
			t.Errorf("sync label: got %q, want %q", s.Label, "both logged in")
		}
	}
}

func TestComposite_DeviceAliases(t *testing.T) {
	src := `composite test "three devices"
  devices
    A: Simulator 1
    B: Simulator 2
    C: Emulator

  A:
    tap "button"
  B:
    tap "button"
  C:
    tap "button"
  sync "all tapped"
`
	prog := mustParse(t, src)

	if len(prog.CompositeTests) != 1 {
		t.Fatalf("composite count: %d", len(prog.CompositeTests))
	}
	ct := prog.CompositeTests[0]

	if len(ct.Devices) != 3 {
		t.Errorf("device decl count: got %d, want 3", len(ct.Devices))
	}

	// Verify aliases
	aliases := map[string]bool{"A": false, "B": false, "C": false}
	for _, d := range ct.Devices {
		aliases[d.Alias] = true
	}
	for a, found := range aliases {
		if !found {
			t.Errorf("alias %q not found in device decls", a)
		}
	}

	// 3 DeviceSteps + 1 SyncStep = 4
	if len(ct.Body) != 4 {
		t.Errorf("body count: got %d, want 4", len(ct.Body))
	}
}

func TestComposite_DeviceStepAliasAssignment(t *testing.T) {
	src := `composite test "alias check"
  B:
    tap "Send"
    see "Sent"
  sync "done"
`
	prog := mustParse(t, src)

	if len(prog.CompositeTests) != 1 {
		t.Fatalf("composite count: %d", len(prog.CompositeTests))
	}
	ct := prog.CompositeTests[0]

	// 2 DeviceSteps (B:tap, B:see) + 1 SyncStep = 3
	if len(ct.Body) != 3 {
		t.Errorf("body count: got %d, want 3", len(ct.Body))
	}
	for i := 0; i < 2; i++ {
		ds, ok := ct.Body[i].(parser.DeviceStep)
		if !ok {
			t.Errorf("body[%d]: expected DeviceStep, got %T", i, ct.Body[i])
			continue
		}
		if ds.Alias != "B" {
			t.Errorf("body[%d] alias: got %q, want %q", i, ds.Alias, "B")
		}
	}
}

func TestComposite_NoDevicesBlock(t *testing.T) {
	src := `composite test "no header"
  A:
    tap "Go"
  sync "done"
  B:
    see "Result"
`
	prog := mustParse(t, src)

	if len(prog.CompositeTests) != 1 {
		t.Fatalf("composite count: %d", len(prog.CompositeTests))
	}
	ct := prog.CompositeTests[0]

	// No device declarations in header
	if len(ct.Devices) != 0 {
		t.Errorf("device decls: got %d, want 0", len(ct.Devices))
	}
	// 1 DeviceStep + 1 SyncStep + 1 DeviceStep = 3
	if len(ct.Body) != 3 {
		t.Errorf("body count: got %d, want 3", len(ct.Body))
	}
}

func TestComposite_CoexistsWithRegularTests(t *testing.T) {
	src := `test "regular"
  tap "button"

composite test "multi-device"
  A:
    tap "Go"
  sync "done"
  B:
    see "OK"
`
	prog := mustParse(t, src)

	if len(prog.Tests) != 1 {
		t.Errorf("regular test count: got %d, want 1", len(prog.Tests))
	}
	if len(prog.CompositeTests) != 1 {
		t.Errorf("composite test count: got %d, want 1", len(prog.CompositeTests))
	}
}

func TestComposite_MultipleSyncPoints(t *testing.T) {
	src := `composite test "multi sync"
  A:
    tap "step 1"
  B:
    tap "step 1"
  sync "phase 1"
  A:
    tap "step 2"
  B:
    tap "step 2"
  sync "phase 2"
`
	prog := mustParse(t, src)
	ct := prog.CompositeTests[0]

	syncs := 0
	for _, s := range ct.Body {
		if _, ok := s.(parser.SyncStep); ok {
			syncs++
		}
	}
	if syncs != 2 {
		t.Errorf("sync step count: got %d, want 2", syncs)
	}
}

func TestComposite_DeviceTargetParsed(t *testing.T) {
	src := `composite test "target check"
  devices
    Phone: iPhone 15 Pro Simulator
    Tablet: iPad Pro 12.9 Simulator

  Phone:
    tap "Go"
  sync "done"
  Tablet:
    see "OK"
`
	prog := mustParse(t, src)
	ct := prog.CompositeTests[0]

	if len(ct.Devices) != 2 {
		t.Fatalf("device decl count: got %d, want 2", len(ct.Devices))
	}
	if ct.Devices[0].Target != "iPhone 15 Pro Simulator" {
		t.Errorf("device[0] target: got %q, want %q", ct.Devices[0].Target, "iPhone 15 Pro Simulator")
	}
	if ct.Devices[1].Target != "iPad Pro 12.9 Simulator" {
		t.Errorf("device[1] target: got %q, want %q", ct.Devices[1].Target, "iPad Pro 12.9 Simulator")
	}
}

// ---- Biometric action tests ----

func TestBiometric_EnrollBiometric(t *testing.T) {
	prog := mustParse(t, `test "auth"
  enroll biometric
  see "Dashboard"
`)
	assertTestCount(t, prog, 1)
	body := prog.Tests[0].Body
	if len(body) < 1 {
		t.Fatal("missing enroll biometric step")
	}
	a, ok := body[0].(parser.ActionStep)
	if !ok {
		t.Fatalf("first step: got %T, want ActionStep", body[0])
	}
	if a.Verb != parser.VerbEnrollBiometric {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbEnrollBiometric)
	}
}

func TestBiometric_Match(t *testing.T) {
	prog := mustParse(t, `test "auth"
  tap "Sign in with Face ID"
  biometric match
  see "Dashboard"
`)
	steps := prog.Tests[0].Body
	if len(steps) != 3 {
		t.Fatalf("step count: got %d, want 3", len(steps))
	}
	a, ok := steps[1].(parser.ActionStep)
	if !ok {
		t.Fatalf("biometric step: got %T", steps[1])
	}
	if a.Verb != parser.VerbBiometricMatch {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbBiometricMatch)
	}
}

func TestBiometric_NoMatch(t *testing.T) {
	prog := mustParse(t, `test "auth fail"
  tap "Sign in with Face ID"
  biometric no match
  see "Authentication failed"
`)
	steps := prog.Tests[0].Body
	if len(steps) != 3 {
		t.Fatalf("step count: got %d, want 3", len(steps))
	}
	a, ok := steps[1].(parser.ActionStep)
	if !ok {
		t.Fatalf("biometric step: got %T", steps[1])
	}
	if a.Verb != parser.VerbBiometricNoMatch {
		t.Errorf("verb: got %q, want %q", a.Verb, parser.VerbBiometricNoMatch)
	}
}

func TestDeliverSignal(t *testing.T) {
	prog := mustParse(t, `
test "signal"
  deliver signal "payment_confirmed"
  deliver signal "push_token" "abc123"
`)
	steps := prog.Tests[0].Body
	if len(steps) != 2 {
		t.Fatalf("step count: got %d, want 2", len(steps))
	}

	// default value "true"
	a0, ok := steps[0].(parser.ActionStep)
	if !ok {
		t.Fatalf("step 0: got %T", steps[0])
	}
	if a0.Verb != parser.VerbDeliverSignal {
		t.Errorf("verb: got %q, want %q", a0.Verb, parser.VerbDeliverSignal)
	}
	if a0.Name != "payment_confirmed" {
		t.Errorf("name: got %q, want %q", a0.Name, "payment_confirmed")
	}
	if a0.Text != "true" {
		t.Errorf("value: got %q, want %q", a0.Text, "true")
	}

	// explicit value
	a1, ok := steps[1].(parser.ActionStep)
	if !ok {
		t.Fatalf("step 1: got %T", steps[1])
	}
	if a1.Name != "push_token" {
		t.Errorf("name: got %q, want %q", a1.Name, "push_token")
	}
	if a1.Text != "abc123" {
		t.Errorf("value: got %q, want %q", a1.Text, "abc123")
	}
}

// ---- Full-feature campaign findings (2026-08-15) ----

// TestParser_ToggleByID covers the campaign finding that `toggle #id` left
// the #id token dangling to misparse as a junk recipe call (the PT-26/R-5
// dangling-token class) — toggle now parses a real selector.
func TestParser_ToggleByID(t *testing.T) {
	src := `test "t"
  toggle #unit_system_toggle
`
	prog := mustParse(t, src)
	assertStepCount(t, prog.Tests[0].Body, 1)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbToggle {
		t.Errorf("verb: got %q, want toggle", a.Verb)
	}
	if a.Sel == nil || a.Sel.Kind != parser.SelectorID || a.Sel.Text != "#unit_system_toggle" {
		t.Errorf("selector: got %+v, want ID selector #unit_system_toggle", a.Sel)
	}
}

// TestParser_ToggleByText is the regression guard for the pre-existing
// quoted-text form.
func TestParser_ToggleByText(t *testing.T) {
	src := `test "t"
  toggle "Dark Mode"
`
	prog := mustParse(t, src)
	a := firstAction(t, prog.Tests[0].Body)
	if a.Verb != parser.VerbToggle {
		t.Errorf("verb: got %q, want toggle", a.Verb)
	}
	if a.Sel == nil || a.Sel.Text != "Dark Mode" {
		t.Errorf("selector: got %+v, want text Dark Mode", a.Sel)
	}
}

// A recipe named "clear search" must be called, not parsed as the built-in
// clear verb with a type selector "search"; the documented forms still work.
func TestParser_RecipeCallStartingWithClear(t *testing.T) {
	src := `recipe "clear search"
  tap #search_clear_button

test "t"
  clear search
  clear "Email"
  clear #email_field
`
	prog := mustParse(t, src)
	body := prog.Tests[0].Body
	if len(body) != 3 {
		t.Fatalf("body: got %d steps, want 3: %+v", len(body), body)
	}
	call, ok := body[0].(parser.RecipeCall)
	if !ok || call.Name != "clear search" {
		t.Fatalf("step 1: got %#v, want RecipeCall \"clear search\"", body[0])
	}
	for i := 1; i < 3; i++ {
		a, ok := body[i].(parser.ActionStep)
		if !ok || a.Verb != parser.VerbClear {
			t.Errorf("step %d: got %#v, want the built-in clear", i+1, body[i])
		}
	}
}
