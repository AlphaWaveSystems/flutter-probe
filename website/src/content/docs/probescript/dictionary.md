---
title: ProbeScript Dictionary
description: Complete reference of every keyword, command, and modifier in the ProbeScript language.
---

Every word recognized by the ProbeScript parser, organized by category.

## Actions

Commands that interact with the app's UI.

| Command | Syntax | Description |
|---|---|---|
| `tap` | `tap "Label"` or `tap #key` | Tap a widget by text label or key |
| `double tap` | `double tap "Label"` | Double-tap a widget |
| `long press` | `long press "Label"` | Long-press a widget (triggers context menus) |
| `type` | `type "text" into "Field"` | Enter text into a text field |
| `clear` | `clear "Field"` | Clear the contents of a text field |
| `swipe` | `swipe up/down/left/right [on "X" [from N percent]] [over N percent]` | Swipe gesture on screen or widget; `over N percent` sets how far it travels, 1 to 100 percent of the element or screen (default 50). `from N percent` sets where a swipe on a target starts, counted from the edge it starts at (the bottom for up, the left for right): `swipe right on "Menu" from 2 percent` is an edge swipe for a drawer. Without it the swipe starts at the centre. It needs a target and a probe_agent that reports the `swipe_from` capability. The start is in the target's own coordinates, so a target under a scale transform starts at the wrong point |
| `tap at`, `double tap at`, `long press at`, `swipe from ... to ...` | `tap at 50%,50%` / `tap at 120,300` / `long press "Item" at 90%,50%` / `swipe from 50%,80% to 50%,20% [over N ms]` / `tap "Item" 3 times [every 200 ms]`: a gesture at a point (percent of the screen or element, or logical pixels). Needs an agent that reports `point_input` |
| `scroll` | `scroll up/down` | Scroll within a scrollable widget (`down` reveals later content) |
| `scroll until` | `scroll down until "Item" appears` | Keep scrolling until the target is on screen; stops at the end of the list |
| `drag` | `drag #source to #target` | Drag one widget to another |
| `press <key>` | `press tab` | Press tab, escape, backspace, space, up, down, left or right. With a field focused: tab and the arrows move the focus, escape leaves the field, backspace deletes the character before the caret and space inserts a space. With nothing focused: tab moves the focus to the first focusable widget (no warning, and nothing happens when there is none); escape does nothing (no warning); an arrow moves the focus into a field in its direction when one exists, and does nothing otherwise (no warning); backspace and space warn that no text field has focus. With a field focused, an arrow with nothing in its direction warns that there is nothing to move the focus to. Android and iOS. The agent must report the `press_key` capability in its handshake: an agent that does not report it fails the step with a message to update it, whatever its version number. A recipe named exactly one of these keys is shadowed by the step; a `press` line with another word is a recipe call. |
| `press enter` | `press enter` | Press the keyboard action key (done / go / search / send) on the focused text field; warns if no field has focus |
| `press lock`, `press power`, `press volume up`, `press volume down` | `press volume up` | Press a hardware button of the device from the host, as `press home` does (Maestro `pressKey: Lock`, `Power`, `Volume Up`, `Volume Down`). An Android emulator or phone takes all four through `adb shell input keyevent` (lock is `KEYCODE_SLEEP`: the screen goes off and the device locks; power is the power key itself, which toggles the screen). An iOS simulator takes `press lock` through the Simulator app's Device > Lock and fails on the other three, because it has no power or volume key; a physical iPhone fails on all four. Without a local device (cloud mode) the step fails, never a silent pass |
| `go back` | `go back` | Pop the current route. At the root route it does nothing and warns (it never exits the app; use `close the app`) |
| `open` | `open the app` | Launch the app (CLI-side) and reconnect |
| `close` | `close the app` | Close the app |
| `close` | `close keyboard` | Dismiss the on-screen keyboard. A `tap`, `long press`, `double tap` or `type ... into` whose target lies under the keyboard fails and says to add this step (or run with `--close-keyboard-before-action`) |
| `rotate` | `rotate landscape` or `rotate portrait` | Rotate the device orientation (Android, iOS simulator; a physical iPhone warns and skips; fails without a local device) |
| `toggle` | `toggle "Dark Mode"` or `toggle #unit_toggle` | Toggle a switch or checkbox — accepts any selector (text, `#id`, ordinal) and dispatches it as a tap on the target |
| `shake` | `shake` | Shake the device: an Android emulator gets accelerometer swings, an iOS simulator gets Device > Shake; a physical device fails, never a silent pass |
| `pause` | `pause` | Pause for 1 second |
| `open link` | `open link "https://example.com"` | Open a URL in the external browser via `url_launcher` |
| `open link ... in the app` | `open link "myapp://item/42" in the app` | Route a URL to the app itself via the OS's intent/URL handling (`adb`/`simctl`), not the external browser. Also accepts `into the app` / `in app`. CLI-side only — skipped in cloud mode. On iOS Simulator this reliably works only when the app is already running (see the CHANGELOG for the cold-launch caveat) |
| `add media` | `add media "path/to/photo.jpg"` | Seed a local file into the device's camera roll/gallery (`adb push` + media scan on Android, `simctl addmedia` on iOS). CLI-side only — skipped in cloud mode. Makes a photo available to pick, but does not drive the app's own native image-picker UI to select it |
| `store` | `store "value" as myVar` | Store a literal or `<var>` value for use in later steps |
| `store text of` | `store text of #total as amount` or `store text of "Balance" as bal` | Read the text a widget of the app shows into a variable, used later as `<amount>`. A container reads as the texts below it, joined by a space; an obscured field is refused. Needs a `probe_agent` that reports `read_text`; an older agent is refused with an update message |
| `assert "..." equals` | `assert "<a>" equals "<b>"` or `assert "<a>" does not contain "x"` or `assert "<a>" is not empty` | Compare text the script holds (a variable, a literal; both sides expand `<name>`), not the screen. Forms: `equals`, `does not equal`, `contains`, `does not contain`, `is empty`, `is not empty`. A failure names the line and shows the values masked |
| `fail` | `fail "message"` | Stop the test now, failed, with the message (placeholders expand) |
| `store text of ... in webview` | `store text of css:"#total" in webview as total` or `store text of css:"#total" in webview "checkout" as total` | Read the visible text of one element inside the app's WebView into a variable (a CSS selector only; whitespace collapsed, hidden characters dropped, at most 1000 characters). The value came from a page, so it can be typed, looked for and used in selectors, but `open link`, `add media`, `set language`, `type native`, screenshot names, `call`, `mock`, `start measuring` and system dialog steps refuse it. Needs a local device (Android, or iOS with an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet)); see [Reading text from a WebView](/probescript/syntax/#reading-text-from-a-webview). The app must host the probe agent. |
| `log` | `log "message"` | Emit a message into the run output |
| `tap native` | `tap native "Choose from Gallery"` | Tap a native (non-Flutter) UI element — pickers, share sheets — matched by uiautomator's text or resource-id. Android only; errors clearly on other platforms. CLI-side only — skipped in cloud mode |
| `tap ... in webview` | `tap "Contact support" in webview` or `tap css:"#submit" in webview "checkout"` | Tap an element inside the app's own WebView: a quoted string is the element's visible text, `css:"..."` is a CSS selector, and an optional quoted page name picks one page when the app has several. Android (the app must have WebView debugging on) and iOS (a `webview_flutter` WebView and an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet)); see [WebView content](/probescript/syntax/#webview-content-android-and-ios); skipped in cloud mode. The app must host the probe agent. |
| `type ... in webview` | `type "hello" into css:"#message" in webview` | Focus an input inside the WebView and type into it. Refuses, typing nothing, when the element cannot take typed text: a disabled or read-only field, an input of a type that takes no text (checkbox, radio, file, button, range, color, date and time types), an element that is not a text field (a select, a button, a plain element), or one that does not take the focus. Text and number inputs, textareas and content-editable elements are typed into. Android and iOS; the app must host the probe agent (on iOS a `webview_flutter` WebView and an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet)) |
| `type native` | `type native "text" into "query"` | Focus a native text field matched by query, then type into it. Android only. If the field is reached via a screen transition (not already visible), add a `wait` step first — the same idiom used for Flutter navigation |

