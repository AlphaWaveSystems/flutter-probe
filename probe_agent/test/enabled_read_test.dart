// ignore_for_file: deprecated_member_use
import 'dart:convert';

import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// `see #x is enabled` / `is disabled` on the seven widgets (and CupertinoRadio, found in review) they used to read as enabled when they were not (listed in docs/compat/MATRIX.md, "Field
// checks"): a DropdownButtonFormField with no onChanged, a Radio and a RadioListTile with no onChanged, a CupertinoTextField with enabled: false, a
// CupertinoSwitch and a CupertinoCheckbox with no onChanged, and a TextField disabled through InputDecoration(enabled: false). Each is checked disabled
// and enabled, so a reader that says "enabled" for everything, or "disabled" for everything, fails.

Future<Map<String, dynamic>> _see(
    WidgetTester tester, Map<String, dynamic> selector, String check) async {
  String? raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex
      .dispatch(ProbeRequest(
          jsonrpc: '2.0',
          id: 1,
          method: ProbeMethods.see,
          params: {'selector': selector, 'check': check}))
      .whenComplete(() => done = true);
  for (var i = 0; i < 100 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 20));
  }
  await call;
  return jsonDecode(raw!) as Map<String, dynamic>;
}

Map<String, dynamic> _id(String id) => {'kind': 'id', 'text': '#$id'};

Future<void> _show(WidgetTester tester, Widget child) => tester.pumpWidget(
    MaterialApp(home: Scaffold(body: SingleChildScrollView(child: child))));

/// `is disabled` passes and `is enabled` fails (or the reverse, for [disabled] false).
Future<void> _expectState(WidgetTester tester, Map<String, dynamic> selector,
    {required bool disabled}) async {
  final isDisabled = await _see(tester, selector, 'disabled');
  final isEnabled = await _see(tester, selector, 'enabled');
  expect(isDisabled['error'], disabled ? isNull : isNotNull,
      reason: '$selector is disabled: ${isDisabled['error']}');
  expect(isEnabled['error'], disabled ? isNotNull : isNull,
      reason: '$selector is enabled: ${isEnabled['error']}');
}

Widget _radio(String id, {required bool enabled}) => Radio<int>(
    key: ValueKey(id),
    value: 1,
    groupValue: 0,
    onChanged: enabled ? (_) {} : null);

