# probe_flutter_fixture

Flutter twin of the native fixture apps in `../android` and `../ios` — see the parent
`native-test-apps/README.md` for the shared element table and cross-framework story.

## Pair with Studio

In a build with `PROBE_WIFI=true` the app bar of the default screen has a link icon (`pair_with_studio`, tooltip "Pair with Studio"). The whole app is wrapped in the agent's `ProbePairingOverlay` (`main.dart`), so holding two fingers on any screen shows the same code card without the icon; the icon calls `ProbePairingOverlay.show()` (`lib/pairing_button.dart`). The default screen's eight elements are unchanged.
## Staying awake

The fixture keeps the phone's screen on while it is in front (Android: the keep-screen-on window flag in `MainActivity`; iOS: the idle timer is off in
`AppDelegate`). A phone that locks takes the app to the background, and the agent then stops answering and stops advertising, so a test or Studio's WiFi
search would lose the device without saying why. This is for this fixture only; the agent itself does not change the phone's sleep behaviour, and the
phone sleeps normally once the app is closed.

## The widget family screens

One screen per widget family of the compatibility catalog (`docs/compat/MATRIX.md`), chosen at build time. Every element has a semantics identifier and a key of the same name (`wf_...`) and shows its state as text.

```bash
flutter build apk --debug --dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_WIDGETS=selection   # or textinput, buttons, navigation, display, lists, dialogs, progress, layout, gestures, points
probe test probe-tests/widgets/selection.probe --config probe.yaml --device <serial>
```

