package parser

import (
	"encoding/json"
	"strconv"
	"time"
)

// ---- Selector types ----

type SelectorKind int

const (
	SelectorText       SelectorKind = iota // "visible text"
	SelectorID                             // #key_name
	SelectorType                           // widget type name
	SelectorOrdinal                        // 1st "text", 3rd item in "List"
	SelectorPositional                     // "text" in "container"
	SelectorRelational                     // "text" below/above/left of/right of "anchor"
	SelectorContaining                     // "text" containing "inner": the widget whose subtree holds inner (FP-173)
)

// Selector describes how to locate a widget.
type Selector struct {
	Kind      SelectorKind
	Text      string // text / id / type name
	Ordinal   int    // used with SelectorOrdinal
	Container string // used with SelectorPositional
	Relation  string // used with SelectorRelational: below | above | left_of | right_of
	Anchor    string // used with SelectorRelational: anchor element text; with SelectorContaining: the text (or id) the widget must hold

	// FP-173: an #id may stand where the quoted text of a scoped selector goes. The flags are omitted from the JSON of a selector that does not use them, so every
	// selector written before them serializes as it did.
	TargetID bool `json:",omitempty"` // Text is an #id (without the #), for a positional, relational or containing selector
	RefID    bool `json:",omitempty"` // Container (positional) or Anchor (relational, containing) is an #id (without the #)

	// FP-258: how the quoted Text is compared with a widget's text. Empty is the default, a substring (case-sensitive, or folded with --match-loose).
	// MatchExact is the whole text; MatchRegex is a regular expression that must match the whole text (Maestro's text selector). It applies to the
	// quoted Text of the selector only, never to a container or an anchor. Omitted from the JSON of a selector that does not use it.
	Match string `json:",omitempty"`

	// FP-259: a state the matched widget must be in, written after the selector of an action: `tap "Save" enabled`, `tap #agree checked`, `tap "Home" selected`.
	// The widgets that match the selector and are not in the state are left out, so a duplicated label is told apart by state (and an ordinal counts only
	// the widgets in the state). One of the StateWords. Omitted from the JSON of a selector that has none.
	State string `json:",omitempty"`

	// FP-241: more scopes on a scoped selector. Ancestors are the outer containers of a positional selector, nearest first: `"Buy" in #row in #list` has
	// Container "Row" and Ancestors [#list], so "Buy" counts only inside a "Row" that is itself inside the list, at any depth (Maestro's nested childOf).
	// Also are the further things the widget of a containing selector must hold: `#card containing "A" and "B"` has Anchor "A" and Also ["B"], and a card
	// that holds only one of them does not match (Maestro's containsDescendants with several items). Both are omitted from the JSON of a selector without them.
	Ancestors ScopeRefs `json:",omitempty"`
	Also      ScopeRefs `json:",omitempty"`
}

// ScopeRef is an extra operand of a scoped selector (FP-241): a quoted text, or an #id (without the #) when ID is set.
type ScopeRef struct {
	Text string `json:"text"`
	ID   bool   `json:"is_id,omitempty"`
}

// ScopeRefs is a list of ScopeRef kept as its JSON text (`[{"text":"Row"},{"text":"list","is_id":true}]`), empty for none. A string keeps Selector comparable
// with ==, as every selector was before FP-241 (the tests, the failed-selector lookup and a map key rely on it), and the same text is what goes on the wire.
type ScopeRefs string

// NewScopeRefs encodes refs; no refs is the empty value.
func NewScopeRefs(refs []ScopeRef) ScopeRefs {
	if len(refs) == 0 {
		return ""
	}
	b, err := json.Marshal(refs)
	if err != nil { // a slice of strings and booleans always encodes
		return ""
	}
	return ScopeRefs(b)
}

// List decodes the refs; none for the empty value.
func (r ScopeRefs) List() []ScopeRef {
	if r == "" {
		return nil
	}
	var out []ScopeRef
	if err := json.Unmarshal([]byte(r), &out); err != nil {
		return nil
	}
	return out
}

// With returns r with ref added at the end.
func (r ScopeRefs) With(ref ScopeRef) ScopeRefs { return NewScopeRefs(append(r.List(), ref)) }

// MarshalJSON writes the list as a JSON array.
func (r ScopeRefs) MarshalJSON() ([]byte, error) {
	if r == "" {
		return []byte("null"), nil
	}
	return []byte(r), nil
}

// UnmarshalJSON reads a JSON array of refs.
func (r *ScopeRefs) UnmarshalJSON(b []byte) error {
	var refs []ScopeRef
	if err := json.Unmarshal(b, &refs); err != nil {
		return err
	}
	*r = NewScopeRefs(refs)
	return nil
}

