---
title: ProbeScript Syntax
description: Complete reference for ProbeScript — tests, selectors, assertions, gestures, waits, conditionals, and loops.
---

ProbeScript is a natural language test syntax with indent-based blocks (like Python). Test files use the `.probe` extension.

## Tests

Every test starts with `test` followed by a quoted name, with steps indented below:

```
test "user sees welcome screen"
  open the app
  wait 3 seconds
  see "Welcome"
  don't see "Error"
```

### Tags

Add tags with `@` after the test declaration:

```
test "critical login flow"
  @smoke @critical
  open the app
  tap "Sign In"
  see "Dashboard"
```

Run tagged tests with `probe test tests/ --include-tags smoke` (`--tag smoke` is the same), and skip tagged tests with `--exclude-tags wip`. Both flags take comma-separated tags (OR) and can be repeated; the include tags are applied first, then the excluded ones. `defaults.include_tags` and `defaults.exclude_tags` in `probe.yaml` set defaults, and a flag replaces its list. Tag matching ignores case and a leading `@`.

## Selectors

ProbeScript supports multiple strategies for identifying widgets:

| Selector | Syntax | Example |
|----------|--------|---------|
| Text match | `"text"` | `tap "Submit"` |
| Widget key | `#keyName` | `tap #loginButton` |
| Widget type | `<TypeName>` | `tap <ElevatedButton>` |
| Whole text | `exact "text"` | `tap exact "Item 1"` (not "Item 10") |
| Regular expression | `regex "pattern"` (matches the whole text) | `tap regex "Item \\d+"` |
| Ordinal | `1st "Item"`, `2nd "Item"` | `tap 2nd "Add"` |
| Positional | `"text" in "Container"` | `tap "Edit" in "Settings"` |
| Scoped by id | `"text" in #id`, `#id in #id` | `tap "Buy" in #card_b` |
| Relational | `"text" below/above/left of/right of "anchor"` or `#id` | `tap "Buy" below #header` |
| Containing | `<selector> containing "text"` or `#id` | `tap #card_a containing "Alpha"` |
| Containers in containers | `"text" in "Row" in #list` | `tap "Buy" in #row in #list` |
| Containing several | `<selector> containing "A" and "B"` | `tap #card containing "A" and "B"` |
| Variable in a selector | `${NAME}` in a text or an `#id` | `tap "${NAME}"`, `tap #card_${N}` |

## Text Input

```
type "hello@world.com" into "Email"
type "secret123" into the "Password" field
```

## Assertions

```
see "Dashboard"                    # text is visible
don't see "Error"                  # text is NOT visible (dont see "Error" also works)
see 3 "Item"                       # exactly 3 matches
see "Submit" is enabled            # widget state
see "Terms" is checked             # checkbox state
see #email is filled               # a text field holds at least one character (never reads it)
see #email is empty                # a text field holds no character
see "Home" is selected             # a tab, navigation destination, chip or list tile is the selected one
see appearance dark                # the device is in dark mode (also light)
see "Price" contains "$9.99"       # partial text match
```

### Password fields

The value of an obscured (password) field is never matched: `see "secret"`, a prefix of it, `wait until "secret" appears` and `tap "secret"` do not find the field, so a test cannot learn the value by asking. Find the field by its id, label or hint, and assert what the screen shows about it:

```
type "secret" into #password
see "Password length: 6"          # a Text the app shows about the field
see #password                      # the field is on screen
see #password is filled            # the field holds at least one character
don't see "secret"                 # the value is not searchable
```

A field stays secret once it has been seen obscured, also after the app shows its text, so a suite that taps "show password" and then asserts the value fails. The value is still readable through `run_dart`, screenshots and the app's own logs.

`see #password is filled` and `see #password is empty` say whether the field holds a character, and nothing else: the agent asks only whether the length is above zero, so the value is not in the answer, in an error, in a hint or in a report, and the check works on a password field. Spaces count as characters. Name the field by its `#id`: the check looks at the field and below it, never at a label next to it, and a label, a button, or a container that holds none or several text fields is refused ("is not a text field", "holds 2 text fields") instead of passing. `don't see #password is filled` means empty, and also refuses a widget that is not a text field. The two checks cannot be combined with `matching` or `contains`, which read the text. The CLI sends them only to a `probe_agent` that reports the `see_filled` capability and refuses the step before sending it to an older one, because an older agent does not know the words and would pass them for any widget.

## Gestures

```
tap "Button"
double tap "Image"
long press "Item"
swipe left
swipe up on "Card"
swipe up on "Card" over 60 percent      # travel 60 percent of the card instead of the default 50
swipe from 50%,80% to 50%,20%           # a swipe between two points: percent of the screen, or pixels (swipe from 10,500 to 300,500)
swipe from 50%,80% to 50%,20% over 500 ms   # the same, taking 500 ms (1 to 10000)
store text of #total as amount          # the text a widget shows, in a variable: <amount> (needs a probe_agent that reports read_text)
store text of "Balance" as bal          # any selector works; a container reads as the texts below it; an obscured field is refused
copy text of #orderId to clipboard      # the text a widget shows, on the clipboard and in <clipboard> (also: copy #orderId to clipboard)
erase 5 characters                      # backspace the focused field 5 times (1 to 100); erase characters is 50
type "XY"                               # no target: inserted at the caret of the focused field (what erase left stays), as Maestro inputText; type "XY" into #f sets the whole text
assert "<amount>" equals "<expected>"    # compare two texts the script holds: equals, does not equal, contains, does not contain, is empty, is not empty
assert "<amount>" is not empty
fail "the total never loaded"           # stop the test, failed, with this message (placeholders expand)
tap at 50%,50%                          # a tap at a point: percent of the screen, or logical pixels (tap at 120,300)
double tap at 10%,90%
long press at 5%,5%
long press "Item" at 90%,50%            # a point inside an element, in percent of it
tap "Add" 3 times                       # three taps, 100 ms apart (2 to 50 taps)
tap "Add" 3 times every 200 ms          # three taps, 200 ms apart (1 to 10000 ms)
tap "Map" at 80%,20% 2 times            # a repeat of a point inside an element
tap at 50%,50% 4 times every 50 ms      # a repeat of a point on the screen; only tap repeats, not double tap or long press
swipe right on "Menu" from 2 percent    # start 2 percent in from the left edge of "Menu": an edge swipe for a drawer
press backspace                         # delete the character before the caret in the focused field
scroll down
scroll up on "ListView"
scroll down until "Rate this app" appears      # keep scrolling until it is on screen (with the keyboard up too: the step waits for the view to stop moving while the keyboard slides in)
scroll until #share_button is visible           # direction defaults to down
drag "Item A" to "Item B"
```

