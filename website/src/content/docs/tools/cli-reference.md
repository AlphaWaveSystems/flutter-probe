---
title: CLI Reference
description: Complete reference for all probe CLI commands and flags.
---

## Commands

| Command | Description |
|---------|-------------|
| `probe init` | Scaffold `probe.yaml` and `tests/`, with a sample test that only opens the app. Set `project.app` in `probe.yaml` first |
| `probe validate` | Check `probe.yaml` and the `probe_version` pin without connecting to a device. Exits non-zero when a check fails; `--format json` prints the report. Run it in CI before `probe test` |
| `probe doctor` | Check that `probe.yaml`, the `tests/` folder, the Flutter SDK, the platform tools (`adb`, `xcrun`) the visible devices and, in a project with `web.dir`, `web.chrome_path` or `PROBE_CHROME` set, the Google Chrome and the web build of a Flutter web run (two warnings: `chrome`, which reads the version with `chrome --version` and starts no browser, and `web build`, which looks for `index.html` in `web.dir`) are ready for `probe test`. In a project whose `pubspec.yaml` uses `flutter_probe_annotation` or `flutter_probe_gen` it adds three warnings: `gen-pkgs` (a package or `build_runner` is missing), `gen-files` (nothing generated under `tests/generated/`) and `gen-ci` (a CI file exists and does not run `build_runner`, or does not fail on a changed committed `tests/generated/`; see [CI](/probescript/annotations/#ci)). Says how to fix what is missing and changes nothing. Exits non-zero only when `probe.yaml` or `tests/` is missing. `--format json` prints the report. When the update check has an answer, it adds an update line (see [Update check](#update-check)) |
| `probe test [path]` | Run `.probe` test files |
| `probe lint [path]` | Validate `.probe` files without running them: syntax errors, steps and recipe calls that resolve to nothing, and selectors that can never match fail the command; unresolved placeholders, count or zero-state text checks and a recipe name that a call cannot reach warn. `--strict` (unreleased, main after 0.36.0) makes a warning fail the command too. `--contract` also checks each mock against the OpenAPI files of `contracts.openapi` |
| `probe perf trend` / `probe perf compare` | Show a measured number over past runs, or compare two baseline files. See [Performance testing](/advanced/performance/) |
| `probe device list` | List connected devices/simulators |
| `probe device view` | Interactive device view over a local WebSocket (preview) |
| `probe device start` | Start an emulator/simulator. `--name` names the iOS simulator it boots (created when missing); Android emulators run under their AVD name. `--device-model`, `--device-os`, `--device-locale` and `--force-create` create the device on demand, as `maestro start-device` |
| `probe hierarchy` | Print the widget tree of the running app, as text or `--format json` (like `maestro hierarchy`) |
| `probe ide serve` | Editor transport for editor extensions: JSON-RPC 2.0 on stdin and stdout, two read-only methods (`lint_text`, `list_devices`). See [Editor transport](/tools/editor-transport/) |
| `probe record` | Record user interactions as ProbeScript |
| `probe report` | Generate HTML report from test results |
| `probe migrate` | Convert Maestro YAML flows to ProbeScript. Every output file is linted; the command prints a verdict per file (converted, converted with TODOs, failed) and a summary of the TODOs by category, exits non-zero when a file failed, and `--report <file>` writes the report as JSON. Nothing is dropped silently: an option key ProbeScript has no form for (`longPress`, `repeat`, `waitToSettleTimeoutMs`, ...) or a flow header key that is not converted (`jsEngine`, `properties`) gets a warning that names it, and the summary counts the TODO steps and the warning steps. `--strict` exits non-zero when either count is above zero (the files are still written). A flow pulled in with `runFlow` is converted to a recipe file (`recipe "flow <file name>"`) and the caller gets `use "<file>.probe"` plus a call to it. Maestro regex selectors (`A\|B`, `.*x.*`), `evalScript` and `${ENV}` placeholders are not translated: they get a `# TODO` comment and a warning A directory with a Maestro `config.yaml` is a workspace: only the flows its `flows` globs select convert, flow tags become `@tag`s, `onFlowStart`/`onFlowComplete` become `before each test`/`after each test` hooks, and a `probe.yaml` is written to the output directory (never over an existing one). `--format annotations` (**experimental**) writes each flow as an annotated Dart file for `flutter_probe_annotation` instead of a `.probe` file (put the output under `lib/` and run `dart run build_runner build`); a step the annotations have no form for yet stays as a `// TODO(migrate)` comment with a warning, counted under `annotation-gap`. See [Migrating Maestro flows to annotations](/probescript/annotations/#migrating-maestro-flows-to-annotations-experimental). |
| `probe generate` | AI-assisted test generation (any `ai:` provider, including a local model) |
| `probe system-dialog` | Drive OS system dialogs (permission alerts, sign-in sheets): `tap`, `type`, `see`, `wait`, `dismiss`, `list`, `sign-in-sandbox`. See [System dialogs](/tools/system-dialogs/) |
| `probe ios-driver` | Manage the iOS system-dialog driver: `install`, `status`, `stop` |
| `probe ai doctor` | Check the configured `ai:` provider: endpoint, model, text, vision. Optional — see [AI & local models](/tools/ai/) |
| `probe triage` | Explain failures from a JSON results file with the configured model. Advisory; never re-runs or changes results |
| `probe prefs` | Show or change your own settings on this computer (`probe prefs show`, `probe prefs set clear-data-without-asking on\|off`, `probe prefs set update-check on\|off`). The first is shared with FlutterProbe Studio; nothing is read from a project |
| `probe studio` | Launch interactive test studio |

`probe version` prints the installed version; a canary ends in `-next.N` (see [Try a canary build](/getting-started/installation/#try-a-canary-build)). On a terminal, a run also says in one line on stderr when a newer stable release exists: see [Update check](#update-check).

## probe test

Run `.probe` test files against a connected device.

### Usage

```bash
probe test [path] [flags]
```

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--device <serial>` | auto | Target device UDID or serial. For an iOS simulator or device it must be its UDID, as `probe device list` shows it (the rule of `device.ios_device_id`) |
| `--host <ip>` | `127.0.0.1` | Agent host IP (use device IP for WiFi testing) |
| `--token <string>` | — | Agent auth token (skip auto-detection; for WiFi testing) |
| `--parallel` | `false` | Run tests in parallel across all connected devices |
| `--shard-split <N>` | — | Split the suite over N running devices, like Maestro's `--shard-split`: each test file goes to exactly one device (round-robin in collection order, 6 files over 2 devices are 3 and 3). See [Sharding over devices](#sharding-over-devices). |
| `--shard-all <N>` | — | Run the whole suite on each of N running devices, like Maestro's `--shard-all`. Results carry a `shard` number. See [Sharding over devices](#sharding-over-devices). |
| `--devices <serials>` | — | Comma-separated device serials for parallel execution. Each serial must be a connected device (otherwise the run is refused at start), and takes the platform that device reports. The devices must be listable: if the device listing fails (adb not found, say), the run stops at start with that error. The devices must be of one platform: a list that mixes Android and iOS is refused at start, so run one `probe test` per platform |
| `--include-tags <tags>` | — | Run only tests carrying one of these tags. Comma-separated is OR (`--include-tags dev,pull-request` keeps a test with either tag), and the flag may be repeated (`--include-tags dev --include-tags pull-request` is the same). Case and a leading `@` are ignored, so `--include-tags @Smoke` matches `smoke`. A test that carries several of the tags runs once, and a test with no tags is not selected. `--tag` / `-t` is the older name of the same flag; when both are given they are merged. Default from `defaults.include_tags` in `probe.yaml` |
| `--exclude-tags <tags>` | — | Skip tests carrying any of these tags (comma-separated = OR, repeatable, same matching). Applied after the include tags, as Maestro does: a test must match the include tags (when given) and no excluded tag; `--exclude-tags dev` alone drops every `dev` test and keeps the untagged ones. Default from `defaults.exclude_tags` in `probe.yaml` |

A tag flag on the command line replaces the `probe.yaml` list of its kind as a whole (it does not add to it); an empty value (`--exclude-tags ""`) clears the list for one run. Without the flag, the `probe.yaml` list applies. Each kind is decided on its own, so `--exclude-tags slow` keeps `defaults.include_tags`.
| `--timeout <duration>` | `30s` | Per-step timeout |
| `--format <fmt>` | `terminal` | Output format: `terminal`, `junit`, `json`, `html` (one self-contained page, a failed test's screenshots inside it) or `html-detailed` (adds every test's step list and all screenshots); the structured formats go to stdout unless you pass `-o`, then the status lines go to stderr. See [Reports](/ci-cd/reports/). A failed test generated by `flutter_probe_gen` also names the Dart `file:line` it comes from (`source_file`/`source_line` in JSON, a `source` property in JUnit); see [Source map](/probescript/annotations/#source-map-from-a-failure-to-the-dart-line) |
| `--junit-attempts` | `false` | With `--format junit`: one `<testcase>` per attempt of a test that was re-run (failed attempts as `<failure>`/`<error>`), so flaky tests are visible to tools that track them. See [Results in other tools](/ci-cd/analytics-tools/) |
| `--junit-suffix <text>` | — | With `--format junit`: appended to every `classname` (for example `-ios`) so the same test on several devices has distinct identities |
| `--junit-artifacts` | `false` | With `--format junit`: list each test's artifacts (screenshots, the diff image of a failed `compare screenshot`, videos) as `artifact: <path>` lines in its `<system-out>`. A path inside the report file's directory (with `-o`; otherwise the working directory) is written relative to it; a path outside it is written as its file name only, so no absolute path of the machine that ran the tests reaches a report that CI uploads. At most 50 per test (a last line says how many more), a path cut at 300 characters, names masked like other printed text. A test with no artifacts gets no `<system-out>`. Off by default; the plain lines are the same for every CI system (they are not the `[[ATTACHMENT|...]]` form of Jenkins' attachment plugin) |
| `--test-suite-name <name>` | — | With `--format junit`: put the whole run into ONE `<testsuite>` of this name (and name `<testsuites>` the same), as Maestro's flag does; each testcase keeps its file in `classname` and `file`. Default: one suite per test file |
| `--junit-label <name>` | — | With `--format junit`: written as the `run_label` property of every suite |
| `--property <key=value>` | — | Repeatable. Written to the report of the run: a suite `<property>` with `--format junit`, `properties` with `--format json` and the line under the filters in the HTML report. The key is 1 to 64 letters, digits, `_`, `.` or `-` and is not a name the report writes itself (`probe_version`, `agent_version`, `platform`, `os_version`, `app_id`, `app_version`, `device_name`, `device_class`, `provider`, `locale`, `browser`, `run_label`, `tags`, `row`, `device`, `attempt`, `attempts`); at most 32 properties, a value of at most 1 KB, no key twice. The key is checked without regard to case. The 1 KB limit is checked on the value as written, before masking, so a masked value in the report can be longer. Masking covers the secrets the run knows (values it expanded from the environment or read as secrets) and nothing else: a token, email address or card number that is only typed into a value or a tag is written as it is. Control characters become spaces. The properties are in the JUnit, JSON and HTML reports; the report that `--upload-report` sends to the hosted service does not carry them yet. A bad entry stops the run before it starts, exit code 2, and the message never repeats the value |
| `-o, --output <path>` | — | Output file path for reports |
| `-v, --verbose` | `false` | Verbose output |
| `--locale <tag>` | — | Run the app in this language (`de`, `pt-BR`, `ar`, `system`) from the start: sets the per-app language and relaunches before the agent connects. Android 13+ and iOS simulators; the device language and system dialogs are unchanged. The tag is recorded in the JSON/HTML report |
| `--locales <a,b,c>` | — | Run the whole suite once per language (`--locales de,ja,ar`), each in its own run with `--locale`; `-o report.json` becomes `report.de.json`, `report.ja.json`, ... and a pass/fail table per language is printed. Exit code is non-zero if any language fails |
| `-e, --env <NAME=VALUE>` | — | Repeatable. Sets `${NAME}` for the steps of the run (and `<NAME>`); it wins over the shell's environment and the `environment:` block of probe.yaml (`probe test -e USER=ana -e API=http://localhost:8080 tests/`). `${NAME:-default}` takes a default when `NAME` is unset or empty. `${PROBE_DEVICE_ID}` and `${PROBE_SHARD_INDEX}` are always available. A value on the command line shows in the process list: pass secrets through the shell environment. See [Environment variables](/probescript/data-driven/#environment-variables) |
| `--match-loose` | `false` | Match text selectors loosely: fold case, accents and diacritics, typographic apostrophes and dashes, full-width forms and whitespace on both sides (`Änderungen` matches `anderungen`, `Don't Allow` matches `Don’t Allow`). `defaults.match: loose` in probe.yaml sets it permanently. Ids (`#key`) are never folded |
| `--redact-screenshots` | `false` | The `take screenshot` step saves its picture with the `ai.redact` regions of `probe.yaml` blacked out, for a picture that is handed to an AI session (the MCP `take_screenshot` tool sets it when rules are set). The picture is the Flutter surface only: `--screenshot-source device` is refused when there are rules, because a native layer such as the keyboard has no widgets a rule can select. A rule that cannot be applied (the agent cannot measure a widget or does not report the screen size) fails the step and saves no picture; the unredacted capture is taken into a private folder and removed. Without `ai.redact` rules it changes nothing, and without the flag the step saves the agent's picture as before. |
| `--screenshot-source <auto\|device\|app>` | `auto` | What a screenshot shows. `auto`: the device's whole screen (`xcrun simctl io`, `adb exec-out screencap`) on a local simulator or emulator for `take screenshot` and the failure frame, so the on-screen keyboard, the status bar and system dialogs are in the picture, and the Flutter surface on a physical device or in a cloud run. `device`: the device's whole screen wherever a tool can take it (an Android phone too; a physical iPhone and a cloud run fall back to the surface and say so). `app`: the Flutter surface only, what earlier versions always did. Also `defaults.screenshot_source`. `compare screenshot` keeps the surface under `auto`, and a baseline is only compared with a capture of the kind it was recorded from; see [Visual regression](/advanced/visual-regression/#what-a-screenshot-shows). |
| `--close-keyboard-before-action` | `false` | Close the on-screen keyboard first when the target of a `tap`, `long press`, `double tap` or `type ... into` lies under it. Off, such a step fails with `is under the on-screen keyboard` and the hint to add `close keyboard` (Flutter's hit test does not see the keyboard, so the step used to pass while a person could not have touched the target). `defaults.close_keyboard_before_action: true` in `probe.yaml` does the same. Needs a `probe_agent` of this version |
| `--match-whole` | `false` | Match a text selector against the whole text of a widget instead of part of it, like Maestro (`tap "Item 1"` no longer taps "Item 10"). `defaults.match: whole` in `probe.yaml` does the same. A step's own `exact "..."` or `regex "..."` wins, ids and widget types are unaffected, and it combines with `--match-loose`. Needs a `probe_agent` that reports `text_match` |
| `--timeout` | `30s` | Per-step timeout. A single step can override it: `... within 90 seconds`. See [Timeouts, waiting and retries](/advanced/timeouts-and-retries/) |
| `--upload-report` | `false` | Upload the scrubbed JSON report to the hosted service (Probe Cloud, preview; needs a `probe_cloud` license; also `hosted.upload_report`). Warnings only, never fails the run. See [Probe Cloud (preview)](/tools/probe-cloud-preview/) |
| `--upload-label NAME` | — | Label for this upload (also `hosted.label`): a suite, shard or matrix leg such as `shard-2-of-4`; two uploads of one CI job must differ in it |
| `--upload-dry-run` | `false` | Print the exact payload `--upload-report` would send and send nothing (no license needed) |
| `--record` | `false` | Record each test step locally; recordings are never uploaded |
| `--test-output-dir DIR` | `reports_folder` (`reports`) | Folder the run writes its artifacts to: screenshots, videos, recordings, crash evidence, performance history. Overrides `reports_folder` of probe.yaml, which overrides the default, as in Maestro. The pictures (`take screenshot`, the picture of a failed test and a redacted copy) are saved in `DIR/screenshots`, and on a phone run the copies the report links to are there too. Without the flag the pictures are saved in `reports/screenshots`, and a phone run also copies them into `reports_folder/screenshots` (or `screenshots` next to the `-o` file), where the report links to them. The `-o` report file is separate. Which files run, and in which order, comes from `tests.include` / `tests.execution_order` ([configuration](/advanced/configuration/#tests)) |
| `--record-dir DIR` | `reports_folder/recordings` | Recording base directory; used with `--record` (usually `reports/recordings`) |
| `--upload-local` | `false` | Send this run as a local run (Probe Cloud, preview; needs a `probe_cloud` license and a team that enabled local uploads). Git facts instead of CI facts; unverified evidence that never counts toward a pull request's verdict. Never implied by `--upload-report`, and `hosted.upload_report` does not apply to it. See [Probe Cloud (preview)](/tools/probe-cloud-preview/) |
| `--measure-all` | `false` | Measure every test: open a performance window named after the test around its body (also `perf.measure_all` in probe.yaml). Tests that use `start measuring` themselves are left alone. See [Performance testing](/advanced/performance/) |
| `--contracts-out DIR` | — | Write a Pact v3 contract per provider (one JSON file each) into `DIR` from the app's real, non-mocked HTTP exchanges in the tests that passed. Credentials are redacted and response values are synthetic examples checked by type. See [Writing a Pact contract from a run](#writing-a-pact-contract-from-a-run) |
| `--perf-baseline FILE` | — | Compare every `start measuring` window with this baseline; a test whose numbers got worse than the tolerance fails. See [Performance testing](/advanced/performance/) |
| `--perf-metrics LIST` | memory,cpu,slow_frames,frame_time,data on physical devices; memory,cpu,data on emulators and simulators | Metrics a baseline comparison fails on (comma separated, or `all`). `memory_growth`, `cpu_peak` and `frame_max` are single-sample extremes and only gate when listed; `cpu` only for windows of 5 s or more |
| `--perf-ignore LIST` | — | Metrics to leave out of the comparison |
| `--perf-key-base DIR` | cwd | Directory baseline keys are relative to, so the same tests match from another checkout |
| `--perf-update-baseline` | `false` | Write this run's measurements of passing tests to the `--perf-baseline` file (default `perf-baseline.json`) |
| `--perf-tolerance` | `20` | Percent a number may exceed its baseline by (small absolute changes are ignored) |
| `--perf-history FILE` / `--no-perf-history` | `reports/perf-history.jsonl` | Where measurements are appended for `probe perf trend`, or turn it off |
| `--retry-failed` | `0` (off) | Re-run a failing test up to N extra times before reporting it failed (also `defaults.retry_failed_tests`). A pass on a retry is reported with its attempt count |
| `--test-timeout` | `0` (off) | Wall-clock limit per test attempt (also `defaults.test_timeout`); a test that runs past it fails with `test exceeded <limit>`, after a cleanup that restarts the app. Each retry and each data-driven row gets its own limit. A value below 1s or negative is an error |
| `--implicit-wait` | `0` (off) | Retry `tap`, `type`, `long press`, `double tap`, `clear`, `drag` and plain `see` steps whose target is not on screen yet for up to this long before failing, like Maestro's implicit waiting (`--implicit-wait 7s`). `defaults.implicit_wait` in probe.yaml sets it permanently. Steps with `if visible` / `optional`, `don't see` and explicit waits are never retried |
| `--crash-evidence` | `false` | Android and iOS simulator. When a step fails because the connection to the app was lost and the app turns out to have died (crash, native crash, killed, ANR kill), keep why: the exit reason and the crash text from the device, cleaned and masked, and print one line for the failed test, add a `crash` object to that test in the JSON report, and write `crash/<test>-<hash>/exit.txt` and `crash.txt` under the reports folder (one folder per test, row and attempt) and the log of the test's seconds (`logcat.txt` on Android, `simulator.log` on an iOS simulator); the crash files are listed among the test's `artifacts`, and the JUnit failure text, the HTML report and the MCP result carry the one-line cause (never uploaded to the hosted service). Also `defaults.crash_evidence`. Off by default; nothing extra is read from the device unless a step lost its connection. Works on Android and on an iOS simulator (the crash report the system writes for the app, found by bundle id and simulator UDID); a physical iPhone has no crash evidence yet (nothing reads its crash reports), and neither do cloud or composite runs |
| `--clear-data-before-each-test` | `false` | Wipe the app's data and relaunch before every test (also `defaults.clear_data_before_each_test`). Asked once for each device of the run (a parallel run: once in each lane); `--yes` or the question answers it, and on a simulator or emulator `probe prefs set clear-data-without-asking on` answers the question for you. A parallel run (`--devices`) needs `--yes` (its lanes cannot ask) and logs once what it will wipe. The clear and relaunch count against `--test-timeout`. `=false` overrides a `probe.yaml` that turns it on |
| `--no-grant-on-clear` | `false` | After `clear app data` keep runtime permissions revoked even with `--yes`, so a test can see the first-run permission dialog. A parallel or composite run follows it too |
| `-y, --yes` | `false` | Auto-confirm destructive ops + auto-grant permissions. In a parallel or composite run it is the only consent for `clear app data`: without it a device is wiped only when the person has allowed simulators and emulators in `probe prefs` and the device is verified as one. A refused wipe fails with the hint to pass `--yes` (on an iOS simulator notifications cannot be granted this way: pass `--grant notifications` to answer the alert) |
| `--video` | `false` | Enable video recording per test. To record only part of a test, use the `start recording` and `stop recording` steps |
| `--smooth` | `false` | A run you can watch: a `tap` holds its press for 80 ms, `type` enters the text a few characters at a time (at most 50 updates, about 3 s; a field with an input formatter other than Flutter's filtering and length limiting ones gets it all at once), `scroll` glides instead of jumping (about 0.3 s a step, so a long `scroll ... until` takes several seconds more). Slower; also `defaults.smooth`. Needs a probe_agent with the `smooth` capability, otherwise the run warns and goes at the usual speed. Typing takes long enough for the on-screen keyboard to come up, so a later step on a field under it can fail; `--close-keyboard-before-action` avoids that. With `--disable-animations` the scroll animation ends within a frame |
| `--video-resolution` | `720x1280` | Android screenrecord resolution |
| `--video-framerate` | `2` | Video framerate (fps) |
| `--visual-threshold` | `0.5` | Max allowed pixel diff % for visual regression |
| `--visual-pixel-delta` | `8` | Pixel color delta tolerance |
| `--visual-require-baseline` | `false` | Fail a `compare screenshot` whose baseline image does not exist, instead of saving the screenshot as the baseline and passing (also `visual.require_baseline` in `probe.yaml`) |
| `--port <int>` | `48686` | Agent WebSocket port |
| `--agent-port <int>` | — | Alias of `--port`. Pair with the app's `--dart-define=PROBE_PORT=<n>` so two simulators (or a stale process on 48686) can't collide. A failed dial on loopback names the process holding the port. Left out, two devices run at once without a port: an Android device is forwarded on the first free host port from 48686, and an iOS simulator is dialed on the port its agent writes (FP-281). An iOS app takes its port when it is built, so on a single-device run a port you set on an iOS simulator that the app does not listen on is an error that names both ports and the rebuild line; with `--devices` and after `restart the app` the CLI follows the port the app wrote (build with `--dart-define=PROBE_PORT=<n>`, or drop the port). |
| `--ai-triage` | `false` | After the run, ask the configured `ai:` model to explain failures (advisory, needs `ai:` in `probe.yaml`). Runs after results are final; cannot change results, reports or the exit code. Writes `<reports>/triage.md` |
| `--analyze` | `false` | Opt in. After each test that passes, ask the vision model of the `ai:` block to review its final screen for spelling, layout and UI defects, and write an HTML report (`analysis.html` in the reports folder). Needs `ai:` in `probe.yaml` and a model that can see images; with `provider: local` the screenshots stay on your machine. `ai.redact` regions are blacked out before sending. Advisory: cannot change results or the exit code |
| `--analyze-steps` | `false` | With `--analyze`: also review the screen after every step of the test body. At most 20 screens per test; a screen identical to the previous one is not sent again |
| `--analyze-report` | `<reports>/analysis.html` | With `--analyze`: write the AI review report to this file |
| `--ai-heal` | `false` | After the run, ask the configured `ai:` model to propose a replacement selector for each selector step that ran into its timeout (advisory, needs `ai:` in `probe.yaml`). The proposal is a `selector_proposal` object on the failed result in the JSON report, marked not applied and not verified. The step stays failed; results, the test file and the exit code do not change. At most 3 requests per run |
| `--grant <list>` | — | Pre-grant OS permissions once before the first test, e.g. `--grant notifications,camera,location`. Android: `adb shell pm grant`; iOS simulator: `simctl privacy`. iOS notifications have no simctl service: a watcher taps Allow when the alert appears (needs Xcode, see [System dialogs](/tools/system-dialogs/)). |
| `--dial-timeout` | `30s` | How long to wait for the first connection to the agent (`agent.dial_timeout`). Raise it, for example to `90s`, when a run stops with `gave up after 30s` on a busy CI machine |
| `--token-timeout` | `30s` | How long to wait for the app to start and write its auth token, before the first connection (`agent.token_read_timeout`). Raise it when a run stops with `token not found within 30s` on a busy CI machine |
| `--reconnect-delay` | `2s` | Post-restart reconnect delay |
| `--app-path <path>` | — | Install app before testing |
| `--adb <path>` | `adb` | Override ADB binary path |
| `--flutter <path>` | `flutter` | Override Flutter binary path |
| `--web-dir <dir>` | `web.dir` of `probe.yaml` | Run the tests on a **Flutter web** build instead of a device: the folder of a profile build made with `flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn`. The CLI serves it on `127.0.0.1` and runs a headless Google Chrome on it; no device is used. Not combinable with `--device`, `--devices`, `--parallel`, `--shard-split`, `--shard-all`, `--locale`, `--locales`, a cloud provider, composite devices, `--video`, `--record`, `--redact-screenshots`, `--screenshot-source`, `--port`, `--agent-port`, `--driver-port`, `--host`, `--token`, `--app-path`, `--grant`, `--no-grant-on-clear`, `--dial-timeout`, `--token-timeout`, `--reconnect-delay`, `--adb`, `--flutter`, the `--relay*` flags and `--cloud-url`, `--video-resolution`, `--video-framerate`, `--cloud-app`, `--cloud-device`, `--cloud-key`, `--cloud-secret` (when given on the command line), video recording (`--video` or `defaults.video`), and every upload of the report or results (`--upload-report`, `hosted.upload_report`, `--upload-local`, `--upload-dry-run`, `--pay`, `--cloud-token`, `cloud.token`) (exit code 2). See [Web](/platform/web/) |
| `--window-size <WxH>` | `web.window_size`, then `1280x800` | With `--web-dir`: the size of the page in pixels (200 to 4096 each way). Screenshots have this size |
| `--chrome <path>` | `PROBE_CHROME`, `web.chrome_path`, then the installed Chrome | With `--web-dir`: the Google Chrome to run. A path that is not a file is an error that names where it came from; it never falls back to another Chrome. Nothing is downloaded. Without `--web-dir` (or `web.dir`) it is an error |
| `--config <path>` | `probe.yaml` | Config file path |
| `--shard <N/M>` | — | Run shard N of M (for parallel CI). A file's shard comes from its path relative to the repository root (the nearest directory above the config that holds a `.git`), or to the config's directory when there is no repository, so the same file lands in the same shard however CI spells the path or where it checks out. A file outside both is keyed by its absolute path, which `--verbose` marks. `--verbose` lists each shard's files |
| `--shard-root <dir>` | `PROBE_SHARD_ROOT` | The directory the shard keys are taken relative to, instead of the repository root or the config's directory. Give the same one in every shard job: a git checkout and a tarball of the same tree agree only then, when the config is in a subfolder (a monorepo). The flag wins over the environment variable. Only used with `--shard` |
| `--fail-on-warning` | `false` | Treat agent warnings as step failures: a tap that provably did nothing (covered, screen unchanged), `press enter` with no focused field, `go back` at the root route. It does not look at lint warnings: use [`probe lint --strict`](#probe-lint) for those |
| `--dry-run` | `false` | Parse and validate without executing; also fails on any step that is not built in and matches no recipe (typos, unknown verbs), including inside recipes |

### Examples

```bash
# Run all tests verbosely
probe test tests/ -v

# Run with custom timeout and auto-confirm
probe test tests/ --device emulator-5554 --timeout 60s -y

# Generate JUnit report for CI
probe test tests/ --format junit -o reports/results.xml

# Parallel CI sharding
probe test tests/ --shard 1/3
probe test tests/ --shard 2/3
probe test tests/ --shard 3/3

# Over two running devices of one machine
probe test tests/ --shard-split 2                       # each file on one device
probe test tests/ --shard-all 2 --devices emulator-5554,emulator-5556   # every file on both

# WiFi testing on physical iOS device
probe test tests/ --host 192.168.1.100 --token abc123... --device <UDID>

# Parallel across multiple devices
probe test tests/ --parallel
probe test tests/ --devices emulator-5554,<iOS-UDID>
```

### Sharding over devices

`--shard-split N` and `--shard-all N` use N devices that are already running, as Maestro's flags of the same names do. They run on the same lanes as `--parallel` (one lane and one agent port per device, one platform per run) and cannot be combined with each other, with `--shard N/M` or with `--cloud-provider`.

| | `--shard-split N` | `--shard-all N` |
|---|---|---|
| Each test file runs on | exactly one device | every device |
| 6 files, 2 devices | 3 on device 1, 3 on device 2 | 6 on device 1, the same 6 on device 2 |
| Use it to | finish the suite in about 1/N of the time | run the same suite on several devices (flaky-test checks, two OS versions, two screen sizes) |

- **File level, not test level.** The unit is the `.probe` file. Its tests, its hooks and the recipes it defines stay together on one device, in file order, so a file that builds state in one test and uses it in the next keeps working. A file with many slow tests is not split further: split it into several files to balance it.
- **How files are divided.** Round-robin in the order `probe test` collects them (the paths as you wrote them; the files of a directory in lexical order): file 1 to device 1, file 2 to device 2, and so on round again. Lanes differ by at most one file, the first lanes take the extra, and the same suite always splits the same way. Tag filters apply after the split, so a heavy tag can leave the lanes unequal. With fewer files than devices, the devices with nothing to run are named in a line and not started.
- **Which devices.** The devices must already be booted. With `--devices a,b` (or `--device a,b`, as in Maestro) the list must name exactly N connected devices, each once, and lane i is the i-th of the list. Without a list the first N connected devices are used. Fewer running devices than N is an error before anything runs.
- **What a test can read.** `${PROBE_SHARD_INDEX}` is the device's number, 1 to N, and `${PROBE_SHARD_COUNT}` is N; `${PROBE_DEVICE_ID}` is its serial or UDID. For a plain `--shard N/M` run they are the N and the M, and without any sharding they are unset (write `${PROBE_SHARD_INDEX:-1}`). Maestro's `MAESTRO_SHARD_ID` is the same 1-based number; its `MAESTRO_SHARD_INDEX` counts from 0.
- **Artifact and report names.** A `--shard-all` result carries a `shard` number (the JSON report and the structured `run_tests` result; a `shard` property and a `-shardN` classname suffix in JUnit), so the same test on two devices never shares an identity; crash evidence goes to a folder per device. Screenshots and recordings that would share a name get a `-2`, `-3` suffix instead of overwriting; to tell them apart by name, put the number in it: `take screenshot "login-${PROBE_SHARD_INDEX}"`. The run writes one merged report (`-o`).

```bash
probe test tests/ --shard-split 2
probe test tests/ --shard-all 2 --devices emulator-5554,emulator-5556 --format junit -o reports/results.xml
```

### Local step recordings

`probe test --record` writes a separate bundle for each test attempt beneath
`<reports_folder>/recordings/<UTC run timestamp>/<device>/`. Use `--record-dir DIR`
to choose another base directory. Each bundle includes a manifest, a step timeline
with source file and line, screenshots before and after each step, a widget tree
after each step, the app's `dart:io` HTTP exchanges with credential redaction, and
an offline HTML viewer. Capture failures produce warnings and do not change test
results or exit codes.

A step that taps, double taps, long presses, types, clears, toggles, or swipes or
scrolls with a selector also records that element: its selector, and its bounds and tap point when the element is
on screen as the step starts. Text typed into a field is never recorded.

Native SDK and WebView traffic and screenshot redaction rules are not yet recorded.
Widget trees are not captured before steps.
Screenshots are not redacted. Recordings can contain screens and request or
response bodies; keep them out of version control. Recording sends nothing to a
hosted service, including when report upload is enabled.

## probe lint

Validate `.probe` files without executing them.

```bash
probe lint tests/
probe lint tests/smoke/login.probe
probe lint --strict tests/            # also fail on warnings (main after 0.36.0)
probe lint --contract tests/          # also check the mocks against contracts.openapi
```

Lint checks the references a run would resolve, without running a step, and fails the command (exit status 1) for an error:

- A step or recipe call that matches no built-in step and no recipe in the file, its `use` statements or the recipes folder. This is the check `probe test --dry-run` makes. A `use` statement inside a test is reported too, because a file reads `use` only before its first test. A `go back` followed by words on its line is reported with that reason, because `go back` takes no arguments.
- A selector that can never match: an ordinal selector without a number and text, an `#id` without a name, a `below`, `above`, `left of` or `right of` selector without anchor text, or an `in` with an empty container.

It warns when one of the following is true. A warning does not change the exit status, unless you pass `--strict`: then the output lists the same findings and the command exits with status 1. **Unreleased (main after 0.36.0):** 0.36.0 and older do not know the flag. With `--strict`, a recipe file that reads the columns of a test's examples table (`<email>`) fails when it is linted on its own; lint the test file that uses it.

- A `<name>` placeholder is not an example column, a recipe parameter, a value stored with `store` or `read ... with ai`, one of the runtime values `clipboard`, `response.status` or `response.body`, or a `<random.*>` generator. A run leaves such a placeholder in the text as written.
- A recipe is declared with a name that a call cannot reach: it starts with a ProbeScript keyword (`recipe "log in as"`, read as the `log` step plus a stray call), or with a filler word the parser drops from a step (`on the home screen`, looked up as `home screen`). Such a call fails as an unknown step, so the recipe can never run; start the name with another word (`sign in as`).
- A recipe of the file has the same name as another loaded recipe apart from capital letters (`Sign In` beside `sign in`), and every call runs the other one. Rename one of them.
- A `use` names a file that does not exist. A run only needs that file when a call uses one of its recipes, and such a call is reported as an unknown step.
- A `see` or `wait until ... appears` whose text is a count or a zero state (`see "0 items"`, `wait until "No items" appears`) and has no `matching` pattern, because a substring match also passes on "10 items". Write `see exact "0 items"` for an exact check, or anchor the pattern: `see "0 items" matching "^0 items$"`. A `matching` pattern anchored at both ends (`^...$`) silences the warning; any other pattern is still a substring match and is still flagged.

Lint also checks the bodies of hooks (`before each test`, `before all` and their `after` forms) and the device blocks (`A:`, `B:`) of composite tests. `probe test --dry-run` checks only test bodies, so a bad step in a hook or a composite test fails at run time. A CI job that runs `probe lint` on composite files may see new errors there.

Environment variables (`${NAME}`) are not checked, because lint does not know the environment that will run the tests.

### Checking mocks against an OpenAPI contract

A `when the app calls ... respond with ...` mock can drift from the API it stands in for. `probe lint --contract` checks every mock in the linted files (tests, hooks, recipes and composite tests) against the OpenAPI 3.x files named by `contracts.openapi` in `probe.yaml` ([configuration](/advanced/configuration/#contracts)). It is an error to pass `--contract` with no `contracts.openapi`, or with a file that cannot be read or is not OpenAPI 3.x.

```yaml
# probe.yaml
contracts:
  openapi: api/openapi.yaml      # or a list of files
```

```
$ probe lint --contract tests/
  ✗  tests/cart.probe
     line 12: mock GET "/items/7": GET /items/{id} (api/openapi.yaml) at $.quantity: expected integer, got string "2"
     line 18: mock GET "/items/7": GET /items/{id} (api/openapi.yaml): status 503 is not declared (declared: 200, 404)
```

For each mock the lint finds the operation by HTTP method and path template (the servers' base path is ignored; `*` or a `<placeholder>` in the mock path stands for a path parameter; the more literal template wins), and fails when:

- the contract declares the path but not that method;
- the status is not declared: neither the exact code, nor a range such as `2XX`, nor `default`;
- the mock has a body and the status declares none, or the content type is not declared (a mock with a body answers `application/json`);
- the JSON body does not match the response schema: a wrong type, a missing `required` property, a value outside `enum` or `const`, a property that `additionalProperties: false` does not allow, an array or text outside its size bounds, a number outside `minimum` and `maximum`, or a text that does not match `pattern`. `nullable` and a `type` list are understood, and a `$ref` is followed inside its file.

It warns, without failing, when:

- no operation of the contract matches the mock's method and url (it may belong to another service);
- a schema uses `oneOf`, `anyOf`, `allOf` or `not`, or a `$ref` that points into another file. That part is not checked and the rest of the schema is;
- the body holds a `<placeholder>` that makes it invalid JSON until a test fills it in. A string value that holds a placeholder is not checked against its type.

A mock that answers with `network failure` has no response and is not checked, and a mock with no body is checked for its status only. Each message names the mock, the contract operation, the contract file and the place in the body (`$.items[2].price`). The `lint` MCP tool does the same with the argument `contract: "true"`.

Known limits. A follow-up will address these:

- Placeholders, recipe parameters and stored names are collected across the whole file and every recipe it can call, not per test, so a name defined in one test counts for the others.
- The body of a recipe that comes from a `use` file is not checked. That file's recipes only define their names here.
- A `use` line inside a used file is not checked for a missing file. Only the `use` lines of the file given to lint are.
- A `#` followed by a space starts a comment, as it does elsewhere in ProbeScript, so `tap #` reads as `tap` with no target. Lint does not report it.

#### Checking recorded responses

`see response GET "/api/orders" matches contract` applies the same check to a response the app really received (`dart:io` traffic recorded by the agent, agent 0.22+) instead of a mock: the newest matching exchange, against `contracts.openapi`. It fails with the same messages (operation, contract file, place in the body) and also when it cannot check: no `contracts.openapi`, a url the contract does not declare, a failed request with no response, or a body the agent cut at 64 KiB. `if response ... matches contract` is false in those cases. See [Backend responses](/probescript/grammar/#backend-responses).

### Writing a Pact contract from a run

The MCP tool `contract_export` writes the same files from a held session or a `--record` folder, and `http_log` and `contract_check` read and check the traffic ([MCP guide](/tools/mcp/)).

`probe test --contracts-out pacts/` writes a [Pact](https://docs.pact.io/) v3 consumer contract from what the app really sent and received. A pact is plain JSON, so there is no Dart library to add: hand the files to the `pact-broker` CLI to publish them, or to a provider verifier to check the backend against them.

```bash
probe test tests/ --contracts-out pacts/
# pact (v3.0.0) written: pacts/my_app-api.example.com.json (6 interaction(s), provider api.example.com)
pact-broker publish pacts/ --consumer-app-version "$GIT_SHA" --broker-base-url "$BROKER_URL"
```

What goes in:

- One file per provider, named `<consumer>-<provider>.json`. The provider is the host the app called; the consumer is `project.name` (or `project.app`) of `probe.yaml`.
- Only exchanges that went out and got an answer, taken from the tests that **passed**. A mocked exchange (`when the app calls ... respond`), a failed request and the traffic of a failed attempt are left out. The run prints how many it left out.
- The request: method, path, query, the `Content-Type` and `Accept` headers, and the body. No other request header is written, so an `Authorization` header, a cookie or an API key never reaches the file. A credential in a URL, a query parameter or a body is replaced by `<redacted>` with the same redactor as `--record`, the MCP tools and the Studio Network tab (one package, `internal/netredact`); set the real credentials in the verifier (for example its request filter or custom header option).
- The response: the status, the media type and, for a JSON body, its shape. Every value is a synthetic example (`"string"`, `1`, `1.5`, `true`) with a matcher by type (`type`, `integer`, `decimal`, `null`; an array is `type` with `min` 1 and one example element). A value is exact (no matcher) only where the test compared it with `see response ... json "data.plan" equals "pro"` and it is not inside an array. A body that is not JSON, or that the agent cut at 64 KiB, is written without a body and not checked.
- The same request answered the same way is written once; interactions are sorted, so two runs of one suite give one file.
- A JSON member whose name holds a quote or is empty is left out of the example body and counted in the run output: the Pact path syntax the official verifier reads has no escape for it.

The files are verified in FlutterProbe's CI with the official Pact verifier (`pact_verifier_cli` 1.5.1, a pinned and checksummed download) against a local stand-in provider: it loads every file, replays every request and passes, and it fails when the provider drifts. Run it on your own backend with the verifier steps on [Contract testing in CI](/ci-cd/contract-testing/).

The whole workflow around the files (`pact-broker publish`, `can-i-deploy`, `record-deployment`, the provider verifier and PactFlow bi-directional) is on [Contract testing in CI](/ci-cd/contract-testing/).

Limits: the traffic of an app process that was restarted during a test is not read (the agent's log starts over), and a composite (multi-device) test does not write a pact. With `--locales` each language runs on its own and the last one writes the files. The request path is the path the app called, so a path with an id is one interaction per id.

## probe record

Record user interactions and generate ProbeScript.

```bash
probe record --device <UDID> --output tests/my_flow.probe
probe record --timeout 60s -o tests/flow.probe
probe record --keep-pauses -o tests/flow.probe   # write your pauses as `wait N seconds`
```

Your pauses between actions are not written as sleeps by default: a gap of more than 2 seconds writes nothing, or `wait until "X" appears` before a tap on X. `--keep-pauses` (or `defaults.record_keep_pauses: true` in `probe.yaml`) writes the old `wait N seconds` instead.

## probe prefs

Settings that belong to you, kept in your user configuration folder and shared by `probe` and FlutterProbe Studio. They are never read from a project, so a `probe.yaml` or a cloned repository cannot change them.

```bash
probe prefs show
probe prefs set clear-data-without-asking on     # off is the default
probe prefs set update-check off                 # on is the default
```

`clear-data-without-asking`: when on, a `clear app data` step runs on a simulator or an emulator without the question (and without `--yes`, which also grants permissions). A line says so. It applies only to a device that is verified to be a simulator or an emulator at the moment the step asks (the device list says so, and an Android device also says so itself through `ro.kernel.qemu` or `ro.boot.qemu`); a physical phone, and any device that cannot be told, still ask, or fail in CI with the hint to pass `--yes`. The line says which package was cleared on which device. The setting file is not used if it is a link or other users can read or write it. A parallel run (`--devices`) answers every `clear app data` question yes on every device, as it did before this setting.

## Update check

Every `probe` run in a terminal checks GitHub, in the background and at most once a day, for a newer stable FlutterProbe release. When one exists, the run prints one line on stderr:

```text
A new FlutterProbe version is available: 0.29.0 (you have 0.28.1). Update: brew upgrade probe
```

The last words follow how the binary was installed: `brew upgrade probe` for the stable Homebrew formula, `brew uninstall probe@next && brew install AlphaWaveSystems/tap/probe` for a canary (`probe@next`), and the release page for any other install. A canary (`-next.N`) is compared with the stable release of the same number: that release, and any later one, is newer than it.

Nothing is printed when the check fails or the machine is offline. Only a run that refreshes the stored answer waits for GitHub's reply, for up to about 1.5 seconds, so that the answer is kept for the next run: after the command's output for most commands, and before the report for `probe doctor` and the MCP tool. A reply that takes longer is not kept, and the next day's run tries again. A refresh is due on the first run, and then when more than a day has passed since the last check; a run with a fresh answer does not wait. The check makes no request when:

- stderr is not a terminal (output is piped, written to a file, or sent to `/dev/null`), or `--format json` or `--format junit` is given;
- the `CI` environment variable is set to anything but `false`;
- the build is a development build;
- the command is `probe mcp` (or the deprecated `probe mcp-server`), or `probe prefs set`, which may be the command that turns the check off, with or without global flags before it;
- the folder for the stored answer cannot be written, or the answer file is a link or another non-file; a readable stored answer is still shown, but no request is made.

Turn the check off with `PROBE_NO_UPDATE_CHECK=1` (any value other than `0` or `false`), or with `probe prefs set update-check off`. Either one is enough. The last answer is kept in `update-check.json` in your user configuration folder, private to you. The request goes to `api.github.com`, like any GitHub API request: it carries the FlutterProbe version, the operating system and the processor type in its `User-Agent` header, and GitHub sees your network address.

The stored answer is written under a lock on `update-check.json.lock`, which the operating system holds while a run writes. A background refresh that finds the lock busy skips its write, and the next run asks again. `probe prefs set update-check` waits up to 2 seconds for the lock; if another run still holds it, the command says the setting is being written by another probe run, and writes nothing.

`probe doctor` adds an update line when this run made the check (the runs listed above make none) and the check has an answer. The MCP server offers the same answer through the read-only `update_status` tool; see [MCP server](/tools/mcp/).

## probe report

Generate an HTML report from JSON test results.

```bash
probe report --input reports/results.json -o reports/report.html
probe report --input reports/results.json -o reports/report.html --open
probe report --input reports/results.json --format html-detailed -o reports/report-detailed.html
```

`--format html` (default) is one self-contained page: a failed test's screenshots are embedded in it. `--format html-detailed` adds the step list of every test (from the `steps` of the JSON report) and embeds all screenshots. Artifact paths in the JSON are read relative to the JSON file.

## probe device

Manage connected devices and emulators.

```bash
probe device list
probe device start --platform android
probe device start --platform ios
probe device start --platform ios --name probe-checkout   # boot (or create) a simulator called probe-checkout
probe device start --platform android --device-model pixel_6 --device-os android-35 --device-locale de_DE   # creates probe-pixel_6-android-35 when missing
probe device start --platform ios --device-model iPhone-17 --device-os iOS-26-5 --device-locale de_DE      # creates probe-iPhone-17-iOS-26-5 when missing
probe device start --platform ios --device-model iPhone-17 --name probe-checkout --force-create           # delete and recreate that simulator
probe device view --device <id>                            # interactive device view over a local WebSocket (preview)
probe device set appearance dark --device <id>             # dark mode, font scale, app language, orientation, deep link
```

**Creating a device on demand.** `--device-model`, `--device-os`, `--device-locale` and `--force-create` follow Maestro's `start-device`. When no AVD or simulator of that name exists it is created and named `probe-<model>-<os>` (or the `--avd` / `--name` you give); one that exists is started as it is, and refused with a message when it was made from another model or OS. `--force-create` deletes the device of that name and creates it again. Model and OS use Maestro's spelling: iOS `iPhone-17` and `iOS-26-5` (see `xcrun simctl list devicetypes` and `runtimes`), Android `pixel_6` (an `avdmanager` device id, default `pixel_6`) and `android-35` (default: the newest phone system image installed). A missing Android system image is never downloaded: the error names the `sdkmanager` command. `--device-locale` takes `de_DE` or `de-DE` (a language and a region) and sets the language of the device itself: an iOS simulator gets it before it boots (a simulator that is already running is refused, not restarted), an Android emulator gets it through `adb root` and a framework restart, which needs a `google_apis` or plain system image, not a Play Store one. Maestro's `--platform web` and its deprecated `--os-version` are not supported.

## probe hierarchy

```bash
probe hierarchy --device <id>                    # the agent's dump: one widget per line, Type(key=...)
probe hierarchy --format json --device <id>      # {"widgets":[{"type","key","children":[...]}]}
```

Prints the widget tree of the app on a device so you can find the selectors a test needs. The app must be running with the probe agent. It runs a `dump widget tree` step through `probe test`, so `--config` works as it does there, and a text field's value is masked as in any dump. The MCP tool `get_widget_tree` takes `format: "json"` for the same JSON.

`probe device view` starts a hub on `127.0.0.1` with a one-time token and prints one JSON line with `url`, `token` and `device`. It shows the Flutter layer from the on-device agent (not the status bar or system dialogs), accepts tap, long press, swipe and typed text, and writes no files. The protocol is described in [`docs/studio-device-protocol.md`](https://github.com/AlphaWaveSystems/flutter-probe/blob/main/docs/studio-device-protocol.md). The VS Code command "FlutterProbe: Open Device View" uses it.

### Device settings: `probe device set`

`probe device set <setting> <value> --device <id>` changes an OS setting of one named emulator or simulator, so a test can be tried in dark mode, with a large font or in another language without opening the system settings. `--device` is required (a serial, a UDID or a unique device name); `booted` is not accepted, so a change never lands on whichever device is running. Values are checked before anything runs.

| Setting | Android (`adb`) | iOS simulator (`simctl`) |
|---|---|---|
| `appearance <light\|dark\|auto>` | `cmd uimode night` (`auto` is Android only) | `simctl ui appearance` |
| `font_scale <value>` (the step `set font scale <value>` does the same inside a test) | a factor from 0.5 to 3.0, such as `1.3` (`settings put system font_scale`) | a content size category, such as `accessibility-large` (`simctl ui content_size`) |
| `locale <tag> --app <id>` | `cmd locale set-app-locales` (Android 13 or later; the app under test) | relaunches the app with `-AppleLanguages` and `-AppleLocale` (the app restarts) |
| `orientation <name>` | `portrait`, `landscape`, `reverse-portrait`, `reverse-landscape` (turns auto-rotate off) | the same four names, simulator only: `simctl` has no rotate command, so probe presses Rotate Left or Rotate Right in the Simulator app (it needs the Simulator app open with that device's window and the macOS Accessibility permission) and reads the orientation back |
| `open_url <link> [--app <id>]` | `am start -a VIEW`, restricted to `--app` when given | `simctl openurl` |

Physical iOS devices are refused (these settings use `simctl`). The settings persist on the device until you change them back, so set `appearance light`, `font_scale 1.0` or `medium`, and `orientation portrait` when you are done. The same operations are the `set_device_setting` MCP tool.

### Named devices

Every simulator or emulator probe opens has a name, and every test result records the device it ran on (name and id/serial; physical devices by model or serial). `probe device list` shows running emulators by AVD name, so `probe-checkout` or `my-avd` appears in JUnit/JSON/HTML reports instead of a bare serial. `--name` on iOS boots the simulator with that name or, when none exists, creates one with the default simulator's device type and runtime. Android emulators are named by their AVD (create it with Android Studio or `avdmanager`, then `probe device start --avd <name>`).

## probe ide serve

For editor extensions, not for people. `probe ide serve` reads JSON-RPC 2.0 requests from stdin, one JSON object per line, and writes one response line to stdout for each request that has an `id`. It stops when stdin closes. Nothing else is written to stdout, and the update check does not run.

```sh
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"list_devices"}' | probe ide serve
```

| Method | Parameters | Result | What it reads |
|---|---|---|---|
| `lint_text` | `root`: the absolute workspace folder (a file system root is refused). `text`: the buffer, up to 1 MiB. `path`: optional, the file the text belongs to, inside `root` | `{"findings": [{"line", "severity": "error" or "warning", "message"}]}`, in the order `probe lint` prints them. Line 0 means the finding has no line | files inside `root` only; a `use` target outside it is not read |
| `list_devices` | none | `{"devices": [{"id", "name", "platform", "state", "os_version", "transport", "model"}]}`; the optional fields appear when the device reports them | device state from adb and simctl |

Errors use the JSON-RPC codes: `-32700` for a line that is not JSON, `-32600` for a request that is not valid or a line over 2 MiB, `-32601` for an unknown method, `-32602` for bad parameters, and `-32603` for a failure while answering. A request without an `id` is a notification and gets no response. The page for extension authors is [Editor transport](/tools/editor-transport/).

## probe-convert

Standalone tool for converting tests from other frameworks. See [probe-convert](/tools/probe-convert/) for full documentation. For Maestro flows use `probe migrate maestro`; the Maestro converter inside `probe-convert` is smaller and leaves what it cannot express as `# TODO` comments.

```bash
probe-convert <file|dir> [flags]
probe-convert catalog [lang]
probe-convert formats
```