// StateWords are the Selector.State values: the state words of `see ... is <state>` that tell a widget apart without reading text (`contains` is not one).
var StateWords = []string{"enabled", "disabled", "checked", "focused", "selected", "filled", "empty"}

// The Selector.Match modes, written `exact "..."` and `regex "..."` before a quoted text.
const (
	MatchExact = "exact"
	MatchRegex = "regex"
)

// ---- Target for wait/assertion state checks ----

type StateCheck int

const (
	StateNone StateCheck = iota
	StateEnabled
	StateDisabled
	StateChecked
	StateContains // contains "text"
	StateFocused  // has keyboard focus
	StateFilled   // a text field that holds at least one character (the text itself is never read out)
	StateEmpty    // a text field that holds no character
	StateSelected // a tab, navigation destination, chip or list tile that is the selected one (FP-175)
)

// ---- Node interface ----

// Node is implemented by all AST nodes.
type Node interface {
	nodeType() string
	GetLine() int
}

// ---- Program ----

type Program struct {
	Uses           []UseStmt
	Recipes        []RecipeDef
	Hooks          []HookDef
	Tests          []TestDef
	CompositeTests []CompositeTestDef
}

// ---- UseStmt ----

type UseStmt struct {
	Path string
	Line int
}

func (u UseStmt) nodeType() string { return "use" }
func (u UseStmt) GetLine() int     { return u.Line }

// ---- RecipeDef ----

type RecipeDef struct {
	Name   string
	Params []string
	Body   []Step
	Line   int
}

func (r RecipeDef) nodeType() string { return "recipe" }
func (r RecipeDef) GetLine() int     { return r.Line }

// ---- HookDef ----

type HookKind string

const (
	HookBeforeEach HookKind = "before_each"
	HookAfterEach  HookKind = "after_each"
	HookOnFailure  HookKind = "on_failure"
	HookBeforeAll  HookKind = "before_all"
	HookAfterAll   HookKind = "after_all"
)

type HookDef struct {
	Kind HookKind
	Body []Step
	Line int
	// Extra holds the words after the header on its line. The parser ignores them, as it always has; probe lint warns about them.
	Extra []string
	// ExtraRunsAsTest is set when one of the extra words is the keyword test: the parser then reads the steps under the header as a test,
	// not as the hook.
	ExtraRunsAsTest bool
}

func (h HookDef) nodeType() string { return "hook" }
func (h HookDef) GetLine() int     { return h.Line }

// ---- TestDef ----

type TestDef struct {
	Name     string
	Tags     []string
	Body     []Step
	Examples *ExamplesBlock
	Line     int
}

func (t TestDef) nodeType() string { return "test" }
func (t TestDef) GetLine() int     { return t.Line }

// ---- ExamplesBlock ----

type ExamplesBlock struct {
	Headers []string
	Rows    [][]string
	Source  string // CSV file path (empty means inline data)
	Line    int
}

// ---- Step interface ----

type Step interface {
	Node
	stepType() string
}

// ---- ActionStep ---- (open, tap, type, swipe, scroll, go back, etc.)

type ActionVerb string

