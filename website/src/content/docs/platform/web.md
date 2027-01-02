---
title: Web
description: Run tests on a Flutter web build in a headless Google Chrome with probe test --web-dir.
---

`probe test --web-dir <folder>` runs your tests on a **Flutter web** build instead of a phone. The CLI serves the build on your own machine, starts a headless Google Chrome on it and talks to the agent in the page the same way it talks to one on a phone. No device is used.

## Requirements

- Google Chrome (Chrome only: Chromium and Edge are not looked for). Nothing is downloaded: install it yourself, or point at one with `--chrome <path>`, the `PROBE_CHROME` environment variable or `web.chrome_path` in `probe.yaml`. The order is that one; then the usual install places (the Google Chrome app on macOS, `google-chrome` and `google-chrome-stable` on Linux, the Program Files places on Windows). A path you give is used as it is or refused with an error that says where it came from; it never falls back to another Chrome.
- A Flutter web **profile** build with the agent switched on, made with the CanvasKit renderer and no CDN fetches:

  ```bash
  flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn
  ```

  The agent starts only in a debug or profile build with `PROBE_AGENT=true`; a release build refuses it (also with `allowReleaseBuild`). The app calls `ProbeAgent.start()` as it does on a phone, see [Agent](/tools/agent/).
- macOS or Linux for the browser start. **Windows is not supported yet** (the CLI says so).

## Run

```bash
probe test tests/web --web-dir build/web
probe test tests/web --web-dir build/web --chrome "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
```

or put it in `probe.yaml` (a path is read relative to the folder `probe` runs in):

```yaml
web:
  dir: build/web
  chrome_path: ""   # optional; empty finds the installed Chrome
```

`probe doctor` shows two lines for a project that sets `web.dir`, `web.chrome_path` or `PROBE_CHROME`: `chrome` (the version, read with `chrome --version`; no browser starts) and `web build` (`index.html` found in `web.dir`). Both are warnings, never failures.

A web run has one browser and no device. These are refused before anything starts (exit code 2): `--device`, `--devices`, `--parallel`, `--shard-split`, `--shard-all`, `--locale`, `--locales`, a cloud provider, composite devices, `--video`, `--record`, `--redact-screenshots`, `--screenshot-source`, `--port`, `--agent-port`, `--driver-port`, `--host`, `--token`, `--app-path`, `--grant`, `--no-grant-on-clear`, `--dial-timeout`, `--token-timeout`, `--reconnect-delay`, `--adb`, `--flutter`, the `--relay*` flags and `--cloud-url`, `--video-resolution`, `--video-framerate`, `--cloud-app`, `--cloud-device`, `--cloud-key`, `--cloud-secret` (when given on the command line), video recording (`--video` or `defaults.video`), and every upload of the report or results (`--upload-report`, `hosted.upload_report`, `--upload-local`, `--upload-dry-run`, `--pay`, `--cloud-token`, `cloud.token`). Uploads are refused for now, and so is `--record`. `--chrome` without a web run is an error too.

Settings of the device and cloud paths that come from `probe.yaml` are general defaults for every platform. The ones named here are examples, not a complete list: the timeouts, `tools.adb`, `tools.flutter`, relay and cloud settings, the `devices:` list and `agent.port`. A web run ignores them and does not refuse them; `defaults.screenshot_source` is ignored too (the browser takes every picture). `defaults.video: true` is the exception, because it asks for something a web run cannot do, so it is refused like `--video` (an explicit `--no-video` clears it, as on a phone run).

The same options reach the MCP server as the `web_dir` and `chrome_path` parameters of `run_tests` and `start_tests`, see [MCP server](/tools/mcp/).

## How it works, and what it does not do

- The CLI listens on `127.0.0.1` only (IPv4, a free port), serves the build folder read-only (GET and HEAD, no directory listing, nothing outside the folder, a symlink that leads out is refused) and opens one WebSocket that the **page connects out to**; a page cannot listen.
- The page address carries a random one-time token in its **fragment**, which a browser never sends to a server. The agent removes it from the address bar after reading it. The connection is accepted only from the page's own origin (`http://127.0.0.1:<port>`) with a request whose `Host` is the same; a request with the right token and a wrong origin is refused and **burns the token**, and the run ends with an error.
- Chrome is started with its **own temporary profile** (never yours), headless, with a debugging **pipe** and not a debugging port, so no other process on the machine can attach to it. The page address is passed to Chrome over that pipe, never on its command line. When the run ends the CLI closes that Chrome, ends it if it hangs, and removes only that temporary profile.
- Ctrl-C ends the browser and the server the same way; so does a second Ctrl-C, which exits after closing the browser it knows about, which can take a few seconds. A signal in the window between the fork/exec inside `cmd.Start` and the CLI recording Chrome exits without closing Chrome, and whether Chrome then exits by itself when its pipe closes has not been checked; a signal just before Chrome starts leaves an empty profile folder under the temporary directory.

## What is different from a phone

- **One page for the whole run.** Every test file runs one after another in the same page, and nothing reloads it between tests (there is no app to restart), so state a test leaves behind (a counter, typed text) is still there for the next one. Write web tests so each one touches its own widgets, or builds the state it needs.
- **Screenshots** work, and the browser takes them (the agent cannot capture inside a page): `take screenshot "name"` and the picture saved when a test fails are a PNG of the whole page, saved in the same folder as on a phone (`reports/screenshots`) and linked in the report as `browser`. Before a picture the run waits (at most about 3 seconds when the agent answers or stays silent; a connection that stops accepting writes is not bounded by this) for the page to settle (the agent's settled check, then its wait for scheduled frames, which covers a radio's dot and ink ripples), as a phone capture does, so an animation that is half way is not what the picture shows. An animation that never settles is captured as it is, and a short `wait` before `take screenshot` helps if one still shows. The page is **1280x800** pixels by default and the picture has that size (a phone-sized window painted a blank page in the Chrome this was tried with, so the default is desktop-sized). Change it with `--window-size 1024x600` or `web.window_size: 1024x600` in `probe.yaml` (200 to 4096 pixels each way). Not available yet in a web run: `compare screenshot` (no baselines), `of <selector>` crops, `--redact-screenshots` and `ai.redact` (a picture is never saved unredacted: the step fails instead), and `--screenshot-source`.
- `set_next_token` is an error on the web.
- Steps that need a device (restart the app, clear app data, permissions, rotate, hardware keys, system dialogs, video) are not available: a web run has no device.
- The report says what ran: `platform` is `web` and `browser` is the exact Chrome build (for example `Chrome/159.0.8154.110`), in the JSON `metadata`, as a JUnit suite property and in the HTML header. A Chrome older than 159, the version this was tried with, is a warning, never a refusal.

The widgets and steps the agent can drive on the web are listed in the [compatibility matrix](https://github.com/AlphaWaveSystems/flutter-probe/blob/main/docs/compat/MATRIX.md).
