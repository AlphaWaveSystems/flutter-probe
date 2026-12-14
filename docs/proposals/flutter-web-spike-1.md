# Flutter web, spike 1: driving a page by the Chrome DevTools Protocol only

**Status:** Report of a throwaway run (2026-12-09), step P1 of the plan in `docs/proposals/flutter-web-support.md`. It records what was measured. It is not independently verified, and nothing in the repository was built or changed for it. One machine, one run per mode (the first mode was run twice, with the same results). The last section holds proposals for the plan, not decisions.
**Related:** `docs/proposals/flutter-web-support.md` (option B, "the CLI drives the browser through the Chrome DevTools Protocol, with no agent"; spike 1).

## The questions

The proposal asked three things of a CDP-only drive of a Flutter web page, with no agent inside it:

1. Can the semantics tree be switched on from outside, and which identifiers does it expose?
2. Do CDP mouse and key events reach Flutter?
3. Can a screenshot be taken reliably?

It also asked for a recorded run that taps a button and reads the result.

## What ran

- **App.** A throwaway Flutter web app of one screen: a button (`Semantics(identifier: 'press_btn')` around an `ElevatedButton`), a counter text (`Count: N`), a text field (`Semantics(identifier: 'name_field')`) and an echo text (`Echo: ...`). Each of these widgets also had a `ValueKey`. It is not the fixture app; the fixture does not compile for the web yet (see the last section).
- **Build.** Flutter 3.50.2 (Dart 3.14.2), `flutter build web` (a plain build), and a second build with `--no-web-resources-cdn`. Both were served from a local directory over plain `http` on 127.0.0.1.
- **Browser.** The Google Chrome already installed on the machine, 158.0.8127.108 as reported by `Browser.getVersion`, started with `--headless=new --remote-debugging-port=0`, a fresh temporary profile directory that the run created and removed (the run reported the directory gone and no browser process was left), mock-keychain flags, and a 1000 x 800 viewport at device pixel ratio 1. The debugging port was read from the profile's `DevToolsActivePort` file and reached on 127.0.0.1 (whether the browser also listened on another interface was not checked). No other browser profile or setting was touched, and nothing was downloaded or installed for the run.
- **Driver.** A Node script of about 170 lines that speaks CDP over Node's built-in WebSocket and nothing else: no agent and no test framework in the page. It is not in the repository; the proposal's rule that no raw script from a `.probe` file runs in the page is not what it tests, because the one script it evaluates is its own fixed one.
- **Runs.** Four runs of the plain build (semantics switched on by a DOM click; by pointer events at the switch; by keys; and no semantics at all), and one run of the build without the CDN with the first mode. All finished normally.

## Results

### Semantics tree (question 1)

- It is off by default: 0 `flt-semantics` nodes on load. The switch is a `flt-semantics-placeholder` element (`aria-label` "Enable accessibility", role button) at the rectangle -1, -1, 1 x 1.
- A DOM `click()` on it, evaluated in the page with `Runtime.evaluate`, switched it on: 10 `flt-semantics` nodes.
- Real pointer events (`Input.dispatchMouseEvent`) at the switch's rectangle: still 0 nodes. Tab then Enter through `Input.dispatchKeyEvent`: still 0 nodes (the focused element was `FLUTTER-VIEW`). So, from outside, switching it on needs the CLI to evaluate a small fixed script in the page.
- Identifiers: `Semantics(identifier: ...)` shows up as the attribute `flt-semantics-identifier` on a `flt-semantics` node (`count_text`, `press_btn`, `name_field`, `echo_text`), and the node's text content holds the widget's text (`Count: 0`, `Press me`, `Echo:`). On these nodes `role` and `aria-label` were absent in 3.50.2. The button also has a child node (attributes `tabindex` and `flt-tappable`) with the same rectangle.
- The widgets' `ValueKey`s were not in the DOM: one search, in one build, of the page's elements (shadow roots included) for one key string (`press_key`) found nothing. The other keys were not searched for, and no other build was tried. A selector by widget key (`#id` in ProbeScript, which reads keys) cannot be answered by CDP alone; only identifiers set with `Semantics(identifier:)` and visible text can.

### Input (question 2)

- Mouse move, press and release at the centre of a node's rectangle reached Flutter: after one click on the button the counter read `Count: 1` (it read `Count: 0` before); two more clicks were sent back to back and the next read was `Count: 3`. The counter was not read between those two clicks, so neither is shown to have counted exactly once on its own; the total of three is what two clicks after the first one give, and a single lost or doubled click would have given another total. A click on an empty part of the page left the counter at `Count: 0` (read before and after).
- With semantics never switched on, two clicks at the coordinates where the app's layout puts the button also changed the counter (the screenshot shows `Count: 2`). Taps do not need the semantics tree; reading the result without a screenshot does. The two clicks were 0.4 seconds apart and nothing was read between them.
- Typing: a click on the text field moved the DOM focus to an `INPUT` of type `text`. `Input.insertText` with `Ada` made the echo `Echo: Ada`; two key events (`L`, `o`) made it `Echo: AdaLo`.
- The screenshots taken after the taps, after typing and in the no-semantics run were opened and read: they show `Count: 3`, `AdaLo` in the field with `Echo: AdaLo`, and `Count: 2`, which is what the DOM reads said.

### Screenshots (question 3)

