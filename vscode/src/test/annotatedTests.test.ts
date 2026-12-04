import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import {
  enclosingBlock,
  findAnnotatedItems,
  findGeneratedBlockLine,
  findPackageRoot,
  generatedPathFor,
  generatedState,
  isInGeneratedFolder,
  maskComments,
  missingGenerator,
  parseSourceMap,
  planGeneratedLenses,
  REGENERATE_ARGS,
  REGENERATE_COMMAND,
  resolveInside,
  stringAt,
} from '../annotations/annotatedTests';

const LOGIN = `import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  name: 'Login',
  beforeEach: [Open()],
  tests: [
    ProbeTest('user can log in', tags: ['smoke'], steps: [
      Tap(id: 'email_field'),
      Type('alice@example.com'),
    ]),
    ProbeTest(
      "wrong password is refused",
      steps: [See('Invalid')],
    ),
  ],
  recipes: [
    ProbeRecipe('sign in', params: ['email'], steps: [Tap(text: 'Sign In')]),
  ],
)
class LoginScreen {}

@ProbeTest('standalone', steps: [Open()])
class Other {}

@ProbeCompositeTest(
  name: 'alice sends bob a message',
  devices: [Device('A', target: 'iPhone')],
  body: [],
)
class Chat {}
`;

test('finds the suite, its tests and recipe, a standalone test and a composite test, in file order with their lines', () => {
  const items = findAnnotatedItems(LOGIN);
  assert.deepEqual(
    items.map(i => [i.kind, i.name, i.line, i.annotation]),
    [
      ['suite', 'Login', 2, true],
      ['test', 'user can log in', 6, false],
      ['test', 'wrong password is refused', 10, false],
      ['recipe', 'sign in', 16, false],
      ['test', 'standalone', 21, true],
      ['composite', 'alice sends bob a message', 24, true],
    ]
  );
});

test('a mention in a comment, in a string, or as part of another name is not an annotation', () => {
  const src = [
    "// @ProbeTest('commented out', steps: [])",
    "/* @ProbeSuite(name: 'in block') */",
    "/* outer /* nested */ @ProbeTest('still comment') */",
    "const doc = 'use @ProbeTest(\"x\") to declare';",
    'class MyProbeTest { MyProbeTest() {} }',
    'final x = other.ProbeTest(1);',
    "@ProbeTest('real', steps: [])",
    'class A {}',
  ].join('\n');
  const items = findAnnotatedItems(src);
  assert.deepEqual(items.map(i => [i.kind, i.name, i.line]), [['test', 'real', 6]]);
});

test('a // inside a string is not a comment, so the annotation after it on the line is still found', () => {
  const src = "const u = 'http://example.com'; @ProbeTest('after url', steps: [])\nclass A {}";
  assert.deepEqual(findAnnotatedItems(src).map(i => i.name), ['after url']);
});

test('a name that is not a plain string literal has no name', () => {
  const src = [
    "@ProbeTest(kLoginName, steps: [])",
    "@ProbeTest('hello $user', steps: [])",
    "@ProbeSuite(tests: [])",
    "@ProbeTest(name: 'named arg', steps: [])",
    "@ProbeTest(steps: [Tap(text: 'x')], name: 'late name')",
  ].join('\n');
  assert.deepEqual(
    findAnnotatedItems(src).map(i => i.name),
    [undefined, undefined, undefined, 'named arg', 'late name']
  );
});

test('a name nested inside the steps is not taken for the name of the test', () => {
  const src = "@ProbeTest(steps: [Type('first positional of Type', into: Field(name: 'inner'))])";
  assert.equal(findAnnotatedItems(src)[0].name, undefined);
});

test('string literals: quotes, escapes, raw, triple quotes and interpolation', () => {
  assert.equal(stringAt("'it\\'s'", 0)?.value, "it's");
  assert.equal(stringAt('"a \\"b\\""', 0)?.value, 'a "b"');
  assert.equal(stringAt("r'a\\nb'", 0)?.value, 'a\\nb');
  assert.equal(stringAt("'''multi\nline'''", 0)?.value, 'multi\nline');
  assert.equal(stringAt("'cost: \\$5'", 0)?.value, 'cost: $5');
  assert.equal(stringAt("'cost: \\$5'", 0)?.interpolated, false);
  assert.equal(stringAt("'hi $name'", 0)?.interpolated, true);
  assert.equal(stringAt("'hi ${a.b}'", 0)?.interpolated, true);
  assert.equal(stringAt('x', 0), undefined);
  assert.equal(stringAt("'unterminated\nnext", 0)?.value, 'unterminated');
});