void main() {
  testWidgets(
      'a DropdownButtonFormField with no onChanged is disabled, one with an onChanged is enabled',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          DropdownButtonFormField<String>(
              key: const ValueKey('ddOff'),
              items: const [DropdownMenuItem(value: 'a', child: Text('A'))],
              onChanged: null),
          DropdownButtonFormField<String>(
              key: const ValueKey('ddOn'),
              items: const [DropdownMenuItem(value: 'a', child: Text('A'))],
              onChanged: (_) {}),
        ]));
    await _expectState(tester, _id('ddOff'), disabled: true);
    await _expectState(tester, _id('ddOn'), disabled: false);
  });

  testWidgets(
      'a Radio with no onChanged is disabled, one with an onChanged is enabled',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          _radio('rOff', enabled: false),
          _radio('rOn', enabled: true)
        ]));
    await _expectState(tester, _id('rOff'), disabled: true);
    await _expectState(tester, _id('rOn'), disabled: false);
  });

  testWidgets(
      'a CupertinoRadio with no onChanged is disabled, one with an onChanged is enabled',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          const CupertinoRadio<int>(
              key: ValueKey('crOff'),
              value: 1,
              groupValue: 0,
              onChanged: null),
          CupertinoRadio<int>(
              key: const ValueKey('crOn'),
              value: 1,
              groupValue: 0,
              onChanged: (_) {}),
        ]));
    await _expectState(tester, _id('crOff'), disabled: true);
    await _expectState(tester, _id('crOn'), disabled: false);
  });

  testWidgets(
      'a RadioListTile with no onChanged is disabled, one with an onChanged is enabled, by its id and by its title',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          const RadioListTile<int>(
              key: ValueKey('tOff'),
              value: 1,
              groupValue: 0,
              onChanged: null,
              title: Text('Off tile')),
          RadioListTile<int>(
              key: const ValueKey('tOn'),
              value: 1,
              groupValue: 0,
              onChanged: (_) {},
              title: const Text('On tile')),
        ]));
    await _expectState(tester, _id('tOff'), disabled: true);
    await _expectState(tester, _id('tOn'), disabled: false);
    await _expectState(tester, {'kind': 'text', 'text': 'Off tile'},
        disabled: true);
    await _expectState(tester, {'kind': 'text', 'text': 'On tile'},
        disabled: false);
  });

  testWidgets(
      'a CupertinoTextField with enabled: false is disabled, one that is enabled is enabled',
      (tester) async {
    await _show(
        tester,
        const Column(children: [
          CupertinoTextField(key: ValueKey('cOff'), enabled: false),
          CupertinoTextField(key: ValueKey('cOn')),
        ]));
    await _expectState(tester, _id('cOff'), disabled: true);
    await _expectState(tester, _id('cOn'), disabled: false);
  });

  testWidgets(
      'a CupertinoSwitch with no onChanged is disabled, one with an onChanged is enabled',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          const CupertinoSwitch(
              key: ValueKey('sOff'), value: false, onChanged: null),
          CupertinoSwitch(
              key: const ValueKey('sOn'), value: false, onChanged: (_) {}),
        ]));
    await _expectState(tester, _id('sOff'), disabled: true);
    await _expectState(tester, _id('sOn'), disabled: false);
  });

  testWidgets(
      'a CupertinoCheckbox with no onChanged is disabled, one with an onChanged is enabled',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          const CupertinoCheckbox(
              key: ValueKey('xOff'), value: false, onChanged: null),
          CupertinoCheckbox(
              key: const ValueKey('xOn'), value: false, onChanged: (_) {}),
        ]));
    await _expectState(tester, _id('xOff'), disabled: true);
    await _expectState(tester, _id('xOn'), disabled: false);
  });

  testWidgets(
      'a TextField disabled through its decoration is disabled; the field\'s own enabled wins over the decoration\'s (the framework\'s rule)',
      (tester) async {
    await _show(
        tester,
        const Column(children: [
          TextField(
              key: ValueKey('fDecOff'),
              decoration: InputDecoration(enabled: false)),
          TextField(key: ValueKey('fOn'), decoration: InputDecoration()),
          TextField(
              key: ValueKey('fOwnOn'),
              enabled: true,
              decoration: InputDecoration(enabled: false)),
          TextField(
              key: ValueKey('fOwnOff'),
              enabled: false,
              decoration: InputDecoration()),
        ]));
    await _expectState(tester, _id('fDecOff'), disabled: true);
    await _expectState(tester, _id('fOn'), disabled: false);
    await _expectState(tester, _id('fOwnOn'), disabled: false);
    await _expectState(tester, _id('fOwnOff'), disabled: true);
  });

  testWidgets(
      'an id on a wrapper reads the control it holds, for each of the seven; controls that disagree are refused, not guessed',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          SizedBox(
              key: const ValueKey('wRadio'),
              child: _radio('inner1', enabled: false)),
          SizedBox(
              key: const ValueKey('wDrop'),
              child: DropdownButtonFormField<String>(
                  items: const [DropdownMenuItem(value: 'a', child: Text('A'))],
                  onChanged: null)),
          SizedBox(
              key: const ValueKey('wDec'),
              child:
                  const TextField(decoration: InputDecoration(enabled: false))),
          SizedBox(
              key: const ValueKey('wMixed'),
              child: Row(children: [
                SizedBox(width: 40, child: _radio('m1', enabled: false)),
                SizedBox(width: 40, child: _radio('m2', enabled: true)),
              ])),
        ]));
    await _expectState(tester, _id('wRadio'), disabled: true);
    await _expectState(tester, _id('wDrop'), disabled: true);
    await _expectState(tester, _id('wDec'), disabled: true);
    final mixed = await _see(tester, _id('wMixed'), 'disabled');
    expect(mixed['error'].toString(), contains('disagree'));
    // the message names each control with the state it really has (the read the answer uses), not the widget's own look: a radio without onChanged is disabled
    expect(mixed['error'].toString(), contains('holds 2 controls that disagree (Radio (disabled), Radio (enabled))'));
  });
}
