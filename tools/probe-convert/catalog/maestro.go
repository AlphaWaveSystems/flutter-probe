package catalog

// Maestro returns the construct catalog for Maestro YAML flows.
func Maestro() Language {
	return Language{
		Name:           "maestro",
		DisplayName:    "Maestro",
		FileExtensions: []string{".yaml", ".yml"},
		Version:        "1.36+",
		StructureEBNF: `
Flow         = Header "---" StepList .
Header       = "appId:" STRING { EnvEntry } .
EnvEntry     = "env:" NEWLINE { IDENT ":" STRING } .
StepList     = "[" { Step "," } "]" .
Step         = MapStep | STRING .
MapStep      = "{" IDENT ":" Value "}" .
Value        = STRING | MapValue | ListValue .
MapValue     = "{" { IDENT ":" Value } "}" .
ListValue    = "[" { Step "," } "]" .
`,
		Constructs: []Construct{
			// App control
			{ID: "maestro.launchApp", Name: "launchApp", Category: CatAppControl, Level: Full,
				EBNF: `"launchApp"`, Example: `- launchApp`, ProbeTemplate: "open the app", ProbeExample: "open the app"},
			{ID: "maestro.stopApp", Name: "stopApp", Category: CatAppControl, Level: Full,
				EBNF: `"stopApp"`, Example: `- stopApp`, ProbeTemplate: "kill the app", ProbeExample: "kill the app"},
			{ID: "maestro.killApp", Name: "killApp", Category: CatAppControl, Level: Full,
				EBNF: `"killApp"`, Example: `- killApp`, ProbeTemplate: "kill the app", ProbeExample: "kill the app"},
			{ID: "maestro.clearState", Name: "clearState", Category: CatAppControl, Level: Full,
				EBNF: `"clearState" [ ":" Value ]`, Example: `- clearState`, ProbeTemplate: "clear app data", ProbeExample: "clear app data"},

			// Actions
			{ID: "maestro.tapOn", Name: "tapOn", Category: CatAction, Level: Full,
				EBNF: `"tapOn:" ( STRING | { "id:" STRING } | { "text:" STRING } )`, Example: `- tapOn: "Sign In"`,
				ProbeTemplate: `tap on $1`, ProbeExample: `tap on "Sign In"`},
			{ID: "maestro.tapOn.id", Name: "tapOn (by id)", Category: CatAction, Level: Full,
				EBNF: `"tapOn:" NEWLINE "id:" STRING`, Example: "- tapOn:\n    id: \"loginBtn\"",
				ProbeTemplate: `tap on #$1`, ProbeExample: `tap on #loginBtn`},
			{ID: "maestro.tapOn.point", Name: "tapOn (by point)", Category: CatAction, Level: Full,
				EBNF: `"tapOn:" NEWLINE "point:" STRING`, Example: "- tapOn:\n    point: \"50%,50%\"",
				ProbeTemplate: `tap at $1`, ProbeExample: `tap at 50%,50%`},
			{ID: "maestro.tapOn.filters", Name: "tapOn (selector with extra keys)", Category: CatAction, Level: Partial,
				EBNF: `"tapOn:" NEWLINE "text:" STRING { ( "index" | "enabled" | "below" | "above" | "containsChild" | ... ) ":" Value }`,
				Example: "- tapOn:\n    text: \"Save\"\n    enabled: true",
				ProbeTemplate: "# TODO ... then tap on $1", ProbeExample: `tap on "Save"`,
				Notes: "only the text or id is kept; every other selector key is named in a TODO comment and a warning, and a selector with neither text, id nor a lone point becomes a TODO comment. Use probe migrate maestro for the keys the main converter can express (index, state, relative position)"},
			{ID: "maestro.longPressOn", Name: "longPressOn", Category: CatGesture, Level: Full,
				EBNF: `"longPressOn:" ( STRING | { "id:" STRING } )`, Example: `- longPressOn: "Delete"`,
				ProbeTemplate: `long press on $1`, ProbeExample: `long press on "Delete"`},
			{ID: "maestro.doubleTapOn", Name: "doubleTapOn", Category: CatGesture, Level: Full,
				EBNF: `"doubleTapOn:" ( STRING | { "id:" STRING } )`, Example: `- doubleTapOn: "Like"`,
				ProbeTemplate: `double tap on $1`, ProbeExample: `double tap on "Like"`},
			{ID: "maestro.inputText", Name: "inputText", Category: CatAction, Level: Full,
				EBNF: `"inputText:" STRING`, Example: `- inputText: "user@test.com"`,
				ProbeTemplate: `type $1`, ProbeExample: `type "user@test.com"`},

			// Assertions
			{ID: "maestro.assertVisible", Name: "assertVisible", Category: CatAssertion, Level: Full,
				EBNF: `"assertVisible:" ( STRING | { "id:" STRING } )`, Example: `- assertVisible: "Dashboard"`,
				ProbeTemplate: `see $1`, ProbeExample: `see "Dashboard"`},
			{ID: "maestro.assertNotVisible", Name: "assertNotVisible", Category: CatAssertion, Level: Full,
				EBNF: `"assertNotVisible:" ( STRING | { "id:" STRING } )`, Example: `- assertNotVisible: "Loading"`,
				ProbeTemplate: `don't see $1`, ProbeExample: `don't see "Loading"`},

			// Navigation
			{ID: "maestro.back", Name: "back", Category: CatNavigation, Level: Full,
				EBNF: `"back"`, Example: `- back`, ProbeTemplate: "go back", ProbeExample: "go back"},
			{ID: "maestro.pressKey", Name: "pressKey (back, Enter)", Category: CatNavigation, Level: Full,
				EBNF: `"pressKey:" ( "back" | "enter" )`, Example: `- pressKey: "Enter"`,
				ProbeTemplate: "press enter", ProbeExample: "press enter"},
			{ID: "maestro.pressKey.device", Name: "pressKey (Home, Lock, Power, Tab, Backspace, Volume Up, Volume Down)", Category: CatNavigation, Level: Full,
				EBNF: `"pressKey:" ( "home" | "lock" | "power" | "tab" | "backspace" | "volume up" | "volume down" )`, Example: `- pressKey: "Home"`,
				ProbeTemplate: "press $1", ProbeExample: "press home",
				Notes: "power, tab and volume need an Android device; an iOS simulator takes home and lock only"},
			{ID: "maestro.pressKey.other", Name: "pressKey (other keys)", Category: CatNavigation, Level: Partial,
				EBNF: `"pressKey:" STRING`, Example: `- pressKey: "Remote Dpad Up"`,
				ProbeTemplate: "# TODO: pressKey $1", ProbeExample: "# TODO: pressKey Remote Dpad Up",
				Notes: "the Android TV remote keys have no ProbeScript step and leave a TODO comment"},
			{ID: "maestro.hideKeyboard", Name: "hideKeyboard", Category: CatNavigation, Level: Full,
				EBNF: `"hideKeyboard" | "closeKeyboard"`, Example: `- hideKeyboard`,
				ProbeTemplate: "close keyboard", ProbeExample: "close keyboard"},

			// Scroll / swipe
			{ID: "maestro.scroll", Name: "scroll", Category: CatAction, Level: Full,
				EBNF: `( "scroll" | "scrollDown" )`, Example: `- scroll`, ProbeTemplate: "scroll down", ProbeExample: "scroll down"},
			{ID: "maestro.scrollUp", Name: "scrollUp", Category: CatAction, Level: Full,
				EBNF: `"scrollUp"`, Example: `- scrollUp`, ProbeTemplate: "scroll up", ProbeExample: "scroll up"},
			{ID: "maestro.swipe", Name: "swipe", Category: CatAction, Level: Full,
				EBNF: `"swipe:" NEWLINE "direction:" ( "UP" | "DOWN" | "LEFT" | "RIGHT" )`,
				Example: "- swipe:\n    direction: LEFT", ProbeTemplate: `swipe $1`, ProbeExample: "swipe left"},

			// Wait
			{ID: "maestro.waitForAnimationToEnd", Name: "waitForAnimationToEnd", Category: CatWait, Level: Full,
				EBNF: `"waitForAnimationToEnd"`, Example: `- waitForAnimationToEnd`,
				ProbeTemplate: "wait for idle", ProbeExample: "wait for idle"},
			{ID: "maestro.wait", Name: "wait", Category: CatWait, Level: Full,
				EBNF: `"wait:" NEWLINE "for:" INT`, Example: "- wait:\n    for: 3000",
				ProbeTemplate: "wait $1 seconds", ProbeExample: "wait 3.0 seconds"},

			// Screenshot
			{ID: "maestro.takeScreenshot", Name: "takeScreenshot", Category: CatScreenshot, Level: Full,
				EBNF: `"takeScreenshot:" STRING`, Example: `- takeScreenshot: "home_screen"`,
				ProbeTemplate: `take screenshot $1`, ProbeExample: `take screenshot "home_screen"`},

			// Flow
			{ID: "maestro.runFlow", Name: "runFlow", Category: CatFlow, Level: Full,
				EBNF: `"runFlow:" STRING`, Example: `- runFlow: "login.yaml"`,
				ProbeTemplate: `use $1`, ProbeExample: `use "login.yaml"`},
			{ID: "maestro.repeat", Name: "repeat", Category: CatFlow, Level: Full,
				EBNF: `"repeat:" NEWLINE "times:" INT [ NEWLINE "commands:" StepList ]`,
				Example: "- repeat:\n    times: 3\n    commands:\n      - tapOn: \"Next\"",
				ProbeTemplate: "repeat $1 times", ProbeExample: "repeat 3 times"},
			{ID: "maestro.openLink", Name: "openLink", Category: CatAction, Level: Full,
				EBNF: `"openLink:" STRING`, Example: `- openLink: "https://example.com"`,
				ProbeTemplate: `open link $1`, ProbeExample: `open link "https://example.com"`},

			// Partial / manual
			{ID: "maestro.evalScript", Name: "evalScript", Category: CatFlow, Level: Partial,
				EBNF: `"evalScript:" STRING`, Example: `- evalScript: "console.log('test')"`,
				ProbeTemplate: "run dart: ...", ProbeExample: "run dart:\n  print('test')",
				Notes: "plain JS is text-transformed into a run dart: block (console.log→print, const→final) that you review; a script with a ${...} expression or output.* is left as a TODO comment because it has no Dart form"},
			{ID: "maestro.setAirplaneMode", Name: "setAirplaneMode", Category: CatAppControl, Level: Partial,
				EBNF: `"setAirplaneMode:" BOOL`, Example: `- setAirplaneMode: true`,
				ProbeTemplate: "# TODO: setAirplaneMode", ProbeExample: "# TODO: setAirplaneMode true",
				Notes: "ProbeScript has no network or airplane-mode step: a TODO comment is emitted; toggle it from the harness (adb shell cmd connectivity airplane-mode enable)"},
			{ID: "maestro.ifdef", Name: "ifdef", Category: CatFlow, Level: Partial,
				EBNF: `( "ifdef" | "skipOn" | "onlyOn" ) ":" Value`, Example: "- ifdef:\n    platform: android",
				ProbeTemplate: "run dart: // Platform guard", ProbeExample: "run dart:\n  // if (!Platform.isAndroid) throw Exception('Skip');",
				Notes: "Emits a run dart: block with platform guard comment; user must uncomment and adapt"},
			{ID: "maestro.setLocation", Name: "setLocation", Category: CatAppControl, Level: Partial,
				EBNF: `"setLocation:" NEWLINE "latitude:" FLOAT NEWLINE "longitude:" FLOAT`,
				Example: "- setLocation:\n    latitude: 37.77\n    longitude: -122.41",
				ProbeTemplate: "run dart: // GPS mock", ProbeExample: "run dart:\n  // Coordinates: 37.77, -122.41",
				Notes: "Emits platform-specific GPS commands as comments and a run dart: block; actual GPS mocking requires adb/simctl"},
		},
	}
}
