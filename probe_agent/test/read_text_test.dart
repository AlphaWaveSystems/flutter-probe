import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-170: probe.read_text returns the text a selector's widget shows.
void main() {
  test('the agent reports the read_text capability', () {
    expect(probeAgentCapabilities, contains('read_text'));
  });

  Future<Map<String, dynamic>> read(WidgetTester tester, Map<String, dynamic> sel) async {
    var raw = '';
    final executor = ProbeExecutor((msg) => raw = msg);
    await executor.dispatch(ProbeRequest(jsonrpc: '2.0', id: 1, method: ProbeMethods.readText, params: {'selector': sel}));
    return jsonDecode(raw) as Map<String, dynamic>;
  }

  Future<void> pumpApp(WidgetTester tester) => tester.pumpWidget(MaterialApp(
        home: Scaffold(
          body: Column(children: [
            const Text('Total: 42', key: ValueKey('total')),
            const Card(key: ValueKey('card'), child: Column(children: [Text('Plan'), Text('Pro')])),
            TextField(key: const ValueKey('email'), controller: TextEditingController(text: 'dev@example.invalid')),
            TextField(key: const ValueKey('pw'), obscureText: true, controller: TextEditingController(text: 'zq-secret-1')),
          ]),
        ),
      ));

  final cases = <String, (Map<String, dynamic>, String?)>{
    'by id, a Text': ({'kind': 'id', 'text': 'total'}, 'Total: 42'),
    'by text label': ({'kind': 'text', 'text': 'Total: 42'}, 'Total: 42'),
    'by id, a container reads its texts': ({'kind': 'id', 'text': 'card'}, 'Plan Pro'),
    'by id, a text field': ({'kind': 'id', 'text': 'email'}, 'dev@example.invalid'),
  };
  cases.forEach((name, c) {
    testWidgets(name, (tester) async {
      await pumpApp(tester);
      final res = await read(tester, c.$1);
      expect(res['result']['text'], c.$2);
    });
  });

  testWidgets('an obscured field and a missing widget are errors, never the value', (tester) async {
    await pumpApp(tester);
    final hidden = await read(tester, {'kind': 'id', 'text': 'pw'});
    expect(hidden['error'], isNotNull);
    expect(jsonEncode(hidden), isNot(contains('zq-secret-1')));
    final missing = await read(tester, {'kind': 'id', 'text': 'nope'});
    expect(missing['error'], isNotNull);
  });
}
