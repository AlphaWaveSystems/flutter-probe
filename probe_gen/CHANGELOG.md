# Changelog

## 0.35.0 - 2026-12-08

- **Version number:** this package takes the version of the FlutterProbe CLI release in which it changes. A 0.10.0 was prepared but never published (pub.dev has 0.9.9 as the previous release), and the number follows the CLI release, so the version after 0.9.9 is 0.35.0.

- **Behaviour change: the build fails where it used to succeed.** An unresolved step (a misspelled `Tapp(...)`, an unknown step or selector, a missing import), a value the grammar cannot express (FP-220, FP-222), two `@ProbeSuite` in one file that set the same hook, and a `Repeat(0)` now stop `build_runner` with an error that names the annotation and the element. Before, `build_runner` exited 0 and wrote an empty `test "unnamed"` or a line the parser rejects. If a project builds today with a typo in an annotation, it will fail with 0.35.0 until the annotation is fixed; that is the point. The full list is below.
- **Release note:** 0.9.9 on pub.dev is from 2026-05-13 and every change listed below is newer, so a project on `^0.9.9` has none of it. **To upgrade, change both lines in the project's pubspec to `flutter_probe_annotation: ^0.35.0` and `flutter_probe_gen: ^0.35.0`** (`^0.9.9` allows 0.9.x only and will not take 0.35.0). This version needs `flutter_probe_annotation` 0.35.x, never older than 0.35.0 (`>=0.35.0 <0.36.0`), because the generator writes classes that 0.9.9 does not have.


- **Added (FP-242):** the emitter writes the new forms of `flutter_probe_annotation` (see its changelog) and validates their values: percent points from 0 to 100, `times` 2 to 50 and `everyMs` 1 to 10000 on repeated taps, `startPercent` and `distancePercent` 1 to 100, a swipe between two points of one unit, `Erase` 1 to 100, a font scale factor 0.5 to 3.0, `withinPercent` above 0 up to 100, the platform `android` or `ios`, a cap of 1 or more on `Repeat`, a header written `Name: value`, a route of at least one waypoint with latitude -90 to 90 and longitude -180 to 180. A point inside a widget takes percent only. Every string the new forms write goes through the same escaping as the older ones. Two new golden fixtures (`annotation_forms`, `annotation_forms_edges`) are parsed by the strict parser in the repository's `TestProbeGenGoldensLint` and `TestProbeGenAnnotationForms*`, which check that each line reads back as the step it was written for. `test/grammar_exclusions.txt` is empty: every grammar production is mapped in `test/grammar_annotation_map.txt`.

- **Added (FP-262):** `ForegroundApp()` emits `bring the app to the foreground`.

- **Added (FP-227):** every generated block (test, recipe, hook, composite test) gets a `# Source: lib/<file>.dart:<line>` comment above it with the line of the annotation, or of the `ProbeTest(...)` / `ProbeRecipe(...)` inside a `@ProbeSuite` `tests:` / `recipes:` list; suite hooks and tests not written as plain calls in the list point to the `@ProbeSuite` line. `probe test` uses it to name the Dart line of a failed test. The file header is unchanged. The source is parsed once per annotated file (no resolution) and matched to the analyzer's annotations by order and type; when they disagree (an annotation in a `part` file), no line is written and the output is as before. Goldens updated; new `test/source_map_test.dart`.

- **Added (FP-226):** a `shared_keys` golden fixture and tests: an id read from a `const` (same file or another file) is written as its value; a renamed or misspelled const fails the build with no `.probe` file written; a plain string id still builds. No emitter change.
- **Added (FP-224):** the emitter writes the 44 new step classes, the `L10nSel` selector, `ProbeSuite(uses:)` and the `selected`, `filled` and `empty` see states of `flutter_probe_annotation` (see its changelog). `Optional` and `Within` render the wrapped step into one line and append the modifier; they refuse a step the grammar does not allow it on. New values the grammar cannot express (empty operands, a one-alternative any-of, a bad response method or status, `auto` for `SeeAppearance`) fail the build with the annotation, step and value named. Six new golden fixtures (`webview_native`, `system_dialogs`, `modifiers_retry`, `ai_and_values`, `response_perf`, `l10n_and_settings`) are parsed by the strict parser in the repository's `TestProbeGenGoldensLint`. Forms still without an annotation are listed in `test/grammar_exclusions.txt`.
- **Fixed:** `If('#id')` writes `if #id appears` (a widget id, checked like every other id) instead of the text condition `if "#id" appears`; an id that cannot be written (`If('#a b')`) fails the build.
- **Added:** a build warning, naming the annotation and the element, for an annotation the generator ignores: a `@ProbeSuite`, `@ProbeTest`, `@ProbeRecipe` or `@ProbeCompositeTest` on a method, field, getter or constructor of a class, and a step used as an annotation (`@Tap(...)`).
- **Fixed:** tests are written in the order of the annotations in the source file (the analyzer lists classes before functions before variables, so a function annotated first was written last).
- **Fixed:** two `@ProbeSuite` in one file that set the same hook fail the build; the hook was written twice and ran twice around every test of the file. Suites with different hooks are unaffected.
- **Added (FP-233):** a `press_keys` golden fixture covers `Press` for the eight keys, `enter` and `home`; the emitter test rejects `Press('Enter')` and `Press('')`. No emitter change: `Press` was already written and validated here.
- **Fixed:** values the grammar cannot express fail the build with an error naming the annotation, the block, the step and the value, instead of writing a line the parser rejects or misreads: an `#id` with a space, an empty id or a leading digit; `Repeat(-1)` and `Repeat(0)`; a tag with a space, empty or with a second `@`; a carriage return or other control character in a text; an unknown `Press` key; a non-finite or out-of-range `WaitFor`, `SetLocation` or `Mock` status; a `Store` variable, recipe parameter, device alias or `Examples` column that is not a name; a recipe name that cannot be called; an empty test name; a `RunDart` line with a `<` outside a string or an unterminated string; a `Field` or `Tap`-family step with no target (was `"<unknown>"`); an `Examples` row with the wrong number of cells.
- **Fixed:** a newline in a text is written as `\n` and a tab as `\t` (a raw newline split the line and broke the file).
- **Fixed:** every `Examples` cell is written quoted. Unquoted, a cell with a space (`Invalid credentials`), an `@` (`a@b.com`) or no text split into several cells or vanished when the parser read the row.
- **Fixed:** a composite test body holding a step other than `OnDevice` or `Sync`, or an `OnDevice` with an empty alias, is an error; it was dropped without a word.
- A single leading `@` on a tag is accepted and dropped (`'@smoke'` gives `@smoke`, not `@@smoke`).
- **Fixed:** an unresolved step (for example `Tapp(...)`), an unknown step type or selector, or a missing import fails the build with an error naming the annotation and element; no empty or partial `.probe` file is written for it.
- **Fixed:** `See` with a state and `containing` emits two assertions (state, then `contains`); `WaitForNetworkIdle` emits `wait for network idle`. Both lines were rejected by the parser.
- **Fixed:** `Examples` (inline table and CSV `source:`) is emitted as `with examples:` at column 0 after the test body. Indented, the parser read the rows as steps and `probe lint` failed.
- The pubspec `description` is shorter (under 180 characters, as pub.dev asks).

