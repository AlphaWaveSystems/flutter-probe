# flutter_probe_annotation

Dart annotations for [FlutterProbe](https://flutterprobe.dev) — declare end-to-end
tests as decorators on your Flutter screen classes. Pair with
[`flutter_probe_gen`](https://pub.dev/packages/flutter_probe_gen) to generate
`.probe` test files at build time.

## Why

Without annotations, ProbeScript test files live in `tests/` divorced from the
widget code they exercise. Renaming a button silently breaks tests that reference
its old label. Annotations co-locate test intent with the screen that owns it,
so the test definition lives next to the widget tree it walks. The Dart analyzer
checks the shape of every step (class and argument names, argument types); it does
not check ids, labels or field names, which are plain strings not yet bound to your
widgets' keys or text, so a wrong id still fails when the test runs, unless the id is a shared
`const` that your widget also uses (see "Bind ids to your widget keys" below).

## Install

```yaml
dependencies:
  flutter_probe_annotation: ^0.9.9
  flutter_probe_agent: ^0.34.0

dev_dependencies:
  flutter_probe_gen: ^0.9.9
  build_runner: ^2.15.0
```

Everything below that 0.9.9 does not have arrives with 0.35.0 of both packages (this package takes the version of the CLI release in which it changes; a 0.10.0 was never published). The install lines above name what pub.dev serves until 0.35.0 is on it. Once it is, use `^0.35.0` for both (`^0.9.9` allows 0.9.x only and does not take 0.35.0): `flutter_probe_annotation` and `flutter_probe_gen` move together, and so does the `flutter_probe_agent` line (`^0.35.0`).

## Use

```dart
import 'package:flutter/material.dart';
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
    ProbeTest('shows error on bad password', steps: [
      Tap(id: 'email_field'),
      Type('alice@example.com'),
      Tap(text: 'Sign In'),
      See('Invalid credentials'),
    ]),
  ],
)
class LoginScreen extends StatelessWidget {
  const LoginScreen({super.key});

  @override
  Widget build(BuildContext context) => const Scaffold(/* … */);
}
```

Then run:

```bash
dart run build_runner build
probe test tests/        # picks up tests/generated/login_screen.probe
```

## Bind ids to your widget keys

Write each key once as a `const`, build the widget with it and use it in the test:

```dart
abstract final class LoginKeys { static const email = 'email_field'; }

TextField(key: const ValueKey(LoginKeys.email))   // the widget
Tap(id: LoginKeys.email)                          // the test: tap #email_field
```

Renaming or misspelling `LoginKeys.email` is then an analyzer error and the build fails. A plain string id is still accepted and still not checked.

## Available steps

There are 117 step classes. Common ones:

| Step | Emits |
|---|---|
| `Open()` | `open the app` |
| `Tap(id: 'login')` | `tap #login` |
| `Tap(text: 'Sign In')` | `tap "Sign In"` |
| `Type('hello', into: Field(id: 'msg'))` | `type "hello" into #msg` |
| `See('Welcome')` | `see "Welcome"` |
| `DontSee('Error')` | `don't see "Error"` |
| `WaitUntil.appears('X')` | `wait until "X" appears` |
| `WaitFor.duration(2)` | `wait 2 seconds` |
| `Swipe.up()` | `swipe up` |
| `Repeat(3, body: [...])` | `repeat 3 times` block |
| `If(condition: 'X', then: [...])` | `if "X" appears` block |
| `TakeScreenshot('login')` | `take screenshot "login"` |
| `Optional(step)` / `Within(step, seconds: 5)` / `Retry(3, body: [...])` | `... optional` / `... within 5 seconds` / `retry 3 times` block |
| `TapInWebView(css: '#pay')` / `TapNative('X')` / `TapSystemDialog('Allow')` | `tap css:"#pay" in webview` / `tap native "X"` / `tap "Allow" in system dialog` |
| `SeeResponse.status('/api/me', 200)` / `SeeMetric(Metric.memory, 300, unit: MetricUnit.mb)` | `see response "/api/me" status 200` / `see memory below 300 MB` |
| `SetLanguage('de')` / `Tap(selector: L10nSel('key'))` / `ProbeSuite(uses: [...])` | `set language "de"` / `tap l10n "key"` / `use "..."` |
| `PressDeviceKey(DeviceKey.lock)` / `TapAt(ScreenPoint.percent(50, 25))` / `SwipeBetween(a, b, overMs: 300)` | `press lock` / `tap at 50%, 25%` / `swipe from ... to ... over 300 ms` |
| `Tap(text: 'Save', state: SeeState.enabled)` / `Tap(text: 'Map', at: ScreenPoint.percent(25, 75))` / `Tap(text: 'Item', times: 3)` | `tap "Save" enabled` / `tap "Map" at 25%, 75%` / `tap "Item" 3 times` |
| `TextSel.exact('Save')` / `TextSel.regex('Item [0-9]+')` / `ScopedSel(IdSel('card'), ScopeRelation.containing, TextSel('A'))` | `exact "Save"` / `regex "Item [0-9]+"` / `#card containing "A"` |
| `Swipe.up(on: TextSel('Feed'), startPercent: 80, distancePercent: 30)` / `Scroll.down(until: TextSel('End'))` | `swipe up "Feed" from 80 percent over 30 percent` / `scroll down until "End" appears` |
| `SetFontScale.factor(1.3)` / `SetDarkMode(true)` / `ToggleAppearance()` / `StartRecording('flow')` / `UnsetPermission('camera')` / `WaitIdle()` / `Erase(5)` / `CopyText(TextSel('X'))` | `set font scale 1.3` / `set dark mode on` / `toggle appearance` / `start recording "flow"` / `unset permission "camera"` / `wait until idle` / `erase 5 characters` / `copy text of "X"` |
| `Open(appId: 'com.other')` / `Kill(appId: ...)` / `OpenLink(url, inApp: true)` / `TakeScreenshot('a', of: IdSel('logo'))` / `CompareScreenshot('a', against: 'b.png', withinPercent: 95)` | `open the app "com.other"` / `kill the app "..."` / `open link "url" in the app` / `take screenshot "a" of #logo` / `compare screenshot "a" against "b.png" within 95 percent` |
| `If.platform('ios')` / `If.value('<n>', AssertOp.equals, expected: '3')` / `If.response(SeeResponse.status('/api/me', 200))` / `Repeat.whileAppears('More')` / `Repeat.untilValue(...)` | `if platform ios` / `if "<n>" equals "3"` / `if response ... status 200` / `repeat while "More" appears` / `repeat until "<n>" ...` |
| `Mock(method: HttpMethod.patch, path: '/x', afterSeconds: 3)` / `Mock.networkFailure(...)` / `CallHttp(..., headers: ['X-Id: 7'])` / `Travel([Waypoint(1, 2)], overSeconds: 10)` / `RecipeStep('add', named: {'qty': 2})` | `respond with 200 after 3 seconds` / `respond with network failure` / `with header "X-Id: 7"` / `travel to` block / `add qty=2` |

See the full step reference in the package source under `lib/src/steps.dart`. Every production of the ProbeScript grammar has an annotation form (FP-242): a repository test fails when a grammar production has neither a step class (`probe_gen/test/grammar_annotation_map.txt`) nor a line, with the reason, in `probe_gen/test/grammar_exclusions.txt` (empty today).

## Migrating Maestro flows

`probe migrate maestro --format annotations` (experimental) writes Maestro flows as annotated Dart
with these classes. A step none of them can express yet stays as a `// TODO(migrate)` comment. See the
[annotations guide](https://flutterprobe.dev/probescript/annotations/#migrating-maestro-flows-to-annotations-experimental).

## License

MIT — © 2026 Alpha Wave Systems S.A. de C.V.
