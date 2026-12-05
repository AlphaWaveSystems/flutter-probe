---
title: "Switching from Maestro to FlutterProbe: Command Map, ids, Setup and CI"
description: "A practical guide for a team moving Maestro YAML flows to FlutterProbe: the command and selector map, how a Maestro id becomes a #id, the one-time agent setup, implicit waiting, what the converter cannot do, and the CI equivalents."
---

This guide is for a team that already has Maestro flows and wants to run them as ProbeScript. It says what converts by itself, what you fix by hand, and what changes in the app build and in CI. Every conversion shown on this page is the real output of `probe migrate maestro` from the current release; the commands that are not converted are listed as they are, not rounded up. For the broader trade-offs between the tools see [Why FlutterProbe](/comparisons/why-flutterprobe/). The [Maestro compatibility](/comparisons/maestro-compatibility/) page has a table of Maestro forms and what the converter does with each, generated from the converter by a test.

## The four differences to know first

1. **The agent is built into the app.** Maestro tests the unmodified, compiled app. FlutterProbe talks to a small Dart package, `flutter_probe_agent`, that you add to the app and switch on with `--dart-define=PROBE_AGENT=true`. A release build without the define carries no agent. See [installation](/getting-started/installation/) and the [on-device agent](/tools/agent/).
2. **Selectors read the widget tree, not the screen.** A text selector matches a visible `Text`, and `#id` matches a widget key or a `Semantics` identifier. There is no coordinate guessing unless you write a point yourself.
3. **Steps do not wait unless you ask.** Maestro waits for an element before it acts. ProbeScript steps fail at once when the target is not there yet, unless you turn on implicit waiting (below).
4. **Wiping the app asks first.** `clear app data` is a destructive step: it asks for confirmation, and a run without a terminal (CI) needs `--yes` (below).

## Convert your flows

```bash
probe migrate maestro .maestro/ --output tests/
```

The command converts every flow it finds (or, in a folder with a Maestro `config.yaml`, the flows its `flows` globs select, with `tags`, `onFlowStart` and `onFlowComplete` carried over, and a `probe.yaml` written with the `flows` globs as `tests.include`, `executionOrder` as `tests.execution_order` and `tests.continue_on_failure`, the tag lists as `defaults.include_tags` / `defaults.exclude_tags` and `testOutputDir` as `reports_folder`; a `config.yaml` key with no equivalent, such as `platform`, `baselineBranch` or `notifications`, is named in a note and a comment of that file, never dropped silently), lints each output file with the real linter and prints a verdict per file: converted, converted with N TODOs, or failed. It exits non-zero when any file fails, so a CI job notices. Nothing is dropped silently: every option key of a command that ProbeScript has no form for (`tapOn` `longPress`, `repeat`, `waitToSettleTimeoutMs`, ...) and every flow header key that is not converted (`jsEngine`, `properties`) is named in a warning, the flow `env` is a warning that says to pass the values with `probe test -e NAME=VALUE`, and the summary counts the TODO steps and the warning steps. `--strict` makes the command exit non-zero when either count is above zero (the files are still written), which is the gate to use in CI. `--report <file>` writes the same result as JSON. A `runFlow` helper becomes a recipe file that the flows `use`; convert the folder that holds both, not a single flow, or the helper is missing. The same conversion is available to an AI agent as the `migrate_maestro` [MCP tool](/tools/mcp/) (`yaml` converts inline YAML, `dry_run` writes nothing). The separate `probe-convert` tool handles other formats too; see [probe-convert](/tools/probe-convert/).

