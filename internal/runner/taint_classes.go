package runner

// taintClass says what a step may do with a variable's value that came from a page (see taint.go and docs/proposals/webview-read-and-taint.md).
type taintClass int

const (
	// classSink: the step sends a string out of the UI (a shell, a file, an address, a request, a baseline key). Its handler takes every script string through
	// forSink and calls no plain resolver.
	classSink taintClass = iota + 1
	// classLiteral: the handler uses its strings as written and expands no variable. Its handler calls no resolver at all; a step that starts to expand
	// variables must become a sink in the same change.
	classLiteral
	// classUI: the text is matched on the screen, typed, compared or sent along with a screenshot to the configured AI provider; the handler may use resolve.
	classUI
	// classPropagates: the step passes a value on (store, recipe parameters); taint follows through resolveT and setVar.
	classPropagates
	// classNoString: the step takes no script string, or only a number.
	classNoString
	// classSource: the step puts text from a page into a variable as a tainted value (setVar with taint true). Only a handler of this class may do that, once
	// (a test lists every setVar call of the package).
	classSource
)

// taintClasses classifies every ActionVerb of the parser and every Step type, by the names used in internal/parser/ast.go. TestEveryStepIsClassifiedForTaint
// fails when one is missing, twice listed or unknown, so a new verb or step cannot be added without deciding this. ActionStep is classified through its verbs.
var taintClasses = map[string]taintClass{
	// ---- sinks
	"VerbOpenLink":     classSink,
	"VerbAddMedia":     classSink,
	"VerbSetLanguage":  classSink,
	"VerbTypeNative":   classSink,
	"VerbTakeShot":     classSink,
	"VerbCompareShot":  classSink,
	"HTTPCallStep":     classSink,
	"MockBlock":        classSink,
	"PerfStep":         classSink,
	"SystemDialogStep": classSink,

	// ---- literal only
	"VerbLog":             classLiteral,
	"VerbSetLocation":     classLiteral,
	"VerbSetAppearance":   classLiteral,
	"VerbSetFontScale":    classLiteral,
	"VerbSetAirplaneMode": classLiteral,
	"VerbStartRecording":  classLiteral, // the name is a file name stem, used as written
	"VerbAllowPermission": classLiteral,
	"VerbDenyPermission":  classLiteral,
	"VerbUnsetPermission": classLiteral,
	"VerbDeliverSignal":   classLiteral,
	"DartBlock":           classLiteral,
	"TravelStep":          classLiteral,
	"VerbOpen":            classLiteral,
	"VerbClose":           classLiteral,
	"VerbRotate":          classLiteral,
	"VerbPressKey":        classLiteral,

	// ---- UI only
	"VerbType":        classUI,
	"VerbTap":         classUI,
	"VerbLongPress":   classUI,
	"VerbDoubleTap":   classUI,
	"VerbClear":       classUI,
	"VerbDrag":        classUI,
	"VerbSwipe":       classUI,
	"VerbScroll":      classUI,
	"VerbToggle":      classUI,
	"VerbTapNative":   classUI,
	"VerbTapWebView":  classUI,
	"VerbTypeWebView": classUI,
	"VerbReadWithAI":  classUI,
	"VerbCopyText":    classUI, // the text of a widget of the app under test goes on the clipboard untainted
	"VerbStoreText":   classUI, // the text of a widget of the app under test: stored untainted
	"AssertStep":      classUI,
	"AssertValueStep": classUI, // compares two texts the script holds; a page value may be compared, never sent anywhere
	"FailStep":        classUI, // the message is only printed, masked
	"WaitStep":        classUI,
	"HTTPStep":        classUI,
	"ConditionalStep": classUI, // `if ... appears` is matched as written, but `if response ...` expands its reference and check (evalResponseCond), and `if "<a>" equals "<b>"` expands both sides (valueCondHolds): matching and comparing only
	"LoopStep":        classUI, // `repeat while|until "<a>" equals "<b>"` expands both sides each iteration (valueCondHolds): comparing only

	// ---- propagates
	"VerbStore":          classPropagates,
	"VerbStoreWebView":   classSource,
	"VerbCopyClipboard":  classPropagates,
	"VerbPasteClipboard": classPropagates,
	"RecipeCall":         classPropagates,

	// ---- no string
	"VerbGoBack":             classNoString,
	"VerbPressEnter":         classNoString,
	"VerbPinch":              classNoString,
	"VerbShake":              classNoString,
	"VerbPress":              classNoString,
	"VerbDumpTree":           classNoString,
	"VerbSaveLogs":           classNoString,
	"VerbPause":              classNoString,
	"VerbRestart":            classNoString,
	"VerbClearAppData":       classNoString,
	"VerbGrantAllPerms":      classNoString,
	"VerbRevokeAllPerms":     classNoString,
	"VerbUnsetAllPerms":      classNoString,
	"VerbKill":               classNoString,
	"VerbClearKeychain":      classNoString,
	"VerbPressHome":          classNoString,
	"VerbPressDeviceKey":     classNoString,
	"VerbErase":              classNoString,
	"VerbToggleAppearance":   classNoString,
	"VerbToggleAirplaneMode": classNoString,
	"VerbStopRecording":      classNoString,
	"VerbBackgroundApp":      classNoString,
	"VerbForegroundApp":      classNoString,
	"VerbVerifyBrowser":      classNoString,
	"VerbEnrollBiometric":    classNoString,
	"VerbBiometricMatch":     classNoString,
	"VerbBiometricNoMatch":   classNoString,
	"AssertNoDefectsStep":    classNoString,
	"RetryStep":              classNoString,
	"TimedStep":              classNoString,
	"DeviceStep":             classNoString,
	"SyncStep":               classNoString,
}