const (
	VerbOpen            ActionVerb = "open"
	VerbTap             ActionVerb = "tap"
	VerbType            ActionVerb = "type"
	VerbSwipe           ActionVerb = "swipe"
	VerbScroll          ActionVerb = "scroll"
	VerbGoBack          ActionVerb = "go_back"
	VerbPressEnter      ActionVerb = "press_enter"
	VerbLongPress       ActionVerb = "long_press"
	VerbDoubleTap       ActionVerb = "double_tap"
	VerbClear           ActionVerb = "clear"
	VerbClose           ActionVerb = "close"
	VerbDrag            ActionVerb = "drag"
	VerbPinch           ActionVerb = "pinch"
	VerbRotate          ActionVerb = "rotate"
	VerbToggle          ActionVerb = "toggle"
	VerbShake           ActionVerb = "shake"
	VerbPress           ActionVerb = "press"
	VerbPressKey        ActionVerb = "press_key" // press tab|escape|backspace|space|up|down|left|right; Name = the key
	VerbTakeShot        ActionVerb = "take_screenshot"
	VerbCompareShot     ActionVerb = "compare_screenshot"
	VerbDumpTree        ActionVerb = "dump_widget_tree"
	VerbSaveLogs        ActionVerb = "save_logs"
	VerbPause           ActionVerb = "pause"
	VerbLog             ActionVerb = "log"
	VerbRestart         ActionVerb = "restart"
	VerbClearAppData    ActionVerb = "clear_app_data"
	VerbPressHome       ActionVerb = "press_home"       // FP-179: the Home button: the app goes to the background
	VerbPressDeviceKey  ActionVerb = "press_device_key" // FP-256: press lock|power|volume up|volume down on the device; Name = the key
	VerbBackgroundApp   ActionVerb = "background_app"   // FP-179: Home, wait DurationMs, bring the app back to the front
	VerbForegroundApp   ActionVerb = "foreground_app"   // FP-262: bring the app under test to the front without a restart
	VerbClearKeychain   ActionVerb = "clear_keychain"   // FP-178: reset the iOS simulator keychain only, leaving the app data alone
	VerbAllowPermission ActionVerb = "allow_permission"
	VerbDenyPermission  ActionVerb = "deny_permission"
	VerbGrantAllPerms   ActionVerb = "grant_all_permissions"
	VerbRevokeAllPerms  ActionVerb = "revoke_all_permissions"
	VerbUnsetPermission ActionVerb = "unset_permission"      // FP-257: reset one permission so the OS asks again
	VerbUnsetAllPerms   ActionVerb = "unset_all_permissions" // FP-257: reset every permission so the OS asks again
	VerbKill            ActionVerb = "kill"
	VerbCopyClipboard   ActionVerb = "copy_clipboard"
	VerbPasteClipboard  ActionVerb = "paste_clipboard"
	VerbSetLocation     ActionVerb = "set_location"
	VerbSetLanguage     ActionVerb = "set_language"
	VerbSetAppearance   ActionVerb = "set_appearance" // set appearance light|dark|auto
	VerbVerifyBrowser   ActionVerb = "verify_browser"
	VerbSetAirplaneMode ActionVerb = "set_airplane_mode"
	VerbSetFontScale    ActionVerb = "set_font_scale" // set font scale 1.3 (Android) | accessibility-large (iOS): FP-255
	// FP-240: flip the current state instead of setting it, and record the screen between two steps of a test.
	VerbToggleAppearance   ActionVerb = "toggle_appearance"    // toggle appearance: light becomes dark, dark becomes light
	VerbToggleAirplaneMode ActionVerb = "toggle_airplane_mode" // toggle airplane mode: on becomes off, off becomes on
	VerbStartRecording     ActionVerb = "start_recording"      // start recording ["name"]; Name = the file name stem ("" = the test name)
	VerbStopRecording      ActionVerb = "stop_recording"
	VerbOpenLink           ActionVerb = "open_link" // open link "url"
	VerbStore              ActionVerb = "store"     // store "value" as varName
	// Biometric (Face ID / Touch ID / fingerprint) — simulator/emulator only.
	VerbEnrollBiometric  ActionVerb = "enroll_biometric"
	VerbBiometricMatch   ActionVerb = "biometric_match"
	VerbBiometricNoMatch ActionVerb = "biometric_no_match"

	// Native-prompt signal API (v0.9.9+)
	// deliver signal "name" ["value"]
	// Name = signal name, Text = value (default "true")
	VerbDeliverSignal ActionVerb = "deliver_signal"

	// AI-powered visual assertions, Phase 4:
	// read "<query>" with ai into <var>
	// Text = query, Name = destination variable
	VerbReadWithAI ActionVerb = "read_with_ai"

	// Media seeding (E-4): add media "path/to/file.jpg"
	// Name = local file path, resolved relative to the CLI's working directory.
	VerbAddMedia ActionVerb = "add_media"

	// Native UI bridging (N-1, Android only) — reaches outside the Flutter
	// widget tree via uiautomator, dispatched through DeviceContext instead
	// of the Dart agent. See docs/proposals/pt13-native-ui-bridging.md.
	// Name = query matched against uiautomator's text/resource-id.
	VerbTapNative ActionVerb = "tap_native"
	// Name = query, Text = value to type (type native "text" into "query").
	VerbTypeNative ActionVerb = "type_native"
	// WebView steps (Android): tap "text" in webview / type "x" into css:"#f" in webview. WebView holds what to find and which page.
	VerbTapWebView   ActionVerb = "tap_webview"
	VerbTypeWebView  ActionVerb = "type_webview"
	VerbStoreText    ActionVerb = "store_text"    // FP-170: store text of #id as name: reads the text of a widget (Sel) into a variable (Name)
	VerbCopyText     ActionVerb = "copy_text"     // FP-250: copy text of #id to clipboard: puts the text of a widget (Sel) on the device clipboard and into <clipboard>
	VerbErase        ActionVerb = "erase"         // FP-250: erase N characters: backspaces the focused field N times (Count; 50 when the step names none, at most 100 like Maestro)
	VerbStoreWebView ActionVerb = "store_webview" // store text of css:"#total" in webview ["page"] as name: reads one element of a WebView into a variable (Name)
)

type SwipeDirection string

const (
	SwipeUp    SwipeDirection = "up"
	SwipeDown  SwipeDirection = "down"
	SwipeLeft  SwipeDirection = "left"
	SwipeRight SwipeDirection = "right"
)

