import 'dart:convert';

import 'package:flutter/cupertino.dart' as c;
import 'package:flutter/material.dart' as m;
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_probe_agent/src/device_view.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';

// Issue #852: the controls of package:material_ui and cupertino_ui have the framework's names and none of its types. The agent reads
// their state from the Semantics they build (docs/proposals/agent-design-library-neutral.md, option d). Each stand-in below is a class
// with the framework's name that is not the framework's class, and builds the framework's control: so the Semantics it holds are the
// real ones of the Flutter the test runs on, and the type tests of the agent see another library's class.
// A stand-in that builds no Semantics must keep refusing: executor_unread_control_test.dart.

const _own = ValueKey('own');
const _label = Text('Label', key: ValueKey('label'));
void _none() {}

class _Stand extends StatelessWidget {
  const _Stand(this.real, {super.key});
  final Widget real;
  @override
  Widget build(BuildContext context) => real;
}

class ElevatedButton extends _Stand { const ElevatedButton(super.real, {super.key}); }
class FilledButton extends _Stand { const FilledButton(super.real, {super.key}); }
class OutlinedButton extends _Stand { const OutlinedButton(super.real, {super.key}); }
class TextButton extends _Stand { const TextButton(super.real, {super.key}); }
class IconButton extends _Stand { const IconButton(super.real, {super.key}); }
class FloatingActionButton extends _Stand { const FloatingActionButton(super.real, {super.key}); }
class TextField extends _Stand { const TextField(super.real, {super.key}); }
class CupertinoTextField extends _Stand { const CupertinoTextField(super.real, {super.key}); }
class Switch extends _Stand { const Switch(super.real, {super.key}); }
class CupertinoSwitch extends _Stand { const CupertinoSwitch(super.real, {super.key}); }
class Checkbox extends _Stand { const Checkbox(super.real, {super.key}); }
class CupertinoCheckbox extends _Stand { const CupertinoCheckbox(super.real, {super.key}); }
class Radio<T> extends _Stand { const Radio(super.real, {super.key}); }
class CupertinoRadio<T> extends _Stand { const CupertinoRadio(super.real, {super.key}); }
class SwitchListTile extends _Stand { const SwitchListTile(super.real, {super.key}); }
class CheckboxListTile extends _Stand { const CheckboxListTile(super.real, {super.key}); }
class RadioListTile<T> extends _Stand { const RadioListTile(super.real, {super.key}); }
class FilterChip extends _Stand { const FilterChip(super.real, {super.key}); }
class ChoiceChip extends _Stand { const ChoiceChip(super.real, {super.key}); }
class ActionChip extends _Stand { const ActionChip(super.real, {super.key}); }
class InputChip extends _Stand { const InputChip(super.real, {super.key}); }
class CupertinoButton extends _Stand { const CupertinoButton(super.real, {super.key}); }
class Slider extends _Stand { const Slider(super.real, {super.key}); }
class RangeSlider extends _Stand { const RangeSlider(super.real, {super.key}); }
class CupertinoSlider extends _Stand { const CupertinoSlider(super.real, {super.key}); }
class DropdownButton<T> extends _Stand { const DropdownButton(super.real, {super.key}); }
class DropdownButtonFormField<T> extends _Stand { const DropdownButtonFormField(super.real, {super.key}); }
class PopupMenuButton<T> extends _Stand { const PopupMenuButton(super.real, {super.key}); }

typedef _Build = Widget Function(bool on);

/// Controls whose Semantics say whether they are enabled.
final Map<String, _Build> _enabledControls = {
  'ElevatedButton': (on) => ElevatedButton(m.ElevatedButton(onPressed: on ? _none : null, child: _label), key: _own),
  'FilledButton': (on) => FilledButton(m.FilledButton(onPressed: on ? _none : null, child: _label), key: _own),
  'OutlinedButton': (on) => OutlinedButton(m.OutlinedButton(onPressed: on ? _none : null, child: _label), key: _own),
  'TextButton': (on) => TextButton(m.TextButton(onPressed: on ? _none : null, child: _label), key: _own),
  'IconButton': (on) => IconButton(m.IconButton(onPressed: on ? _none : null, icon: _label), key: _own),
  'FloatingActionButton': (on) => FloatingActionButton(m.FloatingActionButton(onPressed: on ? _none : null, child: _label), key: _own),
  'FilterChip': (on) => FilterChip(m.FilterChip(label: _label, onSelected: on ? (_) {} : null), key: _own),
  'ChoiceChip': (on) => ChoiceChip(m.ChoiceChip(label: _label, selected: false, onSelected: on ? (_) {} : null), key: _own),
  'ActionChip': (on) => ActionChip(m.ActionChip(label: _label, onPressed: on ? _none : null), key: _own),
  'InputChip': (on) => InputChip(m.InputChip(label: _label, onPressed: on ? _none : null), key: _own),
  'SwitchListTile': (on) => SwitchListTile(m.SwitchListTile(title: _label, value: true, onChanged: on ? (_) {} : null), key: _own),
  'CheckboxListTile': (on) => CheckboxListTile(m.CheckboxListTile(title: _label, value: true, onChanged: on ? (_) {} : null), key: _own),
  'RadioListTile': (on) =>
      // ignore: deprecated_member_use
      RadioListTile<int>(m.RadioListTile<int>(title: _label, value: 1, groupValue: 1, onChanged: on ? (_) {} : null), key: _own),
};

