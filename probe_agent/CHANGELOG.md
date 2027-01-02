# Changelog

## [Unreleased]

- Fixed (#852): on an app that uses the standalone `material_ui` or `cupertino_ui` packages, `is enabled`, `is disabled`, `is checked` and the state words of a selector read a control from the `Semantics` it builds, where they refused on every one. A control whose `Semantics` do not say its state is still refused: a `CupertinoButton`, a slider, a `DropdownButton`, a `DropdownButtonFormField`, a `PopupMenuButton`, and an `InputChip` that can only be deleted. A text selector finds such an app's tooltip, the wait for a closing dialog, sheet or page no longer needs a `Scaffold` or a `Dialog` of `package:flutter/material.dart`, and the device view marks controls by their `Semantics`. No new dependency. Tested with stand-in classes around the framework's own controls on Flutter 3.29 and 3.50; not run against the two packages, nor on a device.
- Changed (#852): `is enabled`, `is disabled` and `is checked` read a widget that is none of the known controls from its `Semantics`. **Behaviour change**: a disabled `ListTile`, which passed `is enabled`, now fails it and passes `is disabled`; an app's own control that builds `Semantics(enabled: ...)`, `checked` or `toggled` is read the same way; several that disagree in one wrapper refuse. A plain `Text` still passes `is enabled`.
- Changed (#852): a wrapper whose own `Semantics` say the opposite of the one control it holds (`Semantics(enabled: true)` around a disabled button) refuses, for `is checked` too. **Behaviour change**: it answered from the control. Put the id on the control to check.
- Fixed (#864): `is enabled` passed, and `is disabled` failed, on a disabled `DropdownButton`, `PopupMenuButton`, `CupertinoButton`, `Slider`, `RangeSlider`, `CupertinoSlider`, `FilterChip`, `ChoiceChip`, `ActionChip` and `InputChip`, and on the title of a disabled `SwitchListTile` or `CheckboxListTile`. The agent reads them now, as the target, inside a wrapper and around a text. The control around a text is now found however far up it is; past 40 ancestors (a `ListTile` in a disabled `PopupMenuButton`) the text read as enabled. A wrapper holding an enabled button and a disabled slider refuses instead of reading as enabled. A class of another library with one of these names is refused like the others (#852).
- Changed (#865): `is checked` on a wrapper holding several checkable controls that disagree refuses ("the target holds 2 controls that disagree"), where it answered from the first one in tree order. It also refuses when one of them cannot be read: a control of another library with the framework's name (#852), or a radio whose group is not found. When they agree, that is the answer. **Behaviour change**: `see #group is checked` on a group of radios is now an error; put the id on the radio to check.

## 0.36.0 - 2026-12-20

- `swipe` and `drag` send a pointer move every 16 ms with time stamps and rest before lifting, so they move like a finger. No fling; swipe and drag distances are unchanged, except that a `drag` over tappable rows now scrolls.
- New capability `smooth` (`probe test --smooth`): a visible tap press, text typed a few characters at a time, animated scrolls.
- Added (Flutter web, step P2 of `docs/proposals/flutter-web-support.md`): in a Flutter web page `ProbeAgent.start()` connects OUT to a WebSocket the CLI opened on loopback and answers the same requests as on a phone; it opens no listener. The page's address fragment carries the target and the token, `#probe_ws=<ws address>&probe_token=<token>`: the agent reads it, removes it from the address bar and connects with the token as the `token` query value. It starts only with `--dart-define=PROBE_AGENT=true` in a debug or profile build; a release build never starts it, and `allowReleaseBuild` does not change that on the web. A target that is not a `ws` address on the literal `127.0.0.1` or `[::1]` with a port, or a missing token, gives one console line (no address, no token) and no connection, and there is no reconnect. A release build gets one line that says release builds are refused on the web (none of the phone's release wording). The address fragment is removed from the address bar whenever the web start runs, also when it then refuses (a bad target, a missing token, a second start, `allowReleaseBuild` in a release build). **Stated exception:** in a build without `PROBE_AGENT=true`, and in a release build without `allowReleaseBuild`, no server or token code runs (start() prints the refusal line for the release build, nothing for the missing define) and the address is left alone; use a profile build made with the define for a web test. A second `start()` in a page is a no-op with one line, and `ProbeAgent.isRunning` and `stop()` follow the web connection. On the web `probe.ping` answers the same fields as on a phone (it no longer writes to stdout, and the build info and the application id no longer read `Platform`, which throws in a page), and `probe.screenshot` and `probe.set_next_token` answer the error -32602 (invalid params, the code of an action the platform does not support) because a page has no temporary directory and no files (the screenshot message names the browser's own screenshot). An unexpected error that the agent sends from a page has the session token masked in its message and stack. In the web builds checked (`tool/web_build_check.sh`, Flutter 3.50.2) the phone's server code is not in the output. Nothing changes on a phone: the new branches test `probeOnWeb`, a getter over `kIsWeb` (false on a phone), and the phone's texts and code paths are as they were. The CLI can run a profile web build in headless Chrome with `probe test --web-dir`. `tool/web_build_check.sh` builds a tiny app in each web build mode and counts what is in the output.
- Added: `probe.webview` and the capability `webview_js`. `{op: "pages"}` lists the `webview_flutter` WebViews on screen with their title and address; `{op: "call", fn, args, page?}` runs one of three fixed templates on one of them: `find` (the lookup of the CLI's Android WebView steps), `click` (at a point of the page's viewport, on the element the page finds there) and `insert` (text at the caret of the focused element). The arguments are checked (type, size, allowed words) and sent as a JSON array; the agent never runs a script of the caller. The controller is read at `widget.platform.params.controller` (a `WebViewWidget` has no `controller` getter), by name and dynamically, so the agent does not depend on `webview_flutter`; tested against `webview_flutter` 4.14.1 with `webview_flutter_wkwebview` 3.26.2. When an app's package is built differently the call fails with an error that names those versions, not with a NoSuchMethodError. Reached from no ProbeScript step yet. The WebView is found by the class name `WebViewWidget` (the agent does not import `webview_flutter`), so a widget of any package with that name is taken for one; if it is not built the way the agent reads it, the error says so. The capability `webview_js` is advertised by every app that hosts the agent, with or without a WebView: it says the agent knows the call, not that a WebView is on screen. `{op: "pages"}` lists each page's address without its user and password, query and fragment (a query can carry a token), cut at 500 characters; the Android path keeps the page's full address in the CLI (it is used to pick a page by a part of its address and is never listed), so the two differ there: a part of the address that is in a query matches on Android and not on iOS. An answer nested more than 4 levels deep (a page can answer anything) is refused with a fixed message, and an exception thrown while the controller is read is reported without its text or a stack.
- Changed: the lookup never reads the value of an `<input type=password>` (its text is empty, a text lookup does not match it); the CLI's Android lookup is the same function, so a read of a password field in a WebView returns no value there too.

## 0.35.0 - 2026-12-08
- New capability reported in the `probe.ping` handshake in 0.35.0: `field_checks` (FP-326). A host that needs `probe.read_field` finds the name in the handshake, and an older agent does not list it.
- Changed (behaviour, FP-326 follow-up): `see ... is enabled` / `is disabled` and the state words `enabled` / `disabled` of a selector read eight controls that they read as enabled before: a `DropdownButtonFormField`, a `Radio`, a `CupertinoRadio` and a `RadioListTile` with no `onChanged`, a `CupertinoTextField` with `enabled: false`, a `CupertinoSwitch` and a `CupertinoCheckbox` with no `onChanged`, and a `TextField` with `InputDecoration(enabled: false)` and no `enabled` of its own (the field's own `enabled` wins). A disabled `DropdownButton` and `PopupMenuButton` are still read as enabled (issue #864). The names of these controls are now in the table of issue #852: a control of `package:material_ui` or `cupertino_ui` with one of them refuses `is enabled` and `is disabled` instead of passing.
- Added (FP-326): `probe.read_field` and the capability `field_checks`. For the field a selector names (the field itself, the `EditableText` inside it, or a `Text` of its decoration) it answers the error, hint, label, helper, counter, max length, enabled and checked state and value, and which of them the widget can report at all (`supports`, with the reason for the rest in `unsupported`): `error: null` for a field with no error and for a widget with none to read are told apart. A secret field never returns its value, by the rule `probe.read_text` uses: obscured now or at an earlier read (a password the app made visible, or rebuilt under the same key), and a generic `FormField` over an obscured input, also after its builder has swapped that input for a masked text or a visible one; it answers `obscured: true` and `value` is not in `supports`. A generic `FormField` returns a value only when a visible `EditableText` below it shows that very text (one that draws its value itself has `value` unsupported), and its enabled state is unsupported. "Visible" is what the agent checks: painted by the selector rule, not under an `Opacity`, `AnimatedOpacity` or `FadeTransition` at 0 and with text that is not fully transparent (the same holds for the value of a `TextField` or `CupertinoTextField`); an `EditableText` that another widget covers, that is clipped, painted in the colour of its background or drawn tiny is still read. A property outside `supports` is always null. Enabled is read from each widget by the framework's own rule (a text field's `enabled` or its decoration's, the button of a `DropdownButtonFormField`, a radio with or without a `RadioGroup`, `CupertinoTextField`, `CupertinoSwitch`, `CupertinoCheckbox`); `is enabled` and `is disabled` are not changed by this. A `DropdownButtonFormField` has no max length to read. In a `FormField` that holds several inputs each input answers with its own error only (its decoration's, a checkbox's `isError` flag); an input with no error of its own has `error` unsupported there. A checkbox in such a group whose `isError` flag is off has `error` unsupported while the group has an error: the group draws it, and "no error" would not be what the screen shows. A control inside another field's decoration (a `Checkbox` in a `suffixIcon`) does not take that field's error, and a call with no `selector` is refused as invalid params. The call is new, so an older host is unaffected; a host that asks an older agent finds no `field_checks` in the handshake. `CupertinoCheckbox` now has a checked state (`is checked` and `tap ... checked` read it).
- Added (FP-314): the `probe.selector_bounds` answer carries `count`, how many widgets the selector matches, and `matches`, the box of each of them (up to 100), so a redaction can cover every match. `x`, `y`, `width` and `height` are the first match, as before; an older CLI ignores the two new fields. A match that cannot be measured (a transform that gives no finite rectangle, a render object that is not laid out) is counted and has no entry, so `count` can be larger than the number of boxes, and the CLI then sends nothing.
- Fixed (FP-314): `probe.selector_bounds` answered "Widget not found" when the first match had no box of its own (a keyed `SliverPadding` or `SliverToBoxAdapter`), although the widget was on the screen. Such a match is now measured through what it draws: the rectangle around its own paint bounds and its nearest box children. "Widget not found" (-32001) is now only a selector that matches no widget; a first match that cannot be measured is the error -32002 with the number of matches.
- Changed (FP-314): the box of `probe.selector_bounds` is where the widget is drawn. The widget's paint transforms up to the view (`Transform.scale`, a rotation, a translation, a `FittedBox`) are applied and the box is the upright rectangle around the result; before, it was the transformed top-left corner with the untransformed size. A widget under no transform has the same box as before. **Behaviour change under a transform:** the centre of the box is the same point as before only under a translation. Under a scale or a rotation the centre moves (the old box was the transformed top-left corner with the untransformed size), so a percent point on such a widget (`tap "Item" at 50%,50%`) and a tap the recorder writes for it land where the widget is drawn, which is not where they landed before. Taps do not use this method inside the agent and are unchanged; the CLI's widget crop, redaction, percent points and recorder do.
- Changed (FP-314): `probe.selector_bounds` answers the count and the box of every match only to a caller that asks for them (`all: true`, which the CLI from 0.35.0 sends in every use of the call). One match: every caller gets the answer it always got (`x`, `y`, `width`, `height` of the first match), and a caller that asks gets `count` and `matches` besides. Several matches and a caller that does not ask: the answer is the error `assert_failed` (-32002), `... matches N widgets, and this caller measures the first one only: name a single widget ... or use probe 0.35.0 or later`, never the first box alone, never "widget not found" (a host skips a redaction rule on that one). Why: a CLI before 0.35.0 covers the first box only and ignores every other field, so the first box of several would let it send a picture with the other matches visible; it stops on any error (release `e81edb66`, `internal/runner/executor.go:1753-1755`). The price falls on that CLI and an updated agent: a percent point on a widget (`tap "Item" at 50%,50%`), `take screenshot ... of` with a selector that matches several widgets now fails with that message instead of using the first match, and the recorder's lookup of a target (`internal/record/recorder.go:210-215` at `e81edb66`) is an advisory warning, so the step is still recorded, without its target; naming one widget (an `#id`, a more specific text, `2nd "Item"`) works, as does updating the CLI. No match is still "widget not found".

## 0.34.0 - 2026-12-05
- Capabilities reported in the `probe.ping` handshake since 0.33.0: `type_at_caret` (FP-279), `selector_state` (FP-259), `selector_chains` (FP-241), `text_match` (FP-258) and `launch_arguments` (FP-262). The CLI refuses a step that needs one an older agent does not report, except bare `type`, which falls back to replacing the text and warns.
- The screenshot answer carries `keyboardInset` (FP-278), and on an iOS simulator the agent writes the port it listens on to `tmp/probe/port` (FP-281); neither is a capability, and an older CLI or an older agent ignores them.
- **Behaviour changes**: a step under the on-screen keyboard fails or, with `close_keyboard`, closes it first (FP-277); bare `type` inserts at the caret (FP-279); `enabled` and `disabled` leave out a plain `Text` (FP-279); `rotate`, `shake` and `toggle` return an error instead of answering ok. Use this agent with CLI 0.34.0 to get them; an older agent keeps the old behaviour.
- Added (FP-278): the `probe.screenshot` answer carries `keyboardInset`, the height of the on-screen keyboard in logical pixels (the view's bottom inset), when one is up. The capture itself is still the Flutter surface only; the CLI uses the field to say next to a surface-only frame that the keyboard is not in it, and takes the device's whole screen on a simulator or emulator. An older agent does not send it and the CLI then says nothing about the keyboard.
- Changed (FP-279): `type` with no target (`type "x"`, the focused field) inserts the text at the caret of the focused field, replacing a selection, as the keyboard does, instead of replacing the whole text; `type "x"` into a named field still sets the whole text. The agent reports the new capability `type_at_caret`; an older agent replaces the text and the CLI warns.
- Fixed (FP-279): a scroll step (`scroll`, `scroll ... until`) that is undone, or that runs while the view changes size (the on-screen keyboard sliding in), waits until the view has had the same size on three looks 50 ms apart (two seconds in all) and steps again, and `scroll ... until` waits once for a keyboard that is already moving; on an iOS simulator `scroll up until` right after typing used up its 25 steps before the keyboard stopped.
- Fixed (FP-279): a state word on a selector (`tap "Save" enabled`, `disabled`) leaves out a widget that is not a control the agent reads and sits in none (a plain `Text`); `see ... is enabled` is unchanged.
- Added (FP-281): on an iOS simulator the agent writes the port it really listens on to `tmp/probe/port` (written before the token) next to the token file, so the CLI reaches the right simulator when several share the Mac's loopback and the agent of a later one moved up from 48686. The port search itself is unchanged. An older CLI ignores the file.
- Fixed (FP-277): `tap`, `long press`, `double tap` and `type ... into` on a target whose center lies under the on-screen keyboard (at or below the top edge of the view's bottom inset) fail with `... is under the on-screen keyboard at (x, y); the keyboard starts at y=...`, instead of passing while a person could not touch the target; a selector with `close_keyboard: true` (the CLI sends it for `--close-keyboard-before-action`) closes the keyboard first (the focus is released, the step waits up to 2 s for the inset to go) and does the step. A keyboard still sliding in or out gets 400 ms to settle. `tap` no longer requests focus for a text field that is not the target or part of it (a tap on a button used to focus the first field of the enclosing form).
- Selectors take `chain` and `also` (FP-241): `chain` lists the outer containers of a positional selector, nearest first (`"Buy" in #row in #list`: the "Row" must itself be inside the list, each step at any depth and never the widget itself), and `also` lists the further operands a `containing` selector's subtree must hold (`#card containing "A" and "B"`: every one of them). Both are lists of `{text, is_id}`. The agent reports the new `selector_chains` capability, so the CLI refuses these selectors for an older agent instead of letting it match on the first container or the first operand alone.
- Selectors take a `state_filter` (`enabled`, `disabled`, `checked`, `focused`, `selected`, `filled`, `empty`): only the widgets in that state are found, read the way `see ... is <state>` reads them (a widget whose state cannot be read is not in it). It filters before an ordinal counts and after a scoped selector has found its widget, and a not-found message for such a selector says how many widgets match without the state. The agent reports the `selector_state` capability.
- Selectors take a `match` mode for their own text: `exact` (the widget's whole text, folded when `loose`) and `regex` (a regular expression that must match the whole text, like Maestro's text selector; case-insensitive when `loose`). The default stays a substring. A container or an anchor of a scoped selector is still a substring. A pattern that is not a valid regular expression fails the step with the reason. The handshake reports the `text_match` capability.
- Added (FP-262): `ProbeLaunchArguments` (`current`, `has`, `value`, `listenable`, `waitFor`) gives the app the launch arguments the CLI passed to the OS (`open the app with "..."`, `project.launch_arguments`): Dart cannot read process arguments or intent extras, so the CLI reports them over the new method `probe.set_launch_args` after it connects, and the handshake reports the capability `launch_arguments`. Empty for an app started by hand. Backward compatible; an older agent ignores the report.
- Changed: the `rotate`, `shake` and `toggle` device actions return an error (`rotate is not supported on <platform> by the agent: ...`) instead of answering ok and doing nothing. The CLI performs rotate and shake from the host and sends toggle as a tap, so a normal run never reaches the agent with them.

## 0.33.0 - 2026-12-04
- No change to the agent's protocol or behaviour. The version moves with the CLI release; the handshake still reports the same capabilities as 0.32.0.

## 0.32.0 - 2026-12-04
- `see` takes the state check `selected` (a tab, a navigation or bottom navigation destination, a choice, filter or input chip, a list tile) and the check `appearance` with `check_val` `dark` or `light` (the platform brightness, no selector); the handshake reports the `see_selected` capability.
- Selectors take an `#id` as the operand of `in`, `below`, `above`, `left of` and `right of` (`text_is_id`, `ref_is_id`), and a new `containing` selector finds the widget whose subtree holds a text or an `#id`; the handshake reports the `scoped_selectors` capability.
- New `probe.read_text` method: returns the text of the widget a selector matches (a container reads as the texts below it; an obscured field is refused), and the handshake reports the `read_text` capability.

## 0.31.0 - 2026-12-03
- Point gestures: `tap_at`, `long_press_at` and `swipe_at` accept `unit: "percent"` (share of the screen) as well as logical pixels, and the handshake reports the `point_input` capability.

## 0.30.0 - 2026-11-29
- **`ProbePairingOverlay`: show the pairing code without writing any UI.** Wrap the app once (`runApp(ProbePairingOverlay(child: MyApp()))`) and hold two fingers on the screen for about a second to show a card with the code from `ProbeAgent.startPairing()`; `ProbePairingOverlay.show()` shows it from the app's own control. It draws above the app (no Navigator, no Material, no layout change), takes the touches while the card is up, ends the session when the card is closed or the overlay is removed, and returns the app unchanged in a build without the agent.
- **Pairing with Studio.** `ProbeAgent.startPairing()` opens a session with an 8-digit code (returned as a `PairingOffer`, shown by the app) that `POST /probe/pair` trades for the token, once, within one minute, in five tries; `ProbeAgent.stopPairing()` ends it. Every request made while a session is open counts as a try, the code is compared in constant time, and with no session open the endpoint answers like any request without a token. It exists only when the agent listens on the network (`PROBE_WIFI=true`). `GET /probe/status` adds `"pairing": true` while a session is open. The agent never prints the code.
- The announced name of a phone whose hostname is `localhost` or empty is now its model and system version (`Samsung SM-G991U1 (Android 15)`, `iPhone15,4 (iOS 27.0)`), read with no plugin (`getprop` on Android, `uname` through `dart:ffi` on iOS), falling back to `iOS device` or `Android device`. The name the owner gave the phone is never read. New internal module `device_info.dart` with conditional imports, so a web build compiles without `dart:ffi` or `dart:io`.
- A phone announces itself on the local network as `iOS device` or `Android device` when its hostname is `localhost` or empty (what iOS and Android usually report), instead of as `localhost`. A hostname that names the device is still used, and `flutter-probe-agent` is the name on any other platform. A custom `ProbeAdvertiser` receives the same name.

## 0.29.0 - 2026-11-28

- No agent change (`flutter_probe_agent` is released in step with the CLI).

## 0.28.1 - 2026-11-26

- No agent change (`flutter_probe_agent` is released in step with the CLI).

## 0.28.0 - 2026-11-26

- Fixed: on an app that uses `package:material_ui` or `cupertino_ui` (Flutter 3.50+), `is enabled` passed on a disabled button: the agent reads the state from the classes of `package:flutter/material.dart` and `cupertino.dart`, and a control of the standalone packages has the same name but another class (issue #852). Until those packages are supported, `is enabled`, `is disabled` and `is checked` refuse ("cannot be evaluated"), negated steps too, when the target is, holds or is inside a control with the name of one the agent reads but not its class. The framework's own controls, and an app's own controls with other names, are read as before; an app class with one of those exact names is refused too. The rule goes by class names, so an `--obfuscate` release build does not refuse.
- Fixed: `is enabled` passed on a disabled control when the id was on a wrapper around it (a keyed `SizedBox`, a `KeyedSubtree`, a `Semantics(identifier: ...)`), and `don't see ... is disabled` passed too (issue #860): the enabled reader looked at the target and its ancestors, never below. It now reads the target, then the first control it holds, then what holds it, as the checked reader does. A container whose id holds controls reads as them when they agree (all enabled, or all disabled), and refuses ("holds 2 controls that disagree") when they do not: put the id on the control to check.
- Added: the `probe.visible_summary` answer has additive keys for a reader that must know it saw everything: `editable_texts` (the value of every visible, non-obscured field, recorded even when a `Text` with the same text is already in the de-duplicated `texts`), `rich_texts` (visible `RichText`s that no `Text` and no `Icon` built), `max`, `counts` (distinct items seen per list) and `truncated` (a list saw more than `max`). `texts` and `keys` are unchanged, and so are the failure hints. An older CLI ignores the new keys.
- Fixed: a tap on a widget inside an `IgnorePointer` passed with no warning while the tap did nothing (issue #842), so even `--fail-on-warning` passed. The hit test skips the widget and stops at a pointer handler around it (often the list's own scroll listener), which the agent took for a parent `GestureDetector` taking the tap. Such a tap now gets the warning `tap target ... is inside an IgnorePointer, so it receives no taps`. A passive label inside an `IgnorePointer` under a parent that takes the tap (a common button structure) still gives no warning.
- Fixed: a widget found by its semantic label or tooltip read as empty text (issue #818). When no visible text matches, a text selector falls back to a `Semantics` label (an `Icon` or an `Image` with a `semanticLabel`) or a `Tooltip` message (an icon button), and the match is that `Semantics` or `Tooltip` element; the text read used by `contains`, `matching` and `appears matching` knew only `Text`, `RichText` and text fields, so `see "Logo" contains "Logo"` failed with `contains ""`. Such a match now reads as its label or message. A text field under a labelled `Semantics` or a `Tooltip` still reads as the field's text, and an obscured one as nothing, as before. Changed for an element that is itself a labelled `Semantics` and has no text field below it, when it is the match (by `#id` on a `Semantics(identifier:)`): it reads as its label where it read as `""` (`Semantics(identifier: "tot", label: "Total label", child: Text("42.00"))` found by `#tot` reads "Total label"; it never read "42.00"). Not changed: a widget found by `#id` whose only text is a tooltip reads as `""` (the id match is the button).
- Fixed: `see exactly N "<text>"` counted an ordinary `Text` twice (issue #800). A `Text` builds a `RichText` inside it, and both matched the text, so one `Text` was found 2 times; an ordinal (`2nd "Row"`) could pick the first `Text`'s inner `RichText`, and a text inside a container (`see "x" in "y"`) was doubled too. A `RichText` built by a `Text` that also matches is now left out, so each visible text is one match: a `Text`, a `Text.rich`, a `RichText` of its own and a button's label each count once. Breaking for a suite that relied on the doubling: `see exactly 2` for one `Text` now fails (assert the real count), and an ordinal that landed on the inner paragraph of a single `Text` (`tap 2nd "8"` where only one "8" is shown) now finds nothing (use `tap "8"`).
- Fixed: after a relaunch, a step could run on a screen laid out at 0×0. An app can draw its first frames with a 0×0 view for about a second after it starts (measured on an Android 15 emulator, about 1 to 1.2 s), and a `ListView` laid out then builds only its first child, so a `see` or `tap` right after `restart the app` saw half the screen (issue #793). The view's size changes the moment the engine reports it, but the widgets are laid out at it only in the next frame, and a request in between saw the 0×0 layout. The agent now records the size each frame was laid out at (from `ProbeAgent.start`), and every request first waits, at most 2.5 s, until a frame has been laid out at the view's real size. When it has, this is a synchronous check, with no await; after a resize (a rotation) a request waits for at most one frame. It never waits when the app has no view or is not in the foreground, and after one capped wait it does not wait again until the view's size changes (other metrics, such as keyboard insets, do not count). `ProbeAgent.start()` does not initialise the Flutter binding: an app may install its own binding after starting the agent. The frame callback is added when a binding exists: at `start()` if the app made it first, otherwise on the agent's first request under the app's binding. Under a test binding (frames only on `pump`) the agent keeps the earlier rule, as it already did for settling. Adding the callback never throws; until it is added, the earlier rule applies. `probe.ping` reports the wait in `view_ready_ms` (0 when none), and the capability `waits_for_view_size` is added. Both are for diagnostics: an older CLI ignores them.

- Added: `probe.ping` and `GET /probe/status` also report `app_id`, the application id of the app the agent runs in: on Android the process name (`/proc/self/cmdline`, the package name unless the app sets `android:process`), else the build define `PROBE_APP_ID`. Left out when it is not a plain application id (dot-separated segments of letters, digits, `_` and `-`, at most 255 characters); nothing is guessed. The status endpoint needs no token, like the version it reports.
- Changed (breaking for a suite that asserts a password field's value): the value of an obscured field (`obscureText: true`, Material or Cupertino) is never a match target of any selector. A text selector used to match `EditableText.controller.text` of an obscured field, so `see`, `wait until ... appears`, `tap` and `selector_bounds` by the typed text, or by a prefix of it, found the field, which let a test learn the value one prefix at a time. The field is still found by its id, key, label or hint. A failure message on a screen that has an obscured field says "an obscured field's value is never searched", whatever was asked. A suite that asserts such a value with `see "<value>"` will now fail: that is the point; assert something the field does not hide (a label, a mirror of its length, or what the app does after the input).
- Fixed: `see "..." is checked` read a radio under Flutter's `RadioGroup` API as never checked. Since that API the group value is kept by the `RadioGroup` above the radios, and the agent compared a radio's value with its own `groupValue`, which is null there. It now uses the radio's own group value when it has one (the older form still works, and wins over a group above it), else the group value of the nearest `RadioGroup` above it (nothing selected selects nothing), for `Radio`, `RadioListTile` and `CupertinoRadio`. When the radio has no group value of its own and no `RadioGroup` is found, or the group's value cannot be read, the answer is "not a checkable control", never a wrong yes or no. Limits: `RadioGroup` is found by its class name, so a build that renames classes (an obfuscated profile or release build) does not find it, which gives the "not a checkable control" answer; an app's own widget named `RadioGroup` that has a `groupValue` is read as a group. The tests of the real `RadioGroup` are in `test_radiogroup/` and are run by hand (see its README).

- Added: `probe.ping` also reports, when the app's build knows them, `flutter_version`, `flutter_channel`, `framework_revision` and `dart_version`: the Flutter and Dart that BUILT THE APP (the Flutter tool puts them into every app build as compile-time defines, which the agent reads directly), not the Flutter that published this package. Each is left out when unknown, empty or not plain version text (letters, digits, dots, dashes and plus signs, at most 64 characters); the Dart version falls back to the running VM's. An older CLI ignores the fields and an older agent sends none. A fork or a custom embedder can report values that are not the real ones.
- Added: `see #field is filled` and `see #field is empty` (and their `don't see` forms): whether a text field holds at least one character. The check asks only whether the length is above zero, so the value is in no answer, error or hint, and an obscured (password) field is answered like any other. It looks at the matched widget and below it, never at an ancestor or a sibling, so a label next to a field cannot be mistaken for it; a widget that is not exactly one text field (a label, a button, a container with none or several fields) is refused (`is not a text field`, `holds N text fields`), also by a negated check, instead of passing. A pattern sent with it is refused (`invalid params`). The agent reports the new capability `see_filled`; an agent without it passes any state word it does not know, so the CLI refuses the step before sending it to one.
- Fixed: on Flutter 3.50 the children of an `IndexedStack` that are not shown, and the items of a closed `DropdownButton` (which keeps them in an `IndexedStack`), were seen: `see` passed and `don't see` failed (issue #900). Flutter 3.44 wrapped each hidden child in a `Visibility(visible: false)`, which the agent recognised; 3.50 does not, and the hidden child stays mounted at its size. A widget under a child that is not at the stack's `index` is now not visible (a `null` index shows none, nested stacks count each level), in `see`, `tap`, the selectors, `probe.visible_summary` and the device view. An ordinary `Stack` is unchanged.
- Fixed: a `scroll` with no selector no longer moves a list on a page an `IndexedStack` does not show. The agent ranks scrollables by whether they can be scrolled and receive touches, so a long list on a page that is not shown beat a short one on the shown page and was moved, while the screen stayed as it was. Pages the stack does not show are skipped.

## 0.27.0 - 2026-11-11

- Fixed: the agent reports its package version at handshake. It reported 0.26.0 in 0.26.1, so the CLI warned of a version mismatch even when the versions matched. A test now fails when the two differ.

## 0.26.1 - 2026-10-26

- Security: secret text in password and credential-named fields is no longer listed or read as text in warnings, widget summaries or recordings.

## 0.26.0 - 2026-10-14

- Added: device view methods, all additive and for debug or profile builds only: `probe.tap_at`, `probe.long_press_at`, `probe.swipe_at` (pointer events at logical coordinates), `probe.type_text` (inserts into the focused field), `probe.hit_test` (the widget at a point), `probe.dump_tree` with `bounds: true` (nodes with logical-pixel bounds), and `scale` on `probe.screenshot` (the reply also carries `width`, `height`, `logicalWidth`, `logicalHeight` and `dpr`). An older CLI never sends them.
- Added: `probe.screenshot` accepts `inline: true`. The image is returned in the answer only and the agent deletes its temporary copy, so a client that asks for frames several times a second (Studio's live view) no longer leaves thousands of PNGs in the device's temp directory. Without the flag the answer is unchanged, and an older agent ignores the flag.

## 0.25.2 - 2026-10-13

- No agent change (`flutter_probe_agent` is released in step with the CLI).

## 0.25.1 - 2026-10-12

- No agent change (`flutter_probe_agent` is released in step with the CLI); the README install snippet now points at 0.25.

## 0.25.0 - 2026-10-12

- Added: `probe.perf_start` takes an optional `frameBudgetMs` (default 16.7): frames above it count as slow in that window. The snapshot and the start reply report the budget in use (`frameBudgetMs`); an older agent ignores the parameter and the CLI warns.

## 0.24.0 - 2026-10-11

- Fixed: `double tap` and `long press` on a target that something else covers now return the same "covered by another widget" warning as `tap` (they used to succeed silently); `--fail-on-warning` turns it into a failure.

## 0.23.0 - 2026-10-10

- Added: `probe.perf_start` / `probe.perf_snapshot` / `probe.perf_stop`: frame timings (build/raster, slow-frame share, p50/p95/p99/max) from the engine's timings callback and resident memory sampled every 250 ms, between a start and a stop. `perf_stop` waits about a second for the last batch of frame timings.

## 0.22.1 - 2026-10-09

- Changed: HTTP capture also redacts `x-goog-api-key`, `api-key`, `x-auth-token`, `x-access-token`, `x-amz-security-token`, `x-csrf-token`, `x-xsrf-token` headers and the values of credential query parameters (`key`, `api_key`, `access_token`, `token`, `id_token`, `refresh_token`, `auth`, `secret`, `password`, `sig`, `signature`) in logged URLs (reported by a user review of 0.22.0).

## 0.22.0 - 2026-10-09

- Added: the agent records the app's `dart:io` HTTP traffic (`HttpOverrides`; method, URL, status, duration, redacted headers, 64 KB bodies, last 300 exchanges; `PROBE_HTTP_CAPTURE=false` disables) and answers `probe.http_log` / `probe.http_clear`.
- Changed: `probe.mock` is now effective (it was only stored): matching requests are answered with the given status, body, headers, delay or connection failure (served by a loopback server so the app's client sees real HTTP). Mocks match a method and a path with `*` wildcards (or a full URL).

## 0.21.0 - 2026-10-09

- No agent change (`set language`, `--locale`/`--locales` and `l10n "key"` live in the CLI); version aligned.

## 0.20.0 - 2026-10-09

- Added: loose text matching (`loose` selector flag, `probe test --match-loose`): case, accents/diacritics, typographic apostrophes and dashes, full-width forms, invisible characters and whitespace fold on both sides (`lib/src/textfold.dart`, identical to the CLI via a shared fixture). Off by default.
- Fixed (regression in 0.19.2+): `scroll down in "<anchor>" until X appears` failed with `Widget not found: text("<anchor>")` once the anchor had scrolled off screen, because the scrollable was re-resolved from the anchor on every step. It is now resolved once.
- Fixed: `wait for idle` (and the settle after every action) returned before the UI reflected a tap. A `setState` schedules a frame, but the scheduler phase still reads idle until it starts, so the next `see` read the stale tree ("UI one tap behind", intermittent, seen on bottom sheets). The settle check now lets a requested frame run first (bounded to 250 ms, so a screen that animates forever does not stall actions).

## 0.19.5 - 2026-10-09

- No agent change (iOS driver and Android dialog fixes in the CLI); version aligned.

## 0.19.4 - 2026-10-08

- No agent change (iOS `clear app data` fix in the CLI); version aligned.

## 0.19.3 - 2026-10-08

- Fixed: the target of a bare `scroll` / `swipe` ranks scrollables that can scroll (extent > 0, physics accepting user input) before ones that cannot (a non-scrollable PageView).

## 0.19.2 - 2026-10-08

- Fixed: tap, long press, double tap, type and clear scroll a built but off-screen target into view (since 0.19.0 they failed on it).

## 0.19.1 - 2026-10-08

- No agent change (iOS `clear app data` fix in the CLI); version aligned.

## 0.19.0 - 2026-10-08

- Fixed: text/id lookups ignore widgets laid out entirely off screen and elements without a render object (mid-rebuild); `screenshot` retries while a boundary still needs paint.

## 0.18.1 - 2026-10-08

- Fixed: `probe.set_time_dilation` with a non-positive factor sets 0.001 instead of an invalid 0.

## 0.18.0 - 2026-10-08

- No agent change (implicit waiting is a CLI feature); version aligned.

## 0.17.2 - 2026-10-08

- No agent change (CLI migrate fixes); version aligned.

## 0.17.1 - 2026-10-08

- Fixed: the `checked` state check was missing and passed for every widget; it now reads Switch, SwitchListTile, CupertinoSwitch, Checkbox, CheckboxListTile, Radio, RadioListTile, FilterChip and ChoiceChip.

## 0.17.0 - 2026-10-08

- Fixed: `is disabled` / `is enabled` use the control enclosing the matched text (button, icon button, FAB, text field, switch, checkbox).
- Added: `wait` accepts a `pattern` for `appears` (`matching`); text selectors fall back to Tooltip messages and Semantics labels when no visible text matches.

## 0.16.9 - 2026-10-08

- Fixed: bare `type` / `clear` (empty selector) act on the focused text field (error when none is focused).
- Fixed: `see` / `wait until` find content of a page under a see-through route (dialog, bottom sheet, popup), for example a SnackBar.

## 0.16.8 - 2026-10-08

- Fixed: `probe.see` applies the `pattern` parameter (`matching`); it was received and ignored.

## 0.16.7 - 2026-10-08

- Added: device action `press_enter` (keyboard action key on the focused text field; warns when nothing has focus).

## 0.16.6 - 2026-10-07

- Fixed: a tap whose point is received by nothing (clipped, off screen, under the keyboard) produces the covered
  warning (when the screen also did not change) instead of a plain success; the warning mentions an open keyboard.

## 0.16.5 - 2026-10-06

- Changed: `go back` at the root route is a no-op with a warning instead of leaving the app (Android).
- Fixed: the "covered by another widget" tap warning is only reported when the tap also changed nothing on screen
  (no more false positives on SnackBar actions); `tap` prefers the reachable copy among several matches.

## 0.16.4 - 2026-10-06

- Fixed: `tap` prefers the reachable widget among several matches and warns about a covered target only after it stays
  covered for ~0.6 s (FP-21).

## 0.16.3 - 2026-10-06

- Fixed: `tap` waits (up to 2 s) until the target is hit-testable after a scroll, and only warns when the widget at the
  tap point is unrelated to the target (FP-20).

## 0.16.2 - 2026-10-06

- Changed: `tap` returns a `warning` in its result when another widget covers the tap point (the tap still happens), and
  waits up to 1.5 s while a scrollable around the target is still scrolling (Flutter ignores pointer events during
  scroll activity) (FP-19).

## 0.16.1 - 2026-10-06

- No agent change. Version bump to match the CLI release 0.16.1 (the 0.16.0 CLI release failed to build on Windows; see the root
  changelog).

## 0.16.0 - 2026-10-06

- Fixed: a bare `scroll` chose the largest scrollable even when it was a hidden `IndexedStack` tab; it now prefers a
  scrollable that receives touches at its center (FP-16).
- Fixed: id selectors in error messages read `id("#key")`; they now read `#key`.
- Docs: full agent reference in the README (build flags, ports and tokens, modes, troubleshooting) and a documentation
  link on pub.dev. The agent still has no native plugin dependency.

## 0.15.0 - 2026-10-06

- Fixed: `agent_version.dart` reported 0.13.0 in 0.14.0, causing a bogus CLI/agent version-mismatch warning.
- **BREAKING (WiFi auto-discovery only):** the core agent no longer depends on `bonsoir`. A native plugin in an
  app's dependencies is linked into every build of that app, release included (size, privacy, a possible
  local-network prompt) regardless of `--dart-define=PROBE_AGENT`. mDNS advertising is now an optional hook:
  implement `ProbeAdvertiser` in your own app (copy-paste `bonsoir` example in the Studio docs) and pass it to
  `ProbeAgent.start(advertiser: ...)` in the build flavor that wants it. No separate package is published. Without
  it WiFi testing is unchanged (`--host <ip> --token <token>`) and the agent logs `PROBE_MDNS=off`. New public
  API: `ProbeAdvertiser`, `mdnsServiceType`. The advertised port is now the actually bound port (it used to be
  the preferred one even after a fallback) (FP-15).
- Fixed: the finder/executor resolved routes with `ModalRoute.of(element)`, subscribing queried elements to a
  route scope from outside a build; since 0.10.0 that could trip a framework assertion (red screen) after
  closing a sheet or dialog. Routes are now read without subscribing (`probeRouteOf`) (FP-13).

- Added: `probe.scroll` accepts `until` (selector) — scroll until the target is on screen, then
  `ensureVisible` it; stops early at the end of the list (FP-13).
- Added: `probe.wait` kind `idle` (route transitions + frames/animations/HTTP settled); `tap` waits up
  to 2 s for an in-flight route transition (FP-13).
- Added: `probe.visible_summary` RPC; `Widget not found` / `Timed out waiting for` errors now list the
  visible texts and keys (FP-13).
- Added: `--dart-define=PROBE_PORT=<n>` moves the agent off 48686 (pairs with `probe test --agent-port`).
- Fixed: `type`/`clear` assigned `controller.text`, which never reached `onChanged`/`inputFormatters`;
  they now use `EditableTextState.userUpdateTextEditingValue` like real keystrokes (FP-13).

## 0.14.0 - 2026-08-31

- Fixed: `tap #id` could invoke a Semantics-wrapped button's `onTap` directly even when something
  else (a modal barrier, a loading overlay, an unrelated `Stack` sibling) covered it on screen —
  `_tryDirectTap`'s Element-tree walk has no relationship to paint order. Now gated behind a
  read-only hit test (the same `hitTestInView` call Flutter's own pointer dispatch uses
  internally); only takes the direct-invoke fast path when the target is genuinely the topmost
  thing at its own screen position, otherwise falls through to the existing real hit-tested
  pointer tap (FP-10).

## 0.13.0 - 2026-08-15

- No agent-side changes — version kept in lockstep with the CLI's 0.13.0 release.

## 0.12.1 - 2026-08-15

- No agent-side changes — version kept in lockstep with the CLI's 0.12.1 release.

## 0.12.0 - 2026-08-15

- Fixed: the app-cache-dir copy of the ProbeAgent's reconnection token was written once, at
  server startup, to a directory Android documents as clearable by the OS at any time (confirmed
  reproducible: the file disappeared permanently, mid-session, after visiting a screen that
  touches `ImagePicker` — PT-27). The existing every-3-second `PROBE_TOKEN=` log re-print now also
  re-attempts the file write, so a cleared cache dir gets a fresh copy back within seconds instead
  of staying gone — and permanently breaking reconnection — for the rest of the session.
- Fixed: `_textOf` only read `Text`/`RichText` widgets, so `see #field contains "..."` silently
  returned an empty string for any `TextField`/`TextFormField` selector (the check always failed,
  reporting `contains "", not "<expected>"`). Now reuses the existing `_findTextController`
  up/down search (already used for tap-to-focus and `clear()`) to find the underlying
  `EditableText`'s controller when the matched widget isn't `Text`/`RichText`/`EditableText`
  itself.

## 0.11.0 - 2026-08-14

- Added: `ProbeFinder.boundsFor` and a new `probe.selector_bounds` RPC method —
  resolves a widget's full on-screen pixel bounding box (origin + size), not
  just the center point `dump_tree`/`_elementInfo` already expose. Used by the
  CLI to black out configured regions of a screenshot before it's sent to an
  AI provider for `see "..." with ai` assertions (FP-1). No behavior change
  for any existing selector/finder call.

## 0.10.4 - 2026-07-06

- Fixed: the `ordinal` selector kind (`tap 1st ...`, `tap 2nd ...`, etc.) always matched
  by displayed text only, even when combined with an `#id` selector — `1st #card_id`
  silently matched nothing, since `#card_id` isn't real on-screen text. Now checks for
  the `#` prefix and matches by key instead when present, mirroring the plain `id`
  selector kind (PT-26).

## 0.10.3 - 2026-07-06

No changes to this package's own code — bumped to stay in lockstep with the CLI's
version. This release's fixes (PT-23: recipe calls starting with "open" misparsed;
PT-24: hyphenated recipe names misparsed) are entirely in the Go CLI's parser/lexer.
Full detail in the root CHANGELOG's `[0.10.3]` section.

## 0.10.2 - 2026-07-06

No functional changes — a test-only addition (`test/sequential_focus_autofocus_test.dart`)
locking in correct sequential tap+type behavior when a field auto-focuses on page load,
after a reported regression (PT-21, reopened) was re-investigated and found not to
reproduce. Full detail in the root CHANGELOG's `[0.10.2]` section. Version bumped purely
to stay in lockstep with the CLI's version.

## 0.10.1 - 2026-07-05

No changes to this package's own code — bumped to stay in lockstep with the
CLI's version (used for the `probe.ping` version-mismatch check). This patch
release's fixes (ProbeScript's `wait for ...` parsing, plus two CI-only
automation fixes) are entirely on the Go CLI/tooling side. Full detail in the
root CHANGELOG's `[0.10.1]` section.

## 0.10.0 - 2026-07-05

A hardening release — every fix below was found and verified against a real
device, working through a backlog of real E2E test issues surfaced by driver
projects. Full detail on each is in the root CHANGELOG's `[Unreleased]`
section (also being cut as part of this release); this is the summary
relevant to apps embedding this package directly.

- `probe.ping` now returns `agent_version` (this package's version) alongside
  `ok`, and accepts an optional `client_version` field from the CLI. Part of
  the CLI↔agent version-compatibility handshake. Both fields are additive and
  ignored by older CLIs/agents that don't know about them.
- Fixed: the version reported in mDNS advertisements and `GET /probe/status`
  had drifted to `0.7.0` while this file's version moved on — corrected to
  match `pubspec.yaml` and moved into its own `agent_version.dart` file.
- Fixed: `scroll`/`swipe` could report success while producing zero visible
  movement (a single-jump synthetic drag, and stale content from a route
  mounted underneath the current one both resolving as visible).
- Fixed: `tap #id` could leave a text field genuinely unfocused, and the
  `focused` state check (`see`/`don't see #id is focused`) had a false
  positive matching ancestors of the selected element.
- Fixed: `tap #id`'s fast direct-invoke path now recognizes `InkResponse`
  (not just `InkWell`), covering more Material buttons before falling back
  to a real hit-tested pointer tap.
- Fixed: `wait until #id appears`/`disappears` always searched for the
  literal text `"#my_button"` instead of resolving the id — timed out on
  every non-text widget (icon buttons, etc.) regardless of visibility.
- Fixed: `close keyboard` and `close the app` were both complete no-ops.
  `close keyboard` now calls `FocusManager.instance.primaryFocus?.unfocus()`
  directly; `close the app` calls `SystemNavigator.pop()`.
- Fixed: `don't see #id is <state>` (negated state checks — `focused`,
  `enabled`, `disabled`, `contains`) silently ignored the checked state,
  degrading to a bare existence check.
- Fixed: `scroll` could lose the gesture arena to `Dismissible`-wrapped list
  rows and never actually scroll — now drives the nearest `Scrollable`'s own
  `ScrollPosition` directly instead of simulating a pointer gesture.
- Fixed: `take screenshot` could capture stale content from a previous route
  instead of the current screen (missing `waitForSettled()` call, and
  `_captureViaRepaintBoundary` had no route-awareness).

## 0.9.9 - 2026-05-13

- **`awaitSignal(String name)`** — new public function. Blocks until the CLI
  delivers `deliver signal "name"`. Returns the value string sent with the
  step (default `"true"`). Use to unblock any OS-level interaction not in
  the Flutter widget tree: push permission prompts, payment sheets, App
  Tracking Transparency, custom deep-link handlers, etc.
- New `probe.signal` JSON-RPC method handled by `ProbeExecutor`.

## 0.9.8 - 2026-05-12

- **`awaitBiometricResult()`** — new public function exported from
  `flutter_probe_agent`. Test apps in PROBE_AGENT builds call this instead
  of `local_auth.authenticate()` to receive the biometric match/no-match
  result from the CLI via the new `probe.biometric_signal` JSON-RPC command.
  Required on iOS 26+ simulator where `notifyutil` no-match notifications
  no longer resolve `LAContext.evaluatePolicy`.
- New `probe.biometric_signal` JSON-RPC method (`ProbeMethods.biometricSignal`)
  that delivers `true` (match) or `false` (no-match) to a pending
  `awaitBiometricResult()` Dart Completer.

## 0.9.7 - 2026-05-12

- Version bump to match CLI v0.9.7. No agent code changes — biometric
  authentication is driven via simctl/adb from the CLI, no on-device
  agent involvement needed.

## 0.9.6 - 2026-05-12

- Version bump to match CLI v0.9.6. No agent code changes — annotation DSL
  completeness work is in the flutter_probe_annotation &
  flutter_probe_gen packages.

## 0.9.5 - 2026-05-12

- **Fix: iOS/Impeller screenshots** — `take_screenshot` previously called
  `OffsetLayer.toImage()` on the root render view, which on iOS with the
  Impeller renderer returns a GPU-backed texture whose `toByteData(png)`
  is `null` — silently breaking screenshot capture. The agent now
  primarily captures via the largest visible `RenderRepaintBoundary` in
  the widget tree (Impeller-supported), and falls back to the old
  `OffsetLayer.toImage()` path only when no boundary is found (Skia).
  Awaits `WidgetsBinding.instance.endOfFrame` before capture so the
  latest frame is always in the image. Uses the actual view's
  `devicePixelRatio` rather than a hard-coded `2.0`.

## 0.9.4 - 2026-05-09

- Version bump to match CLI v0.9.4. No agent code changes — the .mcpb
  Claude Desktop Extension is a CLI/server-side packaging change.

## 0.9.3 - 2026-05-09

- Version bump to match CLI v0.9.3. No agent code changes in this release.
  Annotation-driven test generation is delivered by the new
  flutter_probe_annotation and flutter_probe_gen packages.

## 0.9.2 - 2026-05-09

- Version bump to match CLI v0.9.2. No agent code changes in this release.
  Step feedback improvements are CLI-side only.

## 0.9.1 - 2026-05-09

- Version bump to match CLI v0.9.1. No agent code changes in this release.
  MCP parity improvements are CLI/server-side only.

## 0.9.0 - 2026-05-09

- Version bump to match CLI v0.9.0. No agent code changes in this release.
  Composite tests are a CLI-only feature — the agent runs identically on each
  participating device and is unaware of the multi-device coordination layer.

## 0.7.0 - 2026-05-02

- **mDNS auto-discovery** — when running in WiFi mode (`PROBE_WIFI=true`), the
  agent now advertises itself over Bonjour/NSD as `_flutterprobe._tcp` so
  Studio (and any compatible client) can discover physical devices on the LAN
  without manual IP entry. The token is deliberately NOT included in TXT
  records — anyone on the same network would be able to read it. The agent
  still prints `PROBE_TOKEN=...` to logs as before.
- New dependency: `bonsoir: ^5.1.10`. Localhost-only deployments (no
  `PROBE_WIFI`) skip mDNS bring-up entirely so apps that only test on
  simulators pay zero overhead.

## 0.6.0 - 2026-04-26

- Version bump to keep in sync with CLI v0.6.0
- New RPCs: `probe.open_link`, `probe.set_time_dilation`, `probe.set_output`, `probe.drain_output`
- Relational selectors: `findRelational` resolves widgets by spatial relation (`below`, `above`, `left of`, `right of`) using `RenderBox` positions
- New asserts: `see "X" is focused` (FocusManager.primaryFocus check)
- New waits: `wait for animations to end` (polls `SchedulerBinding.hasScheduledFrame`)

## 0.5.7 - 2026-04-26

- No agent changes — version bump to keep in sync with CLI

## 0.5.6 - 2026-04-02

- Add Homebrew tap support (`brew tap AlphaWaveSystems/tap && brew install probe`)

## 0.5.5 - 2026-04-02

- License changed from BSL 1.1 to MIT — free to embed in any Flutter app, including commercial and proprietary

## 0.5.4

- Restructured README: clear two-part system explanation (CLI + agent)
- Added CLI installation instructions (go install, GitHub Releases)
- Step-by-step getting started guide (install CLI → add agent → write test → run)
- Architecture diagram showing CLI ↔ agent communication

## 0.5.3

- Automated publishing via GitHub Actions (OIDC, no secrets needed)
- Publish workflow chains after Release workflow success

## 0.5.2

- Fix pub.dev score: shorten description to under 180 chars
- Fix dartdoc angle bracket warning in plugin.dart
- Reduce public API to `ProbeAgent` and `isProbeEnabled` only

## 0.5.1

- HTTP POST endpoint (`POST /probe/rpc`) — stateless fallback transport for physical devices
- WiFi testing mode (`PROBE_WIFI=true`) — binds to `0.0.0.0` for network access
- Pre-shared restart token — enables `restart the app` over WiFi without USB
- Direct `onTap` fallback for `Semantics`-wrapped widgets on physical devices
- Unique pointer IDs for synthetic gestures (prevents collision with real touches)
- `sendFn` setter on `ProbeExecutor` for HTTP request routing

## 0.5.0

- Profile mode support — `ProbeAgent.start()` works in profile builds
- Release mode safeguards — blocked by default, opt-in via `allowReleaseBuild: true`
- WebSocket ping/pong keepalive (5s interval)
- Widget finder visibility filtering (Offstage, Visibility)
- Token file persistence for both iOS and Android

## 0.2.0

- Initial release with WebSocket server, JSON-RPC 2.0 protocol
- Widget finder: text, key, type, ordinal, positional selectors
- Touch gestures: tap, double tap, long press, swipe, scroll, drag
- Text input via TextEditingController
- Screenshot capture with base64 encoding
- Triple-signal UI synchronization
- Test recording engine
- Clipboard copy/paste
- URL launcher interception
