import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/finder.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-259: a selector with `state_filter` keeps only the widgets that are in that state, so a duplicated label is told apart by state
// (`tap "Save" enabled`). The state is read the way `see ... is <state>` reads it.
void main() {
  test('the agent reports the selector_state capability', () {
    expect(probeAgentCapabilities, contains('selector_state'));
  });

  late List<String> sent;
  late ProbeExecutor executor;
  var nextId = 1;

  setUp(() {
    sent = [];
    executor = ProbeExecutor((msg) => sent.add(msg));
  });

  Future<Map<String, dynamic>> call(String method, Map<String, dynamic> params) async {
    await executor.dispatch(ProbeRequest(jsonrpc: '2.0', id: nextId++, method: method, params: params));
    return jsonDecode(sent.last) as Map<String, dynamic>;
  }

  Future<Map<String, dynamic>> tap(Map<String, dynamic> sel) => call(ProbeMethods.tap, {'selector': sel});

  bool failed(Map<String, dynamic> a) => a.containsKey('error');
  String errorOf(Map<String, dynamic> a) => (a['error'] as Map<String, dynamic>)['message'] as String;

  List<String> labels(List<Element> found) =>
      found.map((e) => e.widget is Text ? (e.widget as Text).data! : e.widget.runtimeType.toString()).toList();

  // Two "Save" buttons, the disabled one first in the tree, so a plain `tap "Save"` reaches the disabled one.
  Widget twoSaves(List<String> log) => MaterialApp(
        home: Scaffold(
          body: Column(children: [
            const ElevatedButton(onPressed: null, child: Text('Save')),
            ElevatedButton(onPressed: () => log.add('enabled'), child: const Text('Save')),
          ]),
        ),
      );

  testWidgets('tap "Save" enabled taps the enabled twin, not the first one', (tester) async {
    final log = <String>[];
    await tester.pumpWidget(twoSaves(log));
    final answer = await tap({'kind': 'text', 'text': 'Save', 'state_filter': 'enabled'});
    expect(failed(answer), isFalse, reason: '$answer');
    expect(log, ['enabled']);
  });

  testWidgets('the finder keeps the widgets in the state, for every state word of a pair', (tester) async {
    await tester.pumpWidget(twoSaves([]));
    final finder = ProbeFinder.instance;
    expect(finder.findElements({'kind': 'text', 'text': 'Save'}), hasLength(2));
    expect(finder.findElements({'kind': 'text', 'text': 'Save', 'state_filter': 'enabled'}), hasLength(1));
    expect(finder.findElements({'kind': 'text', 'text': 'Save', 'state_filter': 'disabled'}), hasLength(1));
  });

  testWidgets('an ordinal counts only the widgets in the state', (tester) async {
    final log = <String>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Column(children: [
          const ElevatedButton(onPressed: null, child: Text('Item')),
          ElevatedButton(onPressed: () => log.add('first enabled'), child: const Text('Item')),
          const ElevatedButton(onPressed: null, child: Text('Item')),
          ElevatedButton(onPressed: () => log.add('second enabled'), child: const Text('Item')),
        ]),
      ),
    ));
    final answer = await tap({'kind': 'ordinal', 'text': 'Item', 'ordinal': 2, 'state_filter': 'enabled'});
    expect(failed(answer), isFalse, reason: '$answer');
    expect(log, ['second enabled']);
    // Without the state the second "Item" of all four is the first enabled button.
    log.clear();
    await tap({'kind': 'ordinal', 'text': 'Item', 'ordinal': 2});
    expect(log, ['first enabled']);
  });

  testWidgets('checked, and an id selector', (tester) async {
    final values = {'a': true, 'b': false};
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: StatefulBuilder(
          builder: (context, setState) => Column(children: [
            for (final k in ['a', 'b'])
              Checkbox(key: ValueKey('agree_$k'), value: values[k], onChanged: (v) => setState(() => values[k] = v!)),
          ]),
        ),
      ),
    ));
    final finder = ProbeFinder.instance;
    final keys = (List<Element> es) => es.map((e) => (e.widget.key as ValueKey).value).toList();
    expect(keys(finder.findElements({'kind': 'type', 'text': 'Checkbox', 'state_filter': 'checked'})), ['agree_a']);
    expect(keys(finder.findElements({'kind': 'type', 'text': 'Checkbox', 'state_filter': 'checked'})), isNot(contains('agree_b')));
    // Tapping "the checked one" unchecks it: the state was read before the tap, the tap lands on a.
    final answer = await tap({'kind': 'type', 'text': 'Checkbox', 'state_filter': 'checked'});
    expect(failed(answer), isFalse, reason: '$answer');
    await tester.pump();
    expect(values, {'a': false, 'b': false});
  });

  testWidgets('selected: a choice chip', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Row(children: [
          ChoiceChip(key: const ValueKey('on'), label: const Text('Tab'), selected: true, onSelected: (_) {}),
          ChoiceChip(key: const ValueKey('off'), label: const Text('Tab'), selected: false, onSelected: (_) {}),
        ]),
      ),
    ));
    final found = ProbeFinder.instance.findElements({'kind': 'text', 'text': 'Tab', 'state_filter': 'selected'});
    expect(found, hasLength(1));
    expect(labels(found), ['Tab']);
  });

  testWidgets('filled and empty: two text fields told apart by whether they hold text', (tester) async {
    final full = TextEditingController(text: 'x');
    final blank = TextEditingController();
    addTearDown(full.dispose);
    addTearDown(blank.dispose);
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Column(children: [
          TextField(key: const ValueKey('full'), controller: full),
          TextField(key: const ValueKey('blank'), controller: blank),
        ]),
      ),
    ));
    final finder = ProbeFinder.instance;
    String key(Element e) => (e.widget.key as ValueKey).value as String;
    expect(finder.findElements({'kind': 'type', 'text': 'TextField', 'state_filter': 'filled'}).map(key), ['full']);
    expect(finder.findElements({'kind': 'type', 'text': 'TextField', 'state_filter': 'empty'}).map(key), ['blank']);
  });

  testWidgets('a widget whose state cannot be read is not in any state, and the failure says what matched', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: Scaffold(body: Text('Plain'))));
    final answer = await tap({'kind': 'text', 'text': 'Plain', 'state_filter': 'checked'});
    expect(failed(answer), isTrue);
    final message = errorOf(answer);
    expect(message, contains('Widget not found: text("Plain") checked'));
    expect(message, contains('1 widget matches the selector, none of them is checked'));
  });

  testWidgets('a state nothing is in fails with the state in the message', (tester) async {
    await tester.pumpWidget(twoSaves([]));
    final answer = await tap({'kind': 'text', 'text': 'Save', 'state_filter': 'selected'});
    expect(failed(answer), isTrue);
    expect(errorOf(answer), contains('text("Save") selected'));
    expect(errorOf(answer), contains('2 widgets match the selector, none of them is selected'));
  });

  testWidgets('a selector without a state is unchanged', (tester) async {
    await tester.pumpWidget(twoSaves([]));
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': 'Save', 'state_filter': ''}), hasLength(2));
    final answer = await tap({'kind': 'text', 'text': 'Nothing here'});
    expect(errorOf(answer), isNot(contains('none of them is')));
  });

  testWidgets('a state filter composes with a scoped selector', (tester) async {
    final log = <String>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Column(children: [
          Card(key: const ValueKey('card_a'), child: Column(children: [
            const ElevatedButton(onPressed: null, child: Text('Buy')),
          ])),
          Card(key: const ValueKey('card_b'), child: Column(children: [
            ElevatedButton(onPressed: () => log.add('b'), child: const Text('Buy')),
          ])),
        ]),
      ),
    ));
    final inEnabled = ProbeFinder.instance.findElements(
        {'kind': 'positional', 'text': 'Buy', 'container': 'card_a', 'ref_is_id': true, 'state_filter': 'enabled'});
    expect(inEnabled, isEmpty, reason: 'the Buy in card_a is disabled');
    final answer = await tap({'kind': 'text', 'text': 'Buy', 'state_filter': 'enabled'});
    expect(failed(answer), isFalse, reason: '$answer');
    expect(log, ['b']);
  });
}
