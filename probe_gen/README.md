# flutter_probe_gen

`build_runner` code generator for [FlutterProbe](https://flutterprobe.dev). Reads
`@ProbeSuite`, `@ProbeTest`, and `@ProbeRecipe` annotations from
[`flutter_probe_annotation`](https://pub.dev/packages/flutter_probe_annotation)
and emits matching `.probe` test files into `tests/generated/`.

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

Annotate any Flutter class with `@ProbeSuite`:

```dart
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  beforeEach: [Open()],
  tests: [
    ProbeTest('user can log in', steps: [
      Tap(text: 'Sign In'),
      See('Dashboard'),
    ]),
  ],
)
class LoginScreen extends StatelessWidget { /* … */ }
```

Then run:

```bash
dart run build_runner build
```

A `.probe` file is written next to each annotated source file:

```
lib/screens/login_screen.dart   →  tests/generated/screens/login_screen.probe
```

A step that cannot be resolved (for example a misspelled `Tapp(...)` or a missing
import) fails the build with an error naming the annotation; no file is written
for it. Fix the annotation and rebuild.

The analyzer checks the shape of a step (class and argument names, argument types).
It does not check ids, labels or field names: they are plain strings, not bound to
your widgets' keys or text, so a wrong id fails when the test runs, unless the id is a shared `const` that the
widget also uses: an id read from a constant is written as its value, and a renamed or
misspelled constant fails the analyzer and the build (see `test/fixtures/shared_keys.dart`).
A value the grammar cannot express fails the same way: an id with a space
(`Tap(id: 'a b')`), `Repeat(-1)`, a tag with a space, a carriage return in a
text, an unknown `Press` key, an out-of-range `SetLocation`, a recipe name that
cannot be called, an `Examples` row with the wrong number of cells, a `RunDart`
line the lexer rejects, or a step other than `OnDevice` and `Sync` in a composite
body. A newline or tab in a text is written as `\n` or `\t`, and every
`Examples` cell is written quoted. The full list is under "What the generator
checks" at <https://flutterprobe.dev/probescript/annotations/>.

`If('#promo')` writes `if #promo appears` (a condition that starts with `#` is a
widget id, checked like any other id). Tests are written in the order of the
annotations in the source file. Two suites in one file that set the same hook
fail the build (the hook would run twice around every test), and an annotation
the generator ignores (a `@ProbeTest` on a method, or a step such as `@Tap(...)`
used as an annotation) prints a build warning naming it.

Run them with the FlutterProbe CLI:

```bash
probe test tests/
```

## How it works

The builder declares `lib/{{}}.dart` → `tests/generated/{{}}.probe`. Files
that don't mention `@ProbeSuite`, `@ProbeTest`, or `@ProbeRecipe` (cheap
text pre-check) are skipped without invoking the analyzer, so it's safe
to enable on a whole `lib/` tree.

For each annotated class, the builder reads the constant value of the
annotation, walks the nested `Step`/`Selector` graph, and emits one block
of ProbeScript per test, recipe, or hook list.

## Migrating Maestro flows

`probe migrate maestro --format annotations` (experimental) writes Maestro flows as annotated Dart
that this builder turns into `.probe` files: put the output under `lib/` and run
`dart run build_runner build`. A step the migrator has no mapping for (for example `close keyboard`) stays as a
`// TODO(migrate)` comment. See the [annotations guide](https://flutterprobe.dev/probescript/annotations/#migrating-maestro-flows-to-annotations-experimental).
## Source map

Each generated block (test, recipe, hook, composite test) is preceded by a
`# Source: lib/screen.dart:12` comment with the line of the Dart annotation it
comes from (for a test written inside a `@ProbeSuite` list, the line of that
`ProbeTest(...)`). `probe test` reads it and names the Dart line of a failed
test in the terminal, the JSON, JUnit and HTML reports, the MCP structured
result and Studio. It is per block, not per step. See the
[annotations page](https://flutterprobe.dev/probescript/annotations/).

## License

MIT — © 2026 Alpha Wave Systems S.A. de C.V.
