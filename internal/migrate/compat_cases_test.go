package migrate

// compatCases is the list of Maestro forms the compatibility table shows (FP-254). Each case with a YAML body is converted by the
// real converter when the docs are checked; its level, ProbeScript and messages in the table are the converter's own output. Add a
// case here when the converter learns a new form, then run `go test ./internal/migrate -run TestCompat -update`.
//
// A Note holds only what the converter cannot print: a difference in behaviour at run time. It never states a level or a count.
func compatCases() []compatCase {
	const (
		life   = "App lifecycle"
		taps   = "Taps and gestures"
		text   = "Text input"
		wait   = "Assertions and waits"
		scroll = "Scrolling and swiping"
		keys   = "Keys and navigation"
		flow   = "Flow control"
		device = "Device state"
		capt   = "Capture"
		script = "Scripts, variables and AI"
		head   = "Flow header"
		none   = "Not supported"
	)
	return []compatCase{
		// App lifecycle
		{Group: life, Command: "launchApp", YAML: "- launchApp\n", Note: "Maestro stops a running app before it launches it, as `restart the app` does."},
		{Group: life, Command: "launchApp", Variant: "clearState", YAML: "- launchApp:\n    clearState: true\n", Note: "The same confirmation as `clear app data`; a run without a terminal needs `--yes`."},
		{Group: life, Command: "launchApp", Variant: "stopApp: false", YAML: "- launchApp:\n    stopApp: false\n"},
		{Group: life, Command: "launchApp", Variant: "permissions", YAML: "- launchApp:\n    permissions:\n      camera: allow\n      location: deny\n"},
		{Group: life, Command: "launchApp", Variant: "arguments", YAML: "- launchApp:\n    arguments:\n      foo: bar\n      isFooEnabled: true\n", Note: "iOS and Android read launch arguments differently, so the step is written once per platform."},
		{Group: life, Command: "launchApp", Variant: "clearKeychain", YAML: "- launchApp:\n    clearKeychain: true\n", Note: "Resets the keychain of an iOS simulator only."},
		{Group: life, Command: "stopApp", YAML: "- stopApp\n"},
		{Group: life, Command: "killApp", YAML: "- killApp\n"},
		{Group: life, Command: "clearState", YAML: "- clearState\n", Note: "`clear app data` asks for confirmation; a run without a terminal (CI) needs `--yes`."},
		{Group: life, Command: "clearKeychain", YAML: "- clearKeychain\n"},
		{Group: life, Command: "openLink", YAML: "- openLink: https://example.com/start\n"},
		{Group: life, Command: "openLink", Variant: "autoVerify", YAML: "- openLink:\n    link: https://example.com/start\n    autoVerify: true\n"},

		// Taps and gestures
		{Group: taps, Command: "tapOn", Variant: "text", YAML: "- tapOn: \"Sign In\"\n", Note: "Maestro matches the whole text; a ProbeScript text is a substring (see the text selector rules)."},
		{Group: taps, Command: "tapOn", Variant: "id", YAML: "- tapOn:\n    id: email_field\n"},
		{Group: taps, Command: "tapOn", Variant: "point", YAML: "- tapOn:\n    point: \"50%,50%\"\n", Note: "Needs an agent that reports the `point_input` capability."},
		{Group: taps, Command: "tapOn", Variant: "text and point", YAML: "- tapOn:\n    text: Map\n    point: \"80%,20%\"\n"},
		{Group: taps, Command: "tapOn", Variant: "repeat and delay", YAML: "- tapOn:\n    text: Add\n    repeat: 3\n    delay: 200\n"},
		{Group: taps, Command: "tapOn", Variant: "index", YAML: "- tapOn:\n    text: Item\n    index: 2\n", Note: "Maestro counts from 0, the ordinal selector from 1."},
		{Group: taps, Command: "tapOn", Variant: "regular expression", YAML: "- tapOn: \"Item.*\"\n"},
		{Group: taps, Command: "tapOn", Variant: "enabled state", YAML: "- tapOn:\n    text: Save\n    enabled: true\n"},
		{Group: taps, Command: "tapOn", Variant: "selected state", YAML: "- tapOn:\n    text: Home\n    selected: true\n"},
		{Group: taps, Command: "tapOn", Variant: "checked: false", YAML: "- tapOn:\n    id: agree\n    checked: false\n", Note: "A negative checked, focused or selected state has no word in ProbeScript."},
		{Group: taps, Command: "tapOn", Variant: "below", YAML: "- tapOn:\n    text: Buy\n    below: Header\n"},
		{Group: taps, Command: "tapOn", Variant: "childOf", YAML: "- tapOn:\n    text: Edit\n    childOf:\n      id: card_b\n", Note: "`childOf` is a direct child in Maestro; `in` matches at any depth."},
		{Group: taps, Command: "tapOn", Variant: "childOf chain", YAML: "- tapOn:\n    text: Buy\n    childOf:\n      id: row\n      childOf:\n        id: list\n"},
		{Group: taps, Command: "tapOn", Variant: "containsChild", YAML: "- tapOn:\n    text: Card\n    containsChild: Hello\n"},
		{Group: taps, Command: "tapOn", Variant: "containsDescendants", YAML: "- tapOn:\n    id: card\n    containsDescendants:\n      - text: A\n      - text: B\n"},
		{Group: taps, Command: "tapOn", Variant: "id with a variable", YAML: "- tapOn:\n    id: \"card_${N}\"\n"},
		{Group: taps, Command: "tapOn", Variant: "optional", YAML: "- tapOn:\n    text: Allow\n    optional: true\n"},
		{Group: taps, Command: "tapOn", Variant: "traits", YAML: "- tapOn:\n    text: Menu\n    traits: button\n"},
		{Group: taps, Command: "longPressOn", YAML: "- longPressOn: \"Photo\"\n"},
		{Group: taps, Command: "doubleTapOn", YAML: "- doubleTapOn: \"Photo\"\n"},

		// Text input
		{Group: text, Command: "inputText", YAML: "- inputText: \"user@test.com\"\n", Note: "Inserted at the caret of the focused field, as Maestro does (`type \"...\" into #id` would replace the whole text, so it is not written)."},
		{Group: text, Command: "inputText", Variant: "after a tap on an id", YAML: "- tapOn:\n    id: email\n- inputText: \"user@test.com\"\n"},
		{Group: text, Command: "eraseText", YAML: "- eraseText\n"},
		{Group: text, Command: "eraseText", Variant: "a count", YAML: "- eraseText: 5\n"},
		{Group: text, Command: "eraseText", Variant: "over Maestro's cap", YAML: "- eraseText: 250\n"},
		{Group: text, Command: "copyTextFrom", Variant: "id", YAML: "- copyTextFrom:\n    id: total\n"},
		{Group: text, Command: "copyTextFrom", Variant: "text", YAML: "- copyTextFrom:\n    text: Total\n"},
		{Group: text, Command: "copyTextFrom", Variant: "with below", YAML: "- copyTextFrom:\n    text: Total\n    below: Price\n"},
		{Group: text, Command: "pasteText", YAML: "- pasteText\n"},
		{Group: text, Command: "setClipboard", YAML: "- setClipboard: hello\n"},
		{Group: text, Command: "inputRandomText", YAML: "- inputRandomText\n"},
		{Group: text, Command: "inputRandomEmail", YAML: "- inputRandomEmail\n"},
		{Group: text, Command: "inputRandomNumber", YAML: "- inputRandomNumber\n"},
		{Group: text, Command: "inputRandomPersonName", YAML: "- inputRandomPersonName\n"},
		{Group: text, Command: "hideKeyboard", YAML: "- hideKeyboard\n"},

		// Assertions and waits
		{Group: wait, Command: "assertVisible", Variant: "text", YAML: "- assertVisible: \"Dashboard\"\n"},
		{Group: wait, Command: "assertVisible", Variant: "id", YAML: "- assertVisible:\n    id: save_button\n"},
		{Group: wait, Command: "assertVisible", Variant: "enabled", YAML: "- assertVisible:\n    id: save_button\n    enabled: true\n", Note: "A state check does not retry unless `within` or `--implicit-wait` is set."},
		{Group: wait, Command: "assertVisible", Variant: "regular expression", YAML: "- assertVisible: \"Item \\\\d+\"\n"},
		{Group: wait, Command: "assertVisible", Variant: "index", YAML: "- assertVisible:\n    text: Item\n    index: 0\n"},
		{Group: wait, Command: "assertNotVisible", YAML: "- assertNotVisible: \"Error\"\n"},
		{Group: wait, Command: "extendedWaitUntil", Variant: "visible", YAML: "- extendedWaitUntil:\n    visible: \"Order placed\"\n    timeout: 10000\n"},
		{Group: wait, Command: "extendedWaitUntil", Variant: "notVisible", YAML: "- extendedWaitUntil:\n    notVisible: \"Loading\"\n    timeout: 5000\n"},
		{Group: wait, Command: "extendedWaitUntil", Variant: "alternatives", YAML: "- extendedWaitUntil:\n    visible: \"Done|Finished\"\n    timeout: 5000\n"},
		{Group: wait, Command: "extendedWaitUntil", Variant: "regular expression", YAML: "- extendedWaitUntil:\n    visible: \"Got.*it\"\n    timeout: 5000\n"},
		{Group: wait, Command: "waitForAnimationToEnd", YAML: "- waitForAnimationToEnd\n"},
		{Group: wait, Command: "assertTrue", Variant: "a comparison of a name and a value", YAML: "- assertTrue: ${count == 3}\n"},

		// Scrolling and swiping
		{Group: scroll, Command: "scroll", YAML: "- scroll\n"},
		{Group: scroll, Command: "scrollDown", YAML: "- scrollDown\n"},
		{Group: scroll, Command: "scrollUp", YAML: "- scrollUp\n"},
		{Group: scroll, Command: "scrollUntilVisible", YAML: "- scrollUntilVisible:\n    element: \"Checkout\"\n    direction: DOWN\n"},
		{Group: scroll, Command: "scrollUntilVisible", Variant: "timeout", YAML: "- scrollUntilVisible:\n    element: \"Checkout\"\n    direction: DOWN\n    timeout: 20000\n"},
		{Group: scroll, Command: "swipe", Variant: "direction", YAML: "- swipe:\n    direction: LEFT\n"},
		{Group: scroll, Command: "swipe", Variant: "from an element", YAML: "- swipe:\n    from:\n      text: Card\n    direction: LEFT\n"},
		{Group: scroll, Command: "swipe", Variant: "start and end", YAML: "- swipe:\n    start: \"90%,50%\"\n    end: \"10%,50%\"\n    duration: 300\n"},
		{Group: scroll, Command: "swipe", Variant: "start without end", YAML: "- swipe:\n    start: \"90%,50%\"\n"},

		// Keys and navigation
		{Group: keys, Command: "back", YAML: "- back\n"},
		{Group: keys, Command: "pressKey", Variant: "Enter", YAML: "- pressKey: Enter\n"},
		{Group: keys, Command: "pressKey", Variant: "Home", YAML: "- pressKey: home\n"},
		{Group: keys, Command: "pressKey", Variant: "Back", YAML: "- pressKey: back\n"},
		{Group: keys, Command: "pressKey", Variant: "Volume Up", YAML: "- pressKey: Volume Up\n", Note: "Runs on Android only; an iOS simulator fails the step."},
		{Group: keys, Command: "pressKey", Variant: "Lock", YAML: "- pressKey: Lock\n"},
		{Group: keys, Command: "pressKey", Variant: "Android TV remote", YAML: "- pressKey: Remote Dpad Up\n"},

		// Flow control
		{Group: flow, Command: "runFlow", Variant: "a helper file", YAML: "- runFlow: helper.yaml\n", Files: map[string]string{"helper.yaml": "appId: com.example.app\n---\n- tapOn: \"Sign In\"\n"}, Note: "Convert the folder that holds both files, or the helper is missing."},
		{Group: flow, Command: "runFlow", Variant: "a helper file with env", YAML: "- runFlow:\n    file: helper.yaml\n    env:\n      USER: bob\n", Files: map[string]string{"helper.yaml": "appId: com.example.app\n---\n- inputText: ${USER}\n"}, Note: "The values last for that call only, as in Maestro."},
		{Group: flow, Command: "runFlow", Variant: "a missing helper", YAML: "- runFlow: missing.yaml\n"},
		{Group: flow, Command: "runFlow", Variant: "inline commands", YAML: "- runFlow:\n    commands:\n      - tapOn: \"Allow\"\n"},
		{Group: flow, Command: "runFlow", Variant: "when platform", YAML: "- runFlow:\n    when:\n      platform: iOS\n    commands:\n      - tapOn: \"Allow\"\n"},
		{Group: flow, Command: "runFlow", Variant: "when visible", YAML: "- runFlow:\n    when:\n      visible: \"Update\"\n    commands:\n      - tapOn: \"Later\"\n"},
		{Group: flow, Command: "runFlow", Variant: "when a script is true", YAML: "- runFlow:\n    when:\n      true: ${count > 1}\n    commands:\n      - tapOn: \"More\"\n"},
		{Group: flow, Command: "runFlow", Variant: "when platform Web", YAML: "- runFlow:\n    when:\n      platform: Web\n    commands:\n      - tapOn: \"More\"\n"},
		{Group: flow, Command: "repeat", Variant: "times", YAML: "- repeat:\n    times: 3\n    commands:\n      - tapOn: \"Next\"\n"},
		{Group: flow, Command: "repeat", Variant: "while visible", YAML: "- repeat:\n    while:\n      visible: \"Load more\"\n    commands:\n      - tapOn: \"Load more\"\n", Note: "The loop is always bounded."},
		{Group: flow, Command: "repeat", Variant: "while a script is true", YAML: "- repeat:\n    while:\n      true: ${count < 3}\n    commands:\n      - tapOn: \"Next\"\n"},
		{Group: flow, Command: "retry", YAML: "- retry:\n    maxRetries: 2\n    commands:\n      - tapOn: \"Submit\"\n", Note: "`maxRetries` counts the repeats after the first run; `retry N times` counts every attempt."},
		{Group: flow, Command: "retry", Variant: "over Maestro's cap", YAML: "- retry:\n    maxRetries: 9\n    commands:\n      - tapOn: \"Submit\"\n"},

		// Device state
		{Group: device, Command: "setLocation", YAML: "- setLocation:\n    latitude: 52.52\n    longitude: 13.405\n"},
		{Group: device, Command: "travel", YAML: "- travel:\n    points:\n      - 52.52, 13.40\n      - 52.53, 13.41\n    speed: 20\n"},
		{Group: device, Command: "setPermissions", Variant: "a named permission", YAML: "- setPermissions:\n    permissions:\n      notifications: allow\n"},
		{Group: device, Command: "setPermissions", Variant: "all", YAML: "- setPermissions:\n    permissions:\n      all: deny\n"},
		{Group: device, Command: "setPermissions", Variant: "usertracking", YAML: "- setPermissions:\n    permissions:\n      usertracking: allow\n", Note: "`simctl` cannot set this permission."},
		{Group: device, Command: "setAirplaneMode", YAML: "- setAirplaneMode: enabled\n"},
		{Group: device, Command: "toggleAirplaneMode", YAML: "- toggleAirplaneMode\n"},
		{Group: device, Command: "setOrientation", Variant: "landscape", YAML: "- setOrientation: LANDSCAPE_LEFT\n", Note: "A physical iPhone cannot be turned from the host: the step warns and skips."},
		{Group: device, Command: "setOrientation", Variant: "portrait", YAML: "- setOrientation: PORTRAIT\n"},
		{Group: device, Command: "setDarkMode", YAML: "- setDarkMode: true\n"},
		{Group: device, Command: "toggleDarkMode", YAML: "- toggleDarkMode\n"},
		{Group: device, Command: "assertDarkMode", YAML: "- assertDarkMode\n"},
		{Group: device, Command: "assertLightMode", YAML: "- assertLightMode\n"},

		// Capture
		{Group: capt, Command: "takeScreenshot", YAML: "- takeScreenshot: cart\n"},
		{Group: capt, Command: "takeScreenshot", Variant: "cropOn an id", YAML: "- takeScreenshot:\n    path: card\n    cropOn:\n      id: price\n"},
		{Group: capt, Command: "takeScreenshot", Variant: "cropOn a relative selector", YAML: "- takeScreenshot:\n    path: card\n    cropOn:\n      text: Total\n      below: Price\n"},
		{Group: capt, Command: "assertScreenshot", YAML: "- assertScreenshot:\n    path: home.png\n    thresholdPercentage: 99\n", Note: "A reference image that does not exist is written on the first run instead of failing, and the step says so; visual.require_baseline: true (or --visual-require-baseline) makes it fail like Maestro."},
		{Group: capt, Command: "startRecording", YAML: "- startRecording: checkout\n"},
		{Group: capt, Command: "stopRecording", YAML: "- stopRecording\n"},
		{Group: capt, Command: "addMedia", YAML: "- addMedia:\n    - photo.png\n"},

		// Scripts, variables and AI
		{Group: script, Command: "evalScript", YAML: "- evalScript: ${output.count = 1}\n", Note: "FlutterProbe has no JavaScript engine."},
		{Group: script, Command: "evalScript", Variant: "an HTTP request", YAML: "- evalScript: ${http.get('https://example.com/api')}\n"},
		{Group: script, Command: "runScript", YAML: "- runScript: setup.js\n"},
		{Group: script, Command: "assertTrue", Variant: "a JavaScript condition", YAML: "- assertTrue: ${output.items.length > 2}\n"},
		{Group: script, Command: "assertWithAI", YAML: "- assertWithAI:\n    assertion: The cart shows two items\n", Note: "Needs an AI provider in `probe.yaml`."},
		{Group: script, Command: "assertNoDefectsWithAI", YAML: "- assertNoDefectsWithAI\n", Note: "Needs an AI provider in `probe.yaml`."},
		{Group: script, Command: "extractTextWithAI", YAML: "- extractTextWithAI:\n    query: the order number\n    outputVariable: orderId\n", Note: "Needs an AI provider in `probe.yaml`."},
		{Group: script, Command: "${NAME}", Variant: "an environment value in a text", YAML: "- inputText: \"${USER_NAME}\"\n", Note: "Pass the value with `probe test -e NAME=value`, export it, or set `environment:` in `probe.yaml`."},
		{Group: script, Command: "${maestro.copiedText}", YAML: "- copyTextFrom:\n    id: total\n- inputText: ${maestro.copiedText}\n"},
		{Group: script, Command: "${MAESTRO_SHARD_INDEX}", YAML: "- inputText: \"${MAESTRO_SHARD_INDEX}\"\n", Note: "`MAESTRO_SHARD_INDEX` counts from 0 in Maestro, so the converted value is one higher."},

		// Flow header
		{Group: head, Command: "tags", Header: "appId: com.example.app\ntags: [smoke, pull-request]", YAML: "- launchApp\n"},
		{Group: head, Command: "name", Header: "appId: com.example.app\nname: Checkout", YAML: "- launchApp\n"},
		{Group: head, Command: "env", Header: "appId: com.example.app\nenv:\n  USER: bob", YAML: "- launchApp\n", Note: "The values are never copied, since they may be secrets."},
		{Group: head, Command: "jsEngine", Header: "appId: com.example.app\njsEngine: graaljs", YAML: "- launchApp\n"},
		{Group: head, Command: "properties", Header: "appId: com.example.app\nproperties:\n  key: value", YAML: "- launchApp\n"},
		{Group: head, Command: "skipOn", YAML: "- skipOn:\n    platform: iOS\n"},
		{Group: head, Command: "onlyOn", YAML: "- onlyOn:\n    platform: Android\n"},
		{Group: head, Command: "ifdef", YAML: "- ifdef:\n    platform: iOS\n"},

		// Not supported: capabilities Maestro has that FlutterProbe does not. There is no Maestro command to convert, so these rows
		// carry no level of their own; the reason is the text a reader needs.
		{Group: none, Command: "JavaScript engine", Unsupported: "FlutterProbe has no JavaScript engine, so `evalScript`, `runScript`, a JavaScript `assertTrue`, a `true:` condition and a `${...}` that is more than a plain name stay as `# TODO` lines. Use `store`, `run dart:` blocks, `assert ... equals` or `call` instead."},
		{Group: none, Command: "iOS native UI", Unsupported: "Maestro drives the iOS accessibility tree, so it can reach Settings and other apps. FlutterProbe drives the widget tree of the app that carries its agent and can answer OS-level dialogs such as permission alerts (see [System dialogs](/tools/system-dialogs/)); it cannot drive the screens of another app."},
		{Group: none, Command: "Agent-less mode", Unsupported: "Maestro tests the compiled app unchanged. FlutterProbe needs `flutter_probe_agent` in the app and a build with `--dart-define=PROBE_AGENT=true`; an app without the agent cannot be tested by `probe test`."},
		{Group: none, Command: "Maestro Cloud", Unsupported: "Maestro Cloud runs Maestro flows only, and FlutterProbe has no hosted run service. The optional device-farm providers are implemented but not verified on a live account (see [Cloud device farms](/tools/cloud-farms/))."},
		{Group: none, Command: "WebView content", Unsupported: "A Maestro text selector can reach text inside a WebView. FlutterProbe reaches it on Android and on iOS with `in webview` written by hand (the converter does not add it); on iOS it needs a `webview_flutter` WebView and an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet), and was run on a simulator only."},
	}
}
