// ignore_for_file: deprecated_member_use
import 'dart:async';
import 'dart:convert';

import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/field_read.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-326: probe.read_field, the agent side of the field checks. Synthetic values only (an invented secret, an invented address).
//
// What these tests pin down, beyond each property of each widget: a property a kind of widget cannot have is `unsupported` and is told apart from "has
// none" (`error: null` with `error` in `supports` is a field with no error; with `error` outside `supports` it is a widget that has no error to read),
// the three selectors of one field answer alike, a Text next to a field is not that field, and a framework that stops building the decorator fails loudly.

const _secret = 'zq-obscured-7731';

Future<Map<String, dynamic>> _call(
    WidgetTester tester, Map<String, dynamic> selector) async {
  late String raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex
      .dispatch(ProbeRequest(
          jsonrpc: '2.0',
          id: 1,
          method: ProbeMethods.readField,
          params: {'selector': selector}))
      .whenComplete(() => done = true);
  for (var i = 0; i < 100 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 20));
  }
  await call;
  return jsonDecode(raw) as Map<String, dynamic>;
}

/// The `field` of a successful answer; fails the test when the call was refused.
Future<Map<String, dynamic>> _fieldBy(
    WidgetTester tester, Map<String, dynamic> selector) async {
  final res = await _call(tester, selector);
  expect(res['error'], isNull, reason: '$selector: ${res['error']}');
  return ((res['result'] as Map)['field'] as Map).cast<String, dynamic>();
}

Future<Map<String, dynamic>> _field(WidgetTester tester, String id) =>
    _fieldBy(tester, {'kind': 'id', 'text': '#$id'});

Future<void> _show(WidgetTester tester, Widget child) async {
  await tester.pumpWidget(MaterialApp(
    home: Scaffold(body: Center(child: SizedBox(width: 320, child: child))),
  ));
}

Future<void> _showCupertino(WidgetTester tester, Widget child) async {
  await tester.pumpWidget(CupertinoApp(
      home: CupertinoPageScaffold(
          child: Center(child: SizedBox(width: 320, child: child)))));
}

List<String> _supports(Map<String, dynamic> f) =>
    (f['supports'] as List).cast<String>();
Map<String, dynamic> _unsupported(Map<String, dynamic> f) =>
    (f['unsupported'] as Map).cast<String, dynamic>();

