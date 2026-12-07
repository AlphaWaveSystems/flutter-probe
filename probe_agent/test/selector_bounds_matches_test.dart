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

  // `asked` is the `all: true` the CLI from 0.35.0 sends; a CLI before it sends no such field.
  Future<Map<String, dynamic>> answer(String text, {bool asked = true}) async {
    String? sent;
    final executor = ProbeExecutor((msg) => sent = msg);
    await executor.dispatch(ProbeRequest(
      jsonrpc: '2.0',
      id: 1,
      method: ProbeMethods.selectorBounds,
      params: {
        'selector': {'kind': 'text', 'text': text},
        if (asked) 'all': true,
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

  // A CLI before 0.35.0 covers the first box only and ignores every other field of the answer (release e81edb66, internal/runner/executor.go:1753-1755:
  // the redaction takes bounds.X, Y, Width and Height of each rule and returns an error, failing the step before anything is sent, on any error of the
  // call). So to a caller that does not ask, several matches are an error, never the first box alone.
  testWidgets('a caller that does not ask gets an error for two matches, not the first box', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: Stack(children: [card('Card 4111', 30), card('Card 5500', 200)])),
    ));
    final r = await answer('Card', asked: false);
    expect(r['result'], isNull);
    final error = r['error'] as Map;
    expect(error['code'], ProbeError.assertFailed);
    expect(error['code'], isNot(ProbeError.widgetNotFound)); // a newer host skips a redaction rule on widget-not-found
    expect(error['message'], contains('matches 2 widgets'));
    expect(error['message'], contains('first one only'));
  });

  testWidgets('a caller that does not ask gets the answer it always got for one match: the first box and nothing else', (tester) async {
    await tester.pumpWidget(MaterialApp(home: Scaffold(body: Stack(children: [card('Only one', 30)]))));
    final r = (await answer('Only one', asked: false))['result'] as Map<String, dynamic>;
    expect(r.keys.toSet(), {'x', 'y', 'width', 'height'});
    expect(r['y'], greaterThan(0));
    // and it is the box the asked answer starts with
    final asked = (await answer('Only one'))['result'] as Map<String, dynamic>;
    expect(asked['x'], r['x']);
    expect(asked['y'], r['y']);
    expect(asked['width'], r['width']);
    expect(asked['height'], r['height']);
  });

  testWidgets('a caller that does not ask still gets widget-not-found for no match', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: Scaffold(body: Text('Something else'))));
    final r = await answer('Does not exist', asked: false);
    expect((r['error'] as Map)['code'], ProbeError.widgetNotFound);
  });

  testWidgets('all: false or a non-boolean is not asking', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(body: Stack(children: [card('Card 4111', 30), card('Card 5500', 200)])),
    ));
    for (final value in [false, 'true', 1, null]) {
      String? sent;
      final executor = ProbeExecutor((msg) => sent = msg);
      await executor.dispatch(ProbeRequest(
        jsonrpc: '2.0',
        id: 1,
        method: ProbeMethods.selectorBounds,
        params: {
          'selector': {'kind': 'text', 'text': 'Card'},
          'all': value,
        },
      ));
      final r = jsonDecode(sent!) as Map<String, dynamic>;
      expect((r['error'] as Map)['code'], ProbeError.assertFailed, reason: 'all: $value');
    }
  });
}
