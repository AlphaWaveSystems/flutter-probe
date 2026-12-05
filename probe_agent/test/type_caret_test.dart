import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-279: `type "text"` with no target inserts at the caret of the focused field, as the keyboard and Maestro's inputText do, so `erase 3 characters`
// followed by `type "XY"` leaves `abcdeXY`. `type "text" into <field>` still sets the whole text.

Future<Map<String, dynamic>> _rpc(
    WidgetTester tester, String method, Map<String, dynamic> params) async {
  String? raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex
      .dispatch(
          ProbeRequest(jsonrpc: '2.0', id: 1, method: method, params: params))
      .whenComplete(() => done = true);
  for (var i = 0; i < 100 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 50));
  }
  await call;
  return jsonDecode(raw!) as Map<String, dynamic>;
}

const _bare = {'kind': 'text', 'text': ''};

void main() {
  test('the agent reports the type_at_caret capability', () {
    expect(probeAgentCapabilities, contains('type_at_caret'));
  });

  Future<(TextEditingController, List<String>)> field(
      WidgetTester tester, String text,
      {int? caret}) async {
    final c = TextEditingController(text: text);
    final focus = FocusNode();
    final changes = <String>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
          body: TextField(
              key: const ValueKey('f'),
              controller: c,
              focusNode: focus,
              onChanged: changes.add)),
    ));
    focus.requestFocus();
    await tester.pump();
    if (caret != null) c.selection = TextSelection.collapsed(offset: caret);
    return (c, changes);
  }

  testWidgets(
      'a bare type after erase keeps what is left and adds the text (Maestro eraseText then inputText)',
      (tester) async {
    final (c, changes) = await field(tester, 'abcde', caret: 5);
    final res = await _rpc(
        tester, ProbeMethods.type_, {'selector': _bare, 'text': 'XY'});
    expect(res['error'], isNull);
    expect(c.text, 'abcdeXY');
    expect(changes, ['abcdeXY'],
        reason: 'onChanged runs, as for keyboard input');
  });

  testWidgets('a bare type goes in at the caret, not at the end',
      (tester) async {
    final (c, _) = await field(tester, 'abcd', caret: 2);
    await _rpc(tester, ProbeMethods.type_, {'selector': _bare, 'text': 'XY'});
    expect(c.text, 'abXYcd');
    expect(c.selection, const TextSelection.collapsed(offset: 4),
        reason:
            'the caret ends after the inserted text, so a second type follows it');
    await _rpc(tester, ProbeMethods.type_, {'selector': _bare, 'text': '!'});
    expect(c.text, 'abXY!cd');
  });

  testWidgets('a bare type over a selection replaces the selection only',
      (tester) async {
    final (c, _) = await field(tester, 'abcdef');
    c.selection = const TextSelection(baseOffset: 1, extentOffset: 4);
    await _rpc(tester, ProbeMethods.type_, {'selector': _bare, 'text': 'Z'});
    expect(c.text, 'aZef');
  });

  testWidgets(
      'a field that was only focused (caret at the end) gets the text at the end',
      (tester) async {
    final (c, _) = await field(tester, 'abc');
    expect(c.selection.baseOffset, 3,
        reason: 'focusing a field puts the caret at the end of its text');
    await _rpc(tester, ProbeMethods.type_, {'selector': _bare, 'text': 'XY'});
    expect(c.text, 'abcXY');
  });

  testWidgets('an empty field ends up with the text, as before',
      (tester) async {
    final (c, _) = await field(tester, '');
    await _rpc(
        tester, ProbeMethods.type_, {'selector': _bare, 'text': 'hello'});
    expect(c.text, 'hello');
  });

  testWidgets('an empty text changes nothing', (tester) async {
    final (c, _) = await field(tester, 'abc', caret: 3);
    final res =
        await _rpc(tester, ProbeMethods.type_, {'selector': _bare, 'text': ''});
    expect(res['error'], isNull);
    expect(c.text, 'abc');
  });

  testWidgets('a text with a quote and an emoji is inserted whole',
      (tester) async {
    final (c, _) = await field(tester, 'a', caret: 1);
    await _rpc(tester, ProbeMethods.type_,
        {'selector': _bare, 'text': '"b"\u{1F600}'});
    expect(c.text, 'a"b"\u{1F600}');
  });

  testWidgets('type into a named field still sets the whole text',
      (tester) async {
    final (c, _) = await field(tester, 'abcde', caret: 5);
    final res = await _rpc(tester, ProbeMethods.type_, {
      'selector': {'kind': 'id', 'text': '#f'},
      'text': 'XY',
    });
    expect(res['error'], isNull);
    expect(c.text, 'XY');
  });

  testWidgets(
      'a bare type with nothing focused still fails with the same message',
      (tester) async {
    await tester.pumpWidget(MaterialApp(
        home: Scaffold(
            body: TextField(controller: TextEditingController(text: 'abc')))));
    final res = await _rpc(
        tester, ProbeMethods.type_, {'selector': _bare, 'text': 'x'});
    expect(jsonEncode(res['error']), contains('no text field has focus'));
  });
}