## Assertions

Commands that verify the state of the UI.

| Command | Syntax | Description |
|---|---|---|
| `see` | `see "Text"` | Assert that text is visible on screen. A text selector matches substrings; use `see exact "..."` (or `see matching`) for an exact count or zero-state check. The value of an obscured (password) field is never matched |
| `don't see` | `don't see "Text"` | Assert that text is NOT visible (`dont see` is accepted too) |
| `see native` | `see native "..."` | Assert a native (non-Flutter) UI element matching the query is present — matched by uiautomator's text or resource-id. Android only; treated as "not found" on other platforms |
| `don't see native` | `don't see native "..."` | Assert a native UI element matching the query is NOT present |
| `see exactly` | `see exactly 3 "Item"` | Assert exact count of matching widgets: each visible text counts once (a `Text`, a `Text.rich`, a `RichText`, a button's label), so one `Text` is 1 |
| `see enabled` | `see "Submit" is enabled` | Assert widget is enabled |
| `see disabled` | `see "Submit" is disabled` | Assert widget is disabled |
| `see checked` | `see "Agree" is checked` | Assert the switch, checkbox, radio (or their list tiles, filter or choice chips) is on; "not a checkable control" for anything else. `don't see "Agree" is checked` asserts it is off |
| `see focused` | `see "Email" is focused` | Assert the widget currently holds keyboard focus |
| `see selected` | `see "Home" is selected` | Assert that a tab, a navigation or bottom navigation destination, a choice, filter or input chip, or a list tile is the selected one; "not a selectable control" for anything else. `don't see "Home" is selected` asserts it is not. Needs a `probe_agent` that reports `see_selected` |
| `see dark mode` · `see light mode` | `see dark mode` · `don't see light mode` | The Maestro spelling of `see appearance dark` / `light`: the same assertion |
| `see appearance dark` | `see appearance dark` | Assert that the device is in dark (or `light`) mode: the platform brightness `set appearance` changes, not the theme the app draws with. `don't see appearance dark` asserts the other mode. Needs a `probe_agent` that reports `see_selected` |
| `see filled` | `see #password is filled` | Assert that a text field holds at least one character (spaces count). It never reads the text, so it also works on a password field; name the field by its `#id` (a label, a button or a container with several fields is refused: "not a text field"). `don't see #password is filled` asserts it is empty. Needs a `probe_agent` that reports `see_filled` |
| `see empty` | `see #password is empty` | Assert that a text field holds no character. Same rules as `is filled`; it cannot be combined with `matching` |
| `see contains` | `see "Price" contains "$"` | Assert widget text contains substring |
| `see any of` | `see any of "Create Your Account", "Confirm Your Details"` | Assert that any one of the texts is on screen; `don't see any of "A", "B"` asserts none is |
| `see matching` | `see "Email" matching ".*@.*"` | Assert that some widget found by the text selector has text matching the regex. Text selectors match substrings, so the anchored form is preferred for zero-state and count checks: `see "0 ml" matching "^0 ml$"`. `probe lint` warns, without failing, about such a check that has no anchored pattern |
| `see ... in webview` | `see "Getting Started" in webview` | Assert that a visible element with this text (or matching this selector) is in the WebView. Android and iOS; the app must host the probe agent (on iOS a `webview_flutter` WebView and an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet)) |
| `don't see ... in webview` | `don't see css:".error" in webview` | Assert that no visible element matches. Passes when the element is absent or hidden; fails when the WebView cannot be reached at all. Android and iOS; the app must host the probe agent (on iOS a `webview_flutter` WebView and an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet)) |