Families so far: `selection` (checkbox, switch, radio group, slider, Cupertino switch), `textinput` (plain, form, obscured, multi-line and Cupertino fields, a generated id `wf_generated_id` that changes on every launch and a target field `wf_target_field` for `store text of`, `copy text of` and `erase N characters`), `buttons` (elevated, filled, outlined, text, icon, floating action, Cupertino, with an icon, disabled, with a long press), `navigation` (an app bar with a title and a search action, a pushed route, `go back`), `display` (a plain `Text`, a `Text` cut with an ellipsis, `Text.rich` and `RichText`; an `Icon` and an `Image` with a semantic label, a `CircleAvatar`, a `FlutterLogo` that counts taps), `lists` (a lazy `ListView.builder` of 200 rows with a page each for a `GridView.count`, a `CustomScrollView` with a `SliverList`, a `SingleChildScrollView` and tiles: `Card` with `ListTile`, `CupertinoListTile`, and a list inside a `Scrollbar`), `dialogs` (an `AlertDialog`, a `CupertinoAlertDialog`, a `CupertinoActionSheet`, a modal bottom sheet and a `SnackBar` with an action), `progress` (a spinner shown for 3 seconds then replaced by a text, one that never goes away, a progress bar with a value), `layout` (an `Opacity(0)` button, hidden and `Offstage` texts, `IgnorePointer` and `AbsorbPointer` buttons, a button covered in a `Stack`) and `gestures` (a text inside a `GestureDetector` or an `InkWell`, double tap and long press detectors, nested detectors, a detector with tap and double tap, a detector inside a keyed `Semantics` wrapper). The `selection`, `textinput`, `buttons`, `navigation` and `display` screens also end with a widget below the fold (after a space of one screen height plus 600 dp), which the suite of each scrolls to. The negative variants of a suite (every test must fail) are in `probe-tests/negative/`, named `.probe.expect-fail` so a directory run never picks them up; the header of each says how to run it. Two more screens are about the on-screen keyboard (FP-277): `keyboard` (a form that does not resize for the keyboard: the sign-in button `wf_kb_signin`, a long-press target, a double-tap target and a notes field sit at the bottom, under the keyboard once the email field has focus; state texts `Signed in: N`, `Held: N`, `Doubled: N`, `Notes: ...`) and `keyboardscroll` (a scroll view in a screen that resizes: the button is past the visible edge while the keyboard is up). Suites: `probe-tests/widgets/keyboard.probe`, `keyboardscroll.probe`; the same script under `--close-keyboard-before-action` is `keyboard_auto_close.probe.expect-flag`; the negative variants are in `probe-tests/negative/`. A suite waits 3 seconds after a relaunch before it focuses a field: a focus request made before the window has focus does not bring the keyboard up on an Android emulator. A screen is something to test against: it is not a claim that
Families so far: `selection` (checkbox, switch, radio group, slider, Cupertino switch), `textinput` (plain, form, obscured, multi-line and Cupertino fields), `buttons` (elevated, filled, outlined, text, icon, floating action, Cupertino, with an icon, disabled, with a long press), `navigation` (an app bar with a title and a search action, a pushed route, `go back`), `display` (a plain `Text`, a `Text` cut with an ellipsis, `Text.rich` and `RichText`; an `Icon` and an `Image` with a semantic label, a `CircleAvatar`, a `FlutterLogo` that counts taps), `lists` (a lazy `ListView.builder` of 200 rows with a page each for a `GridView.count`, a `CustomScrollView` with a `SliverList`, a `SingleChildScrollView` and tiles: `Card` with `ListTile`, `CupertinoListTile`, and a list inside a `Scrollbar`), `dialogs` (an `AlertDialog`, a `CupertinoAlertDialog`, a `CupertinoActionSheet`, a modal bottom sheet and a `SnackBar` with an action), `progress` (a spinner shown for 3 seconds then replaced by a text, one that never goes away, a progress bar with a value), `layout` (an `Opacity(0)` button, hidden and `Offstage` texts, `IgnorePointer` and `AbsorbPointer` buttons, a button covered in a `Stack`) `points` (a screen that logs where each pointer went down and came up, for `tap at`, `swipe from ... to ...` and a repeated tap; `probe-tests/widgets/points.probe`), and `gestures` (a text inside a `GestureDetector` or an `InkWell`, double tap and long press detectors, nested detectors, a detector with tap and double tap, a detector inside a keyed `Semantics` wrapper). The `selection`, `textinput`, `buttons`, `navigation` and `display` screens also end with a widget below the fold (after a space of one screen height plus 600 dp), which the suite of each scrolls to. The negative variants of a suite (every test must fail) are in `probe-tests/negative/`, named `.probe.expect-fail` so a directory run never picks them up; the header of each says how to run it. A screen is something to test against: it is not a claim that
Families so far: `selection` (checkbox, switch, radio group, slider, Cupertino switch), `textinput` (plain, form, obscured, multi-line and Cupertino fields, a generated id `wf_generated_id` that changes on every launch and a target field `wf_target_field` for `store text of`, `copy text of` and `erase N characters`), `buttons` (elevated, filled, outlined, text, icon, floating action, Cupertino, with an icon, disabled, with a long press), `navigation` (an app bar with a title and a search action, a pushed route, `go back`), `display` (a plain `Text`, a `Text` cut with an ellipsis, `Text.rich` and `RichText`; an `Icon` and an `Image` with a semantic label, a `CircleAvatar`, a `FlutterLogo` that counts taps), `lists` (a lazy `ListView.builder` of 200 rows with a page each for a `GridView.count`, a `CustomScrollView` with a `SliverList`, a `SingleChildScrollView` and tiles: `Card` with `ListTile`, `CupertinoListTile`, and a list inside a `Scrollbar`), `dialogs` (an `AlertDialog`, a `CupertinoAlertDialog`, a `CupertinoActionSheet`, a modal bottom sheet and a `SnackBar` with an action), `progress` (a spinner shown for 3 seconds then replaced by a text, one that never goes away, a progress bar with a value), `layout` (an `Opacity(0)` button, hidden and `Offstage` texts, `IgnorePointer` and `AbsorbPointer` buttons, a button covered in a `Stack`) and `gestures` (a text inside a `GestureDetector` or an `InkWell`, double tap and long press detectors, nested detectors, a detector with tap and double tap, a detector inside a keyed `Semantics` wrapper). The `selection`, `textinput`, `buttons`, `navigation` and `display` screens also end with a widget below the fold (after a space of one screen height plus 600 dp), which the suite of each scrolls to. The negative variants of a suite (every test must fail) are in `probe-tests/negative/`, named `.probe.expect-fail` so a directory run never picks them up; the header of each says how to run it. A screen is something to test against: it is not a claim that
Families so far: `selection` (checkbox, switch, radio group, slider, Cupertino switch), `textinput` (plain, form, obscured, multi-line and Cupertino fields), `buttons` (elevated, filled, outlined, text, icon, floating action, Cupertino, with an icon, disabled, with a long press), `navigation` (an app bar with a title and a search action, a pushed route, `go back`), `display` (a plain `Text`, a `Text` cut with an ellipsis, `Text.rich` and `RichText`; an `Icon` and an `Image` with a semantic label, a `CircleAvatar`, a `FlutterLogo` that counts taps), `lists` (a lazy `ListView.builder` of 200 rows with a page each for a `GridView.count`, a `CustomScrollView` with a `SliverList`, a `SingleChildScrollView` and tiles: `Card` with `ListTile`, `CupertinoListTile`, and a list inside a `Scrollbar`), `dialogs` (an `AlertDialog`, a `CupertinoAlertDialog`, a `CupertinoActionSheet`, a modal bottom sheet and a `SnackBar` with an action), `progress` (a spinner shown for 3 seconds then replaced by a text, one that never goes away, a progress bar with a value), `layout` (an `Opacity(0)` button, hidden and `Offstage` texts, `IgnorePointer` and `AbsorbPointer` buttons, a button covered in a `Stack`) `selectorchains` (two lists with a row of the same key and a Buy button each, three cards that hold Alpha and Beta, only Alpha or only Beta, and items keyed `wf_chain_item_N`, for `"Buy" in #row in #list`, `containing "A" and "B"` and `${N}` in an `#id`; `probe-tests/widgets/selectorchains.probe`), `points` (a screen that logs where each pointer went down and came up, for `tap at`, `swipe from ... to ...` and a repeated tap; `probe-tests/widgets/points.probe`), and `gestures` (a text inside a `GestureDetector` or an `InkWell`, double tap and long press detectors, nested detectors, a detector with tap and double tap, a detector inside a keyed `Semantics` wrapper). The `selection`, `textinput`, `buttons`, `navigation` and `display` screens also end with a widget below the fold (after a space of one screen height plus 600 dp), which the suite of each scrolls to. The negative variants of a suite (every test must fail) are in `probe-tests/negative/`, named `.probe.expect-fail` so a directory run never picks them up; the header of each says how to run it. A screen is something to test against: it is not a claim that
FlutterProbe supports a widget, and the matrix cell for it changes only from a test that ran. On a shared emulator give the agent its own port, as for the other screens.

