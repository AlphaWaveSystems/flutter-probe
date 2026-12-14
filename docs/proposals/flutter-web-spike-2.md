# Flutter web, spike 2: the agent package in a web build, with a client transport

**Status:** Report of a throwaway run (2026-12-13), step P2 of the plan in `docs/proposals/flutter-web-support.md`. It records what was measured. It is not independently verified; one machine, and each run was made once. Nothing in the repository was built or changed for it, and the web client and the script that drove it are not in the repository. The last section holds proposals for the plan, not decisions.
**Related:** `docs/proposals/flutter-web-support.md` (option A, "in-page agent connects out to the CLI"; spike 2), `docs/proposals/flutter-web-spike-1.md` (spike 1, which this page corrects in one place).

## The questions

The proposal asked of spike 2: which parts of `probe_agent` compile for the web, whether the existing protocol can run over a client WebSocket, and what must be stubbed. Spike 1 left two more: whether the agent can switch the semantics tree on by itself, and whether widget-key selectors work when the agent is in the page.

## What ran

- **SDK and browser.** Flutter 3.50.2 (Dart 3.14.2), run with a scratch home and package cache so that no setting of the machine changed; the Google Chrome already installed on the machine, 158.0.8127.108 as reported by `Browser.getVersion`, `--headless=new`, a fresh temporary profile directory that each run created and removed (no browser process was left after a run). Nothing was downloaded or installed for the runs, apart from what `flutter pub get` and `flutter build web` fetch into the scratch cache.
- **Plain builds, so the network was needed.** The pages were built without `--no-web-resources-cdn`, so the page fetched CanvasKit from `gstatic.com` at run time (spike 1 saw that for a plain build; these runs did not look at the resource list again). The runs needed the network.
- **App.** The one-screen app of spike 1 (a button with a `ValueKey` and a `Semantics(identifier:)`, a counter text, a text field, an echo text) in a scratch folder, depending on a scratch copy of `probe_agent` taken from `origin/main` by a path dependency.
- **Web client.** About 45 lines in the scratch copy of the agent. It opens a browser `WebSocket` to an address given in the page's URL, builds the agent's own `ProbeExecutor` with a send function that writes to that socket, parses each text frame with `ProbeRequest.tryParse` and calls `executor.dispatch`. It uses only `dart:js_interop` from the SDK and `flutter/semantics`: no package was added. It also answers one method of its own, `probe.web_semantics`, which calls `SemanticsBinding.instance.ensureSemantics()`.
- **Driver.** A Node script of about 100 lines that plays the CLI. It serves the build directory over plain `http` on 127.0.0.1, starts Chrome on `http://127.0.0.1:<port>/?probe_ws=...&probe_token=<random>`, accepts the page's WebSocket at a path of its own, and sends JSON-RPC requests of the agent's protocol, one at a time, with a 10 second limit each. The token check on the upgrade (a missing or wrong token got HTTP 401) is the script's own code, not the agent's. The `Origin` header of the page's upgrade request was seen (`http://127.0.0.1:<port>`) and was not checked.
- **Not in the repository.** The web client, the script, the app and the logs are in a scratch folder only.

## Results

### The unchanged agent compiles for the web

Everything under this heading is for Flutter 3.50.2 (Dart 3.14.2), by one build of each kind, on one machine.

