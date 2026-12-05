# Widget compatibility matrix

How FlutterProbe works with each widget family. **A cell stays "not assessed" until a test covers it**; it is changed only in the same pull request as the test.
`catalog.json` lists every widget; the families below are how they are grouped for testing. A widget FlutterProbe cannot work with is listed in the
"Unsupported" section, never left out.

Cells: *find* (select by text, id or type), *tap*, *type* (enter text), *scroll* (bring into view), *read* (its text or value), *fixture* (a screen in
`native-test-apps/flutter`), *device test* (a ProbeScript or Go test that ran on a device).

| Family | Examples | find | tap | type | scroll | read | fixture | device test |
|---|---|---|---|---|---|---|---|---|
| Text and display | `Text`, `RichText`, `Icon`, `Image`, `CircleAvatar`, `FlutterLogo` | see below | see below (`FlutterLogo` only) | n/a | see below (scroll) | see below | `display` screen | `probe-tests/widgets/display.probe` |
| Buttons | `ElevatedButton`, `TextButton`, `IconButton`, `CupertinoButton` | see below | see below | n/a | see below (scroll) | see below | `buttons` screen | `probe-tests/widgets/buttons.probe` |
| Text input | `TextField`, `TextFormField`, `CupertinoTextField` | see below | see below | see below | see below (scroll) | see below | `textinput` screen | `probe-tests/widgets/textinput.probe` |
| Selection controls | `Checkbox`, `Switch`, `Radio`, `Slider`, `CupertinoSwitch` | see below | see below | n/a | see below (scroll) | see below | `selection` screen | `probe-tests/widgets/selection.probe` |
| Pickers and menus | `DropdownButton`, `PopupMenuButton`, `DatePickerDialog`, `CupertinoPicker` | see below (`DropdownButton`, `PopupMenuButton`; `DatePickerDialog`, `CupertinoPicker` not assessed) | see below | not assessed | not assessed | see below | `pickers` screen | `probe-tests/widgets/pickers.probe` |
| Lists and scrolling | `ListView`, `GridView`, `SingleChildScrollView`, `Scrollbar`, `PageView` | see below (`PageView` not assessed) | see below | n/a | see below | see below | `lists` screen | `probe-tests/widgets/lists.probe` |
| Dialogs and sheets | `AlertDialog`, `BottomSheet`, `SnackBar`, `CupertinoAlertDialog` | see below | see below | n/a | n/a | see below | `dialogs` screen | `probe-tests/widgets/dialogs.probe` |
| Navigation | `AppBar`, `NavigationBar`, `TabBar`, `Drawer`, `Navigator` | see below (`AppBar`, `Navigator` only) | see below | n/a | see below (scroll) | see below | `navigation` screen | `probe-tests/widgets/navigation.probe` |
| Layout and containers | `Container`, `Row`, `Column`, `Stack`, `Card`, `Opacity`, `Visibility`, `Offstage`, `IgnorePointer`, `AbsorbPointer` | see below (`Opacity`, `Visibility`, `Offstage`, `IgnorePointer`, `AbsorbPointer`, a covered `Stack` child; the others not assessed) | see below | n/a | not assessed | see below | `layout` screen | `probe-tests/widgets/layout.probe` |
| On-screen keyboard (cover) | the soft keyboard over `ElevatedButton`, `GestureDetector`, `TextField` | n/a | see below (`tap`, `long press`, `double tap`) | see below (`type ... into`) | see below | n/a | `keyboard` and `keyboardscroll` screens | `probe-tests/widgets/keyboard.probe`, `keyboardscroll.probe` |
| Gestures | `GestureDetector`, `Dismissible`, `Draggable`, `InkWell` | see below (`GestureDetector`, `InkWell`; `Dismissible`, `Draggable` not assessed) | see below | n/a | not assessed | see below | `gestures` screen | `probe-tests/widgets/gestures.probe` |
| WebView content | an embedded web page (`webview_flutter`) | see below | see below | see below | not assessed | see below | `native-test-apps/flutter-webview` | `native-test-apps/flutter-webview/probe-tests/webview.probe` |
| Backend responses (recorded `dart:io` exchanges; no widget) | `see response ... status`, `contains`, `json` (`equals`, `exists`, `is [not] number|string|boolean|array|object|null`), `matches contract` | n/a (matched by method and path pattern) | n/a | n/a | n/a | pass for `matches contract`: status, content type and JSON body against `contracts.openapi`; a body cut at 64 KiB, a failed request and an undeclared url report "not checked" and fail | `internal/runner/contract_steps_test.go`, `internal/runner/json_type_steps_test.go` (recorded exchanges, no screen) | not assessed |

## Assessed widgets

A cell says **pass** only where a step of the named test asserts it, **fail** where a step that should pass does not, and **not assessed** otherwise. A "read" that
the test does through a text that mirrors the widget (`Terms: on`) is a read of the mirror, not of the widget, and is said so.

How a result was obtained is under the tables. What the tests do **not** show is as much a part of the result as what they show.

### Selection controls (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=selection`, `probe-tests/widgets/selection.probe`)