// sinkHandlers says where the strings of each sink are taken: a case of runAction (verbs) or a function (step types). The test requires the guard there.
var sinkHandlers = map[string]struct{ fn string }{
	"HTTPCallStep": {"runHTTPCall"}, "SystemDialogStep": {"runSystemDialog"},
	"MockBlock":    {"runMock"},
	"PerfStep":     {"runPerf"},
	"VerbTakeShot": {"runAction"}, "VerbCompareShot": {"runAction"}, "VerbOpenLink": {"runAction"}, "VerbAddMedia": {"runAction"},
	"VerbSetLanguage": {"runAction"}, "VerbTypeNative": {"runAction"},
}

// literalHandlers is the same for the literal-only steps.
var literalHandlers = map[string]struct{ fn string }{
	"DartBlock": {"runDart"}, "TravelStep": {"runTravel"},
	"VerbOpen": {"runAction"}, "VerbClose": {"runAction"}, "VerbRotate": {"runAction"}, "VerbPressKey": {"runAction"},
	"VerbLog": {"runAction"}, "VerbSetLocation": {"runAction"}, "VerbSetAppearance": {"runAction"}, "VerbSetFontScale": {"runAction"}, "VerbSetAirplaneMode": {"runAction"},
	"VerbStartRecording":  {"runAction"},
	"VerbAllowPermission": {"runAction"}, "VerbDenyPermission": {"runAction"}, "VerbUnsetPermission": {"runAction"}, "VerbDeliverSignal": {"runAction"},
}

// sourceHandlers names the function of each source step.
var sourceHandlers = map[string]struct{ fn string }{"VerbStoreWebView": {"runStoreWebView"}}

// propagateRules says, for each propagating step, what its handler must do with the taint of its inputs: the calls it must contain (checked in its handler, a
// case of runAction or a function) and the third argument of its setVar calls, if any. A propagating step that stops passing taint on fails the test.
var propagateRules = map[string]struct {
	fn       string
	mustCall []string
	setVars  []string // the taint arguments of the setVar calls the handler must make, in any order
}{
	"VerbStore":          {fn: "runAction", mustCall: []string{"resolveT"}, setVars: []string{"len(by) > 0"}},
	"VerbCopyClipboard":  {fn: "runAction", mustCall: []string{"resolveT", "afterCopy"}},
	"VerbPasteClipboard": {fn: "runAction", setVars: []string{"e.clipboard().get()"}},
	"RecipeCall":         {fn: "runRecipeCall", mustCall: []string{"bindText"}, setVars: []string{"b.taint"}}, // the arguments are expanded at the call, in the caller's scope (FP-260), and carry the taint of what they hold
}
