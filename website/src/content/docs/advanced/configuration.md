---
title: Configuration Reference
description: Complete probe.yaml reference with all sections and settings.
---

FlutterProbe is configured via `probe.yaml` in your project root. All settings follow the resolution order: **CLI flag > probe.yaml > built-in default**.

## Full Example

```yaml
project:
  name: "My App"
  app: com.example.myapp
  launch_arguments: []           # passed to every launch of the app: iOS process arguments, Android extras ("key=value" string, bare "key" true boolean)

probe_version: 0.28.x          # pin the FlutterProbe CLI release; probe test stops before any test on another one

defaults:
  platform: ios
  timeout: 30s
  screenshots: on_failure
  video: false
  smooth: false                # true: a visible tap press, text typed a few characters at a time, animated scrolls; slower. --smooth for one run
  retry_failed_tests: 1
  grant_permissions_on_clear: true
  match: exact                 # text matching: exact (default, a case-sensitive substring), loose (fold case, accents, apostrophes, whitespace) or whole (the selector text must equal the widget's whole text, like Maestro); --match-loose / --match-whole override
  crash_evidence: false        # Android and iOS simulator: when a step loses its connection and the app died, print why (exit reason, crash text; masked) for the failed test; also for a test that ran past test_timeout. --crash-evidence turns it on for one run
  match: exact                 # text matching: exact (default) or loose (fold case, accents, apostrophes, whitespace); --match-loose overrides
  crash_evidence: false        # Android and iOS simulator: when a step loses its connection and the app died, print why (exit reason, crash text; masked) for the failed test; also for a test that ran past test_timeout. --crash-evidence turns it on for one run
  implicit_wait: 0s            # retry tap/type/see on "not found" for up to this long (Maestro-style); 0 = off. --implicit-wait overrides
  screenshot_source: auto      # auto | device | app: what a screenshot shows. auto = the device's whole screen on a local simulator or emulator (keyboard, status bar and system dialogs included), the Flutter surface elsewhere; app = the Flutter surface only. compare screenshot keeps the surface under auto. --screenshot-source overrides
  record_keep_pauses: false    # `probe record` and Studio's recorder write your pauses between actions as `wait N seconds`; off: a pause writes nothing, or `wait until "X" appears` before a tap on X. `probe record --keep-pauses` turns it on for a run
  close_keyboard_before_action: false  # close the on-screen keyboard first when a tap, long press, double tap or type-into target lies under it; off, such a step fails (`is under the on-screen keyboard`) and says to add `close keyboard`. --close-keyboard-before-action overrides
  include_tags: []             # run only tests carrying any of these tags (OR; case and a leading @ ignored), e.g. [smoke, critical]. --include-tags / --tag replace the list
  exclude_tags: []             # skip tests carrying any of these tags, applied after include_tags, e.g. [wip, flaky]. --exclude-tags replaces the list

devices:
  - name: iPhone 16 Pro
    serial: A1B2C3D4-E5F6-7890-ABCD-EF1234567890
  - name: Pixel 7
    serial: emulator-5554

agent:
  port: 48686
  device_port: 48686
  dial_timeout: 30s
  ping_interval: 5s
  token_read_timeout: 30s
  reconnect_delay: 2s
  reconnect_attempts: 4
  reconnect_backoff: 1s
  launch_timeout: 120s
  # driver_port: 49100     # iOS system-dialog driver port (default: derived from the simulator UDID)

device:
  emulator_boot_timeout: 120s
  simulator_boot_timeout: 60s
  boot_poll_interval: 2s
  token_file_retries: 5
  restart_delay: 500ms
  ios_device_id: A1B2C3D4-E5F6-7890-ABCD-EF1234567890  # optional: pin to a simulator UDID
  android_device_id: emulator-5554                      # optional: pin to an emulator serial

video:
  resolution: 720x1280
  framerate: 2
  screenrecord_cycle: 170s

visual:
  threshold: 0.5
  pixel_delta: 8
  require_baseline: false

tools:
  adb: /usr/local/bin/adb
  flutter: /usr/local/bin/flutter

# AI-powered assertions (see ... with ai, assert no visual defects with ai,
# read ... with ai into <var>) — optional, no default provider. Nothing is
# sent anywhere unless this block is configured AND a test actually uses
# `with ai`.
ai:
  provider: anthropic       # openai | anthropic | local — no default, must be set explicitly
  api_key: ${ANTHROPIC_API_KEY}
  model: claude-sonnet-4-20250514
  timeout: 60s
  redact:
    - selector: "#credit_card_field"

recipes_folder: tests/recipes
reports_folder: reports       # where a run writes videos, recordings, crash evidence, and the copies of the pictures of a phone run; --test-output-dir overrides it (pictures: DIR/screenshots; without it they are saved in reports/screenshots)

tests:
  include: ["**", "!wip/**"]  # which .probe files `probe test <dir>` runs: globs relative to <dir>; default: every file, recursively
  execution_order: [signup, verify]  # these files run first, in this order; the others follow in name order
  continue_on_failure: true   # false: after a failed test in an ordered file, skip the rest of execution_order

l10n:
  dir: lib/l10n             # folder with your .arb files, for l10n "key" in tests
  default: en               # fallback language / language before any set language

contracts:
  openapi: api/openapi.yaml # OpenAPI 3.x file(s) that `probe lint --contract` checks the mocks against

environment:
  TEST_USER: "admin@test.com"
  API_BASE: "http://localhost:8080"
```

