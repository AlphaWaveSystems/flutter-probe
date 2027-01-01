# FlutterProbe

<p align="center">
  <img src="docs/hero.png" alt="FlutterProbe — write E2E tests in plain English, run against the live widget tree" width="100%">
</p>

A high-performance E2E testing framework for Flutter mobile apps. Write tests in plain English, execute through direct in-app widget-tree access — no UI automation layer, no WebDriver overhead. In a replicated benchmark against Maestro on one app, the median suite time was about 2x faster with 0 flaky runs of 20 ([details](https://flutterprobe.dev/blog/flutterprobe-vs-maestro-benchmark/)).

[![CLI license: BSL 1.1](https://img.shields.io/badge/CLI-BSL%201.1-blue.svg)](LICENSE)
[![Agent license: MIT](https://img.shields.io/badge/agent-MIT-blue.svg)](probe_agent/LICENSE)
[![Latest release](https://img.shields.io/github/v/release/AlphaWaveSystems/flutter-probe?label=release&color=green)](https://github.com/AlphaWaveSystems/flutter-probe/releases/latest)
[![GitHub stars](https://img.shields.io/github/stars/AlphaWaveSystems/flutter-probe)](https://github.com/AlphaWaveSystems/flutter-probe/stargazers)
[![CLI downloads](https://img.shields.io/github/downloads/AlphaWaveSystems/flutter-probe/total?label=CLI%20downloads)](https://github.com/AlphaWaveSystems/flutter-probe/releases)
[![pub.dev downloads](https://img.shields.io/pub/dm/flutter_probe_agent?label=pub.dev%20downloads%2Fmo)](https://pub.dev/packages/flutter_probe_agent)

```
test "user can log in"
  @smoke
  open the app
  wait until "Sign In" appears
  type "user@example.com" into the "Email" field
  type "secret" into the "Password" field
  tap "Sign In"
  see "Dashboard"
```

## See it run

<p align="center">
  <img src="website/public/media/demo-s21.gif" alt="A FlutterProbe test running on a Samsung Galaxy S21: the phone on the left taps, types and reveals a message in the fixture app; the terminal on the right shows each step passing" width="100%">
</p>

A real run on a Samsung Galaxy S21 (Android 15) over USB, with the real terminal output and its real timing. The flow is [`native-test-apps/flutter/probe-tests/demo/demo.probe`](native-test-apps/flutter/probe-tests/demo/demo.probe):

```
test "tap, type and reveal"
  restart the app
  see "Native Test App"
  tap "Tap Me"
  wait until "Taps: 1" appears
  type "hello probe" into #native_input
  wait until "Echo: hello probe" appears
  tap "Show Message"
  wait until "Message Revealed" appears
```

The file has one-second waits between steps so the recording is readable; without them the run takes under a second. To run it yourself, build the fixture app in `native-test-apps/flutter` with `--dart-define=PROBE_AGENT=true`, then run the command in the file's header.

## Get started

```bash
brew tap AlphaWaveSystems/tap && brew install AlphaWaveSystems/tap/probe     # or a release binary, see Installation
# add flutter_probe_agent to your app, run it with --dart-define=PROBE_AGENT=true
probe init && probe lint tests                          # scaffold and check the sample
probe test tests/example.probe --device <id> -v         # <id> from: probe device list
```

New here? Follow a tutorial: [write a login test](https://flutterprobe.dev/tutorials/flutter-login-test/), [run it in GitHub Actions](https://flutterprobe.dev/tutorials/flutter-e2e-github-actions/), [find and fix flaky tests](https://flutterprobe.dev/tutorials/triage-flaky-flutter-tests/). Comparing tools? See [Why FlutterProbe](https://flutterprobe.dev/comparisons/why-flutterprobe/).

The CLI is free to use (BSL 1.1) and the Dart agent is MIT. Probe Cloud, a hosted report service, is a design-partner preview and is not live yet: see [pricing](https://flutterprobe.dev/pricing/#design-partners).

## Table of Contents

- [Get started](#get-started)
- [How It Works](#how-it-works)
- [Installation](#installation)
- [ProbeScript Language](#probescript-language)
- [Composite Tests](#composite-tests)
- [Annotation-driven Tests](#annotation-driven-tests)
- [CLI Commands](#cli-commands)
- [Studio (Beta Preview)](#studio-beta-preview)
- [MCP Server](#mcp-server)
- [Visual Regression](#visual-regression)
- [AI-Powered Visual Assertions](#ai-powered-visual-assertions)
- [Test Recording](#test-recording)
- [CI/CD Integration](#cicd-integration)
- [Cloud Device Farms](#cloud-device-farms)
- [Migrating from Other Frameworks](#migrating-from-other-frameworks)
- [VS Code Extension](#vs-code-extension)
- [Configuration (`probe.yaml`)](#configuration-probeyaml)
- [When a Selector Breaks](#when-a-selector-breaks)
- [Repository Structure](#repository-structure)
- [Documentation](#documentation)
- [License](#license)

## How It Works

FlutterProbe has two components that communicate over WebSocket + JSON-RPC 2.0:

```
┌──────────────┐     WebSocket / JSON-RPC 2.0      ┌─────────────────┐
│  probe CLI   │ ──────────────────────────────────▶│  ProbeAgent     │
│  (Go)        │   localhost:48686                   │  (Dart, on      │
│              │   tap, type, see, wait, swipe       │   device)       │
│  Parses .probe│  screenshot, dump_tree             │                 │
│  Manages devs │  One-time token auth               │  Walks widget   │
│  Reports     │                                     │  tree directly  │
└──────────────┘                                    └─────────────────┘
```

- **Android**: CLI → `adb forward` → WebSocket → ProbeAgent
- **iOS Simulator**: CLI → `localhost` directly (simulator shares host loopback)

The **ProbeAgent** is a Dart package you add to your Flutter app as a dev dependency. It runs a WebSocket server inside your app and executes commands against the live widget tree — no `flutter_test`, no `TestWidgetsFlutterBinding`, no external driver.

## Installation

### Option A — Homebrew (macOS + Linux, recommended)

```bash
brew tap AlphaWaveSystems/tap
brew install AlphaWaveSystems/tap/probe
# canary (pre-release) builds: brew install AlphaWaveSystems/tap/probe@next, see the installation docs
```

Upgrades are handled automatically with `brew upgrade probe`.

### Option B — Download pre-built binary (recommended for CI/CD)

Pre-built binaries for Linux, macOS (Intel + Apple Silicon), and Windows are attached to every [GitHub Release](https://github.com/AlphaWaveSystems/flutter-probe/releases).

```bash
# Linux (amd64)
curl -Lo probe https://github.com/AlphaWaveSystems/flutter-probe/releases/latest/download/probe-linux-amd64
chmod +x probe && sudo mv probe /usr/local/bin/

# macOS Apple Silicon
curl -Lo probe https://github.com/AlphaWaveSystems/flutter-probe/releases/latest/download/probe-darwin-arm64
chmod +x probe && sudo mv probe /usr/local/bin/

# macOS Intel
curl -Lo probe https://github.com/AlphaWaveSystems/flutter-probe/releases/latest/download/probe-darwin-amd64
chmod +x probe && sudo mv probe /usr/local/bin/
```

### Option C — Build from source

```bash
git clone https://github.com/AlphaWaveSystems/flutter-probe.git
cd flutter-probe
make build        # → bin/probe
make install      # → $GOPATH/bin/probe (optional)
```

**Requirements:** Go 1.27.5+, Dart 3.3+ / Flutter 3.19+ (latest tested: 3.50.0), ADB (Android), Xcode (iOS), macOS 13 (Ventura) or later for the macOS binaries from 0.36.0 on (macOS 12 users stay on 0.35.0, the last release for it; the 0.35.0 command-line binaries already needed macOS 12)

### Physical iOS Devices

**WiFi (recommended)** — stable, zero connection drops:
```bash
# Build with WiFi enabled
flutter build ios --profile --dart-define=PROBE_AGENT=true --dart-define=PROBE_WIFI=true

# Run tests (find token in app console: PROBE_TOKEN=...)
probe test tests/ --host <device-ip> --token <probe-token>
```

Studio can auto-discover WiFi devices (mDNS) if the device build passes a `ProbeAdvertiser` to
`ProbeAgent.start(advertiser: ...)`; a copy-paste `bonsoir` example is in the
[Studio docs](https://flutterprobe.dev/tools/studio/#wifi-auto-discovery). It is left to the app so the core agent
has no native plugin and nothing native is linked into release builds.

To connect a phone without copying its token, wrap the app in `ProbePairingOverlay` (`runApp(ProbePairingOverlay(child: MyApp()));`) and hold two
fingers on the screen: a card shows an 8-digit code (valid for a minute, five tries, once) that you type into Studio's WiFi overlay. Studio then
fetches the token and keeps it in the OS keychain. See [Pairing with a code](https://flutterprobe.dev/tools/studio/#pairing-with-a-code).

**USB** — requires libimobiledevice (may experience USB-C drops):
```bash
brew install libimobiledevice  # provides iproxy, idevicesyslog, idevice_id
```

> **Tip:** WiFi is recommended over USB-C. USB-C cables switch between charging and data modes, causing intermittent connection drops. See [FAQ](https://flutterprobe.dev/#faq) for details.

### 2. Add ProbeAgent to your Flutter app

In your app's `pubspec.yaml`:

```yaml
dev_dependencies:
  flutter_probe_agent:
    path: /path/to/flutter-probe/probe_agent
```

In your `main.dart`, start the agent before `runApp`:

```dart
import 'package:flutter_probe_agent/flutter_probe_agent.dart';

void main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await ProbeAgent.start();   // starts WebSocket server on port 48686
  runApp(MyApp());
}
```

### 3. Initialize your project and run tests

```bash
cd your-flutter-app
probe init          # creates probe.yaml and a sample test that opens the app
probe doctor        # checks the project and this machine, and says how to fix what is missing
# set project.app in probe.yaml to your app's id, then:
probe test tests/   # the sample passes when the app starts with the agent enabled
```

## ProbeScript Language

Tests are written in `.probe` files using natural English with Python-style indentation.

### Basic test

```
test "checkout flow"
  @smoke @checkout
  open the app
  wait until "Cart" appears
  tap "Checkout"
  type "John Doe" into the "Name" field
  type "john@example.com" into the "Email" field
  tap "Place Order"
  see "Order confirmed"
  take screenshot "order_confirmation"
```

### Selectors

```
tap "Sign In"                   # by visible text
tap #login_button               # by ValueKey
tap "Submit" in "LoginForm"     # positional (widget inside a parent)
tap on the 1st "ListItem"       # ordinal
```

### Recipes — reusable step sequences

```
# tests/recipes/auth.probe
recipe "sign in" (email, password)
  open the app
  wait until "Sign In" appears
  type "<email>" into the "Email" field
  type "<password>" into the "Password" field
  tap "Sign In"

# tests/login.probe
use "tests/recipes/auth.probe"

test "user can access dashboard"
  sign in "user@example.com" and "secret"
  see "Dashboard"
```

### Hooks

```
before all
  open the app
  tap "Accept Terms"

before each
  see "Home"

after each
  take screenshot "after"

on failure
  take screenshot "failure"
  dump tree

after all
  take screenshot "suite_final"
```

### Data-driven tests

```
test "login with <email>"
  open the app
  type "<email>" into the "Email" field
  tap "Continue"
  see "<result>"
  Examples:
    | email              | result      |
    | "user@example.com" | "Dashboard" |
    | "bad@example.com"  | "Error"     |
```

Load data from CSV files:
```
with examples from "fixtures/users.csv"
```

### Random data generators

```
type "<random.email>" into "Email"
type "<random.name>" into "Name"
type "<random.phone>" into "Phone"
type "<random.number(1,100)>" into "Age"
```

### HTTP calls

Make real API requests from tests:
```
call POST "https://api.example.com/seed" with body "{\"env\":\"test\"}"
call GET "https://api.example.com/health"
call POST "https://api.example.com/login" with body "{\"user\":\"a\"}" and store json "data.token" as token
call PATCH "https://api.example.com/users/1" with header "Authorization: Bearer <token>" and body "{\"name\":\"new\"}"
call POST "https://api.example.com/avatar" with field "caption" "me" and file "avatar" "fixtures/me.png"
```

### Clipboard and device control

```
copy "user@test.com" to clipboard
paste from clipboard
set location 37.7749, -122.4194
travel to                                 # simulate GPS movement through waypoints
  37.7749, -122.4194
  37.7849, -122.4094
over 10 seconds
add media "fixtures/photo.jpg"            # seed the camera roll/gallery
kill the app
open the app
verify external browser opened
open link "myapp://profile/42" in the app  # deep link via OS intent handling
```

### Native UI (Android)

Reach outside the Flutter widget tree into native, OS-owned UI — pickers, share sheets —
matched by uiautomator's text or resource-id:

```
tap native "Choose from Gallery"
see native "IMG_0001.jpg"
type native "wifi" into "Search settings"
```

### WebView content (Android and iOS)

Act on the page inside an app's WebView (on Android the app needs WebView debugging on; on iOS a `webview_flutter` WebView and a `probe_agent` that reports `webview_js` (`flutter_probe_agent` 0.36.0 or newer), run so far on a simulator only):

```
tap "Contact support" in webview
type "hello" into css:"#message" in webview
see "Getting Started" in webview
wait until "Message sent" appears in webview
```

### Visual regression

```
take screenshot "checkout_page"                # capture
compare screenshot "checkout_page"             # baseline on first run, diff after
compare screenshot "total_price" of "Total"    # crop the comparison to one widget
compare screenshot "home" against "refs/home.png" within 95 percent  # explicit baseline, 95% must match
take screenshot "price" of "Total"             # also save the picture cropped to one widget
```

### Scrolling, idling and negative checks

```
scroll down until "Rate this app" appears   # keep scrolling until it is on screen (scroll down = later content)
wait for idle                                # dialogs/sheets/animations/requests settled
dont see "Error"                             # alias of don't see "Error"
```

Failures name the line and step (`line 14: wait until "X" appears timed out after 28s — visible texts: [...]`).

### Conditionals, loops, and retries

```
if "Onboarding" is visible
  tap "Skip"
repeat 3 times
  swipe up
  wait 1 seconds
retry 3 times            # re-runs the block on failure, stops at first success
  tap "Submit"
  see "Success"
tap "Rate this app" optional   # attempt, but don't fail the test if it errors
```

### App lifecycle

```
clear app data          # wipe storage, relaunch, reconnect
restart the app         # force-stop, relaunch, reconnect (data preserved)
```

## Composite Tests

Composite tests coordinate **multiple devices simultaneously** in a single `.probe` file. Designed for real-time features: chat, push notifications, multiplayer, sync.

```
composite test "alice sends bob a message"
  devices
    A: iPhone 15 Simulator
    B: Pixel 9 Emulator

  A:
    open app
    tap "Login"
    type "alice@example.com" in "email"
    tap "Continue"

  B:
    open app
    tap "Login"
    type "bob@example.com" in "email"
    tap "Continue"

  sync "both logged in"

  A:
    tap "New Message"
    type "Hello Bob" in "compose"
    tap "Send"

  B:
    wait until "Hello Bob" appears
    see "Hello Bob"
```

**How it works:** FlutterProbe launches one goroutine per device. Steps tagged `A:` run concurrently with `B:` steps. `sync "label"` is a barrier — all goroutines block until the last one arrives, then all proceed together.

**Failure semantics:** if one device fails, the shared context is cancelled immediately, all barriers are aborted, and other devices stop at their next step. The failing device is reported as FAIL; others as CANCELLED.

**N devices:** add more aliases to `devices:` and write matching step blocks — no limit.

Run composite tests by mapping aliases to real devices:

```bash
# WiFi (physical devices or cross-machine)
probe test tests/ --composite-device "A=192.168.1.10:48686/token1" \
                  --composite-device "B=192.168.1.11:48686/token2"

# Local simulators (by UDID)
probe test tests/ --composite-device "A=A1B2C3D4-..." \
                  --composite-device "B=E5F6G7H8-..."

# Android
probe test tests/ --composite-device "A=emulator-5554" \
                  --composite-device "B=emulator-5556"
```

Or pin them in `probe.yaml`:

```yaml
composite:
  devices:
    A: "192.168.1.10:48686/my-token"
    B: "00008030-001A34E40258002E"
```

Composite tests without configured devices are reported as **SKIPPED**, so single-device pipelines are unaffected. Full reference: [Composite Tests wiki](docs/wiki/Composite-Tests.md).

### OS-level permissions

```
allow permission "camera"
deny permission "location"
grant all permissions
revoke all permissions
unset permission "camera"
```

`unset permission` puts a permission back to "not asked yet" so the OS prompts again. Names also take a full Android id (`"android.permission.CAMERA"`) and the iOS levels `"location always"`, `"location inuse"`, `"location never"`. Or once for the whole run: `probe test tests/ --grant notifications,camera`. On an iOS simulator `deny permission "notifications"` (app not running) reinstalls the app to reset the system decision, because iOS never asks twice. Android grants through
`adb shell pm grant` (including `POST_NOTIFICATIONS`), the iOS simulator through `simctl privacy`. iOS
notifications have no simctl service, so probe answers the system alert itself: `--grant notifications` (and
`allow permission "notifications"`) tap **Allow** when the alert appears, using the iOS system-dialog driver
(needs Xcode; see [System dialogs](#system-dialogs-permission-alerts-sign-in-sheets)).

### Compatibility

From 1.0, ProbeScript, `probe.yaml`, the agent protocol and the report JSON are frozen within 1.x and only grow additively; deprecations last at least two minor releases and 90 days. Probe Studio, experimental features and human-readable output are outside that promise. See the [compatibility policy](https://flutterprobe.dev/advanced/compatibility/).

### Performance testing

`start measuring "checkout"` ... `stop measuring`, then `see memory below 300 MB`, `see cpu below 60 percent`, `see slow frames below 5 percent`, `see data transferred below 500 KB`, `see response "/api/pay" below 2000 ms`. Memory and frames come from the agent (0.23+, all devices), CPU from Android and iOS simulators, network from the recorded HTTP traffic. Gate regressions with `probe test --perf-baseline perf-baseline.json` (`--perf-update-baseline` writes it), watch `probe perf trend`. Guide: [Performance testing](https://flutterprobe.dev/advanced/performance/).

**Probe Cloud (preview, opt-in):** `probe test --upload-report` uploads a scrubbed copy of the JSON report (relative paths, no screenshots/videos/logs, no environment, credential-shaped strings redacted) to a hosted service with a `probe_cloud` license; `--upload-dry-run` prints the exact payload and sends nothing. The hosted service is not live yet; failures are warnings and never fail a run. `--upload-local` sends one run from a local simulator, emulator or device as unverified local evidence that never counts toward a pull request's verdict, and only where the team has enabled local uploads. See [Probe Cloud (preview)](https://flutterprobe.dev/tools/probe-cloud-preview/).

### Timeouts, waiting and retries

One system for "not there yet": the step timeout (`--timeout`), `--implicit-wait 7s` for the whole run, a per-step budget (`wait until "Report ready" appears within 90 seconds`), `optional` / `if visible` / `if "X" appears` to fail gracefully, `retry 3 times` blocks and `defaults.retry_failed_tests`. Guide: [Timeouts, waiting and retries](https://flutterprobe.dev/advanced/timeouts-and-retries/).

### Testing against backend data

React to what your backend or BFF returns: `wait for response GET "/api/orders" status 200`, `see response "/api/me" json "data.plan" equals "pro"`, `if response ... otherwise`, `store response ... as plan`, `see exactly 2 requests ...`, `see response GET "/api/orders" matches contract` (checks the real response against the OpenAPI file in `contracts.openapi`), and real mocks (`when the app calls GET "/api/orders"` / `respond with 503 after 3 seconds` / `respond with network failure`). Needs agent 0.22+; records `dart:io` traffic (not WebViews or native SDKs). Guide: [Testing against backend data](https://flutterprobe.dev/advanced/backend-data/). `probe test --contracts-out pacts/` writes a Pact v3 contract per backend host from the real, non-mocked exchanges of the tests that passed (credentials redacted, response values synthetic and checked by type) for the `pact-broker` CLI or a provider verifier.
React to what your backend or BFF returns: `wait for response GET "/api/orders" status 200`, `see response "/api/me" json "data.plan" equals "pro"`, `see response "/api/me" json "data.items" is array` (also `is not null`), `if response ... otherwise`, `store response ... as plan`, `see exactly 2 requests ...`, `see response GET "/api/orders" matches contract` (checks the real response against the OpenAPI file in `contracts.openapi`), and real mocks (`when the app calls GET "/api/orders"` / `respond with 503 after 3 seconds` / `respond with network failure`). Needs agent 0.22+; records `dart:io` traffic (not WebViews or native SDKs). Guide: [Testing against backend data](https://flutterprobe.dev/advanced/backend-data/).

### Named devices

Every simulator or emulator probe opens has a name, and every test result records the device it ran on (name and id/serial; physical devices by model or serial). `probe device start --platform ios --name probe-checkout` boots (or creates) a simulator under that name; running Android emulators are listed and reported by their AVD name. `probe device start --device-model pixel_6 --device-os android-35 --device-locale de_DE` (or `iPhone-17` / `iOS-26-5` with `--platform ios`) creates the AVD or simulator when it is missing, as `maestro start-device` does (`--force-create` recreates it), and `probe hierarchy [--format json]` prints the widget tree.

### Multi-language apps

Use your Flutter ARB files for labels: set `l10n: {dir: lib/l10n, default: en}` in probe.yaml, then `tap l10n "saveButton"` finds "Speichern" on a German run (keys are checked before the run starts).

Change the app language from a test or per run: `set language "de"`, `probe test --locale de`, or the whole suite once per language with `probe test --locales de,ja,ar -o reports/r.json` (reports `r.de.json`, `r.ja.json`, ...). Android 13+ and iOS simulators; right-to-left languages work (`ar`, `he`, `fa`).

Set the device's light or dark mode from a test with `set appearance dark` (or `light`; `auto` on Android). The app is not relaunched; an app whose theme follows the system setting (`ThemeMode.system` in Flutter) changes with it. `set dark mode on` / `off`, `set orientation landscape` and `see dark mode` are the Maestro spellings of `set appearance`, `rotate` and `see appearance`, and `set font scale 1.3` (Android factor) or `set font scale accessibility-large` (iOS simulator) sets the text size.

`press home` presses the Home button, `background the app for 3 seconds` sends the app to the background and back, `bring the app to the foreground` brings it forward without a restart (and the app reads the launch arguments of `open the app with "..."` through `ProbeLaunchArguments`), and `rotate landscape` turns an Android device or an iOS simulator (through the Simulator app; it needs the macOS Accessibility permission). `shake` shakes an Android emulator or an iOS simulator and fails on a physical device.
`press home` presses the Home button (the next `open the app` brings the app back), `press lock`, `press power`, `press volume up` and `press volume down` press the hardware keys (Android; an iOS simulator takes `press lock`), `background the app for 3 seconds` sends the app to the background and back, and `rotate landscape` turns an Android device or an iOS simulator (through the Simulator app; it needs the macOS Accessibility permission). `shake` shakes an Android emulator or an iOS simulator and fails on a physical device.

Turn the airplane mode of an Android emulator on or off with `set airplane mode on` (or `off`). Nothing restores the state, so a test that turns it on must turn it off. `toggle airplane mode` and `toggle appearance` flip the current state instead of setting it.

Record part of a test with `start recording "checkout"` and `stop recording`: the screen goes to the run's video folder and the file is kept as an artifact (Android, iOS simulator).

One suite for every language. Select by `#key` (language-independent); use `--match-loose` (or `defaults.match: loose`) to fold
case, accents, typographic apostrophes and whitespace in text selectors (`anderungen SPEICHERN` matches `Änderungen speichern`);
list alternatives with `see any of "Save", "Speichern"`. A text selector is a substring (`tap "Item 1"` also taps "Item 10"); `tap exact "Item 1"` matches the whole text and `tap regex "Item \\d+"` a regular expression over the whole text, like Maestro (`--match-whole` makes every text selector whole-text). `tap "Save" enabled` or `tap #agree checked` picks the widget that is in a state when a label appears twice. `tap "Buy" in #row in #list` scopes a selector through several containers and `tap #card containing "A" and "B"` needs a widget that holds both (Maestro's nested `childOf` and several-item `containsDescendants`), and an `#id` may hold `${NAME}` (`tap #card_${N}`). System dialogs are resolved by button **role**. On iOS,
`tap "Don't Allow" in system dialog` finds the decline button in the 55 locales of the iOS 26.5 runtime, and on Android
permission dialogs that use the stock permission controller ids work in any language (OEM permission screens without those ids are not covered). `deny permission "notifications"` answers an alert with Allow and Don't Allow
buttons; it has not been run against a real notification alert in every language.
Guide: [Testing localized apps](https://flutterprobe.dev/advanced/multi-language/).

### System dialogs (permission alerts, sign-in sheets)

OS-level dialogs live outside the Flutter widget tree, so the Dart agent cannot see them. FlutterProbe drives
them through an XCUITest runner on iOS simulators and uiautomator on Android:

```
tap "Allow" in system dialog                        # permission alert button
type "$PROBE_SANDBOX_PASSWORD" into system field "Password"   # value from the environment, always masked
see system dialog "Sign in to Apple Account"
wait for system dialog "Notifications" appears
dismiss system dialog                                # Cancel / Don't Allow / Not Now / Ask App Not to Track
sign in sandbox tester                               # StoreKit sandbox account, idempotent
tap "Allow" in system dialog optional                # no-op when no dialog shows up
```

On a device set to another language, permission buttons (allow, deny, allow once, allow while using) are matched by role, so the English label of those buttons still works. OK, cancel, not now, open and close are English only: use the exact label for them on such a device.

Secrets come from environment variables only and are masked in step output, reports and errors. The same
operations are available without any test file or Flutter app: `probe system-dialog tap "Allow"`,
`probe system-dialog sign-in-sandbox`. iOS needs Xcode and downloads a small runner once
(`probe ios-driver install`); physical iOS devices are not supported. Full guide:
[flutterprobe.dev/tools/system-dialogs](https://flutterprobe.dev/tools/system-dialogs/).

### Dart escape hatch

```
run dart:
  final version = await PackageInfo.fromPlatform();
  print('App version: ${version.version}');
```

## Annotation-driven Tests

Co-locate `.probe` tests with the Flutter widgets they exercise. Two Dart packages handle this:

- **`flutter_probe_annotation`** — `@ProbeSuite`, `@ProbeTest`, `@ProbeRecipe`, `@ProbeCompositeTest` decorators plus a step DSL of 117 step classes and 12 selector classes (hooks, loops, conditionals, recipes, examples, multi-device composite tests).
- **`flutter_probe_gen`** — a `build_runner` builder that reads the annotations and emits matching `.probe` files into `tests/generated/`.

Add the packages to your Flutter app:

```bash
flutter pub add flutter_probe_annotation flutter_probe_agent
flutter pub add dev:flutter_probe_gen dev:build_runner
```

These add the newest versions pub.dev has. Written by hand in `pubspec.yaml`, the lines are:

```yaml
dependencies:
  flutter_probe_annotation: ^0.35.0
  flutter_probe_agent: ^0.36.0

dev_dependencies:
  flutter_probe_gen: ^0.35.0
  build_runner: ^2.15.0
```

The annotation and generator packages take the version of the FlutterProbe release in which they change, and 0.35.0 is the first after 0.9.9. A project that has `^0.9.9` must change both lines: `^0.9.9` allows 0.9.x only and does not take 0.35.0.

Annotate any screen class:

```dart
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  beforeEach: [Open()],
  tests: [
    ProbeTest('user can log in', tags: ['smoke'], steps: [
      Tap(id: 'email_field'),
      Type('alice@example.com'),
      Tap(id: 'password_field'),
      Type('hunter2'),
      Tap(text: 'Sign In'),
      WaitUntil.appears('Dashboard'),
      See('Dashboard'),
    ]),
  ],
)
class LoginScreen extends StatelessWidget { /* … */ }
```

Run the builder:

```bash
dart run build_runner build
probe test tests/        # picks up tests/generated/login_screen.probe
```

What `flutter analyze` checks is the shape of a test: a step class or argument name that does not exist (`Tapp(...)`, `Tap(txt: ...)`) or an argument of the wrong type is an error. It does not check what the strings mean: ids, labels and field names are plain strings, not bound to your widgets' keys or text, so a wrong id or a renamed label still fails only when the test runs, unless the id is a shared `const` that the widget also uses (`Tap(id: LoginKeys.email)` next to `ValueKey(LoginKeys.email)`): then a rename or a typo is a build error. Labels and field names have no such binding. The generator also fails the build for a step it cannot resolve. Selectors live in the same file as the widget, so they are easy to update together, but nothing links them to it. The generated `.probe` file goes through the same parser, agent, and reporter as a hand-written one.

An AI agent on the MCP server lists the annotated files with `list_annotated_tests`, builds with `generate_annotated_tests` (`dart run build_runner build`, then a parse check of each generated file), and cannot overwrite `tests/generated/` with `write_test`: it edits the Dart source instead.

**v0.9.6** completes the annotation surface: full composite-test DSL (`@ProbeCompositeTest`, `Device`, `OnDevice`, `Sync`), id/selector-based `See`/`DontSee`, `WaitUntil.idAppears`, and composable `state` + `containing` + `matching` assertions. Plus fixes for two emitter bugs (`Mock` paths and `See` suffix dropping).

**v0.9.7** adds **biometric authentication testing** — `enroll biometric`, `biometric match`, `biometric no match` steps (and matching `EnrollBiometric()` / `BiometricMatch()` / `BiometricNoMatch()` annotation classes) drive Face ID / Touch ID / fingerprint flows on iOS Simulator and Android emulator. Skipped on physical devices.

**v0.9.8** fixes biometric no-match on **iOS 26+ simulator** where `notifyutil` no-match notifications no longer resolve `LAContext.evaluatePolicy`. The CLI now delivers results via `probe.biometric_signal`; use `awaitBiometricResult()` from `flutter_probe_agent` instead of `local_auth.authenticate()` in PROBE_AGENT builds. Also adds a **port-range fallback**: the agent auto-tries ports 48686–48695 and logs `PROBE_PORT_BUSY=N (another probe agent is running)` when a collision is with a sibling agent.

Full reference: [flutterprobe.dev/probescript/annotations](https://flutterprobe.dev/probescript/annotations/) (or [`docs/wiki/Annotations.md`](docs/wiki/Annotations.md) on GitHub).

## CLI Commands

| Command | Description |
|---|---|
| `probe init` | Scaffold `probe.yaml` and `tests/` in your project |
| `probe validate` | Check `probe.yaml` and the `probe_version` pin without connecting to a device; exits non-zero when a check fails |
| `probe doctor` | Check that this project and machine are ready for `probe test`, and say how to fix what is missing |
| `probe test [path]` | Run tests (file, directory, or glob) |
| `probe test --include-tags smoke` | Run tests by tag (`--tag` is the same; `--exclude-tags wip,slow` skips tagged tests; both repeatable) |
| `probe test --format json -o results.json` | Output JSON results |
| `probe lint [path]` | Validate `.probe` syntax; warns, without failing unless you pass `--strict`, on count and zero-state text checks without an anchored `matching` pattern and on a recipe declared with a name that a call cannot reach (a keyword start such as `log in as`, a leading filler word, capital letters); `--contract` also fails a mock that drifted from the OpenAPI files in `contracts.openapi` (status, content type, JSON body shape) |
| `probe record` | Record interactions → generate ProbeScript |
| `probe report --input results.json` | Generate HTML report (`--format html-detailed` adds every test's step list); `probe test --format html -o report.html` writes the same self-contained page straight from a run |
| `probe device list` | List connected devices and simulators |
| `probe device view --device <id>` | Interactive device view over a local WebSocket (preview; used by the VS Code device view) |
| `probe studio` | Open interactive widget tree inspector |
| `probe generate --prompt "test login flow"` | AI-generate a test from a description (cloud or local model) |
| `probe system-dialog tap\|type\|see\|wait\|dismiss\|list\|sign-in-sandbox` | Drive OS system dialogs (permission alerts, StoreKit sign-in sheet) on a simulator/emulator |
| `probe ios-driver install\|status\|stop` | Manage the iOS system-dialog driver (XCUITest runner) |
| `probe ai doctor` | Optional: check the configured `ai:` provider |
| `probe triage --input results.json` | Optional: explain failures with the configured model (advisory) |
| `probe migrate maestro [dir\|file]` | Convert Maestro YAML flows to ProbeScript, lint the output, print a verdict per file and a summary of the TODOs left, exit non-zero when a file fails (`--strict`: also when any step was lost or approximated, that is a TODO step or a warning such as an option key ProbeScript has no form for), `--report <file>` writes JSON, `--format annotations` (experimental) writes annotated Dart for `flutter_probe_annotation` instead of `.probe` files (recursive, mirrors subdirectories; a `config.yaml` workspace converts the flows its `flows` globs select, with tags, `onFlowStart`/`onFlowComplete` hooks and a `probe.yaml`; `runFlow` helpers become recipe files; regex selectors, `evalScript` and `${ENV}` placeholders are flagged with TODO comments and warnings) |
| `probe version` | Print CLI version |
| `probe license activate <key>` / `probe license status` | Store and verify an offline-verified (Ed25519) license key for hosted features (local use never needs one) |
| `probe-convert` | Convert tests from other frameworks |

### Key flags for `probe test`

| Flag | Default | Description |
|---|---|---|
| `--device <serial>` | — | Device serial or simulator UDID |
| `--timeout <duration>` | `30s` | Per-step timeout |
| `--format terminal\|json\|junit` | `terminal` | Output format |
| `-o <path>` | — | Output file for JSON/JUnit results |
| `--video` | off | Record video during run |
| `--smooth` | off | A run you can watch: visible tap press, text typed a few characters at a time, animated scrolls (also `defaults.smooth`) |
| `--record` | off | Write a step-by-step recording of each test attempt under `reports_folder/recordings` (steps, screenshots, widget trees, the app's Dart HTTP calls with credentials redacted, and an offline viewer). Local only; never uploaded |
| `-v` | off | Verbose step output — prints `→ step` before each step runs, overwrites with `✓/✗ step (Xs)` on completion; slow steps (>5s) also emit `⏱` progress ticks and a `⚠` warning at 80% of the timeout |
| `-y` | off | Auto-confirm destructive operations |
| `--include-tags <tags>` | — | Run only tests with one of these tags (comma-separated = OR, repeatable; case and a leading `@` ignored). `--tag` / `-t` is the same flag. `defaults.include_tags` in `probe.yaml` sets a default |
| `--test-output-dir <dir>` | `reports` | Folder for the run's artifacts (screenshots, videos, recordings, crash evidence); overrides `reports_folder`. The pictures (`take screenshot`, the picture of a failed test, a redacted copy) are saved in `<dir>/screenshots` (without the flag: `reports/screenshots`); a phone run also copies them there, and without the flag into `reports_folder/screenshots` (or next to `-o`). `tests.include` globs, `tests.execution_order` and `tests.continue_on_failure` in probe.yaml choose and order the files |
| `--exclude-tags <tags>` | — | Skip tests with any of these tags (comma-separated, repeatable), applied after the include tags. `defaults.exclude_tags` sets a default |
| `--name <pattern>` | — | Run only tests matching name |
| `--adb <path>` | PATH | Custom ADB binary |
| `--agent-port <n>` | `48686` | Agent port (alias of `--port`). Leave it out and two devices run at once: an iOS simulator is dialed on the port its own agent reports, an Android device is forwarded on the first free host port from 48686. Pin it (with the app's `--dart-define=PROBE_PORT=<n>`) only to choose; a pinned port that is busy is an error that names the holder; an iOS app takes its port when it is built, so on a single-device run a port you set on an iOS simulator that the app does not listen on is an error that names both ports and the rebuild line; with `--devices` and after `restart the app` the CLI follows the port the app wrote |
| `--grant <list>` | — | Pre-grant OS permissions once before the first test, e.g. `--grant notifications,camera` (Android `pm grant`, iOS simulator `simctl privacy`; iOS notifications: a watcher taps Allow when the alert appears) |
| `--ai-triage` | off | Optional: after the run, explain failures with the configured `ai:` model (advisory; never changes results) |
| `--analyze` | off | Optional, opt in: after each test that passes, the vision model of the `ai:` block reviews its final screen for spelling, layout and UI defects and an HTML report is written (`analysis.html` in the reports folder). Needs `ai:` in `probe.yaml` (`provider: local` keeps screenshots on your machine); `ai.redact` regions are blacked out before sending. Advisory; never changes results or the exit code. `--analyze-steps` also reviews the screen after every step (at most 20 screens per test); `--analyze-report FILE` sets the report path |
| `--ai-heal` | off | Optional: after the run, propose a replacement selector for each selector step that ran into its timeout in the JSON report (advisory; never applied; never changes results) |

## Studio (Beta Preview)

**FlutterProbe Studio** is a cross-platform desktop app for visual ProbeScript test authoring: a Monaco editor with lint (a **Problems** tab), an embedded device view and live widget-tree inspector, and in-process test runs that use the same device code and `probe.yaml` as `probe test`. Built with Wails 2.12; macOS / Windows / Linux.

Studio's AI chat works with a local model and no API key. See [AI in Studio](https://flutterprobe.dev/tools/ai/#in-studio). Studio also has a **Network** tab (the requests the app made during a run, with credentials hidden), a **Send request** panel, **Explain failures** and **Suggest a fix** (with **Replace the line** and **Re-run**: the AI never changes a file or a result by itself), a click on a failing row that opens the failing line, and first-run guidance that says what to do next and why a button is disabled. All of it is described in the [Studio docs](https://flutterprobe.dev/tools/studio/).

```bash
# From the repo
cd studio
go install github.com/wailsapp/wails/v2/cmd/wails@latest
wails build
# → studio/build/bin/flutter-probe-studio.app (macOS)
```

Studio binaries also ship as part of every GitHub release. See the dedicated [Studio docs](https://flutterprobe.dev/tools/studio/) for screenshots, architecture, system requirements, and known limitations.

## MCP Server

**`probe mcp`** (the same server is also the standalone `probe-mcp` binary) exposes all FlutterProbe capabilities to AI agents (Claude Desktop, Claude Code, Codex, Gemini CLI, Copilot, Cursor, Windsurf, JetBrains, any MCP-compatible client) via 56 tools:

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

Every CLI feature is accessible from MCP. Key capabilities an agent can use:

- **Composite tests** — `write_test` supports the full `composite test` syntax; `run_tests` accepts a `composite_devices` parameter (`"A=host:port/token B=udid"`)
- **Structured results** — pass `--format json` in `run_tests`'s `flags` to get machine-readable output, then call `get_report` or `generate_report` for HTML
- **Parallel/shard** — `--parallel`, `--shard 1/3`, `--shard-split 2` or `--shard-all 2` via `flags`
- **Long and multi-device runs** — `run_tests` blocks until the run ends, so a run that outlasts your client's tool timeout is reported as failed. Use `start_tests` (same arguments) to get a `job_id` at once, poll `test_status` for the state and the last lines of output, then read `test_result`; `cancel_tests` stops a run. Jobs live in the `probe-mcp` process and are killed when it exits
- **WiFi physical devices** — `--host <ip> --token <tok>` via `flags`
- **Android + iOS shutdown** — `shutdown_device` accepts `udid` (iOS) or `serial` (Android)
- **Pre-write validation** — `write_test` parses the content before writing; syntax errors are returned immediately without creating the file
- **Interaction recording** — `record` captures gestures and returns a `.probe` file

### Install — Option 1: Claude Desktop Extension (recommended)

Each release publishes a one-click `.mcpb` extension for Claude Desktop. No `brew install`, no JSON config, no PATH setup (the bundle includes the `probe` CLI next to `probe-mcp`).

1. Download the bundle for your platform from the [latest release](https://github.com/AlphaWaveSystems/flutter-probe/releases/latest):
   - `flutter-probe-darwin-arm64.mcpb` — Apple Silicon Macs
   - `flutter-probe-darwin-amd64.mcpb` — Intel Macs
   - `flutter-probe-linux-amd64.mcpb` — Linux x86_64
   - `flutter-probe-win32-amd64.mcpb` — Windows x86_64
2. In Claude Desktop, open **Settings → Extensions → Install Extension**, pick the `.mcpb` file.
3. When prompted, select your **Flutter project directory** (the folder that contains `probe.yaml` and `tests/`).
4. Done — all 56 tools appear in Claude.

The bundle ships the `probe-mcp` binary inside the extension; auto-updates and lifecycle are managed by Claude Desktop.

### Install — Option 2: manual MCP server config

For Cursor or any other MCP-compatible client, point your client at the `probe` you already installed (`"command": "probe-mcp"` with no `args` is an equivalent alias):
For Cursor or any other MCP-compatible client, install the binary and point your client at it (the JSON below is Cursor's `.cursor/mcp.json`; the table after it has the command or file for each client):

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

Set `PROBE_PROJECT_DIR` (or the client's working directory) to your Flutter project. Each row was checked against the client's official page:

| Client | Add `probe-mcp` with | Official page |
|---|---|---|
| Claude Code | `claude mcp add --transport stdio flutter-probe -- probe-mcp` | [docs](https://code.claude.com/docs/en/mcp) |
| Codex | `codex mcp add flutter-probe -- probe-mcp` | [docs](https://developers.openai.com/codex/mcp) |
| Gemini CLI | `gemini mcp add flutter-probe probe-mcp` | [docs](https://geminicli.com/docs/tools/mcp-server/) |
| GitHub Copilot (VS Code, JetBrains) | `{"servers": {"flutter-probe": {"command": "probe-mcp"}}}` in `.vscode/mcp.json` or the JetBrains `mcp.json` | [docs](https://docs.github.com/en/copilot/how-tos/provide-context/use-mcp/extend-copilot-chat-with-mcp) |
| Cursor | the JSON above in `.cursor/mcp.json` | [docs](https://cursor.com/docs/mcp) |
| Windsurf | the JSON above in `mcp_config.json` (Cascade, Open MCP config file) | [docs](https://docs.windsurf.com/plugins/cascade/mcp) |
| JetBrains AI Assistant | Settings, Tools, AI Assistant, Model Context Protocol (MCP), Add, paste the JSON above | [docs](https://www.jetbrains.com/help/ai-assistant/mcp.html) |

The [MCP Server docs](https://flutterprobe.dev/tools/mcp/#install-per-client) have the full snippet for each client, the TOML for Codex and the HTTP form for the clients whose page documents it.

### HTTP on your own machine (optional)

For a client that connects to a running server, such as an agent in VS Code, `probe mcp --http 127.0.0.1:7391` serves the same tools at `http://127.0.0.1:7391/mcp`. It is off by default. It listens on loopback only, and every request needs `Authorization: Bearer <token>`. A new token is written on each start to a file only you can read; the path is printed, the token is not. Requests from web pages are refused. See [HTTP transport](https://flutterprobe.dev/tools/mcp/#http-transport) for the token, a VS Code example and the security model.

`probe mcp-server` is deprecated (use `probe mcp`): it still works but prints a deprecation notice and will be removed in a future release. Full setup guide for Claude Desktop, Cursor, and other MCP clients: [MCP Server docs](https://flutterprobe.dev/tools/mcp/).

## Visual Regression

Capture baseline screenshots and compare on every run:

```
test "main screen looks correct"
  open the app
  wait 2 seconds
  take screenshot "main_screen"   # first run: saves baseline
                                            # subsequent runs: compares
```

Configure sensitivity in `probe.yaml`:
```yaml
visual:
  threshold: 0.5    # max % of pixels allowed to differ
  pixel_delta: 8    # per-pixel color tolerance (0–255)
  require_baseline: false  # true: a missing baseline image fails the step instead of being created (CI)
```

## AI-Powered Visual Assertions

For checks that are hard to express with a plain selector — "does this screen look right,"
dynamic content, generated charts:

```
test "checkout screen looks right"
  open the app
  see "checkout total, tax, and shipping are visible and add up correctly" with ai
```

For a generic "does this screen look broken" smoke check — no specific claim to write,
just cut-off/overlapping/mis-centered elements:

```
  assert no visual defects with ai
```

Unlike `see ... with ai`, `with ai` is mandatory here — there's no non-AI equivalent of
"assert no visual defects."

To read a specific piece of text off the screen into a variable — an OTP code, a
dynamically-generated ID — for use later in the same test:

```
read "the 6-digit OTP code" with ai into otp
type "<otp>" into the "Code" field
```

Same `with ai`-mandatory rule as `assert no visual defects with ai`. If the requested text
isn't visible, the step fails with a clear error rather than storing an empty/wrong value.

This requires a provider you configure yourself in `probe.yaml` — there is no default
provider and nothing is sent anywhere unless you set this up. Unlike tools that route
screenshots through a vendor-operated cloud service, FlutterProbe calls the provider you
pick **directly**, with your own key:

```yaml
ai:
  provider: anthropic                # openai | anthropic | local — required, no default
  api_key: ${ANTHROPIC_API_KEY}      # your own key; never sent to a FlutterProbe-operated service
  redact:                            # black out these widgets in the screenshot the AI steps and --analyze send to the provider
    - selector: "#credit_card_field"
    - selector: "Account Balance"
```

For nothing to leave the device/host at all — not even to a BYO-key cloud vendor — point
`provider: local` at any OpenAI-compatible local server (e.g. [Ollama](https://ollama.com)):

```yaml
ai:
  provider: local
  endpoint: http://localhost:11434/v1  # OpenAI-compatible base URL — required for provider: local
  model: llava                         # required — no default; must be a vision-capable model your server has loaded
  timeout: 90s                         # default: 60s. Large local reasoning models can take longer than that per call.
```

`ai.timeout` applies to every provider, but matters most for `local`: confirmed against a real
LM Studio instance running a 31B reasoning model, where `assert no visual defects with ai`
(a richer prompt than a plain `see ... with ai`) consistently took longer than the 60s default —
raise it if you hit `context deadline exceeded` with a large local model.

This is currently the only "fully local" option FlutterProbe ships. Native on-device model
support (Apple Intelligence on iOS/macOS, Gemini Nano on Android) is **not** implemented —
those are in-app, entitlement-gated platform SDKs a CLI process has no route to, a materially
larger effort than this feature, tracked separately rather than folded in silently.

### Optional AI helpers — and tests never depend on them

The `ai:` block can also power, with the same provider (a local model needs no API key):

| What | How |
|---|---|
| Check the provider | `probe ai doctor` — endpoint, model, text, and whether the model can see images |
| Explain failures | `probe test --ai-triage`, or later `probe triage --input reports/results.json`; MCP tool `triage_failure` |
| Review passing tests for spelling, layout and UI defects | `probe test --analyze`: an HTML report of what the configured vision model found on each passing test's final screen (bring your own key or a local model; nothing is sent without the flag) |
| Propose a selector for a failed step | `probe test --ai-heal --format json` adds a `selector_proposal` to the failed result. It is not applied and not verified, and the step stays failed |
| Generate tests | `probe generate ...` uses the configured provider (Claude stays the default with no `ai.provider`) |
| Text-only models | `ai.vision: false` judges `see "..." with ai` from the screen's visible texts instead of a screenshot |

**AI is strictly opt-in and off the pass/fail path.** With no `ai:` block nothing runs and nothing is sent.
Triage runs only after results are final; if the model is down, slow or wrong it prints a one-line note and
results, reports and the exit code are untouched. Small models (about 0.5B) give weak advice; use 7B+ for
triage. Details: [flutterprobe.dev/tools/ai](https://flutterprobe.dev/tools/ai/).

`with ai` cannot be negated, and fails fast with a clear error at parse time — before any
device connects — if `ai:` isn't configured. See
[`docs/prd/ai-visual-assertions-prd.md`](docs/prd/ai-visual-assertions-prd.md) and
[`docs/research/maestro-ai-assertions-investigation.md`](docs/research/maestro-ai-assertions-investigation.md)
for the design rationale.

## Test Recording

Capture real interactions and generate ProbeScript automatically:

```bash
probe record --device emulator-5554 --output tests/recorded.probe
```

Tap, swipe, and type in your app — FlutterProbe writes the `.probe` file as you go.

`probe test --record` is a different command. For each test attempt it writes a bundle with every step, before and after screenshots, the widget tree after each step, and the app's Dart HTTP calls (credentials redacted), plus an offline HTML viewer. See the [CLI reference](https://flutterprobe.dev/tools/cli-reference/#local-step-recordings).

## CI/CD Integration

No need to clone this repo in your own CI pipelines. Download the pre-built binary directly from GitHub Releases. Ready-made sources: a GitHub Action (`actions/probe-test`), a Bitrise Step (`bitrise-step`, used with a `git::` reference), and a [Codemagic recipe](https://flutterprobe.dev/ci-cd/codemagic/); none has run on its CI yet.

```yaml
# .github/workflows/e2e.yml
name: E2E
on: [pull_request]

jobs:
  e2e:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Install FlutterProbe
        run: |
          curl -Lo probe https://github.com/AlphaWaveSystems/flutter-probe/releases/latest/download/probe-linux-amd64
          chmod +x probe
          sudo mv probe /usr/local/bin/

      - name: Start Android emulator
        uses: reactivecircus/android-emulator-runner@v2
        with:
          api-level: 33
          script: |
            probe test tests/ --device emulator-5554 --format junit -o results.xml --timeout 60s -v -y

      - name: Upload test results
        uses: actions/upload-artifact@v4
        if: always()
        with:
          name: test-results
          path: results.xml
```

Keep each command of the emulator step on one line: the action runs every line of `script:` as its own command, so a trailing `\` does not continue a command. These workflows have not been run on a hosted runner (see [GitHub Actions](https://flutterprobe.dev/ci-cd/github-actions/)).

Pin to a specific version for reproducible builds:

```yaml
- name: Install FlutterProbe
  run: |
    curl -Lo probe https://github.com/AlphaWaveSystems/flutter-probe/releases/download/v0.36.0/probe-linux-amd64
    chmod +x probe && sudo mv probe /usr/local/bin/
```

Generate a portable HTML report from JSON output:

```bash
probe test tests/ --format json -o reports/results.json
probe report --input reports/results.json -o reports/report.html --open
```

## Cloud Device Farms

Run tests on real devices without managing your own device lab. Bring your own account:

| Provider | Flag value | Support level |
|---|---|---|
| BrowserStack App Automate | `browserstack` | Implemented, not verified on a live account |
| Sauce Labs Real Device Cloud | `saucelabs` | Implemented, not verified on a live account |
| LambdaTest (TestMu AI) Real Devices | `lambdatest` | Implemented, not verified on a live account |
| AWS Device Farm | `aws` | Implemented, not verified on a live account |
| Firebase Test Lab | `firebase` | Implemented, not verified; **deprecated by Google, shutting down September 30, 2027** |

Cloud runs need a relay service that implements the relay API (it is not part of this repository, and the hosted Probe Cloud service is not live yet), because no farm lets the CLI connect into a rented device. Local devices are the tested path. Details, what was checked against each vendor's documentation and the Firebase migration note: [Cloud device farms](https://flutterprobe.dev/tools/cloud-farms/). Maestro Cloud runs Maestro flows only and is not a FlutterProbe provider.

```bash
# The key and the secret come from the environment, so they stay out of the process list and shell history.
export PROBE_CLOUD_KEY=YOUR_KEY PROBE_CLOUD_SECRET=YOUR_SECRET
probe test tests/ \
  --cloud-provider browserstack \
  --cloud-device "Google Pixel 7-13.0" \
  --cloud-app app-release.apk
```

`--cloud-key`, `--cloud-secret` and `--relay-token` still work as flags (a flag that is given wins), but their values are then visible to other users of the machine. The environment variables are `PROBE_CLOUD_KEY`, `PROBE_CLOUD_SECRET` and `PROBE_RELAY_CLI_TOKEN`.

## Migrating from Other Frameworks

Coming from Maestro? Start with [Switching from Maestro](https://flutterprobe.dev/comparisons/switching-from-maestro/): the command map, how a Maestro `id:` becomes `#id`, the agent setup, implicit waiting, what `probe migrate maestro` leaves as TODO and the CI equivalents. The [Maestro compatibility](https://flutterprobe.dev/comparisons/maestro-compatibility/) table lists each Maestro form with what the converter does with it, generated from the converter by a test.

Running a lab of real devices behind your own CI? The [Self-Hosted Device Lab Runbook](https://flutterprobe.dev/ci-cd/self-hosted-device-lab/) covers the Mac host, USB hub power, WiFi mode for iPhones, device naming and a self-hosted runner, and marks each step as verified or untested. For an Android device that adb reaches over the network, see the [Genymotion SaaS and Docker-Android recipes](https://flutterprobe.dev/ci-cd/genymotion-and-docker-android/) (checked against the vendors' documentation, not yet run end to end).

Using Maestro Cloud? FlutterProbe has no hosted run service. [Switching from Maestro Cloud](https://flutterprobe.dev/comparisons/switching-from-maestro-cloud/) maps hosted runs, pull request checks, reports, notifications, parallel runs and devices to what exists today (your own CI and devices, the unverified farm providers) and lists the gaps.

`probe-convert` translates tests from five frameworks (Maestro, Gherkin, Robot Framework, Detox, Appium) for the constructs in its catalog; what it does not convert becomes a `# TODO` comment with a warning. The per-format counts are on the [probe-convert page](https://flutterprobe.dev/tools/probe-convert/) and come from a test. For Maestro flows use `probe migrate maestro`, the maintained converter:

```bash
probe-convert tests/maestro/          # Maestro YAML
probe-convert tests/features/         # Gherkin / Cucumber
probe-convert tests/robot/            # Robot Framework
probe-convert tests/detox/            # Detox (JS/TS)
probe-convert tests/appium/           # Appium (Python, Java, JS)
```

## VS Code Extension

Install from source (`vscode/`) for:

- Syntax highlighting for `.probe` files
- Code completion for all ProbeScript commands, selectors, tags, and recipes
- CodeLens **Run** buttons above every `test` block
- Run by tag, run with options, auto-lint on save
- Session Manager — configure and run across multiple devices simultaneously
- Test Explorer sidebar and the VS Code Testing view
- Integrated recording and Studio launcher

## Configuration (`probe.yaml`)

```yaml
project:
  app: com.example.myapp

defaults:
  platform: android
  timeout: 30s
  screenshots: true
  video: false
  retry: 0

agent:
  port: 48686
  dial_timeout: 30s
  token_timeout: 30s

device:
  boot_timeout: 120s

# Composite test device aliases (optional — can also use --composite-device flag)
composite:
  devices:
    A: "192.168.1.10:48686/my-token"   # WiFi: host:port/token
    B: "00008030-001A34E40258002E"       # iOS simulator UDID
    C: "emulator-5554"                   # Android serial

visual:
  threshold: 0.5
  pixel_delta: 8

tools:
  adb: /path/to/adb          # optional override: an absolute path outside this repository
  flutter: /path/to/flutter  # optional override: an absolute path outside this repository

ai:
  api_key: sk-ant-...        # for probe generate and selector proposals
  model: claude-sonnet-4-6
```

## When a Selector Breaks

FlutterProbe does not repair a selector while a test runs: a step that finds no match times out and fails, and the error lists the texts and widget keys that were on screen. With an `ai:` block in `probe.yaml`, `probe test --ai-heal` adds an advisory proposed replacement to the JSON report for a selector step that hit the step time limit (at most 3 requests per run; never applied, never verified, no effect on results or the exit code), and Studio offers suggested fixes as buttons. See [When a Selector Breaks](https://flutterprobe.dev/advanced/self-healing/).

## Repository Structure

```
cmd/probe/              CLI entry point
internal/
  cli/                  Cobra command implementations
  parser/               ProbeScript lexer + parser (AST)
  runner/               Test orchestration + reporting
  probelink/            JSON-RPC 2.0 WebSocket client
  device/               ADB integration (Android)
  ios/                  xcrun simctl integration (iOS)
  cloud/                Device farm provider integrations
  ai/                   AI test generation + selector proposals
  visual/               Screenshot visual regression
  plugin/               YAML-defined custom commands
  report/               HTML report generation
probe_agent/            Dart package (runs on-device)
tools/probe-convert/    Multi-format test converter
vscode/                 VS Code extension
actions/probe-test/     GitHub Action source (copy to its own repo to publish)
bitrise-step/           Bitrise Step source (use via a git:: reference)
website/                Documentation site (Starlight/Astro)
tests/                  E2E test suites and health checks
```

## Documentation

Full documentation: [alphawavesystems.github.io/flutter-probe](https://flutterprobe.dev/)

- [Installation Guide](https://flutterprobe.dev/getting-started/installation/)
- [Quick Start](https://flutterprobe.dev/getting-started/quick-start/)
- [ProbeScript Syntax](https://flutterprobe.dev/probescript/syntax/)
- [ProbeScript Grammar (complete EBNF)](https://flutterprobe.dev/probescript/grammar/)
- [CLI Reference](https://flutterprobe.dev/tools/cli-reference/)
- [CI/CD Integration](https://flutterprobe.dev/ci-cd/github-actions/)
- [Pull request check, long runs and notifications](https://flutterprobe.dev/ci-cd/pr-gate-and-notifications/)
- [Agent fixes a failing test in CI](https://flutterprobe.dev/ci-cd/agent-fixes-failing-test/)
- [Contract testing in CI: Pact Broker, verifier, PactFlow](https://flutterprobe.dev/ci-cd/contract-testing/)
- [Configuration Reference](https://flutterprobe.dev/advanced/configuration/)
- [Cloud Providers](https://flutterprobe.dev/advanced/configuration/)
- [Visual Regression](https://flutterprobe.dev/advanced/visual-regression/)

## FAQ & Best Practices

### Tests hang or get stuck after `restart the app`

On Android, the app needs ~5 seconds to boot after restart. Always add `wait 5 seconds` after `restart the app`. On iOS simulators, the navigation stack may persist across restarts — use `pushNamedAndRemoveUntil` in your Flutter app instead of `pushReplacementNamed`.

### `tap` on a widget succeeds but nothing happens

Use **text selectors** (`tap "Settings"`) instead of **ID selectors** (`tap #nav_settings`) for `ListTile` navigation. The framework finds the widget by key but the tap may not hit the interactive area. Text selectors target the `Text` widget which is always within the tappable zone.

### Tests fail with "Widget not found" after navigation

Add `wait 1 seconds` or `wait 2 seconds` after every navigation tap to let the page transition complete before asserting. The widget tree needs time to rebuild after a route push.

### `restart the app` in `before each` breaks all tests

Don't use `restart the app` inside `before each` hooks — it creates WebSocket reconnection issues. Instead, put `restart the app` + `wait 5 seconds` inside each test body for full isolation.

### Data-driven variables don't resolve in `see` assertions

Wrap variables in quotes: `see "<expected>"` not `see <expected>`. The `<variable>` syntax requires the enclosing quotes to be treated as a text selector.

### Android emulator: app doesn't launch after restart

FlutterProbe uses `am start -n {package}/.MainActivity` for Android. Ensure your app's `AndroidManifest.xml` has `MainActivity` as the launcher activity. This is the default for Flutter apps created with `flutter create`.

### How do I test real-time features that need two devices?

Use `composite test`. Write device-tagged step blocks (`A:`, `B:`) and use `sync "label"` as a barrier. See [Composite Tests](#composite-tests) above.

### My composite test says "skipped: no composite devices configured"

Add `--composite-device ALIAS=SPEC` flags (one per alias) or set `composite.devices` in `probe.yaml`. WiFi mode is recommended: `--composite-device "A=192.168.1.10:48686/token"`. The spec format is `host:port/token` for WiFi, a simulator UDID, or an ADB serial.

### Can composite and regular tests be in the same file?

Yes. `test "..."` and `composite test "..."` coexist in any `.probe` file. Regular tests run on the primary device; composite tests run multi-device. If composite devices are not configured, only the composite tests are skipped — regular tests run normally.

### How do I run tests in parallel?

```bash
# Local: auto-discover all connected devices
probe test tests/ --parallel

# CI: split files across matrix jobs (each job = 1 emulator)
probe test tests/ --shard 1/3 --device emulator-5554

# Like Maestro: over N running devices of one machine
probe test tests/ --shard-split 2   # each test file on one device (6 files = 3 + 3)
probe test tests/ --shard-all 2     # the whole suite on each device
```

`--shard-split` and `--shard-all` divide by file (a file's tests stay together), take the first N connected devices or the ones named with `--devices a,b`, and give each test `${PROBE_SHARD_INDEX}` (1..N), `${PROBE_SHARD_COUNT}` and `${PROBE_DEVICE_ID}`; see the [CLI reference](https://flutterprobe.dev/tools/cli-reference/#sharding-over-devices).

Pass values to a run with `-e` (repeatable): `probe test tests/ -e USER=ana -e API=http://localhost:8080`, then write `${USER}` or `${USER:-guest}` (a default for an unset or empty value) in a step. A value comes from `-e`, else the shell's environment, else the `environment:` block of `probe.yaml`; `${PROBE_DEVICE_ID}` and `${PROBE_SHARD_INDEX}` are built in.

### How do I speed up CI?

Use matrix sharding — 3 parallel CI jobs each running 1/3 of the test files:

```yaml
strategy:
  matrix:
    shard: ["1/3", "2/3", "3/3"]
steps:
  - run: probe test tests/ --shard ${{ matrix.shard }} -v -y
```

### Which cloud device farms are supported?

BrowserStack, Sauce Labs, AWS Device Farm and LambdaTest are implemented (through a WebSocket relay), and Firebase Test Lab is implemented but deprecated by Google. None has been verified on a live account yet, and a relay service is required: see [Cloud device farms](https://flutterprobe.dev/tools/cloud-farms/).

### How do I debug a failing test?

1. Run with `-v` for step-by-step output: `probe test tests/my_test.probe -v`
   The runner prints `→ step` before each step runs and `✓/✗ step (Xs)` after. For steps
   that take longer than 5 seconds a `⏱` progress tick is emitted every 5 seconds, and a
   `⚠` warning appears at 80% of the timeout — so you see a slow or stuck step well before
   it fails. Even without `-v`, a faint status line shows the current step on a TTY.
2. Check failure screenshots in `reports/screenshots/`
3. Add `pause` or `take screenshot "debug"` at the point of failure
4. Use `dump tree` to inspect what's on screen

### What's the minimum Flutter version?

Flutter 3.19+ with Dart 3.3+. The ProbeAgent uses `package:flutter/services.dart` APIs that require these versions.

## License

[Business Source License 1.1](LICENSE) — free for all use except competing commercial hosted testing services. Converts to Apache 2.0 after 4 years per release. The [license FAQ](https://flutterprobe.dev/tools/license/) says what that means for internal use, CI, consultancies and hosted services.

Copyright © 2026 Alpha Wave Systems S.A. de C.V.
