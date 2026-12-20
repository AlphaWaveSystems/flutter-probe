# Flutter Web support (scope only)

**Status:** On 2026-12-09 the owner accepted six recommendations for Flutter web support, listed below. Built so far: the agent's web start (step P2, in the agent package only); the CLI side, the fixture and the suite are not. No estimate of effort beyond the slices below.
**Touches (if built):** `probe_agent` (Dart), `internal/probelink`, `internal/device`, `internal/runner`, the ProbeScript dictionary surfaces.
**Related:** `docs/proposals/webview-content-automation.md` (the same loopback and cleanup rules apply to anything that talks to a browser).

## The ask

Run ProbeScript tests against a Flutter app compiled for the web, in a desktop browser, with the same steps and selectors a mobile test uses.

## What exists today (checked on `origin/main`)

- The agent is a Dart package embedded in the app (`probe_agent`). It runs an HTTP and WebSocket **server** inside the app process (`probe_agent/lib/src/server.dart` binds an `HttpServer`), and the CLI connects to it (`internal/probelink`). On a device the CLI reaches it through a forward (`adb forward`) or the simulator's loopback.
- The agent imports `dart:io` in `agent.dart`, `executor.dart`, `http_capture.dart` and `perf.dart`. `dart:io` does not exist in a browser build, so the package does not compile for the web as it stands.
  **Correction (2026-12-13), see `docs/proposals/flutter-web-spike-2.md`:** on Flutter 3.50.2, by one build of each kind, that claim did not hold. An app that imports the package and calls `ProbeAgent.start()` built for the web with dart2js (`--profile` and the `PROBE_AGENT` define) and with `--wasm`; `dart:io` imports were accepted, and the calls that use it failed when they ran (the start path at the server bind, the ping handshake, screenshots). The sentence above is kept as it was written.
- The agent's steps run inside the app: it reads the widget tree and dispatches taps, typing and scrolling itself, so no operating-system input is involved for ordinary steps.
- Everything platform-specific around it (device discovery, permissions, native UI, app restart, clearing app data) is in `internal/device` and `internal/runner/device_context.go` and is written for Android, iOS simulators and iOS devices. There is no browser notion in `device.Platform`.

## What is different on the web

1. **A browser page cannot listen on a port.** The agent's server design does not carry over. A web agent has to connect **out** (a WebSocket client) to something the CLI starts, or be driven from outside.
2. **There is no `dart:io`.** Parts of the agent that use it (HTTP capture and mocking, performance counters, file access for screenshots) need web replacements or must be switched off with a clear message.
3. **The page is drawn to a canvas.** The widget tree exists inside the Dart runtime, but the browser sees a canvas. Flutter can also publish an accessibility (semantics) tree as DOM elements, which is off until it is enabled. Whether and how a test run enables it, and what identifiers it exposes, must be confirmed by a spike.
4. **App lifecycle is a browser tab.** "Restart the app", "clear app data", "kill the app" mean reload the page, clear site storage, and close the tab. Permissions (notifications, location) are browser permissions with their own prompts.
5. **Browsers differ.** A first version should name one browser and one rendering mode, not promise all.

## Options

### A. In-page agent connects out to the CLI

The CLI starts a loopback WebSocket server and opens the page (a browser started by the CLI, a URL carrying a one-time token). The agent, compiled for the web, connects to it and speaks the same protocol as today.

- Keeps one source of truth for selectors and steps (the Dart widget tree).
- Needs the agent split into a platform-neutral core and two transports (server for mobile, client for web), and `dart:io` removed from the core.
- The browser must be allowed to open a WebSocket to loopback from the app's origin (mixed-content and CORS-like rules apply to a page served over `https`); a test run serves the app itself over `http` on loopback to avoid this.

### B. The CLI drives the browser through the Chrome DevTools Protocol, with no agent

Select through the semantics DOM or the canvas by coordinates; tap and type through CDP input events; screenshot through CDP.