test('maskComments keeps every offset and line break', () => {
  const src = "a // c1\n/* b1\n b2 */ 'x // y' z\n";
  const masked = maskComments(src);
  assert.equal(masked.length, src.length);
  assert.equal(masked.split('\n').length, src.split('\n').length);
  assert.match(masked, /'x \/\/ y'/);
  assert.doesNotMatch(masked, /c1|b1|b2/);
});

test('a file without annotations has none', () => {
  assert.deepEqual(findAnnotatedItems('class A {}\n'), []);
  assert.deepEqual(findAnnotatedItems(''), []);
});

test('the generated file of a Dart source: tests/generated/<path under lib>.probe', () => {
  assert.equal(generatedPathFor('lib/screens/login.dart'), 'tests/generated/screens/login.probe');
  assert.equal(generatedPathFor('lib/login.dart'), 'tests/generated/login.probe');
  assert.equal(generatedPathFor('lib\\screens\\login.dart'), 'tests/generated/screens/login.probe');
  assert.equal(generatedPathFor('./lib/a.dart'), 'tests/generated/a.probe');
  assert.equal(generatedPathFor('test/widget_test.dart'), undefined);
  assert.equal(generatedPathFor('lib/readme.md'), undefined);
});

const GENERATED = `# Generated by flutter_probe_gen. Do not edit.
# Source: lib/screens/login.dart

# Source: lib/screens/login.dart:7
test "user can log in"
  @smoke
  open the app

# Source: lib/screens/login.dart:11
test "wrong \\"quoted\\" password"
  open the app

# Source: lib/screens/login.dart:16
recipe "sign in" (email)
  tap "Sign In"

# Source: lib/screens/login.dart:24
composite test "alice sends bob a message"
  devices
`;

test('finds the block of a test, a recipe and a composite test in the generated file (0-based line)', () => {
  assert.equal(findGeneratedBlockLine(GENERATED, 'test', 'user can log in'), 4);
  assert.equal(findGeneratedBlockLine(GENERATED, 'test', 'wrong "quoted" password'), 9);
  assert.equal(findGeneratedBlockLine(GENERATED, 'recipe', 'sign in'), 13);
  assert.equal(findGeneratedBlockLine(GENERATED, 'composite', 'alice sends bob a message'), 17);
});

test('a block that is not in the generated file, a suite, and an unnamed test have no line', () => {
  assert.equal(findGeneratedBlockLine(GENERATED, 'test', 'not there'), undefined);
  assert.equal(findGeneratedBlockLine(GENERATED, 'suite', 'Login'), undefined);
  assert.equal(findGeneratedBlockLine(GENERATED, 'test', undefined), undefined);
  assert.equal(findGeneratedBlockLine(GENERATED, 'recipe', 'user can log in'), undefined);
  assert.equal(findGeneratedBlockLine('test "user can log in 2"\n', 'test', 'user can log in'), undefined);
});

test('the source map is read like the runner reads it: a marker belongs to the next block header, the bare header is skipped', () => {
  assert.deepEqual(parseSourceMap(GENERATED), [
    { line: 4, file: 'lib/screens/login.dart', dartLine: 7 },
    { line: 9, file: 'lib/screens/login.dart', dartLine: 11 },
    { line: 13, file: 'lib/screens/login.dart', dartLine: 16 },
    { line: 17, file: 'lib/screens/login.dart', dartLine: 24 },
  ]);
  assert.deepEqual(parseSourceMap('test "hand"\n  open the app\n'), []);
});

test('the source map drops malformed markers and reads CRLF', () => {
  assert.deepEqual(parseSourceMap('# Source: lib/a.dart:0\ntest "x"\n'), []);
  assert.deepEqual(parseSourceMap('# Source: lib/a.dart:abc\ntest "x"\n'), []);
  assert.deepEqual(parseSourceMap('# Source:\ntest "x"\n'), []);
  assert.deepEqual(parseSourceMap('# Source: lib/a.dart:3\r\ntest "x"\r\n'), [{ line: 1, file: 'lib/a.dart', dartLine: 3 }]);
  assert.deepEqual(parseSourceMap('# Source: lib/a.dart:3\n'), []); // nothing after it
});

test('the block that holds a line is the last header at or above it', () => {
  const map = parseSourceMap(GENERATED);
  assert.equal(enclosingBlock(map, 0), undefined);
  assert.equal(enclosingBlock(map, 4)?.dartLine, 7);
  assert.equal(enclosingBlock(map, 8)?.dartLine, 7);
  assert.equal(enclosingBlock(map, 9)?.dartLine, 11);
  assert.equal(enclosingBlock(map, 500)?.dartLine, 24);
  assert.equal(enclosingBlock([], 3), undefined);
});