- An app that imports `flutter_probe_agent` and calls `ProbeAgent.start()` built with `flutter build web --profile --dart-define=PROBE_AGENT=true` (dart2js): exit 0, and the output contained the agent's `PROBE_TOKEN` string (2 occurrences), so the agent code was in the build.
- The same with `--wasm`: exit 0, and a `main.dart.wasm` file was produced.
- Four builds of a tiny app whose `main` only awaits `ProbeAgent.start()`, counting `PROBE_TOKEN` and `BLOCKED` in `main.dart.js`: release without `--dart-define=PROBE_AGENT=true`: 0 and 0; release with the define: 0 and 1 (the agent's "BLOCKED" message for release builds is in the output and the agent code is not); `--profile` without the define: 0 and 0; `--profile` with the define: 2 and 0. All four exited 0. A debug build was added afterwards (same app, `flutter build web --debug`, one build each): with the define, exit 0, 2 and 0; without it, exit 0, 0 and 0. A reviewer's independent rebuild of `--debug` with the define also exited 0 with 2 occurrences of `PROBE_TOKEN`. So, by these builds: a release build leaves the agent out even with the define (the release guard of `ProbeAgent.start()` is what the output shows); a profile build and a debug build both include it with the define; without the define none does. Which of profile and debug a web suite should use is open. No debug build was opened in a browser.
- So, on Flutter 3.50.2, by these builds, `dart:io` imports did not stop a dart2js or a `--wasm` build of the package.

### The unchanged start fails at run time

Opening the profile build with `ProbeAgent.start()` unchanged: the page logged `ProbeAgent: starting in profile mode (physical device testing)` and then an exception whose top frames were `wrapException` and `InternetAddress_loopbackIPv4` (the text of the message was not printed in that run). The Flutter view element existed. `main` awaited `start()` before `runApp`, so `runApp` was probably not reached; a screenshot was not taken to check.

### The agent's executor over a client WebSocket

With the web client, the page connected to the script's WebSocket and the script sent requests. What each call answered, as read from the script's log:

| Call | Answer |
|---|---|
| `probe.see`, text `Count: 0` | `{"ok":true}` |
| `probe.see`, text `Count: 9` (not on screen) | error -32002, `Expected to see "text("Count: 9")" but it was not found` |
| `probe.tap`, text `Press me` | `{"ok":true}`; `probe.see` of `Count: 1` then answered ok |
| `probe.tap`, widget key `#press_key` | `{"ok":true}`; `probe.see` of `Count: 2` then answered ok |
| `probe.type`, widget key `#name_key`, text `Ada` | `{"ok":true}`; `probe.see` of `Echo: Ada` then answered ok |
| `probe.read_text`, widget key `#count_key` | `{"text":"Count: 2"}` |
| `probe.dump_tree` | the widget tree as text (the start of it was read) |
| `probe.visible_summary` | texts `Count: 2`, `Press me`, `Ada`, `Your name`, `Echo: Ada`, `Spike screen`; keys `count_key`, `press_key`, `name_key` |
| `probe.http_log` | an empty list |
| `probe.perf_snapshot` | a record of zeros (frames 0, rss 0) |
| `probe.web_semantics` | `{"ok":true}`; see below |

Each of these calls took 0 to 19 milliseconds as the script measured it. A widget-key selector (`#press_key`, `#name_key`, `#count_key`) was answered, which spike 1 could not do from outside the page.

### What failed on the web

- `probe.ping` (the connect-time handshake): error -32603, `Unsupported operation: StdIOUtils._getStdioOutputStream`. By reading `probe_agent/lib/src/executor.dart` around line 151, the handler writes the client version to `stdout` when the request carries one; the script sent `client_version`.
- `probe.screenshot`: error -32603, `Unsupported operation: _Namespace`. By reading the code, the handler writes the picture to a file under a temporary directory.
- `probe.device_action` with `back`: error -32602, `unknown device action "back": this probe_agent does not support it; update probe_agent`.
- HTTP capture and mocking are installed by the server's start path, which this client did not run; `probe.http_log` answered an empty list.

### Semantics switched on by the agent

Counted in the page by the script through CDP: 0 `flt-semantics` nodes before the call, 10 after `probe.web_semantics` (700 ms later). Spike 1 needed a DOM click on the placeholder, evaluated in the page, for the same effect.

### The `--wasm` build

The same script ran against the `--wasm` build. Of the calls it was filtered to show, `probe.ping` failed with the same message, `probe.see` of `Count: 0`, `probe.tap` by text, `probe.tap` by key, `probe.type` and `probe.see` of `Echo: Ada` answered ok, `probe.screenshot` failed with `Unsupported operation: _Namespace`, and the semantics node count after `probe.web_semantics` was 10. The error stack lines showed `main.dart.wasm` frames, so the wasm build ran. The other calls of the table were not looked at in that run, and which renderer drew the page was not checked (the pages were served without cross-origin isolation headers).

### The existing fixture app

A scratch copy of `native-test-apps/flutter` and `probe_agent` from `origin/main` (c872e50d), with a `web/` folder generated by `flutter create --platforms web`:

- `flutter build web --profile --dart-define=PROBE_AGENT=true`: exit 1. The log named `Dart library 'dart:ffi' is not available on this platform` for `lib/main.dart:2:8`, and `Undefined name 'DynamicLibrary'` and `'Void' isn't a type` for `lib/main.dart:185`. It listed no other error.
- After removing the `dart:ffi` import and replacing the line that defines `_abort` (the crash screen's `DynamicLibrary.process().lookupFunction(...)`) with a function that throws `UnsupportedError`, in the scratch copy only: exit 0.
- `Isolate.spawn` (the load screen) and the `bonsoir` import did not stop that build. What they do at run time on the web was not looked at, and the fixture was not opened in a browser.

## Not verified

- A real CLI: no Go code was involved. That the CLI can listen for the page's connection, and the handshake with a `client_version` (the ping failed).
- Reconnection after a page reload, a second tab, one-time use of the token, and enforcement of the `Origin` header: the script saw the header and did not enforce it, and the token check was the script's, not the agent's.
- Every other protocol method: scroll, swipe, drag, long press, double tap, clear, keyboard, dialogs, navigation back, mocking, recording, performance windows, `read_field`, and the obscured-field redaction rules on the web.
- A debug build in a browser (only its compile and the string counts were looked at), and whether profile or debug is the better mode for a suite.
- Release builds with `allowReleaseBuild: true`, and the web client in a release build (the spike's client has no release guard; that was read, not run).
- The fixture running in a browser, and what the crash, load and advertiser screens do on the web at run time.
- Which renderer the `--wasm` run used, and anything of `--no-web-resources-cdn` in this spike (the runs used plain builds).
- Another Chrome version, another browser, another operating system, other Flutter or Dart versions (the compile claims are for Flutter 3.50.2 and Dart 3.14.2, by one build each).
- Whether pub.dev would tag the package for the web while it imports `dart:io` unconditionally (its rule was not read).
- The agent's own test suite and the mobile builds: nothing in the repository changed, so they were not run.
- Timing beyond the single numbers above, and flakiness over many runs.

## Consequences for the plan (proposals, not decisions)

- **A web transport next to the server one looks small.** The executor needed no change to serve requests over a client WebSocket. What the plan calls splitting the agent into a core and two transports may be mostly a second entry point that does not call `ProbeAgent.start()`, plus guarding the run-time paths that use `dart:io`.
- **Run-time paths to guard or skip on the web,** by what failed: the ping handshake (the `stdout` write), screenshots (the CDP screenshot of spike 1 would replace them), HTTP capture and mocking, and the device-level actions. Others are unmeasured.
- **`dart:io` behind conditional imports** may still be wanted if pub.dev is to tag the package for the web; that was not checked, so it is a question for a later step, not a finding.
- **Build mode.** A plain `flutter build web` is a release build, in which `ProbeAgent.start()` leaves the agent out even with the define (see the builds above). A web suite would need a non-release build with `--dart-define=PROBE_AGENT=true`; profile and debug both include the agent by the builds above, and which one to use is open. Decision 1 on `flutter-web-support.md` says "with the default CanvasKit build"; whether a non-release build with the define is covered by that wording is a question for the owner. The decision text was not edited.
- **Fixture stubs may be smaller than assumed.** Only `dart:ffi` stopped the compile. Decision 5 names stubs for the crash screen, the load screen and the WiFi advertiser; the stubs for the load screen and the advertiser would then be about run-time behaviour on the web, which was not measured. The decision text was not edited.
- **Semantics.** The agent switching the semantics tree on by itself would remove the fixed script that the CLI evaluated in spike 1. That rests on one run of the spike's app.
- **The connection.** If the page connects out, the CLI must check the token and, as a proposal, the `Origin` header on the upgrade; the rules that carry over from the WebView proposal (loopback only, a one-time token that is never logged) apply. None of that was built here.
- **The web client needs its own guards.** The spike's client did not go through `ProbeAgent.start()`, so it had none of its guards (the define, the release check), and it connected to whatever address the page's URL named. By reading the spike's code, not by testing it: a web client that ships in an app would let a link that carries a `probe_ws` address make the page connect to that address. A real client would need the same define and release checks as `ProbeAgent.start()`, and would connect only to a loopback address.
- **Next questions** (a possible spike 3, or the first steps of the plan): the CLI side in Go, reload and reconnect, more methods, the fixture in a browser.
