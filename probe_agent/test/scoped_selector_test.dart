import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/finder.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-173: an #id as the operand of a scoped selector (in, below/above/left of/right of) and the `containing` selector, on a list of cards that
// each hold the same button text.
void main() {
  test('the agent reports the scoped_selectors capability', () {
    expect(probeAgentCapabilities, contains('scoped_selectors'));
  });

  Future<void> pumpList(WidgetTester tester) => tester.pumpWidget(MaterialApp(
        home: Scaffold(
          body: Column(children: const [
            Text('Header', key: ValueKey('header')),
            Card(key: ValueKey('card_a'), child: Column(children: [Text('Alpha'), Text('Buy', key: ValueKey('buy_a'))])),
            Card(key: ValueKey('card_b'), child: Column(children: [Text('Beta'), Text('Buy', key: ValueKey('buy_b'))])),
            Text('Footer', key: ValueKey('footer')),
          ]),
        ),
      ));

  // [selector, expected number of matches]
  final cases = <String, (Map<String, dynamic>, int)>{
    'text in a text container': ({'kind': 'positional', 'text': 'Buy', 'container': 'Alpha'}, 0),
    'text in an id container': ({'kind': 'positional', 'text': 'Buy', 'container': 'card_a', 'ref_is_id': true}, 1),
    'id in an id container': ({'kind': 'positional', 'text': 'buy_b', 'text_is_id': true, 'container': 'card_b', 'ref_is_id': true}, 1),
    'id in the wrong id container': ({'kind': 'positional', 'text': 'buy_b', 'text_is_id': true, 'container': 'card_a', 'ref_is_id': true}, 0),
    'text below an id anchor': ({'kind': 'relational', 'text': 'Buy', 'relation': 'below', 'anchor': 'header', 'ref_is_id': true}, 2),
    'text above an id anchor': ({'kind': 'relational', 'text': 'Buy', 'relation': 'above', 'anchor': 'footer', 'ref_is_id': true}, 2),
    'id below an id anchor': ({'kind': 'relational', 'text': 'footer', 'text_is_id': true, 'relation': 'below', 'anchor': 'card_a', 'ref_is_id': true}, 1),
    'id above an id anchor': ({'kind': 'relational', 'text': 'footer', 'text_is_id': true, 'relation': 'above', 'anchor': 'card_a', 'ref_is_id': true}, 0),
    'id containing a text': ({'kind': 'containing', 'text': 'card_a', 'text_is_id': true, 'anchor': 'Alpha'}, 1),
    'id containing the other card text': ({'kind': 'containing', 'text': 'card_a', 'text_is_id': true, 'anchor': 'Beta'}, 0),
    'text containing an id': ({'kind': 'containing', 'text': 'Alpha', 'anchor': 'buy_a', 'ref_is_id': true}, 0),
    'id containing an id': ({'kind': 'containing', 'text': 'card_b', 'text_is_id': true, 'anchor': 'buy_b', 'ref_is_id': true}, 1),
  };
  cases.forEach((name, c) {
    testWidgets(name, (tester) async {
      await pumpList(tester);
      expect(ProbeFinder.instance.findElements(c.$1), hasLength(c.$2));
    });
  });
}