## Sections

### probe_version

A top-level key, not inside a section. It pins the FlutterProbe CLI release the project is tested with. Leave it out and nothing changes.

| Value | Meaning |
|-------|---------|
| `0.25.1` | exactly this release |
| `0.25.x` | any patch release of 0.25 |

A leading `v` is accepted (`v0.25.1`). A pre-release or build version such as `0.25.1-rc.1` cannot be pinned. Any other value fails when probe.yaml loads, and the error names `probe_version`.

`probe test` checks the running CLI before anything else. If the CLI does not meet the pin, the run stops before a device is touched or a test starts. The message names the installed CLI, the required version and how to install the right one: the release page, or `brew install AlphaWaveSystems/tap/probe`, which installs the latest stable release. Nothing is downloaded and nothing is upgraded automatically.

A pre-release or build suffix on the installed CLI does not count against the pin: `0.25.1-fp3` meets `0.25.1`. A development build (`probe version` prints `dev`) meets no pin.

The agent is not part of the pin. `probe test` prints `probe CLI X / agent A` on stderr once the first agent answers the handshake. The connect-time handshake still compares the agent with the CLI: it warns on a different minor or patch version and refuses a different major version.

### project

| Key | Type | Description |
|-----|------|-------------|
| `name` | string | Project display name |
| `app` | string | Bundle ID (iOS) or package name (Android). On Android, uppercase letters in the last segment can become snake_case (`com.example.myApp` becomes `com.example.my_app`). `--device` uses the snake_case ID only when the ID as written is not installed and the snake_case ID is; `--devices` and parallel runs always use it. Validated against `^[a-zA-Z][a-zA-Z0-9_.]*$` |

