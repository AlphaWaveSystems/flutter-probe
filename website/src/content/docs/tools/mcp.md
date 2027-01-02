---
title: MCP Server
description: Connect FlutterProbe to Claude Desktop, Claude Code, Codex, Gemini CLI, Copilot, Cursor, Windsurf, JetBrains and other AI agents via the Model Context Protocol.
---

FlutterProbe ships an MCP (Model Context Protocol) server, started with `probe mcp` from the `probe` binary you already installed (the standalone `probe-mcp` binary is the same server and keeps working), that exposes your entire test suite as tools callable by AI agents. Once connected, Claude Desktop, Cursor, or any MCP-compatible client can manage devices, write and run tests, record interactions, generate reports, and inspect results — all without leaving the AI chat.

> **`probe mcp` is the supported entry point.** It runs the same server as the standalone `probe-mcp` binary (stdio by default, `--http` for HTTP) and answers the same `tools/list`, so one install is enough. `probe-mcp` stays as an alias for existing client configurations and the `.mcpb` bundle. `probe mcp-server` is deprecated: it still runs the same server but prints a deprecation notice on stderr and will be removed in a future release.

**Unreleased (main after 0.36.0):** When an MCP tool invokes the `probe` CLI, the server compares its own version with the CLI it resolved (beside the server first, then on `PATH`). A mismatch, or a CLI whose version cannot be checked, appears as an additional warning text in the tool result with the CLI path. The first resolved path and its check are cached for the lifetime of the server; another path is checked again. Restart the server after installing or replacing the CLI at the same path. A `dev` version is compared as reported and does not identify a particular source revision. Tools that do not invoke the CLI are unaffected. MCP 0.36.0 does not yet provide this warning.

## What the MCP server exposes

### Device lifecycle (8 tools)

