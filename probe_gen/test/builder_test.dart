/// Golden tests for [ProbeBuilder] — runs the builder against in-memory
/// Dart sources and compares the emitted `.probe` output to a checked-in
/// expected string.
library;

import 'dart:io';

import 'package:build/build.dart';
import 'package:build_test/build_test.dart';
import 'package:build/build.dart' show BuilderOptions;
import 'package:flutter_probe_gen/builder.dart';
import 'package:test/test.dart';

void main() {
  // Annotation package source — bridged into the test asset graph so the
  // analyzer can resolve `package:flutter_probe_annotation/...` imports
  // appearing in fixture files.
  Future<Map<String, String>> annotationPackageAssets() async {
    final dir = Directory('../probe_annotation');
    final assets = <String, String>{};
    await for (final entity in dir.list(recursive: true)) {
      if (entity is File && entity.path.endsWith('.dart')) {
        final relative = entity.path.replaceFirst('../probe_annotation/', '');
        if (relative.startsWith('lib/')) {
          assets['flutter_probe_annotation|$relative'] =
              await entity.readAsString();
        }
      }
    }
    return assets;
  }

  Future<void> runGolden(String fixtureName) async {
    final annotation = await annotationPackageAssets();
    await testBuilder(
      probeBuilder(BuilderOptions.empty),
      {
        ...annotation,
        'pkg|lib/$fixtureName.dart':
            await File('test/fixtures/$fixtureName.dart').readAsString(),
      },
      outputs: {
        'pkg|tests/generated/$fixtureName.probe':
            await File('test/fixtures/$fixtureName.probe.golden')
                .readAsString(),
      },
      rootPackage: 'pkg',
    );
  }

  test('emits a basic test from @ProbeSuite',
      () => runGolden('login_screen'));

  test('emits hooks from @ProbeSuite',
      () => runGolden('suite_with_hooks'));

  test('emits recipes and recipe invocations',
      () => runGolden('recipe_and_call'));

  test('emits loops and conditionals with nested bodies',
      () => runGolden('loops_and_conditionals'));

  test('quotes Mock path and emits CallHttp correctly',
      () => runGolden('mock_and_call'));

  test('composes See state/contains/matching suffixes additively',
      () => runGolden('see_states'));

  test('emits every wait variant including id-based',
      () => runGolden('wait_variants'));

  test('emits inline Examples table',
      () => runGolden('examples_inline'));

  test('emits composite test with devices, OnDevice blocks, and Sync barriers',
      () => runGolden('composite_chat'));

  test('kitchen sink — one of every step + selector + control flow',
      () => runGolden('kitchen_sink'));

  test('biometric auth (Face ID / Touch ID / fingerprint)',
      () => runGolden('biometric_auth'));

  test('escapes newlines, tabs, quotes and quotes every examples cell',
      () => runGolden('escaping'));

  test('webview and native steps', () => runGolden('webview_native'));

  test('system dialog steps', () => runGolden('system_dialogs'));

  // The Dart is what `probe migrate maestro --format annotations` writes for
  // internal/migrate/testdata/annotations/checkout.yaml (a Go test keeps the
  // two identical); steps with no annotation form are TODO comments in it.
  test('compiles and generates the output of probe migrate maestro --format annotations',
      () => runGolden('maestro_checkout'));

  test('the forms the grammar had and the annotations did not (FP-242)',
      () => runGolden('annotation_forms'));

  test('the new forms at their boundaries, with quotes and next to modifiers (FP-242)',
      () => runGolden('annotation_forms_edges'));

  test('press emits the eight keys, enter and home',
      () => runGolden('press_keys'));

  test('optional, within, retry, any-of and the new see states',
      () => runGolden('modifiers_retry'));

  test('AI steps, value assertions, fail and store text',
      () => runGolden('ai_and_values'));

  test('backend response, request and performance steps',
      () => runGolden('response_perf'));

  test('l10n selector, use imports, language and device settings',
      () => runGolden('l10n_and_settings'));
  test('If("#id") writes an id condition; tests keep the source order',
      () => runGolden('source_order_and_id_conditions'));

  test('ids can come from one shared const (FP-226)',
      () => runGolden('shared_keys'));

  // A screen whose tests read their ids from a keys file, as an app does when
  // its widgets are built with `ValueKey(LoginKeys.email)`.
  const keysFile = """
abstract final class LoginKeys {
  static const email = 'email_field';
  static const submit = 'submit_button';
}
""";
  String screenUsing(String emailConst) => """
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';
import 'login_keys.dart';

@ProbeSuite(
  name: 'Login',
  tests: [
    ProbeTest('types an email', steps: [
      Tap(id: LoginKeys.$emailConst),
      Tap(id: LoginKeys.submit),
    ]),
  ],
)
class LoginScreen {}
""";

  Future<TestBuilderResult> buildScreen(
      String keys, String screen, List<String> severe,
      {Map<String, Object>? outputs}) async {
    final annotation = await annotationPackageAssets();
    return testBuilder(
      probeBuilder(BuilderOptions.empty),
      {
        ...annotation,
        'pkg|lib/login_keys.dart': keys,
        'pkg|lib/login_screen.dart': screen,
      },
      outputs: outputs,
      rootPackage: 'pkg',
      onLog: (r) {
        if (r.level.value >= 1000) severe.add(r.message);
      },
    );
  }

  test('an id read from a const in another file is written as that id',
      () async {
    final severe = <String>[];
    final result = await buildScreen(keysFile, screenUsing('email'), severe,
        outputs: {
          'pkg|tests/generated/login_screen.probe': decodedMatches(allOf(
            contains('  tap #email_field\n'),
            contains('  tap #submit_button\n'),
          )),
        });
    expect(severe, isEmpty);
    expect(result.succeeded, isTrue);
  });

  // The "rename breaks the build" case: the keys file renames `email`, the
  // test still reads `LoginKeys.email`, and the build fails with no .probe file
  // written, where a plain string 'email_field' would keep building.
  test('renaming a const key breaks the build, no .probe file is written',
      () async {
    final severe = <String>[];
    final renamed = keysFile.replaceFirst('email =', 'emailAddress =');
    final result = await buildScreen(renamed, screenUsing('email'), severe);
    expect(result.succeeded, isFalse);
    expect(result.outputs, isEmpty);
    expect(severe.join('\n'), contains('ProbeSuite'));
  });

  test('a misspelled const key (emailFieldd) fails the build', () async {
    final severe = <String>[];
    final result =
        await buildScreen(keysFile, screenUsing('emailFieldd'), severe);
    expect(result.succeeded, isFalse);
    expect(result.outputs, isEmpty);
    expect(severe, isNotEmpty);
  });

  test('a plain misspelled string id still builds (the string is not bound)',
      () async {
    // The documented limit: only a const key is bound to a widget key.
    final severe = <String>[];
    final result = await buildScreen(
        keysFile,
        screenUsing('email').replaceFirst(
            'Tap(id: LoginKeys.email)', "Tap(id: 'email_fieldd')"),
        severe);
    expect(severe, isEmpty);
    expect(result.succeeded, isTrue);
  });

  test('skips files with no FlutterProbe annotations', () async {
    final annotation = await annotationPackageAssets();
    await testBuilder(
      probeBuilder(BuilderOptions.empty),
      {
        ...annotation,
        'pkg|lib/plain_widget.dart': '''
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

// No annotations — builder should produce no output.
class PlainWidget {}
''',
      },
      // Empty `outputs` means we expect zero generated files.
      outputs: const {},
      rootPackage: 'pkg',
    );
  });

  Future<List<String>> severeLogs(String source) async {
    final annotation = await annotationPackageAssets();
    final severe = <String>[];
    final result = await testBuilder(
      probeBuilder(BuilderOptions.empty),
      {...annotation, 'pkg|lib/bad.dart': source},
      rootPackage: 'pkg',
      onLog: (r) {
        if (r.level.value >= 1000) severe.add(r.message);
      },
    );
    // Nothing may be written for a failed annotation.
    expect(result.succeeded, isFalse);
    expect(result.outputs, isEmpty);
    return severe;
  }

  test('an unresolved step (Tapp) fails the build and names the annotation',
      () async {
    final logs = await severeLogs('''
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeTest(name: 'bad', steps: [Open(), Tapp(TextSel('Go'))])
void bad() {}
''');
    expect(logs, isNotEmpty);
    expect(logs.join('\n'), contains('ProbeTest'));
    expect(logs.join('\n'), contains('bad'));
  });

  test('a failed annotation in a suite writes no output', () async {
    final logs = await severeLogs('''
import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(tests: [ProbeTest(name: 'a', steps: [Open(), Nope()])])
class S {}
''');
    expect(logs, isNotEmpty);
  });

  Future<List<String>> warnings(String source) async {
    final annotation = await annotationPackageAssets();
    final warned = <String>[];
    final result = await testBuilder(
      probeBuilder(BuilderOptions.empty),
      {...annotation, 'pkg|lib/warn.dart': source},
      rootPackage: 'pkg',
      onLog: (r) {
        if (r.level.value >= 900 && r.level.value < 1000) {
          warned.add(r.message);
        }
      },
    );
    expect(result.succeeded, isTrue);
    return warned;
  }

  const warnImp =
      "import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';\n";

  test('a @ProbeTest on a method is ignored with a warning that names it',
      () async {
    final logs = await warnings('''
${warnImp}class Screen {
  @ProbeTest('on a method', steps: [Open()])
  void check() {}
}

@ProbeTest('top level', steps: [Open()])
void ok() {}
''');
    expect(logs, hasLength(1));
    expect(logs.single, contains('@ProbeTest'));
    expect(logs.single, contains('Screen.check'));
    expect(logs.single, contains('ignored'));
    expect(logs.single, contains('lib/warn.dart'));
  });

  test('a @ProbeSuite on a field and a constructor warns for each', () async {
    final logs = await warnings('''
${warnImp}class Screen {
  @ProbeSuite(tests: [])
  Screen();

  @ProbeRecipe('r', steps: [Open()])
  final int field = 1;
}
''');
    expect(logs, hasLength(2));
    expect(logs.join('\n'), contains('@ProbeSuite'));
    expect(logs.join('\n'), contains('@ProbeRecipe'));
  });

  test('a step used as an annotation is ignored with a warning', () async {
    final logs = await warnings('''
${warnImp}@Tap(text: 'x')
@ProbeTest('real', steps: [Open()])
class Screen {}
''');
    expect(logs, hasLength(1));
    expect(logs.single, contains('@Tap'));
    expect(logs.single, contains('Screen'));
    expect(logs.single, contains('step, not a test'));
  });

  test('annotations the generator uses and other annotations do not warn',
      () async {
    final logs = await warnings('''
${warnImp}@ProbeTest('real', steps: [Open()])
@deprecated
class Screen {
  @override
  String toString() => 'x';
}
''');
    expect(logs, isEmpty);
  });

  test('a hook written by two suites in one file fails the build', () async {
    final logs = (await severeLogs('''
${warnImp}@ProbeSuite(beforeEach: [Open()], tests: [ProbeTest('a', steps: [Open()])])
class A {}

@ProbeSuite(beforeEach: [Open()], tests: [ProbeTest('b', steps: [Open()])])
class B {}
''')).join('\n');
    expect(logs, contains('ProbeSuite'));
    expect(logs, contains('"before each test" hook'));
    expect(logs, contains('already written'));
  });

  test('two suites with different hooks in one file are accepted', () async {
    final annotation = await annotationPackageAssets();
    final result = await testBuilder(
      probeBuilder(BuilderOptions.empty),
      {
        ...annotation,
        'pkg|lib/two.dart': '''
${warnImp}@ProbeSuite(beforeEach: [Open()], tests: [ProbeTest('a', steps: [Open()])])
class A {}

@ProbeSuite(afterEach: [Close()], tests: [ProbeTest('b', steps: [Open()])])
class B {}
''',
      },
      rootPackage: 'pkg',
    );
    expect(result.succeeded, isTrue);
  });

  // Values the grammar cannot express fail the build with a message that names the annotation, the block, the step and the value.
  const imp =
      "import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';\n";
  String stepTest(String step) =>
      "$imp@ProbeTest('bad', steps: [Open(), $step])\nvoid bad() {}\n";
  final rejected = <String, List<String>>{
    // Repeat counts
    stepTest('Repeat(-1, body: [Open()])'): ['ProbeTest', 'Repeat', 'times is -1'],
    stepTest('Repeat(0)'): ['Repeat', 'times is 0'],
    // An If condition that starts with # is an id
    stepTest("If('#has space')"): ['If', 'id "has space"'],
    stepTest("If('#')"): ['If', 'id ""'],
    stepTest("If('#1abc')"): ['If', 'id "1abc"'],
    // Ids with spaces, empty ids, ids the lexer reads as a comment or splits
    stepTest("Tap(id: 'has space')"): ['Tap', 'id "has space"'],
    stepTest("Tap(id: '')"): ['Tap', 'id ""'],
    stepTest("Tap(id: '1abc')"): ['Tap', 'id "1abc"'],
    stepTest("Tap(id: 'a--b')"): ['Tap', 'id "a--b"'],
    stepTest("Tap(selector: IdSel('a b'))"): ['Tap', 'id "a b"'],
    stepTest("Tap(selector: Field(id: 'a b'))"): ['Tap', 'id "a b"'],
    stepTest("See.id('a b')"): ['See', 'id "a b"'],
    stepTest("WaitUntil.idAppears('a b')"): ['WaitUntil', 'id "a b"'],
    stepTest("Tap(selector: TypeSel('Elevated Button'))"):
        ['Tap', 'widget type "Elevated Button"'],
    // Text a string cannot hold
    stepTest("Type('a\\rb')"): ['Type', 'control character U+000D'],
    stepTest("Log('a\\u0000b')"): ['Log', 'control character U+0000'],
    stepTest("Tap(text: 'a\\rb')"): ['Tap', 'U+000D'],
    // Words
    stepTest("Store('v', as: 'my var')"): ['Store', 'variable name "my var"'],
    stepTest("Store('v', as: '')"): ['Store', 'variable name ""'],
    stepTest("Press('back')"): ['Press', '"back" is not a key'],
    stepTest("Press('Enter')"): ['Press', '"Enter" is not a key'],
    stepTest("Press('')"): ['Press', '"" is not a key'],
    stepTest("Rotate('side ways')"): ['Rotate', 'orientation "side ways"'],
    // Numbers
    stepTest('WaitFor.duration(-1)'): ['WaitFor', 'seconds is -1.0'],
    stepTest('WaitFor.duration(double.infinity)'): ['WaitFor', 'not a number'],
    stepTest('SetLocation(91, 0)'): ['SetLocation', 'lat is 91.0'],
    stepTest('SetLocation(0, -181)'): ['SetLocation', 'lng is -181.0'],
    stepTest("Mock(method: HttpMethod.get, path: '/a', status: 99)"):
        ['Mock', 'status 99'],
    // Dart code the lexer cannot read
    stepTest("RunDart('List<int> a = [];')"): ['RunDart', 'line 1', '"<"'],
    stepTest("RunDart('ok();\\nfinal a = \"x;')"): ['RunDart', 'line 2', 'closing'],
    // Recipe calls
    stepTest("RecipeStep('Log in!')"): ['RecipeStep', 'recipe name "Log in!"'],
    stepTest("RecipeStep('log  in')"): ['RecipeStep', 'recipe name "log  in"'],
    // Tags and names
    "$imp@ProbeTest('bad', tags: ['has space'], steps: [Open()])\nvoid bad() {}\n":
        ['ProbeTest', 'tag "has space"'],
    "$imp@ProbeTest('bad', tags: [''], steps: [Open()])\nvoid bad() {}\n":
        ['tag ""'],
    "$imp@ProbeTest('bad', tags: ['@@x'], steps: [Open()])\nvoid bad() {}\n":
        ['tag "@@x"'],
    "$imp@ProbeTest('  ', steps: [Open()])\nvoid bad() {}\n": ['name'],
    "$imp@ProbeTest('a\\rb', steps: [Open()])\nvoid bad() {}\n":
        ['U+000D'],
    "$imp@ProbeRecipe('log in!', steps: [Open()])\nvoid bad() {}\n":
        ['ProbeRecipe', 'recipe name "log in!"'],
    "$imp@ProbeRecipe('log in', params: ['a b'], steps: [Open()])\nvoid bad() {}\n":
        ['ProbeRecipe', 'parameter "a b"'],
    // Examples
    "$imp@ProbeTest('bad', steps: [Open()], examples: Examples(headers: ['a b'], rows: [['x']]))\nvoid bad() {}\n":
        ['Examples', 'column name "a b"'],
    "$imp@ProbeTest('bad', steps: [Open()], examples: Examples(headers: ['a', 'b'], rows: [['x']]))\nvoid bad() {}\n":
        ['Examples', 'row 1 has 1 cells but the table has 2 columns'],
    // Steps added since 0.9.x
    stepTest('Optional(Open())'): ['Optional', 'Open cannot be optional'],
    stepTest("Optional(TapNative('x'))"): ['Optional', 'TapNative cannot be optional'],
    stepTest("Within(RecipeStep('log in'), seconds: 3)"):
        ['Within', 'RecipeStep cannot have a time budget'],
    stepTest("Within(Retry(2), seconds: 3)"): ['Within', 'Retry cannot have a time budget'],
    stepTest("Within(Optional(Tap(text: 'x')), seconds: 3)"):
        ['Within', 'Optional cannot have a time budget'],
    stepTest("Within(Open(), seconds: 0)"): ['Within', 'above 0'],
    stepTest("Within(Repeat(2, body: [Open()]), seconds: 3)"): ['Repeat cannot have'],
    stepTest('Retry(0)'): ['Retry', 'times is 0'],
    stepTest("SeeAnyOf(['only one'])"): ['SeeAnyOf', 'at least two alternatives'],
    stepTest("WaitUntilAnyOf(['a', ''])"): ['WaitUntilAnyOf', 'alternative is empty'],
    stepTest("TapInWebView(text: '')"): ['TapInWebView', 'text is empty'],
    stepTest("TapInWebView(css: '#a', page: '')"): ['TapInWebView', 'page name is empty'],
    stepTest("StoreWebViewText('#t', as: 'my var')"): ['StoreWebViewText', 'variable name "my var"'],
    stepTest("TypeNative('x', into: '')"): ['TypeNative', 'into is empty'],
    stepTest("TapSystemDialog('')"): ['TapSystemDialog', 'text is empty'],
    stepTest("SeeSystemDialog(title: '')"): ['SeeSystemDialog', 'title is empty'],
    stepTest("ReadWithAi('code', into: 'a b')"): ['ReadWithAi', 'variable name "a b"'],
    stepTest("WaitForResponse('/a', status: 700)"): ['WaitForResponse', 'status 700'],
    stepTest("WaitForResponse('/a', method: 'fetch')"): ['WaitForResponse', 'method "fetch"'],
    stepTest("WaitForResponse('')"): ['WaitForResponse', 'path is empty'],
    stepTest("SeeResponse.belowMs('/a', 0)"): ['SeeResponse', 'above 0'],
    stepTest("SeeResponse.jsonExists('/a', '')"): ['SeeResponse', 'jsonPath is empty'],
    stepTest("StoreResponse('/a', 'x', as: '1a')"): ['StoreResponse', 'variable name "1a"'],
    stepTest("SeeMetric(Metric.cpu, -1)"): ['SeeMetric', 'limit is -1'],
    stepTest("SeeAppearance(Appearance.auto)"): ['SeeAppearance', '"auto" is not an appearance'],
    stepTest("BackgroundApp(seconds: 601)"): ['BackgroundApp', 'seconds is 601'],
    stepTest("SetLanguage('')"): ['SetLanguage', 'language is empty'],
    stepTest("Tap(selector: L10nSel(''))"): ['Tap', 'empty key'],
    "$imp@ProbeSuite(uses: [''])\nclass U {}\n": ['ProbeSuite', 'use path is empty'],
    // Forms added for FP-242
    stepTest("SetOrientation('sideways')"): ['SetOrientation', 'orientation "sideways"'],
    stepTest('SetFontScale.factor(5)'): ['SetFontScale', 'factor is 5.0'],
    stepTest("SetFontScale.category('')"): ['SetFontScale', 'category is empty'],
    stepTest("StartRecording('')"): ['StartRecording', 'name is empty'],
    stepTest("UnsetPermission('')"): ['UnsetPermission', 'name is empty'],
    stepTest('Erase(0)'): ['Erase', 'count is 0'],
    stepTest('Erase(101)'): ['Erase', 'count is 101'],
    stepTest('TapAt(ScreenPoint.percent(101, 0))'): ['TapAt', 'x is 101'],
    stepTest('TapAt(ScreenPoint.pixels(-1, 0))'): ['TapAt', 'x is -1'],
    stepTest('TapAt(ScreenPoint.pixels(1, 1), times: 1)'): ['TapAt', 'times is 1'],
    stepTest('TapAt(ScreenPoint.pixels(1, 1), times: 2, everyMs: 0)'):
        ['TapAt', 'everyMs is 0'],
    stepTest('TapAt(ScreenPoint.pixels(1, 1), everyMs: 50)'):
        ['TapAt', 'everyMs needs times'],
    stepTest('SwipeBetween(ScreenPoint.percent(1, 1), ScreenPoint.pixels(1, 1))'):
        ['SwipeBetween', 'same unit'],
    stepTest('SwipeBetween(ScreenPoint.pixels(1, 1), ScreenPoint.pixels(2, 2), overMs: 0)'):
        ['SwipeBetween', 'overMs is 0'],
    stepTest("Tap(text: 'x', at: ScreenPoint.pixels(1, 1))"): ['Tap', 'percent only'],
    stepTest('Swipe.up(startPercent: 10)'): ['Swipe', 'startPercent needs an on'],
    stepTest("Swipe.up(on: TextSel('a'), startPercent: 0)"): ['Swipe', 'startPercent is 0'],
    stepTest("Swipe.up(on: TextSel('a'), distancePercent: 101)"):
        ['Swipe', 'distancePercent is 101'],
    stepTest("Scroll.down(until: TypeSel('Foo'))"): ['Scroll', 'until takes a text or an id'],
    stepTest("Open(appId: '')"): ['Open', 'appId is empty'],
    stepTest("Kill(appId: '')"): ['Kill', 'appId is empty'],
    stepTest("ClearAppData(appId: '')"): ['ClearAppData', 'appId is empty'],
    stepTest("CompareScreenshot('a', withinPercent: 101)"):
        ['CompareScreenshot', 'withinPercent is 101'],
    stepTest("CompareScreenshot('a', withinPercent: 0)"):
        ['CompareScreenshot', 'above 0'],
    stepTest("Tap(text: 'a', times: 1)"): ['Tap', 'times is 1'],
    stepTest("Tap(text: 'a', everyMs: 50)"): ['Tap', 'everyMs needs times'],
    stepTest("Tap(text: 'a', times: 3, everyMs: 10001)"): ['Tap', 'everyMs is 10001'],
    stepTest("CompareScreenshot('a', against: '')"): ['CompareScreenshot', 'against is empty'],
    stepTest("WaitUntil.appears('a', matching: '')"): ['WaitUntil', 'matching is empty'],
    stepTest("If.platform('windows')"): ['If', 'platform "windows" is not android or ios'],
    stepTest("Repeat.whileAppears('x', maxTimes: 0)"): ['Repeat', 'maxTimes is 0'],
    stepTest("Repeat.untilAppears('')"): ['Repeat', 'target is empty'],
    stepTest("Mock(method: HttpMethod.get, path: '/a', afterSeconds: 0)"):
        ['Mock', 'afterSeconds is 0'],
    stepTest("CallHttp(method: HttpMethod.get, url: 'u', headers: ['no colon'])"):
        ['CallHttp', 'header "no colon"'],
    stepTest('Travel([])'): ['Travel', 'at least one waypoint'],
    stepTest('Travel([Waypoint(91, 0)])'): ['Travel', 'lat is 91.0'],
    stepTest('Travel([Waypoint(0, 0)], overSeconds: 0)'): ['Travel', 'overSeconds is 0'],
    stepTest("RecipeStep('a', named: {'bad name': 1})"): ['RecipeStep', 'argument name "bad name"'],
    stepTest("RecipeStep('a', named: {'x': true})"): ['RecipeStep', 'string or a number'],
    stepTest("Tap(selector: ScopedSel(TypeSel('X'), ScopeRelation.inside, TextSel('y')))"):
        ['Tap', 'ScopedSel takes a text or an id, not TypeSel'],
    stepTest('Optional(Travel([Waypoint(0, 0)]))'): ['Optional', 'Travel cannot be optional'],
    // Composite tests
    "$imp@ProbeCompositeTest(name: 'c', devices: [Device('a b')])\nclass C {}\n":
        ['ProbeCompositeTest', 'device alias "a b"'],
    "$imp@ProbeCompositeTest(name: 'c', devices: [Device('A', target: 'x\"y')])\nclass C {}\n":
        ['target "x"y"'],
    "$imp@ProbeCompositeTest(name: 'c', body: [OnDevice('a b', steps: [Open()])])\nclass C {}\n":
        ['device alias "a b"'],
    "$imp@ProbeCompositeTest(name: 'c', body: [Tap(text: 'x')])\nclass C {}\n":
        ['holds only OnDevice and Sync, found Tap'],
  };
  for (final entry in rejected.entries) {
    test('rejects: ${entry.value.join(' / ')}', () async {
      final logs = (await severeLogs(entry.key)).join('\n');
      for (final want in entry.value) {
        expect(logs, contains(want));
      }
    });
  }
}
