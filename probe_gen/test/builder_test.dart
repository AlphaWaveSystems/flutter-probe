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
}
