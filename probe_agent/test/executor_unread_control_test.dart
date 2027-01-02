import 'dart:convert';

import 'package:flutter/material.dart' as m;
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';

// Issue #852: a control of another library with the framework's name (package:material_ui's ElevatedButton, cupertino_ui's
// CupertinoSwitch) is not the class the agent reads, and `is enabled` passed on a disabled one. The agent reads such a
// control from the Semantics it builds (design_library_neutral_test.dart) and refuses the state check, rather than guess, when they do
// not say. These stand-ins are such classes, with the framework's names, not its types, and they build no Semantics.
class ElevatedButton extends StatelessWidget {
  const ElevatedButton(
      {super.key, required this.onPressed, required this.child});
  final VoidCallback? onPressed;
  final Widget child;
  @override
  Widget build(BuildContext context) =>
      GestureDetector(onTap: onPressed, child: child);
}

class Checkbox extends StatelessWidget {
  const Checkbox({super.key, required this.value, required this.onChanged});
  final bool value;
  final ValueChanged<bool?>? onChanged;
  @override
  Widget build(BuildContext context) => GestureDetector(
      onTap: () => onChanged?.call(!value), child: Text(value ? '[x]' : '[ ]'));
}

class CupertinoSwitch extends StatelessWidget {
  const CupertinoSwitch(
      {super.key, required this.value, required this.onChanged});
  final bool value;
  final ValueChanged<bool>? onChanged;
  @override
  Widget build(BuildContext context) => GestureDetector(
      onTap: () => onChanged?.call(!value), child: Text(value ? 'on' : 'off'));
}

// A generic one: its runtime type is `Radio<int>`, still the name of a control the agent reads.
class Radio<T> extends StatelessWidget {
  const Radio({super.key, required this.value});
  final T value;
  @override
  Widget build(BuildContext context) => Text('$value');
}

// Lookalikes of the other controls `is enabled` reads (issue #852, the controls read since FP-326's follow-up). Each is a stand-in with the framework's
// name and none of its type: a disabled one must not pass `is enabled`.
class RadioListTile<T> extends StatelessWidget {
  const RadioListTile({super.key, required this.value});
  final T value;
  @override
  Widget build(BuildContext context) => Text('tile $value');
}

class CupertinoRadio<T> extends StatelessWidget {
  const CupertinoRadio({super.key, required this.value});
  final T value;
  @override
  Widget build(BuildContext context) => Text('cr $value');
}

class CupertinoCheckbox extends StatelessWidget {
  const CupertinoCheckbox({super.key, required this.value, required this.onChanged});
  final bool value;
  final ValueChanged<bool?>? onChanged;
  @override
  Widget build(BuildContext context) => GestureDetector(onTap: () => onChanged?.call(!value), child: Text(value ? '[x]' : '[ ]'));
}

class CupertinoTextField extends StatelessWidget {
  const CupertinoTextField({super.key, this.enabled = true});
  final bool enabled;
  @override
  Widget build(BuildContext context) => Text(enabled ? 'field' : 'field (off)');
}

class DropdownButtonFormField<T> extends StatelessWidget {
  const DropdownButtonFormField({super.key, required this.onChanged});
  final ValueChanged<T?>? onChanged;
  @override
  Widget build(BuildContext context) => const Text('dropdown');
}

class Slider extends StatelessWidget {
  const Slider({super.key, required this.value, required this.onChanged});
  final double value;
  final ValueChanged<double>? onChanged;
  @override
  Widget build(BuildContext context) => Text('slider $value');
}

class PopupMenuButton<T> extends StatelessWidget {
  const PopupMenuButton({super.key, this.enabled = true});
  final bool enabled;
  @override
  Widget build(BuildContext context) => const Text('menu');
}

// A lookalike that builds its child directly, so the number of elements between it and the target is exact.
class FilledButton extends StatelessWidget {
  const FilledButton({super.key, required this.onPressed, required this.child});
  final VoidCallback? onPressed;
  final Widget child;
  @override
  Widget build(BuildContext context) => child;
}

// A pass-through lookalike for `is checked`.
class CheckboxListTile extends StatelessWidget {
  const CheckboxListTile({super.key, required this.child});
  final Widget child;
  @override
  Widget build(BuildContext context) => child;
}

Widget _nest(int n, Widget child) => n == 0
    ? child
    : Padding(padding: EdgeInsets.zero, child: _nest(n - 1, child));