| Widget (fixture id) | find (text, `#id`) | tap | read | Result |
|---|---|---|---|---|
| `Checkbox` in a `CheckboxListTile` (`wf_checkbox`) | pass (text) | pass (`toggle`) | pass (`see ... is checked`, on and off) | pass |
| `Switch` in a `SwitchListTile` (`wf_switch`) | pass (text) | pass (`toggle`) | pass (`see ... is checked`) | pass |
| `Radio` in a `RadioListTile` under a `RadioGroup` (`wf_radio_small`, `_medium`, `_large`) | pass (text) | pass (`tap`; the group's state text changes) | pass with the fixed agent (`see ... is checked` on the chosen radio, `don't see ... is checked` on the others); **fail** with an agent from before the fix (finding, below) | pass (needs `probe_agent` with the fix) |
| `Slider` (`wf_slider`) | pass (`#id`) | pass (`swipe right on` moves the value) | not assessed (the value is read through its mirror text) | partly |
| `CupertinoSwitch` (`wf_cupertino_switch`) | pass (`#id`) | pass (`toggle`) | not assessed (mirror text only; `is checked` was not tried) | partly |

**Finding, fixed: a radio under `RadioGroup` was never "checked" to the agent.** Since the `RadioGroup` API the group value is kept by the `RadioGroup`, not by each `Radio`; the agent
decided `is checked` for a radio by comparing the radio's `value` with its own `groupValue` (`probe_agent/lib/src/executor.dart`), so it answered "not checked" for a radio that was on. The tap itself worked
(the fixture's state text moves to `Size: medium`). Reproduced on a build by 3.50.0 and on a build by 3.44.8; the agent's own unit test used the older `groupValue:` form of `Radio`, which is why it did not show. The agent now reads
the radio's own group value when it has one and otherwise the nearest `RadioGroup` above it (`Radio`, `RadioListTile`, `CupertinoRadio`). The row above is the result with the fixed agent on a build by each Flutter version
(`selection.probe`, 5 of 5 on the emulator `ProbeWebViewSpike`); an app that still runs an agent from before the fix keeps the old answer until it takes a `probe_agent` release with the fix.

- **`is checked` on a wrapper holding several checkables answers from the first in tree order** (issue #865): a `Row` with a checked and an unchecked `Checkbox` reads as the first. Put the id on the control to check.

### Text input (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=textinput`, `probe-tests/widgets/textinput.probe`)

| Widget (fixture id) | find (`#id`) | type | clear | read | Result |
|---|---|---|---|---|---|
| `TextField` (`wf_textfield`) | pass | pass | pass via the mirror (`Plain: (empty)` after `clear`; the field's own text was not read) and by `see #wf_textfield is empty` | `see #wf_textfield is filled` / `is empty`: pass (before typing, after typing, after `clear`, a field of spaces is filled); the text itself: not assessed (read through a mirror text) | partly |
| `TextFormField` with a validator (`wf_formfield`, `wf_validate`) | pass | pass | not assessed | `is empty` / `is filled`: pass; otherwise mirror only (the test asserts `Form error: Required` and `Form error: none`, the mirror of the validator's result; the error text the field itself shows is not asserted) | partly |
| `TextField` with `obscureText` (`wf_password`) | pass | pass (the mirror shows 6 characters) | pass by `see #wf_password is empty` (and `Password length: 0`) | the value is not readable by design: `don't see "secret"` and `don't see "sec"` pass (see below); `see #wf_password is filled` / `is empty` pass without reading it (see below) | pass for what is asserted |
| `TextField` with `maxLines: 3` (`wf_multiline`) | pass | pass for one line; **a line break was not typed** | not assessed | `is empty` / `is filled`: pass; otherwise not assessed | partly |
| `CupertinoTextField` (`wf_cupertino_field`) | pass | pass | not assessed | `is empty` / `is filled`: pass; otherwise not assessed (mirror text only) | partly |
| `TextField` (`wf_target_field`) and the generated id (`wf_generated_id`, a `Text` that shows `ORD-` and 5 digits taken from the launch time) | pass | pass; `type "<clipboard>"` and `type "<orderId>"` put the id read from the screen into the field | `erase 3 characters` (of `abcdefgh`, leaving `abcde`), `erase 100 characters` (emptying it) and `erase characters` (the default 50 of a 70-character text, leaving 20) pass on an Android emulator; the step presses `backspace` N times, so it needs the `press_key` capability | `store text of #wf_generated_id as orderId` and `copy text of #wf_generated_id to clipboard` pass (the clipboard text equals the stored text); the field is read through its mirror `Target: ...` | pass (Android emulator, FP-250) |

**The value of an obscured field is never searchable (agent rule).** The agent used to match a text selector against an obscured field's value, so `see "<typed text>"` (or a prefix of it), `wait until ... appears`, `tap` and `selector_bounds` by that text found the field: a test could learn the value one prefix at a time. Its responses never carried the value (`dump_tree`, `visible_summary`, `hit_test`, the failure messages: measured, none did). The value is now never a match target; the field is still found by its id, key, label or hint. The test asserts it (`don't see "secret"`, `don't see "sec"`): with an agent from before the rule it fails at `don't see "secret"`. To assert on such a field, assert what the screen shows about it: a `Text` with its length (`see "Password length: 6"`, as `wf_password` does), the field by its id (`see #wf_password`), or what the app does after the value is accepted; `see #pw is filled` and `is empty` are planned. A suite that taps "show password" and then asserts the value now fails, because a field seen obscured stays secret once the app shows it. Limits: a field that was never seen obscured is ordinary text, two fields that share a key share the state, a `Text` that mirrors the value is just text, and the value is still readable through `run_dart`, screenshots and the app's own logs, which this rule does not cover. The `probe.visible_summary` answer follows the same rule in its new keys: `editable_texts` lists the value of every visible field that is not obscured (even when a `Text` with the same text is already in `texts`) and never an obscured one (`probe_agent/test/visible_summary_full_test.dart`).

**`see #id is filled` / `see #id is empty` say whether a text field holds a character, and nothing about the text (agent rule, capability `see_filled`).** The agent asks only whether the length is above zero: the value is in no answer, error or hint (a test of the agent sends a password field a sentinel value and checks every message it sends), a password field is answered like any other, and spaces are characters. It looks at the named widget and below it, never at an ancestor or a sibling, so a label that sits next to a field is not mistaken for it: `see "Plain: (empty)" is filled` fails with "is not a text field", and so does `don't see "Plain: (empty)" is empty` (a negated check on a widget that is not a field refuses instead of passing silently); a container with several fields is refused ("holds 2 text fields"). The words are not reserved. The two checks cannot be combined with `matching` or `contains` (the parser refuses it). The CLI sends them only to an agent that reports `see_filled`: an agent built from the release before (probe_agent 0.27.0) does not know the words and would pass them for any widget, so the CLI refuses the step before sending it ("see ... is filled / is empty needs a probe_agent that supports it ..."); a plain `see` and the other state words still reach such an agent.

### Buttons (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=buttons`, `probe-tests/widgets/buttons.probe`)

| Widget (fixture id) | find | tap | read (`is enabled` / `is disabled`) | Result |
|---|---|---|---|---|
| `ElevatedButton` (`wf_elevated`) | pass (text) | pass (`tap`; the state text `Elevated: N` counts) | pass (`is enabled`) | pass |
| `FilledButton` (`wf_filled`) | pass (text) | pass | not assessed | partly |
| `OutlinedButton` (`wf_outlined`) | pass (text) | pass | not assessed | partly |
| `TextButton` (`wf_text_button`) | pass (text) | pass | not assessed | partly |
| `CupertinoButton` (`wf_cupertino_button`) | pass (text) | pass | not assessed | partly |
| `ElevatedButton.icon` (`wf_with_icon`) | pass (the label's text) | pass | not assessed | partly |
| `IconButton` with a tooltip (`wf_icon_button`) | pass (`#id` and the tooltip text `Add item`; an icon glyph as a selector was not tried) | pass (both) | pass (found by its tooltip, it reads as the tooltip: `see "Add item" contains "Add"`, since the fix for issue #818; found by `#wf_icon_button` it still reads as `""`) | pass |
| `FloatingActionButton` with a tooltip (`wf_fab`) | pass (`#id` and the tooltip text `Compose`) | pass (both) | not assessed | pass |
| disabled `ElevatedButton` (`wf_disabled`) | pass (text) | **a tap raises no error** (the fixture's count stays 0, but it has no handler, so that is true by construction: it does not show that the tap did nothing) | pass (`is disabled`; `is enabled` fails) | pass, with the finding below |
| `ElevatedButton` with `onPressed` and `onLongPress` (`wf_long_press`) | pass (text) | pass (`tap` runs only the tap handler; `long press` runs only the long-press handler) | not assessed | pass |

**Findings.**
- **A tap on a disabled button is not an error.** The step passes. Whether the tap reached the button is not measured: the fixture's disabled button has no handler, so its count cannot go up and "stays 0" proves nothing about the tap. A test that wants to know a button is disabled must say `see "..." is disabled`; `tap` will not tell it.
- **A held press on a button with no long-press handler ends as a tap** (`long press "Press elevated"` makes `Elevated: 1`; measured on Flutter 3.44.8 and 3.50.0). This is Flutter's own behavior (the tap recogniser has no timeout), not a fault of the step; the suite pins it so a change in either shows up.
- **Tooltips are selectors**: an icon button or a floating action button, which show no text, are found by their tooltip text, the same way they are by `#id`.
- **`is enabled` / `is disabled` on a wrapper read the control it holds** (issue #860, agent change): with the id on a keyed `SizedBox`, a `KeyedSubtree` or a `Semantics(identifier:)` around a disabled button, `is enabled` used to pass. The agent now reads the target, then the controls it holds (the first on each branch), then its ancestors; held controls that agree give the answer, controls that disagree refuse ("holds 2 controls that disagree"). Measured in agent widget tests (the fixture puts its ids on the controls themselves, so its suites did not hit this). Only the controls the agent reads count: a disabled `Radio`, `CupertinoButton`, `Slider` or `DropdownButton` still passes `is enabled` (issue #864).
- **A button inside an `IgnorePointer` gets no tap, and the step says so** (issue #842, agent change): before, `tap` passed with no warning while nothing happened, so even `--fail-on-warning` passed. Now the step prints `tap target ... is inside an IgnorePointer, so it receives no taps` when the `IgnorePointer` cuts off a handler of the target's own (a button's own `InkWell`), and `--fail-on-warning` fails it. A passive label inside an `IgnorePointer` under a parent that takes the tap (a `ListTile` whose title is wrapped) gets the tap and no such message. Measured in agent widget tests and with the `layout` screen of the Layout family on both named devices. Not handled: a `GestureDetector` around an `IgnorePointer` around a passive text gets no tap and nothing warns (noted in issue #842).
- **A child of an `IndexedStack` that is not shown, and the items of a closed `DropdownButton`, are not on screen** (issue #900, agent change): `see` passed and `don't see` failed on them on Flutter 3.50.0, because only Flutter 3.44.8 wraps each hidden child in a `Visibility(visible: false)`, which was the one thing the agent recognised; in both versions `RenderIndexedStack` paints and hit-tests only the child at its `index`, and the hidden child stays mounted, laid out at its size and attached. The agent now reads the stack's index (a `null` index shows nothing; nested stacks count each level). Measured in agent widget tests (`probe_agent/test/indexed_stack_hidden_test.dart`) on Flutter 3.44.8 and 3.50.0, no device: before the change 9 of its 10 tests failed on 3.50.0 (the tenth is the ordinary-`Stack` control) and all passed on 3.44.8; after it all pass on both. The `Pickers and menus` row was "not assessed" when that change was made, because no fixture screen or device test covered `DropdownButton`; the pickers screen covers it since (see the Pickers and menus section). A bare `scroll down` (no selector) used to pick a long list on a page that is not shown when the shown page's list was too short to scroll (measured on Flutter 3.44.8 and 3.50.0: 3 of 4 tests in `indexed_stack_bare_scroll_test.dart` failed before the change, none after); it now skips the pages the stack does not show. An index that is negative is read as "shows nothing"; a raw `RenderIndexedStack` with index -1 paints its first child, but `IndexedStack` asserts the index is null or in range in debug builds of both versions, so only a release build can reach it, and it was not run. Left on a bare child walk on purpose: the recorder tracks every mounted text field, hidden pages included, so a password field on a page that is not shown is still masked; the element dump, the screenshot boundary and the walks that start below an element already found do not read the stack's index, and were not measured with a hidden page. Not measured: an app with tab pages in an `IndexedStack`, `tap` on a device (an `IndexedStack` row in this matrix waits for a device run), other widgets that hide children without an `Offstage` or `Visibility` widget.

Not covered by the screen: `ButtonBar` (deprecated in the catalog), `ToggleButtons` and `SegmentedButton` (selection), `PopupMenuButton` and `DropdownButton` (pickers and menus), a button inside a dialog or a list, a double tap, a button that scrolls into view, and a button under an overlay. The 8 variants of the suite that must fail
(`probe-tests/negative/buttons.probe.expect-fail`) were run: all 8 fail with the message that says why (a count one too many, `is disabled` on an enabled button and `is enabled` on a disabled one, the disabled button's counter expected above 0, a held press taken for no tap, a label that is not on the screen, a tap taken for a long press, one button's tooltip finding another).

### Navigation (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=navigation`, `probe-tests/widgets/navigation.probe`)

Measured on Flutter 3.44.8, on `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5), 4 of 4 three times on each; the 5 variants that must fail (`probe-tests/negative/navigation.probe.expect-fail`) failed, 5 of 5 on each, each with the message its comment states.

| Widget or behavior (fixture id) | find | tap | read | Result |
|---|---|---|---|---|
| `AppBar` title (`Inbox`) | pass (`see "Inbox"`) | n/a | pass (its text) | pass |
| `AppBar` action: an `IconButton` with the tooltip `Search` (`wf_search`) | pass (the tooltip text and `#wf_search`) | pass (both; the state text `Queries: N` counts) | n/a | pass |
| `Navigator.push` of a `MaterialPageRoute` (`wf_open_message`, the route titled `Message`) | pass (`see "Message"`, `see "From: Ada"` after `wait until ... appears`) | pass (`tap "Open message"`) | pass | pass |
| the route under an opaque route | **not matched** (the same test first sees `"Inbox"` and `"Queries: 0"`, then, while the message route is on top, `don't see "Inbox"`, `"Queries: 0"`, `"Open message"` all pass; `see "Inbox"` fails) | n/a | n/a | pass: the agent's route rule (PT-03) holds on a device |
| `go back` (the agent calls `Navigator.pop()` on the app's navigator; not a system back key) | pass (the first route is seen again) | n/a | n/a | pass, with the finding below |

**Findings.**
- **The route under an opaque route is not matched, on a device.** The agent's rule (`_isVisible` and `_routeOnScreen` in `probe_agent/lib/src/finder.dart`, unit test "ProbeFinder route-awareness (PT-03)") holds on both devices: while the message route is on top, the first route's title, texts and button are not found, and `see "Inbox"` fails.
- **During a pop, the leaving route is still matched.** Right after `go back`, `wait until "Inbox" appears` passes at once while the message route is still on screen in Material's page transition, and `don't see "From: Ada"` then finds it. Measured on both devices with those steps alone, 5 runs each: `Compat-Pixel-API35` 4 of 5 runs, `Compat-iPhone` 5 of 5. A test that checks a pop waits for the leaving route to go: `wait until "From: Ada" disappears`.

Not covered by the screen: `NavigationBar`, `TabBar`, `Drawer`, a route that is not opaque (a dialog, a popup menu, a bottom sheet: the page under it stays matched by design; item 8 of `NEXT.md`), named routes and `go_router`, the Android system back key and the iOS edge swipe (`go back` pops in the app, it does not press either), a nested `Navigator`, and Cupertino routes (item 10 of `NEXT.md`). Flutter 3.50.0 was not run for this family.
### Text and display: text (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=display`, `probe-tests/widgets/display.probe`)

Measured on Flutter 3.44.8, on `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5): with the wait below, 5 of 5 tests in 10 of 10 runs on Android and in 5 of 5 runs on iOS (iOS also passed 3 of 3 before the wait was added); the 9 variants that must fail (`probe-tests/negative/display.probe.expect-fail`) failed, 9 of 9 on each, each with the message its comment states.

| Widget (fixture id) | find | read | Result |
|---|---|---|---|
| `Text` (`wf_text`, `Order total: 42.00`) | pass (the whole text, a part of it, `#wf_text`) | pass (`see "Order total" contains "42.00"`; a value the text does not hold fails with the text it has) | pass |
| `Text.rich` of two spans, `Hello ` and a bold `world` (`wf_rich`) | pass (`"Hello world"`: the spans are matched as one text; `"Hello"` and `"world"` as parts of it; `#wf_rich`) | pass (`see "Hello world" contains "world"`; the text read is the whole `Hello world`, as a failing `contains "earth"` shows) | pass |
| `RichText` of two spans, `Painted ` and `rich text` (`wf_richtext`) | pass (`"Painted rich text"`, `"rich text"`, `#wf_richtext`) | pass (`see "Painted rich text" contains "rich text"`; `contains "plain text"` fails) | pass |
| `Text` with `maxLines: 1` and `TextOverflow.ellipsis`, chosen longer than the screen is wide (an inference from its length; the agent does not report the painted width) (`wf_ellipsis`) | **the whole string is matched, the part that is not painted included** (`see "...United States of America"` passes; the painted, cut form with `…` does not); `#wf_ellipsis` | pass (`see "Shipping address" contains "United States of America"`: the text read is the whole string; `contains "Canada"` fails) | pass, with the finding below |

**Findings.**
- **A text selector matches the text the app gave the widget, not what is painted.** A `Text` cut with an ellipsis is found by its whole string, including the part a user cannot see, and not by the cut form shown on screen. A test that must show that a text is fully visible cannot rely on `see`.
- **A text selector matches the whole text or any part of it, exactly:** case counts (`"hello world"` fails) and spaces count (`"Hello  world"` fails); the spans of a `Text.rich` or a `RichText` are matched as one text, joined as written.
- **Right after `restart the app`, the screen can still be being built** (issue #793): on `Compat-Pixel-API35`, without a wait 3 of 10 runs failed, with a wait for the first item 1 of 10, and with a wait for the screen's last widget 10 of 10 passed. The suite waits for the last widget after the restart.

Not covered by the screen: `SelectableText`, `DefaultTextStyle` and `Text` inside other widgets (buttons are their own family), text scale and `textScaler`, right-to-left and other scripts, a `Text` with `semanticsLabel`, soft wrapping without `maxLines`. Flutter 3.50.0 was not run for this family.

### Text and display: widgets without text (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=display`, `probe-tests/widgets/display.probe`)

Measured on Flutter 3.44.8 with the agent from main at `edb0fce` (it waits for a laid-out view, issue #793), on `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5): the suite (8 tests, the text tests above included) passed 3 of 3 runs on each device, and the 12 variants that must fail (`probe-tests/negative/display.probe.expect-fail`) failed on both, each with the message in its comment. An exploratory run of 16 single steps gave the same result on both devices. No text on the screen holds "Favorite", "Logo" or "AB" (the logo's state text is `Taps: N`), so each match below comes from the widget itself. With the fix for issue #818 the suite has 9 tests (the labels are read) and 13 variants that must fail.

| Widget (fixture id) | find | tap | read | Result |
|---|---|---|---|---|
| `Icon(Icons.favorite, semanticLabel: "Favorite")` (`wf_icon`) | pass (`#wf_icon`; the semantic label `"Favorite"`; `"Favourite"` fails) | not assessed (`tap "Favorite"` completes, but the icon has no handler to show it arrived) | pass (`see "Favorite" contains "Favorite"`; the label is its text, since the fix for issue #818; it read as `""` before) | partly |
| `Image.memory` with `semanticLabel: "Logo"` (`wf_image`; an inline PNG, so the fixture needs no asset) | pass (`#wf_image`; the semantic label `"Logo"`) | not assessed | pass (`see "Logo" contains "Logo"`; `contains "Banner"` fails with the label; it read as `""` before the fix for issue #818) | partly |
| `CircleAvatar` with the child `Text("AB")` (`wf_avatar`) | pass (`#wf_avatar`; `"AB"`, its `Text`) | not assessed | pass (`see "AB" contains "AB"`) | pass |
| `FlutterLogo` inside a `GestureDetector` that counts taps (`wf_logo` on the logo) | pass (`#wf_logo`) | pass (`tap #wf_logo` makes `Taps: 1`: the tap lands on the logo's center and reaches the detector around it) | n/a | pass |

**Findings.**
- **A semantic label is a text selector.** When no visible text matches, the agent falls back to a `Semantics` label (an `Icon` and an `Image` put their `semanticLabel` in one) or a `Tooltip` message, so an icon or an image with a label is found by it, as an icon button is by its tooltip. The label is matched exactly, like a text (`"Favourite"` fails).
- **A widget found by its semantic label or tooltip reads as that label** (issue #818, fixed). Before the fix the agent's text read (`_textOf` in `probe_agent/lib/src/executor.dart`) knew only `Text`, `RichText` and text fields, while the match is the `Semantics` or `Tooltip` element, so `see "Logo" contains "Logo"` failed with `contains "", not "Logo"`; measured the same for the icon button found by its tooltip (`see "Add item" contains "Add"` read `""` on `Compat-Pixel-API35`). With the fix all three read their label, on both devices. Still `""`: a widget found by `#id` whose only text is a label or tooltip (`see #wf_icon_button contains "Add"`), since the id match is the button, not its `Tooltip`. The label is read only for a widget with no text field below it: a labelled wrapper around a text field reads as the field's text, and around an obscured field as nothing.
- **A tap by id on a widget with no handler of its own reaches a detector around it**: the tap is delivered at the widget's center, and the hit test finds the `GestureDetector` above.

Not covered by the screen: `Image.network` and `Image.asset` (loading, an error image), an `Icon` with no label (found by `#id` only; an icon glyph as a selector was not tried), `ImageIcon`, `Ink.image`, `CircleAvatar` with a `backgroundImage` and no child, and `ExcludeSemantics` or `Semantics(excludeSemantics:)` around a labelled widget. Flutter 3.50.0 was not run for this part.

### Lists and scrolling (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=lists`, `probe-tests/widgets/lists.probe`)

Measured on Flutter 3.44.8 with the agent from main (it waits for a laid-out view, issue #793, and counts a `Text` once, issue #800), on `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5): the suite (13 tests) passed 3 of 3 runs on `Compat-iPhone`; on `Compat-Pixel-API35`, 3 of the 4 runs whose output was kept passed 13 of 13 and the 4th failed one test at `restart the app` with `agent not reachable within 30s` before the test ran (issue #823); three earlier runs whose output was not captured are not counted. The 10 variants that must fail failed on both devices, each with the message in its comment. Some runs before this one failed a test at `restart the app` with `agent not reachable within <token_read_timeout>` (issue #823: about 1 restart in 25 overall, on builds by both Flutter versions, cause unknown, load not measured); in one such run on `Compat-Pixel-API35` I observed a load average of about 49 at the end of the run, an observation, not a measured cause.

| Widget (fixture id) | find | tap | scroll | read | Result |
|---|---|---|---|---|---|
| `ListView.builder`, 200 rows (`wf_list`, rows `wf_row_N`) | pass (text; a row that is not built is absent) | pass (`tap "Row 150"` after a scroll; `tap` alone on an unbuilt row fails with "Widget not found") | pass (`scroll down until "Row 150" appears`, then `scroll up until "Row 0" appears`) | pass (state text `Tapped row: N`) | pass |
| `GridView.count`, 60 cells (`wf_grid`, cells `wf_cell_N`) | pass (an unbuilt cell is absent) | pass | pass (`Cell 55`, and back to `Cell 0`) | pass (`Tapped cell: N`) | pass |
| `CustomScrollView` with a `SliverList`, 200 items (`wf_sliver`, items `wf_item_N`) | pass (an unbuilt item is absent) | pass | pass (`Item 150`, and back to the header) | pass (`Tapped item: N`) | pass |
| `SingleChildScrollView`, 40 lines and a button (`wf_scrollview`, `wf_bottom`) | pass (the button) | pass (`tap "Bottom button"` scrolls it into view by itself: every child is built) | pass (`scroll down until "Bottom button" appears`) | pass (`Tapped bottom: yes`) | pass (`see` does not find a line below the fold, though it is built) |
| `Card` holding a `ListTile` with a title, a subtitle and a trailing icon (`wf_alice`, `wf_bob`) | pass (title and subtitle text) | pass (`tap` by the title; `long press #wf_alice`; `tap "Away" below "Bob"`) | n/a | pass (`Tapped: N`, `Long press: N`) | pass, with the findings below |
| `CupertinoListTile` in a `CupertinoListSection` (`wf_carol`) | pass (title and subtitle text) | pass | n/a | pass | pass |
| `Scrollbar` (thumb always shown) around a `ListView.builder` of 100 rows, one `ScrollController` for both (`wf_scrollbar`, rows `wf_bar_row_N`) | transparent: rows are found as in a list without one (an unbuilt row is absent) | transparent (`tap "Bar row 90"` after a scroll) | transparent: `scroll` moves the list's `ScrollPosition` directly (`jumpTo` on the `Scrollable`), so the `Scrollbar` takes no part; the same steps pass with no `Scrollbar` or with its thumb hidden | transparent (`Tapped bar row: N`) | transparent, not a test of a `Scrollbar` behaviour: removing the `Scrollbar` from the page fails no test. Its thumb is not a selector target, so dragging or tapping it cannot be assessed |

**Findings.**
- **A lazy list, grid or sliver list builds the rows near the top only, and `see` does not find the others.** `see "Row 150"` fails before a scroll, and so does `tap "Row 150"` ("Widget not found", with the texts that are on screen). `scroll down until "Row 150" appears` builds it and the next `tap` works; `scroll up until "Row 0" appears` comes back. The same holds for the grid and the sliver list.
- **`scroll down until` a target that does not exist ends with a failure, it does not run on:** `scroll down until text("Row 999"): not found after scrolling` and the texts that are on screen, after about 3 seconds on a 200-row list.
- **A `SingleChildScrollView` builds every child, so `tap "Bottom button"` finds and scrolls to a button far below with no scroll step.** `scroll down until "Bottom button" appears` also works. `see` is stricter than `tap`: `see "Line 39"` and `see "Bottom button"` fail before a scroll, because a widget that is built but below the fold is not on screen.
- **A text selector takes the first widget whose text contains it, so a name that is also in a state text selects the state text.** After `tap "Alice"` the screen shows `Tapped: Alice`, and `long press "Alice"` lands on that text and not on the tile (`Long press: none`). The tile has to be named by id (`long press #wf_alice`), or the state text must not contain the name. The suite pins both.
- **A tile's title is not a container of its tile.** `see "Online" in "Alice"` fails (`positional("Online")` not found): `in "Alice"` looks inside the `Alice` text. `"Online" below "Alice"` works and so does `tap "Online" below "Alice"`; `see "Online" above "Alice"` fails, as it should. `in #wf_alice` is not accepted: the line is read as a call of a recipe named `#wf_alice`.
- **`see exactly 1 "Row 0"` failed with "found 2"** with `probe_agent` 0.27.0: `see exactly` reported 2 for a single visible `Text` (a row title, a state text, a button label: measured on all three) on Flutter 3.44.8 and 3.50.0, and `see exactly 2 "Row 0"` passed. The cause was the agent counting a `Text` and the `RichText` it builds (issue #800). It is fixed in the agent of main (#806): `see exactly 1` of a single `Text` passes and `see exactly 2` fails with "found 1", on builds by both Flutter versions (the fixture uses the agent of the repository). The suite has the passing case, and the negative variant N9 asserts the wrong count 2.

Not covered by the screen: `PageView` (a swipe), dragging a `Scrollbar` thumb, a horizontal list, two scrollables on one screen (which one `scroll` moves), `ListView.separated`, pull to refresh, a list inside a dialog or a sheet, a list under an open keyboard, and scroll by an amount. The 10 variants of the suite that must fail
(`probe-tests/negative/lists.probe.expect-fail`) were run: all 10 fail at their own step with the message in their comment (a far row seen or tapped before a scroll, a scroll to a row that does not exist, a wrong tapped row, a far grid cell, a subtitle above its title, a subtitle `in` its title, a long press by a name that the state text also holds, `see exactly 2` of a single `Text`, and a far row of the `Scrollbar` list seen before a scroll).

### Dialogs and sheets (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=dialogs`, `probe-tests/widgets/dialogs.probe`)

Also measured on two named devices, with Flutter 3.44.8 and the agent from main: `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5). The suite (12 tests) passed 3 of 3 runs on each device, and the 9 variants that must fail failed on both, each with the message in its comment, so the findings below hold on iOS too. No run had a restart failure (issue #823). The earlier runs below were on one emulator of another session, Android only.

| Widget (fixture id) | find | tap | close | read | Result |
|---|---|---|---|---|---|
| `AlertDialog` "Delete item?" with the actions "Cancel" and "Delete" (`wf_open_dialog`, `wf_dialog_cancel`, `wf_dialog_delete`) | pass (title and text; `wait until "Delete item?" appears`) | pass (`tap "Cancel"`; `tap #wf_dialog_delete`); `tap "Delete"` taps the title, see below | pass (an action; `go back`) | pass (`Dialog: cancelled\|deleted\|none`) | pass, with the findings below |
| `CupertinoAlertDialog` "Discard changes?" (`wf_open_cupertino`, `wf_cupertino_keep`, `wf_cupertino_discard`) | pass (title and text) | pass (by id) | pass | pass (`Cupertino dialog: kept\|discarded`) | pass |
| `CupertinoActionSheet` "Share" with "Copy link", "Send" and the cancel button "Cancel" (`wf_open_sheet`) | pass | pass (`tap "Copy link"`, `tap "Cancel"` by text) | pass | pass (`Sheet: copy\|cancelled`) | pass |
| `AlertDialog` with a tall body on the Cover page (`wf_open_cover`, `wf_open_tall`, `wf_tall_close`, a "Page button" and a "Top button") | pass | pass (`tap "Close"`; a button under the dialog body; a button outside it) | pass (the action; a tap on the barrier) | pass (`Cover dialog: closed\|none`, `Page taps`, `Top taps`) | pass, with the findings below |
| modal bottom sheet with two `ListTile`s (`wf_open_bottom`) | pass | pass (`tap "Option two"`) | pass (an option; `go back` without a choice) | pass (`Bottom sheet: two\|none`) | pass |
| `SnackBar` "Saved" with the action "Undo" (`wf_save`) | pass after `wait until "Saved" appears` | pass (`tap "Undo"`) | pass (it goes away by itself after 4 seconds, and `Undo` removes it) | pass (`Snack: saved\|undone`) | pass |

**Findings.**
- **A dialog, a sheet or a snack bar is still in the widget tree while it animates away, so a `don't see` right after the tap that closes it fails** ("Expected NOT to see ... but found 2 element(s)"). `wait until "Delete item?" disappears` first, then `don't see`. The same holds for appearing: `see "Saved"` right after `tap "Save"` fails, `wait until "Saved" appears` first. The suite waits at every such step.
- **`go back` closes a dialog and a bottom sheet** (the state text reads `none`: no choice was made). Whether the dialog is already out of the tree when `go back` returns is an observation of mine on one device and not a rule: in my runs it was gone on 3.44.8 and still there on 3.50.0 (a `don't see` right after `go back` failed in 2 of 2 runs), and a reviewer's widget test on 3.44.8 found it still in the tree; `go back` only waits for animation controllers and pending frames, not for the route animation. The test waits.
- **The page under an open dialog is still matched** (`see "Dialog: none"` passes while the dialog is open), **and where a tap on one of its widgets lands depends on what covers the widget.** `tap` finds the widget either way. On the Cover page, whose geometry is fixed (a "Page button" at the centre of the page, a centred "Tall dialog" with a 240 dp non-interactive body, a "Top button" above the dialog):
  - A button that the dialog's **body** covers: the step passes with the agent's warning `tap target text("Page button") is covered by another widget ... the tap lands on whatever is on top and the screen did not change (topmost hit: ...)`, the tap lands on the dialog, the counter stays 0 and the dialog stays open (the later `tap "Close"` finds its button). The suite does not assert the warning (a `.probe` file has no step for one); `--fail-on-warning` would fail the step; a widget test asserts it (see below).
  - A button **outside** the body: the tap lands on the barrier and dismisses the dialog (`showDialog` default), the button's own handler does not run (`Top taps: 0`), and a following `tap "Close"` fails with "Widget not found".
  - **My first reading was wrong twice.** I first wrote "the barrier takes the tap" for a button that was in fact behind the dialog's body (the warning was in my output), and then put the button at a place in a list that gave a different answer on other screens (a reviewer found three of four screen geometries tapping the dialog's Cancel button instead). The Cover page is built so that the answer does not depend on the screen, and `native-test-apps/flutter/test/dialogs_cover_test.dart` (`flutter test` in that folder, no device) runs the agent's `tap` on four screens (1080x2400 at 2.625, 1080x2340 at 2.75, 1080x2400 at 2.8 and 1080x1920 at 2.625) and checks where each tap lands; a mutant that moves the button off the centre fails all 12 of its tests. It is run by hand, not by CI (CI runs the tests of `probe_agent` only), and the Cover page is built for a portrait screen of at least about 400x800 dp, the size of the four surfaces: on a 360x640 dp screen the Tall dialog does not open the way the suite expects, and in landscape the dialog covers the Top button. The suite itself was run on one device, the emulator below.
- **A text selector takes the first widget whose text contains it, so `tap "Delete"` taps the dialog's title "Delete item?" and not its button "Delete".** The dialog stays open (`Dialog: none`). The button has to be named by id (`tap #wf_dialog_delete`). `tap "Discard"` hit the title "Discard changes?" the same way, which is why the Cupertino actions have ids; `tap "Cancel"` and `tap "Copy link"` are not ambiguous and work by text.
- **A `SnackBar` that has an action stays on screen until it is dismissed, on the Flutter versions measured, unless it is built with `persist: false`.** The fixture sets it, so that "it goes away by itself" can be tested; without it, `wait until "Saved" disappears` timed out after 30 seconds. That is Flutter's own default, not the agent's.

Not covered by the screen: a physical iPhone and iOS versions other than 26.5 (the iOS run was one simulator), a dialog with `barrierDismissible: false`, a dialog with a text field, a scrolling dialog, `showDatePicker` and `showTimePicker`, a persistent bottom sheet, a floating or queued snack bar, `PopupMenuButton`, `Drawer`, and native system dialogs (see `tools/system-dialogs`). The 9 variants of the suite that must fail
(`probe-tests/negative/dialogs.probe.expect-fail`) were run: all 9 fail at their own step with the message in their comment (a snack bar and its action before `Save`, a dialog seen after Cancel, `tap "Delete"` taken for the button, a tap on a button that the dialog body covers counted, the wrong state, a sheet seen after an option, a state before its tap, the Cancel button after a tap on the barrier).

### Progress indicators (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=progress`, `probe-tests/widgets/progress.probe`)

Measured on Flutter 3.44.8 with the agent from main, on `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5): the suite (4 tests) passed 3 of 3 runs on each device, and the 3 variants that must fail (`probe-tests/negative/progress.probe.expect-fail`) failed on both, each with the message in its comment; no restart failure (issue #823). The screen is its own family (`progress`) rather than part of `display`, so the display suite and its wait after a restart stay as they are.

| Widget (fixture id) | Steps | Result |
|---|---|---|
| an indeterminate `CircularProgressIndicator` shown for 3 seconds after "Load", then "Loaded" (`wf_spinner`, `wf_loaded`) | `see #wf_spinner` while it runs, `wait until #wf_spinner disappears`, then `see "Loaded"`; or `wait until "Loaded" appears` | pass |
| an indeterminate `CircularProgressIndicator` that never goes away (`wf_forever`) | `tap`, `see` and `see #wf_linear` while it animates | pass: an animation that never ends does not stall the steps |
| the same, `wait until #wf_forever disappears within 5 seconds` | the variant N2 | fails with `Timed out waiting for "#wf_forever" to disappear` and the visible texts, after about 5 seconds |
| a `LinearProgressIndicator` with `value: 0.4` (`wf_linear`) | `see #wf_linear` | pass (found by id; its value is not read) |

**Findings.**
- **Waiting for a spinner works both ways:** for the spinner to disappear, or for the result to appear. `see "Loaded"` straight after the tap fails (N1), as it should.
- **An animation that never ends does not block the agent:** the steps after it answer at once. (The agent waits for the screen to settle after an action for at most 10 seconds and does not count an app's animations, `ProbeSync.waitForSettled`.)
- **A wait for something that never happens ends with a clear timeout** that names the target and lists what is on screen.

Not covered by the screen: reading a progress bar's value, `RefreshProgressIndicator` (the spinner of a pull to refresh; the screen has only `CircularProgressIndicator` and `LinearProgressIndicator`), `CupertinoActivityIndicator`, `RefreshIndicator` (pull to refresh), a spinner inside a button, a spinner on a route that is still being pushed. Flutter 3.50.0 was not run for this family.

### Scroll: a widget below the fold (five families; `native-test-apps/flutter`, the same builds and suites as above)

Each of the Text and display, Buttons, Text input, Selection controls and Navigation screens now ends with a space of one screen height plus 600 dp (`MediaQuery.sizeOf(context).height + 600`, more than the 250 dp of the list's cache extent whatever the screen) and then one widget of its family (ids `wf_bottom_text`, `wf_bottom_button`, `wf_bottom_field`, `wf_bottom_checkbox`, `wf_open_bottom_message`), and each suite has one test that scrolls to it and uses it. Measured on Flutter 3.44.8 and 3.50.0, on the emulator `ProbeWebViewSpike` (Android 15, API 35, 1080x2400 at 420 dpi, so about 411x914 dp), the agent from `main` at `42e0c67c` (with the refusal of #855).

| Family | Widget below the fold | Steps asserted | Result |
|---|---|---|---|
| Text and display | a `Text` | `don't see "Bottom text"`, `scroll down until "Bottom text" appears`, `see "Bottom text: end of the list"`, `scroll up until "Order total: 42.00" appears` | pass on both builds |
| Buttons | an `ElevatedButton` | `don't see "Bottom button"`, `scroll down until`, `see "Lower taps: 0"`, `tap`, `see "Lower taps: 1"`, `scroll up until "Press elevated" appears` | pass on both builds |
| Text input | a `TextField` | `don't see #wf_bottom_field`, `scroll down until #wf_bottom_field appears`, `see ... is empty`, `type`, `see "Lower field: end"`, `see ... is filled`, `scroll up until #wf_textfield appears` | pass on both builds |
| Selection controls | a `CheckboxListTile` | `don't see "Bottom terms"`, `scroll down until`, `see "Lower terms: off"`, `toggle`, `see "Lower terms: on"`, `see "Bottom terms" is checked`, `scroll up until "Accept terms" appears` | pass on both builds |
| Navigation | an `ElevatedButton` that pushes a route | `don't see "Open bottom message"`, `scroll down until`, `tap`, `wait until "From: Grace" appears`, `see "Bottom message"`, `go back`, `wait until "Open bottom message" appears` (the scroll position is kept), `scroll up until "Open message" appears` | pass on both builds |

- **A widget far below the fold is not in the tree until a scroll reaches it, in all five screens** (each screen is a `ListView` with a list of children, and a `ListView` builds the children near the viewport only): `see "Bottom text"` fails before the scroll, `tap "Bottom button"`, `toggle "Bottom terms"` and `type "x" into #wf_bottom_field` fail with "Widget not found" and the texts and ids that are on screen, and `scroll down until ... appears` is what makes each step work. It is the same behaviour the Lists family showed for a lazy list. A child a `ListView` has not built is absent, so how far below the fold a widget must be to be absent depends on the cache extent (the fixture's space is a screen height plus 600 dp, beyond it on any screen).
- **`scroll down until` and `scroll up until` take a text or an `#id` in all five families** (a text in four, an `#id` in Text input), and a step after the scroll acts on what is then on screen. Shown on Display only: a scroll to a target that does not exist ends with a failure (negative `N15`), and `scroll up until` does not reach a widget that is below (`N16`).
- The negative files (`probe-tests/negative/*.probe.expect-fail`, one new file for Selection controls) were run on both builds: Selection controls 0 passed, 2 failed; Text input 0 passed, 10 failed; Buttons 0 passed, 10 failed; Navigation 0 passed, 7 failed; Text and display 0 passed, 16 failed. Each new variant fails at its own step with the message in its comment.

Not covered: iOS, another screen size (the space follows the screen height, and a reviewer's widget test of that rule on other sizes passed, but only the 411x914 dp emulator was run), the plain `scroll down` and `scroll up` steps (with no `until`, direction or amount: only `scroll down until` and `scroll up until` were run), a horizontal scroll, two scrollables on one screen, a widget inside a nested scrollable, and WebView content (there is no WebView scroll step: its `scroll` cell stays "not assessed").

### Layout: widgets a person cannot see or cannot tap (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=layout`, `probe-tests/widgets/layout.probe`)

Measured on Flutter 3.44.8 with the agent from main, on `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5): the suite (6 tests) passed 3 of 3 runs on each device, and the 7 variants that must fail (`probe-tests/negative/layout.probe.expect-fail`) failed on both, each with the message in its comment; no run had a restart failure (issue #823). Each button counts its taps in the state line, so a test shows whether a tap arrived, not only that the step passed. The same results, and the warnings below, were first seen in a widget test of the agent.

| Widget (fixture id) | find (`see`) | tap | What a person sees and gets | Result |
|---|---|---|---|---|
| `Opacity(opacity: 0)` button (`wf_faded`) | **found** | **pressed** (`Faded: 1`) | nothing is shown; a tap on that spot presses it (Flutter hit-tests a transparent widget) | finding: `see` is true for a widget a person cannot see |
| `Visibility(visible: false)` text, kept in the tree (`maintainState`) or removed (`wf_kept`, `wf_gone`) | not found | `Widget not found` | nothing | pass |
| `Offstage` text (`wf_offstage`) | not found | `Widget not found` | nothing | pass |
| `IgnorePointer` button (`wf_ignored`) | found | **passes with no warning, nothing happens** (`Ignored: 0`) | the button is shown and does nothing | **bug, issue #842**: even `--fail-on-warning` passed. Fixed in #846: the tap warns `is inside an IgnorePointer, so it receives no taps` |
| `AbsorbPointer` button (`wf_absorbed`) | found | passes with the warning `is covered by another widget ... the screen did not change`; nothing happens (`Absorbed: 0`) | the button is shown and does nothing | pass (warned) |
| a button fully covered in a `Stack` by a `GestureDetector` (`wf_covered`, cover `wf_cover`) | found | lands on the cover (`Covered: 0`, `Cover: 1`), no warning, since the screen changed | the cover is shown and takes the tap | finding: `see` is true for a covered widget; the tap behaves as a person's would |

**Findings.**
- **`see` checks presence and layout, not what is painted.** It is true for a transparent (`Opacity(0)`) widget and for one fully covered by another, and false for `Visibility(visible: false)` and `Offstage` (the agent skips those subtrees, `_visitElement` in `probe_agent/lib/src/finder.dart`, and `_isVisible` checks them too). A test that must show a widget is actually visible cannot rely on `see` alone.
- **`tap` is a real pointer tap at the widget's center**, so it does what a person's tap there would: it presses a transparent button and lands on a cover. When the hit is unrelated to the target and the screen does not change, the agent warns (`_tap` and `_hitState` in `probe_agent/lib/src/executor.dart`).
- **`IgnorePointer` was the gap**: the hit stopped at the list's own scroll listener, an ancestor of the button, which `_hitState` took for a parent handling the tap, so there was no warning (issue #842, fixed in #846). The suite pins that the tap does nothing (`Ignored: 0`); with #846 the step also prints the warning, and `--fail-on-warning` fails it.

Not covered by the screen: `Opacity` between 0 and 1, `AnimatedOpacity`, `Visibility` with `maintainInteractivity`, `ExcludeSemantics`, `ModalBarrier`, a widget partly covered, `ClipRect` clipping a child away, and `Container`, `Row`, `Column` and `Card` as layout (nothing to assess beyond their children). Flutter 3.50.0 was not run for this family.

### Gestures: a text inside a gesture widget (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=gestures`, `probe-tests/widgets/gestures.probe`)

Measured on Flutter 3.44.8 with the agent from main, on `Compat-Pixel-API35` (Android 15, API 35) and `Compat-iPhone` (iPhone 17 Pro, iOS 26.5): the suite (7 tests) passed 3 of 3 runs on each device, and the 6 variants that must fail (`probe-tests/negative/gestures.probe.expect-fail`) failed on both, each with the message in its comment; no restart failure (issue #823). Each handler counts in the state line, so a test shows which handler got the gesture. An emulator and a simulator only: no physical device was used.

| Widget (fixture id) | Gesture | Result |
|---|---|---|
| `GestureDetector(onTap)` around a text (`wf_g_tap`) | `tap` by text and by `#id` | pass (`Tap: 1`) |
| `InkWell(onTap)` around a text (`wf_g_ink`) | `tap` by text and by `#id` | pass (`Ink: 1`) |
| `GestureDetector(onDoubleTap)` only (`wf_g_double`) | `double tap` | pass (`Double: 1`); a single `tap` does nothing and passes with no warning, as a person's single tap does nothing (the tap reached the detector) |
| `GestureDetector(onLongPress)` only (`wf_g_hold`) | `long press` | pass (`Hold: 1`); a `tap` does not count as a long press |
| a `GestureDetector` inside another (`wf_g_inner` in `wf_g_outer`) | `tap` on the inner text | pass: the inner one gets it (`Inner: 1`, `Outer: 0`), as Flutter's gesture arena decides |
| `GestureDetector` with `onTap` and `onDoubleTap` (`wf_g_both`) | `tap`, then `double tap` | pass, with the finding below: `onTap` runs about 300 ms after the tap |
| a `GestureDetector` inside a `Semantics` wrapper that carries the key (`wf_g_wrapper`) | `tap` by text and by `#id` | pass on the emulator and the simulator (`Wrapper: 2`); the earlier report that taps by id miss with this structure was on a physical device, which this run does not cover |

**Findings.**
- **A detector with both `onTap` and `onDoubleTap` runs `onTap` only after the double-tap timeout** (Flutter's `kDoubleTapTimeout`, 300 ms, `packages/flutter/lib/src/gestures/constants.dart`): a second tap could still come. `tap` returns before that, so a `see` right after the tap failed in 6 of 6 runs (3 on each device); `wait until "..." appears` passes. A test of such a widget must wait for the tap's result. (A person's tap on it is handled late too.)
- **A tap on a text inside a gesture widget is a real pointer tap**, so Flutter's gesture arena decides who gets it: the inner of two nested detectors, the detector for the gesture that was made.

Not covered by the screen: `Dismissible` (a swipe to dismiss), `Draggable` and `DragTarget`, `onPanUpdate` and other drags, `Listener` (raw pointer events), `onTapDown`/`onTapUp` without `onTap`, `HitTestBehavior` on an empty area, and physical devices. Flutter 3.50.0 was not run for this family.

### Pickers and menus: DropdownButton and PopupMenuButton (`native-test-apps/flutter`, build flag `PROBE_FIXTURE_WIDGETS=pickers`, `probe-tests/widgets/pickers.probe`)

Measured on Flutter 3.44.8 and Flutter 3.50.0, on the Android emulator `ProbeWebViewSpike` (Android 15, API 35), **with the agent of `main` after the fix of issue #900 (#901, `2fb46d90`)**: the suite (17 tests) passed 17 of 17 on each build, and the 12 variants that must fail (`probe-tests/negative/pickers.probe.expect-fail`) failed on each, every one at its own step with the message in its comment. The agent change #902 (a bare `scroll` skips the pages an `IndexedStack` does not show) landed after these runs and was not part of them; the suite uses no bare `scroll`. A first version of this suite was run with the agent of `main` at `15fba797`, before the fix, and found the issue below.

| Widget (fixture id) | Step | Result |
|---|---|---|
| `DropdownButton` with a hint (`wf_dropdown`) | `tap #wf_dropdown` and `tap "Pick a color"` (the hint) open the menu; `tap "Red"` chooses an item | pass (`Color: Red`) |
| the same | reopen, choose another; the value shows in the button; `Item taps` counts every tap on a menu item | pass |
| the same, closed, open and after a choice | `don't see "Blue"` and `don't see "Spare"` while it is closed; `see "Blue"` while it is open; `don't see "Blue"` after a choice | pass on both versions (with the agent after the fix of #900; see the finding below) |
| the same, with an item already chosen | `tap "Green"` in the open menu while the button also shows "Green" | pass: the tap reaches the **menu item** (the counter goes up), not the button under it |
| the same | `go back` closes the open menu without choosing; the page answers again | pass |
| a `PopupMenuButton` under an open dropdown (`wf_popup`) | `tap "Actions"` while the dropdown is open | pass: the tap lands on the **barrier**: the menu closes and the button is not pressed (`Action: none`); a second tap opens the popup menu |
| a disabled `DropdownButton`, the id on the control (`wf_dropdown_off`) and on a wrapper (`wf_dropdown_off_w`) | `tap` | pass: nothing opens and the page still answers |
| the same | `see #wf_dropdown_off is disabled` | **fail**: the agent answers "is enabled" (a known gap, issue #864); the variant is in the negative file as a gap |
| `PopupMenuButton` with a text child (`wf_popup`) | `tap "Actions"` or `tap #wf_popup`, then `tap` an item | pass (`Action: Copy`) |
| `PopupMenuButton` with the default icon and a tooltip (`wf_popup_icon`) | `tap "More options"` (the tooltip) or `tap #wf_popup_icon`, then an item | pass (`Icon menu: Rename`) |
| a popup menu, open | `go back`; a `tap` outside; the page under it is still seen; the same item twice | pass |
| a disabled `PopupMenuButton` (`wf_popup_off`) | `tap` | pass: nothing opens |
| the same | `see #wf_popup_off is disabled` | **fail**: "is enabled" (issue #864) |
| a `DropdownButton` or a `PopupMenuButton` | `see #id contains "<its text>"` | **fail**: it reads "" (the agent reads the text of the matched widget itself, and a button that holds a `Text` is not one: read it by its text, `see "Pick a color"`) |

**Findings.**
- **A menu is a route, and the agent finds it by its texts.** A tap that opens one is followed by `wait for animations to end` in the suite, which waits for the menu to open or close; the items of a `PopupMenuButton` exist only while its menu is open.
- **A tap on a widget under an open menu lands on the barrier** (the same as for a dialog): the menu closes and the widget is not pressed.
- **The items of a closed `DropdownButton` (a `DropdownButton` keeps them in an `IndexedStack`) were seen on Flutter 3.50.0 and are not any more.** Found with the agent of `main` at `15fba797` (issue #900 names `fecb6684` as its reproduction commit; the files of `probe_agent/lib` are identical between the two, checked with `git diff`): `see "Blue"` passed on a closed dropdown and `don't see "Blue"` failed on 3.50.0, and the other way round on 3.44.8; fixed by #901 (the agent now reads the stack's index; the finding and the change are in the Layout section above). The failure message of a negative in the device run before the fix listed "Red", "Green" and "Blue" among the visible texts on 3.50.0 and not on 3.44.8. Since the fix the suite asserts it (the first row of this table's closed-dropdown test) and gets the same result on both versions. `native-test-apps/flutter/test/pickers_indexed_stack_regression_test.dart` runs the same check on the pickers screen and on a plain `IndexedStack` through the agent's `see` (by hand, once with each Flutter; no device): it passes on both versions with the fixed agent. The agent's own tests are `probe_agent/test/indexed_stack_hidden_test.dart`.
- **`is disabled` does not read these controls** (issue #864): a disabled `DropdownButton` and a disabled `PopupMenuButton` read as enabled, the id on the control or on a wrapper. The comment on that issue has the measurement of `is enabled` passing on them.
- **`see #id contains` reads the text of the matched widget only**, so it reads "" for these controls.

Not covered by the screen: `DropdownMenu` (it takes text), `DatePickerDialog` and `showTimePicker`, `CupertinoPicker` and `CupertinoDatePicker`, `MenuAnchor` and `MenuBar`, a popup menu long enough to scroll, nested menus, checked and radio items, keyboard navigation and type-ahead, iOS, a physical device and other API levels.

### WebView content (`native-test-apps/flutter-webview`, `probe-tests/webview.probe`)

An Android app with a `webview_flutter` 4.14.1 `WebViewWidget` that shows `assets/page.html` (the page of `native-test-apps/android-webview`, kept equal by a test) from the app's own assets, next to
Flutter widgets: a status text, a reload button and a text field with its echo. The agent runs in the app. WebView debugging is turned on with `AndroidWebViewController.enableDebugging(true)`.

| What | Step | Result |
|---|---|---|
| find by visible text | `see "Getting Started" in webview` | pass |
| find by CSS selector | `see css:"#result" in webview` | pass, but **it shows only that the element exists** (it is on the page before the tap too, empty); what it holds is read with `store text` (next rows) |
| absence | `don't see css:"#nope" in webview` | pass (and `see css:"#nope" in webview` fails) |
| tap by visible text | `tap "Contact support" in webview` | pass (the page then shows `Message sent`, found by `wait until "Message sent" appears in webview`, and the text of `#result` is **read back**: `store text of css:"#result" in webview`, typed into the Flutter field, the echo reads `Echo: Message sent`) |
| type | `type "hello" into css:"#message" in webview` | pass, **read back**: `store text of css:"#message" in webview as typed`, typed into the Flutter field, the echo reads `Echo: hello` |
| read | `store text of css:"#total" in webview as total` | pass: runs of spaces collapse (`Total: 42.00   USD` is stored as `Total: 42.00 USD`, 16 characters) and hidden characters are dropped (`css:"#hidden"` stores `abc d`, 5 characters) |
| reload from Flutter | `tap "Reload page"`, then `wait until "Page loaded (2)" appears` | pass: the page starts again (`Message sent` is gone) |
| scroll | there is no WebView scroll step | **not assessed** |

**The boundary.** The Dart agent does not see inside the page, and the WebView steps do not see the Flutter widgets: `see "Getting Started"` (no `in webview`) fails, and `see "Reload page" in webview` fails. A test uses
the Dart steps for the widgets and the `in webview` steps for the page, and both work in one test. The WebView steps are Android only; iOS (`webview_flutter_wkwebview`) was not assessed.

The variants of the suite whose steps assert something wrong or cross the boundary are in `native-test-apps/flutter-webview/probe-tests/negative/webview.probe.expect-fail` (the extension keeps them out of directory runs; the header says how to run them). All 9 fail with
the message that says why (a title the page does not have, the raw three spaces, the hidden characters kept, the message still there after a reload, an element that is not on the page, a Flutter widget looked for in the page, the page text looked for in the Flutter tree, a wrong typed value,
a wrong result text).

### How it was run

Flutter 3.50.0 (Dart 3.14.0) and Flutter 3.44.8 (Dart 3.12.2), each building the fixture with `--dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_WIDGETS=<family>`; the 3.50.0 builds used the Gradle, AGP and Kotlin versions of #711. Device: the emulator `ProbeWebViewSpike` (Android 15, API 35), one run per family
and build: 5 of 5 tests passed in each family on both builds (the radio and password tests as written above; the one radio check that fails is not in the test). On 3.50.0 the analyzer reports `package:flutter/material.dart` and `package:flutter/cupertino.dart` as deprecated ("deprecated after v3.47.0-0.0.pre", use `material_ui` and `cupertino_ui`): an info, the builds are unaffected, and the fixture and the agent still import them. Not run: iOS, a physical device, another Android version, TalkBack or other
accessibility services, other screen sizes or text scales.

**Text input, `is filled` / `is empty`** (the four tests added to `textinput.probe` and the 8 variants of `probe-tests/negative/textinput.probe.expect-fail`), on a build by each Flutter on the emulator `ProbeWebViewSpike` (Android 15, API 35; the agent and the CLI built from the branch): Flutter 3.44.8 `textinput.probe` 9 of 9 in each of 2 runs; Flutter 3.50.0 9 of 9 in one run and 8 of 9 in the other, where `before each test` failed to restart the app in a test that existed before (issue #823); the negative file 0 passed, 8 failed in each of 2 runs per build, every test at its own step. Against a fixture built with the agent of `main` (without the change), a CLI of the branch refused `is filled` and `is empty` before sending, in a 3-test run. Not run: iOS, a physical device, another API level, an obscured field typed by the user instead of by `type`.

**Buttons** were run on a build by each Flutter (`--dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_WIDGETS=buttons`; the 3.50.0 build in a scratch copy with a private SDK) on the emulator `ProbeWebViewSpike` (Android 15, API 35): `buttons.probe` 7 of 7 and the negative file 0 passed, 8 failed, on each.
Not run: a physical device, another API level, TalkBack or other accessibility services, other screen sizes or text scales.

**Lists and scrolling** were run on a build by each Flutter (`--dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_WIDGETS=lists`; the 3.50.0 build in a scratch copy with a private SDK) on the emulator `ProbeWebViewSpike` (Android 15, API 35): `lists.probe` 10 of 10 on each build and the negative file 0 passed, 9 failed, on each; after the test of a line below the fold was added (and main merged), 11 of 11 and 0 of 9 again on the 3.44.8 build. After the agent fix of issue #800 (#806) and the test `see exactly counts a visible Text once`, 12 tests: **Flutter 3.50.0**: the suite 12 of 12 in 1 run, and the negative file in 1 run 0 passed, 9 failed, every test at its own step, N9 ending with "found 1". **Flutter 3.44.8**: the suite in 3 runs, 11 of 12 in each, the twelfth test not running because `before each test` failed to restart the app (the reconnect failure below), a different test each time, so every test passed in at least one run but not all 12 in one run; the negative file in 3 runs, 0 passed and 9 failed in each, but in 2 of the 3 runs one test failed in `before each test` (the same restart failure) instead of at its own step, and in the third run every test failed at its own step, N9 ending with "found 1".
In some earlier runs of small test files, the first test failed in `before each test` with "restart the app: reconnect with pre-shared token: agent not reachable within 20s" and the other tests of the file passed; it also happened in each of the 3 full-suite runs on 3.44.8 described above (once per run), and in none of the 2 runs on 3.50.0 listed here. It is tracked in issue #823 (measurements per Flutter build and the `probe.yaml` of the runs): it happened on builds by both Flutter versions, about 1 restart in 25 over all my runs, and the machine load was not measured. Not run: a physical device, another API level, iOS, TalkBack or other accessibility services, other screen sizes or text scales.

**Dialogs and sheets** were run on a build by each Flutter (`--dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_WIDGETS=dialogs`; the 3.50.0 build in a scratch copy with a private SDK) on the emulator `ProbeWebViewSpike` (Android 15, API 35). The final suite has 12 tests and 9 negative variants, run on an emulator whose screen is 1080x2400 at 420 dpi (`wm size`, `wm density`; 411x914 dp, a ratio of 2.625). **Flutter 3.50.0**: the suite 12 of 12 in each of 3 runs, and the negative file 0 passed, 9 failed in each of 3 runs, every test at its own step. **Flutter 3.44.8**: the suite 12 of 12 in each of 3 runs, and the negative file 0 passed, 9 failed in each of 3 runs, every test at its own step. None of these 12 runs had a restart failure. Earlier versions of the suite and of the screen (before the Cover page replaced the covered-tap test) did: `before each test` failed to restart the app ("restart the app: reconnect with pre-shared token: agent not reachable within 20s") in a different test of most runs, on both builds, about 1 restart in 25 over all my runs; machine load was not measured and nothing re-ran a test (no `retry_failed_tests`, `agent.token_read_timeout` 20 s, `agent.dial_timeout` 30 s). It is tracked in issue #823. The geometry of the Cover page is checked separately, without a device, by `test/dialogs_cover_test.dart` on four screens (12 of 12). Not run: a physical device, another API level, iOS, TalkBack or other accessibility services, other screen sizes or text scales.

**WebView content** was run separately: Flutter 3.44.8 and 3.50.0, each building `native-test-apps/flutter-webview` with `--dart-define=PROBE_AGENT=true`, `webview_flutter` and `webview_flutter_android` 4.14.1 (pinned; see
`RELEASES.md`), on the emulator `ProbeWebViewSpike` (Android 15, API 35): `webview.probe` 5 of 5 on each build (6 of 6 after the result-text test was added, run on the 3.44.8 build), and the negative file 0 passed, 9 failed. The 3.50.0 build was made in a scratch copy with a private SDK; its `pubspec.lock` differs from the committed one only in
packages the Flutter SDK pins itself (`test_api`, `matcher` and others), not in the WebView packages. Not run: a physical device, another API level, the WebView component's version of the emulator (not recorded), iOS, any WebView steps beyond
the table.

**Scroll** (the section above) was run as five builds by each Flutter (3.50.0 in a scratch copy with a private SDK, 3.44.8 as above) on the emulator `ProbeWebViewSpike` (Android 15, API 35), with the agent of `main` at `42e0c67c`: every positive suite passed on each build (Selection controls 6 tests, Text input 10, Buttons 8, Navigation 5, Text and display 10), and every negative file failed all its tests (2, 10, 10, 7 and 16), each at its own step. The runs were done twice: the first round (agent at `ceda5559`, a fixed 1200 dp space) passed everywhere too, and was repeated after a review changed the space to a screen height plus 600 dp and after #855 landed; this section counts the second round. In both rounds **no test failed in `before each test`**: 84 restarts on each build, 168 in all per round; at the rate of issue #823, about 1 in 25, about 7 failures would be expected per round, and none happened. The runs were one suite at a time on a no-window emulator and the load was not measured, so this does not show that the failure is gone or why it did not occur. In the first round one run of the Selection negative file had to be repeated because that file had no `before each test` block (the tests ran without a restart, 105 ms each); `scripts/negative_suites_test.go` now fails on a family suite or a negative file without that block. Not run: the agent of `main` after #861 (a later change to how `is enabled` reads a wrapped control; it does not touch these screens' steps beyond `is checked` on the checkbox, which the second round ran with the agent of #855).

**Pickers and menus** were run on a build by each Flutter (`--dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_WIDGETS=pickers`; the 3.50.0 build in a scratch copy with a private SDK) on the emulator `ProbeWebViewSpike` (Android 15, API 35), agent port 5605, **with the agent of `main` at `2fb46d90` (the fix of #900) in the build; the agent change of #902 was not in it**: `pickers.probe` 17 of 17 and the negative file 0 passed, 12 failed on each build, each negative at its own step. 58 `restart the app` steps (29 on each build) and none failed in `before each test`; at the rate of issue #823, about 1 in 25, about 2 would be expected, and the run was one suite at a time on a no-window emulator with the load not measured, so this does not show that the failure is gone. An earlier run of a first version of the suite (16 tests, 11 negatives) used the agent at `15fba797`, before the fix. Not run: iOS, a physical device, another API level, other screen sizes or text scales.

## Point input (FP-169)

| Step | Reaches | Agent | Cover |
|---|---|---|---|
| `tap at 50%,50%`, `tap at 120,300` | any widget at that screen point (a hit test, so what is on top gets the tap) | `probe.tap_at` with `unit` | `probe_agent/test/point_input_test.dart`, `internal/probelink/point_test.go`, `internal/runner/point_step_test.go`, parser rows in `grammar_test.go` |
| `double tap at ...`, `long press at ...` | the same, as two taps / one long press | `probe.tap_at`, `probe.long_press_at` | same |
| `long press "Item" at 90%,50%` | a point inside the element, worked out from its bounds | `probe.selector_bounds` then the pointer method | `TestPointerAt` (element bounds case) |
| `swipe from P to P [over N ms]` | a drag between two points, for a `PageView`, `Dismissible`, a custom gesture | `probe.swipe_at` | same |
| `tap "Item" 3 times [every 200 ms]`, `tap at P 3 times`, `tap "Map" at P 2 times` | the same tap, repeated by the runner with a wait between two (100 ms when `every` is left out); `double tap` and `long press` take no count | no new method: one `probe.tap` / `probe.tap_at` per tap | `internal/runner/point_step_test.go`, `internal/parser/point_test.go`, `grammar_test.go`, `internal/migrate/maestro_fp249_test.go`; screen `points` |

**Where the step lands (FP-249).** The `points` screen (`PROBE_FIXTURE_WIDGETS=points`) logs each pointer-down and pointer-up as a share of the view with one decimal and in logical pixels, and a box of 300 x 200 logs the position as a share of the box. `probe-tests/widgets/points.probe` checks `tap at 25%,40%`, `tap at 85%,15%`, `tap at 120,300`, `tap #box at 80%,20%` and `10%,90%`, `double tap at` (two pointers), `long press at` (a held pointer), `swipe from 90%,50% to 10%,50% over 300 ms` (down at the start, up at the end), a swipe that dismisses a `Dismissible`, and a tap repeated 3 times with `every 250 ms` (the smallest gap between two pointer-downs is at least 250 ms). 11 of 11 passed on an Android 15 (API 35) arm64 emulator named `FP249-Pixel-API35` (created for the run and deleted after), and 11 of 11 again through the MCP server's `run_tests`. A percent with one decimal on a 411 dp wide screen is 0.4 dp, so an exact match is within the 2 px asked for; this is the same on both axes. **A point inside an element is a share of the bounds of the widget the selector finds**: `tap "Map" at 80%,20%` on a `Text` inside a box is a share of the text, not of the box, so use the id of the box. Not run: iOS, a physical device, another screen size or text scale.

An agent that does not report `point_input` is refused before anything is sent. A widget that reads raw pointer events (`Listener`) gets them from these steps; one that needs a semantic action does not.

## Read text (FP-170)

| Step | Reads | Agent | Cover |
|---|---|---|---|
| `store text of #id as name`, `store text of "Label" as name` | the text of the first widget the selector matches: a `Text`, `RichText` or text field gives its own text; any other widget (a keyed `Card`, `Container`) gives the texts below it joined by a space; a `Semantics` label or `Tooltip` message when there is no text below | `probe.read_text` | `probe_agent/test/read_text_test.dart`, `internal/probelink/readtext_test.go`, `internal/runner/store_text_step_test.go`, `internal/parser/store_text_test.go`, `grammar_test.go` |
| `copy text of #id to clipboard`, `copy text of "Label" to clipboard`, `copy #id to clipboard` | the same text as `store text of`; it goes on the device clipboard and into `<clipboard>` (Maestro `copyTextFrom`, `maestro.copiedText`) | `probe.read_text`, then the clipboard method | `internal/runner/copy_text_erase_test.go`, `internal/parser/copy_text_erase_test.go`, `grammar_test.go`, `textinput.probe` on an Android emulator |
| `erase N characters` (1 to 100), `erase characters` (50) | the focused text field loses its last N characters, one backspace each (Maestro `eraseText`); a shorter field is emptied; a selection counts as one backspace | `press_key` (`backspace`) | `internal/runner/copy_text_erase_test.go`, `internal/parser/copy_text_erase_test.go`, `grammar_test.go`, `textinput.probe` on an Android emulator |

An obscured (password) field is refused, never read. An agent that does not report `read_text` is refused before anything is sent.

## Scoped selectors (FP-173)

| Selector | Finds | Agent | Cover |
|---|---|---|---|
| `"Buy" in #card`, `#buy in #card`, `#buy in "Alpha"` | the widgets that match inside the container (a text or an `#id`); an id target matches by key | `positional` with `text_is_id`, `ref_is_id` | `probe_agent/test/scoped_selector_test.dart` (a list of cards that each hold the same button text) |
| `"Buy" below #header`, `#footer above "Done"`, `left of`, `right of` | the widgets whose centre lies on that side of the first visible anchor's centre; either side a text or an `#id` | `relational` with the same flags | same |
| `#card containing "Alpha"`, `"Row" containing #badge` | the visible widgets whose subtree (not the widget itself) holds a visible match for the operand | `containing` | same |
| `"Buy" in #row in #list`, `#buy in #row in "List" in #page` (FP-241) | the widgets inside a container that is itself inside the next container out, each step at any depth and never the widget itself; the outermost level is settled first, so the order matters (Maestro's nested `childOf`, which there is a direct child) | `positional` with `chain` (outer containers, nearest first, `{text, is_id}`) | `probe_agent/test/selector_chains_test.dart` (two rows with the same key in two lists; a chain of three; the reversed order finds nothing) |
| `#card containing "A" and "B"`, `"Row" containing #badge and "New"` (FP-241) | the visible widgets whose subtree holds a visible match for every operand; one that holds only some does not match (Maestro's `containsDescendants` with several items) | `containing` with `also` (more operands, `{text, is_id}`) | same (a card with A and B, one with only A, one with only B) |
| `tap #card_${N}`, `tap #${ROW_ID}`, `tap "Buy" in #${ROW_ID}`, `tap "${NAME}"` (FP-241) | the same widgets as the selector with the value written out; `${NAME}` is put in by the CLI before the step is sent (`-e`, the process environment, `environment:` in probe.yaml, a recipe argument) | no new field: the agent receives the resolved text | `internal/runner/selector_chains_test.go` (sent selectors), `internal/parser/selector_chains_test.go` (an `#id` holding `${...}` is one token) |

An agent that does not report `scoped_selectors` is refused before anything is sent (`internal/probelink/scoped_selector_test.go`). Not run on a device yet: the cover is the widget-level fixture test.
## Keyboard cover (FP-277, build flags `PROBE_FIXTURE_WIDGETS=keyboard` and `keyboardscroll`)

The soft keyboard is a native overlay: Flutter's hit test does not see it, and the agent's synthetic pointer event reaches a widget under it, so before FP-277 a step on a control the keyboard covers passed while a person could not have touched it. Measured on Flutter 3.44.8 on `FP277-Pixel` (Android 15, API 35 emulator) and `FP277-iPhone17` (iPhone 17, iOS 26.5 simulator), each with a screenshot of the device before and after the step:

| Case | Before the change | After (default) | After (`--close-keyboard-before-action`) |
|---|---|---|---|
| `keyboard` screen, `tap "Sign in"` under the keyboard | passed, no warning; the screen showed `Signed in: 1` (the synthetic tap reached the hidden button) | fails: `is under the on-screen keyboard at (x, y); the keyboard starts at y=...`; the screen is unchanged (`Signed in: 0`, keyboard still up) | keyboard closed, button pressed (`Signed in: 1`) |
| `keyboardscroll` screen (scroll view that shrinks with the keyboard), `tap "Sign in"` | passed with a warning only; the screen did not change (`Signed in: 0`, a blank area where the button should be) | fails with the same message | keyboard closed, the button is back, pressed (`Signed in: 1`) |
| `long press`, `double tap`, `type ... into` a control under the keyboard | passed (the control received the gesture or the text) | fail with the same message (suite and negative variants, both devices) | keyboard closed first, then done |

**Findings.**
- The check is the target's center against the top of the keyboard (the view height minus the bottom view inset): a center on the edge is covered, half a logical pixel above it is not. A control above the keyboard is reached with the keyboard up and the keyboard is left alone. A bare `type "..."` has no target and is unchanged. A keyboard that is still sliding in or out gets 400 ms to settle before the step is judged.
- With no keyboard up (a hardware keyboard, an emulator whose keyboard has not appeared yet) nothing is covered and the step runs as before. On the Android emulator a focus request made right after a relaunch did not bring the keyboard up until the window had focus (about 3 seconds): the suites wait for it.
- `tap` used to request focus for the first text field of the enclosing form, even when the target was a button elsewhere in it, which reopened the keyboard a step had just closed. It now focuses a field only when the field is the target or overlaps it.
- On a fresh iOS simulator the first keyboard shows a one-time "Slide to type" page instead of the keys; it covers the same area and the steps behaved the same.
- A selector sent by an older CLI carries no `close_keyboard` and gets the failing behavior; an older agent ignores the setting and keeps passing such steps (the CLI cannot tell).

Not covered: a keyboard of another height per field type, the iPad floating or split keyboard, a physical device, a web view field (a native field is not reached by the agent).

An agent that does not report `scoped_selectors` is refused before anything is sent (`internal/probelink/scoped_selector_test.go`); one with a chain or several `containing` operands needs `selector_chains` as well (`internal/probelink/selector_chains_test.go`). `copy text of <selector> to clipboard` and `store text of <selector> as name` take every form above (the same selector, the same lookup). Maestro's `copyTextFrom` with a `childOf`, `containsChild` or `containsDescendants` selector converts to it (`internal/migrate/maestro_selector_chains_test.go`); with `below`, `above`, `leftOf` or `rightOf` it stays a TODO. The cover is the widget-level fixture test; the run on a named device is in the pull request.
## Text match modes (FP-258)

How the text of a selector is compared with what a widget shows. The default is unchanged: a case-sensitive substring (folded with `--match-loose`).

| Selector | Finds | Widgets read | Agent | Cover |
|---|---|---|---|---|
| `"Item 1"` (default) | a widget whose text contains the string: "Item 1" and "Item 10" | `Text`, `RichText`, an unobscured `EditableText`; when nothing shows the text, a `Tooltip` message or a `Semantics` label | `text` | `probe_agent/test/text_match_test.dart` |
| `exact "Item 1"` | a widget whose whole text is the string: "Item 1" only | the same, whole text (`Text.data`, the plain text of a `RichText`, the value of the field, the tooltip or label) | `text` with `match: exact` | same |
| `regex "Item \\d+"` | a widget whose whole text matches the expression (`^(?:...)$`, `.` also matches a line break); a pattern that is no expression fails the step | the same | `text` with `match: regex` | same |
| `2nd regex "..."`, `regex "..." in "Container"`, `below`, `containing` | the mode applies to the selector's own text; the container, the anchor and the inner operand stay substrings | the same | `ordinal`, `positional`, `relational`, `containing` with `match` | same (ordinal, anchor) |
| `--match-whole` / `defaults.match: whole` | every text selector without a mode of its own is `exact`; ids and widget types are not text | | the CLI sends `match: exact` | `internal/runner/text_match_test.go` |

The value of an obscured (password) field is never matched, in any mode. `--match-loose` makes `exact` compare folded text and `regex` ignore case (the pattern itself is not folded). `wait until ... appears` and `if ... appears` take a text and `matching`, not the modes. An agent that does not report `text_match` is refused before anything is sent (`internal/probelink/text_match_test.go`). Fixture screen: `textmatch` of `native-test-apps/flutter` (`--dart-define=PROBE_FIXTURE_WIDGETS=textmatch`), rows "Item 1", "Item 2", "Item 10", "My Item 3", "Order #42" and "Order #4a"; `native-test-apps/flutter/probe-tests/widgets/textmatch.probe` passed 9 of 9 on an Android 15 (API 35) emulator, where a plain `see exactly 2 "Item 1"` finds both "Item 1" and "Item 10", `exact` and `regex` tell them apart, and `tap exact "Item 10"` taps the right row. Not run on iOS; the widget-level test (`probe_agent/test/text_match_test.dart`) does not depend on the platform.

## State filters on selectors (FP-259)

A state word after the selector of an action keeps only the widgets that are in that state, so a duplicated label is told apart by state. The state is read by the check `see ... is <state>` uses, so the two cannot disagree about a widget.

| Selector | Finds | State read from | Agent | Cover |
|---|---|---|---|---|
| `tap "Save" enabled` / `disabled` | the widget whose control is enabled (or disabled): a button's `onPressed`, a field's `enabled`, the controls the widget holds or sits in | the same rules as `is enabled` | `text` with `state_filter` | `probe_agent/test/selector_state_test.dart` |
| `tap #agree checked` | a `Checkbox`, `Switch`, `Radio`, their list tiles, `FilterChip`, `ChoiceChip` that is on | the same rules as `is checked` | `id` with `state_filter` | same |
| `tap "Home" selected` | a tab, navigation destination, choice, filter or input chip, list tile that is the selected one | the same rules as `is selected` | `text` with `state_filter` | same |
| `type "x" into #f focused`, `clear #f filled`, `... empty` | the field that has focus, holds a character, or holds none | the same rules as `is focused`, `is filled`, `is empty` | `id` with `state_filter` | same |
| `tap 2nd "Item" enabled` | the second of the widgets that are enabled | the filter runs before the ordinal counts | `ordinal` with `state_filter` | same |
| `tap "Buy" in #card checked`, `below`, `containing` | the widget the selector names, filtered by state | the filter runs on the widget found | `positional`, `relational`, `containing` with `state_filter` | same (`in` and a state; `internal/parser/state_filter_test.go` for every form) |
| `tap "Save" in #save` | a text AND an id: the text at or inside the widget with that key (Maestro `text` with `id`) | | `positional` | `internal/migrate/maestro_state_selector_test.go` |

A widget whose state cannot be read (a plain `Text` is neither enabled nor disabled) is not in any state, and a step that finds no widget in the state fails with how many widgets the selector names without it. On `tap`, `long press`, `double tap`, `clear`, `toggle` and `type ... into`; `see` and `don't see` keep `is <state>`, which asserts, and `swipe`, `scroll` and `drag` take no state. `with child "x"` is `containing` (FP-173). An agent that does not report `selector_state` is refused before anything is sent (`internal/probelink/selector_state_test.go`). Fixture screen `selectorstate` (`native-test-apps/flutter/probe-tests/widgets/selectorstate.probe`): checked in the widget tests only, not run on a device yet.

## Selected state and appearance (FP-175)

| Step | Reads | Agent | Cover |
|---|---|---|---|
| `see "Search" is selected`, `see #tab is selected` (and `don't see`) | `TabBar` tabs, `NavigationBar` destinations and `BottomNavigationBar` items (the `Semantics(selected:)` the framework wraps each in), `ChoiceChip`, `FilterChip`, `InputChip`, `ListTile.selected`; any other widget is refused ("is not a selectable control"), also negated | `probe.see` with `check: "selected"` | `probe_agent/test/see_selected_appearance_test.dart` (every widget above, a text and an `#id` selector, a tab change), `internal/parser/see_selected_test.go`, `internal/runner/see_selected_test.go`, `internal/probelink/see_selected_wire_test.go`, parser rows in `grammar_test.go` |
| `see appearance dark`, `see appearance light` (and `don't see`) | the platform brightness (`platformDispatcher.platformBrightness`), not the theme the app draws with; no selector | `probe.see` with `check: "appearance"` and `check_val` | same test file (an app with a forced dark theme on a light device answers light) |

An agent that does not report `see_selected` is refused before anything is sent. A custom tab bar built from plain widgets, with no `Semantics(selected:)`, is not a selectable control. Not run on a device yet: the cover is the widget-level fixture test.

## Value assertions (FP-171)

`assert "<a>" equals|does not equal|contains|does not contain|is empty|is not empty` and `fail "message"` compare and stop on text the script holds. They find, tap, type, scroll and read nothing on the device and need no agent capability; pair them with `store text of ... as name` to check what a widget shows. Cover: `internal/parser/assert_value_test.go`, `internal/runner/assert_value_step_test.go`, `grammar_test.go`.

## Platform branch (FP-174)

`if platform is android|ios` reads the platform of the connected device from the runner. It finds, taps, types, scrolls and reads nothing on the device and needs no agent capability.

## Value conditions (FP-251)

`if "<a>" equals "<b>"` and `repeat while|until "<a>" equals "<b>"` use the comparisons of `assert` on text the script holds, so they find, tap, type, scroll and read nothing on the device and need no agent capability; a loop body that ends with `store text of ... as name` is what changes the value between two checks. Cover: `internal/parser/value_condition_test.go`, `internal/runner/value_condition_test.go` (a counter fixture that loops until the label shows 3), `internal/mcp/point_description_test.go`, `grammar_test.go`.

## Device steps: hardware keys (FP-256)

`press lock`, `press power`, `press volume up` and `press volume down` press a button of the device from the host, as `press home` does. They find, tap, type, scroll and read nothing and need no agent capability. An Android emulator or phone takes all four through `adb -s <serial> shell input keyevent` (`KEYCODE_SLEEP` for lock, `KEYCODE_POWER`, `KEYCODE_VOLUME_UP`, `KEYCODE_VOLUME_DOWN`). An iOS simulator takes `press lock` through the Simulator app's Device > Lock (Command+L, System Events on that device's window, the technique of `shake` and `rotate`) and refuses `press power`, `press volume up` and `press volume down` with an error, because the Simulator has no such keys and simctl has no command for them: unsupported, never a silent pass. A physical iPhone refuses all four. Without a local device (cloud mode) the step fails, never a silent pass. Cover: `internal/devsettings/devicekey_test.go`, `internal/runner/device_key_step_test.go` (the executor path), `internal/parser/press_device_key_test.go`, `grammar_test.go`, `internal/mcp/point_description_test.go`. `probe migrate maestro` and `probe-convert` map `pressKey` Lock, Power, Volume Up and Volume Down to the four steps; the Android TV remote keys stay a TODO comment with a warning. Checked on an Android 15 emulator (see the CHANGELOG); the iOS simulator lock was not verified live.

## Device steps: Home, background, rotate and shake (FP-179, FP-248)

`press home`, `background the app [for N seconds]`, `bring the app to the foreground` (FP-262: the launcher is started with no arguments, the process and the agent connection stay; run on an Android emulator and an iOS simulator through the fixture in `native-test-apps/flutter/probe-tests/launch/`) and `rotate <orientation>` act on the device through adb or simctl, not on a widget. They find, tap, type, scroll and read nothing and need no agent capability; unit tests check the commands they run (`internal/devsettings/nav_test.go`). An Android device or emulator takes all three; an iOS simulator takes `press home` and `background the app` (through the home screen of `simctl`) and `rotate` (simctl has no rotate command, so probe presses Rotate Left or Rotate Right in the Simulator app on that device's window and reads the orientation back, FP-238; `internal/devsettings/rotate_simulator_test.go` holds the logic tests and one device test that runs when `FLUTTERPROBE_ROTATE_UDID` names a booted simulator); a physical iOS device skips all three with a warning. `rotate` ran on an iOS 26.5 simulator; the rest has not been run on a device or simulator.

`shake` (FP-248) is sent from the host too, because the Dart agent cannot shake the device from inside the app. The agent's `rotate`, `shake` and `toggle` device actions used to `break` and answer ok, so a step that turned or shook nothing passed; they now return an error `<action> is not supported on <platform> by the agent`, and the CLI no longer sends `rotate` or `shake` to the agent at all (`toggle` is a tap). An Android emulator takes `shake` as ten accelerometer swings of 30 m/s² (alternating along x) through the emulator console (`adb emu sensor set acceleration`) followed by the resting value `0:9.81:0`; an iOS simulator takes Device > Shake (Control+Command+Z) through System Events on that device's window, the same way `rotate` does. A physical device of either platform, and a run without a local device (cloud mode), fail `shake` (and `rotate` without a local device) with a message, never a pass. Tests: `internal/devsettings/shake_test.go`, `internal/runner/shake_step_test.go`, `probe_agent/test/device_action_unsupported_test.dart`. `shake` ran on an Android 15 emulator (the guest accelerometer log showed the 30 and -30 swings) and on an iOS 26.4 simulator (the key press went through; the Simulator reports nothing back for a shake and no app listened for it).
## Device steps: font scale and the Maestro spellings of appearance and orientation (FP-255)

`set font scale <value>` sets the text size of the device through adb (`settings put system font_scale`) or simctl (`simctl ui <udid> content_size`), not on a widget. It finds, taps, types, scrolls and reads nothing and needs no agent capability; the running app reads the new size through `MediaQuery`. `set dark mode on|off`, `set orientation <name>` and `see dark mode` / `see light mode` parse to `set appearance`, `rotate` and `see appearance`, so their rows are those of the steps they stand for. Unit tests check the commands and refusals (`internal/runner/set_font_scale_exec_test.go`, `internal/parser/device_state_steps_test.go`).

| Step | Android emulator | Android physical device | iOS simulator | iOS physical device |
|---|---|---|---|---|
| `set font scale 1.3` | supported (a factor from 0.5 to 3.0; an iOS category is refused) | supported, same command (not run on one) | refused with the list of categories (a factor is not a category) | refused with a message |
| `set font scale accessibility-large` | refused with a message (a category is not a factor) | refused with a message | supported (`simctl ui content_size`) | refused with a message |

Run on a named emulator (an Android 15 AVD created for the run) and a named simulator (iPhone 17 Pro, iOS 26.4, created for the run) through the step executor, with the steps parsed from ProbeScript: on the emulator `set font scale 1.5`, `set dark mode on` and `set orientation landscape` read back as `font_scale 1.5`, `Night mode: yes` and `user_rotation 1`, and `set font scale 1.0`, `set dark mode off` and `set orientation portrait` returned them; `set font scale accessibility-large` and `set font scale 9` were refused with their messages. On the simulator `accessibility-large` and dark read back through `simctl ui`, `large` and light returned them, and `1.3` was refused with the category list. Not run: a physical device, `set orientation` on an iOS simulator (needs the Simulator app and the Accessibility permission, as `rotate`), and a fixture screen reading `MediaQuery` (the text size reaches the app through the OS setting, which the readback shows).

## Device steps: toggle and screen recording (FP-240)

`toggle appearance`, `toggle airplane mode`, `start recording ["name"]` and `stop recording` act on the device through adb, simctl and the recorder of `--video`, not on a widget. They find, tap, type, scroll and read nothing and need no agent capability. Unit tests check the commands they run (`internal/devsettings/toggle_test.go`, `internal/runner/toggle_exec_test.go`, `internal/runner/step_recording_test.go`).

| Step | Android emulator | Android physical device | iOS simulator | iOS physical device |
|---|---|---|---|---|
| `toggle appearance` | supported (reads `cmd uimode night`; `auto` is refused: nothing to flip) | supported, same commands (not run on one) | supported (`simctl ui <udid> appearance`) | refused with a message (change it in Settings) |
| `toggle airplane mode` | supported | refused with a message (as `set airplane mode`) | refused with a message (`simctl` has no airplane command) | refused with a message |
| `start recording` / `stop recording` | supported (`scrcpy` or `screenrecord`, `.mp4`) | supported, same recorder (not run on one) | supported (`simctl io recordVideo`, `.mov`) | not available (the recorder reaches simulators only) |

Run on a named emulator (`Compat-Pixel-API35`, Android 15) and a named simulator (`Compat-iPhone`, iOS 26): both toggles flipped the state twice and came back, the `auto` and iOS airplane refusals returned their messages, and a four-second recording kept a non-empty file on each. Not run on a physical device.

## Screenshot capture: what a picture shows (FP-278, fixture screens `keyboard`)

The agent's screenshot is the Flutter surface only. The on-screen keyboard, the status bar, the notification shade and system dialogs are native layers that it does not draw, so a frame of a run that failed under the keyboard showed a clean screen. `take screenshot`, the failure frame, the HTML and JSON reports and the MCP `take_screenshot` now take the device's whole screen on a local simulator or emulator (`--screenshot-source auto`); the surface capture is kept as an option (`app`), as the answer for a physical iPhone and a cloud run, and as the fallback when the device capture fails. Checked on `FP278-iPhone17` (iPhone 17, iOS 26.5 simulator) and `FP278-Pixel` (Pixel 6, API 35 emulator) with the `keyboard` screen and the email field focused, each against `xcrun simctl io <udid> screenshot` / `adb exec-out screencap` of the same moment:

| Case | Surface only (before, `app`) | Device screen (`auto`, `device`) |
|---|---|---|
| Keyboard up, simulator | no keyboard, no status bar; the button and fields under the keyboard drawn in full (on a fresh simulator the first keyboard is the one-time "Slide to type" page, which is also missing) | the keyboard (or that page), the status bar and the notch area, identical to `simctl io`; 1206x2622 |
| Keyboard up, emulator | no keyboard, no status or navigation bar | the keyboard, the status bar and the gesture bar, identical to `screencap`; 1080x2400 |
| Notification shade open, emulator | the app behind it, as if nothing was open | the shade |
| Landscape (`rotate landscape`), emulator | not captured | the whole screen in landscape, 2400x1080 (the fixture's own layout overlaps in landscape; the picture shows that) |
| Failed test, keyboard up (simulator and emulator) | failure frame without the keyboard | failure frame with the keyboard; JSON `frames[0].source` is `device` |
| MCP `take_screenshot` (emulator) | answer says `this picture is the app surface only` | answer says `this picture is the device screen` |
| Surface picture while the keyboard is up | the output says the keyboard (about 336 logical pixels high on the emulator, 335 on the simulator) is not in the picture | |
| Screen off (emulator asleep) | not run | the capture is black, so it falls back to the surface; the app is paused and did not answer, so the step failed after the 40 s timeout. The error now names the black capture (unit-tested, not re-run on the emulator) |

| Baseline case | Result |
|---|---|
| Baseline from before this setting (no `.meta.json`), `auto` | compared with the surface, as before (no change for any existing baseline) |
| Same baseline, `--screenshot-source device` | fails: `the baseline was recorded from the app surface, but this run asks for the device screen`, says to delete the baseline and its `.meta.json` |
| First run under `device` | records the baseline and `<name>.png.meta.json` with `{"source":"device","width":1080,"height":2400}` |
| Device baseline, `auto` | compared with the device screen (passes on the same screen); under `app` it fails with the same switch message |
| Device baseline on a physical iPhone, in a cloud run, or when the device capture fails | fails and says the run could only capture the app surface |
| `compare screenshot ... of <selector>` | always the surface (a crop in the surface's coordinates); a device baseline of that name fails |
| Baseline and capture of different sizes | the failure says both sizes |

**Findings.**
- `compare screenshot` stays on the surface under `auto`: the device picture has a clock in the status bar and a different size, so switching it by default would have changed every baseline.
- `take screenshot ... of <selector>` and the pictures sent to an AI provider stay on the surface (coordinates and `ai.redact`).
- A native layer is now in the picture, so a visible field of a system dialog shows its text; the system-dialogs page says so.
- An Android phone supports `--screenshot-source device` through `adb`, but it is not the default there and was not run on a physical device. A physical iPhone has no device-level capture here and falls back to the surface.
- The recorder bundle (`probe record`, per-step frames) and Studio's live view still use the surface capture.
- An older agent does not send `keyboardInset`; the device capture does not need it, and a surface picture from an older agent says nothing about the keyboard.

Covered by `internal/runner/devshot_test.go`, `internal/visual/source_test.go`, `internal/probelink/screenshot_info_test.go`, `internal/mcp/screenshot_source_test.go`, `internal/report/frames_test.go` and `probe_agent/test/device_view_test.dart`.

## Unsupported

None recorded yet; none has been assessed.

`#id` names (lookup by the widget's `ValueKey`) may hold `-`, `.` and `:` between name characters (for example `#submit-btn`, `#screen:login`); the lexer reads them as one id (FP-172, covered by `internal/parser/lexer_names_test.go`).

## Authoring surfaces

The widget families above say what FlutterProbe can drive. Which places a ProbeScript test can be *written* in (the grammar, the annotation DSL, the VS Code snippets, the Studio dictionary, the MCP cheat sheet) is a different matrix, one row per grammar production, in [`AUTHORING.md`](AUTHORING.md); it is generated from the sources and checked by a test.