| Tool | Description |
|---|---|
| `list_devices` | List booted/connected simulators, emulators, and physical devices (id, name, platform, state, OS version) |
| `list_simulators` | List all iOS simulators (booted + shutdown) so the agent can pick one to boot |
| `list_avds` | List Android Virtual Device names available to launch |
| `start_device` | Boot an Android emulator (by AVD name) or iOS simulator (by UDID or `name`, created when missing); blocks until online. `device_model`, `device_os`, `device_locale` and `force_create` create the device on demand, as `maestro start-device`. Devices are always named so results are tied to a device |
| `shutdown_device` | Shut down an iOS simulator (`udid`) or Android emulator (`serial`) |
| `set_device_setting` | Change an OS setting of one named device: `appearance` (dark mode), `font_scale`, `locale` (needs `app`), `orientation` (Android; on an iOS simulator it turns the Simulator window, which needs the Simulator app open and the macOS Accessibility permission) or `open_url` (a deep link). `device` is required and never `booted`; values are checked before anything runs |
| `device_logs` | Read the recent system log of one named device: `adb logcat -d` on Android, `simctl spawn log show` on an iOS simulator. Bounded (`lines` 1 to 1000, default 200, about 48 KB), redacted (home paths shortened, tokens, keys and passwords masked, control characters removed) and read-only. `filter` keeps lines containing a text, `level` (Android) the lowest priority, `since` (iOS) how far back |
| `set_permissions` | Grant, deny or reset one runtime permission of an app on one named emulator or simulator (`device`, `app`, `permission`, `action`): `pm grant`/`pm revoke` on Android, `simctl privacy` on an iOS simulator. `permission` is a Maestro name (`camera`, `location`, `microphone`, `storage`, `medialibrary`, `contacts`, `phone`, `calendar`, `sms`, `bluetooth`, `notifications` on Android; `photos`, `motion`, `reminders`, `siri` on iOS), a full Android id such as `android.permission.CAMERA`, an iOS level (`location always`, `location inuse`, `location never`) or `all`; `action` is `grant`, `deny` or `reset` (also `unset`: back to "not asked yet", so the app is asked the next time it requests the permission; the result says so, and for a named permission on Android it checks the app's manifest and says when the app does not declare it, so nothing will ever ask. A simulator does not report that, so on iOS the result states the condition instead). A name the platform lacks, and `photos limited` (simctl cannot set it), are refused with the reason; values are checked before anything runs |

`device_logs` and `set_permissions` take a named device and never `booted`. Example calls:

```json
{ "name": "device_logs", "arguments": { "device": "emulator-5554", "lines": 100, "level": "W", "filter": "flutter" } }
{ "name": "set_permissions", "arguments": { "device": "emulator-5554", "app": "com.example.app", "permission": "camera", "action": "grant" } }
{ "name": "set_permissions", "arguments": { "device": "emulator-5554", "app": "com.example.app", "permission": "camera", "action": "unset" } }
```

The log text is cut to the newest lines within about 48 KB, and home paths, tokens, keys and passwords are masked before it is returned. On an iOS simulator `simctl privacy` closes the app when a permission changes, so start it again afterwards; iOS cannot grant `notifications` this way (answer the alert with `system_dialog`), and physical iOS devices are not supported. Android has no unset state, so `reset` revokes.

### Authoring & execution (14 tools)

| Tool | Description |
|---|---|
| `get_widget_tree` | Dump the live Flutter widget tree from the running app |
| `take_screenshot` | Capture the current screen and return it as an image. If several apps on an iOS simulator have Probe tokens, set `project.app` in `probe.yaml` to select the target. A device picture (on a local simulator or emulator, with source auto or device and without ai.redact rules) is taken after the app has settled and its scheduled frames have run, within about 3 seconds; a surface picture is the agent's own capture. On a local simulator or emulator the picture is the device's whole screen, so the on-screen keyboard, the status bar and a system dialog are in it; on a physical iPhone or in a cloud run it is the Flutter surface only, and the answer says which it is (and says when the keyboard is up and missing from a surface-only picture). `source` picks: `auto` (default), `device` (the device's whole screen wherever a tool can take it) or `app` (the Flutter surface only, what earlier versions returned); anything else is refused. With `ai.redact` rules in `probe.yaml` the picture is redacted before it is returned (FP-322): it is the Flutter surface only, whatever `source` says (`device` is refused, because a native layer such as the keyboard or a system dialog has no widgets a rule can select), with the widgets of the rules blacked out, and the answer says so. If a rule cannot be applied (the agent cannot measure a widget or does not report the screen size, or `probe.yaml` cannot be read) no picture is returned and the answer says why. Without rules in any config file of the folder nothing changes (the run is started without `--redact-screenshots`, so any `probe` binary takes the picture). The capture run reads `probe.yaml` only (`take_screenshot` passes no `--config`); rules, or a file that cannot be read, only in a `probe.<platform>.yaml` of the folder mean no picture, and the answer says where they are. A picture is returned only from a capture run that succeeded and, when redaction was asked for, only the file that run said it saved. The `name` is cleaned to a plain file-name fragment (separators, control characters, `..` and characters with a meaning in a script or a file pattern become `_` or are dropped; at most 120 bytes; empty means `mcp_capture`). The picture returned is the newest file named exactly `<name>_<digits>.png` that the capture just wrote (a name that merely starts with the same text does not match, and a failed capture is reported as not found instead of returning an older file). A picture over 2 MB or 2000 px on a side is scaled down; one that would need too much memory to decode is refused. |
| `read_test` | Read the contents of a file (a `.probe` file). With `ai.redact` rules in the project, or a config that cannot be read, a picture inside the text is left out and a picture file is refused (see [AI redaction](/tools/ai/)) |
| `write_test` | Create or overwrite a `.probe` file — content is validated before writing; syntax errors are returned without creating the file. A path inside `tests/generated/` is refused (see [Annotation-driven tests](#annotation-driven-tests-flutter_probe_annotation--flutter_probe_gen)) |
| `run_script` | Execute inline ProbeScript without creating a file |
| `migrate_maestro` | Convert Maestro YAML flows to ProbeScript, lint each output file and return a verdict per file (with its TODO lines; `yaml` converts inline YAML and `dry_run` writes nothing, both return the ProbeScript), a summary of the TODOs left by category, the counts `todo_steps` and `warning_steps` (steps lost or approximated; `strict: "true"` makes the call an error when either is above zero) and the JSON report the CLI writes with `--report` (recursive, mirrors subdirectories, 2.x syntax; a selector `index` becomes an ordinal, `index: 0` is `tap on 1st "Item"`, and `pasteText` becomes `paste from clipboard` plus `type "<clipboard>"`; `runFlow` helpers become recipe files, as in the CLI, and a `runFlow` `env` becomes the named arguments of the recipe call); `format: "annotations"` (experimental) returns annotated Dart for `flutter_probe_annotation` instead (see "Migrating a Maestro flow" below); a directory with a Maestro `config.yaml` converts the flows its `flows` globs select, with tags, `onFlowStart`/`onFlowComplete` hooks and a `probe.yaml`; conversion warnings come back in the result as `warning:` lines, never on stdout |
| `run_tests` | Run `.probe` test files (supports composite multi-device tests via `composite_devices`) |
| `start_tests` | Start the same run in the background and return a `job_id` at once, for a multi-device run or one that outlasts your client's tool timeout |
| `test_status` | Progress of a background run: state (`running`, `passed`, `failed`, `cancelled`), elapsed seconds and the last lines of output |
| `test_result` | The full retained output and exit code of a finished background run |
| `cancel_tests` | Stop a background run (its whole process group is terminated) |
| `list_files` | List the `.probe` files under a directory (or one file), one path per line, sorted. The server walks the folder itself: hidden folders, `node_modules` and `build` below the path are not entered (`run_tests` does run tests in them, so a test there runs but is not listed), a folder that cannot be opened, or a `.probe` link that is not listed (one that cannot be resolved, such as a missing target or a loop of links; one that points outside the working directory; one that does not point to a file), is named after the list under `Not listed:` with the reason of each (up to 10 names, the rest counted) and does not fail the listing, a path or a file outside the working directory is refused by its text, whether or not it exists (an absolute path is known inside by the working directory as the system names it and by its real path; one spelled through another link above it is refused although it names a file inside, as is one with different letter case on a case-insensitive volume; a relative path always works), the path is then resolved as written, link by link (a `..` after a link is taken from the link's target, and a path that ends in a separator or `.` after a file is refused as "not a directory"), a chain of up to 255 links is followed, which is more than macOS (32) or Linux (40) follow, so a test reached through a longer chain than the system's own is listed here and `run_tests` cannot open it, and an answer is cut at 5000 files |
| `lint` | Validate `.probe` file syntax without running (warns on a recipe declared with a name that a call cannot reach: one that starts with a ProbeScript keyword such as `log in as` or with a filler word such as `on`, or has capital letters; `contract: "true"` also checks each `when ... respond` mock against the OpenAPI files in `contracts.openapi` of `probe.yaml`, the same as `probe lint --contract`; **unreleased (main after 0.36.0):** `strict: "true"` makes the call fail on a warning, the same as `probe lint --strict`) |
| `record` | Record user interactions and generate a `.probe` test file (runs for `timeout` duration, default 30s); the file it returns passes the same rule as `read_test` |

`get_widget_tree`, `take_screenshot`, `run_script`, and `run_tests` accept an optional `device` argument (serial or UDID) to pin a specific target.

The same tools (and `start_tests`) accept an optional `port` argument, the agent port (`--agent-port`), as a number in text. Leave it out: when two devices are running, an iOS simulator is dialed on the port its own agent reports (the agent of a second simulator moves up from 48686) and an Android device is forwarded on the first free host port from 48686, so `get_widget_tree` with `device` alone reaches the right device. Pass `port` only to pin one, for example `{"device": "<udid>", "port": "48700"}` for an app built with `--dart-define=PROBE_PORT=48700`. A value that is not a whole number from 1 to 65535 is refused before anything runs, and `port` together with `--agent-port` or `--port` in `flags` is refused as ambiguous. On an iOS simulator the port is fixed when the app is built (`--dart-define=PROBE_PORT=<n>`): on a single-device run a `port` the app does not listen on is an error that names both ports; with `--devices` and after a restart the CLI follows the port the app wrote. The `port` argument reaches the CLI as `--agent-port`.

### Reporting & generation (7 tools)

| Tool | Description |
|---|---|
| `get_report` | Read the most recently modified JSON test run report. An HTML report has its screenshots inside it as `data:image/...` URIs; with `ai.redact` rules in `probe.yaml`, in a `probe.<name>.yaml` of the working directory or in the config file a JSON report names (or a config that cannot be read) they are left out of the text that is returned. An HTML report names no config file, so only `probe.yaml` and `probe.<name>.yaml` in the working directory are seen for it: rules only in another location (`config/ci.yaml` with `probe test --config config/ci.yaml --format html`, a file outside the working directory) are not, and its pictures come back un-redacted. Only `data:image/...` URIs are left out (a type-less or `application/octet-stream` `data:` URI and bare base64 are not recognised). See [AI redaction](/tools/ai/). |
| `perf_trend` | Show how a measured performance number (memory, CPU, frames, data) changed over past runs |
| `perf_compare` | Compare two performance baseline files and list what got worse |
| `generate_report` | Generate a standalone HTML report from a JSON results file (`format: "html-detailed"` adds the step list of every test) |
| `generate_test` | AI-generate a `.probe` test from a natural language prompt, with the configured `ai:` model (a local model works) |
| `system_dialog` | List, see, tap, dismiss or wait for OS system dialogs (permission alerts, the iOS share sheet, StoreKit sign-in) on a simulator/emulator; `sign-in-sandbox` provisions the StoreKit tester. Typing is deliberately not exposed (secrets) |
| `triage_failure` | Optional, advisory: explain failures in a JSON report with the configured `ai:` model (a local model works). Never affects results |


### Live sessions (3 tools)

| Tool | Description |
|---|---|
| `session_open` (`host`, `port`, `token`), `session_step` (`session_id`, `step`), `session_close` | A held live session for step-by-step work, like Maestro's MCP: `session_open` connects once to an agent (a phone on the network, or a forwarded port on `127.0.0.1`), `session_step` runs one ProbeScript step (or a few lines, strictly parsed) and answers at once with what it printed and whether it passed, `session_close` hangs up. One session per agent address, closed after `idle_seconds` (default 600) without a step or when the server stops. The token is never echoed and is masked in every output. Not yet: connecting by device id, and steps that need device control (restart the app, clear app data, system dialogs). Example: `session_open` with `host: "192.168.1.20"`, `token: "..."`, then `session_step` with `step: tap on "Login"`, then `session_step` with `step: see "Welcome"` |

### Backend traffic and contracts (3 tools)

| Tool | Description |
|---|---|
| `http_log` (`session_id` or `recording`, `filter`, `method`, `status`, `mocked`, `since`, `last`, `include_bodies`), `contract_check` (`spec`, `session_id` or `recording` or one exchange of your own), `contract_export` (`dir`, `consumer`, `session_id` or `recording`) | The app's recorded HTTP traffic and what FlutterProbe does with it against a contract. All three answer JSON, read the traffic from exactly one source (a held session's live log with `session_id`, or a folder written by `probe test --record` with `recording`: one recording bundle, or a folder of them such as `reports/recordings`), and redact what they return with the redactor of `--record` and of the Studio Network tab, which is one redactor for the CLI, the recorder, the MCP tools and Studio (credential headers and query parameters, secret-looking values in bodies read by their structure, emails and home folders, any token of the run). `http_log` returns the newest exchanges (default 20, at most 100; every body cut at 2000 characters; the whole answer at 48 KiB) with `matched`, `shown` and `truncated` so a cut is never silent. `contract_check` checks the real (non-mocked) responses against an OpenAPI 3.x contract with the checker of `see response ... matches contract`: it returns `ok`, the counts (`matched`, `mismatched`, `not_checked`, `skipped_mocked`) and the mismatches with the operation, the contract file and the place in the body (`$.items[0].id`). A response that cannot be checked (a failed request, a url the contract does not declare, a body cut at 64 KiB) is `not_checked`, never a match, and `ok` is true only when something was checked and everything matches. The contract is `spec` (a file, or several separated by commas) or `contracts.openapi` of `probe.yaml`. `contract_export` writes the Pact v3 files of `probe test --contracts-out` with the same code into `dir`; it exports whatever the source holds (the flag keeps only tests that passed), so read `http_log` first. Free and local, like every tool of this server |

### Probe Studio automation (14 tools)

| Tool | Description |
|---|---|
| `studio_open_workspace`, `studio_list_devices`, `studio_connect` (a device id, or `host`/`port`/`token` of a phone on the network), `studio_run_file`, `studio_run_script`, `studio_cancel`, `studio_run_state`, `studio_results`, `studio_screenshot`, `studio_widget_tree`, `studio_ui_state`, `studio_list_dir`, `studio_read_file`, `studio_disconnect` | Drive a running Probe Studio (started with `PROBE_STUDIO_AUTOMATION=1`) without a window: open a workspace, connect to a device, run a `.probe` file inside the open workspace (other paths are refused), or part of one with `line` (the test that contains a line), `tag` or `failed_only`, read the workspace (`studio_list_dir` lists a folder of it, `studio_read_file` reads a `.probe` file of it, both read-only and confined to the workspace), let go of the device with `studio_disconnect`, and read step-by-step progress (`studio_run_script` runs inline ProbeScript through the same path, saved under `.probe-agent/` in the workspace, and Studio shows its steps as it runs); a failed `see` or `tap` step in `studio_run_state` carries a `triage` with a suggested fix and a reason (rule-based, no AI) |

Studio's Send request, Network tab and Explain failures methods are deliberately not in the automation endpoint's method list, so no `studio_*` tool can send a request, read the request log or ask an AI provider for advice.

`studio_screenshot` returns the picture to the AI session that calls it, so it is redacted like the `take_screenshot` tool: with `ai.redact` rules in the open workspace's `probe.yaml` the widgets of the rules are blacked out and the picture is the Flutter surface only; when a rule cannot be applied, or `probe.yaml` cannot be read, there is no picture and the answer says the screenshot was not returned to the AI session. Without rules nothing changes. What Studio shows in its own window is not redacted.

### Project management (3 tools)

| Tool | Description |
|---|---|
| `init_project` | Initialize a new FlutterProbe project (creates `probe.yaml` and `tests/` scaffold) |
| `validate_project` | Check `probe.yaml` and the `probe_version` pin without a device. Returns a JSON report (`probe.validate/1`): each check is ok, warn or fail, with a fix for any problem |
| `doctor` | Check that the project and this machine are ready for `probe test`. Returns a JSON report (`probe.doctor/1`): each check is ok, warn or fail, with a fix for any problem. In a project that uses the annotation packages it adds `gen-pkgs`, `gen-files` and `gen-ci` warnings. Changes nothing |

`write_test` also reads a widget's text into a variable (needs a `probe_agent` that reports `read_text`; an older agent is refused with an update message):

```probe
test "show the total"
  store text of #total as amount         # any selector: store text of "Balance" as bal
  see "Total: <amount>"
```

`write_test` also sends HTTP calls with headers, `PATCH`, `multipart/form-data` parts and values taken out of the JSON response (the call runs on the CLI; a part ProbeScript cannot read, such as a header without a colon, is refused when the file is written):

```probe
test "log in, then upload"
  call POST "https://api.example.com/login" with body "{\"user\":\"a\"}" and store json "data.token" as token
  call PATCH "https://api.example.com/users/1" with header "Authorization: Bearer <token>" and body "{\"name\":\"new\"}"
  call POST "https://api.example.com/avatar" with header "X-Token: <token>" and field "caption" "me" and file "avatar" "fixtures/me.png"
  see "<response.status>"
```

`write_test` also copies a widget's text to the clipboard and erases characters from the focused field, the forms Maestro calls `copyTextFrom` and `eraseText` (the copy needs a `probe_agent` that reports `read_text`, the erase one that reports `press_key`; an older agent is refused with an update message):

```probe
test "reuse a generated id"
  copy text of #orderId to clipboard     # also: copy #orderId to clipboard; the text is in <clipboard> afterwards
  tap on #search_field
  erase 5 characters                     # backspaces the focused field 5 times (1 to 100); erase characters is 50
  type "<clipboard>"                     # no target: inserted at the caret of the focused field, so what erase left stays (type "x" into #f sets the whole text)
```

`write_test` also asserts which tab, navigation destination, chip or list tile is selected, and whether the device is in dark or light mode (needs a `probe_agent` that reports `see_selected`; an older agent is refused with an update message):

```probe
test "second tab is open"
  tap "Search"
  see "Search" is selected               # a tab, navigation destination, chip or list tile
  don't see "Home" is selected
  see appearance dark                    # the platform brightness; also: see appearance light
```

`write_test` also scopes a selector to a container, an anchor or a widget's content, with a text or an `#id` as the operand (needs a `probe_agent` that reports `scoped_selectors`; an older agent is refused with an update message):

```probe
test "buy the second card"
  tap "Buy" in #card_b                   # the same text in every card: scope it to one
  tap "Buy" below #header                # also above, left of, right of
  tap #card_a containing "Alpha"         # the widget whose subtree holds a text or an #id
```

`write_test` also checks values the test holds, and stops a test on purpose:

```probe
test "total matches"
  store text of #total as amount
  assert "<amount>" is not empty
  assert "<amount>" equals "42"          # or contains, does not equal, does not contain, is empty
  fail "unreachable"                     # stops the test, failed, with this message
```

`write_test` also says how a text selector compares (needs a `probe_agent` that reports `text_match`; an older agent is refused with an update message). A plain text is a substring, so `tap "Item 1"` also taps "Item 10". `exact` matches the whole text, `regex` a regular expression that has to match the whole text, as Maestro's text selector does. A backslash is written twice in a ProbeScript string:

```probe
test "pick the right item"
  tap exact "Item 1"                     # not "Item 10"
  tap regex "Item \\d+"                  # the whole text matches Item, a space and digits
  see exactly 3 regex "Order #\\d+"
  tap 2nd regex "Item \\d+"
```

`probe test --match-whole` (or `defaults.match: whole`) makes every text selector without a mode of its own whole-text. `migrate_maestro` converts a Maestro text selector that is a regular expression (`tapOn: "Item.*"`, `assertVisible: "Order #\\d+"`) to the `regex` form instead of a TODO.

Screenshot steps take a crop, a baseline path and a match percentage (`write_test` keeps them; `migrate_maestro` writes them for `takeScreenshot` and `assertScreenshot`):

```probe
  take screenshot "price" of "Price Label"
  compare screenshot "hero" against "baselines/hero.png" within 95 percent
  compare screenshot "price" of "Price Label" within 99 percent
```

`against` is a `.png` path inside the project folder (an absolute path or one that leaves the folder is refused); `within N percent` is the share of the picture that must be unchanged, so `within 95 percent` allows 5 percent of the pixels to differ. Without it the `visual.threshold` of `probe.yaml` applies. A baseline that does not exist is created from the screenshot and the step passes, with a warning that nothing was compared (in `warnings` of a structured result); `visual.require_baseline: true` in `probe.yaml`, or `--visual-require-baseline` in `flags` of `run_tests`, `start_tests` or `run_script`, makes it fail instead, like Maestro. `migrate_maestro` maps `assertScreenshot: {path, cropOn, thresholdPercentage}` to `of`, `against` and `within N percent` (Maestro's default of 95 percent is written out), and `takeScreenshot: {cropOn}` to `of`.

`write_test` also takes a state after the selector of an action (needs a `probe_agent` that reports `selector_state`; an older agent is refused with an update message). The widgets the selector names that are not in the state are left out, so a duplicated label is told apart by its state:

```probe
test "pick by state"
  tap "Save" enabled                     # the enabled one of two Save buttons
  tap #agree checked
  tap 2nd "Item" enabled                 # counts only the enabled ones
  tap "Save" in #save                    # a text AND an id: the text at or inside the widget with that key
```

The words are `enabled`, `disabled`, `checked`, `focused`, `selected`, `filled` and `empty`, on `tap`, `long press`, `double tap`, `clear`, `toggle` and `type ... into`; `see` keeps `is <state>`, which asserts. `migrate_maestro` writes a `tapOn` selector with `enabled`, `checked`, `focused` or `selected` as this form (`enabled: false` is `disabled`), and a selector with a `text` and an `id` as `"Save" in #save`.

`write_test` also takes several scopes on one selector (needs a `probe_agent` that reports `selector_chains`; an older agent is refused with an update message): a container inside a container at any depth, a widget that holds several things, and an id or a text that carries a variable:

```probe
test "scope a selector"
  tap "Buy" in #row in #list            # a Buy inside a Row that is inside the list (Maestro's nested childOf)
  tap #card containing "A" and "B"       # only a card that holds both (containsDescendants with several items)
  tap #card_${N}                         # the value of N is put in when the test runs, like "${NAME}" in a text
```

`migrate_maestro` writes a `childOf` inside a `childOf` as the chain, `containsDescendants` with several items as `containing ... and ...`, and an `id` that has a `${NAME}` in it as the `#id`, instead of a TODO.

`write_test` also lets a wait, response or AI step fail gracefully, and retries a state check inside a time budget:

```probe
test "optional waits"
  wait until "Promo" appears optional within 5 seconds
  wait for response "/api/promo" optional
  read "the 6-digit code" with ai into otp optional
  see "Save" is enabled within 10 seconds     # retried until the button is enabled
```

`write_test` also checks what the app really sent and received against the OpenAPI contract named by `contracts.openapi` in `probe.yaml` (status, content type and JSON body; a body cut at 64 KiB, a failed request or a url the contract does not declare is "not checked" and fails):

```probe
test "orders match the contract"
  open the app
  wait for response GET "/api/orders" status 200
  see response GET "/api/orders" matches contract
  see response GET "/api/orders" json "items" is array
  see response GET "/api/orders" json "items[0].total" is number
  see response GET "/api/me" json "data.plan" is not null
```

`write_test` also branches on the platform of the connected device (`android` or `ios`; `otherwise` is optional):

```probe
test "allow tracking"
  if platform is ios
    tap "Allow"
  otherwise
    tap "While using the app"
  store text of #count as n
  if "<n>" equals "3"
    tap "Done"
```

`write_test` also gives a recipe its arguments by name (no spaces around the `=`; a parameter or a named argument lasts for the call only, and `${NAME}` inside the recipe reads a named argument first), the form `migrate_maestro` writes for a `runFlow` with `env`:

```probe
recipe "sign in as" (email, password)
  type "<email>" into "Email"
  type "<password>" into "Password"
  type "${REGION}" into "Region"

test "named arguments"
  sign in as with email="a@b.co" password="pw" REGION="eu"
  sign in as "c@d.co" with password="pw2"
```

`write_test` also writes launch arguments and steps for a second app (`open the app` is a restart with the arguments; they are added to `project.launch_arguments` of `probe.yaml`), and the keychain-only reset of an iOS simulator:

```probe
test "second app and keychain"
  open the app with "-ui_test" "mode=fast"
  kill the app "com.example.other"
  clear app data "com.example.other"
  clear keychain
```

`write_test` also writes the Home button, the hardware keys `press lock`, `press power`, `press volume up` and `press volume down` (Android takes all four; an iOS simulator takes `press lock` and fails the other three; a physical iPhone fails all four), a stay in the background, a rotation and a shake (Android, and an iOS simulator through the Simulator app; a physical iPhone skips `rotate` with a warning, and `shake` fails on a physical device of either platform):

```probe
test "state survives the background"
  rotate landscape
  background the app for 3 seconds
  bring the app to the foreground
  press home
  open the app
  press volume up
  press lock
  rotate portrait
  shake
```

It also writes loops that run while, or until, a text is visible. The bound is optional and defaults to 10, so a test cannot hang:

```probe
test "load everything"
  repeat while "Load more" appears up to 5 times
    tap "Load more"
  repeat until "Done" appears
    swipe up
  repeat until "<n>" equals "3" up to 8 times
    tap "Add"
    store text of #count as n
```

`write_test` also takes gestures at a point (needs a `probe_agent` that reports `point_input`; an older agent is refused with an update message):

```probe
test "swipe the pager"
  tap at 50%,50%                         # percent of the screen; tap at 120,300 is logical pixels
  long press "Item" at 90%,50%           # a point inside an element, in percent of it
  swipe from 80%,50% to 20%,50% over 400 ms
  tap "Add" 3 times every 200 ms         # three taps, 200 ms apart (2 to 50 taps; 100 ms when `every` is left out)
  tap "Map" at 80%,20% 2 times           # a repeat of a point inside an element
```

The full workflow this enables: `list_devices` → `start_device` (if needed) → `get_widget_tree` → `write_test` → `run_tests` → `get_report` → `generate_report` — a complete AI-driven test authoring loop, including device bring-up and HTML reporting.

### Annotation-driven tests (2 tools)

| Tool | Description |
|---|---|
| `list_annotated_tests` (`project`) | List the Dart files of a Flutter project that declare tests as annotations (`@ProbeSuite`, `@ProbeTest`, `@ProbeRecipe`, `@ProbeCompositeTest`), as JSON: for each file the `tests/generated/<path>.probe` that `flutter_probe_gen` writes for it, the annotation counts, and a `state` of `missing` (not generated yet), `stale` (the Dart file is newer) or `current`. `generator_ready` is false, with the missing packages listed, when `pubspec.yaml` lacks `flutter_probe_annotation`, `flutter_probe_gen` or `build_runner`. Read-only: nothing is written and no build runs. It counts annotation text in `lib/**/*.dart` (comment lines skipped), so a count can be higher than what the build emits |
| `generate_annotated_tests` (`project`, `delete_conflicting_outputs`) | Run `dart run build_runner build` in the project, then parse-check every generated `.probe` file with the strict ProbeScript parser. Returns JSON with `ok`, the command, the tail of the build output and one entry per generated file (`parses`, `error`). `ok` is true only when the build exited 0 and every generated file parses; a failed build or a file that does not parse is an error result. The command is fixed, runs in the project folder with a 10 minute limit, and needs `dart` on `PATH`. A project without the three packages in `pubspec.yaml` is refused before anything runs. `delete_conflicting_outputs: "true"` adds `--delete-conflicting-outputs`, which overwrites a file in `tests/generated/` that the build did not write; leave it off unless the build asks for it |

### Syntax (1 tool)

| Tool | Description |
|---|---|
| `cheat_sheet` (`section`) | Return the ProbeScript cheat sheet: the reserved words and a runnable example for every step form (tap, type, see, wait, swipe, scroll, system dialogs, recipes, hooks, composite tests and more). Read-only. It is generated from the [grammar page](/probescript/grammar/), the complete EBNF, and a test fails when the two differ, so it matches what `write_test` and `session_step` accept. `section` returns only the sections whose heading contains that text (case-insensitive), for example `Tap` or `Wait`; an unknown section is an error that lists the section names. Example: `cheat_sheet` with `section: "Wait"` before writing a wait step |

The server also sends `instructions` in its `initialize` answer: a short how-to-start (call `cheat_sheet`, then `doctor` and `list_devices`, look with `get_widget_tree`, work step by step with `session_open`/`session_step`/`session_close` or write whole tests with `write_test` and `run_tests`). Clients that show server instructions to the model give it the order of the tools before it reads any tool description.

### Update check (1 tool)

| Tool | Description |
|---|---|
| `update_status` | Report whether a newer stable FlutterProbe release exists than this server's version. Read-only. It asks GitHub at most once a day, follows the opt-out (`PROBE_NO_UPDATE_CHECK=1`, or `probe prefs set update-check off`), and reports the latest version as unknown, with no error, when GitHub cannot be reached. Returns JSON: `current`, `latest` (empty when unknown), `update_available`, `source` (`network`, `cache`, `disabled` or `unknown`), `release_url` and `checked_at` |

### Every tool at a glance

This table is generated from the server's own `tools/list`, so it always matches the tools `probe mcp` serves. The tables above add detail and examples.

<!-- tools-table:start (generated from tools/list; run UPDATE_MCP_DOCS=1 go test ./internal/mcp -run TestGeneratedToolTablesUpToDate) -->
| Tool | What it does |
|---|---|
| `list_devices` | List all connected/booted simulators, emulators, and physical devices. |
| `list_simulators` | List all iOS simulators (booted AND shutdown). |
| `list_avds` | List Android Virtual Device (AVD) names available on the host. |
| `start_device` | Boot an Android emulator (by AVD name) or iOS simulator (by UDID). |
| `shutdown_device` | Shut down an iOS simulator (provide udid) or an Android emulator (provide serial). |
| `set_device_setting` | Change an OS setting of one named emulator or simulator: appearance (dark mode), font_scale, locale (app language, needs app), orientation (Android; on an iOS simulator it turns the Simulator window, which needs the Simulator app open and the macOS Accessibility permission) or open_url (a deep link). |
| `get_widget_tree` | Dump the live widget tree from the running Flutter app. |
| `read_test` | Read the contents of a file (a .probe test file). |
| `write_test` | Create or overwrite a .probe test file. |
| `run_script` | Execute an ad-hoc inline ProbeScript without creating a file. |
| `run_tests` | Run FlutterProbe .probe test files against the connected Flutter app. |
| `start_tests` | Start FlutterProbe tests in the background and return a job_id immediately, instead of blocking like run_tests. |
| `test_status` | Progress of a background run started with start_tests: state (running, passed, failed, cancelled), elapsed seconds, the last lines of output, and the exit code once it has finished. |
| `test_result` | The full retained output and exit code of a finished background run (the last 1 MB of output; output_dropped_bytes says how much earlier output was cut). |
| `cancel_tests` | Stop a background run started with start_tests. |
| `list_files` | List the .probe test files under a directory (or one file), one path per line, sorted. |
| `migrate_maestro` | Convert Maestro YAML flows to ProbeScript .probe files. |
| `lint` | Validate .probe files without running them. |
| `take_screenshot` | Capture the current screen of the running Flutter app on a device and return the image. |
| `get_report` | Read the most recently modified JSON test run report. |
| `perf_trend` | Show how a measured performance number changed over past runs (from reports/perf-history.jsonl, written by probe test whenever a test uses start measuring ... |
| `perf_compare` | Compare two performance baseline files (written by probe test --perf-baseline FILE --perf-update-baseline) and list every measurement that got worse by more than the tolerance in the second one. |
| `generate_test` | Use AI to generate a .probe test file from a natural language description. |
| `init_project` | Initialize a new FlutterProbe project in the current working directory. |
| `validate_project` | Check probe.yaml and the probe_version pin without connecting to a device or running tests. |
| `doctor` | Check that this project and this machine are ready for probe test: probe.yaml, the tests folder, the Flutter SDK, the platform tools (adb for Android, xcrun for iOS), the visible devices and, in a project with web.dir, web.chrome_path or PROBE_CHROME, the Google Chrome and the web build of a Flutter web run (the version is read with chrome --version, no browser starts); in a project that uses flutter_probe_annotation or flutter_probe_gen it also warns about missing build_runner setup, missing generated tests under tests/generated and a CI that does not run build_runner. |
| `cheat_sheet` | Return the ProbeScript cheat sheet: the reserved words and a runnable example for every step form (tap, type, see, wait, swipe, scroll, system dialogs, recipes, hooks, composite tests and more). |
| `update_status` | Report whether a newer stable FlutterProbe release exists than this server's version. |
| `generate_report` | Generate a standalone, self-contained HTML test report (one file; a failed test's screenshots are inside it) from a JSON results file. |
| `triage_failure` | OPTIONAL and advisory: explain the failed tests in a JSON results file using the AI model configured in probe.yaml (ai: block — a local OpenAI-compatible model such as Ollama or LM Studio works with no API key). |
| `system_dialog` | Inspect and answer OS-level system dialogs that live outside the Flutter app and are invisible to get_widget_tree: iOS permission alerts, the StoreKit "Sign in to Apple Account" sheet, the app's iOS share (activity) sheet, Android permission dialogs. |
| `record` | Record user interactions with the running Flutter app and generate a .probe test file. |
| `list_annotated_tests` | List the Dart files of a Flutter project that declare tests as annotations (@ProbeSuite, @ProbeTest, @ProbeRecipe, @ProbeCompositeTest from flutter_probe_annotation), with the tests/generated/<path>.probe file the flutter_probe_gen builder writes for each, as JSON: {project, generator_ready, missing, count, files:[{source, annotations, generated, state}]}. |
| `generate_annotated_tests` | Run the flutter_probe_gen build (dart run build_runner build) in a Flutter project, so the annotated Dart sources are turned into .probe files under tests/generated/, then parse-check each generated file with the strict ProbeScript parser. |
| `http_log` | Read the HTTP exchanges the app made (dart:io traffic the agent records), as JSON, newest last: method, url, status, duration, whether a test mock answered it, headers and (include_bodies) bodies. |
| `contract_check` | Check the app's real HTTP responses against an OpenAPI 3.x contract, with the same checker as the `see response ... |
| `contract_export` | Write the app's real HTTP traffic as a Pact v3 contract (one JSON file per provider, the host the app called), with the same code as `probe test --contracts-out DIR`. |
| `device_logs` | Read the recent system log of one named emulator, simulator or Android device: Android runs adb logcat -d, an iOS simulator runs simctl spawn log show. |
| `set_permissions` | Grant, deny or reset a runtime permission of one app on one named emulator or simulator, without a test: Android uses adb shell pm grant and revoke, an iOS simulator uses simctl privacy. |
| `session_open` | Open a held live session to a FlutterProbe agent and keep the connection, so you can run steps one at a time with session_step and look at the result before the next one (like Maestro's MCP). |
| `session_step` | Run ProbeScript on the held session from session_open and return what it printed and whether it passed. |
| `session_close` | Close a held session from session_open and free its agent address. |
| `studio_open_workspace` | Open a folder as the workspace of a running Probe Studio (the one started with PROBE_STUDIO_AUTOMATION=1) and list it. |
| `studio_list_devices` | List the simulators/emulators Studio can connect to (booted/online ones), as Studio's device picker shows them. |
| `studio_connect` | Connect Studio to a device: either a device from studio_list_devices (device_id: sets up the port forward, reads the agent token and opens the live connection), or a phone on the network (host, port, token: the same as the manual entry in Studio's WiFi overlay; needs a profile build of the app made with PROBE_AGENT=true and PROBE_WIFI=true, running in the foreground). |
| `studio_run_file` | Start running a .probe file in Studio, or part of it: the test that contains a line (line), the tests with a tag (tag), or the tests that failed the last time the file ran in Studio (failed_only). |
| `studio_run_script` | Run inline ProbeScript in Studio, through the same path as studio_run_file, and watch it there: Studio shows each step as it runs, and studio_run_state and studio_screenshot read it from here. |
| `studio_cancel` | Cancel the run Studio is executing. |
| `studio_run_state` | The state of the current or last run in Studio: running, the plan (tests and step counts), the step being executed now (line, description), the finished steps with their verdicts and the test results so far. |
| `studio_results` | The test results of the current or last run in Studio (name, passed, error, duration, performance measurements), plus whether the run is still going. |
| `studio_screenshot` | A screenshot of the device Studio is connected to (what Studio shows in its device view). |
| `studio_widget_tree` | The widget tree of the app on the device Studio is connected to, as text (what Studio's inspector shows). |
| `studio_list_dir` | List a folder of the open Studio workspace (or an automation folder): its .probe files and subfolders, as Studio's file tree shows them. |
| `studio_read_file` | Read a .probe file of the open Studio workspace (or an automation folder) through Studio, so a client sees the file as Studio has it. |
| `studio_disconnect` | Disconnect Studio from the device it is connected to and release the port forward. |
| `studio_ui_state` | What Studio shows right now, in one read-only call: the connection (connected or not, which device, platform, agent version) and the state of the current or last run (running, finished, the plan and the results so far). |
<!-- tools-table:end -->

## Structured results and a compact widget tree

`run_script`, `run_tests`, `start_tests` and `test_result` return the CLI's terminal text by default. Pass `format: "json"` to get one JSON document instead, so an agent reads the outcome without parsing terminal output (the run gets `--format json`; a different `--format` in `flags` is refused). `start_tests` takes the same argument; call `test_result` with `format: "json"` on a job started with it to get the structured result in place of the raw output. A run that did not succeed (a failed test, or no report) is flagged `isError`, as the text mode flags a non-zero exit.

```json
{
  "success": false,
  "exit_code": 1,
  "total": 3, "passed": 1, "failed": 1, "skipped": 1,
  "duration_ms": 6000,
  "results": [
    {"name": "sign in", "file": "tests/a.probe", "status": "passed", "duration_ms": 1000},
    {"name": "checkout", "file": "tests/b.probe", "status": "failed", "duration_ms": 5000,
     "error": "step 3: see \"Done\" timed out", "device": "emulator-5554", "attempts": 2, "timed_out": true,
     "source": "lib/checkout.dart:42", "artifacts": ["shots/checkout.png"]},
    {"name": "crash", "file": "tests/d.probe", "status": "failed", "duration_ms": 3000, "error": "tap: connection closed",
     "artifacts": ["crash/crash-1a2b3c4d/exit.txt", "crash/crash-1a2b3c4d/crash.txt", "crash/crash-1a2b3c4d/logcat.txt"],
     "crash": {"kind": "native_crash", "gone": true, "pid": 3682, "summary": "Fatal signal 6 (SIGABRT)", "files": ["crash/crash-1a2b3c4d/crash.txt"]}},
    {"name": "legacy", "file": "tests/c.probe", "status": "skipped", "duration_ms": 0}
  ]
}
```

| Field | Meaning |
|---|---|
| `success` | `true` when the CLI exited 0 and no test failed |
| `exit_code` | The CLI's exit code (`-1` when it could not be started) |
| `total`, `passed`, `failed`, `skipped`, `duration_ms` | Counts and the summed test duration |
| `results[]` | One entry per test: `name`, `file`, `status` (`passed`, `failed`, `skipped`), `duration_ms`; `error`, `device`, `attempts` (only after a re-run), `timed_out`, `source` (the Dart `file:line` a generated test comes from), `artifacts` and `crash` (with `--crash-evidence` in `flags`: why the app of a failed test died, with the crash text and the log of the test among the artifacts) appear only when they apply |
| `warnings` | The warnings the CLI printed during the run, when there are any: a `tests.execution_order` name that matches no file, a `compare screenshot` that found no baseline and created it (nothing was compared), and the like. They are on standard error, so the text mode shows them in its output and the JSON mode returns them here |
| `job_id`, `state`, `duration_s` | Added by `test_result` |

When the run produced no JSON report (the CLI refused to start, or `--output` sent the report to a file) the result is `{"success", "exit_code", "error", "output"}`, with the last 4000 bytes of output. The structured result is smaller than the full `--format json` report (per-test perf data and metadata are left out) but not smaller than the one-line-per-test terminal text of a run where every test passed; its value is that it is machine-readable. Use `get_report` for the complete report.

`start_device` creates a missing device when it is given `device_model`, `device_os`, `device_locale` or `force_create` (strings, like every argument): `{platform: "android", device_model: "pixel_6", device_os: "android-35", device_locale: "de_DE"}` creates the AVD `probe-pixel_6-android-35` when it is missing and starts it in German; `{platform: "ios", device_model: "iPhone-17", name: "probe-checkout", force_create: "true"}` recreates that simulator. See `probe device start` in the CLI reference for the rules.

`get_widget_tree` takes `format: "json"` for `{"widgets":[{"type","key","children"}]}` instead of text (the same as `probe hierarchy --format json`); it combines with `compact`.

`get_widget_tree` returns every widget the framework builds, mostly wrappers with no key, and is large. Pass `compact: "true"` (a string, like every argument) for only the widgets with a key and the controls and text widgets (`Text`, `TextField`, the button classes, `AppBar`, `Scaffold` and similar), one per line as `Type` or `Type key=<key>`, nested by the kept widgets only:

```
Scaffold key=[<'login_screen'>]
  Text
  TextField key=[<'email'>]
  TextField key=[<'password'>]
  ElevatedButton key=[<'sign_in_button'>]
  TextButton key=[<'forgot_password'>]
  AppBar
    Text
```

The agent's text dump has no text values or bounds, so the compact tree has none either.

## `run_tests` flags

The `run_tests` tool has named parameters for common options (`paths`, `include_tags`, `tag`, `exclude_tags`, `test_output_dir`, `device`, `composite_devices`, `web_dir`, `chrome_path`) and a `flags` string for everything else. Key flags an agent should know:

| Flag | What it does |
|---|---|
| `--web-dir DIR` | A Flutter **web** run: serve the profile build in `DIR` on `127.0.0.1` and run the tests in a headless Google Chrome; no device. The `web_dir` parameter is the same, and so is `web.dir` in `probe.yaml`. Chrome is found for you; `--chrome PATH` (the `chrome_path` parameter), `PROBE_CHROME` or `web.chrome_path` name one. Nothing is downloaded. The page is 1280x800 by default (`--window-size WxH`, the `window_size` parameter or `web.window_size`); `take screenshot` and the picture on a failure work in a web run and are taken by the browser (`compare screenshot` and "of <selector>" are not available yet). The report file's `browser` field holds the exact build (the `run_tests` result text does not carry it; `start_tests` takes the same `web_dir`, `chrome_path` and `window_size` parameters). Not combinable with --device, --devices, --parallel, --shard-split, --shard-all, --locale, --locales, a cloud provider, composite devices, --video, --record, --redact-screenshots, --screenshot-source, --port, --agent-port, --driver-port, --host, --token, --app-path, --grant, --no-grant-on-clear, --dial-timeout, --token-timeout, --reconnect-delay, --adb, --flutter, the --relay* flags and --cloud-url, --video-resolution, --video-framerate, --cloud-app, --cloud-device, --cloud-key, --cloud-secret (when given), video recording, and any upload of the report or results. Example: `run_tests` with `{"paths": "tests/web", "web_dir": "build/web"}`. See [Web](/platform/web/) |
| `--timeout 60s` | Per-step timeout (default 30s) |
| `include_tags` / `exclude_tags` (parameters) | Select tests by tag, comma-separated (OR), case and a leading `@` ignored: `include_tags: "smoke"`, `exclude_tags: "wip,slow"` runs the smoke tests that are not tagged wip or slow. `tag` is the older name of `include_tags`. A parameter replaces the matching `defaults.include_tags` / `defaults.exclude_tags` list of `probe.yaml` |
| `--launch-timeout 3m` | Timeout for `restart the app`/`clear app data` specifically (default 120s) — raise this if those steps time out on an app with an expensive cold-launch path (e.g. Firebase App Check init) |
| `-v` | Verbose step output — prints `→ step` before each step and `✓/✗ step (Xs)` after; slow steps (>5s) emit `⏱` progress ticks and a `⚠` warning at 80% of timeout. Recommended when diagnosing failures. |
| `--format json` | Structured JSON results (pipe to `get_report`) |
| `--format junit` | JUnit XML for CI systems; add `--test-suite-name NAME` to put the whole run into one `<testsuite>` of that name |
| `--format html` / `--format html-detailed` | One self-contained HTML page (a failed test's screenshots are inside it); `html-detailed` adds every test's step list and all screenshots. Pass `-o reports/report.html` in `flags` and read the file: the page is large, so give it a file rather than stdout. The `format` argument of the run tools stays `text` or `json` (it selects the shape of the tool's own result); the report formats go through `flags` |
| `--dry-run` | Validate syntax without a device connection |
| `--parallel` | Distribute tests across all connected devices |
| `--shard 1/3` | Run 1/3 of test files (for CI matrix builds) |
| `--shard-split 2` | Split the suite over 2 running devices: each test file goes to one device (6 files = 3 + 3), like Maestro's `--shard-split`. A test reads its device's number with `${PROBE_SHARD_INDEX}` (1..N) and `${PROBE_SHARD_COUNT}` |
| `--shard-all 2` | Run the whole suite on each of 2 running devices, like Maestro's `--shard-all`; each result carries a `shard` number. Name the devices with `--devices a,b` in `flags` (or `a,b` as the `device` argument), otherwise the first N connected ones are used; fewer running than N is an error. Not combinable with `--shard N/M` |
| `-e NAME=VALUE` | Set `${NAME}` for the steps of the run, repeatable (`flags: "-e USER=ana -e API=http://localhost:8080"`; a value holds no spaces, because `flags` is split on spaces). It wins over the shell's environment and the `environment:` block of probe.yaml. A step may say `${NAME:-default}`. Works in `run_script` too. `${PROBE_DEVICE_ID}` and `${PROBE_SHARD_INDEX}` are built in |
| `--shard-root <dir>` | Directory the shard keys are taken from. Give the same one in every shard job (see the [CI/CD guide](/ci-cd/github-actions/)) |
| `--host <ip> --token <t>` | WiFi mode for physical devices |
| `--agent-port 48700` | Agent port (alias of `--port`); pair with the app's `--dart-define=PROBE_PORT=48700`. Usually not needed: with two devices running, an iOS simulator is dialed on the port its own agent reports and an Android device on the first free host port from 48686. The tools that talk to the agent (`get_widget_tree`, `take_screenshot`, `run_script`, `run_tests`, `start_tests`) take the same value as the `port` argument. A failed dial names the process holding the port. On an iOS simulator, on a single-device run, a port the app was not built with is an error that names both ports. |
| `--grant notifications,camera` | Pre-grant OS permissions before the first test (Android `pm grant`, iOS simulator `simctl privacy`; iOS notifications: a watcher taps Allow when the alert appears) |
| `--redact-screenshots` | The `take screenshot` step saves its picture with the `ai.redact` regions of `probe.yaml` blacked out (`flags: ["--redact-screenshots"]`): the Flutter surface only, `--screenshot-source device` is refused when there are rules, and a rule that cannot be applied fails the step and saves no picture. Without rules it changes nothing. The `take_screenshot` tool sets it itself when `ai.redact` rules are in `probe.yaml` (or it cannot be read), and not otherwise, so with no rules any `probe` binary takes the picture. |
| `--screenshot-source auto\|device\|app` | What screenshots show (`flags: ["--screenshot-source", "device"]`): `auto` (default) is the device's whole screen on a local simulator or emulator, so the keyboard and system dialogs are in the picture, and the Flutter surface elsewhere; `device` asks for the device's whole screen wherever a tool can take it; `app` is the Flutter surface only. A `compare screenshot` baseline keeps the kind it was recorded from (a baseline with no `.meta.json` is the surface); asking for the other kind fails and says to delete the baseline. With `format: "json"` each result has a `frames` list that says where each picture came from. |
| `--close-keyboard-before-action` | Close the on-screen keyboard first when the target of a tap, long press, double tap or type-into lies under it (`flags: ["--close-keyboard-before-action"]`). Without it such a step fails with `is under the on-screen keyboard` and the hint to add `close keyboard` |
| `--disable-animations` | Set a tiny `timeDilation` (0.001) so animations end within a frame |
| `-y`, `--yes` | Refused over MCP. `--yes` is the person's consent to a destructive step such as `clear app data`, so a `-y` in any argument (`flags`, `paths`, `tag`, `device`, `composite_devices`) is refused. Run such a test from a terminal with `probe test --yes`. A short flag group that contains a `y`, such as `-vy`, is refused too, since it can carry `-y`. |
| `--video` | Record device screen during the run |
| `--smooth` | A run you can watch: visible tap press, text typed a few characters at a time, animated scrolls (slower; also `defaults.smooth`) |
| `--contracts-out DIR` | Write a Pact v3 contract per provider (a JSON file each) into `DIR` from the app's real, non-mocked HTTP exchanges in the tests that passed. Credentials are redacted; response values are synthetic examples checked by type, exact only where a test compared them with `json "path" equals`. Hand the files to the `pact-broker` CLI or a provider verifier |
| `test_output_dir` (parameter) | The folder the run's artifacts go to (`--test-output-dir`): `test_output_dir: "build/probe-results"`. It overrides `reports_folder` of `probe.yaml`. The pictures (`take screenshot`, the picture of a failed test) are saved in `<dir>/screenshots`, and on a phone run the copies the report links to are there too; without it they are saved in `reports/screenshots`, and a phone run also copies them into `reports_folder/screenshots` (or next to the `-o` file). Which files run, and their order, is `tests.include` / `tests.execution_order` in `probe.yaml` |
| `--record` | Write a step-by-step recording of each test attempt under `reports_folder/recordings/`: steps, screenshots, widget trees, the app's Dart HTTP calls (credentials redacted) and an offline viewer. Local only; never uploaded. `--record-dir DIR` changes the folder |
| `--stream` | Emit one ndjson line per test as it completes (requires `--format json`) |
| `--analyze` | Optional, opt in: after each test that passes, the vision model of the `ai:` block reviews its final screen for spelling, layout and UI defects and an HTML report is written (`reports/analysis.html`, or `--analyze-report FILE`; read the file, it is not returned as text). `--analyze-steps` also reviews the screen after every step (at most 20 screens per test). Needs `ai:` in `probe.yaml` (`provider: local` keeps screenshots on the machine); `ai.redact` regions are blacked out before sending. Advisory: never changes results or the exit code |
| `--ai-heal` | Optional, advisory: with an `ai:` block in `probe.yaml`, add a `selector_proposal` to each selector step that ran into its timeout in the JSON report. Not applied and not verified; the step stays failed and results do not change |

For example, an agent that wants the contract the app relies on runs the suite and then reads the files:

```json
{ "tool": "run_tests", "arguments": { "paths": "tests/", "flags": "--contracts-out reports/pacts" } }
```

The text result ends with `pact (v3.0.0) written: reports/pacts/<consumer>-<provider>.json (N interaction(s), provider <host>)`; the agent reads the files from that folder.

> **Tip for agents:** pass `-v` in `flags` when a test is failing and you need to understand which step is slow or stuck. The `⏱` progress ticks and `⚠` timeout warnings appear in `run_tests` output and tell you exactly where time is being spent before the failure.

Clearing app data (the `clear app data` step) in a parallel or composite run (`--parallel`, `composite_devices`, several devices) is refused on every device unless that device is one the person has allowed to be wiped without a question in their own settings (`probe prefs`). Over MCP there is no way to give that consent. The refused step fails with the hint to pass `--yes`.

## Composite (multi-device) tests

`write_test` supports the full `composite test` syntax for coordinating multiple devices:

```
composite test "alice sends bob a message"
  devices
    A: iPhone 15 Simulator
    B: Pixel 9 Emulator

  A:
    tap "New Message"
    type "Hello Bob" in "compose"
    tap "Send"

  sync "message sent"

  B:
    wait until "Hello Bob" appears
    see "Hello Bob"
```

Pass device connections to `run_tests` via `composite_devices` (space-separated `ALIAS=SPEC` pairs):

- WiFi: `"A=192.168.1.10:48686/token"` 
- iOS simulator: `"B=A1B2C3D4-E5F6-..."`
- Android: `"C=emulator-5554"`

Or configure them in `probe.yaml` under `composite.devices`.

## Annotation-driven tests (`flutter_probe_annotation` + `flutter_probe_gen`)

When the user's Flutter project uses the new annotation packages
(`flutter_probe_annotation` for the DSL and `flutter_probe_gen` for the
build_runner generator), `.probe` test files appear under
`tests/generated/` after `dart run build_runner build`. The MCP `run_tests`
tool runs them like any other `.probe` file — pass `tests/` as the `paths`
argument.

For agents authoring tests in this style:
- `write_test` **refuses** any path inside `tests/generated/` (spelled however: `./`, `..`, upper case or through a symlink), because the next build overwrites the file. Edit the **annotated Dart source** (the screen class with `@ProbeSuite`) with your editor tools instead.
- `list_annotated_tests` shows which Dart file writes which generated file and whether the generated file is `missing`, `stale` or `current`.
- `generate_annotated_tests` runs the build (`dart run build_runner build`) and parse-checks the result, so you do not wait for the user to run it (`delete_conflicting_outputs: "true"` adds `--delete-conflicting-outputs`; use it only when the build reports a conflict, because it overwrites a file in `tests/generated/` that the build did not write). Then call `run_tests` as usual; the generated `.probe` files are picked up automatically.
- `read_test` works on either hand-written or generated files.

```json
{ "name": "list_annotated_tests", "arguments": { "project": "." } }
{ "name": "generate_annotated_tests", "arguments": { "project": "." } }
{ "name": "write_test", "arguments": { "path": "tests/generated/login.probe", "content": "..." } }
```

The first answers `{"generator_ready": true, "count": 1, "files": [{"source": "lib/screens/login.dart", "generated": "tests/generated/screens/login.probe", "state": "stale", ...}]}`; the second `{"ok": true, "command": "dart run build_runner build", "generated": [{"path": "tests/generated/screens/login.probe", "parses": true}], ...}`; the third is refused with a message that names `generate_annotated_tests`.

Limits: `list_annotated_tests` reads the annotation text, not the resolved annotations, so it can count one the build rejects (the build reports it). `generate_annotated_tests` runs the project's own build code on this machine, as the same command does in a terminal. The refusal covers `write_test`; `generate_test`, `migrate_maestro` and `record` take an output path of their own and do not check it for `tests/generated/`.

## Requirements

- Flutter app running with `--dart-define=PROBE_AGENT=true` (for live tools like `get_widget_tree`, `take_screenshot`, `run_tests`)
- An MCP-compatible client (Claude Desktop, Cursor, etc.)
- On macOS, the `probe-mcp` binary from 0.36.0 on needs macOS 13 (Ventura) or later; macOS 12 users stay on 0.35.0, the last release for it; the 0.35.0 command-line binaries already needed macOS 12
- For Option 2 below: the `probe-mcp` binary v0.9.0+ and the `probe` CLI installed (`probe-mcp` looks for `probe` next to itself, then in `PATH`; `brew install` puts both on `PATH`)

## Install — Option 1: one-click Claude Desktop Extension (recommended)

As of v0.9.4, every release includes a `.mcpb` Claude Desktop Extension that bundles the `probe-mcp` binary. Installation is one click — no `brew`, no JSON config, no `PATH` setup. The bundle carries both `probe-mcp` and the `probe` CLI it runs (they sit side by side, and `probe-mcp` looks there before `PATH`), so most tools work on a clean machine. Device tools still need the platform tools they always need (`adb`, Xcode command line tools).

1. Open the [latest GitHub release](https://github.com/AlphaWaveSystems/flutter-probe/releases/latest) and download the bundle for your platform:
   - `flutter-probe-darwin-arm64.mcpb` — Apple Silicon Macs
   - `flutter-probe-darwin-amd64.mcpb` — Intel Macs
   - `flutter-probe-linux-amd64.mcpb` — Linux x86_64
   - `flutter-probe-win32-amd64.mcpb` — Windows x86_64
2. In Claude Desktop, open **Settings → Extensions** and click **Install Extension**.
3. Pick the downloaded `.mcpb` file. When prompted, select your **Flutter project directory** (the folder containing `probe.yaml` and `tests/`).
4. Done — all 56 tools are immediately available in any new Claude conversation.

Auto-updates and lifecycle are handled by Claude Desktop. To update, just install a newer `.mcpb` over the older one.

## Install — Option 2: manual MCP server config

Use this path for Claude Code, Codex, Gemini CLI, Copilot, Cursor, Windsurf, JetBrains, or any MCP-compatible client other than Claude Desktop, or if you prefer to keep the binary on `$PATH`. The [per-client table](#install-per-client) lists the official page for each.

Verify the binary is accessible:

```bash
which probe-mcp   # should print /opt/homebrew/bin/probe-mcp or similar
```

### Claude Desktop (manual config)

Edit `~/Library/Application Support/Claude/claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe",
      "args": ["mcp"]
    }
  }
}
```

`"command": "probe-mcp"` (no `args`) works the same.

If `probe-mcp` is not in your shell `PATH` (common when Claude Desktop doesn't inherit your shell environment), use the absolute path:

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "/opt/homebrew/bin/probe-mcp"
    }
  }
}
```

Find the absolute path with `which probe-mcp`.

### Windows

Edit `%APPDATA%\Claude\claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe-mcp.exe"
    }
  }
}
```

After editing the config, **restart Claude Desktop**. The flutter-probe tools appear in the tool picker (hammer icon) in any new conversation.

### Cursor

In Cursor, open **Settings → MCP** (or edit `.cursor/mcp.json` at the repo root):

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe-mcp"
    }
  }
}
```

Restart Cursor after saving.

### Install per client

Every client starts `probe-mcp` itself over stdio. The server must run in your Flutter project (the folder with `probe.yaml` and `tests/`): where a client lets you set an environment variable or a working directory, the snippets below set `PROBE_PROJECT_DIR` or `cwd` to `/path/to/my-flutter-app`; replace it with your own path. Each row names the official page the snippet was checked against.

| Client | Add it with | Official page |
|---|---|---|
| Claude Code | `claude mcp add`, or `.mcp.json` | [MCP in Claude Code](https://code.claude.com/docs/en/mcp) |
| Codex (CLI and IDE) | `codex mcp add`, or `~/.codex/config.toml` | [Codex MCP](https://developers.openai.com/codex/mcp) |
| Gemini CLI | `gemini mcp add`, or `settings.json` | [Gemini CLI MCP servers](https://geminicli.com/docs/tools/mcp-server/) |
| GitHub Copilot (VS Code, JetBrains) | `mcp.json` | [Extend Copilot Chat with MCP](https://docs.github.com/en/copilot/how-tos/provide-context/use-mcp/extend-copilot-chat-with-mcp) |
| Cursor | `.cursor/mcp.json` | [Cursor MCP](https://cursor.com/docs/mcp) |
| Windsurf | `mcp_config.json` | [Windsurf Cascade MCP](https://docs.windsurf.com/plugins/cascade/mcp) |
| JetBrains AI Assistant | Settings, then paste JSON | [JetBrains AI Assistant MCP](https://www.jetbrains.com/help/ai-assistant/mcp.html) |

Claude Desktop is covered above. The Cursor snippet is the one above.

#### Claude Code

```bash
claude mcp add --transport stdio --env PROBE_PROJECT_DIR=/path/to/my-flutter-app flutter-probe -- probe-mcp
```

The `--` separates Claude Code's own options from the command. The default scope is `local`; add `--scope project` to write the server to `.mcp.json` for your team, or `--scope user` for all your projects. In `.mcp.json` the same server is:

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe-mcp",
      "env": { "PROBE_PROJECT_DIR": "/path/to/my-flutter-app" }
    }
  }
}
```

#### Codex

```bash
codex mcp add flutter-probe --env PROBE_PROJECT_DIR=/path/to/my-flutter-app -- probe-mcp
```

This writes a table to `~/.codex/config.toml` (a trusted project can use `.codex/config.toml`). You can write it yourself:

```toml
[mcp_servers.flutter-probe]
command = "probe-mcp"
cwd = "/path/to/my-flutter-app"
```

#### Gemini CLI

```bash
gemini mcp add -e PROBE_PROJECT_DIR=/path/to/my-flutter-app flutter-probe probe-mcp
```

The default scope is `project` (`.gemini/settings.json`); `--scope user` writes `~/.gemini/settings.json`. The same entry by hand:

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe-mcp",
      "cwd": "/path/to/my-flutter-app"
    }
  }
}
```

#### GitHub Copilot (VS Code and JetBrains)

In VS Code, add this to `.vscode/mcp.json` in your workspace, then click **Start** above the server and pick **Agent** in Copilot Chat. In a JetBrains IDE, open Copilot's Agent mode, click the tools icon, choose **Configure your MCP server** and add the same entry to the `mcp.json` it opens.

```json
{
  "servers": {
    "flutter-probe": {
      "command": "probe-mcp",
      "env": { "PROBE_PROJECT_DIR": "/path/to/my-flutter-app" }
    }
  }
}
```

On Copilot Business and Enterprise, an administrator must enable the "MCP servers in Copilot" policy. For HTTP in VS Code see [VS Code](#vs-code) below.

#### Windsurf

Open the config with Cascade's **Open MCP config file** action. On macOS and Linux Windsurf's page names `~/.config/devin/mcp_config.json` for that action (`%AppData%/devin/mcp_config.json` on Windows), and `~/.codeium/windsurf/mcp_config.json` for the editor's own discovery; the file format is the same.

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe-mcp",
      "env": { "PROBE_PROJECT_DIR": "/path/to/my-flutter-app" }
    }
  }
}
```

#### JetBrains AI Assistant

Go to **Settings | Tools | AI Assistant | Model Context Protocol (MCP)**, click **Add**, paste the JSON, then click **OK** and **Apply**. The page documents a **Working directory** field for a stdio server instead of `env`: set it to your Flutter project.

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe-mcp"
    }
  }
}
```

If you already configured Claude Desktop, **Import from Claude** in the same dialog adds its servers.

## HTTP transport

By default `probe-mcp` talks over stdio: the client starts it and owns it. For a client that connects to a running server instead, such as an agent inside VS Code, `probe-mcp` can also serve the same tools over HTTP on your own machine. It is off unless you start it this way:

```bash
cd /path/to/my-flutter-app
probe-mcp --http 127.0.0.1:7391
```

```
probe-mcp: MCP over HTTP at http://127.0.0.1:7391/mcp
probe-mcp: bearer token written to /Users/you/Library/Application Support/flutter-probe-mcp/http-token-127.0.0.1-7391 (a new one on every start)
```

Pick any free port; `127.0.0.1:0` lets the system choose one and prints it. The server works in the directory you start it in (or in `PROBE_PROJECT_DIR`), so start it in your Flutter project. Stop it with Ctrl+C.

The tools and their results are the same as over stdio. The endpoint follows the MCP "Streamable HTTP" transport in its simplest form: one `POST` per JSON-RPC message, one JSON answer. It does not open event streams, so `GET` answers `405`. A long run is best started with `start_tests` and followed with `test_status`.

### The token

Every request must carry `Authorization: Bearer <token>`. A request without the right token gets `401` and an empty body.

- **Default: a new token on every start.** It is 256 random bits, written to `http-token-<address>-<port>` (for example `http-token-127.0.0.1-7391` for a server on 127.0.0.1:7391; `::1` is written `__1`, and an IPv6 zone is part of it, in hexadecimal after `-z`, or hashed after `-h` when it is longer than 32 characters) in `flutter-probe-mcp` under your user config directory (`~/Library/Application Support` on macOS, `~/.config` on Linux, `%AppData%` on Windows). The file is readable only by you (mode `0600` in a `0700` directory) and is removed when the server stops. The path is printed on start; the token itself is never printed or logged. A token that leaked stops working as soon as the server stops.
- **A token that stays the same:** set `PROBE_MCP_HTTP_TOKEN` to your own value, for example from `openssl rand -base64 32`. It must be at least 43 characters long and use at least 16 different characters; a shorter or more repetitive value is refused. Then no file is written. Keep it out of files you share. `probe-mcp` removes the variable from its own environment at start, so the commands it runs do not inherit it, but the value stays visible in the process's initial environment to programs running as the same user. On a shared machine, do not reuse a stable token after the server has stopped: another program could listen on the same port and receive it.

`probe-mcp` refuses to start if the token directory or an existing token file is a symlink or can be read by other users. Remove the file, or run `chmod 700` on the directory, and start again. On Windows these file-mode checks are skipped: the file is protected by the access rules of your user profile folder, not by a mode.

Every address and port has its own token file, so you can run several HTTP servers: a second one on another port, or on another address with the same port (`127.0.0.1` and `::1` can both be bound), does not touch the first one's token file, and each removes only its own when it stops. A second one on the same address and port cannot start. A token file left by a server that did not stop cleanly is replaced when a server starts on that address and port again (it says so on start).

```bash
TOKEN=$(cat "$HOME/Library/Application Support/flutter-probe-mcp/http-token-127.0.0.1-7391")
curl -s http://127.0.0.1:7391/mcp \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}'
```

### VS Code

Add the server to `.vscode/mcp.json` in your workspace. The `inputs` entry makes VS Code ask for the token and keep it out of the file:

```json
{
  "inputs": [
    {
      "type": "promptString",
      "id": "probe-mcp-token",
      "description": "probe-mcp HTTP token",
      "password": true
    }
  ],
  "servers": {
    "flutter-probe": {
      "type": "http",
      "url": "http://127.0.0.1:7391/mcp",
      "headers": {
        "Authorization": "Bearer ${input:probe-mcp-token}"
      }
    }
  }
}
```

VS Code stores the value you enter, so with the default token you enter it again after each restart of `probe-mcp`. To avoid that, start the server with your own `PROBE_MCP_HTTP_TOKEN`. Keep the `127.0.0.1` literal in the URL, not `localhost`: a name can be made to resolve to another address, the literal cannot. VS Code has more than one MCP configuration format; see its [MCP configuration reference](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration) for the one your version uses. The `type`, `url` and `headers` fields are the same in each.

### Other clients over HTTP

Start the server with a token you choose, and give the client the same value through its environment, so no token is written into a config file. Set `PROBE_MCP_HTTP_TOKEN` in the shell that starts `probe-mcp` and in the one that starts the client:

```bash
export PROBE_MCP_HTTP_TOKEN=$(openssl rand -base64 32)
probe-mcp --http 127.0.0.1:7391
```

Claude Code (`.mcp.json`; the page documents `${VAR}` in `headers`):

```json
{
  "mcpServers": {
    "flutter-probe": {
      "type": "http",
      "url": "http://127.0.0.1:7391/mcp",
      "headers": { "Authorization": "Bearer ${PROBE_MCP_HTTP_TOKEN}" }
    }
  }
}
```

Codex (`~/.codex/config.toml`; `bearer_token_env_var` names the variable that holds the token):

```toml
[mcp_servers.flutter-probe]
url = "http://127.0.0.1:7391/mcp"
bearer_token_env_var = "PROBE_MCP_HTTP_TOKEN"
```

Cursor (`.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "flutter-probe": {
      "url": "http://127.0.0.1:7391/mcp",
      "headers": { "Authorization": "Bearer ${env:PROBE_MCP_HTTP_TOKEN}" }
    }
  }
}
```

Windsurf (`mcp_config.json`; a remote server uses `serverUrl`):

```json
{
  "mcpServers": {
    "flutter-probe": {
      "serverUrl": "http://127.0.0.1:7391/mcp",
      "headers": { "Authorization": "Bearer ${env:PROBE_MCP_HTTP_TOKEN}" }
    }
  }
}
```

Not shown, because the client's page does not document what is needed: Gemini CLI does not say that it expands environment variables in `headers`, and the JetBrains AI Assistant page shows a remote `url` with no `headers`. Use stdio there.

### Security model

What the server does, in plain words:

- **It listens only on your own machine.** The address must be a loopback one: `127.0.0.1`, `localhost` (which means `127.0.0.1` here), or `[::1]` for IPv6. It listens on exactly the address you give, not on both.
- **Every request needs the token.** The comparison takes the same time whatever the wrong token looks like, and a missing token and a wrong one get the same answer. A request without the token is answered before its body is read, and the connection is closed.
- **Web pages cannot use it.** A browser adds an `Origin` header, a `Sec-Fetch-Site` header, or both to requests a page makes. A request with an `Origin` header, or with a `Sec-Fetch-Site` value other than `none`, is refused (`403`), and the server sends no CORS headers. `none` means no page made the request (an address typed by hand, some command-line clients); such a request still needs the token. The `Host` header must name the address the server listens on, which stops a web page that points its own domain name at `127.0.0.1` (DNS rebinding).
- **Only the expected kind of request is read.** `POST` to `/mcp` with `Content-Type: application/json`, up to 4 MiB; at most 8 requests at a time; time limits on reading and writing.

What it does not do:

- **No TLS.** Traffic on the loopback interface does not leave your machine, so the server does not encrypt it.
- **No protection from other programs running as you.** Anything that runs under your user account can read the token file, as it can read your other files.
- **No per-tool permissions.** A client with the token can call every tool, including the ones that write test files and run commands on your devices. This is the same as over stdio.

### Listening on another address

`probe-mcp` refuses any address that is not loopback. The switch `--dangerously-allow-non-loopback` turns that refusal off:

```bash
probe-mcp --http 192.168.1.20:7391 --dangerously-allow-non-loopback
```

**Do not use this on a network you do not fully control.** The token and everything the tools return then cross the network unencrypted, and anyone who captures the token can run tests, write files in your project and drive your devices. If you need remote access, keep the server on loopback and reach it through an SSH tunnel or a proxy that adds TLS.

## Protocol behaviour

- **Errors.** A tool that fails while it works (the CLI exits non-zero, no device, a file cannot be read) returns a result with `isError: true` and the message in `content`. A JSON-RPC error is used only for protocol faults: `-32700` (not JSON), `-32601` (unknown method) and `-32602` (unreadable params, unknown tool, or a missing or invalid argument).
- **stdout.** Only JSON-RPC lines go to stdout. A test runs every tool in `tools/list` with no device and checks it.
- **Cancellation.** Send `notifications/cancelled` with the `requestId` of an in-flight `tools/call`: the call stops (the CLI it started is killed) and the server sends no response for it. Over HTTP the call returns an `isError` result. Background runs are stopped with `cancel_tests`, not with a cancellation notification.
- **Concurrency.** Calls run concurrently, so responses can arrive out of order; match them by `id`.
- **Progress.** Progress notifications are not sent; poll `test_status` for a background run.

## Working directory

The MCP server inherits the working directory from the client. For tools like `run_tests`, `list_files`, and `get_report` to find your test files, the working directory must be your Flutter project root (the folder containing `probe.yaml` and `tests/`).

Claude Desktop launches the server with its own working directory, which may not be your project. Set it explicitly:

```json
{
  "mcpServers": {
    "flutter-probe": {
      "command": "probe-mcp",
      "cwd": "/Users/you/dev/my-flutter-app"
    }
  }
}
```

## Verifying the connection

Test the server manually in your terminal:

```bash
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' | probe-mcp
```

Expected response:

```json
{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"tools":{}},"instructions":"FlutterProbe drives and tests Flutter apps ... (the how-to-start text)","protocolVersion":"2024-11-05","serverInfo":{"name":"probe-mcp","version":"0.9.8"}}}
```

List all available tools:

```bash
echo '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' | probe-mcp
```

## How each tool is verified

Every MCP tool is called through the JSON-RPC entry point (`tools/call`) by an automated test that needs no device: once with valid arguments, and again with arguments of the wrong shape (missing, `null`, an array, a number, a very long or a hostile value). Each tool answers a well-formed result or a `-32602` error and never panics. The test puts nothing but a stand-in `probe` script on the `PATH`, so it cannot reach `adb`, `xcrun`, an emulator or a simulator.

What that proves depends on the tool. Some run their own logic on files in a temp folder. Most of the others run against a stand-in for what they wrap (the `probe` CLI, the agent, Probe Studio, the device manager), which checks the argument building and the shape of the answer, not the real peer. A few are only checked as far as their arguments and error path, because the host tool they need is absent from the test.

**A run of the tools that need a device, on a fixture app on a named emulator and simulator, is not done yet.** The list of each tool with its class, and which ones need a device, is [`docs/compat/MCP-TOOLS.md`](https://github.com/AlphaWaveSystems/flutter-probe/blob/main/docs/compat/MCP-TOOLS.md). It is generated from the server's tool list, and the build fails when a tool is added without a row.

## Example AI sessions

### Single-device test authoring

> "Look at the widget tree and write a test that verifies the login flow works."

0. `cheat_sheet` — the ProbeScript step forms, once (`section: "Assertions"` for one part)
1. `get_widget_tree` — inspect the running app's UI
2. `take_screenshot` — see what is on screen
3. `write_test` — create `tests/login.probe` (content validated before writing)
4. `run_tests` — execute it
5. `get_report` — verify all steps passed

### Device bring-up from chat

> "Boot an iOS simulator and run the smoke tests on it."

1. `list_simulators` — discover available UDIDs
2. `start_device` with `{platform: "ios", udid: "<chosen>"}`
3. `list_devices` — confirm it came online
4. `run_tests` with `{tag: "smoke", device: "<udid>"}`

### Dark mode check in a test

> "Check that the settings screen still reads in dark mode on the Android emulator."

1. `list_devices` — find the emulator's serial
2. `write_test` — a test that sets the device to dark mode, checks the screen, and sets it back at the end (the step changes the device this run targets):

   ```
   test "settings in dark mode"
     set appearance dark
     open the app
     tap "Settings"
     see "Dark theme"
     set appearance light
   ```

3. `run_tests` with `{device: "<serial>"}` — `auto` is Android only, and an iOS simulator takes `light` or `dark`

To change the mode once without a test, use `set_device_setting` with `setting: "appearance"`. To check the mode a device is in, write `see appearance dark` (or `light`) in the test. `see dark mode` and `see light mode` are accepted as the same assertion, and `set dark mode on|off` and `set orientation landscape` as the Maestro spellings of `set appearance` and `rotate`.

### Text size in a test

> "Check that the checkout screen still fits at a large font on the Android emulator."

1. `list_devices` — find the emulator's serial
2. `write_test` — a test that sets the font scale, checks the screen, and sets it back (the size stays on the device until a step changes it):

   ```
   test "checkout at a large font"
     set font scale 1.5
     open the app
     tap "Checkout"
     see "Place order"
     set font scale 1.0
   ```

3. `run_tests` with `{device: "<serial>"}` — Android takes a factor from 0.5 to 3.0; an iOS simulator takes a content size category such as `accessibility-large` (`set font scale accessibility-large`), and a value of the other kind fails the step with a message

To change the size once without a test, use `set_device_setting` with `setting: "font_scale"`.

### Offline check in a test

> "Check that the app shows its offline message when the emulator has no network."

1. `list_devices` — find the emulator's serial
2. `write_test` — a test that turns airplane mode on, checks the offline message, and turns it off again (nothing turns it off by itself, so the test does it):

   ```
   test "offline message"
     set airplane mode on
     open the app
     see "You are offline"
     set airplane mode off
   ```

3. `run_tests` with `{device: "<serial>"}` — the step runs on an Android emulator only (serial `emulator-NNNN`); an iOS simulator, a physical device or a network device fails the step with a message

If a run ends before `set airplane mode off`, the emulator stays offline until it is turned back on from the harness.

`toggle airplane mode` and `toggle appearance` flip the state instead of setting it, so a test can be written without knowing the state it starts in. To keep a clip of part of a
run, `write_test` can use `start recording "offline"` and `stop recording`; the file lands in the run's video folder and is listed with the test's artifacts:

```
test "offline message, recorded"
  start recording "offline"
  toggle airplane mode
  see "You are offline"
  toggle airplane mode
  stop recording
```

### Composite (multi-device) test authoring

> "Write a test that verifies push notifications are delivered between two simulators."

1. `list_simulators` — discover two available iOS simulators
2. `start_device` for each if needed
3. `get_widget_tree` on both devices (using the `device` argument) to understand the UI
4. `write_test` — create a `composite test` block with device aliases and `sync` barriers
5. `run_tests` with `composite_devices: "A=<udid1> B=<udid2>"`
6. `get_report` — inspect per-device pass/fail results
7. `generate_report` — produce a shareable HTML report

### Record then refine

> "Record my interactions for 30 seconds and turn them into a reusable test."

1. `record` with `{timeout: "30s", output: "tests/recorded.probe"}` — returns the generated file
2. `lint` on the recorded file to check for issues
3. `write_test` to clean up and refine the generated steps
4. `run_tests` to verify the refined test passes

### AI-powered visual assertion

> "Add a check that the checkout screen's total looks visually correct — it's hard to pin down with a plain selector."

1. Confirm `probe.yaml` has an `ai:` block configured — `provider: openai`/`anthropic` with `api_key: ${...}`, or `provider: local` with `endpoint`/`model` pointing at a local server like Ollama if nothing should leave the device/host at all — `write_test` will reject `with ai` steps at parse time if it's missing, so check this first rather than writing a test that can never pass
2. `get_widget_tree` — understand the surrounding flow so the assertion is placed at the right step
3. `write_test` — add `see "checkout total, tax, and shipping are all visible and add up correctly" with ai` to the relevant test
4. `run_tests` — execute it; a failing AI assertion reports the model's reasoning, not just pass/fail
5. `get_report` — the (possibly redacted, per `ai.redact` in probe.yaml) screenshot sent to the provider is attached as an artifact for that step

For a generic "does this screen look right" smoke check instead of a specific claim, use `assert no visual defects with ai` — same `ai:` config requirement, but no assertion text to write; it flags cut-off, overlapping, or mis-centered elements on its own. Unlike `see ... with ai`, there's no non-AI form of this command.

To pull a specific piece of text off the screen into a variable — an OTP code, a dynamically-generated ID — for use in a later step, use `read "<query>" with ai into <var>`, e.g. `read "the 6-digit OTP code" with ai into otp` followed by `type "<otp>" into the "Code" field`. Same `ai:` requirement and mandatory `with ai` as `assert no visual defects`; fails with a clear error rather than storing an empty value if the requested text isn't visible.

### GPS route simulation

> "Write a test that simulates the delivery courier walking from the restaurant to the drop-off point and checks the ETA updates."

1. `get_widget_tree` — find the ETA/map widgets to assert against
2. `write_test` — add a `travel to` block with the restaurant and drop-off waypoints and an `over N seconds` duration, e.g.:
   ```
   travel to
     37.7749, -122.4194
     37.7849, -122.4094
   over 15 seconds
   see "Arriving in"
   ```
3. `run_tests` — execute it; the device's simulated GPS location moves through the waypoints in order as the test runs
4. `get_report` — confirm the ETA assertion passed

`travel to` is emulator/simulator only (same limitation as the single-point `set location`) — it skips with a warning on physical devices.

### Watching an agent run steps in Studio

With Studio started (`PROBE_STUDIO_AUTOMATION=1`) and a workspace open, an agent drives a device while you watch the steps appear in Studio:

```
You: Open my project in Studio, connect to the Pixel 8 emulator and log in as the test user. I want to watch.
Claude: [studio_open_workspace] path: /Users/me/app
        [studio_list_devices] -> emulator-5554
        [studio_connect] device_id: emulator-5554
        [studio_run_script] script: tap on "Login"
                                    type "ana@example.com" into "Email"
                                    tap on "Continue"
        [studio_run_state] -> running, current step: line 3, tap on "Continue"
        [studio_screenshot] -> the password screen
        [studio_run_script] script: type "secret" into "Password"
                                    tap on "Sign in"
                                    see "Welcome"
        [studio_results] -> 1 test passed
```

Each script is checked with the strict parser first and runs as a normal Studio run (the same events, so the steps show in the window as they run); a script the parser refuses is reported and nothing runs. For one step at a time with no Studio, use `session_open` and `session_step`.

### Checking the app's traffic against its contract

> "Did the checkout calls of that run match our OpenAPI file? If they do, write a Pact file for the provider team."

1. `run_tests` with `flags: "--record"` — the run writes a recording per test attempt under `reports/recordings/` (or open a held session with `session_open` and take the steps with `session_step`; the live log is read with `session_id` instead)
2. `http_log` with `recording: "reports/recordings"`, `filter: "/api/orders"`, `status: "4xx"` — the failing calls first, redacted, with their sizes; add `include_bodies: "true"` to read a body
3. `contract_check` with `recording: "reports/recordings"`, `spec: "api/openapi.yaml"` — `{"ok": false, "checked": 12, "matched": 11, "mismatched": 1, ...}` and the mismatch: `GET /api/orders/{id}`, `api/openapi.yaml`, `$.items[0].total: expected number, got string "9.50"`
4. Fix the mock or the app, run again, `contract_check` until `ok` is true
5. `contract_export` with `recording: "reports/recordings"`, `dir: "reports/pacts"` — `{"written": [{"path": "reports/pacts/Shop-api.example.com.json", "provider": "api.example.com", "interactions": 11}], ...}`; hand the file to the `pact-broker` CLI or a provider verifier

### Reaching rows below the fold

> "Write a test that opens Settings and checks the 'Rate' row, which is far down the list."

1. `get_widget_tree` — confirm the row isn't built yet (lists build rows lazily)
2. `write_test` — use `scroll down until` instead of counting `scroll down` steps, and `wait for idle` after dismissing a dialog instead of a fixed sleep:
   ```
   tap #nav_tab_settings
   scroll down until "Rate this app" appears
   see "Rate this app"
   tap #close_button
   wait for idle
   tap #nav_tab_today
   ```
3. `run_tests` with `flags: "--grant notifications"` — pre-grants the OS permission so no system prompt interrupts the flow (Android `pm grant`, iOS simulator `simctl privacy`; iOS notifications are answered by tapping Allow on the system alert)
4. If a step fails, the error carries `line N`, the step, and the visible texts/keys at that moment — read those instead of guessing

`scroll down` reveals later content; `scroll up` goes back toward the top.

### Migrating a Maestro flow

The full guide to the command map, ids, agent setup and CI is [Switching from Maestro](/comparisons/switching-from-maestro/).

> "Convert this Maestro flow and tell me what is left to fix."

1. `migrate_maestro` (pass `strict: "true"` to make the call an error when any step was lost or approximated; the result always reports `todo_steps` and `warning_steps`, and names every option key ProbeScript has no form for in a warning) with `yaml` set to the flow (or `source` plus `dry_run: "true"` for a folder) returns the ProbeScript and a verdict per file (`converted`, `converted_with_todos`, `failed`) with its `todo_lines` and warnings. A plain `launchApp` becomes `restart the app` (Maestro stops a running app first) and `retry` with `maxRetries: N` becomes `retry N+1 times` (Maestro counts the repeats after the first run). Every `launchApp` option converts or is flagged: `arguments` become `open the app with "..."` (once per platform in `if platform is ios` / `otherwise`), `clearState`, `clearKeychain`, `permissions` and `appId` become their steps, and what cannot convert (a permission set to `unset`, an argument value that is a list) is a TODO line and a warning
2. Fix the TODO lines, then `write_test` the result, or call `migrate_maestro` again with `source` and `output` to write the files
3. For a whole Maestro workspace (a folder with `config.yaml`), pass the folder as `source`: only the flows the config selects convert, and the result carries the `probe_yaml` text and notes. The `probe.yaml` holds `tests.include` (the `flows` globs, `.yaml` read as `.probe`), `tests.execution_order` and `tests.continue_on_failure` (from `executionOrder`), `defaults.include_tags` / `defaults.exclude_tags` and `reports_folder` (from `testOutputDir`); each `config.yaml` key with no `probe.yaml` equivalent (platform and cloud settings, an unknown key) is one note naming it
4. For annotated Dart instead of `.probe` files (**experimental**), pass `format: "annotations"` (the same as `probe migrate maestro --format annotations`). Each flow becomes a `@ProbeSuite` class of annotation steps (`Tap(text: 'Sign In')`, `See('Home')`, ...) that you put under `lib/` of a package with `flutter_probe_annotation` and `flutter_probe_gen`; `dart run build_runner build` then writes the `.probe` files. A step the migrator has no mapping for (for example `close keyboard`) stays in the Dart as a `// TODO(migrate)` comment, with a warning and a count under `annotation-gap` in the summary. With `yaml` or `dry_run: "true"` each file's `dart` field holds the Dart and `probe` the ProbeScript it was made from

### HTML report from CI results

> "The CI run produced JSON results. Generate a report I can share."

1. `get_report` — reads the most recently modified JSON in `reports/`
2. `generate_report` — produces `reports/report.html`

### Agent in a pipeline

For a long run that an agent starts with `start_tests` and collects later, and for a pull request check and failure notifications from your own CI, see [Pull request check, long runs and notifications](/ci-cd/pr-gate-and-notifications/).

For a headless agent that reads a failed report in CI and proposes a patch as a pull request comment (never a push or a merge), see [Agent fixes a failing test in CI](/ci-cd/agent-fixes-failing-test/).

## Migrating from `probe mcp-server`

Change:

```json
{ "command": "probe", "args": ["mcp-server"] }
```

to:

```json
{ "command": "probe", "args": ["mcp"] }
```

The tools, protocol, and behavior are identical. `probe mcp-server` continues to work for now, prints a deprecation notice on stderr (never on stdout, where the protocol runs), and will be removed in a future release. `{ "command": "probe-mcp" }` is an equivalent alias of `probe mcp`.

## Troubleshooting

### Tools don't appear in Claude Desktop

- Restart Claude Desktop after editing the config
- Verify the JSON is valid (no trailing commas)
- Check Claude Desktop logs: `~/Library/Logs/Claude/`

### `probe-mcp: command not found`

Claude Desktop may not inherit your shell `PATH`. Use the absolute binary path:

```bash
which probe-mcp   # copy this output
```

Then set `"command": "/absolute/path/to/probe-mcp"` in the config.

### `get_widget_tree` / `take_screenshot` return errors

These tools require the Flutter app to be running and connected to the probe agent. Start the app first:

```bash
flutter run --dart-define=PROBE_AGENT=true
```

Then confirm the agent is reachable:

```bash
probe test --dry-run
```

### `write_test` returns a syntax error

The content you provided failed ProbeScript validation. The file was **not** created. Check the error message for the line and column of the problem. Common issues:

- Unterminated strings (`"` without closing `"`)
- Wrong indentation (use 2 spaces, not tabs)
- Unknown step keywords

Run `lint` on a corrected version to verify before calling `write_test` again.

### `record` returns "no output file"

Recording requires a WebSocket-connected device (simulators or emulators). It does not work over HTTP (physical-device WiFi mode). Ensure the device is a simulator or emulator and the app is running.