### defaults

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `platform` | string | — | `android`, `ios`, or `both` |
| `timeout` | duration | `30s` | Per-step timeout |
| `screenshots` | string | `on_failure` | `always`, `on_failure`, or `never` |
| `video` | bool | `false` | Enable video recording |
| `retry_failed_tests` | int | `0` | Re-run a failing test up to this many extra times (0 = off); also `--retry-failed N` |
| `test_timeout` | duration | `0` (off) | Wall-clock limit per test attempt, e.g. `90s`; a test that runs past it fails with `test exceeded 90s`. Each retry gets its own limit. Overridden by `--test-timeout`; a value below 1s, or negative, is an error. See [timeouts and retries](/advanced/timeouts-and-retries/#a-limit-for-each-test) |
| `grant_permissions_on_clear` | bool | `false` | Auto-grant permissions after `clear app data`, on a single-device, parallel or composite run. `--yes` grants too; `--no-grant-on-clear` turns it off |
| `smooth` | bool | `false` | Make the run nice to watch: a visible tap press, text typed a few characters at a time, animated scrolls. Slower; also `probe test --smooth` |

### tests

Which test files `probe test <dir>` runs, and in which order. The keys follow Maestro's workspace `config.yaml` (`flows`, `executionOrder`), and `probe migrate maestro` writes them from it. Every key is optional: without `tests:` the command runs every `.probe` file under the folder, recursively, in name order, and goes on after a failure.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `include` | list of globs | all files, recursively | Globs relative to **each folder** given to `probe test` (`tests/` when none is given). `*` and `?` stay inside one folder, `**` crosses folders, a bare folder name (`auth`) is the files directly inside it. A glob starting with `!` removes the files an include glob selected (the order of the list does not matter). At least one glob without `!` is required, as in Maestro; a list of only `!` globs is refused. A file named on the command line (`probe test tests/wip/x.probe`) is always run |
| `execution_order` | list of names | — | Files to run first, in this order. A name is a file name without `.probe` (`login`) or a path that ends the file's path (`auth/login`, with or without `.probe`). A name several files share selects all of them; a name no file matches is a warning, not an error (an MCP structured result returns it in `warnings`). The other files run after them in name order. Not kept with `--shard` or `--parallel` (a warning says so) |
| `continue_on_failure` | bool | `true` | `false`: when a test of an ordered file fails, the ordered files after it are skipped (reported as skipped, with the reason) and the files outside `execution_order` still run. Same default as Maestro's `continueOnFailure` |

Differences from Maestro: Maestro's default `flows` is `*` (the top folder only), while without `tests.include` probe runs the whole folder, as it always did; and a Maestro flow may be named in `flowsOrder` by its `name:`, while `execution_order` names files (the converter rewrites such a name to its file).

### devices

List of target devices:

| Key | Type | Description |
|-----|------|-------------|
| `name` | string | Device display name |
| `serial` | string | UDID (iOS) or serial (Android). Use `auto` for auto-detection |

### web

A Flutter web run (`probe test --web-dir`, see [Web](/platform/web/)). Both paths are read relative to the folder `probe` runs in; a flag or `PROBE_CHROME` wins.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `dir` | string | — | The folder of the profile web build (`flutter build web --profile --dart-define=PROBE_AGENT=true --no-web-resources-cdn`, normally `build/web`). With it set, `probe test` is a web run unless a device option is given (that is refused). `--web-dir` for one run |
| `window_size` | string | `1280x800` | The size of the page, `WIDTHxHEIGHT` in pixels (200 to 4096 each way). Screenshots have this size. `--window-size` wins |
| `chrome_path` | string | the installed Chrome | The Google Chrome to run. Order: `--chrome`, `PROBE_CHROME`, this key, then the usual install places. Nothing is downloaded |

### agent

WebSocket connection settings:

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `port` | int | `48686` | Host-side WebSocket port. Left at 48686, a run may move off it when it is taken: an Android device is forwarded on the first free host port from 48686 (the app on the device keeps its own port), an iOS simulator is dialed on the port its agent writes. Any other value is never moved |
| `device_port` | int | same as `port` | On-device port (allows different host/device ports for parallel testing) |
| `dial_timeout` | duration | `30s` | How long a run waits for the first connection to the agent. Raise it on a busy CI machine ([below](#a-slow-first-connection)). `--dial-timeout` wins |
| `ping_interval` | duration | `5s` | WebSocket keepalive interval |
| `token_read_timeout` | duration | `30s` | How long a run waits for the app to start and write its auth token, before it connects. Raise it on a busy CI machine ([below](#a-slow-first-connection)). `--token-timeout` wins |
| `reconnect_delay` | duration | `2s` | Delay before reconnecting after app restart |
| `reconnect_attempts` | int | `4` | Max auto-reconnect attempts after a connection drop mid-test |
| `reconnect_backoff` | duration | `1s` | Base for exponential reconnect backoff: `delay = base << (attempt-1)` capped at 8s, ±20% jitter |
| `launch_timeout` | duration | `120s` | Max time for `restart the app`/`clear app data` to force-stop, relaunch, and reconnect — distinct from `dial_timeout` since a real app's cold-launch path (e.g. Firebase App Check init) can cost far more than a warm reconnect. Raise this if `restart the app` times out on a slow-starting app. Also settable per-run with `--launch-timeout` |
| `driver_port` | int | derived | Loopback port of the iOS system-dialog driver (1024-65535). Derived per simulator from its UDID (48790-48989) when unset; pin it when a port range is reserved per test lane. Also settable with `--driver-port`, which wins. Single-device runs only |

#### A slow first connection

On a busy machine (a shared CI runner, an app build in parallel) the app can take longer than 30 seconds to start after a fresh install. There are two waits, one after the other, and the error says which one ran out:

- `token not found within 30s`: the app had not written its auth token yet. This wait comes first, so an app that starts slowly normally stops here. Raise `token_read_timeout` (`--token-timeout`).
- `gave up after 30s`: the token was there, but the agent did not take the connection. Raise `dial_timeout` (`--dial-timeout`).

Give both longer in `probe.yaml`, or for one run with `probe test --token-timeout 90s --dial-timeout 90s`:

```yaml
agent:
  token_read_timeout: 90s
  dial_timeout: 90s
```

Both defaults stay at 30 seconds so that a run whose app is not running fails soon.

### device

Device/emulator management:

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `emulator_boot_timeout` | duration | `120s` | Android emulator boot timeout |
| `simulator_boot_timeout` | duration | `60s` | iOS simulator boot timeout |
| `boot_poll_interval` | duration | `2s` | Polling interval during boot |
| `token_file_retries` | int | `5` | Retries for reading token file |
| `restart_delay` | duration | `500ms` | Delay after force-stop before relaunch |
| `ios_device_id` | string | — | Preferred iOS simulator UDID or physical device UDID. Overridden by `--device` flag. Must be a UDID: a simulator UDID (a UUID) or a device UDID, as `probe device list` shows it; anything else stops the config load. |
| `android_device_id` | string | — | Preferred Android emulator serial or device serial. Overridden by `--device` flag |

### video

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `resolution` | string | `720x1280` | Android screenrecord resolution |
| `framerate` | int | `2` | Frames per second |
| `screenrecord_cycle` | duration | `170s` | Max segment length (chains to avoid 180s limit) |

### visual

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `threshold` | float | `0.5` | Max allowed pixel diff percentage |
| `pixel_delta` | int | `8` | Per-pixel color delta tolerance |
| `require_baseline` | bool | `false` | `true`: `compare screenshot` fails when its baseline image does not exist, instead of saving the screenshot as the baseline and passing (`--visual-require-baseline` for one run) |

### tools

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `adb` | string | `adb` (PATH) | Absolute path to the ADB binary, outside the repository |
| `flutter` | string | `flutter` (PATH) | Absolute path to the Flutter binary, outside the repository |

A `probe.yaml` belongs to the repository it sits in, so a path in it that points into that repository would run a program the repository carries. `probe test` and `probe doctor` (like Studio) use `tools.adb` and `tools.flutter` only when the value is an **absolute path to an executable file with the tool's name** (`adb`, or `adb.exe` on Windows; `flutter`, or `flutter.bat` or `flutter.exe` on Windows), **outside every repository the `probe.yaml` sits in** (each folder above it that holds a `.git`, up to the filesystem root, so a submodule's outer repository counts too), with symlinks resolved; a `probe.yaml` reached through a symlink is protected where it really is as well. Folders are compared as folders, not as text, so another spelling of the same folder (letter case on macOS or Windows) is still inside. Anything else stops the run with a message that names the key and says why.

**Without a `.git`** (a Docker `COPY`, a `git archive`, a copied folder), only the `probe.yaml`'s own folder is protected: a tools path elsewhere in that copy passes. Keep the `.git`, or pass `--adb`/`--flutter` explicitly, when you run a copy you did not make yourself.

Edge cases:
- **A `.git` higher up protects everything below it.** With a `.git` in your home folder (dotfiles kept in git), every repository below it is inside that one too, so a tool under `~/sdk` is refused for a `probe.yaml` under `~`. Move the SDK outside that folder (for example `/opt/android-sdk`), or pass `--adb`/`--flutter`.
- **A hard link or a bind mount** of a binary placed outside the repository is a file outside the repository, and it passes. Making one needs write access outside the repository, which a checked-out repository does not have.
- **On Windows** the file name is compared without regard to case (`ADB.EXE` is `adb.exe`), as Windows does. A folder whose file identity cannot be read (some network shares and file systems report none) counts as inside, so the path is refused rather than run. The message then says what could not be checked ("where it is cannot be verified, so it is refused: ..."), not that the tool is inside the repository. A folder on the way to the tool that cannot be read (permission denied) is reported the same way, not as a missing file.
- **Who reads these paths.** `probe test` and the other CLI commands read `tools.adb` and `tools.flutter`; Studio reads only `tools.adb`, and only when you press Connect. The VS Code extension reads the `tools` section to show it but runs neither path: it runs `probe`, which applies the rule above.

For contributors: a source test (`TestToolsFromProbeYAMLAreAlwaysChecked` in `internal/cli`) parses every non-test Go file under `internal/`, `studio/` and `cmd/` and fails when a `Tools` field is used outside the two files that apply the check. It works on the syntax, so it does not see a reader that gets the paths by reflection, through a `ToolsConfig` passed to a function (which reads `t.ADB` and never names `Tools`), from a marshalled copy of the config (YAML or JSON), or from a package outside those three folders. Keep new readers going through `configTool` (CLI) or `toolpath.Check` (Studio). To use a program from inside the repository on purpose, pass it as `--adb` or `--flutter`: a flag you type is used as given.

### ai

Settings for the [AI-powered assertion commands](/probescript/dictionary/#ai-powered-assertions)
(`see ... with ai`, `assert no visual defects with ai`, `read ... with ai into <var>`). Not
required unless a test uses `with ai` — omitting this block entirely is the default, and no
screenshot ever leaves the device/CI runner without it. There is no default provider by design:
every "with ai" call goes directly from the CLI to whichever provider you configure, never through
a FlutterProbe-operated relay (see `docs/research/maestro-ai-assertions-investigation.md` for why
this is a deliberate departure from Maestro's mandatory-cloud-upload model).

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `provider` | string | — | `openai`, `anthropic`, `local`, or `none` (Studio only: turns AI off even when a key is saved; the CLI does not accept it as a provider). No default — must be set explicitly, and a test using `with ai` fails fast (before any device connects) if this is unset |
| `api_key` | string | — | Provider API key. Supports `${ENV_VAR}` syntax. Not required for `provider: local` |
| `model` | string | `claude-sonnet-4-20250514` | Model name. Required, no default, for `provider: local` |
| `endpoint` | string | — | OpenAI-compatible base URL (e.g. `http://localhost:11434/v1`) for `provider: local`. Supports `${ENV_VAR}`. Required when `provider: local` — a test using `with ai` fails fast if it's missing |
| `timeout` | duration | `60s` | Per-request HTTP timeout for AI provider calls. Raise this for slow local models — the step timeout alone doesn't cover the provider HTTP call |
| `vision` | bool | `true` | Set `false` for a text-only model (most small local models have no image support). `see "..." with ai` is then judged from the screen's visible texts and keys instead of a screenshot; `assert no visual defects with ai` and `read ... with ai` need pixels and fail with a clear message. Refused when `redact` rules exist, since those can't be applied to text. See [AI & local models](/tools/ai/) |
| `redact` | list | — | Widgets to black out in the screenshot that the AI steps (`see ... with ai`, `see no defects with ai`, `read ... with ai`) and `--analyze` send to the provider (local or cloud). The same rules apply to the two tools that hand a picture to the AI session that calls them: the MCP `take_screenshot` tool and the MCP `studio_screenshot` tool (Probe Studio's automation interface). With rules set, each returns the Flutter surface only, never the device's whole screen (a native layer such as the keyboard or a system dialog has no widgets a rule can select, so `source: device` is refused), with the widgets blacked out by the same code the AI steps use; a rule that cannot be applied, or a `probe.yaml` that cannot be read, gives no picture and an error that says the screenshot was not returned to the AI session. Without rules nothing changes. A picture saved to disk or shown in the Studio window (the device view, a `take screenshot` step of a test run, the failure screenshot, reports and recordings) is not redacted: it is not handed to an AI by a tool. Every widget the selector matches when the agent is asked, right after the capture, is covered: the region of each is the box it is drawn in, scaled onto the picture and rounded outward. It needs `probe_agent` 0.26.0 or later (0.28.0 or later for a text selector that matches a `Text`), and 0.35.0 or later when a selector matches several widgets, a widget under a transform or a sliver; with an older one the step fails and sends nothing. The versions must agree: `probe` and `probe_agent` from 0.35.0 together cover every match; a `probe` from 0.35.0 with an older agent counts the matches (`see`) and refuses a selector that matches more than one; a `probe` before 0.35.0 with an agent from 0.35.0 gets an error for a selector that matches several widgets (the agent answers several matches only to a caller that asks for them), so it sends nothing either. A selector that matches nothing on the screen is skipped, with a warning, once the agent's count confirms it. A widget that leaves the screen between the capture and the lookup is not covered, and a failed step's failure screenshot is not redacted (it stays in `reports/`). Each entry: `selector:` — a ProbeScript selector (`"#credit_card_field"` or `"Card Number"`) |

```yaml
ai:
  provider: local
  endpoint: http://localhost:11434/v1   # e.g. Ollama
  redact:
    - selector: "#credit_card_field"
    - selector: "Email"
```

### hosted

Opt-in report upload to the hosted service (Probe Cloud, preview). Unrelated to the device-farm `cloud:` block. See [Probe Cloud (preview)](/tools/probe-cloud-preview/).

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `upload_report` | bool | `false` | Upload the scrubbed report after `probe test` (same as `--upload-report`); needs a license with the `probe_cloud` plan |
| `url` | string | placeholder, not live | Service base URL; https required (http only for localhost) |
| `label` | string | empty | Label for this upload (suite, shard or matrix leg); needed when one CI job uploads more than once |
| `timeout` | duration | `5s` | Upload time limit; an upload never fails the run |

`--upload-local` has no key here. A local run is a choice for one run, and `upload_report` never sends one. See the local runs section of [Probe Cloud (preview)](/tools/probe-cloud-preview/).

### studio

Settings for Probe Studio. The CLI ignores this section.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `ai_context.run_results` | bool | `false` | Let the Studio AI chat send the failures of the last run to the AI provider with each message |
| `ai_context.widget_tree` | bool | `false` | Let the Studio AI chat send the connected device's widget tree; obscured fields and credential-looking text are redacted first |
| `ai_allow_remote_endpoint` | bool | `false` | Let the Studio AI chat use a local endpoint that is not on this machine. Without it, `ai.provider: local` must name `localhost` or a loopback address |

The context switches are off unless set. While either is on, Studio shows a line above the chat input saying what is sent. The rules for keys, local endpoints and redaction are in [Use AI in Studio](/tools/ai/#in-studio). See [Studio](/tools/studio/). Studio's Workspace settings has an **AI provider** section that edits the `ai:` block and `ai_allow_remote_endpoint`; it keeps a plain `api_key` already in the file, which the CLI reads and Studio does not use, and never takes a key itself.

### perf

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `measure_all` | bool | `false` | Wrap every test in a measuring window named after the test (same as `--measure-all`) |
| `frame_budget_ms` | number | `16.7` | Build+raster time above which a frame counts as slow (`8.3` for a 120 Hz display, a looser value for debug builds). Needs agent 0.25+; an older agent keeps 16.7 and the run says so. Windows measured with different budgets are not compared on `slow_frames` |

### l10n

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `dir` | string | — | Folder with the app's `.arb` files (`app_en.arb`, `app_de.arb`, ...). Enables `l10n "key"` in tests |
| `default` | string | — | Language used before any `set language` / `--locale`, and the fallback for keys missing from a translation |

See [Testing localized apps](/advanced/multi-language/#your-arb-files-l10n-key).

### contracts

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `openapi` | string or list | — | OpenAPI 3.x documents (JSON or YAML) that `probe lint --contract` checks every `when ... respond` mock against. A relative path is relative to the folder of this `probe.yaml` |

```yaml
contracts:
  openapi:
    - api/openapi.yaml
    - api/payments.json
```

`contracts` is read by `probe lint --contract` and by the step `see response ... matches contract`; nothing else reads it. (`probe test --contracts-out DIR` writes Pact files from a run and does not use it: the consumer name is `project.name`.) See [Checking mocks against an OpenAPI contract](/tools/cli-reference/#checking-mocks-against-an-openapi-contract).

### environment

Key-value pairs that every test starts with, as `<NAME>` variables and as `${NAME}` environment values. Use them as `<NAME>` placeholders in any step, or as `${NAME}` (with an optional `${NAME:-default}`):

```yaml
environment:
  TEST_USER: "admin@test.com"
  API_BASE: "http://localhost:8080"
```

```
test "sign in"
  type "<TEST_USER>" into "Email"
```

- A `with examples` row (or CSV column) of the same name overrides the entry for that row.
- `${NAME}` finds these entries too. Precedence, highest first: `probe test -e NAME=VALUE`, the shell's environment, this block. So a CI job can override a file value with `-e` or `export`, and the file value is the fallback when neither is given. `<NAME>` placeholders see this block and `-e` (a `-e` value wins), not the shell's environment.
- The entries are not exported to the process environment of the app or of other programs; they exist inside the test run (recipes called with `use` included).
- Built-ins that need no entry: `${PROBE_DEVICE_ID}`, `${PROBE_SHARD_INDEX}` and `${PROBE_SHARD_COUNT}` (the shard of a `--shard N/M`, `--shard-split N` or `--shard-all N` run; unset when the run is not sharded).
- A value that looks like a credential (by its name, such as `API_TOKEN`, or by its length) is masked in output, like a `${NAME}` value.
- `probe lint` knows these names, so a `<NAME>` from this section is not reported as undefined.
- Probe Studio edits this block in Workspace settings (**Environment**, one `NAME=VALUE` per line), see [Probe Studio](/tools/studio/).

## Platform-Specific Configs

Use separate config files for parallel platform testing:

```bash
probe test tests/ --config probe.ios.yaml --device <IOS_UDID> &
probe test tests/ --config probe.android.yaml --device emulator-5554 &
wait
```