State suffixes compose: `see "Field" is enabled contains "y" matching "z"` checks all three at once.

## Wait

Commands that pause execution until a condition is met.

| Command | Syntax | Description |
|---|---|---|
| `wait N seconds` | `wait 5 seconds` | Wait for a fixed duration |
| `wait until appears` | `wait until "Dashboard" appears` | Wait until text becomes visible |
| `wait until disappears` | `wait until "Loading" disappears` | Wait until text is no longer visible |
| `wait until appears matching` | `wait until "0 ml" appears matching "^0 ml$"` | Wait until a matched widget's text also matches the regular expression (exact text) |
| `wait until any of` | `wait until any of "Got it", "Login", "Home" appears` | Wait until any one of the texts is visible (screens that vary, e.g. an optional consent dialog) |
| `wait for idle` | `wait for idle` | Wait for route transitions, frames, animations and HTTP requests to settle |
| `tap in system dialog` | `tap "Allow" in system dialog` | Tap a button in an OS system dialog (outside the Flutter app) |
| `type into system field` | `type "$PW_ENV" into system field "Password"` | Type a value (from an env var; always masked) into a system dialog field |
| `see system dialog` | `see system dialog "Title"` | Assert a system dialog is showing (`don't see system dialog` asserts none) |
| `wait for system dialog` | `wait for system dialog "Title" appears` | Wait for a system dialog to appear or disappear |
| `dismiss system dialog` | `dismiss system dialog` | Tap Cancel / Don't Allow / Not Now / Ask App Not to Track; no-op when nothing is showing |
| `sign in sandbox tester` | `sign in sandbox tester` | Sign the StoreKit sandbox tester in (`PROBE_SANDBOX_USER` / `PROBE_SANDBOX_PASSWORD`); no-op if no sheet |
| `wait for page to load` | `wait for page to load` | Wait for the UI to settle (triple-signal sync) |
| `wait for network idle` | `wait for network idle` | Wait for pending HTTP requests to complete |
| `wait for animations to end` | `wait for animations to end` | Wait until no scheduled animation frames remain |
| `wait until ... appears in webview` | `wait until "Message sent" appears in webview` | Wait for a visible element inside the WebView, polling every 250 ms for the step's time limit. Android and iOS; the app must host the probe agent (on iOS a `webview_flutter` WebView and an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet)) |

