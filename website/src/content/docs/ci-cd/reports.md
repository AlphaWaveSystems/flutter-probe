---
title: Reports
description: Generate JSON, JUnit XML, and interactive HTML reports from test results.
---

FlutterProbe writes test results as terminal text, JUnit XML, JSON, or one self-contained HTML page (`--format html`, and `html-detailed` with every step).

## Terminal (Default)

```bash
probe test tests/
```

Prints colored pass/fail output to stdout.

## Secrets in reports

Reports and the console are your own output, and they can end up in a CI log or a build artifact. Two different protections exist:

| Output | Credentials read from `${NAME}` | Everything else that looks like a credential, and absolute paths |
|---|---|---|
| Console, JUnit, JSON, HTML (local) | Masked | **Not scrubbed** |
| The payload of `--upload-report` | Masked | Scrubbed, as a safety net ([what is not sent](/tools/probe-cloud-preview/#what-is-not-sent)) |

A value read from `${NAME}` is masked when it has 8 characters or more. A shorter one is masked only when it has at least 3 characters, is not a plain word such as `true` or `none`, and the variable's name has a word such as `PASSWORD`, `TOKEN`, `SECRET`, `PIN` or `KEY`. So `PIN=1234` is masked, while `CODE=1234` and `PIN=12` are printed as they are. The default in `${NAME:-default}` is part of the test file and is not masked.

So a token that the app shows in an error message, or one written into a test name, stays readable in a local report. Keep secrets out of test names and error messages, and pass them as `${NAME}`, with a name that says what they are ([environment variables](/probescript/data-driven/)).

## JUnit XML

Standard format supported by GitHub Actions, Jenkins, CircleCI, and other CI systems:

```bash
probe test tests/ --format junit -o reports/results.xml
```

Use with `dorny/test-reporter` or similar actions to display results in pull request summaries.

If the CLI cannot reach a local agent at startup (for example the port is closed), the file is still written: one `<error>` testcase per planned test file carries the connect error message. The exit code is unchanged.

### One suite for the run (`--test-suite-name`)

By default the JUnit file has one `<testsuite>` per test file, named after the file. `--test-suite-name "Nightly smoke"` puts every test of the run into ONE `<testsuite>` of that name and names the `<testsuites>` root the same, the way Maestro's flag does. Each `<testcase>` still carries its file in `classname` and `file`, so no information is lost. The name is masked like other report text, written on one line, and cut at 128 characters; without the flag the report is unchanged. `--junit-label` is a different thing: it adds a `run_label` property.

```bash
probe test tests/ --format junit --test-suite-name "Nightly smoke" -o reports/results.xml
```

## JSON

Structured output with full test details, timings, and artifact references:

```bash
probe test tests/ --format json -o reports/results.json --video
```

### JSON schema

`schema_version` is `1`. It is raised only for a change that a reader of the previous version would misread (a key removed, renamed or changed in meaning). A new optional key does not raise it, so a reader must ignore keys it does not know. Optional keys are left out when they have no value.

Top level:

| Key | Type | Meaning |
|---|---|---|
| `schema_version` | number | Version of this document, see above |
| `generated_at` | string | RFC 3339 time the report was written (UTC) |
| `metadata` | object | Device, app and tool facts of the run, see below. Absent for a run with no device (a dry run) |
| `properties` | object | The `--property key=value` entries, values masked |
| `total_tests`, `passed`, `failed`, `skipped` | number | Counts. A test that passed on a retry counts as passed |
| `results` | array | One object per test, in run order (a data-driven test has one per row) |

Each entry of `results`:

| Key | Type | Meaning |
|---|---|---|
| `name` | string | Test name; a data-driven row ends with ` [row N]` |
| `file` | string | The `.probe` file |
| `passed`, `skipped` | bool | Outcome. A test that is neither passed nor skipped failed |
| `duration_ms` | number | Time of the (last) attempt |
| `error` | string | Failure message; only on a failed test |
| `row` | number | 0-based data row; `-1` for a test that is not data-driven (the key is left out when `0`) |
| `tags` | array of string | The test's tags, cleaned |
| `artifacts` | array of string | Screenshots, diff images and videos of the test, relative to the report file when it is written with `-o` and the file is inside its folder |
| `frames` | array | Where each screenshot in `artifacts` came from: `path` (written like `artifacts`), `source` (`device`: the device's whole screen, `app`: the Flutter surface only, `browser`: the whole page, taken by the browser in a web run) and `note` (what a surface-only picture does not show, such as the keyboard, or why the surface was taken instead of the device screen). Absent for a run with no screenshot and for a report written by an older version; see [Visual regression](/advanced/visual-regression/#what-a-screenshot-shows) |
| `device_id`, `device_name` | string | The device that ran the test |
| `shard` | number | Only in a `--shard-all N` run: the 1-based device (shard) that ran this entry, so the same test on N devices is N entries with N different numbers. The JUnit file carries the same number as a `shard` property and a `-shardN` classname suffix |
| `perf` | array | `start measuring` windows, see [Performance](/advanced/performance/) |
| `attempts` | number | How many times the test ran; only when `retry_failed_tests` re-ran it |
| `selector_proposal` | object | Advisory fix for a selector step, only with `--ai-heal` |
| `crash` | object | Only on a failed test whose app died, with `--crash-evidence`; see below |
| `timed_out` | bool | The test ran past `defaults.test_timeout` |
| `time_limit_seconds` | number | The limit it ran under; only when a limit is set |
| `source_file`, `source_line` | string, number | The Dart file and line a generated test comes from |
| `steps` | array | The per-step list of the last attempt, see below. Absent for a test that ran no steps (skipped, dry run) |
| `steps_dropped` | number | Steps past 2000 that are not listed in `steps` (a loop can run many); only when there are such steps |

Each entry of `steps`, in the order the steps started. A step inside a recipe, an `if`, a `repeat` and so on follows its parent with a larger `depth`:

| Key | Type | Meaning |
|---|---|---|
| `index` | number | 1-based position in the list |
| `line` | number | 1-based line of the step in the test file; left out when it has none |
| `depth` | number | 0 for a step of the test body; left out when 0 |
| `description` | string | The step as it prints in the terminal (`tap "Sign in"`), masked and cut at 500 characters |
| `status` | string | `passed`, `failed`, `skipped` (an `optional` step that failed and was skipped) or `interrupted` (the attempt timed out or was cancelled while the step ran) |
| `duration_ms` | number | Time the step took; 0 for an interrupted step |
| `error` | string | Why the step failed, masked and cut at 500 characters; on `failed` and `skipped` steps |
| `artifacts` | array of string | Files made while the step ran (a `take screenshot` step's image), written like the test's `artifacts`; a step that contains others (a recipe call, an `if`) also lists its inner steps' files. Only files the run kept are listed: a step's file is the test's own file with that path, or, when the step names another path (the on-device path of a file the run pulled), the copy the pull made of exactly that path; a path the pull did not copy is not listed, whatever its file name. A report built from a result that has no record of the pull (a cloud run, `probe report` reading a JSON file) matches such a path by file name instead, and only when one kept file has that name; if two kept files have it, the step lists neither |

The `metadata` object: `device_name`, `device_id`, `platform` (`ios` or `android`), `os_version`, `provider` (`local` or a cloud provider), `app_id`, `app_version`, `probe_version`, `agent_version`, `config_file`, `locale` (when `--locale` was used), `browser` (a Flutter web run only: the exact Chrome build that ran the page, for example `Chrome/159.0.8154.110`; `platform` is then `web`) and `device_class` (`emulator`, `simulator`, `physical`, `cloud` or `unknown`).

The `crash` object: `kind`, `gone` (the app is not running), `pid`, `process`, `exit_time` (the device's own clock, no zone), `summary`, `exit_description`, `truncated` (the evidence was cut) and `files` (evidence files, relative to the report when inside its folder).

The step list is also what `--format html-detailed` shows, and what Studio and the MCP `get_report` tool read; older readers that ignore unknown keys keep working.

### Report Metadata

JSON reports include a `metadata` section for CI/CD traceability:

```json
{
  "metadata": {
    "device_name": "iPhone 16 Pro",
    "device_id": "A1B2C3D4-E5F6-7890-ABCD-EF1234567890",
    "platform": "ios",
    "os_version": "iOS 18.6",
    "app_id": "com.example.myapp",
    "app_version": "1.2.16",
    "config_file": "probe.ios.yaml"
  }
}
```

Metadata is collected automatically: iOS version from the simulator runtime, Android version from `getprop`, app version from `dumpsys package`.

## HTML Report

`probe test --format html` writes the page straight from the run; `--format html-detailed` adds the step list of every test. The page is ONE file with its script and style inside: a failed test's screenshots are embedded in it as images, so the file can be mailed, attached to a ticket or uploaded as a CI artifact alone. `html-detailed` embeds the images of every test and shows, under each test, a table of its steps (status, time, error, and the screenshot a step took). An image over 2 MB, or past 24 MB of images in the page, is linked by its path instead; a video is always linked. Like `--format json`, the page goes to stdout unless you pass `-o`, and the status lines go to stderr then.

```bash
probe test tests/ --format html -o reports/report.html
probe test tests/ --format html-detailed -o reports/report-detailed.html
```

Every text on the page (names, errors, step descriptions) is masked like the other reports and shown as text, never as markup.

Generate the same page, or an interactive dashboard, from a JSON results file you already have:

```bash
probe report --input reports/results.json -o reports/report.html
probe report --input reports/results.json -o reports/report.html --open
probe report --input reports/results.json --format html-detailed -o reports/report-detailed.html
```

The HTML report displays:
- Pass/fail summary with timings
- Device and environment metadata
- Per-test details with step-by-step results
- Embedded screenshots and video playback, with a line under each picture that says whether it is the device's whole screen or the app surface only
- Failure details with error messages

## Artifact Structure

The `reports/` directory is fully self-contained and portable:

```
reports/
  results.json           # test results with relative artifact paths
  report.html            # interactive HTML dashboard
  screenshots/           # failure & on-demand screenshots (PNG)
    failure_login_1234.png
    main_menu_5678.png
  videos/                # per-test screen recordings (H.264)
    login_test.mov
    navigation_test.mov
```

All artifact paths are **relative** to the report file. The entire folder can be uploaded to CI artifact storage, S3, or shared without breaking references.

`--record` adds a `recordings/` folder beside these files, with one bundle per test attempt and an offline HTML viewer in each. Recordings can contain screens and request bodies (credentials are redacted), so leave `recordings/` out when you share or upload this folder. `--upload-report` never sends them. See [Local step recordings](/tools/cli-reference/#local-step-recordings).

## Viewing HTML Reports

The HTML report uses relative paths for embedded media. To view with full video/screenshot support:

```bash
# Recommended: serve via HTTP
cd reports && python3 -m http.server 8080
# Open http://localhost:8080/report.html

# Quick view (screenshots work, videos may not in all browsers)
open reports/report.html
```

## Configuration

```yaml
# probe.yaml
reports_folder: reports    # default output directory

defaults:
  screenshots: on_failure  # always | on_failure | never
  video: false             # enable per-test video recording
```

The `-o` flag directory takes precedence over `reports_folder` when specified. `probe test --test-output-dir DIR` sets the artifact folder for one run (screenshots, videos, recordings, crash evidence), over `reports_folder`, over the default `reports`, as Maestro's flag does over its `testOutputDir`. The pictures (`take screenshot`, the picture of a failed test, a redacted copy) are saved in `DIR/screenshots`, and the links in the JSON and HTML reports point there, also on a phone run (and with `-o`). Without the flag the pictures are saved in `reports/screenshots`; a phone run also copies them into `reports_folder/screenshots`, or next to the `-o` file, and the report links to that copy.

## Video Recording Notes

| Platform | Format | Codec |
|----------|--------|-------|
| iOS Simulator | MOV | H.264 (for browser compatibility) |
| Android | MP4 | H.264 |

Install `ffmpeg` to stitch multi-segment Android recordings into a single file. Without it, segments are kept separate.