`swipe` and `drag` move like a finger: a move every 16 ms, about 300 ms, then a short rest before the lift. There is **no fling**: the content stops where the moves put it, so a short swipe does not turn a page the way a quick flick would. To watch a run, `probe test --smooth` also makes taps, typing and scrolls visible. Typing then takes long enough for the on-screen keyboard to come up, so a later step on a field under it can fail with "under the on-screen keyboard": add `--close-keyboard-before-action` or a `close keyboard` step.

`scroll down` reveals **later** content (the list offset grows); `scroll up` goes back toward the top.
`scroll ... until <target> appears` scrolls half a viewport at a time — lists build rows lazily, so
the target only exists once enough has been scrolled — and then brings the target fully on screen.
It stops early when the list can't move further, and fails with the visible texts if the target never
shows up. It is the equivalent of Maestro's `scrollUntilVisible`. Use `on "List"` to pick which
scrollable when a screen has several.

## Exact and regular-expression text

A quoted text is a **substring** by default, so `tap "Item 1"` also finds "Item 10". Put `exact` or `regex` before the text to say how it is compared (the same on `tap`, `see`, `type ... into`, `scroll`, `swipe` and the other selector steps):

```
tap exact "Item 1"              # the whole text is Item 1
tap regex "Item \\d+"           # the whole text matches the expression, like Maestro's text selector
see exactly 3 regex "Order #\\d+"
tap 2nd regex "Item \\d+"
```

A backslash is written twice inside a ProbeScript string. `.` also matches a line break, and the expression has to match all of the text (`Item.*` finds "Item 1" and not "My Item"). The container or anchor of `in`, `below` and the other scoped forms stays a substring. A pattern that is not a valid expression fails the step with the reason. `probe test --match-whole` makes every text selector without a mode of its own whole-text. These forms need a `probe_agent` that reports `text_match`.

## Telling duplicates apart by state

Two widgets with the same label, a disabled "Save" next to an enabled one, can be told apart by their state. A state word after the selector of an action keeps only the widgets in that state:

```
tap "Save" enabled              # the enabled one of two Save buttons
tap #agree checked
tap "Home" selected
tap 2nd "Item" enabled          # the second of the enabled ones
clear #name filled
type "x" into "Email" focused
tap "Save" in #save             # a text AND an id: the text at or inside the widget with that key
```

The words are `enabled`, `disabled`, `checked`, `focused`, `selected`, `filled` and `empty`, on `tap`, `long press`, `double tap`, `clear`, `toggle` and `type ... into`. The state is read as `see ... is <state>` reads it, so a widget whose state cannot be read (a plain `Text` is neither enabled nor disabled) is not in it: `tap "Save" enabled` never lands on a plain label that is named Save, and `tap "Tapped: none" enabled` fails. For `enabled` and `disabled` a widget counts only when it is a control the agent reads (a button, a switch, a checkbox, a text field, an icon button, a floating action button, or a `GestureDetector` that is itself the widget the selector names) or sits inside one of the first six; `see "Tapped: none" is enabled` is an assertion, not a filter, and keeps passing for a widget with no control around it. If no widget is in the state, the step fails and says how many widgets the selector names without it. `see` keeps `is <state>`, which asserts instead of filtering. The state needs a `probe_agent` that reports `selector_state`.

## Several scopes on one selector

A scoped selector may go further than one container or one operand (needs a `probe_agent` that reports `selector_chains`; an older agent is refused with an update message):

```
tap "Buy" in #row in #list              # a Buy inside a Row that is inside the list, each at any depth
tap #card containing "A" and "B"         # a card that holds both; one that holds only A does not match
tap #card_${N}                           # the value of N is put in when the test runs
tap "${NAME}" in #${ROW_ID}              # in the text, the id and the container alike
```

Each further `in` names a container of the one before it, as many levels as you write, nearest first; it is the way to write Maestro's nested `childOf` (a direct child there, any depth here). Each further `and` adds something the widget's subtree must hold too, the way Maestro's `containsDescendants` lists several. A `${NAME}` takes its value from `probe test -e NAME=value`, the process environment, `environment:` in probe.yaml or a recipe argument, and the step line shows the template, not the value. `probe migrate maestro` writes all of these.

## Matching text in several languages

Prefer `#key` selectors (locale-independent). When you select by visible text, matching is a case-sensitive substring by
default. Run with `--match-loose` (or `defaults.match: loose`) to fold case, accents/diacritics, typographic
apostrophes and dashes, full-width forms and whitespace on both sides, so one script tolerates `Änderungen speichern` /
`anderungen SPEICHERN`, `Don’t Allow` / `Don't allow`, and full-width digits. Scripts that differ per language use
`see any of "Save", "Speichern", "Guardar"`. Scripts with Indic or Thai text are not stripped of their vowel signs.

## Targets that are off screen

`tap`, `type`, `long press`, `double tap` and `clear` scroll a target that exists in the widget tree into view first, like a
user would. A lazy list only builds the children near its viewport, so a target beyond that (a chip far to the left of a
horizontal list) does not exist yet: scroll toward it with `scroll left until "All" appears`, then act. `see` and
`don't see` only count what is on screen.

## Text matching is by substring

