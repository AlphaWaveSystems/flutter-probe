# Annotation-driven test generation

Co-locate ProbeScript tests with the Flutter widgets they exercise. Two
small Dart packages — `flutter_probe_annotation` and `flutter_probe_gen` —
let you declare tests as decorators on screen classes; a `build_runner`
builder emits `.probe` files into `tests/generated/` at build time.

---

## Why

Without annotations, `.probe` files live in their own directory, divorced
from widget code. A renamed button or translated label silently breaks
tests. Annotations:

- Co-locate test intent with the widget that owns it.
- Have their shape **checked by the Dart analyzer** — a misspelt step or
  argument name, or an argument of the wrong type, fails at
  `flutter analyze`, not at runtime. The strings are not checked: an id,
  label or field name is a plain string, not bound to your widgets' keys
  or text, so a wrong one still fails when the test runs. An id written as a shared
  `const` that the widget also uses is the exception: renaming it breaks
  the build (see "Bind ids to your widget keys" on the website page).
- Emit a `#id` selector for every `id:` you write, which the test runner
  already prefers.
- Don't change the rest of the FlutterProbe pipeline — the generated
  `.probe` file goes through the same parser, the same agent, the same
  reporter.

---

## Install

```yaml
# pubspec.yaml
dependencies:
  flutter_probe_annotation: ^0.9.9
  flutter_probe_agent: ^0.32.0

dev_dependencies:
  flutter_probe_gen: ^0.9.9
  build_runner: ^2.15.0
```

---

## Annotate a screen