To get annotated Dart for [`flutter_probe_annotation`](/probescript/annotations/) instead of `.probe` files, add `--format annotations` (**experimental**): `probe migrate maestro .maestro/ --format annotations --output lib/probe_tests/`, then `dart run build_runner build`. A step the migrator has no mapping for (`close keyboard`, an exact match on an ordinal selector, ...) stays in the Dart as a `// TODO(migrate)` comment with a warning. See [Migrating Maestro flows to annotations](/probescript/annotations/#migrating-maestro-flows-to-annotations-experimental).

Read each `# TODO` line afterwards: it marks a step the converter could not turn into a ProbeScript step, and the summary at the end counts them by category.

### A worked example

This flow, written for Maestro:

```yaml
appId: com.example.shop
name: Checkout
tags: [smoke, pull-request]
---
- launchApp:
    clearState: true
- tapOn: "Sign In"
- tapOn:
    id: email_field
- inputText: "user@test.com"
- assertVisible:
    id: save_button
    enabled: true
- extendedWaitUntil:
    visible: "Order placed"
    timeout: 10000
- scrollUntilVisible:
    element: "Checkout"
    direction: DOWN
- tapOn:
    text: "Buy"
    below: "Header"
- tapOn:
    point: "50%,50%"
- pressKey: home
- repeat:
    while:
      visible: "Load more"
    times: 5
    commands:
      - tapOn: "Load more"
- runFlow:
    when:
      platform: iOS
    commands:
      - tapOn: "Allow"
- takeScreenshot: cart
```

converts to:

```
# Converted from Maestro — app: com.example.shop

test "Checkout"
  @smoke @pull-request
  clear app data
  open the app
  tap on "Sign In"
  tap on #email_field
  type "user@test.com"
  see #save_button is enabled
  wait until "Order placed" appears within 10 seconds
  scroll down until "Checkout" appears
  tap on "Buy" below "Header"
  tap at 50%,50%
  press home
  repeat while "Load more" appears up to 5 times
    tap on "Load more"
  if platform is ios
    tap on "Allow"
  take screenshot "cart"
```

Note that `inputText` becomes a plain `type "..."` after the `tap on` that focused the field. A plain `type` inserts at the caret of the focused field, as Maestro's `inputText` does, so a field that already holds text keeps it and `eraseText: 3` then `inputText: XY` leaves the rest plus `XY`; `type "..." into #email_field` would set the whole text instead, so the converter does not write it. When text entry is followed by an action on something else, it also adds `close keyboard`, since the soft keyboard can cover the next button.

## Command map

The left column is the Maestro command, the right one is what the converter writes. A command not in the table converts to a `# TODO: migrate '<name>'` line and a warning.

<!-- maestro-compat-summary:begin (generated by TestCompatTable in internal/migrate; run go test ./internal/migrate -run TestCompat -update) -->

The table lists 126 Maestro forms, each converted by the real converter when the docs are checked: 96 converted without a warning, 12 converted with a warning, 17 left as a `# TODO` line, 1 failing the lint until you finish them, and 5 capabilities that FlutterProbe does not have. The full table is on the [Maestro compatibility](/comparisons/maestro-compatibility/) page.

<!-- maestro-compat-summary:end -->

| Maestro | ProbeScript | Notes |
|---|---|---|
| `launchApp` | `restart the app` | Maestro stops a running app before it launches it, which is what `restart the app` does; each option converts or is flagged, see "launchApp options" below |
| `stopApp`, `killApp` | `kill the app` | `kill the app "<id>"` for another app (a force stop, never `close the app`, which is the Back key) |
| `clearState`, `clearState: <id>` | `clear app data`, `clear app data "<id>"` | the bare form and the app id form are the same step, with the id of another app when it is not the flow's own |
| `tapOn: "Text"` | `tap on "Text"` | |
| `tapOn: {id: x}` | `tap on #x` | see [ids](#ids) |
| `tapOn: {point: "50%,50%"}` | `tap at 50%,50%` | also `long press at`, `double tap at`; a point in the agent needs an agent that reports the `point_input` capability |
| `tapOn: {text: "Map", point: "80%,20%"}` | `tap on "Map" at 80%,20%` | a point inside an element is written in percent; a pixel point inside an element stays a TODO |
| `tapOn: {..., repeat: 3, delay: 200}` | `tap on ... 3 times every 200 ms` | `repeat` is the number of taps, `delay` the wait between two in ms (Maestro and ProbeScript both wait 100 ms when it is left out); 1 to 50 taps, 1 to 10000 ms; a repeat on `longPressOn` / `doubleTapOn` is dropped with a warning |
| `swipe: {start, end, duration}` | `swipe from 90%,50% to 10%,50% over 300 ms` | points of one unit; the duration is 1 to 10000 ms |
| `longPressOn`, `doubleTapOn` | `long press on`, `double tap on` | |
| `inputText` | `type "..."` | inserted at the caret of the focused field after the tap, as in Maestro (an agent that does not report `type_at_caret` replaces the whole text and the run warns) |
| `eraseText`, `eraseText: N` | `erase characters`, `erase N characters` | the focused field is backspaced N times (default 50; Maestro's cap of 100 applies, a larger count is cut to 100 with a warning); the tap before it focuses the field. `clear` still empties the whole field |
| `copyTextFrom: {id: x}`, `copyTextFrom: {text: "..."}` | `copy text of #x to clipboard`, `copy text of "..." to clipboard` | the text goes on the clipboard and into `<clipboard>`; `${maestro.copiedText}` converts to `<clipboard>`. A `childOf` (at any depth), `containsChild` or `containsDescendants` next to the id or text becomes the scoped selector (`copy text of "Total" in #card to clipboard`). A selector with more keys (`below`, `index`, a regex) stays a TODO |
| `assertVisible` | `see "..."` | `enabled`, `checked`, `focused` and `selected` filters become `see ... is enabled`, `is checked`, `is focused`, `is selected` (and `is disabled`, `don't see ... is checked`) |
| `assertNotVisible` | `don't see "..."` | |
| `extendedWaitUntil` | `wait until "..." appears within N seconds` | `notVisible` becomes `disappears`; `A\|B` of plain texts becomes `wait until any of "A", "B" appears`; `optional: true` is not kept |
| `scroll`, `scrollDown`, `scrollUp` | `scroll down`, `scroll up` | |
| `scrollUntilVisible` | `scroll down until "X" appears` | direction is kept; `timeout`, `speed` and `visibilityPercentage` are not |
| `swipe` (direction) | `swipe left` | `from: {text|id}` becomes `swipe left on "X"` (a `point` inside the element and a direction swipe's `duration` are not kept, with a warning); `start`/`end` points become `swipe from 50%,80% to 50%,20%`, with `duration` as `over N ms`; a `start` without an `end` is a TODO, never a plain swipe |
| `back` | `go back` | |
| `pressKey` | `go back`, `press enter`, `press home`, `press lock`, `press power`, `press volume up`, `press volume down` | `Tab`, `Backspace`, `Escape`, `Space` and arrows become `press <key>`. `Power`, `Volume Up` and `Volume Down` run on Android only (a warning says so; an iOS simulator fails the step) and `Lock` also runs on an iOS simulator. The Android TV remote keys (`Remote Dpad Up`, `Remote Media Play Pause`, `TV Input HDMI 1`, ...) are a TODO comment with a warning |
| `hideKeyboard` | `close keyboard` | |
| `waitForAnimationToEnd` | `wait for idle` | |
| `wait` | `wait N seconds` | |
| `runFlow: file` | a recipe call | the helper file becomes a recipe the flow `use`s; its `env:` becomes named arguments (`flow login with USER="bob"`), and `${USER}` inside the recipe reads the value of the call |
| `runFlow` with `commands:` | the steps inline; with `env:` a recipe of its own in the same file (`inline <flow> 1`), called with the env as named arguments | a `when: {platform: ...}` becomes `if platform is ios|android`; a `platform` next to `visible` or `notVisible` (Maestro ANDs the keys) becomes the one block inside the other; `platform: Web` and a `true: <script>` condition are TODOs |
| `repeat: {times}` | `repeat N times` | |
| `repeat: {while: {visible|notVisible}}` | `repeat while "X" appears` / `repeat until "X" appears` | always bounded: the `times` value, or 10 when Maestro gave none (a warning says so). A `platform` in the `while` wraps the loop in `if platform is ...`. A `while: {true: <script>}` is a TODO with a warning, never `repeat 1 times`; compare script text in ProbeScript with `repeat until "<n>" equals "3"` |
| `retry: {maxRetries: N}` | `retry N+1 times` | Maestro's `maxRetries` counts the repeats after the first run (default 1, at most 3, so up to 4 runs); ProbeScript's `retry N times` counts every attempt. A value over 3 is capped as Maestro does, with a warning |
| `takeScreenshot` | `take screenshot "name"` | the name is `path`; `cropOn` with an `id` or a `text` becomes `of #id` / `of "text"` (any other selector is not kept, with a warning); `label` is not kept, with a warning |
| `assertScreenshot` | `compare screenshot "name" against "path.png" within N percent` | `path` is the reference image (`against`, relative to the project folder; the name is the file name without `.png`), `thresholdPercentage` is `within N percent` (Maestro's default of 95 is written out), `cropOn` with an `id` or a `text` is `of`. Differences: a reference image that does not exist is written on the first run instead of failing the step (the step prints a warning that nothing was compared; `visual.require_baseline: true` in `probe.yaml` or `--visual-require-baseline` makes it fail like Maestro), and a path with a folder, a path outside the project folder, a threshold that is a variable and a `cropOn` with another selector each get a warning |
| `openLink` | `open link "..."` | `autoVerify` and `browser` are not kept, with a warning |
| `setLocation`, `travel` | `set location lat, lng`, `travel to` | |
| `setPermissions`, `launchApp` `permissions` | allow / deny / unset permission lines, `grant all permissions`, `revoke all permissions`, `unset all permissions` | `all` is the grant, revoke or unset all step; `unset` is `unset permission "<name>"`; iOS `location: always` and `inuse` become `"location always"` and `"location inuse"`, `never` a deny; `photos: limited`, `health`, `speech`, `homekit` and `usertracking` have no tool (simctl cannot set them) and become a TODO with a warning; a full Android id passes through; `setPermissions` with the `appId` of another app is a TODO, because the permission steps act on the app under test |
| `setAirplaneMode`, `setDarkMode`, `setOrientation` | `set airplane mode on`, `set appearance dark`, `rotate landscape` | Maestro's airplane value is `enabled` or `disabled`; any other value is a TODO. `rotate` turns an Android device and an iOS simulator; a physical iPhone cannot be turned from the host, so the step prints a warning and does nothing. `set dark mode on` and `set orientation landscape` are accepted as the same steps, so the Maestro wording also runs by hand |
| `assertDarkMode`, `assertLightMode` | `see appearance dark`, `see appearance light` | `see dark mode` and `see light mode` are accepted too. The text size is set with `set font scale 1.3` (Android factor) or `set font scale accessibility-large` (iOS simulator), which has no Maestro command to convert from |
| `toggleAirplaneMode`, `toggleDarkMode` | `toggle airplane mode`, `toggle appearance` | |
| `startRecording: name`, `stopRecording` | `start recording "name"`, `stop recording` | the file name is kept without its extension; a folder in the path is dropped (a warning says so) and the video goes to the run's video folder |
| `setClipboard`, `addMedia` | `copy "..." to clipboard`, `add media "..."` | |
| `pasteText` | `paste from clipboard` and `type "<clipboard>"` | `paste from clipboard` only reads the device clipboard into `<clipboard>`, so the converter types that text into the focused field |
| `inputRandomText` and its siblings | a `type` of a generated value | |
| `assertWithAI`, `assertNoDefectsWithAI`, `extractTextWithAI` | `see "..." with ai`, `assert no defects with ai`, `read "..." with ai into "var"` | these need an AI provider in `probe.yaml`; `extractTextWithAI` without an `outputVariable` stores into `aiOutput`, Maestro's default |
| `assertTrue` | `assert "<a>" equals "<b>"` | only for a simple comparison of names; a JavaScript condition is a TODO |

Selectors that scope one widget to another convert: `below`, `above`, `leftOf` and `rightOf` become `below`, `above`, `left of`, `right of`; `childOf`, `containsChild` and `containsDescendants` become `in` and `containing`, for example `tap on "Edit" in #card_b` and `tap on #card_a containing "Alpha"`. A `childOf` inside a `childOf` becomes a chain of containers, `tap on "Buy" in #row in #list`, and `containsDescendants` with several entries becomes `tap on #card containing "A" and "B"` (a widget that holds every one of them). A `${NAME}` in an `id` stays in the `#id` (`tap on #card_${N}`) and is filled in when the test runs, as it is in a text; export it, pass `-e NAME=value` or set it under `environment:` in probe.yaml. Note that `childOf` in Maestro means a direct child and `in` matches at any depth. These forms need a `probe_agent` that reports `selector_chains` (a chain or several operands) or `scoped_selectors`; an older agent is refused with a message that says so.

`index` (0-based in Maestro) becomes the ordinal selector (1-based), so `index: 0` is `tap on 1st "Item"` and `index: 2` on an id is `tap on 3rd #card`; it works on `tapOn`, `longPressOn`, `doubleTapOn`, `assertVisible` and `assertNotVisible`. An ordinal selector takes no `below`, `in` or state, so `index` next to one of those, or a negative `index`, stays a TODO. A text typed after a tap on an indexed field goes to the focused field, like every `inputText`. The `enabled`, `checked`, `focused` and `selected` filters convert on `assertVisible`; a tap, long press, double tap, `extendedWaitUntil` or `scrollUntilVisible` target that carries one, or any of `below`, `above`, `index`, ... where ProbeScript takes only an id or text (`wait until`, `scroll ... until`), keeps the text or id and a TODO names the keys it dropped.

The ProbeScript steps you will use that have no Maestro command to convert from are `store text of #total as amount`, `assert ... equals`, `fail "message"` and `see "Home" is selected`; the [syntax guide](/probescript/syntax/) lists them all.

## Text selectors

Maestro treats every `text` as a regular expression that has to match the **whole** text of the element, so `tapOn: "Item 1"` taps "Item 1" but not "Item 10". A ProbeScript text selector is a **substring**: `tap "Item 1"` also finds "Item 10". Two forms close the gap, and the converter writes the second one for you:

- `tap exact "Item 1"` matches a widget whose whole text is `Item 1`.
- `tap regex "Item \\d+"` matches a widget whose whole text matches the regular expression, like Maestro (a backslash is written twice in a ProbeScript string). `Order #\\d+`, `Item.*` and `Yes|No` all work.

They work on every selector step (`tap`, `long press`, `double tap`, `clear`, `type ... into`, `scroll`, `swipe`, `see`, `don't see`, `see exactly N`) and with `2nd`, `in`, `below` and the other scoped forms (the container or the anchor stays a substring). Run with `probe test --match-whole` (or `defaults.match: whole`) to make every text selector without a mode of its own whole-text, as it is in Maestro. They need a `probe_agent` that reports `text_match`; an older agent is refused before the step is sent. `--match-loose` makes both modes ignore case.

| Maestro | Converted to | Why |
|---|---|---|
| `tapOn: "Item.*"` | `tap on regex "Item.*"` | starts with: a substring would also find "My Item" |
| `tapOn: "Order #\\d+"` | `tap on regex "Order #\\d+"` | a pattern |
| `assertVisible: "Item \\d+"` | `see regex "Item \\d+"` | a pattern |
| `tapOn: ".*Continue.*"` | `tap on "Continue"` | contains: the same as a substring |
| `tapOn: "Login"` | `tap on "Login"` | Maestro compares the whole text; add `--match-whole` (or write `exact "Login"`) if a longer text such as "Login failed" is on the same screen |

Maestro's docs do not say whether text matching ignores case; ProbeScript is case-sensitive unless you run with `--match-loose`. A regular expression in a wait (`extendedWaitUntil`) stays a TODO: write the wait on a literal text, then `see regex "..."`.

## State and combined selectors

A Maestro selector can name a text or an id and a state at once (`tapOn: {text: Save, enabled: true}`). ProbeScript writes the state after the selector, and the converter does it for you:

| Maestro | Converted to |
|---|---|
| `tapOn: {text: Save, enabled: true}` | `tap on "Save" enabled` |
| `tapOn: {text: Save, enabled: false}` | `tap on "Save" disabled` |
| `tapOn: {id: agree, checked: true}` | `tap on #agree checked` |
| `tapOn: {text: Home, selected: true}` | `tap on "Home" selected` |
| `tapOn: {id: email, focused: true}` | `tap on #email focused` |
| `tapOn: {text: Save, id: save}` | `tap on "Save" in #save` (the text at or inside the widget with that key) |
| `tapOn: {text: Card, containsChild: Hello}` | `tap on "Card" containing "Hello"` |
| `tapOn: {text: Buy, childOf: {id: row, childOf: {id: list}}}` | `tap on "Buy" in #row in #list` |
| `tapOn: {id: card, containsDescendants: [{text: A}, {text: B}]}` | `tap on #card containing "A" and "B"` |
| `tapOn: {id: "card_${N}"}` | `tap on #card_${N}` |

The same works for `longPressOn` and `doubleTapOn`; on `assertVisible` the state stays the assertion `see "Save" is enabled`. A state filter keeps only the widgets in that state, so it tells a disabled "Save" from an enabled one before the tap; a widget whose state cannot be read is not in it. `checked: false`, `focused: false` and `selected: false` have no word and a second state key cannot be written: the converter reports them as dropped. The state needs a `probe_agent` that reports `selector_state`.

## Ids

A Maestro `id:` becomes `#id`. The agent matches `#id` against a widget's **exact string key** (`ValueKey('email_field')`) or a `Semantics(identifier: 'email_field')`. On Android, Maestro's `package:id/` prefix is removed first. Nothing else is used: the match is the whole string, not a part of it, and not a regular expression.

Two things to check in the app:

- The widget must carry that key or identifier. A Maestro flow that found a widget by its text or its `semanticLabel` still works with a text selector in ProbeScript; an `id:` only works when the identifier exists in the app, so search the app code for the string before you trust a converted `#id`.
- A key that is not a string (`GlobalKey`, `ObjectKey`) cannot be matched by `#id`.

An id that holds `-`, `.` or `:` is a valid ProbeScript `#id` (`#submit-btn`, `#user.name`, `#screen:login` are one token), but **the converter does not write them yet**: a step like `tapOn: {id: submit-btn}` comes out as a TODO that says the id cannot be written, and you type `tap on #submit-btn` yourself. A regular-expression id is a TODO as well. A Maestro text that contains a regular expression, such as `"Order [0-9]+"`, is written as a literal text with a TODO telling you to rewrite it, because ProbeScript matches the text literally (use `see ... matching` where a pattern is what you mean).

## Set up the agent

Maestro needs nothing in the app. For FlutterProbe, once per app:

1. Add `flutter_probe_agent` to the app (`flutter pub add dev:flutter_probe_agent`) and start it as the [installation](/getting-started/installation/) page shows.
2. Build the test build with `--dart-define=PROBE_AGENT=true`. A build without it has no agent, so a store build is not affected.
3. Install the CLI (`brew install alphawavesystems/tap/probe`) and create `probe.yaml`; the converter does not write one, except for a Maestro workspace, where it writes the tag filters it found.
4. On a physical iPhone use a profile-mode build with the flavor; a debug build cannot be launched from the home screen. The [iOS](/platform/ios/) and [Android](/platform/android/) pages have the details.

Because the agent lives inside the app, tests need the instrumented build. Keep the Maestro flows working against the release build as long as you still need them; both tools can run side by side.

## Waiting

Maestro waits for an element to appear before it acts. FlutterProbe steps fail at once. The converter says so at the end of every run, and the fix is one flag:

```bash
probe test tests/ --implicit-wait 7s     # or defaults.implicit_wait: 7s in probe.yaml
```

With it, `tap`, `type`, `see` and the other target steps retry a missing target for up to 7 seconds. A single slow step takes `within 90 seconds`, a test that may skip a step takes `optional`, and `see "Save" is enabled within 10 seconds` retries a state check, which is how Maestro's `enabled: true` on `assertVisible` behaves. The converter does not add `within` itself. See [Timeouts, waiting and retries](/advanced/timeouts-and-retries/).

## Clearing app data

Maestro's `clearState` (and `launchApp` with `clearState: true`) wipes the app without a question. The converted step, `clear app data`, is destructive and asks for confirmation first. When a person runs `probe test` in a terminal, the question is shown. When there is no terminal (a CI job, a script, an AI agent), nobody can answer, so the step fails at once and says to pass `--yes`:

```bash
probe test tests/ --yes      # -y: answer the confirmation, and grant the runtime permissions again after the wipe
```

`--yes` also grants the app's runtime permissions again after a wipe; add `--no-grant-on-clear` when a test needs the first-run permission dialog. On your own simulator or emulator you can turn the question off once with `probe prefs` (the `clear-data-without-asking` setting, which is never read from a project). A physical device still asks unless you pass `--yes`. See the [CLI reference](/tools/cli-reference/).

## What the converter cannot do

### launchApp options

Every option in Maestro's `launchApp` reference converts to a ProbeScript step, or becomes a `# TODO` line plus a warning that is counted in the summary. None is dropped silently. The steps for the options come before the step that starts the app, in this order.

| `launchApp` option | ProbeScript | Notes |
|---|---|---|
| `appId` | `restart the app`, or `kill the app "<id>"` and `open the app "<id>"` for another app | `restart the app` takes no id. Other options (`clearState`) then act on that app too |
| `clearState: true` | `clear app data` | `clear app data` starts the app again and reconnects, so no further launch step follows unless `permissions`, `clearKeychain` or `arguments` need one. `clearState: false` adds nothing |
| `clearKeychain: true` | `clear keychain` | resets the keychain of an iOS simulator only |
| `stopApp: false` | `open the app` | `open the app` never force-stops a running app, so it brings it forward. With `clearState: true` or with `arguments` the app is restarted anyway, and a warning says so. `stopApp: true` is Maestro's default and converts like a bare `launchApp`: `restart the app` |
| `permissions` | `allow permission "<name>"`, `deny permission "<name>"`, `grant all permissions`, `revoke all permissions` | `unset` becomes `unset permission "<name>"` (the OS asks again); `all` and the levels convert as for `setPermissions`; a value with no tool is a TODO and a warning |
| `arguments` | `open the app with "..."` | see below |

`arguments` are read differently on the two platforms (Maestro's docs: an iOS app reads `-key value` process arguments through `UserDefaults` and a bare flag with `ProcessInfo.processInfo.arguments`, an Android app reads intent extras), so when the two forms differ the converter writes the step once per platform:

```probe
if platform is ios
  open the app with "-foo" "bar" "-fooInt" "3" "isFooEnabled"
otherwise
  open the app with "foo=bar" "fooInt=3" "isFooEnabled"
```

- A string is `-key value` on iOS and the string extra `key=value` on Android.
- `true` is the bare flag `key` on both.
- `false` is left out (a launch argument is a flag that is present or absent, so an app that reads it as a missing flag sees the same), with a warning.
- A number is written as a string, with a warning: an Android app that reads a number extra (`getInt`, `getDouble`) sees none.
- A name that is not an Android extra name (letters, digits, `_` and `.`, starting with a letter or `_`) is written for iOS only, with a warning.
- `open the app with` force-stops the app and starts it again, because launch arguments only take effect on a launch. The arguments of `project.launch_arguments` in `probe.yaml` are added to the ones of the step.
- With `--format annotations` the `if platform is ios` block stays a `// TODO(migrate)` comment, as it does for any `if platform` step.

Left as a `# TODO` line (and counted in the summary) rather than converted:

- **JavaScript**: `evalScript`, `runScript`, a JavaScript `assertTrue`, and a `${...}` that is more than a plain name. ProbeScript has no JavaScript. Keep a constant with `store "value" as name`, compute in a `run dart:` block, or compare with `assert`. An `http.get`/`http.post`/`http.request` in a script becomes a `call` step: `call POST "url" with header "Name: value" and body "..."` (also `PATCH`, `with field`/`with file` for `multipartForm`, and `and store json "data.id" as id` to keep a value of the JSON response); the converter adds that hint to an `evalScript` that makes a request, but it does not read the files of a `runScript`.
- **`copyTextFrom` with a selector that has more than an id or a text** (`below`, `above`, `leftOf`, `rightOf`, `index`, a regex; a `childOf` or `containsChild` converts): read the text of a widget with `store text of #total as amount` and use it as `<amount>`.
- **`launchApp` options with no ProbeScript form**: `permissions` set to `unset` (ProbeScript can allow or deny a permission, not reset it), an `arguments` value that is a list or a map, an empty value, or a name that holds `=` or a space, and an option Maestro does not document. Each becomes a `# TODO` line and a warning (see "launchApp options").
- **Selector keys with no equivalent**: `traits`, `width`, `height`, `tolerance`, `css`, an `index` next to a relation or a state (or a negative one), a state filter on a tap, and a relation, an `index` or a state on a `wait until` or `scroll ... until` target. The step converts with its text or id and a TODO names the keys it dropped.
- **A regular expression in a wait** (`extendedWaitUntil` with `visible: "Got.*it"`) and **ids with a regular expression**. A regular expression in `tapOn`, `longPressOn`-style taps and `assertVisible` / `assertNotVisible` text converts to the `regex` form (see "Text selectors").
- **`ifdef`, `skipOn`, `onlyOn`**: a platform condition on a whole flow. Use `if platform is ios` inside the test, or tags.
- **A `runFlow` outside the folder you convert**: the call stays a TODO and the lint fails until the helper exists as a recipe.
- **Environment values**: `${NAME}` stays as written and ProbeScript reads it from the environment at run time, so pass it with `probe test -e NAME=value`, export it, or put it in the `environment:` block of probe.yaml (in that order of precedence). A Maestro fallback written as JavaScript maps to `${NAME:-default}`, which you write by hand. A flow-level `env:` block is named in a warning and its values are never copied, since they may be secrets. A `runFlow` `env:` is different: its values go into the call as named arguments (a literal value is written as it is in the flow; keep a secret in `${NAME}`), and they last for that call only, as in Maestro.
- **Maestro Cloud**: it runs Maestro flows only; it is not a FlutterProbe provider. See [cloud device farms](/tools/cloud-farms/) and [Switching from Maestro Cloud](/comparisons/switching-from-maestro-cloud/).

A file with an unresolved helper, or one that fails lint, is reported as failed and sets the exit code; a file with only TODO lines is reported as "converted with N TODOs" and the TODOs are yours to finish. Nothing is dropped without a warning, with one exception to watch for: a regular expression that is really a substring (`".*Continue.*"`) is reduced to its literal text (`"Continue"`) without a TODO, and so is a plain text (`"Login"`), which Maestro compares as a whole and ProbeScript as a substring.

## CI equivalents

| Task | Maestro side | FlutterProbe |
|---|---|---|
| Run a folder | `maestro test .maestro/` | `probe test tests/` |
| One report format for CI | JUnit output (`--format junit`, `--test-suite-name`) | `probe test tests/ --format junit -o reports/results.xml` (also `--format json`; `--test-suite-name "Nightly"` gives one suite of that name, as Maestro's flag does) |
| An HTML report | `--format html` / `html-detailed` | `probe test tests/ --format html -o report.html` or `--format html-detailed` (one self-contained file, screenshots of failed tests embedded; the detailed page lists every step). The JSON report has a per-step list, the counterpart of Maestro's `commands.json` |
| Choose files | `flows` globs in `config.yaml` (`*` top folder only, `**` recursive, `!` excludes; at least one positive glob) | `tests.include` in probe.yaml, same globs relative to the folder you run; default is every file, recursively. Written by `probe migrate maestro` |
| Run in a fixed order | `executionOrder` with `flowsOrder` and `continueOnFailure` (default `true`) | `tests.execution_order` and `tests.continue_on_failure` in probe.yaml; the other files run after the listed ones. Not kept with `--shard` / `--parallel` |
| Output folder | `--test-output-dir`, or `testOutputDir` in `config.yaml`; the flag wins | `--test-output-dir`, or `reports_folder` in probe.yaml; the flag wins. The `-o` report file is separate |
| Tags | `--include-tags` / `--exclude-tags`, `includeTags` / `excludeTags` in `config.yaml` | `--include-tags smoke` (`--tag` is the same), `--exclude-tags slow`; comma = OR, repeatable, include first then exclude, as Maestro does; `defaults.include_tags` / `defaults.exclude_tags` in `probe.yaml`, and a flag overrides the file. Case and a leading `@` are ignored |
| Waiting for slow screens | built in | `--implicit-wait 7s` |
| Retry a flaky test | a retry command in the flow | `--retry-failed 2` re-runs a failing test, the pass is reported with its attempt count |
| Split a suite over jobs | sharding options of the CLI | `--shard 2/4` (the same file always lands in the same shard) |
| Several devices on one runner | one run per device | `--parallel` or `--devices <serials>` |
| Split a suite over N devices | `--shard-split N` | `--shard-split N`: each test file goes to one of N running devices (by file, not by test; 6 files over 2 devices are 3 and 3). Name the devices with `--device a,b` as in Maestro, or `--devices a,b` |
| Run the whole suite on N devices | `--shard-all N` | `--shard-all N`: every file on every device; each result carries a `shard` number and JUnit classnames get `-shardN` |
| Shard and device in a flow | `${MAESTRO_SHARD_ID}`, `${MAESTRO_SHARD_INDEX}`, `${MAESTRO_DEVICE_UDID}` | `${PROBE_SHARD_INDEX}` (1..N, unset when not sharded: `${PROBE_SHARD_INDEX:-1}`), `${PROBE_SHARD_COUNT}`, `${PROBE_DEVICE_ID}`. `probe migrate maestro` rewrites the three; `MAESTRO_SHARD_INDEX` counts from 0 in Maestro, so the converted value is one higher (a warning says so) |
| Secrets and values | `-e NAME=value` | `probe test -e NAME=value`, or export `NAME`, or `environment:` in probe.yaml; use `${NAME}` or `${NAME:-default}` in a step |

The app needs a build with the agent in the CI job before `probe test` starts; the [GitHub Actions](/ci-cd/github-actions/) page has complete iOS and Android workflows and a ready-made composite action, and [Codemagic](/ci-cd/codemagic/) is covered too. Pin the CLI with `probe_version` in `probe.yaml` so a runner on another release fails before it touches a device. If you ran on Maestro Cloud, see [Switching from Maestro Cloud](/comparisons/switching-from-maestro-cloud/) for hosted runs, pull request checks and devices.

## A migration order that works

1. Run `probe migrate maestro` on the whole folder and read the summary.
2. Add the agent to a build of the app and run one converted flow with `--implicit-wait 7s`.
3. Fix the TODO lines of that flow, starting with ids and `copyTextFrom`.
4. Convert the rest, fix by category, and keep the Maestro flows until the converted suite is green in CI.

When something differs from what this page says, open a [GitHub issue](https://github.com/AlphaWaveSystems/flutter-probe/issues) with the flow; the converter is tested against a corpus of real flows, and each report makes it better.