## App Lifecycle

Commands that control the app process.

| Command | Syntax | Description |
|---|---|---|
| `restart the app` | `restart the app` | Force-stop and relaunch (preserves data) |
| `kill the app` | `kill the app` | Force-stop without relaunching; `kill the app "com.other.app"` stops another app on the device |
| `open the app` | `open the app` | Launch the app and reconnect |
| `open the app with` | `open the app with "-ui_test" "mode=fast"` | Restart the app with launch arguments (iOS: process arguments; Android: `key=value` string extras, a bare `key` is a true boolean extra). `open the app "com.other.app"` launches another app |
| `bring the app to the foreground` | `bring the app to the foreground` | Bring the app under test to the front without stopping it: the process, the agent connection and the app's state stay (`bring the app to the front` is the same). The launcher is started with no launch arguments. Not run on a physical iOS device yet |
| `clear keychain` | `clear keychain` | iOS simulator only: reset the keychain of ALL apps on the simulator and keep the app data. Asks for confirmation like `clear app data`; skipped with a warning on Android and physical iOS |
| `clear app data` | `clear app data` | Wipe all app data and relaunch (skipped on physical iOS); `clear app data "com.other.app"` wipes another app's data. On an iOS simulator it also resets the keychain of ALL apps on that simulator. On iOS `--yes` cannot answer the notification alert (simctl cannot grant notifications): use `--grant notifications` for that. Asks for confirmation on a terminal; without one (CI, scripts) pass `probe test --yes` or the step fails |

## Permissions

Commands that manage OS-level app permissions.

| Command | Syntax | Description |
|---|---|---|
| `allow permission` | `allow permission "camera"` | Grant a specific permission |
| `deny permission` | `deny permission "location"` | Revoke a specific permission |
| `grant all permissions` | `grant all permissions` | Grant all known runtime permissions |
| `revoke all permissions` | `revoke all permissions` | Revoke all runtime permissions |
| `unset permission` | `unset permission "camera"` | Back to "not asked yet": the OS asks again (Android: `pm revoke` and clear the user-set and user-fixed flags; iOS simulator: `simctl privacy reset`) |
| `unset all permissions` | `unset all permissions` | Reset every permission so the OS asks again |