```dart
import 'package:flutter/material.dart';
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  name: 'Login',
  beforeEach: [Open()],
  tests: [
    ProbeTest('user can log in', tags: ['smoke', 'critical'], steps: [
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

Run the builder:

```bash
dart run build_runner build
probe test tests/        # picks up tests/generated/login_screen.probe
```

---

## Annotation reference

### `@ProbeSuite`

Top-level annotation on any Dart class. Holds tests, hooks, and recipes.

| Field | Emits |
|---|---|
| `tests: [ProbeTest(...)]` | one `test "..."` block per entry |
| `beforeEach: [Step]` | `before each test` |
| `afterEach: [Step]` | `after each test` |
| `beforeAll: [Step]` | `before all tests` |
| `afterAll: [Step]` | `after all tests` |
| `onFailure: [Step]` | `on failure` |
| `recipes: [ProbeRecipe(...)]` | one `recipe "..."` block per entry |

### `@ProbeTest`

A single test — usable inside `@ProbeSuite.tests` or as a standalone
top-level annotation.

| Field | Emits |
|---|---|
| `name` | `test "name"` |
| `tags: ['smoke']` | `@smoke` line under the test |
| `steps: [Step]` | the indented test body |
| `examples: Examples(...)` | a `with examples:` table |

### `@ProbeRecipe`

A reusable recipe with named parameters. Reference parameters as
`<paramName>` inside any string field of a step.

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

---

## Step DSL — full reference

There are 98 step classes, and every one is `const`
constructible.

| Class | Emits |
|---|---|
| `Open()` | `open the app` |
| `OpenLink(url)` | `open link "url"` |
| `Close()` | `close the app` |
| `Restart()` | `restart the app` |
| `Kill()` | `kill the app` |
| `ClearAppData()` | `clear app data` |
| `Tap(id: 'x')` / `Tap(text: 'X')` | `tap #x` / `tap "X"` |
| `Tap(id: 'x', ifVisible: true)` | `tap #x if visible` |
| `DoubleTap` / `LongPress` | `double tap "..."` / `long press "..."` |
| `Press('enter')` | `press enter` |
| `Press('tab')` (also `escape`, `backspace`, `space`, `up`, `down`, `left`, `right`) | `press tab` |
| `Press('home')` | `press home` |
| `GoBack()` | `go back` |
| `Type('text', into: Field(id: 'x'))` | `type "text" into #x` |
| `Clear(id: 'x')` | `clear #x` |
| `Swipe.up()` / `Swipe.down(on: ...)` | `swipe up` |
| `Scroll.down()` | `scroll down` |
| `Drag(from: ..., to: ...)` | `drag "from" to "to"` |
| `Pinch(zoomIn: true)` | `pinch out` |
| `Rotate.landscape()` | `rotate landscape` |
| `Toggle('switch')` | `toggle "switch"` |
| `Shake()` | `shake` |
| `AllowPermission('camera')` | `allow permission "camera"` |
| `DenyPermission('mic')` | `deny permission "mic"` |
| `GrantAllPermissions()` / `RevokeAllPermissions()` | `grant all permissions` |
| `CopyToClipboard('x')` / `PasteFromClipboard()` | `copy "x" to clipboard` |
| `SetLocation(lat, lng)` | `set location lat, lng` |
| `EnrollBiometric()` (v0.9.7+) | `enroll biometric` — see [Biometric auth](https://flutterprobe.dev/probescript/annotations/#biometric-authentication-v097) |
| `BiometricMatch()` (v0.9.7+) | `biometric match` — simulate Face ID / Touch ID success |
| `BiometricNoMatch()` (v0.9.7+) | `biometric no match` — simulate Face ID / Touch ID failure |
| `VerifyExternalBrowser()` | `verify external browser opened` |
| `TakeScreenshot('name')` / `CompareScreenshot('name')` | `take screenshot "name"` |
| `DumpWidgetTree()` / `SaveLogs()` / `Pause()` / `Log('msg')` | as named |
| `Store('value', as: 'var')` | `store "value" as var` |
| `See('X')` / `See('X', state: SeeState.enabled)` / `See('X', exactly: 2)` | `see "X"` etc. |
| `DontSee('X')` | `don't see "X"` |
| `WaitFor.duration(N)` | `wait N seconds` |
| `WaitUntil.appears('X')` / `WaitUntil.disappears('X')` | `wait until "X" appears` |
| `WaitForPageLoad()` / `WaitForNetworkIdle()` / `WaitForAnimations()` | as named |
| `If('cond', then: [...], otherwise: [...])` | `if "cond" appears` block; `If('#id', ...)` gives `if #id appears` |
| `Repeat(N, body: [...])` | `repeat N times` block |
| `RunDart('print("hi");')` | `run dart:` block |
| `Mock(method: HttpMethod.get, path: '/x', status: 200, body: '{}')` | `when the app calls GET /x` block |
| `CallHttp(method: HttpMethod.post, url: 'https://x', body: '{}')` | `call POST "https://x" with body "{}"` |
| `RecipeStep('name', args: [...])` | recipe invocation with quoted args |

---

## Selectors

```dart
// Convenience (most common)
Tap(text: 'Sign In')
Tap(id: 'login_button')

// Explicit
Tap(selector: TextSel('Sign In'))
Tap(selector: IdSel('login_button'))
Tap(selector: TypeSel('ElevatedButton'))
Tap(selector: Ordinal(2, 'Item', container: 'List'))
Tap(selector: Below('Email', anchor: 'Sign Up'))
Tap(selector: InContainer('Email', container: 'LoginForm'))
Tap(selector: L10nSel('saveButton'))  // l10n "saveButton": text from the app's ARB files
```

---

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

A file at `lib/screens/login.dart` with annotations becomes:

```
tests/generated/screens/login.probe
```

Directory structure under `lib/` is preserved so generated files are
traceable back to their source.

The generated file always starts with a `do not edit` header that includes
the source path:

```
# Generated by flutter_probe_gen — do not edit by hand.
# Source: lib/screens/login.dart

test "user can log in"
  …
```

---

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

The MCP server (`probe-mcp`) has two tools for this workflow:
`list_annotated_tests` lists the annotated Dart files, the `tests/generated/`
file each one writes and whether it is `missing`, `stale` or `current`;
`generate_annotated_tests` runs `dart run build_runner build` and parse-checks
every generated file. `write_test` refuses a path inside `tests/generated/`,
because the next build overwrites it: an agent edits the annotated Dart source
and generates again. See the MCP guide on flutterprobe.dev.

---

## Should I commit `tests/generated/`?

Two valid workflows:

- **Commit it** — review tests as part of the PR, no need to run the
  builder in CI before `probe test`. Add a CI check that fails if the
  builder produces diffs (catches forgotten regenerations).
- **Gitignore it** — single source of truth lives in the Dart code; the
  CI pipeline runs `dart run build_runner build` before `probe test`.

Both work; pick the one that fits your team's review style.

### CI

Either way, CI runs the builder before `probe test`. With `tests/generated/` committed, also fail when the committed files differ from the generated ones:

```bash
flutter pub get
dart run build_runner build
if [ -n "$(git status --porcelain -- tests/generated)" ]; then
  git --no-pager diff -- tests/generated
  exit 1
fi
probe lint tests/     # parse-check the generated tests, no device needed
```

A complete GitHub Actions job is in `docs/ci-examples/annotations-generate-check.yml`. The commands were run in a throwaway git repository with one annotated class; the workflow has not run on a hosted runner. `probe doctor` adds `gen-pkgs`, `gen-files` and `gen-ci` warnings for a project that uses the annotation packages. See the [annotations page](https://flutterprobe.dev/probescript/annotations/#ci) for the details and limits.

---

## Migrating Maestro flows to annotations (experimental)

`probe migrate maestro --format annotations` writes each Maestro flow as an annotated Dart file instead of a `.probe` file: a `@ProbeSuite` on a class, with the flow's tests, `runFlow` helpers (as `ProbeRecipe`s and `uses`), and `onFlowStart`/`onFlowComplete` hooks (as `beforeEach`/`afterEach`) written as annotation steps. The format is **experimental**: use it when the flows will live next to the screens they test, and check each file before you rely on it.

```bash
probe migrate maestro .maestro/ --format annotations --output lib/probe_tests/
dart run build_runner build      # writes tests/generated/probe_tests/*.probe
```

Put the output under `lib/` of a package that depends on `flutter_probe_annotation` and `flutter_probe_gen` (the builder reads `lib/<name>.dart`). A flow `checkout.yaml` becomes `checkout.dart`, with a class named `CheckoutFlow`:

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
        // TODO(migrate): tap at 50%,50%
        GoBack(),
      ],
    ),
  ],
)
class CheckoutFlow {}
```

- **What it is made from.** The migration converts the flow to ProbeScript exactly as it does for `.probe` output, lints that ProbeScript, and then writes it as annotation steps. The summary, the report (`--report`) and the exit code are the same; the lint line numbers refer to that ProbeScript.
- **Steps with no annotation form.** Some ProbeScript has no annotation class or field yet (the productions listed in `probe_gen/test/grammar_exclusions.txt`: a tap at a screen point, `scroll ... until`, `swipe ... over N percent`, `repeat while`, `if platform`, `wait until idle`, ...). Such a step is never dropped: it stays in the Dart as a `// TODO(migrate):` comment that quotes the step, and the migration prints a warning that names the missing form. The summary counts these under `annotation-gap`, next to the usual TODO categories. `close keyboard` is also left as a TODO comment. The generated `.probe` lacks those steps until you write them or the DSL gains the form.
- **Checked offline.** The tests of the migration run `dart analyze` over the generated Dart against `flutter_probe_annotation`, and a fixture of a migrated flow goes through the `flutter_probe_gen` builder test, so the output compiles and generates lintable `.probe`.
- **Nothing else changes.** Without `--format` the command writes `.probe` files as before. The `migrate_maestro` MCP tool takes the same `format` argument.

## Cross-language validation

Every fixture used by `flutter_probe_gen`'s test suite is also parsed by
the Go-side ProbeScript parser in CI
(`internal/parser/golden_integration_test.go`). If the Dart emitter
produces output the Go parser can't accept, the Go test fails — bugs in
the emitter are caught immediately rather than at user runtime.
