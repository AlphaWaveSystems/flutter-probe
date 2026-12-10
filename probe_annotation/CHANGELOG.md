# Changelog

## 0.35.0 - 2026-12-08

- **Version number:** this package takes the version of the FlutterProbe CLI release in which it changes. A 0.10.0 was prepared but never published (pub.dev has 0.9.9 as the previous release), and the number follows the CLI release, so the version after 0.9.9 is 0.35.0.

- **Release note:** 0.9.9 on pub.dev is from 2026-05-13 and every change listed below is newer, so a project on `^0.9.9` has none of it. **To upgrade, change the line in the project's pubspec to `flutter_probe_annotation: ^0.35.0`** (`^0.9.9` allows 0.9.x only and will not take 0.35.0); a project that uses `flutter_probe_gen` changes `flutter_probe_gen: ^0.9.9` to `^0.35.0` too. `flutter_probe_gen` 0.35.0 needs 0.35.x of this package, never older than 0.35.0. Backward compatible: no existing constructor changed meaning.


- **Added (FP-242):** the annotation forms for the 18 grammar productions that had none. Step classes: `PressDeviceKey(DeviceKey)`, `TapAt`, `DoubleTapAt`, `LongPressAt` (with `ScreenPoint.percent` / `ScreenPoint.pixels`), `SwipeBetween`, `SetDarkMode`, `SetOrientation`, `SetFontScale.factor` / `.category`, `ToggleAppearance`, `ToggleAirplaneMode`, `StartRecording`, `StopRecording`, `UnsetPermission`, `UnsetAllPermissions`, `WaitIdle`, `Erase`, `CopyText`, `Travel` (with `Waypoint`) (99 to 117 step classes). New named parameters: `state`, `at`, `times`, `everyMs` on `Tap` (`state` and `at` on `DoubleTap` and `LongPress`, `state` on `Clear`), `startPercent` and `distancePercent` on `Swipe`, `until` on `Scroll`, `matching` on `WaitUntil.appears` / `idAppears`, `appId` and `args` on `Open`, `appId` on `Kill` and `ClearAppData`, `inApp` on `OpenLink`, `of` on `TakeScreenshot` and `CompareScreenshot`, `against` and `withinPercent` on `CompareScreenshot`, `named` on `RecipeStep`, `headers` on `CallHttp`. `Mock` takes `afterSeconds` and has `Mock.networkFailure`; `HttpMethod` gains `patch`, `head`, `options` (added at the end, so the existing values keep their index). `If.platform`, `If.value`, `If.response`, `Repeat.whileAppears`, `untilAppears`, `whileValue`, `untilValue`. Selectors: `TextSel.exact`, `TextSel.regex` (`TextMode`), and `ScopedSel(target, ScopeRelation.x, anchor)` (12 selector classes). Backward compatible: no existing constructor changed meaning. Needs `flutter_probe_gen` from the same release to build the new forms.

- **Added (FP-262):** the step class `ForegroundApp()` (`bring the app to the foreground`). Backward compatible. Needs `flutter_probe_gen` from the same release to build it.
- **Docs (FP-226):** the README shows how to bind an id to a widget key with a shared `const` (`Tap(id: LoginKeys.email)`), so a renamed key breaks the build. No API change.
- **Added (FP-224):** 44 step classes for the ProbeScript forms added since 0.9.6 (54 to 98 step classes): `Optional`, `Within`, `Retry`, `SeeAnyOf`, `DontSeeAnyOf`, `WaitUntilAnyOf`; `TapInWebView`, `TypeInWebView`, `SeeInWebView`, `DontSeeInWebView`, `WaitUntilInWebView`, `StoreWebViewText`; `TapNative`, `TypeNative`, `SeeNative`, `DontSeeNative`; `TapSystemDialog`, `TypeSystemField`, `SeeSystemDialog`, `DontSeeSystemDialog`, `WaitSystemDialog`, `DismissSystemDialog`, `SignInSandboxTester`; `SeeWithAi`, `AssertNoDefects`, `ReadWithAi`, `AssertValue`, `Fail`, `StoreText`; `WaitForResponse`, `SeeResponse`, `StoreResponse`, `SeeRequests`, `ClearRecordedRequests`; `StartMeasuring`, `StopMeasuring`, `SeeMetric`; `SetLanguage`, `SetAppearance`, `SetAirplaneMode`, `SeeAppearance`, `ClearKeychain`, `BackgroundApp`, `AddMedia`. New selector `L10nSel(key)` (`l10n "key"`), new `ProbeSuite(uses: [...])` (`use "file"`), and `SeeState.selected`, `SeeState.filled` and `SeeState.empty`. Backward compatible. Needs `flutter_probe_gen` from the same release to build the new steps.
- **Changed (FP-233):** `Press(key)` is no longer `@Deprecated`: the runtime has `press <key>` for `tab`, `escape`, `backspace`, `space`, `up`, `down`, `left`, `right`, plus `press enter` and `press home`. Its doc comment lists the ten keys (it no longer mentions `press back`, which ProbeScript does not have; use `GoBack()`). Backward compatible.
- The pubspec `description` is shorter (under 180 characters, as pub.dev asks).