type ActionStep struct {
	Verb      ActionVerb
	Sel       *Selector      // target selector (may be nil for directionless actions)
	Text      string         // for "type" — the text to enter
	Direction SwipeDirection // for swipe / scroll
	Percent   int            // for swipe: how far it travels, as a percent of the element or screen; 0 means the default, 50
	// for swipe: where it starts, as a percent counted from the edge the swipe starts at (the bottom for up, the top for down,
	// the right for left, the left for right); 0 means the centre. Only a swipe on a target has one (`swipe right on "Menu" from 2 percent`).
	StartPercent int `json:",omitempty"` // omitted at 0, so the AST of every other step serializes as before
	// for swipe: always empty now. A word where the direction goes is a parse error, so no step carries one. The field stays, so the
	// JSON shape of the AST does not change.
	DirectionWord string
	Name          string    // for screenshot name, rotate direction, locale, etc.
	To            *Selector // for drag: destination
	Until         *Selector // for scroll: keep scrolling until this target is visible
	IfVisible     bool      // if true, skip silently when selector is not found
	Optional      bool      // if true, attempt the step but don't fail the test if it errors
	// FP-178: for kill / clear app data / open the app: the id of another app than the one in probe.yaml ("" = the app under test). For open the app,
	// Args are the launch arguments of that launch, added to launch_arguments of probe.yaml. Both are literal text: no variable is substituted into them.
	AppID    string   `json:",omitempty"`
	Args     []string `json:",omitempty"`
	DeepLink bool     // for VerbOpenLink: "in/into the app" — route via OS intent handling, not url_launcher
	// FP-169: a point. With no Sel it is a place on the screen (tap/double tap/long press at P; swipe from At to EndAt); with a Sel it is a
	// percent point inside that element. DurationMs is the swipe time of a point swipe (0 = the agent's default).
	At         *Point `json:",omitempty"`
	EndAt      *Point `json:",omitempty"`
	DurationMs int    `json:",omitempty"`
	// FP-249: for tap: `tap "Item" 3 times every 200 ms`. Repeat is how many taps in all (0 or 1 = a single tap); EveryMs is the wait between two
	// of them (0 = DefaultTapEveryMs, Maestro's default).
	Repeat  int            `json:",omitempty"`
	EveryMs int            `json:",omitempty"`
	WebView *WebViewTarget // for VerbTapWebView and VerbTypeWebView: what to find inside the WebView and which page
	// FP-263: for compare screenshot: the reference image (`against "path.png"`, "" = the baseline named by the step's name) and how much of the
	// picture must be unchanged (`within 95 percent`, 0 = the visual.threshold of probe.yaml). Both are omitted at their zero value.
	BaselinePath string  `json:",omitempty"`
	MatchPercent float64 `json:",omitempty"`
	Count        int     `json:",omitempty"` // for VerbErase: how many characters to erase; omitted at 0, so the AST of every other step serializes as before
	Line         int
}

func (a ActionStep) nodeType() string { return "action" }
func (a ActionStep) GetLine() int     { return a.Line }
func (a ActionStep) stepType() string { return "action" }

// ---- AssertStep ----

type AssertStep struct {
	Negated  bool // don't see
	Sel      Selector
	Count    int            // see exactly N
	Check    StateCheck     // is enabled, contains, etc.
	CheckVal string         // for contains
	Pattern  string         // regex for "matching"
	WithAI   bool           // see "<natural-language assertion>" with ai
	Optional bool           // if true, attempt the assertion but don't fail the test if it doesn't hold
	Any      []string       // see any of "A", "B": passes when any alternative is on screen (don't see any of: none is)
	Native   bool           // see native "..." — matched against uiautomator's text/resource-id, not the Flutter agent
	WebView  *WebViewTarget // see "..." in webview / see css:"..." in webview: matched inside a WebView page, not by the Dart agent
	// Appearance is "dark" or "light" for `see appearance dark|light` (FP-175): the platform brightness, with no selector. Omitted from the JSON of every other assertion.
	Appearance string `json:",omitempty"`
	Line       int
}

func (a AssertStep) nodeType() string { return "assert" }
func (a AssertStep) GetLine() int     { return a.Line }
func (a AssertStep) stepType() string { return "assert" }

// ---- SystemDialogStep ----

// SystemDialogOp is what a SystemDialogStep does.
type SystemDialogOp string

const (
	SysTap     SystemDialogOp = "tap"     // tap "Allow" in system dialog
	SysType    SystemDialogOp = "type"    // type "$PW" into system field "Password"
	SysSee     SystemDialogOp = "see"     // see system dialog "Title" / don't see system dialog
	SysWait    SystemDialogOp = "wait"    // wait for system dialog "Title" appears|disappears
	SysDismiss SystemDialogOp = "dismiss" // dismiss system dialog
	SysSandbox SystemDialogOp = "sandbox" // sign in sandbox tester
)

