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
  flutter_probe_agent: ^0.32.0

dev_dependencies:
  flutter_probe_gen: ^0.9.9
  build_runner: ^2.15.0
```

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

There are 98 step classes. Common ones:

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

See the full step reference in the package source under `lib/src/steps.dart`. ProbeScript forms with no annotation yet are listed, with the reason, in `probe_gen/test/grammar_exclusions.txt` in the repository; a repository test fails when a grammar production has neither a step class (`probe_gen/test/grammar_annotation_map.txt`) nor a line in that file.

## Migrating Maestro flows

`probe migrate maestro --format annotations` (experimental) writes Maestro flows as annotated Dart
with these classes. A step none of them can express yet stays as a `// TODO(migrate)` comment. See the
[annotations guide](https://flutterprobe.dev/probescript/annotations/#migrating-maestro-flows-to-annotations-experimental).

## License

MIT — © 2026 Alpha Wave Systems S.A. de C.V.