// An app's own control with its own name: not the framework's name, so the agent's old rule applies.
class LoginButton extends StatelessWidget {
  const LoginButton({super.key});
  @override
  Widget build(BuildContext context) =>
      GestureDetector(onTap: () {}, child: const Text('Log in'));
}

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

Future<void> _pump(WidgetTester tester, List<Widget> children) =>
    tester.pumpWidget(
        m.MaterialApp(home: m.Scaffold(body: Column(children: children))));

void main() {
  testWidgets(
      'a disabled ElevatedButton of another library: is enabled and is disabled refuse instead of guessing',
      (tester) async {
    await _pump(tester, [
      const ElevatedButton(
          key: ValueKey('off'), onPressed: null, child: Text('Off'))
    ]);
    for (final check in ['enabled', 'disabled']) {
      expect(await _see('off', check), contains('cannot be evaluated'),
          reason: 'is $check');
      expect(await _see('off', check), contains('issue #852'));
      expect(await _see('off', check, negated: true),
          contains('cannot be evaluated'),
          reason: "don't see ... is $check must not pass");
    }
  });

  testWidgets(
      'a text inside such a button refuses too (the nearest control decides)',
      (tester) async {
    await _pump(tester, [
      const ElevatedButton(
          onPressed: null, child: Text('Submit', key: ValueKey('label')))
    ]);
    expect(await _see('label', 'enabled'),
        contains('the target is inside an ElevatedButton'));
  });

  testWidgets(
      'a Checkbox and a CupertinoSwitch of another library: is checked refuses, positive and negated',
      (tester) async {
    await _pump(tester, [
      Checkbox(key: const ValueKey('cb'), value: true, onChanged: (_) {}),
      CupertinoSwitch(
          key: const ValueKey('cs'), value: false, onChanged: (_) {}),
      const Radio<int>(key: ValueKey('rd'), value: 1),
    ]);
    for (final id in ['cb', 'cs', 'rd']) {
      expect(await _see(id, 'checked'), contains('cannot be evaluated'),
          reason: id);
      expect(await _see(id, 'checked', negated: true),
          contains('cannot be evaluated'),
          reason: "$id: don't see ... is checked must not pass");
    }
  });

  testWidgets('the framework controls are read as before', (tester) async {
    await _pump(tester, [
      const m.ElevatedButton(
          key: ValueKey('fm_off'), onPressed: null, child: Text('Off')),
      m.ElevatedButton(
          key: const ValueKey('fm_on'),
          onPressed: () {},
          child: const Text('On')),
      m.Checkbox(key: const ValueKey('fm_cb'), value: true, onChanged: (_) {}),
      SizedBox(
          width: 300, child: m.TextFormField(key: const ValueKey('fm_tff'))),
    ]);
    expect(await _see('fm_off', 'disabled'), isNull);
    expect(await _see('fm_off', 'enabled'), contains('is disabled'));
    expect(await _see('fm_on', 'enabled'), isNull);
    expect(await _see('fm_cb', 'checked'), isNull);
    expect(await _see('fm_tff', 'enabled'), isNull,
        reason:
            'a framework control the agent does not read keeps the old rule');
  });

  testWidgets("an app's own control with its own name keeps the old rule",
      (tester) async {
    await _pump(tester, [const LoginButton(key: ValueKey('login'))]);
    expect(await _see('login', 'enabled'), isNull);
  });

  testWidgets(
      'a keyed wrapper around a lookalike refuses too, positive and negated (the readers look below the target)',
      (tester) async {
    await _pump(tester, [
      SizedBox(
          key: const ValueKey('w_cb'),
          child: Checkbox(value: true, onChanged: (_) {})),
      const SizedBox(
          key: ValueKey('w_btn'),
          child: ElevatedButton(onPressed: null, child: Text('Off'))),
    ]);
    expect(
        await _see('w_cb', 'checked'), contains('the target holds a Checkbox'));
    expect(await _see('w_cb', 'checked', negated: true),
        contains('cannot be evaluated'),
        reason: "don't see #w is checked must not pass");
    for (final check in ['enabled', 'disabled']) {
      expect(await _see('w_btn', check),
          contains('the target holds an ElevatedButton'),
          reason: check);
      expect(await _see('w_btn', check, negated: true),
          contains('cannot be evaluated'),
          reason: 'negated $check');
    }
  });

  testWidgets('the message says what to do instead', (tester) async {
    await _pump(tester, [
      const ElevatedButton(
          key: ValueKey('off'), onPressed: null, child: Text('Off'))
    ]);
    final message = await _see('off', 'enabled');
    expect(message, contains('the target is an ElevatedButton'));
    expect(message, contains('Assert on its text or content instead'));
    expect(message, contains('https://flutterprobe.dev/tools/agent/'));
  });

  testWidgets(
      'a lookalike above the target refuses however far up it is: no old answer past 40 ancestors',
      (tester) async {
    for (final n in [39, 40, 150]) {
      await _pump(tester, [
        FilledButton(
            onPressed: null,
            child: _nest(n, const Text('Deep', key: ValueKey('deep'))))
      ]);
      for (final check in ['enabled', 'disabled']) {
        expect(await _see('deep', check),
            contains('the target is inside a FilledButton'),
            reason: '$n paddings between, is $check');
      }
      await _pump(tester, [
        CheckboxListTile(
            child: _nest(n, const Text('Deep', key: ValueKey('deep'))))
      ]);
      expect(await _see('deep', 'checked'),
          contains('the target is inside a CheckboxListTile'),
          reason: '$n paddings between, is checked');
    }
  });

  testWidgets(
      'is checked on a wrapper that also holds a lookalike refuses instead of answering from the framework box',
      (tester) async {
    for (final other in <Widget>[
      Checkbox(value: false, onChanged: (_) {}),
      const CupertinoCheckbox(value: false, onChanged: null),
      const Radio<int>(value: 1),
    ]) {
      for (final first in [true, false]) {
        final read = m.Checkbox(value: true, onChanged: (_) {});
        await _pump(tester, [
          SizedBox(
              key: const ValueKey('both'),
              child: Row(children: first ? [other, read] : [read, other])),
        ]);
        for (final negated in [false, true]) {
          expect(await _see('both', 'checked', negated: negated),
              contains('cannot be evaluated'),
              reason:
                  '${other.runtimeType} first=$first negated=$negated');
        }
      }
    }
  });

  testWidgets(
      'a wrapper around a framework button keeps the old rule, whatever the button holds',
      (tester) async {
    await _pump(tester, [
      SizedBox(
        key: const ValueKey('w_fm'),
        child: m.ElevatedButton(
            onPressed: () {}, child: Checkbox(value: false, onChanged: (_) {})),
      ),
    ]);
    expect(await _see('w_fm', 'enabled'), isNull,
        reason:
            'the framework button is the control below; a lookalike inside it is not');
  });

  // The seven controls that `is enabled` reads since the follow-up of FP-326 (and CupertinoRadio): each name is in the table the refusal uses, so a
  // control of another library with that name refuses, by its id, below a wrapper, and negated, and a framework one is read.
  testWidgets('a disabled lookalike of each control read since the follow-up refuses is enabled and is disabled, also negated and below a wrapper',
      (tester) async {
    await _pump(tester, [
      const Radio<int>(key: ValueKey('l_Radio'), value: 1),
      const RadioListTile<int>(key: ValueKey('l_RadioListTile'), value: 1),
      const CupertinoRadio<int>(key: ValueKey('l_CupertinoRadio'), value: 1),
      const CupertinoSwitch(key: ValueKey('l_CupertinoSwitch'), value: false, onChanged: null),
      const CupertinoCheckbox(key: ValueKey('l_CupertinoCheckbox'), value: false, onChanged: null),
      const CupertinoTextField(key: ValueKey('l_CupertinoTextField'), enabled: false),
      const DropdownButtonFormField<int>(key: ValueKey('l_DropdownButtonFormField'), onChanged: null),
      const Slider(key: ValueKey('l_Slider'), value: 1, onChanged: null),
      const PopupMenuButton<int>(key: ValueKey('l_PopupMenuButton'), enabled: false),
      const SizedBox(key: ValueKey('w_Radio'), child: Radio<int>(value: 1)),
    ]);
    for (final name in ['Radio', 'RadioListTile', 'CupertinoRadio', 'CupertinoSwitch', 'CupertinoCheckbox', 'CupertinoTextField', 'DropdownButtonFormField', 'Slider', 'PopupMenuButton']) {
      for (final check in ['enabled', 'disabled']) {
        final message = await _see('l_$name', check);
        expect(message, contains('cannot be evaluated'), reason: '$name is $check');
        expect(message, contains('the target is a'), reason: name);
        expect(message, contains(name), reason: name);
        expect(await _see('l_$name', check, negated: true), contains('cannot be evaluated'), reason: "don't see $name is $check must not pass");
      }
    }
    expect(await _see('w_Radio', 'disabled'), contains('the target holds a Radio'));
  });
}
