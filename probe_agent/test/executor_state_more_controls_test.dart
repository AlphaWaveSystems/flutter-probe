// ignore_for_file: deprecated_member_use
import 'dart:convert';

import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// Issue #864: `is enabled` passed on a disabled dropdown, popup menu button, Cupertino button, slider or chip, since the agent did not read
// them. Issue #865: `is checked` on a wrapper holding several checkables answered from the first one in tree order.

Future<String?> _see(String id, String check, {bool negated = false}) async {
  String? sent;
  final executor = ProbeExecutor((msg) => sent = msg);
  await executor.dispatch(
      ProbeRequest(jsonrpc: '2.0', id: 1, method: ProbeMethods.see, params: {
    'selector': {'kind': 'id', 'text': '#$id'},
    'check': check,
    if (negated) 'negated': true,
  }));
  final error = (jsonDecode(sent!) as Map<String, dynamic>)['error'];
  return error == null ? null : '$error';
}

Future<void> _show(WidgetTester tester, Widget child) =>
    tester.pumpWidget(MaterialApp(
        home: Scaffold(
            body: SizedBox(
                key: const ValueKey('wrap'), child: Center(child: child)))));

/// A control with the id `own`, with a text of the id `label` in it where it can hold one.
typedef _Build = Widget Function(bool on);

const _own = ValueKey('own');
const _label = Text('Label', key: ValueKey('label'));

final Map<String, _Build> _withLabel = {
  'DropdownButton': (on) => DropdownButton<int>(
      key: _own,
      value: 1,
      items: const [DropdownMenuItem(value: 1, child: _label)],
      onChanged: on ? (_) {} : null),
  'PopupMenuButton': (on) => PopupMenuButton<int>(
      key: _own,
      enabled: on,
      itemBuilder: (_) => const [PopupMenuItem(value: 1, child: Text('One'))],
      child: _label),
  'CupertinoButton': (on) =>
      CupertinoButton(key: _own, onPressed: on ? () {} : null, child: _label),
  'FilterChip': (on) =>
      FilterChip(key: _own, label: _label, onSelected: on ? (_) {} : null),
  'ChoiceChip': (on) => ChoiceChip(
      key: _own,
      label: _label,
      selected: false,
      onSelected: on ? (_) {} : null),
  'ActionChip': (on) =>
      ActionChip(key: _own, label: _label, onPressed: on ? () {} : null),
  'InputChip': (on) => InputChip(
      key: _own, label: _label, isEnabled: on, onPressed: () {}),
  'InputChip with nothing to do': (on) =>
      InputChip(key: _own, label: _label, onPressed: on ? () {} : null),
  'SwitchListTile': (on) => SwitchListTile(
      key: _own, title: _label, value: true, onChanged: on ? (_) {} : null),
  'CheckboxListTile': (on) => CheckboxListTile(
      key: _own, title: _label, value: true, onChanged: on ? (_) {} : null),
};

final Map<String, _Build> _noLabel = {
  'DropdownButton with no items': (on) => DropdownButton<int>(
      key: _own,
      items: on ? const [DropdownMenuItem(value: 1, child: Text('1'))] : null,
      onChanged: (_) {}),
  'Slider': (on) =>
      Slider(key: _own, value: 0.5, onChanged: on ? (_) {} : null),
  'RangeSlider': (on) => RangeSlider(
      key: _own,
      values: const RangeValues(0.2, 0.8),
      onChanged: on ? (_) {} : null),
  'CupertinoSlider': (on) =>
      CupertinoSlider(key: _own, value: 0.5, onChanged: on ? (_) {} : null),
};