- Needs no change to the app.
- Depends on the semantics tree being on and carrying identifiers, and loses direct widget-tree access: no `#id` of a widget key, no widget-level reads, no `dump tree`.
- The CDP client from the WebView work (`internal/device`, loopback only, pid-free here) is reusable.

### C. Both: the agent for the tree, CDP for what the page cannot do

The agent (option A) answers selector and tree questions; CDP supplies what an in-page agent cannot: screenshots, real input where needed, page load and reload, browser permissions, downloads, and clearing site data.

## Recommendation

Do a **spike first, with option C in mind**, in this order. Do not write the platform split until the spike answers the questions below.

1. **Spike 1, drive a page by CDP only (option B).** A tiny Flutter Web app, one browser, one renderer. Questions: can the semantics tree be enabled from outside and what identifiers does it expose; do CDP mouse and key events reach Flutter; can a screenshot be taken reliably. Evidence: a recorded run that taps a button and reads the result.
2. **Spike 2, an agent that connects out (option A).** Same app. Questions: which parts of `probe_agent` compile for the web after removing `dart:io`; can the existing protocol run over a client WebSocket; what must be stubbed.
3. Decide A, B or C from the two spikes, and write the slice list then.

## Slices, if the spikes succeed (each a separate PR)

- S1. `device.Platform` gains a web value; a browser launcher that starts one browser with a remote-debugging port on loopback and a fresh profile directory, and removes only what it started.
- S2. The platform-neutral agent core, and a web transport (client) next to the server transport.
- S3. Steps on the web: tap, type, scroll, see, wait, screenshot; the parts of `DeviceContext` that make sense for a browser (reload, clear site data, close).
- S4. Browser permissions and dialogs; downloads.
- S5. Grammar and dictionary: a way to name the browser and window size in the test or the run command; every dictionary surface (CLI help, docs, MCP, VS Code, Studio).
- S6. Report and artifacts: screenshots and traces for web runs.

## Not in scope

- Several browsers or browser versions in the first version; mobile browsers; WebAssembly-specific tuning.
- Testing a plain web page that is not a Flutter app.
- Cloud or remote browsers.
- Anything that reads or changes a page outside the app under test.

## Rules that carry over from the WebView proposal

- Loopback only; no listener on another interface.
- The CLI starts the browser, so it owns it: it closes only what it started and removes only the profile directory it created.
- A one-time token on every connection; the token is never logged.
- No raw script from a `.probe` file runs in the page.
- Typed values and page text follow the existing redaction rules.

## Decisions (owner, 2026-12-09)

The owner accepted these six recommendations on 2026-12-09:

1. **Browser and renderer.** Chrome only, headless, with the default CanvasKit build. Other browsers and the Wasm renderer come later.
2. **Where the app comes from.** A local build served by the CLI on loopback. No deployed URLs in the first version.
3. **Package.** The same `flutter_probe_agent` package with a web transport. Fall back to a thin separate web package only if a spike shows mobile regressions.
4. **Software.** Installing a browser: none. Use the Chrome already on the hosted runner and on the dev machine, and record the exact version in every run.
5. **Fixture.** Add a `web/` folder to the existing fixture app (`native-test-apps/flutter`), with stubs on web for the crash screen, the load screen and the WiFi advertiser. No separate web fixture app.
6. **Release gate.** Not part of the dogfood gate yet. List it in the release checklist (`docs/ops/release-pipeline.md`) once the first suite is green, and make it a required check after it has been stable over several runs.

### Addendum (owner, 2026-12-19)

The owner answered two open questions on 2026-12-19. The six decisions above are unchanged.