// SystemDialogStep drives an OS-level system dialog (permission alert, StoreKit
// sign-in sheet, ...) that lives outside the Flutter widget tree.
type SystemDialogStep struct {
	Op       SystemDialogOp
	Button   string // SysTap: button label
	Text     string // SysType: text to type, or $ENV_VAR / ${ENV_VAR} — always masked
	Field    string // SysType: field label
	Title    string // optional dialog-title filter
	Appear   bool   // SysWait: true = wait to appear, false = to disappear
	Negated  bool   // SysSee: don't see
	Optional bool   // do not fail the test when the step fails (e.g. no dialog showed up)
	Line     int
}

func (s SystemDialogStep) nodeType() string { return "system_dialog" }
func (s SystemDialogStep) GetLine() int     { return s.Line }
func (s SystemDialogStep) stepType() string { return "system_dialog" }

// ---- AssertNoDefectsStep ----

// AssertNoDefectsStep is `assert no visual defects with ai` — a fixed
// "does this screen look broken" smoke check, distinct from AssertStep's
// free-text `see "..." with ai` since it has no selector and no assertion
// text of its own.
type AssertNoDefectsStep struct {
	Optional bool `json:",omitempty"` // FP-180: a failing check is logged and the test goes on
	Line     int
}

func (a AssertNoDefectsStep) nodeType() string { return "assert_no_defects" }
func (a AssertNoDefectsStep) GetLine() int     { return a.Line }
func (a AssertNoDefectsStep) stepType() string { return "assert_no_defects" }

// ---- AssertValueStep and FailStep (FP-171) ----

// ValueOp is the comparison an AssertValueStep makes (FP-171).
type ValueOp string

const (
	ValueEquals      ValueOp = "equals"
	ValueNotEquals   ValueOp = "not_equals"
	ValueContains    ValueOp = "contains"
	ValueNotContains ValueOp = "not_contains"
	ValueEmpty       ValueOp = "empty"
	ValueNotEmpty    ValueOp = "not_empty"
)

// AssertValueStep is `assert "<a>" equals "<b>"` and its siblings: a check on text the script holds (a variable, a literal), not on the screen. Both sides expand
// <variable> placeholders when the step runs. Right is empty for the empty / not empty forms.
type AssertValueStep struct {
	Left  string
	Op    ValueOp
	Right string
	Line  int
}

func (a AssertValueStep) nodeType() string { return "assert_value" }
func (a AssertValueStep) GetLine() int     { return a.Line }
func (a AssertValueStep) stepType() string { return "assert_value" }

// FailStep is `fail "message"`: the test stops at once, failed, with the message.
type FailStep struct {
	Message string
	Line    int
}

func (f FailStep) nodeType() string { return "fail" }
func (f FailStep) GetLine() int     { return f.Line }
func (f FailStep) stepType() string { return "fail" }

// ---- WaitStep ----

type WaitKind int

const (
	WaitDuration    WaitKind = iota // wait N seconds
	WaitAppears                     // wait until "X" appears
	WaitDisappears                  // wait until "X" disappears
	WaitPageLoad                    // wait for page to load
	WaitNetworkIdle                 // wait until network is idle
	WaitSelector                    // wait until #id disappears/appears
	WaitAnimations                  // wait for animations to end
	WaitIdle                        // wait for idle: route transitions + frames/animations/HTTP settled
	WaitAny                         // wait until any of "A", "B" appears
	WaitWebView                     // wait until "X" appears in webview (WebView holds the target)
)

type WaitStep struct {
	Kind     WaitKind
	Target   string         // text or selector
	Duration float64        // seconds
	Pattern  string         // WaitAppears: "matching" regular expression the text must match
	Any      []string       // WaitAny: alternatives; the first one that appears satisfies the wait
	WebView  *WebViewTarget // WaitWebView: what to wait for inside the WebView
	Optional bool           `json:",omitempty"` // if true, a wait that times out is logged and the test goes on (FP-180)
	Line     int
}

func (w WaitStep) nodeType() string { return "wait" }
func (w WaitStep) GetLine() int     { return w.Line }
func (w WaitStep) stepType() string { return "wait" }

// ---- ConditionalStep ----

// ValueCond is the condition of `if "<a>" equals "<b>"` and `repeat while|until "<a>" equals "<b>"`: a check on text the script holds (a stored
// value, an example column, a literal), never on the screen. It uses the comparisons of `assert "<a>" ...`, and both sides expand <variable>
// placeholders each time the condition is evaluated. Right is empty for the empty / not empty forms.
type ValueCond struct {
	Left  string
	Op    ValueOp
	Right string
}

