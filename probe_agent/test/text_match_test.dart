import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/finder.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-258: a selector's own text is a substring by default, the whole text with `match: exact`, and a regular expression that has to match the
// whole text with `match: regex` (a Maestro text selector). The fixture is a list where "Item 1" is also part of "Item 10".
void main() {
  test('the agent reports the text_match capability', () {
    expect(probeAgentCapabilities, contains('text_match'));
  });

  Future<void> pumpList(WidgetTester tester) => tester.pumpWidget(MaterialApp(
        home: Scaffold(
          body: Column(children: const [
            Text('Item 1'),
            Text('Item 2'),
            Text('Item 10'),
            Text('My Item 3'),
            Text('Order #42'),
            Text('Order #4a'),
            Text('Save (draft)'),
            Text('Header', key: ValueKey('header')),
          ]),
        ),
      ));

  List<String> texts(List<Element> found) =>
      found.map((e) => (e.widget as Text).data!).toList()..sort();

  // [selector, the texts it finds]
  final cases = <String, (Map<String, dynamic>, List<String>)>{
    'substring is the default and finds Item 1 and Item 10': (
      {'kind': 'text', 'text': 'Item 1'},
      ['Item 1', 'Item 10'],
    ),
    'exact finds Item 1 only': (
      {'kind': 'text', 'text': 'Item 1', 'match': 'exact'},
      ['Item 1'],
    ),
    'exact is case sensitive': (
      {'kind': 'text', 'text': 'item 1', 'match': 'exact'},
      <String>[],
    ),
    'exact does not take a part of the text': (
      {'kind': 'text', 'text': 'Item', 'match': 'exact'},
      <String>[],
    ),
    'regex full match of a digit run finds the three items': (
      {'kind': 'text', 'text': r'Item \d+', 'match': 'regex'},
      ['Item 1', 'Item 10', 'Item 2'],
    ),
    'regex is a full match, so Item \\d does not find Item 10': (
      {'kind': 'text', 'text': r'Item \d', 'match': 'regex'},
      ['Item 1', 'Item 2'],
    ),
    'regex starts at the start: Item.* does not find My Item 3': (
      {'kind': 'text', 'text': 'Item.*', 'match': 'regex'},
      ['Item 1', 'Item 10', 'Item 2'],
    ),
    'regex with .* on both sides is a contains': (
      {'kind': 'text', 'text': '.*Item.*', 'match': 'regex'},
      ['Item 1', 'Item 10', 'Item 2', 'My Item 3'],
    ),
    'regex with a hash and a digit run': (
      {'kind': 'text', 'text': r'Order #\d+', 'match': 'regex'},
      ['Order #42'],
    ),
    'regex alternation covers the whole alternative': (
      {'kind': 'text', 'text': 'Item 1|Item 2', 'match': 'regex'},
      ['Item 1', 'Item 2'],
    ),
    'regex escapes parentheses': (
      {'kind': 'text', 'text': r'Save \(draft\)', 'match': 'regex'},
      ['Save (draft)'],
    ),
    'a regex that no text matches finds nothing': (
      {'kind': 'text', 'text': r'Item \d{3}', 'match': 'regex'},
      <String>[],
    ),
    'regex is case sensitive by default': (
      {'kind': 'text', 'text': r'item \d+', 'match': 'regex'},
      <String>[],
    ),
    'regex with loose folds case': (
      {'kind': 'text', 'text': r'item \d+', 'match': 'regex', 'loose': true},
      ['Item 1', 'Item 10', 'Item 2'],
    ),
    'exact with loose folds case': (
      {'kind': 'text', 'text': 'item 1', 'match': 'exact', 'loose': true},
      ['Item 1'],
    ),
  };
  cases.forEach((name, c) {
    testWidgets(name, (tester) async {
      await pumpList(tester);
      expect(texts(ProbeFinder.instance.findElements(c.$1)), c.$2);
    });
  });

  testWidgets('an ordinal counts the matches of the mode: 2nd regex finds Item 2', (tester) async {
    await pumpList(tester);
    final found = ProbeFinder.instance.findElements({'kind': 'ordinal', 'text': r'Item \d', 'ordinal': 2, 'match': 'regex'});
    expect(texts(found), ['Item 2']);
  });

  testWidgets('the mode is for the selector text only: the anchor of a scoped selector stays a substring', (tester) async {
    await pumpList(tester);
    // "Head" is only part of "Header": a regex mode on the anchor would not find it, a substring does.
    final found = ProbeFinder.instance
        .findElements({'kind': 'relational', 'text': r'Item \d', 'match': 'regex', 'relation': 'below', 'anchor': 'Head'});
    expect(found, isEmpty, reason: 'the header is the last row, so nothing is below it');
    final above = ProbeFinder.instance
        .findElements({'kind': 'relational', 'text': r'Item \d', 'match': 'regex', 'relation': 'above', 'anchor': 'Head'});
    expect(texts(above), ['Item 1', 'Item 2']);
  });

  testWidgets('a text field is matched by the text it holds, in the same modes', (tester) async {
    final controller = TextEditingController(text: 'Item 7');
    await tester.pumpWidget(MaterialApp(home: Scaffold(body: TextField(controller: controller))));
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': 'Item 7', 'match': 'exact'}), hasLength(1));
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': 'Item', 'match': 'exact'}), isEmpty);
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': r'Item \d', 'match': 'regex'}), hasLength(1));
  });

  testWidgets('the value of an obscured field is never matched, in any mode', (tester) async {
    final controller = TextEditingController(text: 'hunter2');
    await tester.pumpWidget(MaterialApp(home: Scaffold(body: TextField(controller: controller, obscureText: true))));
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': 'hunter2', 'match': 'exact'}), isEmpty);
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': r'hunter\d', 'match': 'regex'}), isEmpty);
  });

  testWidgets('an icon button found by its tooltip or a semantics label follows the mode too', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: Column(children: [
          IconButton(onPressed: () {}, icon: const Icon(Icons.add), tooltip: 'Add item'),
          IconButton(onPressed: () {}, icon: const Icon(Icons.add_box), tooltip: 'Add item list'),
          Semantics(label: 'Row 7', child: const SizedBox(width: 20, height: 20)),
          Semantics(label: 'Row 70', child: const SizedBox(width: 20, height: 20)),
        ]),
      ),
    ));
    Map<String, dynamic> sel(String text, [String? match]) => {'kind': 'text', 'text': text, if (match != null) 'match': match};
    // The fallback only runs when no visible text matches, as without a mode.
    expect(ProbeFinder.instance.findElements(sel('Add item')), hasLength(2));
    expect(ProbeFinder.instance.findElements(sel('Add item', 'exact')), hasLength(1));
    expect(ProbeFinder.instance.findElements(sel(r'Add \w+', 'regex')), hasLength(1));
    expect(ProbeFinder.instance.findElements(sel('Row 7')), hasLength(2));
    expect(ProbeFinder.instance.findElements(sel('Row 7', 'exact')), hasLength(1));
    expect(ProbeFinder.instance.findElements(sel(r'Row \d+', 'regex')), hasLength(2));
  });

  testWidgets('a pattern that is no regular expression fails with the reason', (tester) async {
    await pumpList(tester);
    expect(
      () => ProbeFinder.instance.findElements({'kind': 'text', 'text': 'Item (', 'match': 'regex'}),
      throwsA(isA<ProbeError>().having((e) => e.message, 'message', contains('Invalid regular expression "Item ("'))),
    );
    // The mode is not left on for the next lookup.
    expect(ProbeFinder.instance.findElements({'kind': 'text', 'text': 'Item 1'}), hasLength(2));
  });
}