void main() {
  test('the agent reports the field_checks capability', () {
    expect(probeAgentCapabilities, contains('field_checks'));
    expect(ProbeMethods.readField, 'probe.read_field');
  });

  group('a Material text field', () {
    testWidgets(
        'errorText is the error, and a field without one has none (and can have one)',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            TextField(
                key: const ValueKey('bad'),
                decoration:
                    const InputDecoration(errorText: 'Enter a valid email')),
            TextField(
                key: const ValueKey('good'),
                decoration: const InputDecoration(labelText: 'Name')),
          ]));
      final bad = await _field(tester, 'bad');
      expect(bad['error'], 'Enter a valid email');
      expect(bad['hasError'], true);
      expect(_supports(bad), contains('error'));
      final good = await _field(tester, 'good');
      expect(good['error'], isNull);
      expect(good['hasError'], false);
      expect(_supports(good), contains('error')); // none, not unsupported
      expect(_unsupported(good), isNot(contains('error')));
    });

    testWidgets(
        'a TextFormField has the error of its validator only after validate()',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: TextFormField(
            key: const ValueKey('email'),
            validator: (v) =>
                (v ?? '').contains('@') ? null : 'Enter a valid email',
            decoration: const InputDecoration(labelText: 'Email'),
          ),
        ),
      );
      expect((await _field(tester, 'email'))['error'], isNull);
      form.currentState!.validate();
      await tester.pump();
      final f = await _field(tester, 'email');
      expect(f['error'], 'Enter a valid email');
      expect(f['hasError'], true);
      await tester.enterText(find.byType(TextFormField), 'a@b.invalid');
      form.currentState!.validate();
      await tester.pump();
      expect((await _field(tester, 'email'))['error'], isNull);
    });

    testWidgets(
        'autovalidateMode.always shows the error of the validator without validate()',
        (tester) async {
      await _show(
        tester,
        Form(
          autovalidateMode: AutovalidateMode.always,
          child: TextFormField(
              key: const ValueKey('email'), validator: (v) => 'Required'),
        ),
      );
      await tester.pump();
      expect((await _field(tester, 'email'))['error'], 'Required');
    });

    testWidgets(
        'the error is what the form state says, even when the builder does not draw it',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: FormField<String>(
            key: const ValueKey('quiet'),
            validator: (v) => 'Pick one',
            builder: (state) => const Text('no error is drawn here'),
          ),
        ),
      );
      form.currentState!.validate();
      await tester.pump();
      expect(find.text('Pick one'), findsNothing); // not on the screen
      final f = await _field(tester, 'quiet');
      expect(f['kind'], 'form_field');
      expect(f['error'], 'Pick one'); // the form's state, not pixels
      expect(f['hasError'], true);
    });

    testWidgets(
        'an error given as a widget: a Text and a Text.rich read as plain text, anything else is unsupported with the reason',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            TextField(
                key: const ValueKey('a'),
                decoration: const InputDecoration(error: Text('Widget error'))),
            TextField(
                key: const ValueKey('b'),
                decoration: InputDecoration(
                    error: Text.rich(const TextSpan(children: [
                  TextSpan(text: 'Rich '),
                  TextSpan(text: 'error')
                ])))),
            TextField(
                key: const ValueKey('c'),
                decoration: const InputDecoration(
                    error: Row(children: [Icon(Icons.error), Text('x')]))),
          ]));
      expect((await _field(tester, 'a'))['error'], 'Widget error');
      expect((await _field(tester, 'b'))['error'], 'Rich error');
      final c = await _field(tester, 'c');
      expect(c['error'], isNull);
      expect(_supports(c), isNot(contains('error')));
      expect(_unsupported(c)['error'], contains('Row'));
    });

    testWidgets('hint, label and helper as strings and as widgets', (tester) async {
      // The widget forms of hint (Flutter 3.32) and helper (3.22) are newer than the agent's floor, so the decorations are built through Function.apply: a Flutter
      // that does not have the parameter skips this test instead of failing to compile it.
      InputDecoration widgets(Widget hint, Widget label, Widget helper) =>
          Function.apply(InputDecoration.new, [], {#hint: hint, #label: label, #helper: helper}) as InputDecoration;
      late InputDecoration w;
      late InputDecoration x;
      try {
        w = widgets(const Text('Widget hint'), const Text('Widget label'), const Text('Widget helper'));
        x = widgets(const Row(children: [Text('h')]), const Row(children: [Text('l')]), const Row(children: [Text('p')]));
      } on NoSuchMethodError {
        markTestSkipped('this Flutter has no widget form of InputDecoration.hint');
        return;
      }
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            const TextField(
                key: ValueKey('s'), decoration: InputDecoration(hintText: 'you@example.invalid', labelText: 'Email', helperText: 'We never share it')),
            TextField(key: const ValueKey('w'), decoration: w),
            TextField(key: const ValueKey('x'), decoration: x),
          ]));
      final s = await _field(tester, 's');
      expect([s['hint'], s['label'], s['helper']], ['you@example.invalid', 'Email', 'We never share it']);
      final wf = await _field(tester, 'w');
      expect([wf['hint'], wf['label'], wf['helper']], ['Widget hint', 'Widget label', 'Widget helper']);
      final xf = await _field(tester, 'x');
      expect([xf['hint'], xf['label'], xf['helper']], [null, null, null]);
      for (final p in ['hint', 'label', 'helper']) {
        expect(_supports(xf), isNot(contains(p)), reason: p);
        expect(_unsupported(xf)[p], contains('Row'), reason: p);
      }
    });

    testWidgets(
        'has hint is the configured hint, whether or not the field holds text',
        (tester) async {
      final c = TextEditingController(text: 'typed');
      await _show(
          tester,
          TextField(
              key: const ValueKey('f'),
              controller: c,
              decoration:
                  const InputDecoration(hintText: 'you@example.invalid')));
      // The framework keeps the hint in the tree at no opacity over text, so a text selector still sees it; "has hint" is the configured hint either way.
      final f = await _field(tester, 'f');
      expect(f['hint'], 'you@example.invalid');
      expect(f['value'], 'typed');
    });

    testWidgets(
        'the counter is the text the framework shows, a custom counterText, none for an empty one, and a Text of buildCounter',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            TextField(
                key: const ValueKey('d'),
                maxLength: 20,
                controller: TextEditingController(text: 'hello')),
            TextField(
                key: const ValueKey('c'),
                maxLength: 20,
                decoration: const InputDecoration(counterText: '5 of 20 left')),
            TextField(
                key: const ValueKey('e'),
                maxLength: 20,
                decoration: const InputDecoration(counterText: '')),
            TextField(
                key: const ValueKey('b'),
                maxLength: 20,
                buildCounter: (context,
                        {required currentLength,
                        required isFocused,
                        maxLength}) =>
                    Text('$currentLength chars')),
            TextField(
                key: const ValueKey('n'),
                maxLength: 20,
                buildCounter: (context,
                        {required currentLength,
                        required isFocused,
                        maxLength}) =>
                    const Row(children: [Text('x')])),
            const TextField(key: ValueKey('none')),
          ]));
      expect((await _field(tester, 'd'))['counter'], '5/20');
      expect((await _field(tester, 'c'))['counter'], '5 of 20 left');
      expect((await _field(tester, 'e'))['counter'], isNull);
      expect((await _field(tester, 'b'))['counter'], '0 chars');
      final n = await _field(tester, 'n');
      expect(n['counter'], isNull);
      expect(_supports(n), isNot(contains('counter')));
      expect(_unsupported(n)['counter'], contains('Row'));
      final none = await _field(tester, 'none');
      expect(none['counter'], isNull);
      expect(
          _supports(none),
          contains(
              'counter')); // a field with no counter, not an unreadable one
    });

    testWidgets(
        'max length: the field, a LengthLimitingTextInputFormatter when it is unset, none for noMaxLength and for no limit',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            const TextField(key: ValueKey('m'), maxLength: 20),
            TextField(
                key: ValueKey('fmt'),
                inputFormatters: [LengthLimitingTextInputFormatter(8)]),
            TextField(
                key: ValueKey('both'),
                maxLength: 12,
                inputFormatters: [LengthLimitingTextInputFormatter(8)]),
            const TextField(
                key: ValueKey('no'), maxLength: TextField.noMaxLength),
            const TextField(key: ValueKey('plain')),
          ]));
      expect((await _field(tester, 'm'))['maxLength'], 20);
      expect((await _field(tester, 'fmt'))['maxLength'], 8);
      expect((await _field(tester, 'both'))['maxLength'], 12);
      expect((await _field(tester, 'no'))['maxLength'], isNull);
      final plain = await _field(tester, 'plain');
      expect(plain['maxLength'], isNull);
      expect(_supports(plain), contains('maxLength'));
    });

    testWidgets(
        'value and enabled; an obscured field never returns its value, and says so',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            TextField(
                key: const ValueKey('v'),
                controller: TextEditingController(text: 'dev@example.invalid')),
            TextField(key: const ValueKey('off'), enabled: false),
            TextField(
                key: const ValueKey('pw'),
                obscureText: true,
                maxLength: 20,
                controller: TextEditingController(text: _secret)),
          ]));
      final v = await _field(tester, 'v');
      expect(v['value'], 'dev@example.invalid');
      expect(v['obscured'], false);
      expect(v['enabled'], true);
      expect((await _field(tester, 'off'))['enabled'], false);
      final pw = await _field(tester, 'pw');
      expect(pw['obscured'], true);
      expect(pw['value'], isNull);
      expect(jsonEncode(pw), isNot(contains(_secret))); // nowhere in the answer
      expect(pw['counter'],
          '${_secret.length}/20'); // the counter is on the screen, so it is returned
    });

    testWidgets(
        'a TextField with no decoration has nothing to show, and says what it cannot show',
        (tester) async {
      await _show(
          tester, const TextField(key: ValueKey('bare'), decoration: null));
      final f = await _field(tester, 'bare');
      expect(f['error'], isNull);
      expect(_supports(f), isNot(contains('error')));
      expect(_supports(f), isNot(contains('hint')));
      expect(_supports(f), contains('value'));
    });
  });

  group('one field, whichever way the selector names it', () {
    testWidgets(
        'the field by its key, the EditableText inside, and a Text of its decoration answer alike',
        (tester) async {
      await _show(
        tester,
        TextFormField(
          key: const ValueKey('email'),
          initialValue: 'dev@example.invalid',
          decoration: const InputDecoration(
              labelText: 'Email address',
              hintText: 'you@example.invalid',
              errorText: 'Enter a valid email',
              helperText: 'Work address'),
        ),
      );
      final byKey = await _field(tester, 'email');
      final byLabel =
          await _fieldBy(tester, {'kind': 'text', 'text': 'Email address'});
      final byError = await _fieldBy(
          tester, {'kind': 'text', 'text': 'Enter a valid email'});
      final byEditable = await _fieldBy(
          tester, {'kind': 'text', 'text': 'dev@example.invalid'});
      for (final other in [byLabel, byError, byEditable]) {
        expect(other, byKey);
      }
      expect(byKey['label'], 'Email address');
      expect(byKey['helper'],
          'Work address'); // configured, although the error replaces it on the screen
      expect(byKey['helper'],
          'Work address'); // configured, although the error replaces it on the screen
      expect(byKey['error'], 'Enter a valid email');
      expect(byKey['key'],
          'email'); // the key of the TextFormField around the TextField
    });

    testWidgets(
        'two fields with the same error text are read by id, each its own',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            TextField(
                key: const ValueKey('one'),
                decoration: const InputDecoration(
                    errorText: 'Required', labelText: 'First')),
            TextField(
                key: const ValueKey('two'),
                decoration: const InputDecoration(
                    errorText: 'Required', labelText: 'Second')),
          ]));
      expect((await _field(tester, 'one'))['label'], 'First');
      expect((await _field(tester, 'two'))['label'], 'Second');
    });
  });

  group('what is not one field', () {
    testWidgets(
        'a plain Text next to a field is not a field, and answers nothing of the neighbour',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            const Text('Account'),
            TextField(
                key: const ValueKey('email'),
                decoration:
                    const InputDecoration(errorText: 'Enter a valid email')),
          ]));
      final res = await _call(tester, {'kind': 'text', 'text': 'Account'});
      expect(res['result'], isNull);
      expect(res['error']['code'], ProbeError.assertFailed);
      expect(res['error']['message'], contains('not a form field'));
      expect(jsonEncode(res), isNot(contains('Enter a valid email')));
    });

    testWidgets(
        'a field inside a Card with a title: the title is not the field, the Card is (one field below it)',
        (tester) async {
      await _show(
        tester,
        Card(
          key: const ValueKey('card'),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            const Text('Sign in'),
            TextField(
                key: const ValueKey('email'),
                decoration:
                    const InputDecoration(errorText: 'Enter a valid email')),
          ]),
        ),
      );
      final title = await _call(tester, {'kind': 'text', 'text': 'Sign in'});
      expect(title['error']['code'], ProbeError.assertFailed);
      expect(jsonEncode(title), isNot(contains('Enter a valid email')));
      final card = await _field(tester, 'card');
      expect(card['error'], 'Enter a valid email');
      expect(card['key'], 'email');
    });

    testWidgets(
        'a Text in one list row does not climb to a field in another row',
        (tester) async {
      await _show(
        tester,
        SizedBox(
          height: 300,
          child: ListView(children: [
            const ListTile(title: Text('Row title')),
            TextField(
                key: const ValueKey('email'),
                decoration:
                    const InputDecoration(errorText: 'Enter a valid email')),
          ]),
        ),
      );
      final res = await _call(tester, {'kind': 'text', 'text': 'Row title'});
      expect(res['error']['code'], ProbeError.assertFailed);
    });

    testWidgets(
        'the climb stops at a scrollable: a Text in a list inside a FormField is not that FormField',
        (tester) async {
      await _show(
        tester,
        FormField<int>(
          key: const ValueKey('group'),
          validator: (v) => 'Group error',
          autovalidateMode: AutovalidateMode.always,
          builder: (s) => SizedBox(
              height: 120,
              child: ListView(children: const [Text('A row of the list')])),
        ),
      );
      await tester.pump();
      expect((await _field(tester, 'group'))['error'],
          'Group error'); // the FormField itself is a field
      final res =
          await _call(tester, {'kind': 'text', 'text': 'A row of the list'});
      expect(res['error']['code'], ProbeError.assertFailed);
      expect(jsonEncode(res), isNot(contains('Group error')));
    });

    testWidgets(
        'the climb is bounded: a Text 30 levels inside a field is part of it, 60 levels inside is not looked for',
        (tester) async {
      Widget deep(int levels, String text) {
        Widget w = Text(text);
        for (var i = 0; i < levels; i++) {
          w = Padding(padding: EdgeInsets.zero, child: w);
        }
        return w;
      }

      await _show(
        tester,
        Column(mainAxisSize: MainAxisSize.min, children: [
          FormField<int>(
              key: const ValueKey('near'),
              validator: (v) => 'Near error',
              autovalidateMode: AutovalidateMode.always,
              builder: (s) => deep(30, 'near text')),
          FormField<int>(
              key: const ValueKey('far'),
              validator: (v) => 'Far error',
              autovalidateMode: AutovalidateMode.always,
              builder: (s) => deep(60, 'far text')),
        ]),
      );
      await tester.pump();
      expect(
          (await _fieldBy(
              tester, {'kind': 'text', 'text': 'near text'}))['error'],
          'Near error');
      final far = await _call(tester, {'kind': 'text', 'text': 'far text'});
      expect(far['error']['code'], ProbeError.assertFailed);
    });

    testWidgets(
        'a match that holds two fields is an error that names the count',
        (tester) async {
      await _show(
        tester,
        Column(
            key: const ValueKey('form'),
            mainAxisSize: MainAxisSize.min,
            children: const [
              TextField(key: ValueKey('a')),
              TextField(key: ValueKey('b')),
            ]),
      );
      final res = await _call(tester, {'kind': 'id', 'text': '#form'});
      expect(res['error']['code'], ProbeError.assertFailed);
      expect(res['error']['message'], contains('holds 2 fields'));
      final three = await (() async {
        await _show(
          tester,
          Column(
              key: const ValueKey('form'),
              mainAxisSize: MainAxisSize.min,
              children: const [
                TextField(key: ValueKey('a')),
                Checkbox(key: ValueKey('b'), value: true, onChanged: null),
                Switch(key: ValueKey('c'), value: false, onChanged: null),
              ]),
        );
        return _call(tester, {'kind': 'id', 'text': '#form'});
      })();
      expect(three['error']['message'], contains('holds 3 fields'));
    });

    testWidgets(
        'no match is the usual widget-not-found, and a field that is not built (off screen in a lazy list) is not found',
        (tester) async {
      await _show(
        tester,
        SizedBox(
          height: 200,
          child: ListView.builder(
            cacheExtent: 0,
            itemCount: 50,
            itemBuilder: (c, i) =>
                SizedBox(height: 80, child: TextField(key: ValueKey('f$i'))),
          ),
        ),
      );
      expect(
          ((await _call(tester, {'kind': 'id', 'text': '#f0'}))['result']
              as Map)['field'],
          isNotNull);
      final res = await _call(tester, {'kind': 'id', 'text': '#f40'});
      expect(res['error']['code'], ProbeError.widgetNotFound);
      expect(
          (await _call(tester, {'kind': 'id', 'text': '#nope'}))['error']
              ['code'],
          ProbeError.widgetNotFound);
    });

    testWidgets(
        'a framework that stops building the InputDecorator fails loudly, never as nulls',
        (tester) async {
      await _show(
          tester,
          const TextField(
              key: ValueKey('f'),
              decoration: InputDecoration(labelText: 'Name')));
      final real = probeFindDecorator;
      addTearDown(() => probeFindDecorator = real);
      probeFindDecorator = (input) => null;
      final res = await _call(tester, {'kind': 'id', 'text': '#f'});
      expect(res['result'], isNull);
      expect(res['error']['code'], ProbeError.internalError);
      expect(res['error']['message'], contains('no InputDecorator was found'));
    });
  });

  group('checkboxes, switches and radios', () {
    testWidgets(
        'a Checkbox: checked, enabled, and isError as an error with no text',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            Checkbox(key: const ValueKey('ok'), value: true, onChanged: (_) {}),
            Checkbox(
                key: const ValueKey('bad'),
                value: false,
                isError: true,
                onChanged: (_) {}),
            const Checkbox(key: ValueKey('off'), value: false, onChanged: null),
          ]));
      final ok = await _field(tester, 'ok');
      expect(ok['kind'], 'checkbox');
      expect(ok['checked'], true);
      expect(ok['enabled'], true);
      expect(ok['hasError'], false);
      expect(_supports(ok), contains('error'));
      final bad = await _field(tester, 'bad');
      expect(bad['hasError'], true);
      expect(bad['error'], isNull); // an error flag has no text
      expect(bad['checked'], false);
      expect((await _field(tester, 'off'))['enabled'], false);
    });

    testWidgets(
        'a CheckboxListTile: a Text of the tile is the tile, and its isError flag is read',
        (tester) async {
      await _show(
          tester,
          CheckboxListTile(
              key: const ValueKey('terms'),
              value: false,
              isError: true,
              onChanged: (_) {},
              title: const Text('I accept the terms')));
      final byKey = await _field(tester, 'terms');
      final byTitle = await _fieldBy(
          tester, {'kind': 'text', 'text': 'I accept the terms'});
      expect(byTitle, byKey);
      expect(byKey['hasError'], true);
      expect(byKey['checked'], false);
    });

    testWidgets(
        'a checkbox in a FormField takes the error of the form state, with its text',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: FormField<bool>(
            key: const ValueKey('terms'),
            initialValue: false,
            validator: (v) => v == true ? null : 'You must accept',
            builder: (state) => CheckboxListTile(
                value: state.value,
                onChanged: state.didChange,
                title: const Text('Accept')),
          ),
        ),
      );
      expect((await _field(tester, 'terms'))['hasError'], false);
      form.currentState!.validate();
      await tester.pump();
      final f = await _field(tester, 'terms');
      expect(f['error'], 'You must accept');
      expect(f['hasError'], true);
      expect(f['checked'], false);
    });

    testWidgets(
        'a FormField that holds two inputs: its error belongs to the group, not to either checkbox',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: FormField<bool>(
            validator: (v) => 'Pick at least one',
            builder: (state) =>
                Column(mainAxisSize: MainAxisSize.min, children: [
              Checkbox(
                  key: const ValueKey('a'), value: false, onChanged: (_) {}),
              Checkbox(
                  key: const ValueKey('b'), value: false, onChanged: (_) {}),
            ]),
          ),
        ),
      );
      form.currentState!.validate();
      await tester.pump();
      final a = await _field(tester, 'a');
      expect(a['error'], isNull);
      expect(_unsupported(a)['error'], contains('several inputs'));
    });

    testWidgets(
        'Switch, SwitchListTile and CupertinoSwitch: checked and enabled; no error without a FormField',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            Switch(key: const ValueKey('s'), value: true, onChanged: (_) {}),
            SwitchListTile(
                key: const ValueKey('t'),
                value: false,
                onChanged: (_) {},
                title: const Text('Notify me')),
            CupertinoSwitch(
                key: const ValueKey('c'), value: true, onChanged: (_) {}),
          ]));
      for (final id in ['s', 't', 'c']) {
        final f = await _field(tester, id);
        expect(f['kind'], 'switch', reason: id);
        expect(_supports(f), contains('checked'), reason: id);
        expect(_supports(f), isNot(contains('error')), reason: id);
        expect(f['hasError'], false, reason: id);
      }
      expect((await _field(tester, 's'))['checked'], true);
      expect((await _field(tester, 't'))['checked'], false);
      expect((await _field(tester, 'c'))['checked'], true);
      final byTitle =
          await _fieldBy(tester, {'kind': 'text', 'text': 'Notify me'});
      expect(byTitle['widget'], 'SwitchListTile');
    });

    testWidgets('a switch in a FormField takes the error of the form state',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: FormField<bool>(
            key: const ValueKey('sw'),
            initialValue: false,
            validator: (v) => v == true ? null : 'Turn it on',
            builder: (state) =>
                Switch(value: state.value!, onChanged: state.didChange),
          ),
        ),
      );
      form.currentState!.validate();
      await tester.pump();
      final f = await _field(tester, 'sw');
      expect(f['error'], 'Turn it on');
      expect(f['kind'], 'switch');
    });

    testWidgets('CupertinoCheckbox has a checked state, and no error concept',
        (tester) async {
      await _showCupertino(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            CupertinoCheckbox(
                key: const ValueKey('on'), value: true, onChanged: (_) {}),
            CupertinoCheckbox(
                key: const ValueKey('off'), value: false, onChanged: (_) {}),
          ]));
      final on = await _field(tester, 'on');
      expect(on['checked'], true);
      expect((await _field(tester, 'off'))['checked'], false);
      expect(_supports(on), isNot(contains('error')));
    });

    testWidgets('a Radio: checked when it is the selected one', (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            RadioListTile<int>(
                key: const ValueKey('r1'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {},
                title: const Text('One')),
            RadioListTile<int>(
                key: const ValueKey('r2'),
                value: 2,
                groupValue: 1,
                onChanged: (_) {},
                title: const Text('Two')),
          ]));
      expect((await _field(tester, 'r1'))['checked'], true);
      final r2 = await _field(tester, 'r2');
      expect(r2['checked'], false);
      expect(r2['kind'], 'radio');
    });
  });

  group('dropdowns, cupertino fields and other FormFields', () {
    testWidgets(
        'a DropdownButtonFormField: decoration texts, the error of its validator and its value',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: DropdownButtonFormField<String>(
            key: const ValueKey('country'),
            decoration: const InputDecoration(
                labelText: 'Country', helperText: 'Where you live'),
            validator: (v) => v == null ? 'Choose a country' : null,
            items: const [DropdownMenuItem(value: 'mx', child: Text('Mexico'))],
            onChanged: (_) {},
          ),
        ),
      );
      form.currentState!.validate();
      await tester.pump();
      final f = await _field(tester, 'country');
      expect(f['kind'], 'dropdown');
      expect(f['label'], 'Country');
      expect(f['helper'], 'Where you live');
      expect(f['error'], 'Choose a country');
      expect(f['value'], isNull);
    });

    testWidgets(
        'a CupertinoTextField: placeholder is the hint, max length and value; error, label, helper and counter are unsupported',
        (tester) async {
      await _showCupertino(
          tester,
          CupertinoTextField(
              key: const ValueKey('c'),
              placeholder: 'Search',
              maxLength: 30,
              controller: TextEditingController(text: 'abc')));
      final f = await _field(tester, 'c');
      expect(f['kind'], 'cupertino_text_field');
      expect(f['hint'], 'Search');
      expect(f['maxLength'], 30);
      expect(f['value'], 'abc');
      for (final p in ['error', 'label', 'helper', 'counter']) {
        expect(_supports(f), isNot(contains(p)), reason: p);
        expect(_unsupported(f)[p], isNotEmpty, reason: p);
        expect(f[p], p == 'error' ? isNull : isNull, reason: p);
      }
      expect(f['hasError'], false);
    });

    testWidgets('a CupertinoTextFormFieldRow reads the error of its form state',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _showCupertino(
        tester,
        Form(
          key: form,
          child: CupertinoTextFormFieldRow(
              key: const ValueKey('row'),
              placeholder: 'Name',
              validator: (v) => 'Required'),
        ),
      );
      form.currentState!.validate();
      await tester.pump();
      final f = await _field(tester, 'row');
      expect(f['error'], 'Required');
      expect(f['hint'], 'Name');
      expect(_supports(f), contains('error'));
    });

    testWidgets(
        'a generic FormField<T> reports its error and value, and nothing else',
        (tester) async {
      await _show(
        tester,
        FormField<int>(
            key: const ValueKey('n'),
            initialValue: 7,
            validator: (v) => 'Too low',
            autovalidateMode: AutovalidateMode.always,
            builder: (s) => const Text('custom')),
      );
      await tester.pump();
      final f = await _field(tester, 'n');
      expect(f['kind'], 'form_field');
      expect(f['error'], 'Too low');
      expect(f['value'], '7');
      expect(_supports(f), containsAll(['error', 'value']));
      expect(_supports(f), isNot(contains('hint')));
    });
  });

  group(
      'supports and unsupported are a partition of the properties, for every kind',
      () {
    testWidgets(
        'a property outside supports reads as null, and says why; a property inside supports does not say why',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            const TextField(
                key: ValueKey('text'),
                decoration: InputDecoration(labelText: 'x')),
            const TextField(key: ValueKey('bare'), decoration: null),
            Checkbox(
                key: const ValueKey('check'), value: true, onChanged: (_) {}),
            Switch(
                key: const ValueKey('switch'), value: true, onChanged: (_) {}),
            RadioListTile<int>(
                key: const ValueKey('radio'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {}),
            DropdownButtonFormField<int>(
                key: const ValueKey('drop'),
                items: const [DropdownMenuItem(value: 1, child: Text('1'))],
                onChanged: (_) {}),
            FormField<int>(
                key: const ValueKey('ff'), builder: (s) => const Text('x')),
            const SizedBox(),
          ]),
        ),
      );
      // The Cupertino field has to be read in its own app.
      final kinds = <String, Map<String, dynamic>>{};
      for (final id in [
        'text',
        'bare',
        'check',
        'switch',
        'radio',
        'drop',
        'ff'
      ]) {
        kinds[id] = await _field(tester, id);
      }
      await _showCupertino(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            const CupertinoTextField(key: ValueKey('cup')),
            CupertinoSwitch(
                key: const ValueKey('cs'), value: true, onChanged: (_) {}),
            CupertinoCheckbox(
                key: const ValueKey('cc'), value: true, onChanged: (_) {}),
          ]));
      for (final id in ['cup', 'cs', 'cc']) {
        kinds[id] = await _field(tester, id);
      }
      expect(kinds.keys.length, 10);
      for (final entry in kinds.entries) {
        final f = entry.value;
        final supported = _supports(f).toSet();
        final unsupported = _unsupported(f).keys.toSet();
        expect(supported.intersection(unsupported), isEmpty, reason: entry.key);
        expect(supported.union(unsupported), probeFieldProperties.toSet(),
            reason: '${entry.key}: every property is one or the other');
        for (final p in unsupported) {
          expect(f[p], anyOf(isNull, false),
              reason: '${entry.key}.$p reads as nothing');
          expect(_unsupported(f)[p], isNotEmpty,
              reason: '${entry.key}.$p has a reason');
        }
      }
      // The core of it: error: null can be told apart between "has none" and "cannot have one".
      expect(kinds['text']!['error'], isNull);
      expect(_supports(kinds['text']!), contains('error'));
      expect(kinds['cup']!['error'], isNull);
      expect(_supports(kinds['cup']!), isNot(contains('error')));
      expect(kinds['check']!['error'], isNull);
      expect(_supports(kinds['check']!), contains('error'));
      expect(kinds['switch']!['error'], isNull);
      expect(_supports(kinds['switch']!), isNot(contains('error')));
      expect(kinds['cc']!['error'], isNull);
      expect(_supports(kinds['cc']!), isNot(contains('error')));
    });
  });

  testWidgets(
      'nothing of a field reaches a log: no print or debugPrint during a read, with a value, an error and an obscured secret on screen',
      (tester) async {
    await _show(
        tester,
        Column(mainAxisSize: MainAxisSize.min, children: [
          TextField(
              key: const ValueKey('pw'),
              obscureText: true,
              controller: TextEditingController(text: _secret),
              decoration: const InputDecoration(errorText: 'Too short')),
          TextField(
              key: const ValueKey('v'),
              controller: TextEditingController(text: 'dev@example.invalid')),
        ]));
    final printed = <String>[];
    final debugged = <String?>[];
    final original = debugPrint;
    debugPrint = (String? message, {int? wrapWidth}) => debugged.add(message);
    try {
      await runZoned(
        () async {
          await _field(tester, 'pw');
          await _field(tester, 'v');
          await _call(tester, {'kind': 'id', 'text': '#nope'});
        },
        zoneSpecification: ZoneSpecification(
            print: (self, parent, zone, line) => printed.add(line)),
      );
    } finally {
      debugPrint = original;
    }
    expect(printed, isEmpty);
    expect(debugged, isEmpty);
  });
}