test('the state of the generated file against its source', () => {
  assert.equal(generatedState(1000, undefined), 'missing');
  assert.equal(generatedState(2000, 1000), 'stale');
  assert.equal(generatedState(1000, 1000), 'current');
  assert.equal(generatedState(1000, 2000), 'current');
});

test('a path in tests/generated is generated, whatever the separator or case, and only below a tests/generated pair', () => {
  assert.equal(isInGeneratedFolder('/p/tests/generated/screens/login.probe'), true);
  assert.equal(isInGeneratedFolder('C:\\p\\Tests\\Generated\\login.probe'), true);
  assert.equal(isInGeneratedFolder('/p/tests/login.probe'), false);
  assert.equal(isInGeneratedFolder('/p/generated/login.probe'), false);
  assert.equal(isInGeneratedFolder('/p/tests/generatedx/login.probe'), false);
  assert.equal(isInGeneratedFolder('/p/tests/generated'), false); // the last part is the file name
});

test('the regenerate command is fixed and carries nothing from a file', () => {
  assert.equal(REGENERATE_COMMAND, 'dart');
  assert.deepEqual([...REGENERATE_ARGS], ['run', 'build_runner', 'build']);
});

test('the generator check names what pubspec.yaml lacks', () => {
  const ok = 'dependencies:\n  flutter_probe_annotation: ^0.9.9\ndev_dependencies:\n  flutter_probe_gen: ^0.9.9\n  build_runner: ^2.15.0\n';
  assert.deepEqual(missingGenerator(ok), []);
  assert.deepEqual(missingGenerator('dependencies:\n  flutter_probe_annotation: any\n'), ['flutter_probe_gen', 'build_runner']);
  assert.deepEqual(missingGenerator('# flutter_probe_gen: any\n'), ['flutter_probe_annotation', 'flutter_probe_gen', 'build_runner']);
});

test('the package of a file is the nearest folder with a pubspec.yaml, not above the stop folder', () => {
  const has = new Set(['/ws/app/pubspec.yaml', '/ws/pubspec.yaml']);
  const exists = (p: string) => has.has(p.split('\\').join('/'));
  assert.equal(findPackageRoot('/ws/app/lib/screens', exists), '/ws/app');
  assert.equal(findPackageRoot('/ws/other/lib', exists), '/ws');
  assert.equal(findPackageRoot('/ws/other/lib', exists, '/ws/other'), undefined); // stops at the workspace folder
  assert.equal(findPackageRoot('/elsewhere/x', exists), undefined);
});

test('a package-relative path from the generator cannot leave the package', () => {
  assert.equal(resolveInside('/ws/app', 'lib/a.dart')?.split('\\').join('/'), '/ws/app/lib/a.dart');
  assert.equal(resolveInside('/ws/app', '../x.dart'), undefined);
  assert.equal(resolveInside('/ws/app', 'lib/../../x.dart'), undefined);
  assert.equal(resolveInside('/ws/app', '/etc/hosts'), undefined);
  assert.equal(resolveInside('/ws/app', 'C:\\x.dart'), undefined);
  assert.equal(resolveInside('/ws/app', 'lib\\..\\x.dart'), undefined);
  assert.equal(resolveInside('/ws/app', ''), undefined);
});

test('a generated file gets a note on its first line and a Dart source lens over each block', () => {
  const lenses = planGeneratedLenses(GENERATED, '/ws/app/tests/generated/screens/login.probe');
  assert.equal(lenses.length, 5);
  assert.equal(lenses[0].line, 0);
  assert.match(lenses[0].title, /Generated: edit the Dart source/);
  assert.equal(lenses[0].dartFile, undefined);
  assert.deepEqual(
    lenses.slice(1).map(l => [l.line, l.dartFile, l.dartLine]),
    [[4, 'lib/screens/login.dart', 7], [9, 'lib/screens/login.dart', 11], [13, 'lib/screens/login.dart', 16], [17, 'lib/screens/login.dart', 24]]
  );
  assert.match(lenses[1].title, /lib\/screens\/login\.dart:7$/);
});

test('a file with a source map outside tests/generated has the Dart source lenses and no read-only note; a hand-written file has none', () => {
  const copied = planGeneratedLenses(GENERATED, '/ws/app/tests/copy.probe');
  assert.equal(copied.length, 4);
  assert.ok(copied.every(l => l.dartFile !== undefined));
  assert.deepEqual(planGeneratedLenses('test "a"\n  open the app\n', '/ws/app/tests/a.probe'), []);
});

test('a generated file with no source map is still marked generated', () => {
  const lenses = planGeneratedLenses('test "a"\n  open the app\n', '/ws/app/tests/generated/a.probe');
  assert.equal(lenses.length, 1);
  assert.equal(lenses[0].line, 0);
});