type ConditionalStep struct {
	Response  *ResponseCond // `if response ...`; nil for the `if "text" appears` form
	Value     *ValueCond    `json:",omitempty"` // `if "<a>" equals "<b>"`: a comparison of text the script holds; nil for the other forms
	Condition string        // text that may appear
	Platform  string        `json:",omitempty"` // `if platform is android|ios`: "android" or "ios"; empty for the other forms
	Then      []Step
	Else      []Step // otherwise branch
	Line      int
}

func (c ConditionalStep) nodeType() string { return "conditional" }
func (c ConditionalStep) GetLine() int     { return c.Line }
func (c ConditionalStep) stepType() string { return "conditional" }

// ---- LoopStep ----

// A conditional loop (`repeat while "X" appears` / `repeat until "X" appears`)
// has a Condition and runs at most Max iterations, so a test cannot hang;
// Count is unused for it.
type LoopStep struct {
	Count     int
	Condition string     `json:",omitempty"` // text (or #id) checked before every iteration; empty for `repeat N times`
	Value     *ValueCond `json:",omitempty"` // `repeat while|until "<a>" equals "<b>"`: a comparison of script text checked before every iteration, instead of Condition
	Until     bool       `json:",omitempty"` // true: run until the condition is visible; false: run while it is visible
	Max       int        `json:",omitempty"` // upper bound on iterations of a conditional loop (DefaultLoopMax when not written)
	Body      []Step
	Line      int
}

// DefaultLoopMax is the iteration bound of a conditional loop that does not write `up to N times`.
const DefaultLoopMax = 10

func (l LoopStep) nodeType() string { return "loop" }
func (l LoopStep) GetLine() int     { return l.Line }
func (l LoopStep) stepType() string { return "loop" }

// ---- RetryStep ----

// RetryStep wraps an indented block of steps: run it, and if it fails,
// re-run the whole block from the top, up to Count total attempts. Unlike
// LoopStep (repeat), which always runs every iteration, RetryStep stops at
// the first successful attempt and only propagates an error after
// exhausting Count attempts.
type RetryStep struct {
	Count int
	Body  []Step
	Line  int
}

func (r RetryStep) nodeType() string { return "retry" }
func (r RetryStep) GetLine() int     { return r.Line }
func (r RetryStep) stepType() string { return "retry" }

// ---- TravelStep ----

// Waypoint is a single GPS coordinate in a travel route. Lat/Lng are kept as
// raw strings (not parsed to float64) here, mirroring how the single-point
// `set location` verb (ActionStep.Name) carries its coordinates — parsing
// happens once, at execution time, in the executor.
type Waypoint struct {
	Lat string
	Lng string
}

// TravelStep walks the device's GPS location through an ordered list of
// waypoints, simulating movement over Duration seconds (0 means no "over N
// seconds" clause was given — the executor picks a sane default). It's the
// route/travel analogue of the single-point `set location` verb: the
// executor interpolates along the path and calls the same device-level
// SetLocation primitive repeatedly, it does not add any new device
// integration.
type TravelStep struct {
	Waypoints []Waypoint
	Duration  float64 // total seconds over the whole route; 0 = unspecified
	Line      int
}

func (t TravelStep) nodeType() string { return "travel" }
func (t TravelStep) GetLine() int     { return t.Line }
func (t TravelStep) stepType() string { return "travel" }

// ---- DartBlock ----

type DartBlock struct {
	Code string
	Line int
}

func (d DartBlock) nodeType() string { return "dart" }
func (d DartBlock) GetLine() int     { return d.Line }
func (d DartBlock) stepType() string { return "dart" }

// ---- Performance ----

// PerfKind is the kind of performance statement.
type PerfKind string

const (
	PerfStart PerfKind = "start" // start measuring "checkout"
	PerfStop  PerfKind = "stop"  // stop measuring
	PerfCheck PerfKind = "check" // see memory below 300 MB
)

// PerfStep starts or stops a measuring window, or asserts a number measured in it.
type PerfStep struct {
	Kind   PerfKind
	Name   string  // PerfStart: the measurement's name
	Metric string  // PerfCheck: memory, memory_growth, cpu, cpu_peak, slow_frames, frame_time, frame_max, data
	Limit  float64 // PerfCheck: the value must be below this
	Line   int
}

func (p PerfStep) nodeType() string { return "perf" }
func (p PerfStep) GetLine() int     { return p.Line }
func (p PerfStep) stepType() string { return "perf" }

// ---- TimedStep ----

// TimedStep is a step with its own time budget: `wait until "Done" appears within 90 seconds`.
// The step's timeout and its implicit-wait retry window both become Within.
type TimedStep struct {
	Inner  Step
	Within time.Duration
	Line   int
}

func (t TimedStep) nodeType() string { return "timed" }
func (t TimedStep) GetLine() int     { return t.Line }
func (t TimedStep) stepType() string { return "timed" }