## 0.9.9 - 2026-05-13

- **`DeliverSignal` emitter** — renders `deliver signal "name" ["value"]` for the new
  `DeliverSignal` annotation step. Omits the value argument when it equals the default
  `"true"`.
- New golden fixture `signal_delivery.probe.golden` verifying emitter output for both
  default-value and explicit-value signal delivery steps.

## 0.9.8 - 2026-05-12

- Version bump to match CLI v0.9.8. No builder or emitter changes in this release.

## 0.9.7 - 2026-05-12

### Added

- **3 new emitter cases** for `EnrollBiometric`, `BiometricMatch`,
  `BiometricNoMatch` — translate the corresponding Dart step classes
  to `enroll biometric`, `biometric match`, and `biometric no match`
  ProbeScript lines. New `biometric_auth` golden fixture exercises
  the happy-path (Face ID match) and unhappy-path (no-match) flows.

## 0.9.6 - 2026-05-12

### Fixed

- **`Mock` path is now quoted** in the emitted `when the app calls ...`
  line. Previously the path was unquoted, so the Go lexer split on `/`
  and the parser recorded only the first IDENT segment — `Mock(path:
  '/api/products')` silently became `/api`. Now emits `when the app
  calls GET "/api/products"` which round-trips correctly.
- **`See` state/containing/matching suffixes compose additively.**
  `See('x', state: SeeState.enabled, containing: 'y')` previously
  emitted only `see "x" contains "y"` (state silently dropped). Now
  emits `see "x" is enabled contains "y"` — all suffixes coexist as
  the parser supports.

### Added

- **`@ProbeCompositeTest` emission** — new `emitCompositeTest` walks
  `devices`, `OnDevice` groups, and `Sync` barriers, producing the
  standard `composite test` / `devices` / `<alias>:` / `sync` block
  layout.
- **`See.id` / `See.selector` rendering** — the emitter now reads the
  optional `id` and `selector` fields on `See`/`DontSee` and renders
  the appropriate target form. Text remains the default when no id
  or selector is provided.
- **`WaitUntil.idAppears` / `.idDisappears` rendering** — emits
  unquoted `#key` (selector form) when the DSL's `byId` flag is set.
- **6 new golden fixtures** in `probe_gen/test/fixtures/`:
  `mock_and_call`, `see_states`, `composite_chat`, `wait_variants`,
  `examples_inline`, `kitchen_sink`. The kitchen sink fixture
  exercises one of every step, selector kind, and control-flow
  construct. Every fixture round-trips through the Go-side parser
  via `internal/parser/golden_integration_test.go`.

### Changed

- **Emitter is no longer coupled to enum declaration order.**
  `_direction`, `_httpMethod`, and the `See` state name lookup now
  read the enum constant identifier (`_name` field) rather than
  indexing into a hard-coded array by `.index`. Reordering or
  inserting values in `Direction`, `HttpMethod`, or `SeeState` no
  longer silently corrupts emitted ProbeScript.

## 0.9.5 - 2026-05-12

- Version bump to match CLI v0.9.5. No annotation API changes.

## 0.9.4 - 2026-05-09

- Version bump to match CLI v0.9.4. No annotation API changes.

## 0.9.3 - 2026-05-09

- Initial release.
- `ProbeBuilder` reads `@ProbeSuite` / `@ProbeTest` / `@ProbeRecipe`
  annotations from the
  [flutter_probe_annotation](https://pub.dev/packages/flutter_probe_annotation)
  package and emits ProbeScript `.probe` files into `tests/generated/`.
- Cheap source-text pre-check skips files with no annotations so the
  builder is safe to apply to a whole `lib/` tree.
- Full coverage of all 31 ProbeScript action verbs, all 6 selector kinds,
  hooks (`beforeEach`, `afterEach`, `beforeAll`, `afterAll`, `onFailure`),
  loops (`Repeat`), conditionals (`If`/`otherwise`), recipes with named
  parameters, data-driven `Examples`, HTTP mocks, and inline Dart blocks.
- Cross-language verification: the generated `.probe` files are
  validated by FlutterProbe's Go-side parser via a CI integration test.