## The list screen (scroll checks)

The default app is the 8-element surface the native fixtures share, and it stays that way. The scroll checks in
`probe-tests/list/` run against a second screen, a full-height list (`#fixture_list`, rows `#fixture_row_N`) with no other
scrollable around it, whose offset is shown in the app bar. Build it with a flag and install it over the default build:

```bash
flutter build apk --debug --dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_LIST=true
probe test probe-tests/list/list_scroll.probe --config probe.yaml --device <serial>
```

`probe-tests/list/slider_drag.probe` swipes across the slider above the list (`#fixture_slider`, its value shown as `Value N`, starting at 50) and checks the value moved.

The list has to stand alone. The agent's `scroll ... on <target>` moves the nearest scrollable above the target: inside the
default screen's scroll view that is the outer page, so the list's own offset stayed at 0.0 when the list was placed there.

## The crash screen (forced crash)

`probe-tests/crash/forced_crash.probe` runs against a third screen: one button, `#fixture_crash` ("Crash the app"), that aborts the
process from native code through `dart:ffi` (the C library's `abort()`, found in the process itself, so no plugin). The default
build and the list build do not have it. Build it with a flag and install it over the default build:

```bash
flutter build apk --debug --dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_CRASH=true
probe test probe-tests/crash/forced_crash.probe --config probe.yaml --device <serial> --crash-evidence
```

The test fails on purpose: the tap ends the app, so the step that loses its connection to the agent fails. With `--crash-evidence`
(Android, and an iOS simulator built with `flutter build ios --simulator --debug` and the same defines) the failed test keeps why: one line for the test (`the app died during this test: native_crash (pid …): Fatal signal 6
(SIGABRT)`), a `crash` object in its JSON report, and the exit reason and the crash text under `reports/crash/`. Without the flag the
run reports only the lost connection (`connection closed`). Not in any CI run: it is run by hand, like the other scenarios here.

With two devices on one Mac nothing is needed (the CLI follows the agent's port, FP-281). To choose a port yourself on a shared emulator, give the agent its own: `--dart-define=PROBE_PORT=<n>` in the build, and `agent: port: <n>` in
`probe.yaml`, the same number in both, since probe forwards that port to the device.

## The load screen (sustained-load reproduction, PT-25)

`probe-tests/load/sustained_load.probe` is the reproduction for the agent connection that drops (close 1006) when an app does sustained
background work. The load screen (`PROBE_FIXTURE_LOAD=true`, key `load_ticks`, title "Load running") runs work that never stops while it is up:

- `PROBE_FIXTURE_LOAD_MODE=ui` (the default): about 40 ms of every 50 ms of CPU work on the UI isolate, where the agent's socket is also served.
- `PROBE_FIXTURE_LOAD_MODE=isolate`: the same work on a second isolate, leaving the UI isolate free.

```bash
flutter build apk --debug --dart-define=PROBE_AGENT=true --dart-define=PROBE_FIXTURE_LOAD=true --dart-define=PROBE_FIXTURE_LOAD_MODE=ui
probe test probe-tests/load/sustained_load.probe --config probe.yaml --device <serial>
```

The test takes about five minutes. A reproduction is a `Connection lost` line in the run output with `close 1006` (or `unexpected EOF`)
within that time. Run it once per mode to tell whether the UI isolate has to be busy for the drop. This is a reproduction only: it does not change the agent.

## In a browser (Flutter web)

The fixture has a `web/` folder, so it builds for the web. The code that needs the VM is behind a conditional import (`lib/fixture_native.dart`:
the mobile and desktop code is in `fixture_native_io.dart`, unchanged; `fixture_native_web.dart` is the web version):

| What | On the web |
| --- | --- |
| The crash screen (`PROBE_FIXTURE_CRASH=true`), which aborts the process through `dart:ffi` | Throws `UnsupportedError` with a message (`the crash fixture aborts the process with native code ...`): an error in the console, the page stays up. |
| The load screen in `PROBE_FIXTURE_LOAD_MODE=isolate` (a second isolate) | Throws `UnsupportedError` (`... is not available on the web; the default mode (ui) works`): `Isolate.spawn` itself is unsupported on the web (measured: `Unsupported operation: Isolate.spawn`). The default `ui` mode works. |
| The WiFi advertiser (`PROBE_WIFI=true`, `bonsoir`) | A no-op that does not import `bonsoir`: the web build has no code of it. |

```bash
flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn
```

The web suite is in `probe-tests/web/` (4 files: the default screen, the list screen, the selection and the text input widget families). The screen is
chosen at compile time, so each file has its own build; `build_web.sh` builds one and can run its file (from `native-test-apps/flutter`, with the Flutter you
use for the fixture in `FLUTTER` and the `probe` binary in `PROBE`). The script builds with `--no-pub`, and a fresh checkout has no `.dart_tool`, so run
`flutter pub get --enforce-lockfile` first, with the same Flutter (its full path if it is not the one on your `PATH`):

```bash
sh probe-tests/web/build_web.sh <default|list|selection|textinput> run
```

A web run has no named device (one headless Chrome). Not usable on the web: the crash screen, the isolate load mode, and anything that needs `adb` or `simctl`.

## On a physical iPhone, over WiFi

The app passes a `bonsoir`-based `ProbeAdvertiser` (`lib/probe_advertiser.dart`) to the agent when it is built with
`--dart-define=PROBE_WIFI=true`, and `ios/Runner/Info.plist` has the `NSLocalNetworkUsageDescription` and `NSBonjourServices`
(`_flutterprobe._tcp`) entries the advertisement needs on iOS 14+. Build in profile mode, never release.

```bash
scripts/physical-ios-fixture.sh --ip <phone-ip>    # prints the exact steps for your phone; --check tests reachability
```

Signing the app is the owner's step (an Apple developer team in Xcode). Full conditions:
https://flutterprobe.dev/platform/ios/ ("Physical iPhone over WiFi").
