---
title: Annotation-driven Tests
description: Declare ProbeScript tests as Dart annotations on your Flutter widget classes — checked by the Dart analyzer, generated to .probe at build time.
---

Annotations let you keep test definitions next to the widget code they exercise. Two Dart packages handle the loop:

- **[`flutter_probe_annotation`](https://pub.dev/packages/flutter_probe_annotation)** — `@ProbeSuite`, `@ProbeTest`, `@ProbeRecipe`, `@ProbeCompositeTest` decorators plus a step DSL of 117 step classes and 12 selector classes.
- **[`flutter_probe_gen`](https://pub.dev/packages/flutter_probe_gen)** — `build_runner` builder that reads the annotations and emits matching `.probe` files into `tests/generated/`.

Selectors live in the same file as the widget that owns them, so a renamed button or translated label is easy to update together with its test. What `flutter analyze` checks is the shape of a test: a step class or argument name that does not exist (`Tapp(...)`, `Tap(txt: ...)`) or an argument of the wrong type is an error. It does not check what the strings mean: ids, labels and field names are plain strings, not bound to your widgets' keys or text, so a wrong id or a renamed label still fails only when the test runs, unless the id is a shared `const` that the widget also uses (see [Bind ids to your widget keys](#bind-ids-to-your-widget-keys)). The generator also fails the build for a step it cannot resolve.

## Install

```bash
flutter pub add flutter_probe_annotation flutter_probe_agent
flutter pub add dev:flutter_probe_gen dev:build_runner
```

These add the newest versions pub.dev has. Written by hand in `pubspec.yaml`, the lines are:

```yaml
# pubspec.yaml
dependencies:
  flutter_probe_annotation: ^0.9.9
  flutter_probe_agent: ^0.34.0

dev_dependencies:
  flutter_probe_gen: ^0.9.9
  build_runner: ^2.15.0
```

The annotation and generator packages take the version of the FlutterProbe release in which they change, and 0.35.0 is the first after 0.9.9. The step classes, selectors and parameters described here that 0.9.9 does not have arrive with 0.35.0 of both packages, so the lines above name what pub.dev serves until 0.35.0 is published; once it is, use `^0.35.0` for `flutter_probe_annotation`, `flutter_probe_gen` and `flutter_probe_agent` (`^0.9.9` allows 0.9.x only).

Run the builder once per change:

```bash
dart run build_runner build
```

A `.probe` file is written under `tests/generated/` for every annotated Dart file:

```
lib/screens/login_screen.dart   →   tests/generated/screens/login_screen.probe
```

Then run them with the regular CLI:

```bash
probe test tests/
```

## Annotations

### `@ProbeSuite`

Top-level annotation on any class. Groups tests, hooks, and recipes that share setup logic.

```dart
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  name: 'Login',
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

| Field | Emits |
|---|---|
| `tests` | one `test "name"` block per `ProbeTest` |
| `beforeEach` / `afterEach` | `before each test` / `after each test` |
| `beforeAll` / `afterAll` | `before all tests` / `after all tests` |
| `onFailure` | `on failure` hook |
| `recipes` | one `recipe "name"` block per `ProbeRecipe` |

### `@ProbeTest`

Single test — used inside `ProbeSuite.tests` or as a standalone top-level annotation.

| Field | Emits |
|---|---|
| `name` | `test "name"` |
| `tags: ['smoke']` | `@smoke` line |
| `steps` | indented test body |
| `examples` | `with examples:` table |

### `@ProbeRecipe`

Reusable recipe with named parameters. Reference parameters as `<paramName>` inside any string field.

```dart
ProbeRecipe('sign in', params: ['email', 'password'], steps: [
  Tap(id: 'email_field'),
  Type('<email>'),
  Tap(id: 'password_field'),
  Type('<password>'),
  Tap(text: 'Sign In'),
])
```

Invoke from a test with `RecipeStep('sign in', args: ['a@b.com', 'pw'])`.

### `@ProbeCompositeTest` (v0.9.6+)

Declares a multi-device composite test. Devices are listed by alias; per-device step groups use `OnDevice`, and `Sync` barriers force all devices to reach a checkpoint together.

```dart
@ProbeCompositeTest(
  name: 'alice sends bob a message',
  tags: ['composite', 'smoke'],
  devices: [
    Device('A', target: 'iPhone 15 Simulator'),
    Device('B', target: 'Pixel 9 Emulator'),
  ],
  body: [
    OnDevice('A', steps: [Open(), Tap(text: 'Sign in as Alice')]),
    OnDevice('B', steps: [Open(), Tap(text: 'Sign in as Bob')]),
    Sync('both signed in'),
    OnDevice('A', steps: [
      Tap(text: 'New message'),
      Type('hello bob'),
      Tap(text: 'Send'),
    ]),
    OnDevice('B', steps: [
      WaitUntil.appears('hello bob'),
      See('hello bob'),
    ]),
  ],
)
class ChatComposite {}
```

The emitted `.probe` block uses the standard `composite test` / `devices` / `sync` syntax. See the [composite test guide](/probescript/syntax/#composite-tests) for runtime details.

## Step DSL — full coverage

There are 117 step classes, each a `const` Dart class. Common ones:

| Class | Emits |
|---|---|
| `Open()` / `OpenLink(url)` / `Close()` | `open the app` / `open link "url"` / `close the app` |
| `Restart()` / `Kill()` / `ClearAppData()` | corresponding lifecycle action |
| `Tap(id: 'login')` / `Tap(text: 'Sign In')` | `tap #login` / `tap "Sign In"` |
| `Tap(id: 'x', ifVisible: true)` | `tap #x if visible` |
| `DoubleTap` / `LongPress` / `GoBack()` | as named |
| `Type('hello', into: Field(id: 'msg'))` | `type "hello" into #msg` |
| `Clear(id: 'x')` | `clear #x` |
| `Swipe.up()` / `Scroll.down(on: …)` | `swipe up` / `scroll down …` |
| `Drag(from: …, to: …)` | `drag "from" to "to"` |
| `Rotate.landscape()` / `Toggle('switch')` / `Shake()` | as named |
| `AllowPermission('camera')` / `DenyPermission('mic')` | `allow permission "camera"` |
| `GrantAllPermissions()` / `RevokeAllPermissions()` | as named |
| `CopyToClipboard('x')` / `PasteFromClipboard()` | clipboard ops |
| `SetLocation(lat, lng)` / `VerifyExternalBrowser()` | as named |
| `EnrollBiometric()` / `BiometricMatch()` / `BiometricNoMatch()` (v0.9.7+) | Face ID / Touch ID / fingerprint simulation — see Biometric section below |
| `TakeScreenshot('name')` / `CompareScreenshot('name')` | screenshot ops |
| `DumpWidgetTree()` / `SaveLogs()` / `Pause()` / `Log('msg')` | as named |
| `Store('value', as: 'var')` | `store "value" as var` |
| `See('X')` / `See('X', state: SeeState.enabled)` / `See('X', exactly: 2)` | `see "X"` and variants |
| `See.id('x', state: SeeState.focused)` (v0.9.6+) | `see #x is focused` |
| `See.selector(Ordinal(2, 'Item'))` (v0.9.6+) | `see 2nd "Item"` |
| `DontSee('X')` / `DontSee.id('x')` (v0.9.6+) | `don't see "X"` / `don't see #x` |
| `WaitFor.duration(N)` | `wait N seconds` |
| `WaitUntil.appears('X')` / `.disappears('X')` | `wait until "X" appears` etc. |
| `WaitUntil.idAppears('x')` (v0.9.6+) | `wait until #x appears` |
| `WaitForPageLoad()` / `WaitForNetworkIdle()` / `WaitForAnimations()` | as named |
| `If('cond', then: [...], otherwise: [...])` | `if "cond" appears` block; `If('#id', ...)` gives `if #id appears` |
| `Repeat(N, body: [...])` | `repeat N times` block |
| `RunDart('print("hi");')` | `run dart:` block |
| `Mock(method: HttpMethod.get, path: '/x', status: 200, body: '{…}')` | `when the app calls GET "/x"` block |
| `CallHttp(method: HttpMethod.post, url: '…', body: '…')` | `call POST "…" with body "…"` |
| `RecipeStep('name', args: [...])` | recipe invocation |
| `Optional(step)` / `Within(step, seconds: 5)` | the step's line plus ` optional` / ` within 5 seconds` (only on steps whose grammar accepts it; refused otherwise) |
| `Retry(3, body: [...])` | `retry 3 times` block |
| `SeeAnyOf(['A', 'B'])` / `DontSeeAnyOf([...])` / `WaitUntilAnyOf([...])` | `see any of "A", "B"` / `don't see any of ...` / `wait until any of ... appears` |
| `TapInWebView(css: '#pay', page: 'checkout')` / `TypeInWebView('x', css: '#f')` | `tap css:"#pay" in webview "checkout"` / `type "x" into css:"#f" in webview` |
| `SeeInWebView(text: 'X')` / `DontSeeInWebView(css: '.err')` / `WaitUntilInWebView(text: 'X')` | `see "X" in webview` / `don't see css:".err" in webview` / `wait until "X" appears in webview` |
| `StoreWebViewText('#total', as: 'total')` | `store text of css:"#total" in webview as total` |
| `TapNative('X')` / `TypeNative('x', into: 'Field')` / `SeeNative('X')` / `DontSeeNative('X')` | `tap native "X"` / `type native "x" into "Field"` / `see native "X"` / `don't see native "X"` |
| `TapSystemDialog('Allow', title: 'T')` / `TypeSystemField('x', field: 'Password')` | `tap "Allow" in system dialog "T"` / `type "x" into system field "Password"` |
| `SeeSystemDialog()` / `DontSeeSystemDialog()` / `WaitSystemDialog(appears: false)` / `DismissSystemDialog()` / `SignInSandboxTester()` | `see system dialog` / `don't see system dialog` / `wait for system dialog disappears` / `dismiss system dialog` / `sign in sandbox tester` |
| `SeeWithAi('X')` / `AssertNoDefects()` / `ReadWithAi('the OTP', into: 'otp')` | `see "X" with ai` / `assert no visual defects with ai` / `read "the OTP" with ai into otp` (need `ai:` in `probe.yaml`) |
| `AssertValue.equals('<a>', 'b')` (also `.contains`, `.notEquals`, `.notContains`, `.isEmpty`, `.isNotEmpty`) / `Fail('msg')` | `assert "<a>" equals "b"` / `fail "msg"` |
| `StoreText(TextSel('Price'), as: 'price')` | `store text of "Price" as price` |
| `WaitForResponse('/api/me', method: 'get', status: 200)` | `wait for response GET "/api/me" status 200` |
| `SeeResponse.status('/api/me', 200)` (also `.belowMs`, `.contains`, `.jsonEquals`, `.jsonExists`, `.jsonIsType`, `.matchesContract`) | `see response "/api/me" status 200` and the other `response-check` forms |
| `PressDeviceKey(DeviceKey.lock)` (also `power`, `volumeUp`, `volumeDown`) | `press lock` / `press power` / `press volume up` / `press volume down` |
| `TapAt(ScreenPoint.percent(50, 25))` / `TapAt(ScreenPoint.pixels(120, 300), times: 5, everyMs: 200)` / `DoubleTapAt(...)` / `LongPressAt(...)` | `tap at 50%, 25%` / `tap at 120, 300 5 times every 200 ms` / `double tap at ...` / `long press at ...` |
| `SwipeBetween(ScreenPoint.percent(50, 80), ScreenPoint.percent(50, 20), overMs: 300)` | `swipe from 50%, 80% to 50%, 20% over 300 ms` |
| `Tap(text: 'Map', at: ScreenPoint.percent(25, 75))` / `Tap(text: 'Item', times: 3, everyMs: 200)` | `tap "Map" at 25%, 75%` / `tap "Item" 3 times every 200 ms` |
| `Tap(text: 'Save', state: SeeState.enabled)` (also `DoubleTap`, `LongPress`, `Clear`) | `tap "Save" enabled` |
| `Swipe.up(on: TextSel('Feed'), startPercent: 80, distancePercent: 30)` | `swipe up "Feed" from 80 percent over 30 percent` |
| `Scroll.down(until: TextSel('Terms'))` | `scroll down until "Terms" appears` |
| `Erase(5)` / `Erase()` / `CopyText(TextSel('Order'))` | `erase 5 characters` / `erase characters` / `copy text of "Order"` |
| `SetDarkMode(true)` / `SetOrientation.landscape()` / `SetFontScale.factor(1.3)` / `SetFontScale.category('accessibility-large')` | `set dark mode on` / `set orientation "landscape"` / `set font scale 1.3` / `set font scale "accessibility-large"` |
| `ToggleAppearance()` / `ToggleAirplaneMode()` / `StartRecording('flow')` / `StopRecording()` | `toggle appearance` / `toggle airplane mode` / `start recording "flow"` / `stop recording` |
| `UnsetPermission('camera')` / `UnsetAllPermissions()` | `unset permission "camera"` / `unset all permissions` |
| `WaitIdle()` / `WaitUntil.appears('Order', matching: '[0-9]+')` | `wait until idle` / `wait until "Order" appears matching "[0-9]+"` |
| `Open(appId: 'com.example.other', args: ['--reset'])` / `Kill(appId: ...)` / `ClearAppData(appId: ...)` / `OpenLink(url, inApp: true)` | `open the app "com.example.other" with "--reset"` / `kill the app "..."` / `clear app data "..."` / `open link "url" in the app` |
| `TakeScreenshot('logo', of: TextSel('Logo'))` / `CompareScreenshot('logo', of: IdSel('logo'), against: 'base/logo.png', withinPercent: 95)` | `take screenshot "logo" of "Logo"` / `compare screenshot "logo" of #logo against "base/logo.png" within 95 percent` |
| `If.platform('ios', then: [...])` / `If.value('<n>', AssertOp.equals, expected: '3', then: [...])` / `If.response(SeeResponse.status('/api/me', 200), then: [...])` | `if platform ios` / `if "<n>" equals "3"` / `if response "/api/me" status 200` |
| `Repeat.whileAppears('Load more', maxTimes: 5, body: [...])` / `Repeat.untilAppears('#done', ...)` / `Repeat.whileValue(...)` / `Repeat.untilValue(...)` | `repeat while "Load more" appears up to 5 times` / `repeat until #done appears` / the same on a held text |
| `Mock(method: HttpMethod.patch, path: '/x', afterSeconds: 3)` / `Mock.networkFailure(method: HttpMethod.get, path: '/x')` | `when the app calls PATCH "/x"` with `respond with 200 after 3 seconds` / `respond with network failure` |
| `CallHttp(method: HttpMethod.post, url: '...', headers: ['X-Id: 7'])` / `RecipeStep('add item', named: {'qty': 2})` | `call POST "..." with header "X-Id: 7"` / `add item qty=2` |
| `Travel([Waypoint(37.77, -122.41), Waypoint(37.78, -122.40)], overSeconds: 10)` | `travel to` with one `lat, lng` line per waypoint, then `over 10 seconds` |
| `StoreResponse('/api/me', 'data.plan', as: 'plan')` / `SeeRequests.exactly(1, '/api/me')` / `SeeRequests.none('/api/x')` / `ClearRecordedRequests()` | `store response ...` / `see exactly 1 request ...` / `see no requests ...` / `clear recorded requests` |
| `StartMeasuring(name: 'checkout')` / `StopMeasuring()` / `SeeMetric(Metric.memory, 300, unit: MetricUnit.mb)` | `start measuring "checkout"` / `stop measuring` / `see memory below 300 MB` |
| `SetLanguage('de')` / `SetAppearance(Appearance.dark)` / `SetAirplaneMode(on: true)` / `SeeAppearance(Appearance.dark)` | `set language "de"` / `set appearance dark` / `set airplane mode on` / `see appearance dark` |
| `ClearKeychain()` / `BackgroundApp(seconds: 3)` / `ForegroundApp()` / `AddMedia('fixtures/photo.jpg')` | `clear keychain` / `background the app for 3 seconds` / `bring the app to the foreground` / `add media "fixtures/photo.jpg"` |
| `ProbeSuite(uses: ['recipes/auth.probe'])` | `use "recipes/auth.probe"` at the top of the file |

The steps above marked as added after 0.9.9 arrive with version 0.35.0 of both packages. Every production of the [grammar](/probescript/grammar/) has an annotation form
now (FP-242). The one thing the annotations cannot write is what the grammar does not make a step: use `RunDart` or a hand-written `.probe` file
for anything a future grammar change adds before its class exists. A test keeps this honest: every statement production of the grammar is mapped
to its step class in `probe_gen/test/grammar_annotation_map.txt` or listed, with the reason, in `probe_gen/test/grammar_exclusions.txt` (empty
today), so a new ProbeScript form cannot ship without an annotation or a recorded reason.

### Selectors

```dart
// Convenience (most common)
Tap(text: 'Sign In')
Tap(id: 'login_button')

// Explicit
Tap(selector: TextSel('Sign In'))
Tap(selector: IdSel('login_button'))
Tap(selector: TypeSel('ElevatedButton'))
Tap(selector: Ordinal(2, 'Item', container: 'List'))
Tap(selector: Below('Subtitle', anchor: 'Title'))
Tap(selector: Above('a', anchor: 'b'))
Tap(selector: LeftOf('a', anchor: 'b'))
Tap(selector: RightOf('a', anchor: 'b'))
Tap(selector: InContainer('Email', container: 'LoginForm'))
Tap(selector: L10nSel('saveButton'))  // l10n "saveButton": text from the app's ARB files
Tap(selector: TextSel.exact('Save'))                                  // exact "Save": the whole text, not a substring
Tap(selector: TextSel.regex('Item [0-9]+'))                           // regex "Item [0-9]+"
Tap(selector: ScopedSel(IdSel('card'), ScopeRelation.containing, TextSel('Alpha')))  // #card containing "Alpha"
Tap(selector: ScopedSel(TextSel('Buy'), ScopeRelation.inside, IdSel('card_a')))      // "Buy" in #card_a
```

## Bind ids to your widget keys

An `id:` is a string, so `Tap(id: 'email_fieldd')` builds and fails only when the test runs. The annotations are `const` expressions, so they can read a constant. Write each key once, use it for the widget and for the test, and a renamed or misspelled key stops the build:

```dart
// lib/keys.dart: the one place the keys are written
abstract final class LoginKeys {
  static const email = 'email_field';
  static const submit = 'submit_button';
}

// the widget
TextField(key: const ValueKey(LoginKeys.email))

// the test
@ProbeSuite(name: 'Login', tests: [
  ProbeTest('types an email', steps: [
    Tap(id: LoginKeys.email),            // tap #email_field
    See.id(LoginKeys.submit),            // see #submit_button
  ]),
])
class LoginScreen {}
```

Rename `email` in `LoginKeys` and `Tap(id: LoginKeys.email)` is an analyzer error, and `build_runner` fails without writing a `.probe` file; the same for `LoginKeys.emailFieldd`. It works wherever an id is accepted (`Tap`, `Field(id:)`, `IdSel`, `See.id`, `WaitUntil.idAppears`) because the generator reads the constant's value. What this does not bind: a string you type (`Tap(id: 'email_field')`), text labels and field names, and a `ValueKey` that the widget builds from something other than that constant. Verified by golden and build tests in `probe_gen/test` (`shared_keys`); not run against a real app in this change.

## See / DontSee — composable assertions (v0.9.6+)

`state`, `containing`, and `matching` can all coexist on a single `See`:

```dart
See('email field', state: SeeState.enabled, containing: 'email')
// → see "email field" is enabled contains "email"
```

`See.id` / `See.selector` target by `ValueKey` or rich selector:

```dart
See.id('password_field', state: SeeState.focused)
// → see #password_field is focused

See.selector(Below('Subtitle', anchor: 'Title'))
// → see "Subtitle" below "Title"
```

Same factories exist for `DontSee`.

## What the generator checks

The generated file must always parse with the ProbeScript parser, so the builder checks every value and **fails the build** (an error that names the annotation, the test or recipe, the step and the value, with the source location of the annotated element; no `.probe` file is written) when a value cannot be written:

| Value | Rule |
|---|---|
| Text (`Type`, `Tap(text:)`, `See`, names, labels) | A newline is written as `\n`, a tab as `\t`, `"` and `\` are escaped. Any other control character (for example a carriage return) fails. |
| `#id` (`Tap(id:)`, `IdSel`, `Field(id:)`, `See.id`, `WaitUntil.idAppears`) | Starts with a letter or `_`; letters, digits and `_`, with a single `-`, `.` or `:` between them. A space, an empty id or a leading digit fails. |
| Tags | One word (letters, digits, `_`, `-` between them). A single leading `@` is dropped; a space or an empty tag fails. |
| `Repeat(times)` | 1 or more. `Repeat(-1)` and `Repeat(0)` fail. |
| `WaitFor.duration`, `SetLocation` | Finite numbers; seconds 0 or more; latitude -90 to 90, longitude -180 to 180. |
| `Mock(status:)` | 100 to 599. |
| `Press(key)` | `tab`, `escape`, `backspace`, `space`, `up`, `down`, `left`, `right`, `home` or `enter`. |
| `Store(as:)`, recipe parameters, device aliases, column names | A name: letters, digits and `_`, starting with a letter or `_`. |
| Recipe names (`@ProbeRecipe`, `RecipeStep`) | Words of letters, digits, `_` and `-` separated by one space, starting with a letter, because a recipe is called by writing its name. |
| `Examples` | Each row has as many cells as the table has columns. Every cell is written quoted, so a space, an `@`, a `\|` or an empty cell stays one cell. |
| `RunDart` | A line with an unterminated `"` string, or a `<` outside a string, fails (the ProbeScript lexer reads the block before it reaches the app). |
| Composite test body | Only `OnDevice` and `Sync`; any other step fails instead of being dropped. |
| `Optional`, `Within`, `Retry` | `Optional` wraps only steps whose grammar accepts the modifier (taps, typing, assertions, waits, system-dialog, AI and response steps); `Within` takes a one-line step (not a recipe call, a block, or an `Optional`) and a budget above 0; `Retry` needs 1 attempt or more. |
| `SeeAnyOf`, `DontSeeAnyOf`, `WaitUntilAnyOf` | At least two alternatives, none empty. |
| WebView, native, system-dialog and AI steps | Operands and titles are not empty; a WebView step takes exactly one of `text:` or `css:`; `into:` and `as:` variable names are names. |
| Response steps (`WaitForResponse`, `SeeResponse`, `StoreResponse`, `SeeRequests`) | A non-empty path; method one of get, post, put, delete, patch, head or options; status 100 to 599; `belowMs` above 0. |
| `SeeMetric`, `SeeAppearance`, `BackgroundApp` | Limit 0 or more; appearance `light` or `dark` (not `auto`); background seconds 0 to 600. |
| `ProbeSuite(uses:)`, `L10nSel`, `SetLanguage` | Non-empty paths, keys and language codes. |
| `If(condition)` | A condition that starts with `#` is a widget id and is written `if #id appears` (same id rules as above, so `If('#a b')` fails). Any other condition is text, written `if "text" appears`. |
| Suite hooks | Each hook (`beforeAll`, `beforeEach`, `afterEach`, `afterAll`, `onFailure`) may come from one `@ProbeSuite` per file. A second suite in the same file that sets the same hook fails the build, because the runner would run both copies around every test of the file. |

### Warnings: annotations the generator ignores

The generator reads annotations on top-level classes, functions and variables, in the order they are written in the source file (the generated tests follow that order). It never drops an annotation without a word: the build prints a **warning** (the build still succeeds) that names the annotation and the element when

- a `@ProbeSuite`, `@ProbeTest`, `@ProbeRecipe` or `@ProbeCompositeTest` is on a **member** of a class (a method, field, getter or constructor), for example `@ProbeTest on "Screen.check" in lib/screen.dart is ignored`: move it to the class or to a top-level function;
- a **step** is used as an annotation (`@Tap(text: 'x')`): steps belong inside the `steps` of a test, suite or recipe.

## Output layout

Each annotated source file produces a single `.probe` in `tests/generated/`, preserving directory structure:

```
lib/screens/login.dart            →  tests/generated/screens/login.probe
lib/features/chat/chat.dart       →  tests/generated/features/chat/chat.probe
```

The generated file starts with a `do not edit` header that includes the source path. Run them like any other tests:

```bash
probe test tests/
```

## Source map: from a failure to the Dart line

Every block the generator writes (a test, a recipe, a hook, a composite test) has a comment above it that names the Dart line it comes from:

```
# Source: lib/screens/login.dart:12
test "user can log in"
```

The line is that of the `@ProbeTest` (or `@ProbeRecipe`, `@ProbeCompositeTest`) annotation. For a test or recipe written inside a `@ProbeSuite(tests: [...])` or `recipes: [...]` list, it is the line of that `ProbeTest(...)` or `ProbeRecipe(...)`; the hooks of a suite, and any test the list does not write as a plain `ProbeTest(...)` call (a constant defined elsewhere, a spread), point to the `@ProbeSuite` line. The `# Source: lib/screens/login.dart` header at the top of the file is unchanged.

`probe test` reads these comments. A failed generated test then shows the Dart place under its error in the terminal (`at lib/screens/login.dart:12`), carries `source_file` and `source_line` in the JSON report and the `--stream` events, a `source` property and an `at ...` line in its JUnit `<failure>`, the same line in the HTML report, a `source` entry in the structured result of the MCP tools (`format: "json"`), and a "Generated from lib/screens/login.dart:12" note under the failed test in Studio. A hand-written `.probe` file has no such comments and nothing changes for it.

The map has the granularity of a block: it names the test, not the step. A failing step is still named by the step text and the line of the `.probe` file; there is no per-step Dart line yet, because the steps of an annotation are constants and carry no position.
## In your editor: VS Code and Studio

Both editors know the link between an annotation and its generated file, from the file name (`lib/x.dart` writes `tests/generated/x.probe`) and from the `# Source:` comments above each block.

**VS Code** (the FlutterProbe extension): over each `@ProbeTest`, `ProbeTest(...)` inside a suite, `@ProbeSuite` and `@ProbeCompositeTest` in a Dart file there are code lenses **Run generated** (runs the generated `.probe` file: the CLI has no per-test filter, so every test of that file runs), **Regenerate** (runs `dart run build_runner build` in the Dart package, in a terminal; it says "the Dart file is newer" when the Dart file was saved after the last build) and **Open generated** (opens the `.probe` file at that block). Over a `ProbeRecipe` there is **Open generated** only. When the generated file does not exist yet, the lens is **Regenerate (not generated yet)**. In a generated `.probe` file each block has a lens with the Dart file and line it comes from (click to open it), a note on the first line says the file is generated, and the extension asks VS Code to open `**/tests/generated/**` read-only (setting `files.readonlyInclude`; override it with `files.readonlyExclude` if you keep hand-written tests there). A test that fails in the Testing view points to the Dart line instead of the generated file. The command palette has the same actions ("Regenerate Tests from Dart Annotations", "Go to Dart Source of Generated Test").

**Studio**: a `.probe` file inside a `tests/generated` folder opens read-only with a banner that names the Dart source, and Save refuses it (also for a script that writes through the window's bridge or the automation endpoint) with a message that points to the Dart file. **Open source** in the banner opens the Dart file of the block under the cursor at its line, in your editor (the `code` command of VS Code, started with fixed arguments and no shell; with no such command the message names `lib/x.dart:12` and it is copied), **Regenerate** runs `dart run build_runner build` in the open workspace (a fixed command, a 10 minute limit, one at a time with a run, and refused when `pubspec.yaml` lacks `flutter_probe_annotation`, `flutter_probe_gen` or `build_runner`), and the note under a failed generated test has an **Open source** button too. Studio never reads or edits a Dart file itself.

Limits: the lenses find annotations by reading the Dart text, not with the analyzer, so a name that is a constant or an interpolation has no name and **Open generated** goes to the top of the file; a Dart file outside `lib/` is not built and says so. The VS Code lenses and commands have unit tests for their decisions and have not been run in a real VS Code window.

## From an AI agent (MCP)

An agent on the [MCP server](/tools/mcp/#annotation-driven-tests-flutter_probe_annotation--flutter_probe_gen) works on the annotated source, not on the generated file:

- `list_annotated_tests` lists the Dart files that carry `@ProbeSuite`, `@ProbeTest`, `@ProbeRecipe` or `@ProbeCompositeTest`, the `tests/generated/` file each one writes, and whether that file is `missing`, `stale` or `current`.
- `generate_annotated_tests` runs `dart run build_runner build` in the project and parse-checks every generated file with the strict ProbeScript parser.
- `write_test` refuses a path inside `tests/generated/`, because the next build overwrites it; the agent edits the Dart source and generates again.

Both tools are free and local, like the rest of the MCP server.

## Should `tests/generated/` be committed?

Both workflows are valid:

- **Commit it** — review changes in PR like any other code, no need to run `build_runner` in CI before `probe test`. Add a CI step that fails if the builder produces diffs (catches forgotten regenerations).
- **Gitignore it** — single source of truth lives in the Dart code; CI runs `dart run build_runner build` before `probe test`.

Pick whichever fits your team.

## CI

The `.probe` files come from `dart run build_runner build`, so a CI run has two jobs of its own before `probe test`: make the files, and (when `tests/generated/` is committed) fail if the committed files are not what the annotations produce.

```bash
flutter pub get
dart run build_runner build
# when tests/generated/ is committed: fail on any difference, including a new file
if [ -n "$(git status --porcelain -- tests/generated)" ]; then
  git --no-pager diff -- tests/generated
  exit 1
fi
probe lint tests/     # parse-check the generated tests, no device needed
```

A complete GitHub Actions job with these steps, on a Linux runner and with a read-only token, is in [`docs/ci-examples/annotations-generate-check.yml`](https://github.com/AlphaWaveSystems/flutter-probe/blob/main/docs/ci-examples/annotations-generate-check.yml) (it is outside `.github/workflows` on purpose; copy it into your app repository and replace the `CHANGE ME` placeholders). If `tests/generated/` is in `.gitignore`, drop the comparison: there is nothing committed to compare, and your device job must run `dart run build_runner build` before `probe test`.

What was checked: the generate, compare and `probe lint` commands were run in a throwaway git repository with one annotated class. A freshly generated file showed as a difference until it was committed, a second build changed nothing, and changing an annotation without committing showed a difference again. The workflow as a whole has **not** run on a hosted runner, and the Flutter install step is left as a placeholder. Two limits: the comparison sees a file that is new or changed, and it does not say whether a generated file whose source class was deleted is removed by the builder (not tested); and it compares text, so a different `flutter_probe_gen` version between your machine and CI can show a difference when the output format changed, so pin the Flutter version in CI and keep `flutter_probe_gen` at the version you use locally.

`probe doctor` checks the same things on your machine. In a project whose `pubspec.yaml` uses `flutter_probe_annotation` or `flutter_probe_gen` it adds three lines, all warnings (it exits non-zero only for the checks it always had):

| Line | Warns when |
|---|---|
| `gen-pkgs` | `flutter_probe_annotation`, `flutter_probe_gen` or `build_runner` is missing from `pubspec.yaml`; the fix is the `dart pub add` command |
| `gen-files` | there is no `.probe` file under `tests/generated/`; the fix is `dart run build_runner build` |
| `gen-ci` | a CI file (`.github/workflows/*.yml`, `.gitlab-ci.yml`, `bitbucket-pipelines.yml`, `codemagic.yaml`, `.circleci/config.yml`) exists and none runs `build_runner`, or one does but, with `tests/generated/` committed, none also runs `git diff` or `git status`. No line when the project has no CI file |

The CI line reads the text of the files; it does not run or understand the workflow, so a generate step hidden in a script the workflow calls is not seen.

## Biometric authentication (v0.9.8+)

Test Face ID, Touch ID, and Android fingerprint flows end-to-end without
real hardware. The CLI fires platform-level biometric commands and then
delivers the result to the agent via `probe.biometric_signal` so apps can
use `awaitBiometricResult()` instead of `local_auth.authenticate()` — required
on iOS 26+ simulator where `notifyutil` no-match notifications no longer
resolve `LAContext.evaluatePolicy`.

```dart
@ProbeSuite(
  beforeAll: [EnrollBiometric()],
  tests: [
    ProbeTest('matching face unlocks app', steps: [
      Open(),
      Tap(text: 'Sign in with Face ID'),
      BiometricMatch(),
      WaitUntil.appears('Dashboard'),
      See('Dashboard'),
    ]),
    ProbeTest('non-matching face is rejected', steps: [
      Open(),
      Tap(text: 'Sign in with Face ID'),
      BiometricNoMatch(),
      See('Authentication failed'),
    ]),
  ],
)
class BiometricAuthScreen {}
```

| Step | iOS Simulator | Android emulator |
|---|---|---|
| `EnrollBiometric()` | Posts `com.apple.BiometricKit.enrollmentChanged` Darwin notification | No-op (pre-enroll fingerprint ID 1 in Settings) |
| `BiometricMatch()` | Posts `*_Sim.faceCapture.match` + sends `probe.biometric_signal {result: true}` | `adb emu finger touch 1` + signal |
| `BiometricNoMatch()` | Posts `*_Sim.faceCapture.no-match` + sends `probe.biometric_signal {result: false}` | `adb emu finger touch 9999` + signal |

After each biometric step the CLI sends `probe.biometric_signal` to the agent so the result is always delivered reliably — regardless of iOS version. Your screen widget should use `awaitBiometricResult()` from `flutter_probe_agent` in PROBE_AGENT builds:

```dart
import 'package:flutter_probe_agent/flutter_probe_agent.dart';

final ok = const bool.fromEnvironment('PROBE_AGENT')
    ? await awaitBiometricResult()           // resolved by CLI via probe.biometric_signal
    : await localAuth.authenticate(...);     // production path
```

**Physical devices are skipped with a warning.** Real Face ID / Touch ID
requires an actual face or finger and can't be programmatically driven —
same constraint as `set location`, `allow permission`, and other
simulator-only ops. Tests using these steps should target a simulator
or emulator in CI.

**Android prerequisite:** the emulator must have a fingerprint enrolled
in Settings (Security & privacy → Fingerprint) with ID `1` before tests
run. A typical CI bootstrap script enrolls it once during emulator setup.

## Migrating Maestro flows to annotations (experimental)

`probe migrate maestro --format annotations` writes each Maestro flow as an annotated Dart file instead of a `.probe` file: a `@ProbeSuite` on a class, with the flow's tests, `runFlow` helpers (as `ProbeRecipe`s and `uses`), and `onFlowStart`/`onFlowComplete` hooks (as `beforeEach`/`afterEach`) written as annotation steps. The format is **experimental**: use it when the flows will live next to the screens they test, and check each file before you rely on it.

```bash
probe migrate maestro .maestro/ --format annotations --output lib/probe_tests/
dart run build_runner build      # writes tests/generated/probe_tests/*.probe
```

Put the output under `lib/` of a package that depends on `flutter_probe_annotation` and `flutter_probe_gen` (the builder reads `lib/{{}}.dart`). A flow `checkout.yaml` becomes `checkout.dart`, with a class named `CheckoutFlow`:

```dart
@ProbeSuite(
  tests: [
    ProbeTest(
      'Checkout',
      tags: ['smoke'],
      steps: [
        Open(),
        Tap(text: 'Sign In'),
        Type('alice@example.com', into: Field(id: 'email_field')),
        See('Order summary'),
        // TODO(migrate): close keyboard
        GoBack(),
      ],
    ),
  ],
)
class CheckoutFlow {}
```

- **What it is made from.** The migration converts the flow to ProbeScript exactly as it does for `.probe` output, lints that ProbeScript, and then writes it as annotation steps. The summary, the report (`--report`) and the exit code are the same; the lint line numbers refer to that ProbeScript.
- **Steps the migrator does not map.** Every ProbeScript form has an annotation class or field now, so a flow converts without losing a step to a missing form (tap at a point, `scroll ... until`, `repeat while`, `if platform`, `travel`, mocks with `after` or `network failure`, ... all convert). A step the migrator has no mapping for, such as `close keyboard`, an exact or regex match on an ordinal selector, or a mock delay that is not a whole number of seconds, is never dropped: it stays in the Dart as a `// TODO(migrate):` comment that quotes the step, and the migration prints a warning that names why. The summary counts these under `annotation-gap`, next to the usual TODO categories. The generated `.probe` lacks those steps until you write them.
- **Checked offline.** The tests of the migration run `dart analyze` over the generated Dart against `flutter_probe_annotation`, and a fixture of a migrated flow goes through the `flutter_probe_gen` builder test, so the output compiles and generates lintable `.probe`.
- **Nothing else changes.** Without `--format` the command writes `.probe` files as before. The `migrate_maestro` MCP tool takes the same `format` argument.

## Cross-language validation

Every fixture in `flutter_probe_gen`'s test suite is round-tripped through the Go-side ProbeScript parser as part of CI (`internal/parser/golden_integration_test.go`). If the Dart emitter ever produces output the runtime can't parse, the Go test fails and the release is blocked — bugs are caught in CI, not at user runtime.

## Limitations

A few step types are exposed in the DSL but currently **not supported** by the runtime — using them in your tests will produce a "command not implemented" error at runtime:

- `Pinch(zoomIn: true)` — marked `@Deprecated` in v0.9.6. It will be enabled once the Go parser and Dart agent support pinch gestures.

`Press(key)` is supported for `tab`, `escape`, `backspace`, `space`, `up`, `down`, `left`, `right`, `enter` and `home`. There is no `press back`: use `GoBack()` for the platform back gesture.