- `Page.captureScreenshot` returned a PNG of the 1000 x 800 viewport each time.
- Six screenshots of the unfocused page over 3 seconds were byte-identical. With the text field focused, six over 3 seconds gave two different images (13505 and 13516 bytes), most likely the blinking caret. A comparison needs the field unfocused or the caret masked.

### Reload

`Page.reload` gave a new document (checked by the page's `performance.timeOrigin`), the counter was back at 0, and the semantics tree was off again (0 nodes) until switched on again. A "restart the app" on the web is a reload plus the switch.

### Renderer and where CanvasKit comes from

- `window.flutterCanvasKit` was an object, the page had one canvas, and `flutter_bootstrap.js` of the plain build sets `"renderer":"canvaskit"`. That settles for this build what the proposal read from the documentation: a plain `flutter build web` is CanvasKit.
- The plain build, although it ships a local `canvaskit` folder, fetched `canvaskit.js` and `canvaskit.wasm` at run time from `https://www.gstatic.com/flutter-canvaskit/<engine revision>/chromium/` (the page's resource list shows both addresses). With `--no-web-resources-cdn` the bootstrap sets `useLocalCanvasKit` to `true`, both files came from 127.0.0.1, and the same run gave `Count: 3`, `AdaLo` and the reset after the reload. A loopback-only run is expected to need that flag; it was not run with the network cut (see "Not verified").

## Not verified

- Flutter and Dart versions other than 3.50.2 and 3.14.2.
- A run with the network actually cut: that the build with `--no-web-resources-cdn` needs nothing from outside loopback rests on the page's resource list, not on a run without network.
- Whether a plain build fetches CanvasKit on every run (each run used a fresh profile, so no browser cache was in play; whether a warm cache avoids the fetch was not checked).
- Widget keys beyond that one search in that one build.
- Whether a click was lost or doubled: after the first click the counter was read, after the next two it was read once (see Input).
- Any Chrome other than 158.0.8127.108 (the hosted `ubuntu-latest` image lists 158.0.8127.88), headed mode, other browsers, another operating system than the one the run used.
- Skwasm and `flutter build web --wasm`.
- The fixture app, or any widget family beyond a button, a text and a text field; scrolling, lists, dialogs, pickers, gestures, obscured (password) fields and what the semantics tree holds for them.
- The real agent, a transport from the page to the CLI, and what compiles of `probe_agent` for the web (spike 2).
- Device pixel ratios other than 1, window sizes other than 1000 x 800, large widget trees, how long the semantics tree takes to appear on a slow machine, and flakiness over many runs (each mode ran once or twice, apart from the screenshot repeats).
- That a page served over `https` cannot open a WebSocket to loopback (the proposal says so; it was not tested).
- Whether the fixed script that switches semantics on fits the proposal's rule about scripts in the page, which is a design question, not a measurement.
- The evidence itself (script, app, logs, screenshots) is not in the repository, so nobody else has rerun it.

## Consequences for the plan (proposals, not decisions)

- **What a CDP-only mode can do.** Find by visible text or by an identifier set with `Semantics(identifier:)`, tap at a node's rectangle, type into a focused field, take a screenshot, reload. It cannot answer a widget-key selector (on the one search described above), dump the widget tree or read a widget's own state. The agent in the page stays the source for selectors (option C of the proposal); CDP supplies the browser, the page load and reload, screenshots and the real input.
- **Semantics switch.** From outside it takes a fixed script evaluated by the CLI. With an agent in the page the app could switch semantics on itself; that was not tested, and is a question for spike 2. Until then the script is the fallback and should stay fixed and owned by the CLI.
- **CanvasKit.** A web test run could build the app with `--no-web-resources-cdn` and the run's documentation could say so, because the plain build in this run fetched CanvasKit from the network. That flag is not the default build, and requiring it is a proposal that the owner has not accepted yet.
- **Screenshots.** Take them with the field unfocused or mask the caret before comparing bytes; keep the viewport size and pixel ratio fixed and recorded with the browser version.
- **Restart.** Define "restart the app" on the web as a reload followed by the semantics switch.
- **Fixture.** The blockers in `native-test-apps/flutter/lib` are few and local: `dart:ffi` and `DynamicLibrary.process()` for the crash screen and `Isolate.spawn` for the load screen (both in `main.dart`), and the `bonsoir` advertiser (`probe_advertiser.dart` and its use in `main.dart`). The 2,172 lines of `widget_families.dart` have none. The larger obstacle is the agent package, which the fixture depends on and whose `dart:io` use stops a web build (spike 2).
  **Correction (2026-12-13), see `docs/proposals/flutter-web-spike-2.md`:** on Flutter 3.50.2, by one build of a scratch copy of the fixture, only `dart:ffi` (`main.dart:2` and `:185`) stopped the compile; `Isolate.spawn` and the `bonsoir` import did not, and the agent package's `dart:io` use did not stop a web build either (it fails when the calls run). The list of blockers and the sentence about the agent above are withdrawn; what `Isolate.spawn` and `bonsoir` do on the web at run time was not measured.
- **Spike 2 questions.** Which parts of `probe_agent` compile for the web once `dart:io` is behind a conditional import; whether the existing protocol can run over a client WebSocket from the page to a loopback server the CLI starts; whether the agent can switch semantics on itself; whether the widget-key selectors work in the page.
