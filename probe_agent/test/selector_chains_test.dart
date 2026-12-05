import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/finder.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-241: a positional selector may have more than one container (`"Buy" in #row in #list`, any depth, like a nested Maestro childOf), and a containing
// selector may name several things (`#card containing "A" and "B"`, like containsDescendants with several items). The selector carries them in `chain` and `also`.
void main() {
  test('the agent reports the selector_chains capability', () {
    expect(probeAgentCapabilities, contains('selector_chains'));
  });

  late List<String> sent;
  late ProbeExecutor executor;
  var nextId = 1;

  setUp(() {
    sent = [];
    executor = ProbeExecutor((msg) => sent.add(msg));
  });

  Future<Map<String, dynamic>> tap(Map<String, dynamic> sel) async {
    await executor.dispatch(ProbeRequest(jsonrpc: '2.0', id: nextId++, method: ProbeMethods.tap, params: {'selector': sel}));
    return jsonDecode(sent.last) as Map<String, dynamic>;
  }

  bool failed(Map<String, dynamic> a) => a.containsKey('error');

  // Two lists. Each has a row holding a "Buy" button; the first list is #fruit, the second is #veg. A "Row" outside any list holds a third "Buy".
  Widget screen(List<String> log) => MaterialApp(
        home: Scaffold(
          body: Column(children: [
            Column(key: const ValueKey('fruit'), children: [
              Column(children: [
                const Text('Row'),
                TextButton(onPressed: () => log.add('fruit'), child: const Text('Buy')),
              ]),
            ]),
            Column(key: const ValueKey('veg'), children: [
              Column(children: [
                const Text('Row'),
                TextButton(onPressed: () => log.add('veg'), child: const Text('Buy')),
              ]),
            ]),
            TextButton(onPressed: () => log.add('loose'), child: const Text('Buy')),
          ]),
        ),
      );

  List<Map<String, dynamic>> ref(String text, {bool id = false}) => [
        {'text': text, if (id) 'is_id': true},
      ];

  testWidgets('"Buy" in #veg finds the Buy of the second list, and a chain through a container narrows to it', (tester) async {
    final log = <String>[];
    await tester.pumpWidget(screen(log));
    final finder = ProbeFinder.instance;
    // one container: "Buy" in #veg
    expect(finder.findElements({'kind': 'positional', 'text': 'Buy', 'container': 'veg', 'ref_is_id': true}), hasLength(1));
    // a second container the first is not inside: #veg is not inside #fruit
    final chained = finder.findElements({
      'kind': 'positional',
      'text': 'Buy',
      'container': 'veg',
      'ref_is_id': true,
      'chain': ref('fruit', id: true),
    });
    expect(chained, isEmpty, reason: '#veg is not inside #fruit, so nothing matches');
  });

  testWidgets('a chain of ids at two depths matches only inside the outer container', (tester) async {
    final log = <String>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Column(children: [
          Column(key: const ValueKey('outerA'), children: [
            Column(key: const ValueKey('row'), children: [TextButton(onPressed: () => log.add('a'), child: const Text('Buy'))]),
          ]),
          Column(key: const ValueKey('outerB'), children: [
            Column(key: const ValueKey('row'), children: [TextButton(onPressed: () => log.add('b'), child: const Text('Buy'))]),
          ]),
        ]),
      ),
    ));
    final finder = ProbeFinder.instance;
    expect(finder.findElements({'kind': 'positional', 'text': 'Buy', 'container': 'row', 'ref_is_id': true}), hasLength(2),
        reason: 'two rows have the same id');
    final answer = await tap({
      'kind': 'positional',
      'text': 'Buy',
      'container': 'row',
      'ref_is_id': true,
      'chain': ref('outerB', id: true),
    });
    expect(failed(answer), isFalse, reason: '$answer');
    expect(log, ['b'], reason: 'the Buy of the row inside #outerB, not the first row in the tree');
  });

  testWidgets('a chain may run through three containers and mixes a text with an id', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Column(key: const ValueKey('page'), children: [
          Card(
            key: const ValueKey('card'),
            child: Column(children: [
              const Text('Details'),
              Column(key: const ValueKey('actions'), children: [TextButton(onPressed: () {}, child: const Text('Share'))]),
            ]),
          ),
          TextButton(onPressed: () {}, child: const Text('Share')),
        ]),
      ),
    ));
    final finder = ProbeFinder.instance;
    expect(finder.findElements({'kind': 'positional', 'text': 'Share', 'container': 'actions', 'ref_is_id': true}), hasLength(1));
    expect(
      finder.findElements({
        'kind': 'positional',
        'text': 'Share',
        'container': 'actions',
        'ref_is_id': true,
        'chain': [
          {'text': 'card', 'is_id': true},
          {'text': 'page', 'is_id': true},
        ],
      }),
      hasLength(1),
    );
    expect(
      finder.findElements({
        'kind': 'positional',
        'text': 'Share',
        'container': 'actions',
        'ref_is_id': true,
        'chain': [
          {'text': 'page', 'is_id': true},
          {'text': 'card', 'is_id': true},
        ],
      }),
      isEmpty,
      reason: 'the order is nearest first: #page is not inside #card, so #actions is not inside #page inside #card',
    );
  });

  // Three cards: one holds A and B, one holds only A, one holds only B.
  Widget cards() => MaterialApp(
        home: Scaffold(
          body: Column(children: [
            Card(key: const ValueKey('both'), child: Column(children: const [Text('A'), Text('B')])),
            Card(key: const ValueKey('onlyA'), child: Column(children: const [Text('A')])),
            Card(key: const ValueKey('onlyB'), child: Column(children: const [Text('B')])),
          ]),
        ),
      );

  List<String?> keysOf(List<Element> found) => found.map((e) => (e.widget.key as ValueKey?)?.value as String?).toList();

  testWidgets('containing with several operands needs every one of them', (tester) async {
    await tester.pumpWidget(cards());
    final finder = ProbeFinder.instance;
    List<String?> held(String outerId, String first, List<Map<String, dynamic>> also) => keysOf(finder.findElements({
          'kind': 'containing',
          'text': outerId,
          'text_is_id': true,
          'anchor': first,
          if (also.isNotEmpty) 'also': also,
        }));
    expect(held('both', 'A', const []), ['both']);
    expect(held('both', 'A', ref('B')), ['both']);
    expect(held('onlyA', 'A', const []), ['onlyA']);
    expect(held('onlyA', 'A', ref('B')), isEmpty, reason: 'the card holds A but not B');
    expect(held('onlyB', 'A', ref('B')), isEmpty, reason: 'the card holds B but not A');
    expect(held('both', 'A', [...ref('B'), ...ref('C')]), isEmpty, reason: 'a third operand that is not there rules the card out');
  });

  testWidgets('containing with several operands accepts an #id among them', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Column(children: [
          Card(key: const ValueKey('c1'), child: Column(children: const [Text('A'), Icon(Icons.star, key: ValueKey('star'))])),
          Card(key: const ValueKey('c2'), child: Column(children: const [Text('A')])),
        ]),
      ),
    ));
    final finder = ProbeFinder.instance;
    final withStar = finder.findElements({
      'kind': 'containing',
      'text': 'c1',
      'text_is_id': true,
      'anchor': 'A',
      'also': ref('star', id: true),
    });
    expect(withStar, hasLength(1));
    final noStar = finder.findElements({
      'kind': 'containing',
      'text': 'c2',
      'text_is_id': true,
      'anchor': 'A',
      'also': ref('star', id: true),
    });
    expect(noStar, isEmpty);
  });

  testWidgets('a selector without chain or also finds what it always did', (tester) async {
    await tester.pumpWidget(screen([]));
    final finder = ProbeFinder.instance;
    expect(finder.findElements({'kind': 'positional', 'text': 'Buy', 'container': 'veg', 'ref_is_id': true}), hasLength(1));
    expect(finder.findElements({'kind': 'containing', 'text': 'fruit', 'text_is_id': true, 'anchor': 'Buy'}), hasLength(1));
    // a malformed chain (not a list) is ignored rather than failing the step
    expect(finder.findElements({'kind': 'positional', 'text': 'Buy', 'container': 'veg', 'ref_is_id': true, 'chain': 'oops'}), hasLength(1));
  });
}