Supported permission names: `camera`, `microphone`, `location`, `storage`, `medialibrary`, `notifications`, `contacts`, `phone`, `calendar`, `sms`, `bluetooth`, `photos`, `motion`, `reminders`, `siri`; a full Android id such as `android.permission.CAMERA`; and the levels `"location always"`, `"location inuse"`, `"location never"` and `"photos limited"` (iOS; limited is refused on a simulator). A name the platform lacks is refused with the reason; see [Permission Management](/platform/app-lifecycle/#permission-management).

## Screenshots & Visual

Commands for capturing and comparing screenshots.

| Command | Syntax | Description |
|---|---|---|
| `take screenshot` | `take screenshot "name"` | Save a PNG screenshot |
| `compare screenshot` | `compare screenshot "baseline"` | Compare against a visual regression baseline |
| `compare screenshot ... of` | `compare screenshot "price_tag" of "Price Label"` | Scope the comparison to a single widget's on-screen bounds instead of the full screen |
| `compare screenshot ... against` | `compare screenshot "home" against "baselines/home.png"` | Compare against the reference image at this path (a `.png` inside the project folder; written on the first run) instead of the baseline named by the step |
| `compare screenshot ... within` | `compare screenshot "home" within 95 percent` | Pass when at least this share of the picture is unchanged (above 0 up to 100); without it the `visual.threshold` of `probe.yaml` applies |
| `take screenshot ... of` | `take screenshot "price" of "Price Label"` | Also save the screenshot cropped to a single widget's on-screen bounds (`<name>_cropped.png`) |
| `dump tree` | `dump tree` | Dump the widget tree for debugging |
| `save device logs` | `save device logs` | Save device logs to the report folder |

## Clipboard

Commands for clipboard interaction.

| Command | Syntax | Description |
|---|---|---|
| `copy to clipboard` | `copy "text" to clipboard` | Copy text to the device clipboard |
| `paste from clipboard` | `paste from clipboard` | Read clipboard contents (stored in `<clipboard>` variable) |
| `copy text of` | `copy text of #orderId to clipboard` or `copy text of "Order id" to clipboard` (also `copy #orderId to clipboard`) | Put the text a widget of the app shows on the device clipboard and into `<clipboard>`, like Maestro's `copyTextFrom` and `maestro.copiedText`. Needs a `probe_agent` that reports `read_text`; an older agent is refused with an update message |
| `erase N characters` | `erase 5 characters` or `erase characters` | Backspace the focused text field N times (1 to 100; `erase characters` is 50, like Maestro's `eraseText`). A field shorter than N is emptied. Needs a `probe_agent` that reports `press_key` |

## Device

Commands for device-level operations.

| Command | Syntax | Description |
|---|---|---|
| `set location` | `set location 37.7749, -122.4194` | Set GPS coordinates (emulator/simulator only) |
| `l10n "key"` | `tap l10n "saveButton"` · `see l10n "title"` | A string from the app's ARB files in the current app language (needs `l10n.dir`). Works wherever a quoted string does |
| `set language` | `set language "de"` · `"pt-BR"` · `"ar"` · `"system"` | Run the app in another language and relaunch it (Android 13+, iOS simulator). `"system"` removes the override. The device language and system dialogs are unchanged |
| `set appearance` | `set appearance dark` · `light` · `auto` | Set the device's light or dark mode (`auto`: Android only). The app is not relaunched. A physical iOS device is refused |
| `set dark mode` | `set dark mode on` · `off` | Maestro's spelling of `set appearance dark` (`on`) and `set appearance light` (`off`): the same step, the same devices and refusals |
| `set orientation` | `set orientation landscape` · `portrait` · `reverse-landscape` · `reverse-portrait` | Maestro's spelling of `rotate`, with the value required: the same step on the same devices |
| `set font scale` | `set font scale 1.3` · `set font scale accessibility-large` | Set the device's text size without relaunching the app. Android takes a factor from 0.5 to 3.0 (`settings put system font_scale`); an iOS simulator takes a content size category (`simctl ui content_size`: `extra-small` ... `extra-extra-extra-large`, `accessibility-medium` ... `accessibility-extra-extra-extra-large`). A value of the other platform's kind, or one out of range, fails the step before a command runs. A physical iOS device is refused. The size stays until a later step sets it back (`1.0` or `large`/`medium`) |
| `set airplane mode` | `set airplane mode on` · `off` | Turn the airplane mode of an Android emulator on or off (`adb shell cmd connectivity airplane-mode`). The state stays until a later step changes it. Only an Android emulator takes it (serial `emulator-NNNN`): an iOS simulator, a physical device and a network adb address are refused |
| `toggle appearance` | `toggle appearance` | Flip the device's light or dark mode: the step reads the current mode and sets the other one. The same devices as `set appearance` (a physical iOS device is refused). An Android device on `auto` has no current mode to flip, so the step fails and names `set appearance` |
| `toggle airplane mode` | `toggle airplane mode` | Flip the airplane mode of an Android emulator: the step reads it and sets the other state. The same devices as `set airplane mode` (an Android emulator, serial `emulator-NNNN`). The state stays until a later step changes it |
| `start recording` | `start recording` · `start recording "login-flow"` | Record the device screen from this step on, into the run's video folder (`reports/videos`) as `<name>.mp4` (Android) or `<name>.mov` (iOS simulator); the name is the test's name when omitted. A recording left running ends with the test. With `--video` the whole test is already recorded, so the step makes no second file |
| `stop recording` | `stop recording` | End the recording `start recording` began and keep the file as an artifact of the test. It fails when no recording runs |
| `travel to` | `travel to` (indented waypoints) `over N seconds` | Simulate GPS movement through an ordered list of waypoints over a duration (emulator/simulator only) — see example below |
| `verify external browser` | `verify external browser opened` | Assert that `url_launcher` was called |

`travel to` example — an ordered, indented list of `lat, lng` waypoints followed by a sibling
`over N seconds` clause at the same indent level as `travel to`:

```probescript
travel to
  37.7749, -122.4194
  37.7849, -122.4094
  37.7949, -122.3994
over 10 seconds
```

The device's GPS location moves through the waypoints in order, interpolated at roughly 1-second
intervals so it looks like continuous movement rather than instant jumps — useful for maps,
delivery, rideshare, or fitness flows that react to location changes over time. Reuses the same
`set location` primitive under the hood, so it shares its emulator/simulator-only limitation. The
`over N seconds` clause is optional; omitting it defaults to about 1 second per leg of the route.

## HTTP Calls

Make HTTP requests from the CLI (not the device).

| Command | Syntax | Description |
|---|---|---|
| `call GET` | `call GET "https://api.example.com/health"` | Send a GET request |
| `call POST` | `call POST "url" with body "{...}"` | Send a POST request with JSON body |
| `call PUT` | `call PUT "url" with body "{...}"` | Send a PUT request |
| `call DELETE` | `call DELETE "url"` | Send a DELETE request |
| `call PATCH` | `call PATCH "url" with body "{...}"` | Send a PATCH request (`HEAD` and `OPTIONS` too) |
| `with header` | `call GET "url" with header "Name: value"` | Add a request header (repeat with `and header "..."`) |
| `with field` / `with file` | `call POST "url" with field "n" "v" and file "f" "path.png"` | Send a `multipart/form-data` body (text fields and files) |
| `and store json` | `call GET "url" and store json "data.id" as id` | Keep a value of the JSON response in `<id>` |

Response variables: `<response.status>` (HTTP status code), `<response.body>` (response body).

## Control Flow

Commands that control test execution flow.

| Command | Syntax | Description |
|---|---|---|
| `if appears` | `if "Dialog" appears` | Execute indented block only if widget is visible |
| `otherwise` | `otherwise` | Else branch for `if` block |
| `repeat N times` | `repeat 5 times` | Loop an indented block N times |
| `repeat while` | `repeat while "Load more" appears up to 5 times` | Loop while the text is visible, at most N times (default 10) |
| `repeat until` | `repeat until "Done" appears up to 5 times` | Loop until the text is visible, at most N times (default 10); fails at the bound |
| `repeat while/until` (value) | `repeat until "<n>" equals "3" up to 8 times` | Loop on a comparison of script text (`equals`, `does not equal`, `contains`, `does not contain`, `is empty`, `is not empty`), re-read before every iteration |
| `retry N times` | `retry 3 times` | Re-run an indented block from the top on failure, up to N attempts, stopping at the first success |

## Conditional Actions (if visible)

Modifier that silently skips an action when the target widget is not found.

| Command | Syntax | Description |
|---|---|---|
| `tap if visible` | `tap "OK" if visible` | Tap only if present, skip otherwise |
| `type if visible` | `type "text" into "Field" if visible` | Type only if field exists |
| `clear if visible` | `clear "Field" if visible` | Clear only if field exists |
| `long press if visible` | `long press "Item" if visible` | Long press only if present |
| `double tap if visible` | `double tap "Item" if visible` | Double tap only if present |

## Optional Steps

Modifier that attempts a step, but treats a failure as non-fatal instead of failing the test.
Unlike `if visible` above (a pre-check that never even attempts the step), `optional` always runs
the step and only changes what happens after it fails.

| Command | Syntax | Description |
|---|---|---|
| `tap optional` | `tap "Maybe There" optional` | Attempt the tap; log a warning and continue if it fails |
| `type optional` | `type "text" into "Field" optional` | Attempt to type; continue if the field isn't found |
| `clear optional` | `clear "Field" optional` | Attempt to clear; continue if not found |
| `long press optional` | `long press "Item" optional` | Attempt a long press; continue if not found |
| `double tap optional` | `double tap "Item" optional` | Attempt a double tap; continue if not found |
| `see optional` | `see "Maybe There" optional` | Attempt the assertion; continue if it doesn't hold |
| `wait optional` | `wait until "Banner" appears optional within 5 seconds` · `wait for response "/api/x" optional` | A wait (any `wait ...` form, `wait for response`, `see response`) that times out is a warning and the test goes on |
| `ai optional` | `read "the code" with ai into otp optional` · `assert no defects with ai optional` | The AI step is attempted; a failure is a warning |

## Data Generators

Dynamic placeholders that generate random data at runtime.

| Placeholder | Example Output | Description |
|---|---|---|
| `<random.email>` | `user_a7b3@test.com` | Random email address |
| `<random.name>` | `Alice Johnson` | Random full name |
| `<random.phone>` | `+1-555-0142` | Random phone number |
| `<random.uuid>` | `550e8400-e29b-41d4...` | Random UUID v4 |
| `<random.number>` | `42` | Random integer (0-9999) |
| `<random.number(1,100)>` | `73` | Random integer in range |
| `<random.text(8)>` | `xK4mP2qR` | Random alphanumeric string |

## Test Structure

Keywords for organizing tests.

| Keyword | Syntax | Description |
|---|---|---|
| `test` | `test "name"` | Define a test case |
| `recipe` | `recipe "name" (param1, param2)` | Define a reusable recipe |
| `use` | `use "path/to/recipe.probe"` | Import a recipe file |
| `@tag` | `@smoke @critical` | Tag a test for filtering with `--tag` |
| `with examples` | `with examples:` | Start a data-driven example table |
| `with examples from` | `with examples from "file.csv"` | Load examples from a CSV file |

## Hooks

Lifecycle hooks that run around tests.

| Hook | Syntax | Description |
|---|---|---|
| `before each` | `before each` | Run before every test in the file |
| `after each` | `after each` | Run after every test in the file |
| `before all` | `before all` | Run once before all tests in the file |
| `after all` | `after all` | Run once after all tests in the file |
| `on failure` | `on failure` | Run when a test fails (for cleanup/screenshots) |

## Dart Escape Hatch

Execute arbitrary Dart code on the device.

| Command | Syntax | Description |
|---|---|---|
| `run dart` | `run dart: print('hello')` | Execute inline Dart code |

## HTTP Mocking

Mock API responses for the app.

| Command | Syntax | Description |
|---|---|---|
| `when` | `when the app calls GET "/api/users"` | Define a mock rule |
| `respond` | `respond with 200 and body "[]" after 2 seconds` · `respond with network failure` | Define the mock response; `after N seconds` delays it, `network failure` drops the connection |

## Performance

| Command | Syntax | Description |
|---|---|---|
| `start measuring` | `start measuring "checkout"` | Open a measuring window (CPU, memory, frames, network) |
| `stop measuring` | `stop measuring` | Close it and print the numbers |
| `see memory below` | `see memory below 300 MB` · `see memory growth below 20 MB` | Peak memory / growth over the window |
| `see cpu below` | `see cpu below 60 percent` · `see cpu peak below 90 percent` | Average / busiest-second CPU (percent of one core) |
| `see slow frames below` | `see slow frames below 5 percent` · `see frame time below 16 ms` · `see slowest frame below 100 ms` | Frame timings |
| `see data transferred below` | `see data transferred below 500 KB` | Request + response bytes |
| `see response ... below` | `see response "/api/x" below 800 ms` | Response time |

See [Performance testing](/advanced/performance/).

## Time budget

| Command | Syntax | Description |
|---|---|---|
| `within` | `wait until "Done" appears within 90 seconds` · `tap "Go" within 2 seconds` · `see "Y" within 500 ms` | Per-step timeout and implicit-wait window; a state check (`see "Save" is enabled within 10 seconds`) is retried inside it. See [Timeouts, waiting and retries](/advanced/timeouts-and-retries/) |

## Backend Responses

React to what the backend returned (the app's `dart:io` HTTP traffic; agent 0.22+). See [Testing against backend data](/advanced/backend-data/).

| Command | Syntax | Description |
|---|---|---|
| `wait for response` | `wait for response GET "/api/orders" status 200` | Wait for a new matching response |
| `see response` | `see response "/api/me" status 200` · `contains "x"` · `json "data.plan" equals "pro"` · `json "a.b" exists` · `json "a.b" is number` · `json "a.b" is not null` · `matches contract` | Check the newest matching response; `is <type>` / `is not <type>` checks the JSON type at a path (number, string, boolean, array, object, null; a missing path fails); `matches contract` checks status, content type and body against `contracts.openapi` (a body cut at 64 KiB or a url the contract does not declare is "not checked" and fails) |
| `store response` | `store response "/api/me" json "data.plan" as plan` | Keep a value from the body in `<plan>` |
| `if platform` | `if platform is android` · `if platform is ios` (with `otherwise`) | Branch on the connected device's platform |
| `if` (value) | `if "<n>" equals "3"` | Branch on a comparison of script text (optional `otherwise`), with the checks of `assert`; nothing on the screen is read |
| `if response` | `if response "/api/me" json "data.plan" equals "pro"` | Branch on the newest matching response |
| `see exactly N requests` | `see exactly 2 requests GET "/api/orders"` · `see no requests "/x"` | Count the requests the app made |
| `clear recorded requests` | `clear recorded requests` | Forget what was recorded so far |

## AI-Powered Assertions

Natural-language, LLM-backed checks for things that are hard to express structurally. Require an
`ai:` block in `probe.yaml` (`provider: openai | anthropic | local`, your own API key) — every
call goes directly from the CLI to the provider you configure, never through a FlutterProbe relay.

| Command | Syntax | Description |
|---|---|---|
| `see with ai` | `see "the checkout total looks correct" with ai` | Natural-language visual assertion |
| `assert no visual defects with ai` | `assert no visual defects with ai` | Fixed smoke check for cut-off/overlapping/mis-centered elements |
| `read with ai into` | `read "the 6-digit OTP code" with ai into otp` | Extract text off the current screen into a variable |

## Biometrics

Simulate Face ID / Touch ID / fingerprint prompts on a simulator or emulator (skipped with a
warning on physical devices).

| Command | Syntax | Description |
|---|---|---|
| `enroll biometric` | `enroll biometric` | Mark the sim/emulator as having an enrolled face/finger |
| `biometric match` | `biometric match` | Simulate a successful biometric capture |
| `biometric no match` | `biometric no match` | Simulate a failed biometric capture |

## Signals

A generic escape hatch for resolving in-app prompts that don't map to a built-in verb (native
push-permission dialogs, payment sheets, ATT prompts, custom deep-link handlers).

| Command | Syntax | Description |
|---|---|---|
| `deliver signal` | `deliver signal "payment_ready" "true"` | Resolve a pending `awaitSignal(name)` call in the app; value defaults to `"true"` |

## Composite (Multi-Device) Tests

Run coordinated steps across multiple devices in a single test — chat apps, referrals, admin/user
pairs.

| Keyword | Syntax | Description |
|---|---|---|
| `composite test` | `composite test "name"` | Define a multi-device test |
| `devices` | `devices:` / `A: <device>` | Declare device aliases inside a composite test |
| `sync` | `sync "label"` | Cross-device barrier — every device's steps block here until all arrive |

## Selectors

How ProbeScript locates widgets in the Flutter widget tree.

| Selector | Syntax | Matches |
|---|---|---|
| Text | `"Login"` | Widget whose text contains "Login" |
| Key | `#sign_in_button` | Widget with `Key('sign_in_button')` or `Semantics(identifier: 'sign_in_button')` |
| Whole text | `exact "Item 1"` | A widget whose whole text is `Item 1`; a plain `"Item 1"` also finds "Item 10" |
| Regular expression | `regex "Item \\d+"` | A widget whose whole text matches the regular expression, like Maestro's text selector; a backslash is written twice in a ProbeScript string |
| State filter | `tap "Save" enabled`, `tap #agree checked`, `tap "Home" selected` | Only the widget that is in the state (`enabled`, `disabled`, `checked`, `focused`, `selected`, `filled`, `empty`); a duplicated label is told apart by state. On `tap`, `long press`, `double tap`, `clear`, `toggle` and `type ... into` |
| Ordinal | `2nd "Item"` | The 2nd widget matching "Item" (also composes with a key: `1st #card_id`) |
| Positional | `"Price" in "Product Card"` | "Price" text within a "Product Card" container |
| Positional by id | `"Buy" in #card_a`, `#buy_b in #card_b` | A text or an `#id` within a container that is a text or an `#id` |
| Relational | `"Submit" below "Email"` | "Submit" positioned below the "Email" widget (also `above`, `left of`, `right of`) |
| Relational by id | `"Buy" below #header`, `#footer above "Done"` | The same, where either side is a text or an `#id` |
| Containing | `#card_a containing "Alpha"`, `"Row" containing #badge` | The widget (a text or an `#id`) whose subtree holds the operand (a text or an `#id`); the widget itself does not count |
| Containers in containers | `"Buy" in #row in #list` | A "Buy" inside a "Row" that is inside the list, each at any depth, as many levels as you write (Maestro's nested `childOf`) |
| Containing several | `#card containing "A" and "B"` | The widget whose subtree holds every operand (a text or an `#id` each); a card with only one of them does not match (Maestro's `containsDescendants` with several items) |
| Variable in a selector | `tap "${NAME}"`, `tap #card_${N}`, `tap "Buy" in #${ROW_ID}` | `${NAME}` is put in when the test runs, in a text, in an `#id` and in the container or anchor of a scoped selector |

`exact` and `regex` go before a quoted text, on every selector step; the container or anchor of a scoped selector stays a substring. They need a `probe_agent` that reports `text_match`; `probe test --match-whole` makes every plain text selector whole-text.

A state word goes after the selector of an action and keeps only the widgets in that state (`tap 2nd "Item" enabled` counts only the enabled ones). A text AND an id is `"Save" in #save`. The state needs a `probe_agent` that reports `selector_state`; `see` keeps `is <state>`, which asserts.

A selector with an `#id` operand or `containing` needs a `probe_agent` that reports `scoped_selectors`, and one with several containers or several `containing` operands a `probe_agent` that reports `selector_chains`; an older agent is refused before the step is sent. Maestro's `below`, `above`, `leftOf`, `rightOf`, `childOf` (a direct child there, any depth here; a `childOf` inside a `childOf` is a chain), `containsChild` and `containsDescendants` (one item or several) convert to these forms in `probe migrate`. The value of a `${NAME}` comes from `probe test -e NAME=value`, the process environment, `environment:` in probe.yaml or a recipe argument.

## Filler Words

These words are ignored by the parser — they make tests more readable but have no effect.

`the`, `a`, `an`, `on`, `in`, `into`, `at`, `of`, `from`, `is`, `are`, `that`, `this`, `it`, `for`

Example: `tap the "Login" button` is equivalent to `tap "Login"`.