## 0.9.9 - 2026-05-13

- **`DeliverSignal(name, {value})` Step class** — emits `deliver signal "name" ["value"]`.
  Use to unblock any OS-level interaction not in the Flutter widget tree: push permission
  prompts, payment sheets, App Tracking Transparency, custom deep-link handlers, etc.

## 0.9.8 - 2026-05-12

- Version bump to match CLI v0.9.8. No annotation changes — biometric signal delivery is
  handled by the agent (`awaitBiometricResult`) and CLI; no new annotation steps needed.

## 0.9.7 - 2026-05-12

### Added

- **`EnrollBiometric`, `BiometricMatch`, `BiometricNoMatch` Step classes** —
  drive Face ID / Touch ID / fingerprint flows on iOS Simulator and
  Android emulator from annotation-authored tests. Skipped on physical
  devices with a warning. See https://flutterprobe.dev/probescript/annotations/#biometric-authentication-v097.

## 0.9.6 - 2026-05-12

### Added

- **`@ProbeCompositeTest`** — declare multi-device composite tests as
  annotations. Pair with `Device(alias, target: ...)` declarations,
  `OnDevice(alias, steps: [...])` per-device step groups, and
  `Sync(label)` cross-device barriers. The generated `.probe` block
  uses the standard `composite test` / `devices` / `sync` syntax that
  the CLI runner already understands.
- **`See.id(key)` / `See.selector(Selector)`** — target assertions by
  `ValueKey` or by rich selector (Ordinal, Below/Above/LeftOf/RightOf,
  InContainer, TypeSel). Same factories on `DontSee`. Previously,
  `See`/`DontSee` only accepted a literal text string — the parser
  always supported every selector kind but the DSL didn't expose it.
- **`WaitUntil.idAppears(key)` / `.idDisappears(key)`** — emit
  unquoted `wait until #key appears`, exercising the Go parser's
  WaitSelector branch. More reliable than text matching for widgets
  with stable `ValueKey`s.
- **Composable `See` suffixes** — `See('x', state: SeeState.enabled,
  containing: 'y')` now emits `see "x" is enabled contains "y"`
  (both suffixes present). Previously the second suffix silently
  overwrote the first.

### Changed

- **`Press` and `Pinch` are now `@Deprecated`** with a clear note —
  the Go-side parser has no `press` or `pinch` case and emitted text
  would be misparsed as a recipe call. They'll be re-enabled when
  runtime support lands. Use `GoBack()` in place of `Press('back')`.

## 0.9.5 - 2026-05-12

- Version bump to match CLI v0.9.5. No annotation API changes.

## 0.9.4 - 2026-05-09

- Version bump to match CLI v0.9.4. No annotation API changes.

## 0.9.3 - 2026-05-09

- Initial release.
- `@ProbeSuite`, `@ProbeTest`, `@ProbeRecipe` annotations for declaring
  ProbeScript tests directly on Flutter screen classes.
- Full step DSL covering all 31 ProbeScript action verbs (Tap, Type, See,
  Wait, Swipe, Scroll, Drag, Restart, Kill, ClearAppData, permissions,
  clipboard, location, screenshots, etc.).
- All 6 selector kinds (text, id, type, ordinal, positional, relational).
- Hooks: `beforeEach`, `afterEach`, `beforeAll`, `afterAll`, `onFailure`.
- Loops via `Repeat(times, body)`, conditionals via `If(condition, then, otherwise)`.
- Recipes with named parameters via `@ProbeRecipe`.
- Data-driven tests via `Examples` with column headers and rows.
- HTTP calls (`CallHttp`) and mocks (`Mock`).
- Inline Dart blocks via `RunDart(code)`.

Pair with `flutter_probe_gen` to emit `.probe` files at build time.