void main() {
  for (final entry in {..._withLabel, ..._noLabel}.entries) {
    final ids = [
      'own',
      'wrap',
      if (_withLabel.containsKey(entry.key)) 'label',
    ];
    testWidgets(
        'is enabled and is disabled read a ${entry.key}: itself, a wrapper around it and a text in it',
        (tester) async {
      await _show(tester, entry.value(false));
      for (final id in ids) {
        expect(await _see(id, 'disabled'), isNull,
            reason: 'off: #$id is disabled');
        expect(await _see(id, 'enabled'), contains('is disabled'),
            reason: 'off: #$id is enabled must fail');
        expect(await _see(id, 'disabled', negated: true), isNotNull,
            reason: "off: don't see #$id is disabled must fail");
      }
      await _show(tester, entry.value(true));
      for (final id in ids) {
        expect(await _see(id, 'enabled'), isNull, reason: 'on: #$id is enabled');
        expect(await _see(id, 'disabled'), contains('is enabled'),
            reason: 'on: #$id is disabled must fail');
      }
    });
  }

  testWidgets(
      'a wrapper holding an enabled button and a disabled slider refuses instead of reading as enabled',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          ElevatedButton(onPressed: () {}, child: const Text('On')),
          const Slider(value: 0.5, onChanged: null),
        ]));
    for (final check in ['enabled', 'disabled']) {
      expect(await _see('wrap', check),
          contains('holds 2 controls that disagree'));
      expect(await _see('wrap', check, negated: true),
          contains('cannot be evaluated'));
    }
  });

  testWidgets('a plain Chip is not a control: the old rule applies',
      (tester) async {
    await _show(tester, const Chip(key: _own, label: _label));
    expect(await _see('own', 'enabled'), isNull);
    expect(await _see('label', 'enabled'), isNull);
  });

  testWidgets(
      'is checked on a wrapper whose checkables disagree refuses, in either order, positive and negated',
      (tester) async {
    for (final values in [
      [true, false],
      [false, true],
    ]) {
      await _show(
          tester,
          Row(children: [
            for (final v in values) Checkbox(value: v, onChanged: (_) {})
          ]));
      for (final negated in [false, true]) {
        final message = await _see('wrap', 'checked', negated: negated);
        expect(message, contains('holds 2 controls that disagree'),
            reason: '$values negated=$negated');
        expect(message, contains('put the id on the control to check'));
      }
    }
  });

  testWidgets('is checked on a wrapper whose checkables agree is their answer',
      (tester) async {
    Widget pair(bool v) => Row(children: [
          Checkbox(value: v, onChanged: (_) {}),
          Switch(value: v, onChanged: (_) {}),
        ]);
    await _show(tester, pair(true));
    expect(await _see('wrap', 'checked'), isNull);
    expect(await _see('wrap', 'checked', negated: true), isNotNull);
    await _show(tester, pair(false));
    expect(await _see('wrap', 'checked'), contains('is not checked'));
    expect(await _see('wrap', 'checked', negated: true), isNull);
  });

  testWidgets(
      'a text deeper than 40 ancestors in a disabled control is disabled',
      (tester) async {
    Widget deep(Widget child) {
      for (var i = 0; i < 60; i++) {
        child = Padding(padding: EdgeInsets.zero, child: child);
      }
      return child;
    }

    final builds = <String, _Build>{
      'a ListTile in a PopupMenuButton': (on) => PopupMenuButton<int>(
          enabled: on,
          itemBuilder: (_) =>
              const [PopupMenuItem(value: 1, child: Text('One'))],
          child: const ListTile(title: _label)),
      '60 levels in an ElevatedButton': (on) =>
          ElevatedButton(onPressed: on ? () {} : null, child: deep(_label)),
    };
    for (final entry in builds.entries) {
      await _show(tester, entry.value(false));
      expect(await _see('label', 'enabled'), contains('is disabled'),
          reason: entry.key);
      expect(await _see('label', 'disabled'), isNull, reason: entry.key);
      await _show(tester, entry.value(true));
      expect(await _see('label', 'enabled'), isNull, reason: entry.key);
    }
  });

  testWidgets(
      'is checked on a wrapper around a group of radios of which one is checked refuses',
      (tester) async {
    await _show(
        tester,
        Column(children: [
          for (final v in [1, 2])
            Radio<int>(value: v, groupValue: 1, onChanged: (_) {})
        ]));
    for (final negated in [false, true]) {
      expect(await _see('wrap', 'checked', negated: negated),
          contains('holds 2 controls that disagree'));
    }
  });

  testWidgets(
      'is checked on a wrapper that also holds a radio whose group cannot be read refuses, in either order',
      (tester) async {
    for (final radio in <Widget>[
      Radio<int>(value: 1, groupValue: null, onChanged: (_) {}),
      RadioListTile<int>(
          value: 1,
          groupValue: null,
          title: const Text('One'),
          onChanged: (_) {}),
    ]) {
      final box = Checkbox(value: true, onChanged: (_) {});
      for (final children in [
        [radio, box],
        [box, radio],
      ]) {
        await _show(tester, Column(children: children));
        for (final negated in [false, true]) {
          final message = await _see('wrap', 'checked', negated: negated);
          expect(message, contains('cannot be evaluated'),
              reason: '${children.first.runtimeType} negated=$negated');
          expect(message, contains('whose group the agent cannot read'));
        }
      }
      await _show(tester, radio);
      expect(await _see('wrap', 'checked'),
          contains('not a checkable control'),
          reason: 'only the radio: the answer it has on its own');
    }
  });
}