final Map<String, _Build> _enabledNoLabel = {
  'TextField': (on) => TextField(m.TextField(enabled: on), key: _own),
  'TextField with a decoration that says it': (on) => TextField(m.TextField(decoration: m.InputDecoration(enabled: on)), key: _own),
  'CupertinoTextField': (on) => CupertinoTextField(c.CupertinoTextField(enabled: on), key: _own),
  'Switch': (on) => Switch(m.Switch(value: true, onChanged: on ? (_) {} : null), key: _own),
  'CupertinoSwitch': (on) => CupertinoSwitch(c.CupertinoSwitch(value: true, onChanged: on ? (_) {} : null), key: _own),
  'Checkbox': (on) => Checkbox(m.Checkbox(value: true, onChanged: on ? (_) {} : null), key: _own),
  'CupertinoCheckbox': (on) => CupertinoCheckbox(c.CupertinoCheckbox(value: true, onChanged: on ? (_) {} : null), key: _own),
  // ignore: deprecated_member_use
  'Radio': (on) => Radio<int>(m.Radio<int>(value: 1, groupValue: 1, onChanged: on ? (_) {} : null), key: _own),
  'CupertinoRadio': (on) =>
      // ignore: deprecated_member_use
      CupertinoRadio<int>(c.CupertinoRadio<int>(value: 1, groupValue: 1, onChanged: on ? (_) {} : null), key: _own),
};

/// Controls that hold a checked state. A chip's is its `selected`.
final Map<String, _Build> _checkedControls = {
  'Checkbox': (on) => Checkbox(m.Checkbox(value: on, onChanged: (_) {}), key: _own),
  'CupertinoCheckbox': (on) => CupertinoCheckbox(c.CupertinoCheckbox(value: on, onChanged: (_) {}), key: _own),
  'Switch': (on) => Switch(m.Switch(value: on, onChanged: (_) {}), key: _own),
  'CupertinoSwitch': (on) => CupertinoSwitch(c.CupertinoSwitch(value: on, onChanged: (_) {}), key: _own),
  // ignore: deprecated_member_use
  'Radio': (on) => Radio<int>(m.Radio<int>(value: 1, groupValue: on ? 1 : 2, onChanged: (_) {}), key: _own),
  'CupertinoRadio': (on) =>
      // ignore: deprecated_member_use
      CupertinoRadio<int>(c.CupertinoRadio<int>(value: 1, groupValue: on ? 1 : 2, onChanged: (_) {}), key: _own),
  // `selected` is the tile's own and says the opposite on purpose: it is not the value of the control.
  'SwitchListTile': (on) => SwitchListTile(m.SwitchListTile(title: _label, selected: !on, value: on, onChanged: (_) {}), key: _own),
  'CheckboxListTile': (on) => CheckboxListTile(m.CheckboxListTile(title: _label, selected: !on, value: on, onChanged: (_) {}), key: _own),
  'RadioListTile': (on) => RadioListTile<int>(
      // ignore: deprecated_member_use
      m.RadioListTile<int>(title: _label, selected: !on, value: 1, groupValue: on ? 1 : 2, onChanged: (_) {}), key: _own),
  'FilterChip': (on) => FilterChip(m.FilterChip(label: _label, selected: on, onSelected: (_) {}), key: _own),
  'ChoiceChip': (on) => ChoiceChip(m.ChoiceChip(label: _label, selected: on, onSelected: (_) {}), key: _own),
};

