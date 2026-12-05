import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/finder.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-279: a plain Text (no control around it) is in neither the `enabled` nor the `disabled` state of a selector's state word, so
// `tap "Tapped: none" enabled` fails instead of tapping a label. `see "x" is enabled` keeps passing for it (nothing disables it).

void main() {
  late List<String> sent;
  late ProbeExecutor executor;
  var nextId = 1;

  setUp(() {
    sent = [];
    executor = ProbeExecutor((msg) => sent.add(msg));
  });

  Future<Map<String, dynamic>> call(
      String method, Map<String, dynamic> params) async {
    await executor.dispatch(ProbeRequest(
        jsonrpc: '2.0', id: nextId++, method: method, params: params));
    return jsonDecode(sent.last) as Map<String, dynamic>;
  }

  Future<Map<String, dynamic>> tapWith(String text, String state) =>
      call(ProbeMethods.tap, {
        'selector': {'kind': 'text', 'text': text, 'state_filter': state}
      });
  Future<Map<String, dynamic>> see(String text, String check) =>
      call(ProbeMethods.see, {
        'selector': {'kind': 'text', 'text': text},
        'check': check
      });

  bool failed(Map<String, dynamic> a) => a.containsKey('error');
  String errorOf(Map<String, dynamic> a) =>
      (a['error'] as Map<String, dynamic>)['message'] as String;

  Widget screen(List<String> log) => MaterialApp(
        home: Scaffold(
          body: Column(children: [
            const Text('Tapped: none'),
            const ElevatedButton(onPressed: null, child: Text('Off')),
            ElevatedButton(
                onPressed: () => log.add('on'), child: const Text('On')),
            GestureDetector(
                onTap: () => log.add('gd'), child: const Text('Tap me')),
            GestureDetector(child: const Text('Dead tap')),
            const ListTile(title: Text('Tile')),
            const Text('Save'),
            ElevatedButton(
                onPressed: () => log.add('save'), child: const Text('Save')),
          ]),
        ),
      );

  testWidgets('tap on a plain Text with enabled fails and says what matched',
      (tester) async {
    final log = <String>[];
    await tester.pumpWidget(screen(log));
    final answer = await tapWith('Tapped: none', 'enabled');
    expect(failed(answer), isTrue, reason: '$answer');
    expect(errorOf(answer),
        contains('1 widget matches the selector, none of them is enabled'));
    expect(log, isEmpty);
  });

  testWidgets('a plain Text is not disabled either', (tester) async {
    await tester.pumpWidget(screen([]));
    final answer = await tapWith('Tapped: none', 'disabled');
    expect(failed(answer), isTrue);
    expect(errorOf(answer), contains('none of them is disabled'));
  });

  testWidgets(
      'a duplicated label: the plain label is left out, the enabled button is tapped',
      (tester) async {
    final log = <String>[];
    await tester.pumpWidget(screen(log));
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': 'Save'}),
        hasLength(2));
    expect(
        ProbeFinder.instance.findElements(
            {'kind': 'text', 'text': 'Save', 'state_filter': 'enabled'}),
        hasLength(1));
    final answer = await tapWith('Save', 'enabled');
    expect(failed(answer), isFalse, reason: '$answer');
    expect(log, ['save']);
  });

  testWidgets(
      'the text inside a button is in the button state, enabled or disabled',
      (tester) async {
    final log = <String>[];
    await tester.pumpWidget(screen(log));
    expect((await tapWith('On', 'enabled'))['error'], isNull);
    expect(log, ['on']);
    expect((await tapWith('On', 'disabled'))['error'], isNotNull);
    expect(failed(await tapWith('Off', 'enabled')), isTrue);
    expect(
        ProbeFinder.instance.findElements(
            {'kind': 'text', 'text': 'Off', 'state_filter': 'disabled'}),
        hasLength(1));
  });

  testWidgets(
      'a GestureDetector with an onTap is enabled, without one it is disabled (as `see` reads it)',
      (tester) async {
    final log = <String>[];
    await tester.pumpWidget(screen(log));
    final finder = ProbeFinder.instance;
    // The matched element is the Text inside; the control to read is not a class the agent reads (only the GestureDetector element itself
    // is), so the Text is left out of both states. Naming the GestureDetector's own text must not crash.
    expect(
        finder.findElements(
            {'kind': 'text', 'text': 'Tap me', 'state_filter': 'enabled'}),
        isEmpty);
    expect(
        finder.findElements({
          'kind': 'type',
          'text': 'GestureDetector',
          'state_filter': 'enabled'
        }),
        hasLength(greaterThanOrEqualTo(1)));
  });

  testWidgets(
      'a control the agent does not read (ListTile) is in neither state',
      (tester) async {
    await tester.pumpWidget(screen([]));
    final finder = ProbeFinder.instance;
    expect(
        finder.findElements(
            {'kind': 'text', 'text': 'Tile', 'state_filter': 'enabled'}),
        isEmpty);
    expect(
        finder.findElements(
            {'kind': 'text', 'text': 'Tile', 'state_filter': 'disabled'}),
        isEmpty);
  });

  testWidgets(
      'see "Plain" is enabled keeps passing for a plain Text (back compatible)',
      (tester) async {
    await tester.pumpWidget(screen([]));
    expect((await see('Tapped: none', 'enabled'))['error'], isNull);
    expect((await see('Tapped: none', 'disabled'))['error'], isNotNull);
  });

  testWidgets('a selector with no state word is unchanged for a plain Text',
      (tester) async {
    await tester.pumpWidget(screen([]));
    final answer = await call(ProbeMethods.tap, {
      'selector': {'kind': 'text', 'text': 'Tapped: none'}
    });
    expect(failed(answer), isFalse, reason: '$answer');
  });
}