A quoted text selector (`see "0 ml"`, `tap "Save"`, `wait until "Done" appears`) matches any widget whose text
**contains** it: `see "0 ml"` passes while only "250 ml" is on screen. For an exact check use an anchored pattern,
`see "0 ml" matching "^0 ml$"` (some matched widget's text must match the regular expression), or select by key
(`see #counter_text`). Before 0.16.8 the `matching` pattern was accepted but never applied.

For zero-state and count checks ("0 ml", "3 items", "No items") prefer the anchored form, because a substring match also
passes on longer text such as "10 ml". `probe lint` warns, without failing, about a `see` or `wait until ... appears` on
such a text that has no `matching` pattern. A `matching` pattern anchored at both ends (`^...$`) silences the warning; any other pattern is still a substring match and is still flagged.

## Wait Commands

```
wait 5 seconds
wait until "Dashboard" appears
wait until "Loading" disappears
wait until any of "Got it", "Login", "Home" appears   # whichever shows first
wait until "0 ml" appears matching "^0 ml$"            # exact text (selectors match substrings)
wait for the page to load
wait for network idle
wait for idle
```

`wait for idle` waits until route transitions (dialogs, sheets, pages closing or opening) have finished
and no frames, animations or HTTP requests are pending. Use it after closing a dialog or bottom sheet
instead of a fixed `wait 2 seconds`. `tap` also waits (up to 2 seconds) for an in-flight route transition
before it fires.

When a step times out, the error names the line, the step, the timeout and what was on screen
(`visible texts: [...], keys: [...]`), so a failure no longer reduces to `context deadline exceeded`.

## Conditionals

```
if "Accept Cookies" appears
  tap "Accept Cookies"
```

With an else branch:

```
if "Welcome Back" appears
  tap "Continue"
else
  tap "Sign In"
```

On the platform of the connected device (`android` or `ios`), also with `otherwise`:

```
if platform is ios
  tap "Allow"
otherwise
  tap "While using the app"
```

A run with no connected device fails this step rather than guessing a branch.

On text the script holds (a stored value, an example column, a literal), with the checks of `assert`:
`equals`, `does not equal`, `contains`, `does not contain`, `is empty`, `is not empty`. Nothing on the screen is read, and
`<name>` placeholders are expanded when the line runs:

```
store text of #count as n
if "<n>" equals "3"
  tap "Done"
otherwise
  log "not there yet"
```

## Loops

```
repeat 3 times
  swipe left
  wait 1 second
```

`repeat while` and `repeat until` check a text (or `#id`) before every iteration. They always have an
upper bound, 10 iterations unless you write `up to N times`, so a test cannot hang:

```
repeat while "Load more" appears up to 5 times
  tap "Load more"

repeat until "Done" appears
  swipe up
```

`repeat until` fails when the text is still not visible after the last iteration; `repeat while` simply
ends at the bound.

Both loops also take a comparison of text the script holds. The condition expands its placeholders again before every
iteration, so a body that ends by storing the label is read back by the next check. This taps until a counter label shows 3:

```
repeat until "<n>" equals "3" up to 8 times
  tap "Add"
  store text of #count as n
```

`repeat until` then fails when the comparison still does not hold after the last iteration, naming the condition as
written; `repeat while "<n>" does not equal "3"` ends at the bound without failing.

## Retry Blocks

`retry N times` re-runs its whole block from the top on failure, up to N total attempts,
stopping at the first success — unlike `repeat`, which always runs every iteration:

```
retry 3 times
  tap "Submit"
  see "Success"
```

## Optional Steps

A trailing `optional` on `tap`/`type`/`long press`/`double tap`/`clear`/`see` (also `see ... with ai`, `read ... with ai`, `assert no defects with ai`, every `wait ...` form, `wait for response` and `see response`) attempts the step,
but logs a warning and continues instead of failing the test when it errors. Unlike `if visible`
(a pre-check that skips the step entirely when the target isn't found), `optional` always tries:

```
tap "Rate this app" optional
see "Promo banner" optional
```

## Dart Escape Hatch

For anything ProbeScript doesn't cover natively, use a `dart:` block:

```
dart:
  final prefs = await SharedPreferences.getInstance();
  await prefs.clear();
```

## HTTP Mocking

```
when the app calls POST "/api/auth/login"
  respond with 503 and body "{ \"error\": \"Service Unavailable\" }"
when the app calls GET "/api/orders"
  respond with 200 and body "[]" after 3 seconds       # slow
when the app calls PATCH "/api/profile"
  respond with network failure                          # connection dropped
```

Mocks are effective (agent 0.22+): the app's `dart:io` HTTP client receives them. They last for one test and survive `restart the app`.

To keep a mock from drifting away from the real API, `probe lint --contract` checks it against an OpenAPI file: see [Checking mocks against an OpenAPI contract](/tools/cli-reference/#checking-mocks-against-an-openapi-contract).

## Performance

```
start measuring "checkout"
tap "Pay"
wait for response POST "/api/pay" status 200 within 10 seconds
stop measuring
see memory below 300 MB
see memory growth below 20 MB
see cpu below 60 percent
see slow frames below 5 percent
see data transferred below 500 KB
see response POST "/api/pay" below 2000 ms
```

Measures memory, frame timings and HTTP traffic (agent 0.23+) and CPU (Android, iOS simulator) between `start measuring` and `stop measuring`.
See [Performance testing](/advanced/performance/).

## Time Budgets

```
tap "Export" within 5 seconds
wait until "Report ready" appears within 90 seconds
wait for response "/api/export" status 200 within 120 seconds
```

`within N seconds|ms` gives that one step its own timeout and implicit-wait window. Inside `within`, a state check that does not hold yet (`see "Save" is enabled within 10 seconds`, also `is checked`, `is selected`, `is focused`, `is filled`, `is empty`, `contains`) is retried until the budget is spent; without `within` it is evaluated once. See [Timeouts, waiting and retries](/advanced/timeouts-and-retries/).

## Backend Responses

```
wait for response GET "/api/orders" status 200
see response "/api/me" json "data.plan" equals "pro"
see response "/api/me" contains "premium"
see response "/api/me" json "data.items" is array     # number, string, boolean, array, object, null
see response "/api/me" json "data.plan" is not null
store response "/api/me" json "data.plan" as plan      # then <plan>
if response "/api/me" json "data.plan" equals "pro"
  see "Premium"
see exactly 1 request GET "/api/orders"
see no requests "/api/analytics/*"
clear recorded requests
```

See [Testing against backend data](/advanced/backend-data/).

## Utility Commands

```
take screenshot "checkout_page"    # save PNG to screenshots folder
take screenshot "checkout_<timestamp>"  # a name that carries the time of the step
compare screenshot "baseline"      # compare against visual regression baseline
take screenshot "price" of "Price Label"            # also save the picture cropped to that widget
compare screenshot "home" against "refs/home.png"   # compare against the image at this path
compare screenshot "home" within 95 percent         # pass when 95 percent of the picture is unchanged
dump tree                          # dump widget tree for debugging
save logs                          # save app logs
press enter                        # keyboard action key on the focused field (Maestro pressKey: Enter)
go back                            # pop the current route (no-op + warning at the root; use "close the app" to exit); takes no arguments, so words after it on the same line are a separate step
rotate landscape                   # rotate the device (Android, iOS simulator; a physical iPhone warns and skips)
press home                         # the Home button: the app goes to the background
press lock                         # lock the device (Maestro pressKey: Lock); Android, and an iOS simulator through the Simulator app
press power                        # the power key (Android only); press volume up / press volume down are Android only too
background the app for 3 seconds   # Home, wait, then the app returns to the front
bring the app to the foreground    # the app comes to the front with no restart: process, agent connection and state stay (FP-262)
shake                              # shake the device (Android emulator, iOS simulator; fails on a physical device)
log "checkpoint reached"           # print to test output
pause                              # 1-second pause
```

### Screenshot names

The app saves a screenshot as the name you give it plus a millisecond stamp, so two screenshots with the same name do not replace each other; a placeholder lets the name itself say what the screenshot shows. The name of `take screenshot` is expanded first: `<var>`, `${ENV}` and `<random.*>` work as in every other step, and three built-in placeholders are added:

| Placeholder | Value |
| --- | --- |
| `<timestamp>` | the time of the step, `20261113-141502-123` (local time, to the millisecond) |
| `<run>` | one stamp shared by every screenshot of this `probe test` run, `20261113-141502` |
| `<test>` | the name of the running test, letters and digits of any script stay (UTF-8 is kept); spaces, `/`, emoji, punctuation and invalid bytes become `_` |

```
take screenshot "F14_<test>_s02_<run>"
```

A variable with the same name as a built-in (`<run>`) wins. A placeholder that is neither is left as written. The built-ins are expanded in the name as you wrote it, before variables are substituted, so a variable whose value contains `<test>` keeps that text. Two steps in the same millisecond get the same `<timestamp>`; the app's own stamp still keeps their files apart. `compare screenshot` expands variables but not the built-ins: its name is the key of the baseline, and a name that changes every run would never find it.

The finished name is cleaned, whatever a variable, an environment value or `<random.*>` put in it: `/` and `\` become `_`; control characters (NUL included), direction-changing characters (such as U+202E), the byte order mark and line or paragraph separators are dropped; every `..` is removed; the name is cut at 120 bytes (at a whole character; a long name in a script like Chinese or Japanese can reach that at about 40 characters); and a name with nothing left becomes `screenshot`. Joiners (U+200C, U+200D) are kept, so Persian, Indic and emoji-sequence names stay as written. A name with none of these is used as it is; note that `checkout/step1` becomes `checkout_step1` and `loading...` becomes `loading.`. The cleaning above is all probe does: the app appends its millisecond stamp to the name and does not clean it further, so names that Windows does not accept (reserved names such as `CON`, characters like `:` `?` `*`, a trailing dot or space) are not handled. An `${ENV}` value that ends up in the name is part of the file name; unlike printed lines it is not masked. `compare screenshot` keys its baseline by the name as typed, not by the cleaned name.


## App Lifecycle

```
clear app data                     # wipe data and relaunch
restart the app                    # force-stop and relaunch (preserves data)
kill the app                       # force-stop only (no relaunch)
open the app                       # launch the app (CLI-side) and reconnect; the first one of a run brings an app that is already running to the front
open the app with "-ui_test" "mode=fast"   # restart with launch arguments (added to project.launch_arguments)
kill the app "com.example.other"   # force-stop another app on the device
clear app data "com.example.other" # wipe another app's data
open the app "com.example.other"   # launch another app
clear keychain                     # iOS simulator: reset the keychain only, keep the app data
```

Launch arguments only take effect on a launch, so `open the app with ...` force-stops the app under test and starts it again with them, as `restart the app` does. On iOS they are process arguments, passed as written (`"-ui_test"` `"mode"` `"fast"` reach the app as `-ui_test mode fast`); on Android each one is an intent extra: `"key=value"` is a string extra and a bare `"key"` a true boolean one (an argument that is not a valid extra key is skipped with a warning). `project.launch_arguments` in `probe.yaml` gives arguments for every launch of the app, including `restart the app` and `clear app data`. The arguments are literal text: no variable is substituted into them.

A quoted app id after `kill the app`, `clear app data` or `open the app` names another app on the same device (a bundle id or package name; anything else is refused). The agent is connected to the app under test only, so these three steps are the only ones that work on the other app; after `open the app "id"` the test keeps talking to the app under test. `clear keychain` resets the keychain of ALL apps on an iOS simulator and leaves the app data alone (`clear app data` also resets it, together with the data). It asks for confirmation like `clear app data` does, and is skipped with a warning on Android and on a physical iOS device.

## Clipboard

```
copy "user@example.com" to clipboard
paste from clipboard               # stores result in <clipboard> variable
type "<clipboard>" into "Email"    # use the pasted value
```

To reuse text the app shows (a generated order id, a code), copy it from the widget instead of typing a literal. The text goes on the device clipboard and into `<clipboard>`; `store text of ... as name` keeps it under a name of your own, which no later copy overwrites:

```
copy text of #orderId to clipboard          # also: copy text of "Order id" to clipboard, copy #orderId to clipboard
tap on #search_field
erase 5 characters                          # the focused field loses its last 5 characters (1 to 100; erase characters is 50)
type "<clipboard>"
```

`copy text of` needs a `probe_agent` that reports `read_text`, and `erase` one that reports `press_key`; an older agent is refused with an update message. A widget whose text is hidden (a password field) is refused. `copy "literal" to clipboard` is unchanged. Before this form, `copy text of #id to clipboard` parsed as a copy of the empty text and passed without copying anything.

## Localized text from ARB files

```
tap l10n "saveButton"        # the text of key saveButton in the app's current language
see l10n "title"
```

`l10n "key"` is a string wherever a string works. It needs `l10n.dir` in probe.yaml; a key that does not resolve fails the run before
it starts. See [Testing localized apps](/advanced/multi-language/#your-arb-files-l10n-key).

## App Language

```
set language "de"                  # relaunch the app in German (also "pt-BR", "ja", "ar", ...)
see "Einstellungen"
set language "system"              # back to the device language
```

The app is force-stopped and relaunched, so app state is lost (data on disk is kept). Android 13+ uses per-app locales; an iOS
simulator gets the language as a launch argument. Right-to-left languages (`ar`, `he`, `fa`, `ur`) flip the layout because
Flutter follows the locale. Not supported on physical iOS devices. See [Testing localized apps](/advanced/multi-language/).

## Device Appearance

```
set appearance dark                # the device's dark mode (also light; auto on Android only)
see "Settings"
set appearance light               # back to light
```

The device's own light or dark mode, not one app's. The app is not relaunched; an app whose theme follows the system setting changes with it. An iOS simulator takes
`light` or `dark`; `auto` is refused there when the step runs. A physical iOS device is refused: change its appearance in
Settings. See [Android](/platform/android/#appearance) and [iOS](/platform/ios/).

Text after the value is not rejected. The line ends after the value, and the rest is read as the next statement, the same as after `set language`.

The Maestro spellings are accepted and are the same steps: `set dark mode on` / `set dark mode off` (`set appearance dark` / `light`), `set orientation landscape` (`rotate landscape`, with the value required) and `see dark mode` / `see light mode` (`see appearance dark` / `light`). Unlike `set appearance`, these three reject text after the value.

## Font Scale

```
set font scale 1.3                 # Android: a factor from 0.5 to 3.0
set font scale accessibility-large # iOS simulator: a content size category
set font scale 1.0                 # back to the default (Android; `large` on iOS)
```

The device's text size, not one app's; the running app is not relaunched and picks the change up through `MediaQuery.textScalerOf`. Android takes a factor, an iOS simulator takes a content size category, and a value of the other kind is refused when the step runs, before a command runs. The size stays until a later step sets it back. A physical iOS device is refused (change it in Settings > Display & Brightness > Text Size). The same setting is `probe device set font_scale`. See [Android](/platform/android/#appearance) and [iOS](/platform/ios/).

To check the mode, `see appearance dark` (or `light`) reads the platform brightness through the agent, so it follows `set appearance` and also a mode the person changed by hand. It is the device's setting, not the theme the app draws with: an app that forces its own theme still answers with what the device is set to. `don't see appearance dark` asserts the other mode. `auto` is a setting, not a state a device reports, so `see appearance auto` is a parse error. It needs a `probe_agent` that reports `see_selected`; an older agent is refused before the step is sent.

### Selected state

`see "Home" is selected` (and `don't see "Home" is selected`) says whether a tab (`TabBar`), a navigation or bottom navigation destination (`NavigationBar`, `BottomNavigationBar`), a `ChoiceChip`, `FilterChip` or `InputChip`, or a `ListTile` with `selected: true` is the selected one. Any other widget is refused with "is not a selectable control": the agent never answers "not selected" for something that has no selected state. Name the control by its text or its `#id`. It needs a `probe_agent` that reports `see_selected`.

## Device Airplane Mode

```
set airplane mode on               # the emulator's radios off
see "No connection"
set airplane mode off              # nothing turns it back on or off by itself
```

`set airplane mode on` and `off` change the airplane mode of the Android emulator the run targets, through
`adb shell cmd connectivity airplane-mode enable` or `disable`. Nothing restores the state at the end of a test, so a test that
turns it on must turn it off, in the same test or a later one. An iOS simulator has no airplane mode command, so the step fails there.
Only an Android emulator with a serial of the form `emulator-NNNN` takes the step. A physical device (over USB or wireless debugging,
change its airplane mode in its settings) is refused, and so is a device that adb reaches over the network (a `host:port` address):
Genymotion, other network emulators and cloud farm devices. Airplane mode would cut the connection adb uses to them. The check reads
the serial alone, so an `emulator-NNNN` serial is accepted wherever the device runs, and a run that marks a device physical refuses it
whatever its serial. Text after the value is read as the next statement, the same as
after `set appearance`.

### Toggling the state

```
toggle appearance                  # light becomes dark, dark becomes light
toggle airplane mode               # on becomes off, off becomes on
```

`toggle appearance` and `toggle airplane mode` read the state the device is in and set the other one, with the commands and the
device checks of `set appearance` and `set airplane mode`: an Android emulator takes both, an iOS simulator takes `toggle appearance`
only, and a physical iOS device is refused. An Android device whose night mode is `auto` has no current mode to flip, so
`toggle appearance` fails there and says to run `set appearance light` or `set appearance dark` first. The step takes no value: `toggle appearance dark`
is a parse error. A `toggle` followed by a selector (`toggle "Dark mode"`) is still the tap on a switch.

## Device Screen Recording

```
start recording "checkout"         # record the screen from here on
tap "Pay"
see "Thank you"
stop recording                     # the file is kept as an artifact of the test
```

`start recording` records the device screen into the run's video folder (`reports/videos`, or `videos` next to the `-o` report file) with the
recorder that `--video` uses: `screenrecord` or `scrcpy` on Android, `simctl io recordVideo` on an iOS simulator. The quoted name is the file name
without its extension (`checkout.mp4`, or `checkout.mov` on iOS); without it the file is named after the test. `stop recording` ends it and keeps the file as an
artifact of the test, so it appears in the reports and in `--junit-artifacts`. A second `start recording` before a `stop recording`, and a `stop recording` with nothing recording, fail the step.
A recording the test leaves running is stopped when the test ends. When the run records every test (`--video`), the screen is already on video, so `start recording` makes no
second file and says so. Not available on a physical iOS device (the recorder reaches simulators only), and skipped in cloud mode, where the provider records the session.

## Device Location

```
set location 37.7749, -122.4194    # set GPS coordinates (lat, lng)
```

Simulate movement through an ordered route of waypoints over a duration:

```
travel to
  37.7749, -122.4194
  37.7849, -122.4094
over 10 seconds
```

The device's location moves through the waypoints in order, interpolated at roughly 1-second
intervals. `over N seconds` is optional (defaults to ~1 second per leg). Emulator/simulator only,
same as `set location` — skips with a warning on physical devices.

## Device Media

```
add media "fixtures/photo.jpg"     # seed a file into the camera roll/gallery
```

Uses `adb push` + a media-scanner broadcast on Android and `simctl addmedia` on iOS simulators —
the file becomes visible to image pickers. CLI-side only; skipped with a warning in cloud mode.
Note: this makes a photo *available* to pick — driving the native picker UI itself to select it
is `tap native` (Android, below).

## External Browser and Deep Links

```
open link "https://example.com"              # external browser via url_launcher
verify external browser opened               # assert url_launcher was called
open link "myapp://profile/42" in the app    # route via OS intent handling to the
                                             # app's own registered scheme instead
```

`in the app` (also `into the app` / `in app`) dispatches through the OS (`am start -a VIEW` /
`simctl openurl`), so a custom scheme or App/Universal Link registered by the app under test is
delivered to *that app*. On iOS Simulator this reliably works when the app is already running —
`simctl openurl` cannot cold-launch a terminated app. No such caveat on Android.

## Native UI (Android)

Reach outside the Flutter widget tree into native, OS-owned UI — pickers, share sheets — matched
against uiautomator's text or resource-id:

```
tap native "Choose from Gallery"
see native "IMG_0001.jpg"
don't see native "Error"
type native "wifi" into "Search settings"
```

The text of `type native` goes to the device through `adb shell input text`, which has limits: it cannot type control characters, characters outside ASCII (for example accented letters or Chinese text), a `%` (adb reads `%s` as a space) or a text that starts with `-`. Such text is refused with a message before anything is tapped. Everything else is passed to the device as one quoted word, so characters like `;`, `&`, `$` and quotes are typed as text and never run as commands. To type non-ASCII text into a Flutter field, use `type "..." into ...`, which does not use this path.

Android only (dispatched via `uiautomator`, no new dependencies). On iOS, `tap native`/`type
native` error clearly rather than silently no-op'ing; `see native` reports "not found". If the
native field is reached via a screen transition, add a `wait` step first — the same idiom used
after Flutter navigation.

## WebView content (Android and iOS)

A WebView shows a web page inside the app, and the Flutter widget tree cannot see into it. Add `in webview` to
`tap`, `type`, `see`, `don't see` and `wait until ... appears` to act on that page instead.

**The app must host the probe agent.** WebView steps run through the same agent connection as every other step, so `probe test` connects to
the agent first. A Flutter app with a WebView and `probe_agent` works (`native-test-apps/flutter-webview/` in the repository is one, with a suite); a plain native Android app, which has no agent, cannot be driven by a
ProbeScript run (it fails at connect with "agent token not found"). The Go tests of `internal/runner` that call the executor directly
(see `native-test-apps/android-webview/`) are the only way to exercise a plain native app.

**On iOS** the same six steps (`tap`, `type`, `see`, `don't see`, `wait until` and `store text`, each with `in webview`) run through the app's agent instead of a debugging socket: the agent runs probe's lookup, click and insertion in the page through the controller of the `webview_flutter` `WebViewWidget` on screen. What that needs and where it differs:

- The app is a Flutter app with a `webview_flutter` WebView and `probe_agent`, and the agent reports the capability `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet) (an agent that does not is refused before anything is sent, with a message that names the agent to update). Nothing has to be turned on in the app: no inspectable flag, no debugging socket. A native iOS app with a `WKWebView` and no agent cannot be driven, as on Android.
- The agent reaches the controller through internals of `webview_flutter` (`widget.platform.params.controller`) and finds the widget by its **class name** `WebViewWidget`, so it was tested against `webview_flutter` 4.14.1 with `webview_flutter_wkwebview` 3.26.2 only; if an app's package is built differently, the step fails and says so.
- A `tap` is a click dispatched by script at the element, not a touch: a page that reacts only to trusted events does not react. `type` inserts text at the caret of the focused element, as on Android.
- A page's address (used when a step names the page by a part of it) has its user and password, query and fragment removed, so a part of an address that is in a query matches on Android and not on iOS. With several WebViews on screen a step must name one.
- A password field's value is never read, on either platform (see Reading text from a WebView).
- Run so far: the six tests of `native-test-apps/flutter-webview/probe-tests/webview.probe` (and the 9 negative variants that must fail) on an iPhone 17 simulator, iOS 26.5, Flutter 3.50.2, in a debug build. **Not run:** a physical iPhone, profile and release builds, iOS before 26.5, real touches, `flutter_inappwebview`. The details are in the compatibility matrix.

```
tap "Contact support" in webview
type "hello" into css:"#message" in webview
see "Getting Started" in webview
don't see css:".error" in webview
wait until "Message sent" appears in webview
tap "Pay" in webview "checkout"          # name the page when the app has more than one
```

- A **quoted string is text**: the visible text of an element (for an input without text, its value; **never the value of a password input**, which is not read and not matched), with runs of whitespace
  collapsed. An element whose whole text equals yours is looked for first; if there is none, an element whose text contains
  yours. The match is case-sensitive. An element is skipped when one of its children has exactly the same text, but for a
  part of a text the first visible element in document order wins, which can be a container that holds the text.
  **`css:"..."` is a CSS selector** (`css:"#submit"`). The syntax decides, so a text such as `#1 Item` or `.5 off` is always text.
- The optional quoted name after `in webview` is a part of the page's title or its address, without regard to case. Without
  a name the app must have exactly one page; with several, the step lists their titles and asks for a name. A name that
  matches no page, or more than one, is an error that lists the pages (use a longer part of the title or address).
- The step acts on the first **visible** element that matches, scrolled into view. `tap` presses and releases at its
  centre. `type` focuses the element, checks that it holds the focus and then inserts the text; if it did not take the
  focus, or cannot take typed text, nothing is typed and the step fails with the reason: `(disabled)`, `(read-only)`, `(an input of
  type "checkbox")` and so on, or `(not a text field: select)`. Text, search, email, url, tel, password and number inputs, textareas
  and content-editable elements are typed into; checkbox, radio, file, button, range, color and the date and time inputs are not, also when they sit inside a content-editable element. The element is looked up first without touching the focus: a refused element is scrolled into view but never focused.
  A text or selector
  longer than 2048 characters, or a text to type longer than 8192, is refused before anything is sent. `don't see` passes when no element matches or
  the match is hidden, and fails when the WebView itself cannot be reached.
- There is no step that runs JavaScript, and none can be written: the lookup is a fixed piece of probe's own code, and your
  text only ever travels as data to it.
- Variables and `${ENV}` values work in the selector, the page name and the typed text, and are masked in step lines and
  messages like the text of a `type` step.

### A short example

An app shows its help page in a WebView with a contact form. The test fills the form, sends it and checks the answer:

```
test "contact support from the help page"
  tap "Help"
  wait until "Contact support" appears in webview
  type "My order has not arrived" into css:"#message" in webview
  tap "Contact support" in webview
  wait until "Message sent" appears in webview within 10 seconds
  don't see css:".error" in webview
```

`tap "Help"` is an ordinary step on the Flutter screen; the four steps after the first `wait` act on the page.

### Reading text from a WebView

```
store text of css:"#total" in webview as total
store text of css:"#total" in webview "checkout" as total
see "<total>" in webview
type "<total>" into css:"#search" in webview
```

The last line is the usual typing form (`type "text" into css:"..." in webview`) with the stored value as the text.

`store text of css:"..." in webview ["page"] as name` reads the visible text of the first visible element that matches the CSS selector into a
variable. It takes a CSS selector only: with a quoted text the value would be the operand itself, so that is a parse error. The page name works as in
the other WebView steps, and `as name` ends the step.

- **What is stored.** The element's visible text (the value of an input without text, except a password input, whose value is never read: it stores an empty string), with runs of whitespace collapsed, as the page reports it. Characters
  that show nothing are dropped (control and format characters, zero-width characters, bidi controls, variation selectors, the Hangul fillers, the braille blank,
  line separators, invalid UTF-8), and at most **1000 characters** are kept; the step prints `cut from N` when it cut. An element with no text stores an empty
  string. A missing or hidden element (an empty paragraph with no height counts as hidden) fails the step and changes nothing, so the variable keeps its old value.
- **The step prints the variable's name and a length, never the text.**
- **A value read from a page is tainted.** The page chooses its content, so the value cannot be used where it would choose a link, a file, a command or an
  address. It can be **typed** (`type`, `type ... in webview`), **looked for** (`see`, `don't see`, `wait until`, also in a WebView) and used in **selectors**.
  These steps refuse it, with a message that names the variable and never repeats the value: `open link`, `add media`, `set language`, `type native`, the names of
  `take screenshot` and `compare screenshot`, `call`, `mock`, `start measuring` and the system dialog steps. A copy through `store`, a recipe parameter that
  mentions it, and the clipboard (`copy` then `paste`) stay tainted; a clean `store` over the name clears it. A clipboard that the app or the page wrote itself is
  not seen by the script's `copy` and counts as clean.
- **Masking depends on the name.** A variable whose name has a secret word (`token`, `password`, `pin`, `key`, `secret`, ...) is masked wherever it could be printed: the
  whole stored text, when it has 3 or more characters (a part of it shown elsewhere is not masked on its own). For any other name the text is **not** masked: later
  steps may print the resolved page text, for example in the line of a `type "<total>"` step or in an error that quotes a selector. Name a variable like a secret
  when the page text is one.
- **Names.** The name may not be empty or one that another step manages (`clipboard`, `response`, `response.*`).
- **Where it runs.** On a local device (Android, or iOS with an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet)), like the other WebView steps. In a cloud run the step is an error: a skipped read would leave the variable
  unset and the test reading a placeholder.
- A variable lives for the test, like every variable, and each step opens the page for itself.

### What to know first

- **On Android the app's WebView must have debugging on**: `WebView.setWebContentsDebuggingEnabled(true)` in the app (a debug or profile
  build usually has it; a release build with it off has nothing to reach, and the step says so). probe only ever uses the
  debugging socket of the app under test, over a loopback port it removes again after the step.
- **Android and iOS, local devices.** On iOS the steps need an agent that reports `webview_js` (`flutter_probe_agent` newer than 0.35.0, not released yet) (see above); in a cloud run (no adb, no local device) they are skipped like the other
  device-only steps.
- **Only the top document of a page is searched.** Content inside a shadow DOM or an iframe is not found.
- **A field that cannot take typed text is refused, with the reason, and nothing is typed**: a disabled or read-only field, a
  checkbox, a date input and the like, a select, a button. (The page is asked what kind of element it is, so a custom widget
  that is not an input, a textarea or content-editable is refused too.) The focus is checked once: a page that moves
  the focus away right after can still receive the text elsewhere. The text is inserted as text, not as key presses, so a
  page that only reacts to key events may not notice it.
- **Positions are in CSS pixels**, tested at a device pixel ratio of 1; other ratios, scrolled pages and iframes are not yet
  tested.
- A page is opened for each step and closed again; a step never keeps a connection open (one run on one emulator took about 70 ms per step).
- There is no implicit waiting inside the step: use `wait until ... in webview` when the page is still loading.
- `probe lint` warns about `see "0 items" in webview` and `wait until "3 items" appears in webview`: a count or
  zero-state text can match a longer element text, and these steps have no `matching` form, so check the element with
  `css:"..."` instead.

## Biometric Authentication

Drive Face ID / Touch ID / fingerprint prompts on the simulator or
emulator. Skipped on physical devices.

```
enroll biometric                   # mark the device as having an enrolled face/finger
biometric match                    # simulate a successful capture (unblocks a pending prompt)
biometric no match                 # simulate a failed capture (triggers the failure path)
```

Typical pattern — wraps a Face ID prompt with a happy and unhappy path:

```
before all tests
  enroll biometric

test "matching face unlocks"
  open the app
  tap "Sign in with Face ID"
  biometric match
  wait until "Dashboard" appears

test "non-matching face is rejected"
  open the app
  tap "Sign in with Face ID"
  biometric no match
  see "Authentication failed"
```

On iOS, this posts the `BiometricKit_Sim.faceCapture.match` / `.no-match`
Darwin notifications (and the `fingerTouch.*` equivalents for Touch ID
devices), then sends `probe.biometric_signal` to the agent. On Android,
this calls `adb -s <serial> emu finger touch <id>` — fingerprint ID `1`
is matching by convention (must be pre-enrolled in Settings before tests
run); any unregistered ID is no-match.

:::caution[iOS 26+ — use `awaitBiometricResult()` in your app]
On iOS 26+ simulator the `no-match` notification no longer resolves
`LAContext.evaluatePolicy`. Use `awaitBiometricResult()` from
`flutter_probe_agent` in PROBE_AGENT builds — the CLI resolves it via
`probe.biometric_signal`. See the [iOS platform guide](/platform/ios/#biometric-authentication-face-id--touch-id) for the code pattern.
:::

## HTTP Calls

Make real HTTP requests to APIs (runs on the CLI, not the device):

```
call GET "https://api.example.com/health"
call POST "https://api.example.com/seed" with body "{\"env\":\"test\"}"
call PUT "https://api.example.com/users/1" with body "{\"name\":\"updated\"}"
call PATCH "https://api.example.com/users/1" with body "{\"name\":\"new\"}"
call DELETE "https://api.example.com/sessions"
```

`PATCH`, `HEAD` and `OPTIONS` work like the others. Add request headers with `with header "Name: value"` (repeat with `and header "..."`), and take values out of a JSON response with `and store json "path" as name`:

```
call POST "https://api.example.com/login" with body "{\"user\":\"a\"}" and store json "data.token" as token
call GET "https://api.example.com/me" with header "Authorization: Bearer <token>" and header "Accept: application/json"
```

Upload a form (`multipart/form-data`) with `field` (text) and `file` (the path of a file) parts, in the order written; a call sends a body or form parts, not both:

```
call POST "https://api.example.com/avatar" with field "caption" "me" and file "avatar" "fixtures/me.png"
```

Responses are stored in variables:
- `<response.status>` — HTTP status code (e.g., `200`)
- `<response.body>` — response body as a string
- `and store json "data.id" as id` — the value at a dotted JSON path of the response body (`items[0].id` for lists), as `<id>`; the step fails when the path is not in the body

A header, field, file path or JSON path may use `<variable>`s, as the url and body do. Calls do not fail on an error status: check `<response.status>` yourself. The full syntax is in the [grammar](/probescript/grammar/#http-calls).

## Data Generators

Generate random data for form-heavy tests:

```
type "<random.email>" into "Email"          # e.g., user_x7k2m@test.probe
type "<random.name>" into "Name"            # e.g., Alice Johnson
type "<random.phone>" into "Phone"          # e.g., +1-555-042-7831
type "<random.uuid>" into "Reference"       # UUID v4
type "<random.number(1,100)>" into "Age"    # random int in range
type "<random.text(8)>" into "Code"         # random alphanumeric string
```

## Permissions

```
allow permission "notifications"
deny permission "camera"
grant all permissions
revoke all permissions
unset permission "camera"            # back to "not asked yet": the OS asks again
allow permission "location always"   # iOS Always Allow; also "location inuse", "location never"
allow permission "android.permission.READ_CONTACTS"   # a full Android id
```

See [App Lifecycle](/platform/app-lifecycle/) for details on how these work across platforms.

To grant permissions once, before the first test, instead of in every test, pass `--grant`:

```bash
probe test tests/ --grant notifications,camera,location
```

Android grants via `adb shell pm grant` (including `POST_NOTIFICATIONS`); the iOS simulator grants the
services `xcrun simctl privacy` supports (camera, location, microphone, photos, contacts, calendar, sms).
**iOS notifications** have no simctl service. Since 0.16.0 probe answers the SpringBoard alert itself:
`--grant notifications` and `allow permission "notifications"` tap **Allow** when it appears (needs Xcode,
simulators only; see [System dialogs](#system-dialogs)).

## System dialogs

OS-level dialogs (permission alerts, the StoreKit "Sign in to Apple Account" sheet, Android permission
dialogs) live outside the Flutter widget tree. These steps drive them:

```
tap "Allow" in system dialog
tap "OK" in system dialog "Apple Account"            # optional title filter
type "$PROBE_SANDBOX_PASSWORD" into system field "Password"
see system dialog "Sign in to Apple Account"
don't see system dialog "Notifications"
wait for system dialog "Notifications" appears       # or: disappears
dismiss system dialog                                # Cancel / Don't Allow / Not Now / Ask App Not to Track; no-op if none
sign in sandbox tester                               # StoreKit sandbox account; no-op if no sheet appears
tap "Allow" in system dialog optional                # any step: don't fail when no dialog shows up
```

Values typed into a system field come from an environment variable (`$NAME` or `${NAME}`) or a literal, and are
**always masked** in step output, reports and error messages. See [System dialogs](/tools/system-dialogs/) for
setup, the standalone `probe system-dialog` command and troubleshooting.

## Conditional Actions

Skip an action silently when the target widget is not found:

```
tap "Aceptar" if visible           # tap only if present, skip otherwise
tap "Cerrar" if visible            # useful for dismissing optional dialogs
clear "Search" if visible          # clear field only if it exists
type "text" into "Field" if visible
long press "Item" if visible
double tap "Element" if visible
```

The `if visible` suffix works with `tap`, `type`, `clear`, `long press`, and `double tap`. If the widget is not found, the step is silently skipped (no error). Connection errors are still propagated.