/// Controls whose Semantics do not say whether they are enabled: a check refuses, whatever they hold.
final Map<String, _Build> _enabledNotSaid = {
  'CupertinoButton': (on) => CupertinoButton(c.CupertinoButton(onPressed: on ? _none : null, child: _label), key: _own),
  'CupertinoButton holding a Semantics that says enabled': (on) => CupertinoButton(
      c.CupertinoButton(onPressed: on ? _none : null, child: Semantics(enabled: true, child: const Text('x'))), key: _own),
  'Slider': (on) => Slider(m.Slider(value: 0.5, onChanged: on ? (_) {} : null), key: _own),
  'RangeSlider': (on) => RangeSlider(m.RangeSlider(values: const m.RangeValues(0.2, 0.8), onChanged: on ? (_) {} : null), key: _own),
  'CupertinoSlider': (on) => CupertinoSlider(c.CupertinoSlider(value: 0.5, onChanged: on ? (_) {} : null), key: _own),
  'DropdownButton': (on) => DropdownButton<int>(
      m.DropdownButton<int>(
          value: 1, items: const [m.DropdownMenuItem(value: 1, child: Text('1'))], onChanged: on ? (_) {} : null),
      key: _own),
  'DropdownButton holding an item that says enabled': (on) => DropdownButton<int>(
      m.DropdownButton<int>(
          value: 1,
          items: [m.DropdownMenuItem(value: 1, child: Semantics(enabled: true, child: const Text('1')))],
          onChanged: on ? (_) {} : null),
      key: _own),
  'DropdownButtonFormField': (on) => DropdownButtonFormField<int>(
      m.DropdownButtonFormField<int>(
          items: const [m.DropdownMenuItem(value: 1, child: Text('1'))], onChanged: on ? (_) {} : null),
      key: _own),
  'PopupMenuButton': (on) =>
      PopupMenuButton<int>(m.PopupMenuButton<int>(enabled: on, itemBuilder: (_) => const []), key: _own),
  'PopupMenuButton holding an enabled button': (on) => PopupMenuButton<int>(
      m.PopupMenuButton<int>(
          enabled: on, itemBuilder: (_) => const [], child: const m.ElevatedButton(onPressed: _none, child: Text('x'))),
      key: _own),
};

Future<String?> _send(String method, Map<String, dynamic> params) async {
  String? sent;
  final executor = ProbeExecutor((msg) => sent = msg);
  await executor.dispatch(ProbeRequest(jsonrpc: '2.0', id: 1, method: method, params: params));
  final error = (jsonDecode(sent!) as Map<String, dynamic>)['error'];
  return error == null ? null : '$error';
}

Future<String?> _see(String id, String check, {bool negated = false}) => _send(ProbeMethods.see, {
      'selector': {'kind': 'id', 'text': '#$id'},
      'check': check,
      if (negated) 'negated': true,
    });

Future<String?> _seeText(String text, {int? count, String? state}) => _send(ProbeMethods.see, {
      'selector': {'kind': 'text', 'text': text, if (state != null) 'state_filter': state},
      if (count != null) 'count': count,
    });

Future<void> _show(WidgetTester tester, Widget child) async {
  await tester.pumpWidget(const SizedBox());
  await tester.pumpWidget(m.MaterialApp(
      home: m.Scaffold(body: Center(child: SizedBox(key: const ValueKey('wrap'), width: 400, child: child)))));
}