// ---- Backend responses ----

// ResponseRef names recorded HTTP exchanges: `GET "/api/orders"`. Method is
// empty for "any method"; Pattern is a path with * wildcards, or a full URL.
type ResponseRef struct {
	Method  string
	Pattern string
}

// ResponseCheckKind says what a `see response` / `if response` compares.
type ResponseCheckKind string

const (
	CheckStatus     ResponseCheckKind = "status"   // status 200
	CheckContains   ResponseCheckKind = "contains" // contains "premium"
	CheckJSONEquals ResponseCheckKind = "json"     // json "data.plan" equals "pro"
	CheckJSONExists ResponseCheckKind = "exists"   // json "data.plan" exists
	CheckTime       ResponseCheckKind = "time"     // below 800 ms (Status holds the limit)
	CheckJSONType   ResponseCheckKind = "jsontype" // json "data.items" is array / is not null (FP-215): Equals holds the type, Not negates
	CheckContract   ResponseCheckKind = "contract" // matches contract: status, content type and body against contracts.openapi (FP-211)
)

// ResponseCheck is the condition part of a response statement.
type ResponseCheck struct {
	Kind   ResponseCheckKind
	Status int    // CheckStatus
	Text   string // CheckContains: the text; CheckJSON*: the path
	Equals string // CheckJSONEquals: the expected value; CheckJSONType: number, string, boolean, array, object or null
	Not    bool   `json:",omitempty"` // CheckJSONType: `is not <type>` (omitted from JSON so existing AST snapshots stay identical)
}

// ResponseJSONTypes are the JSON types `json "path" is <type>` can name (FP-215).
var ResponseJSONTypes = []string{"number", "string", "boolean", "array", "object", "null"}

// ResponseCond is the condition of `if response <ref> <check>`.
type ResponseCond struct {
	Ref   ResponseRef
	Check ResponseCheck
}

// HTTPKind is the kind of backend statement an HTTPStep is.
type HTTPKind string

const (
	HTTPWaitResponse  HTTPKind = "wait_response"
	HTTPSeeResponse   HTTPKind = "see_response"
	HTTPStoreResponse HTTPKind = "store_response"
	HTTPSeeRequests   HTTPKind = "see_requests"
	HTTPClearRequests HTTPKind = "clear_requests"
)

// HTTPStep is a statement about the app's recorded backend traffic.
type HTTPStep struct {
	Kind     HTTPKind
	Ref      ResponseRef
	Check    ResponseCheck // see_response; wait_response uses Status when Check.Kind == CheckStatus
	Path     string        // store_response: the JSON path
	Var      string        // store_response: the variable
	Count    int           // see_requests: the expected number
	Optional bool          `json:",omitempty"` // if true, a failing response step is logged and the test goes on (FP-180)
	Line     int
}

func (h HTTPStep) nodeType() string { return "http" }
func (h HTTPStep) GetLine() int     { return h.Line }
func (h HTTPStep) stepType() string { return "http" }

// ---- MockBlock ----

type MockBlock struct {
	Method  string // GET POST PUT DELETE
	Path    string // /api/products
	Status  int
	Body    string // JSON string
	DelayMs int    // `after N seconds`
	Fail    bool   // `respond with network failure`
	Line    int
}

func (m MockBlock) nodeType() string { return "mock" }
func (m MockBlock) GetLine() int     { return m.Line }
func (m MockBlock) stepType() string { return "mock" }

// ---- RecipeCall ----

type RecipeCall struct {
	Name string
	Args []string
	// NumName / NumArgs are the same call with bare numbers treated as arguments
	// too ("increment counter <arg> <arg>" for `increment counter "x" 3`); they are
	// tried when Name matches no recipe. Empty when the call has no bare number.
	NumName string
	NumArgs []string
	// Named holds the arguments written NAME="value" (FP-260), in the order written. They are not part of Name or Args: a name with only named
	// arguments is the plain name of the recipe. Omitted from the JSON of a call that has none.
	Named []NamedArg `json:",omitempty"`
	Line  int
}

// NamedArg is one NAME="value" argument of a recipe call. The value is text, expanded at the call in the caller's scope.
type NamedArg struct {
	Name  string
	Value string
}

func (r RecipeCall) nodeType() string { return "recipe_call" }
func (r RecipeCall) GetLine() int     { return r.Line }
func (r RecipeCall) stepType() string { return "recipe_call" }

// ---- Composite test types ----

// DeviceDecl declares a device alias in a composite test header.
type DeviceDecl struct {
	Alias  string // short alias: "A", "B", "Phone", etc.
	Target string // optional device name/UDID/serial for auto-resolution (may be empty)
	Line   int
}