7. **Build mode.** A web suite may use a non-release build, profile or debug, made with `--dart-define=PROBE_AGENT=true`. A release build is never used: the agent does not start in one, and `allowReleaseBuild` does not change that on the web. Which of the two is settled in P2: **profile**. Both answered the same calls in one scratch run each (Flutter 3.50.2, Chrome 159.0.8154.110, the one-screen app of the spikes: ping, see, tap by text and by key, type, read text), so the choice rests on three smaller things: profile is optimised dart2js with no asserts, so the page is the nearer to what the app ships; it is the mode the agent's docs already name for tests on a physical iOS device; and its output was smaller and faster to build (7.9 MB against 10.2 MB, 14.7 s against 17.8 s, one build each). A debug build still starts the agent, for a developer who wants one.
8. **CDN.** Web test builds are made with `--no-web-resources-cdn`, so the page loads CanvasKit from the build and a run stays on loopback.

Standing rule, not part of this list (owner rule of 2026-11-10): No new package and no package upgrade in a fixture without asking again.

## Facts the decisions rest on (checked 2026-12-09)

- **Renderer.** The Flutter 3.50 web documentation names CanvasKit and Skwasm as the renderers. Skwasm is the `--wasm` build and needs a browser with WasmGC, JS String Builtins and exception handling; a `--wasm` build falls back to "dart2js + CanvasKit" where those are missing. The documentation does not say in one sentence that a plain `flutter build web` is CanvasKit; that is read from it, and the first spike confirms it from the built output.
- **Hosted Chrome.** GitHub's runner-images README maps `ubuntu-latest` to Ubuntu 26.04, whose image 20261129.15.1 lists Google Chrome 158.0.8127.88 and ChromeDriver 158.0.8127.88 (the 24.04 image lists the same).
- **Chrome for Testing.** Stable 160.0.8195.19 has `chrome`, `chromedriver` and `chrome-headless-shell` downloads for linux64 and the other platforms. It stays available if a pinned browser is wanted later; that would be a new decision.
- **Loopback.** A page served over `https` cannot open a loopback WebSocket without mixed-content trouble, which is why a local build is served over plain `http`.
- **What stops the fixture compiling for the web today.** `dart:ffi` and `DynamicLibrary.process()` (the crash screen), `Isolate.spawn` (the load screen) and the `bonsoir` advertiser: `bonsoir` is tagged for Android, iOS, Windows, Linux and macOS on pub.dev, not for web.
- **The agent package.** `probe_agent/lib/src/device_info.dart` already selects its implementation by a conditional import. `flutter_probe_agent` is tagged for Android, iOS, Windows, Linux and macOS on pub.dev, not for web.

## Plan (proposed, not decided)

Each step is meant to be its own pull request, with tests that fail without the change. The order and the contents below are a proposal; only the decisions above were accepted.

- P0. This page records the decisions.
- P1. Spike 1 (drive a page by CDP only), a report with evidence, in a Chrome already on the machine with a fresh temporary profile directory that the run creates and removes.
- P2. Spike 2 (an agent core without `dart:io` that compiles for the web, and a client transport).
- P3. S1: `device.Platform` web value and the browser launcher.
- P4. S2 and S3: the agent core and web transport, then the steps; the first suite is the fixture's buttons, display and text-input tests, each result tied to the named Chrome version and checked against a screenshot of the real page.
- P5. The fixture web variant, and a Web column in `docs/compat/MATRIX.md` for every row (a feature that cannot work on the web is listed as unsupported, with the reason, never left out). Choosing the widget family at runtime (a URL query) instead of one build per family is optional and would come with this step.
- P6. A check in `scripts/ci-local.sh` and the hosted job that runs it, kept in step by `scripts/ci_local_drift_test.go`.
- P7. The release checklist line.

Notes on the decisions, proposed and not decided:

- The web transport sits behind conditional imports, as `probe_agent/lib/src/device_info.dart` already does for its implementation. The pub.dev tags gain web only when a web build of the package is proven in CI.
- A test run serves the app itself over plain `http` on loopback (see Facts).
- Firefox, Safari and Edge are not in the first version. Skwasm (`--wasm`) is a later slice with its own matrix column.
- One named Chrome version per run, recorded with the run (item 4).
- Branch-protection changes are the owner's.