void main() {
  group('the state of a control of another library is read from the Semantics it builds', () {
    for (final entry in {..._enabledControls, ..._enabledNoLabel}.entries) {
      testWidgets('is enabled and is disabled on a ${entry.key}: itself, a wrapper and its text, also negated', (tester) async {
        final ids = ['own', 'wrap', if (_enabledControls.containsKey(entry.key)) 'label'];
        await _show(tester, entry.value(false));
        for (final id in ids) {
          expect(await _see(id, 'disabled'), isNull, reason: 'off: #$id is disabled');
          expect(await _see(id, 'enabled'), contains('is disabled'), reason: 'off: #$id is enabled must fail');
          expect(await _see(id, 'enabled', negated: true), isNull, reason: "off: don't see #$id is enabled");
          expect(await _see(id, 'disabled', negated: true), isNotNull, reason: "off: don't see #$id is disabled must fail");
        }
        await _show(tester, entry.value(true));
        for (final id in ids) {
          expect(await _see(id, 'enabled'), isNull, reason: 'on: #$id is enabled');
          expect(await _see(id, 'disabled'), contains('is enabled'), reason: 'on: #$id is disabled must fail');
        }
      });
    }

    for (final entry in _checkedControls.entries) {
      testWidgets('is checked on a ${entry.key}: itself and a wrapper, also negated', (tester) async {
        for (final id in ['own', 'wrap', if (entry.key.contains('Tile') || entry.key.contains('Chip')) 'label']) {
          await _show(tester, entry.value(true));
          expect(await _see(id, 'checked'), isNull, reason: 'on: #$id');
          expect(await _see(id, 'checked', negated: true), isNotNull, reason: "on: don't see #$id is checked must fail");
          await _show(tester, entry.value(false));
          expect(await _see(id, 'checked'), contains('is not checked'), reason: 'off: #$id');
          expect(await _see(id, 'checked', negated: true), isNull, reason: 'off: negated #$id');
        }
      });
    }

    testWidgets('a mixed checkbox is not checked, as with the framework class', (tester) async {
      await _show(tester, Checkbox(m.Checkbox(value: null, tristate: true, onChanged: (_) {}), key: _own));
      expect(await _see('own', 'checked'), contains('is not checked'));
    });

    for (final entry in _enabledNotSaid.entries) {
      testWidgets('is enabled refuses on a ${entry.key}, enabled or not', (tester) async {
        for (final on in [true, false]) {
          await _show(tester, entry.value(on));
          for (final id in ['own', 'wrap']) {
            for (final check in ['enabled', 'disabled']) {
              for (final negated in [true, false]) {
                expect(await _see(id, check, negated: negated), contains('cannot be evaluated'),
                    reason: '#$id is $check, on=$on negated=$negated');
              }
            }
          }
        }
      });
    }

    testWidgets('an InputChip that can only be deleted refuses: its Semantics say disabled, and its delete button works', (tester) async {
      await _show(tester, const InputChip(m.InputChip(label: _label, onDeleted: _none), key: _own));
      expect(await _see('own', 'disabled'), contains('cannot be evaluated'));
      expect(await _see('own', 'enabled'), contains('cannot be evaluated'));
    });

    testWidgets('a state word takes a ListTile that can be tapped, and not one that only shows text', (tester) async {
      await _show(
          tester,
          const Column(children: [
            m.ListTile(title: Text('Row'), onTap: _none),
            m.ListTile(title: Text('Row'), onTap: _none, enabled: false),
            m.ListTile(title: Text('Row')),
            m.ListTile(title: Text('Row'), enabled: false),
          ]));
      expect(await _seeText('Row', count: 1, state: 'enabled'), isNull);
      expect(await _seeText('Row', count: 1, state: 'disabled'), isNull);
    });

    testWidgets('a state word on a selector reads it too', (tester) async {
      await _show(
          tester,
          const Column(children: [
            ElevatedButton(m.ElevatedButton(onPressed: null, child: Text('Save'))),
            ElevatedButton(m.ElevatedButton(onPressed: _none, child: Text('Save'))),
          ]));
      expect(await _seeText('Save', count: 1, state: 'enabled'), isNull);
      expect(await _seeText('Save', count: 1, state: 'disabled'), isNull);
    });

    testWidgets('what the button holds does not speak for the button', (tester) async {
      await _show(tester,
          ElevatedButton(m.ElevatedButton(onPressed: null, child: Semantics(enabled: true, child: const Text('x'))), key: _own));
      expect(await _see('own', 'disabled'), isNull);
      expect(await _see('own', 'enabled'), contains('is disabled'));
    });

    testWidgets('ExcludeSemantics around it does not hide the state: the widget is read, not the semantics tree', (tester) async {
      await _show(tester,
          const ExcludeSemantics(child: ElevatedButton(m.ElevatedButton(onPressed: null, child: _label), key: _own)));
      expect(await _see('own', 'disabled'), isNull);
    });
  });

  group('controls that disagree', () {
    testWidgets('a framework button and one of another library that disagree refuse; when they agree that is the answer', (tester) async {
      Widget pair(bool other) => Column(children: [
            const m.ElevatedButton(onPressed: _none, child: Text('a')),
            ElevatedButton(m.ElevatedButton(onPressed: other ? _none : null, child: const Text('b'))),
          ]);
      await _show(tester, pair(false));
      expect(await _see('wrap', 'enabled'), contains('holds 2 controls that disagree'));
      expect(await _see('wrap', 'disabled', negated: true), contains('cannot be evaluated'));
      await _show(tester, pair(true));
      expect(await _see('wrap', 'enabled'), isNull);
    });

    testWidgets('a control that is read and one that is not: the wrapper refuses', (tester) async {
      await _show(
          tester,
          const Column(children: [
            ElevatedButton(m.ElevatedButton(onPressed: _none, child: Text('a'))),
            CupertinoButton(c.CupertinoButton(onPressed: _none, child: Text('b'))),
          ]));
      final message = await _see('wrap', 'enabled');
      expect(message, contains('the target holds a CupertinoButton'));
    });

    testWidgets("an app's class with a control's name that holds two that disagree refuses", (tester) async {
      await _show(
          tester,
          const ElevatedButton(
              Column(children: [
                m.ElevatedButton(onPressed: _none, child: Text('a')),
                m.ElevatedButton(onPressed: null, child: Text('b')),
              ]),
              key: _own));
      expect(await _see('own', 'enabled'), contains('cannot be evaluated'));
      expect(await _see('own', 'disabled'), contains('cannot be evaluated'));
    });

    testWidgets('a radio whose group is not found is not answered from the Semantics around it', (tester) async {
      await _show(
          tester,
          Semantics(
              checked: true,
              // ignore: deprecated_member_use
              child: m.RadioListTile<int>(value: 1, groupValue: null, onChanged: (_) {}, title: const Text('One', key: _own))));
      expect(await _see('own', 'checked'), contains('not a checkable control'));
    });

    testWidgets("an app's own Semantics over a control that says the opposite refuses, for both libraries", (tester) async {
      for (final said in [true, false]) {
        final on = said ? null : _none;
        for (final button in <Widget>[
          m.ElevatedButton(key: _own, onPressed: on, child: const Text('x')),
          ElevatedButton(m.ElevatedButton(onPressed: on, child: const Text('x')), key: _own),
        ]) {
          await _show(tester, Semantics(key: const ValueKey('over'), enabled: said, child: Padding(padding: EdgeInsets.zero, child: button)));
          for (final id in ['over', 'wrap']) {
            for (final negated in [true, false]) {
              final message = await _see(id, 'enabled', negated: negated);
              expect(message, contains('cannot be evaluated'), reason: '$said ${button.runtimeType} #$id negated=$negated');
              expect(message, contains('Semantics'));
            }
          }
          expect(await _see('own', said ? 'disabled' : 'enabled'), isNull, reason: 'the button itself is its own answer');
        }
      }
    });

    testWidgets("an app's own Semantics over a checkbox that says the opposite refuses is checked", (tester) async {
      await _show(tester, Semantics(checked: true, child: m.Checkbox(key: _own, value: false, onChanged: (_) {})));
      expect(await _see('wrap', 'checked'), contains('cannot be evaluated'));
      expect(await _see('wrap', 'checked', negated: true), contains('cannot be evaluated'));
      expect(await _see('own', 'checked'), contains('is not checked'));
    });

    testWidgets('a tile does not speak for the button in it', (tester) async {
      await _show(
          tester,
          const m.ListTile(
              title: Text('Row'), trailing: m.IconButton(key: _own, onPressed: null, icon: m.Icon(m.Icons.add))));
      expect(await _see('own', 'disabled'), isNull);
      expect(await _see('wrap', 'disabled'), isNull, reason: 'the button it holds decides, as before');
    });
  });

  group('a widget the agent has no class or name for', () {
    testWidgets('is read from the Semantics that say its state, where it read as enabled', (tester) async {
      await _show(tester, const m.ListTile(key: _own, enabled: false, title: _label));
      for (final id in ['own', 'wrap', 'label']) {
        expect(await _see(id, 'enabled'), contains('is disabled'), reason: id);
        expect(await _see(id, 'disabled'), isNull, reason: id);
      }
      await _show(tester, const m.ListTile(key: _own, title: _label));
      for (final id in ['own', 'wrap', 'label']) {
        expect(await _see(id, 'enabled'), isNull, reason: id);
      }
    });

    testWidgets('is checked reads an app\'s own control that says it', (tester) async {
      for (final on in [true, false]) {
        await _show(tester, Semantics(key: _own, toggled: on, child: const Text('Dark mode', key: ValueKey('label'))));
        for (final id in ['own', 'wrap', 'label']) {
          expect(await _see(id, 'checked'), on ? isNull : contains('is not checked'), reason: '$id $on');
        }
      }
    });

    testWidgets('two that disagree refuse', (tester) async {
      await _show(tester, const Column(children: [m.ListTile(enabled: false, title: Text('a')), m.ListTile(title: Text('b'))]));
      expect(await _see('wrap', 'enabled'), contains('cannot be evaluated'));
      await _show(tester, Column(children: [Semantics(checked: true, child: const Text('a')), Semantics(checked: false, child: const Text('b'))]));
      expect(await _see('wrap', 'checked'), contains('cannot be evaluated'));
    });

    testWidgets('a plain text and a button that says nothing of its state keep the old rule', (tester) async {
      await _show(tester, _label);
      expect(await _see('label', 'enabled'), isNull);
      expect(await _see('label', 'checked'), contains('is not a checkable control'));
      await _show(tester, Semantics(key: _own, button: true, child: const Text('Mine')));
      expect(await _see('own', 'enabled'), isNull);
    });
  });

  group('routes', () {
    // No Scaffold, Dialog, BottomSheet or CupertinoPageScaffold on the route that closes.
    testWidgets('a tap waits for a route with no design class to finish closing', (tester) async {
      var taps = 0;
      final nav = GlobalKey<NavigatorState>();
      await tester.pumpWidget(WidgetsApp(
        color: const Color(0xFFFFFFFF),
        navigatorKey: nav,
        onGenerateRoute: (_) => PageRouteBuilder<void>(
            pageBuilder: (_, __, ___) => Center(
                child: Listener(
                    onPointerUp: (_) => taps++,
                    child: const SizedBox(key: ValueKey('target'), width: 80, height: 40, child: Text('Go'))))),
      ));
      await tester.pumpAndSettle();
      nav.currentState!.push(RawDialogRoute<void>(
          transitionDuration: const Duration(milliseconds: 400), pageBuilder: (_, __, ___) => const Center(child: Text('Popup'))));
      await tester.pumpAndSettle();
      nav.currentState!.pop();
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 20));

      String? error = 'not answered';
      final done = _send(ProbeMethods.tap, {
        'selector': {'kind': 'id', 'text': '#target'}
      }).then((e) => error = e);
      await tester.pump(const Duration(milliseconds: 100));
      expect(taps, 0, reason: 'the barrier of the closing route still takes the tap');
      for (var i = 0; i < 60 && error == 'not answered'; i++) {
        await tester.pump(const Duration(milliseconds: 50));
      }
      await done;
      expect(error, isNull);
      expect(taps, 1, reason: 'the tap reached the page');
    });
  });

  group('tooltips', () {
    testWidgets('a tooltip of another library is found by its text, and read', (tester) async {
      await _show(tester, Semantics(tooltip: 'Add item', child: const SizedBox(width: 40, height: 40)));
      expect(await _seeText('Add item', count: 1), isNull);
      expect(
          await _send(ProbeMethods.see, {
            'selector': {'kind': 'text', 'text': 'Add'},
            'check': 'contains',
            'check_val': 'Add item'
          }),
          isNull);
    });

    testWidgets("the framework's own is found once, not twice", (tester) async {
      await _show(tester, const m.IconButton(tooltip: 'Add item', onPressed: _none, icon: m.Icon(m.Icons.add)));
      expect(await _seeText('Add item', count: 1), isNull);
      await _show(
          tester,
          Column(children: [
            const m.Tooltip(message: 'Add item', child: SizedBox(width: 40, height: 40)),
            Semantics(tooltip: 'Add item', child: const SizedBox(width: 40, height: 40)),
          ]));
      expect(await _seeText('Add item', count: 2), isNull);
    });
  });

  group('the device view', () {
    testWidgets('marks a control of another library, enabled or not, by its Semantics', (tester) async {
      for (final entry in <String, Widget>{
        'a button': Semantics(button: true, enabled: false, child: const Text('Go')),
        'a switch': Semantics(toggled: false, child: const Text('Go')),
        'a checkbox': Semantics(checked: true, child: const Text('Go')),
      }.entries) {
        await _show(tester, entry.value);
        final marked = collectProbeNodes().where((n) => n.interactive && n.text == 'Go');
        expect(marked, hasLength(1), reason: entry.key);
      }
    });

    testWidgets('lists a framework button no more often than before', (tester) async {
      await _show(tester, const m.ElevatedButton(onPressed: null, child: Text('Go')));
      expect(collectProbeNodes().where((n) => n.interactive).map((n) => n.type), ['ElevatedButton']);
    });
  });
}