// CompositeTestDef is a test that coordinates steps across multiple devices.
type CompositeTestDef struct {
	Name    string
	Tags    []string
	Devices []DeviceDecl // declared device aliases
	Body    []Step       // mix of DeviceStep and SyncStep at the top level
	Line    int
}

func (c CompositeTestDef) nodeType() string { return "composite_test" }
func (c CompositeTestDef) GetLine() int     { return c.Line }

// DeviceStep wraps a regular step and targets it at a specific device alias.
// Only appears in CompositeTestDef.Body, never in TestDef.Body.
type DeviceStep struct {
	Alias string
	Step  Step
	Line  int
}

func (d DeviceStep) nodeType() string { return "device_step" }
func (d DeviceStep) GetLine() int     { return d.Line }
func (d DeviceStep) stepType() string { return "device_step" }

// SyncStep is a cross-device barrier. All devices in a composite test must
// reach the same sync label before any of them proceed past it.
type SyncStep struct {
	Label string
	Line  int
}

func (s SyncStep) nodeType() string { return "sync" }
func (s SyncStep) GetLine() int     { return s.Line }
func (s SyncStep) stepType() string { return "sync" }

// UsesAI reports whether any step in the program — including steps nested in
// conditionals, loops, hooks, composite device steps, and recipes — is a
// "with ai" assertion. Used to fail fast (before any device connection) when
// ai.provider/ai.api_key aren't configured in probe.yaml.
func (p Program) UsesAI() bool {
	for _, t := range p.Tests {
		if stepsUseAI(t.Body) {
			return true
		}
	}
	for _, h := range p.Hooks {
		if stepsUseAI(h.Body) {
			return true
		}
	}
	for _, r := range p.Recipes {
		if stepsUseAI(r.Body) {
			return true
		}
	}
	for _, c := range p.CompositeTests {
		if stepsUseAI(c.Body) {
			return true
		}
	}
	return false
}

func stepsUseAI(steps []Step) bool {
	for _, s := range steps {
		switch st := s.(type) {
		case AssertStep:
			if st.WithAI {
				return true
			}
		case AssertNoDefectsStep:
			return true
		case ActionStep:
			if st.Verb == VerbReadWithAI {
				return true
			}
		case ConditionalStep:
			if stepsUseAI(st.Then) || stepsUseAI(st.Else) {
				return true
			}
		case LoopStep:
			if stepsUseAI(st.Body) {
				return true
			}
		case RetryStep:
			if stepsUseAI(st.Body) {
				return true
			}
		case DeviceStep:
			if stepsUseAI([]Step{st.Step}) {
				return true
			}
		}
	}
	return false
}

// ---- HTTPCallStep ----

type HTTPCallStep struct {
	Method  string // GET, POST, PUT, DELETE, PATCH, HEAD, OPTIONS
	URL     string
	Body    string      // optional request body
	Headers []string    `json:",omitempty"` // `with header "Name: value"`, in the order written (FP-261)
	Form    []CallField `json:",omitempty"` // `with field` / `with file`: a multipart/form-data body, in the order written (FP-261)
	Stores  []CallStore `json:",omitempty"` // `and store json "path" as name`: values taken from the response (FP-261)
	Line    int
}

// CallField is one part of a multipart call: a text field, or a file read from the path when File is set.
type CallField struct {
	Name  string
	Value string // the text, or the path of the file
	File  bool   `json:",omitempty"`
}

// CallStore stores the JSON value at Path of a call's response body in the variable Var.
type CallStore struct {
	Path string
	Var  string
}

func (h HTTPCallStep) nodeType() string { return "http_call" }
func (h HTTPCallStep) GetLine() int     { return h.Line }
func (h HTTPCallStep) stepType() string { return "http_call" }

// ---- WebView steps ----

// WebViewSelectorKind says how the value of a WebViewTarget is read.
type WebViewSelectorKind string

const (
	// WebViewText is the visible text of an element: a quoted string in the script.
	WebViewText WebViewSelectorKind = "text"
	// WebViewCSS is a CSS selector: css:"..." in the script. The syntax decides the kind; it is never guessed from the characters of the value.
	WebViewCSS WebViewSelectorKind = "css"
)

// WebViewTarget is what a WebView step (tap, type, see, wait until ... in webview) addresses: an element of a page of the app's WebView. Page is an optional part of the page's title or URL,
// for an app with more than one page; empty means the only page.
type WebViewTarget struct {
	Kind  WebViewSelectorKind
	Value string
	Page  string
}

// String writes the target the way the script wrote it, for step descriptions: `"text" in webview`, `css:"#f" in webview "checkout"`.
func (t WebViewTarget) String() string {
	v := strconv.Quote(t.Value)
	if t.Kind == WebViewCSS {
		v = "css:" + v
	}
	s := v + " in webview"
	if t.Page != "" {
		s += " " + strconv.Quote(t.Page)
	}
	return s
}
