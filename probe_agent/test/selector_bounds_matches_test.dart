import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/finder.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-314: probe.selector_bounds says how many widgets a selector matches and the box of every one, so a redaction covers all of them. The fields
// of the first match stay as they were.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<Map<String, dynamic>> answer(String text) async {
    String? sent;
    final executor = ProbeExecutor((msg) => sent = msg);
    await executor.dispatch(ProbeRequest(
      jsonrpc: '2.0',
      id: 1,
      method: ProbeMethods.selectorBounds,
      params: {
        'selector': {'kind': 'text', 'text': text}
      },
    ));
    final decoded = jsonDecode(sent!) as Map<String, dynamic>;
    return decoded;
  }

  Widget card(String label, double top) => Positioned(
        left: 20,
        top: top,
        width: 120,
        height: 40,
        child: Text(label),
      );

  testWidgets('two widgets that match give both boxes and a count of two', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: Stack(children: [card('Card 4111', 30), card('Card 5500', 200)])),
    ));
    final r = (await answer('Card'))['result'] as Map<String, dynamic>;
    expect(r['count'], 2);
    final matches = (r['matches'] as List).cast<Map<String, dynamic>>();
    expect(matches, hasLength(2));
    expect(matches[0]['y'], lessThan(matches[1]['y'] as num));
    expect(matches[1]['y'], greaterThan(150));
    // the fields of the first match are the same as before
    expect(r['x'], matches[0]['x']);
    expect(r['y'], matches[0]['y']);
    expect(r['width'], matches[0]['width']);
  });

  testWidgets('one match gives one box and a count of one', (tester) async {
    await tester.pumpWidget(MaterialApp(home: Scaffold(body: Stack(children: [card('Only one', 30)]))));
    final r = (await answer('Only one'))['result'] as Map<String, dynamic>;
    expect(r['count'], 1);
    expect((r['matches'] as List), hasLength(1));
  });

  testWidgets('no match is still the widget-not-found error', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: Scaffold(body: Text('Something else'))));
    final r = await answer('Does not exist');
    expect(r['error'], isNotNull);
    expect((r['error'] as Map)['code'], ProbeError.widgetNotFound);
  });

  testWidgets('boundsForAll caps the boxes and still counts every match', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: ListView(children: [for (var i = 0; i < 7; i++) Text('Row $i')])),
    ));
    final all = ProbeFinder.instance.boundsForAll({'kind': 'text', 'text': 'Row'}, cap: 3);
    expect(all.boxes, hasLength(3));
    expect(all.count, greaterThanOrEqualTo(7));
  });
}
