import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/flutter_probe_agent.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

Future<Map<String, dynamic>> _dispatch(String method, Map<String, dynamic> params) async {
  String? raw;
  final ex = ProbeExecutor((s) => raw = s);
  await ex.dispatch(ProbeRequest(jsonrpc: '2.0', id: 1, method: method, params: params));
  return jsonDecode(raw!) as Map<String, dynamic>;
}

void main() {
  setUp(ProbeLaunchArguments.resetForTest);

  test('an app started without arguments has none', () {
    expect(ProbeLaunchArguments.current, isEmpty);
    expect(ProbeLaunchArguments.has('mode'), isFalse);
    expect(ProbeLaunchArguments.value('mode'), isNull);
  });

  test('probe.set_launch_args stores the arguments the CLI reports', () async {
    final res = await _dispatch(ProbeMethods.setLaunchArgs, {
      'args': ['-ui_test', 'mode=fast', 'flag', 'url=a=b'],
    });
    expect(res['error'], isNull);
    expect(res['result']['count'], 4);
    expect(ProbeLaunchArguments.current, ['-ui_test', 'mode=fast', 'flag', 'url=a=b']);
    expect(ProbeLaunchArguments.has('-ui_test'), isTrue);
    expect(ProbeLaunchArguments.has('mode'), isTrue);
    expect(ProbeLaunchArguments.has('fast'), isFalse);
    expect(ProbeLaunchArguments.value('mode'), 'fast');
    expect(ProbeLaunchArguments.value('flag'), '');
    expect(ProbeLaunchArguments.value('url'), 'a=b');
    expect(ProbeLaunchArguments.value('missing'), isNull);
  });

  test('a later report replaces the arguments of the earlier launch', () {
    expect(ProbeLaunchArguments.report(['a=1']), isTrue);
    expect(ProbeLaunchArguments.report(['b=2']), isTrue);
    expect(ProbeLaunchArguments.current, ['b=2']);
  });

  test('a value that is not a list of non-empty strings is refused and changes nothing', () async {
    ProbeLaunchArguments.report(['keep=1']);
    for (final bad in <Object?>[
      'mode=fast',
      null,
      [1, 2],
      [''],
      ['ok', ''],
      List.filled(ProbeLaunchArguments.maxCount + 1, 'x'),
      ['x' * (ProbeLaunchArguments.maxLength + 1)],
    ]) {
      final res = await _dispatch(ProbeMethods.setLaunchArgs, {'args': bad});
      expect(res['error'], isNotNull, reason: '$bad');
      expect(ProbeLaunchArguments.current, ['keep=1'], reason: '$bad');
    }
  });

  test('the arguments cannot be changed through the list the app reads', () {
    ProbeLaunchArguments.report(['a=1']);
    expect(() => ProbeLaunchArguments.current.add('x'), throwsUnsupportedError);
  });

  test('listenable notifies when the CLI reports', () {
    var seen = <String>[];
    ProbeLaunchArguments.listenable.addListener(() => seen = ProbeLaunchArguments.current);
    ProbeLaunchArguments.report(['mode=fast']);
    expect(seen, ['mode=fast']);
  });

  test('waitFor returns at once when arguments are there, and waits for the report otherwise', () async {
    ProbeLaunchArguments.report(['a=1']);
    expect(await ProbeLaunchArguments.waitFor(), ['a=1']);

    ProbeLaunchArguments.resetForTest();
    final pending = ProbeLaunchArguments.waitFor(timeout: const Duration(seconds: 5));
    await Future<void>.delayed(const Duration(milliseconds: 20));
    ProbeLaunchArguments.report(['b=2']);
    expect(await pending, ['b=2']);
  });

  test('waitFor gives an empty list after the timeout', () async {
    expect(await ProbeLaunchArguments.waitFor(timeout: const Duration(milliseconds: 30)), isEmpty);
  });

  testWidgets('a widget shows the arguments through the listenable', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: ValueListenableBuilder<List<String>>(
        valueListenable: ProbeLaunchArguments.listenable,
        builder: (_, args, __) => Text('args: ${args.join(' ')}'),
      ),
    ));
    expect(find.text('args: '), findsOneWidget);
    ProbeLaunchArguments.report(['mode=fast']);
    await tester.pump();
    expect(find.text('args: mode=fast'), findsOneWidget);
  });

  testWidgets('ping reports the launch_arguments capability', (tester) async {
    final res = await _dispatch(ProbeMethods.ping, {});
    expect(res['result']['capabilities'], contains('launch_arguments'));
  });
}
