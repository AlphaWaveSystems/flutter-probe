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

Future<Map<String, dynamic>> _rpc(WidgetTester tester, String method,
    Map<String, dynamic> params) async {
  late String raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex
      .dispatch(
          ProbeRequest(jsonrpc: '2.0', id: 1, method: method, params: params))
      .whenComplete(() => done = true);
  for (var i = 0; i < 100 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 20));
  }
  await call;
  return jsonDecode(raw) as Map<String, dynamic>;
}

Future<Map<String, dynamic>> _call(
        WidgetTester tester, Map<String, dynamic> selector) =>
    _rpc(tester, ProbeMethods.readField, {'selector': selector});

/// [levels] Paddings around [child]: a depth the climbs have to count.
Widget _deep(int levels, Widget child) {
  for (var i = 0; i < levels; i++) {
    child = Padding(padding: EdgeInsets.zero, child: child);
  }
  return child;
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
    expect(probeAgentCapabilities, [...probeAgentCapabilities]..sort(),
        reason: 'the list is kept in alphabetical order');
  });

  testWidgets(
      'a call with no selector, or one that is not an object, is refused as invalid params, not as a cast error',
      (tester) async {
    await _show(tester, const TextField());
    for (final params in <Map<String, dynamic>>[
      {},
      {'selector': '#email'}
    ]) {
      final res = await _rpc(tester, ProbeMethods.readField, params);
      expect(res['result'], isNull);
      expect(res['error']['code'], ProbeError.invalidParams, reason: '$params');
      expect(res['error']['message'], 'expected object "selector"');
      expect(jsonEncode(res), isNot(contains('type cast')));
    }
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
      // The value of an obscured field cannot be checked, and the answer says so: `value` is not in `supports`.
      expect(_supports(pw), isNot(contains('value')));
      expect(_unsupported(pw)['value'], contains('obscured'));
      expect(_supports(v), contains('value'));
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
        'a FormField that holds several inputs: its error belongs to the group; a checkbox answers with its own flag only, a switch has no error to read',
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
              Switch(key: const ValueKey('s'), value: false, onChanged: (_) {}),
            ]),
          ),
        ),
      );
      form.currentState!.validate();
      await tester.pump();
      final a = await _field(tester, 'a');
      expect(a['error'], isNull);
      expect(a['hasError'], false);
      // The group draws an error and the checkbox's own isError flag is off: "no error" would be a wrong answer, so the error is unsupported (FP-326 review).
      expect(_supports(a), isNot(contains('error')));
      expect(_unsupported(a)['error'], contains('has an error'));
      expect(jsonEncode(a), isNot(contains('Pick at least one')));
      final sw = await _field(tester, 's');
      expect(sw['error'], isNull);
      expect(sw['hasError'], false);
      expect(_supports(sw), isNot(contains('error')));
      expect(_unsupported(sw)['error'], contains('several inputs'));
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

    testWidgets(
        'a Radio and a CupertinoRadio: checked when selected, enabled, and no error without a FormField',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            Radio<int>(
                key: const ValueKey('m1'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {}),
            Radio<int>(
                key: const ValueKey('m2'),
                value: 2,
                groupValue: 1,
                onChanged: (_) {}),
            CupertinoRadio<int>(
                key: const ValueKey('c1'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {}),
            CupertinoRadio<int>(
                key: const ValueKey('c2'),
                value: 2,
                groupValue: 1,
                onChanged: (_) {}),
          ]));
      for (final id in ['m1', 'm2', 'c1', 'c2']) {
        final f = await _field(tester, id);
        expect(f['kind'], 'radio', reason: id);
        expect(f['checked'], id.endsWith('1'), reason: id);
        expect(f['enabled'], true, reason: id);
        expect(_supports(f), isNot(contains('error')), reason: id);
        expect(_supports(f), isNot(contains('value')), reason: id);
      }
      expect((await _field(tester, 'c1'))['widget'], startsWith('CupertinoRadio'));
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
        'a generic FormField<T> that draws itself reports its error, and nothing else: its value is not on screen and it has no enabled state',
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
      expect(_supports(f), ['error']);
      expect(f['value'], isNull);
      expect(_unsupported(f)['value'], contains('draws its value itself'));
      expect(f['enabled'], isNull);
      expect(_unsupported(f)['enabled'], contains('no one control'));
    });

    testWidgets(
        'a DropdownButtonFormField has no max length to read: unsupported, not "none"',
        (tester) async {
      await _show(
          tester,
          DropdownButtonFormField<int>(
              key: const ValueKey('drop'),
              items: const [DropdownMenuItem(value: 1, child: Text('1'))],
              onChanged: (_) {}));
      final f = await _field(tester, 'drop');
      expect(_supports(f), isNot(contains('maxLength')));
      expect(_unsupported(f)['maxLength'], contains('no max length'));
      expect(f['maxLength'], isNull);
    });

    testWidgets(
        'a FormField that holds a disabled and an enabled button is read, not refused: its error is there, enabled is unsupported',
        (tester) async {
      await _show(
        tester,
        FormField<int>(
          key: const ValueKey('stepper'),
          initialValue: 0,
          validator: (_) => 'Pick a number',
          autovalidateMode: AutovalidateMode.always,
          builder: (s) => Row(mainAxisSize: MainAxisSize.min, children: [
            const IconButton(onPressed: null, icon: Icon(Icons.remove)),
            IconButton(onPressed: () {}, icon: const Icon(Icons.add)),
          ]),
        ),
      );
      await tester.pump();
      final res = await _call(tester, {'kind': 'id', 'text': '#stepper'});
      expect(res['error'], isNull, reason: '${res['error']}');
      final f = await _field(tester, 'stepper');
      expect(f['error'], 'Pick a number');
      expect(f['hasError'], true);
      expect(f['enabled'], isNull);
      expect(_supports(f), isNot(contains('enabled')));
      expect(_unsupported(f)['enabled'], isNotEmpty);
    });
  });

  group('enabled is read from what each widget says about itself', () {
    // One row per widget the matrix marks "enabled: yes": the same widget enabled and disabled, by every way it can be disabled.
    Future<void> expectEnabled(WidgetTester tester, Map<String, bool> want) async {
      for (final e in want.entries) {
        final f = await _field(tester, e.key);
        expect(f['enabled'], e.value, reason: '#${e.key} (${f['widget']})');
        expect(_supports(f), contains('enabled'), reason: '#${e.key}');
      }
    }

    testWidgets('TextField, TextFormField and a TextField with no decoration',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            const TextField(key: ValueKey('tOn')),
            const TextField(key: ValueKey('tOff'), enabled: false),
            const TextField(
                key: ValueKey('tDecoOff'),
                decoration: InputDecoration(enabled: false)),
            TextFormField(key: const ValueKey('fOn')),
            TextFormField(key: const ValueKey('fOff'), enabled: false),
            const TextField(key: ValueKey('bOn'), decoration: null),
            const TextField(
                key: ValueKey('bOff'), decoration: null, enabled: false),
          ]));
      await expectEnabled(tester, {
        'tOn': true,
        'tOff': false,
        'tDecoOff': false,
        'fOn': true,
        'fOff': false,
        'bOn': true,
        'bOff': false,
      });
    });

    testWidgets(
        'DropdownButtonFormField: disabled with no onChanged, and with no items',
        (tester) async {
      const items = [DropdownMenuItem(value: 1, child: Text('1'))];
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            DropdownButtonFormField<int>(
                key: const ValueKey('dOn'), items: items, onChanged: (_) {}),
            DropdownButtonFormField<int>(
                key: const ValueKey('dOff'), items: items, onChanged: null),
            DropdownButtonFormField<int>(
                key: const ValueKey('dEmpty'),
                items: const [],
                onChanged: (_) {}),
          ]));
      await expectEnabled(
          tester, {'dOn': true, 'dOff': false, 'dEmpty': false});
    });

    testWidgets('Checkbox, CheckboxListTile, Switch and SwitchListTile',
        (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            Checkbox(key: const ValueKey('cOn'), value: true, onChanged: (_) {}),
            const Checkbox(key: ValueKey('cOff'), value: true, onChanged: null),
            CheckboxListTile(
                key: const ValueKey('ctOn'), value: true, onChanged: (_) {}),
            const CheckboxListTile(
                key: ValueKey('ctOff'), value: true, onChanged: null),
            CheckboxListTile(
                key: const ValueKey('ctFlagOff'),
                value: true,
                enabled: false,
                onChanged: (_) {}),
            Switch(key: const ValueKey('sOn'), value: true, onChanged: (_) {}),
            const Switch(key: ValueKey('sOff'), value: true, onChanged: null),
            SwitchListTile(
                key: const ValueKey('stOn'), value: true, onChanged: (_) {}),
            const SwitchListTile(
                key: ValueKey('stOff'), value: true, onChanged: null),
          ]));
      await expectEnabled(tester, {
        'cOn': true,
        'cOff': false,
        'ctOn': true,
        'ctOff': false,
        'ctFlagOff': false,
        'sOn': true,
        'sOff': false,
        'stOn': true,
        'stOff': false,
      });
    });

    testWidgets('Radio, RadioListTile and CupertinoRadio', (tester) async {
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            Radio<int>(
                key: const ValueKey('rOn'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {}),
            const Radio<int>(
                key: ValueKey('rOff'), value: 1, groupValue: 1, onChanged: null),
            RadioListTile<int>(
                key: const ValueKey('rtOn'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {}),
            const RadioListTile<int>(
                key: ValueKey('rtOff'),
                value: 1,
                groupValue: 1,
                onChanged: null),
            CupertinoRadio<int>(
                key: const ValueKey('crOn'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {}),
            const CupertinoRadio<int>(
                key: ValueKey('crOff'),
                value: 1,
                groupValue: 1,
                onChanged: null),
          ]));
      await expectEnabled(tester, {
        'rOn': true,
        'rOff': false,
        'rtOn': true,
        'rtOff': false,
        'crOn': true,
        'crOff': false,
      });
    });

    testWidgets('CupertinoTextField, CupertinoSwitch and CupertinoCheckbox',
        (tester) async {
      await _showCupertino(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            const CupertinoTextField(key: ValueKey('xtOn')),
            const CupertinoTextField(key: ValueKey('xtOff'), enabled: false),
            CupertinoSwitch(
                key: const ValueKey('xsOn'), value: true, onChanged: (_) {}),
            const CupertinoSwitch(
                key: ValueKey('xsOff'), value: true, onChanged: null),
            CupertinoCheckbox(
                key: const ValueKey('xcOn'), value: true, onChanged: (_) {}),
            const CupertinoCheckbox(
                key: ValueKey('xcOff'), value: true, onChanged: null),
          ]));
      await expectEnabled(tester, {
        'xtOn': true,
        'xtOff': false,
        'xsOn': true,
        'xsOff': false,
        'xcOn': true,
        'xcOff': false,
      });
    });
  });

  group('a secret field stays secret (the rule every reader of a value uses)',
      () {
    testWidgets(
        'a password the app makes visible, on the same controller, still returns no value (as read_text refuses it)',
        (tester) async {
      final c = TextEditingController(text: _secret);
      var hide = true;
      late StateSetter set;
      await _show(tester, StatefulBuilder(builder: (context, s) {
        set = s;
        return TextField(
            key: const ValueKey('pwToggle'), controller: c, obscureText: hide);
      }));
      final before = await _field(tester, 'pwToggle');
      expect(before['obscured'], true);
      expect(before['value'], isNull);
      set(() => hide = false);
      await tester.pump();
      expect(tester.widget<EditableText>(find.byType(EditableText)).obscureText,
          false); // on the screen in the clear
      final text = await _rpc(tester, ProbeMethods.readText, {
        'selector': {'kind': 'id', 'text': '#pwToggle'}
      });
      expect(jsonEncode(text), isNot(contains(_secret)));
      final after = await _field(tester, 'pwToggle');
      expect(after['value'], isNull);
      expect(after['obscured'], true);
      expect(_supports(after), isNot(contains('value')));
      expect(jsonEncode(after), isNot(contains(_secret)));
    });

    testWidgets(
        'a password field rebuilt under the same key, visible and with a new controller, still returns no value',
        (tester) async {
      const second = 'zq-rebuilt-4410';
      var c = TextEditingController(text: _secret);
      var hide = true;
      late StateSetter set;
      await _show(tester, StatefulBuilder(builder: (context, s) {
        set = s;
        return TextField(
            key: const ValueKey('pwRebuilt'), controller: c, obscureText: hide);
      }));
      expect((await _field(tester, 'pwRebuilt'))['obscured'], true);
      set(() {
        hide = false;
        c = TextEditingController(text: second);
      });
      await tester.pump();
      final after = await _field(tester, 'pwRebuilt');
      expect(after['value'], isNull);
      expect(after['obscured'], true);
      expect(jsonEncode(after), isNot(contains(second)));
    });

    testWidgets(
        'a generic FormField over an obscured EditableText returns no value; over a plain one it returns the form state\'s value',
        (tester) async {
      Widget raw(String key, bool obscure) => FormField<String>(
            key: ValueKey(key),
            initialValue: obscure ? _secret : 'plain value',
            builder: (state) => EditableText(
                controller: TextEditingController(text: state.value),
                focusNode: FocusNode(),
                obscureText: obscure,
                style: const TextStyle(),
                cursorColor: Colors.black,
                backgroundCursorColor: Colors.grey),
          );
      await _show(
          tester,
          Column(
              mainAxisSize: MainAxisSize.min,
              children: [raw('rawSecret', true), raw('rawPlain', false)]));
      final secret = await _field(tester, 'rawSecret');
      expect(secret['kind'], 'form_field');
      expect(secret['value'], isNull);
      expect(secret['obscured'], true);
      expect(_supports(secret), isNot(contains('value')));
      expect(jsonEncode(secret), isNot(contains(_secret)));
      final plain = await _field(tester, 'rawPlain');
      expect(plain['value'], 'plain value');
      expect(plain['obscured'], false);
      expect(_supports(plain), contains('value'));
    });

    testWidgets(
        'a generic FormField whose builder swaps its obscured input for a masked Text keeps the secret (the field remembers, as read_text shows)',
        (tester) async {
      var edit = true;
      late StateSetter set;
      await _show(tester, StatefulBuilder(builder: (context, s) {
        set = s;
        return FormField<String>(
          key: const ValueKey('g'),
          initialValue: _secret,
          builder: (state) => edit
              ? EditableText(
                  controller: TextEditingController(text: state.value),
                  focusNode: FocusNode(),
                  obscureText: true,
                  style: const TextStyle(),
                  cursorColor: Colors.black,
                  backgroundCursorColor: Colors.grey)
              : const Text('********'),
        );
      }));
      final before = await _field(tester, 'g');
      expect(before['obscured'], true);
      expect(before['value'], isNull);
      set(() => edit = false);
      await tester.pump();
      expect(find.byType(EditableText), findsNothing);
      expect(find.text('********'), findsOneWidget); // what the screen shows
      final text = await _rpc(tester, ProbeMethods.readText, {
        'selector': {'kind': 'id', 'text': '#g'}
      });
      expect(jsonEncode(text), isNot(contains(_secret)));
      final after = await _field(tester, 'g');
      expect(jsonEncode(after), isNot(contains(_secret)));
      expect(after['value'], isNull);
      expect(after['obscured'], true);
      expect(_supports(after), isNot(contains('value')));
      expect(_unsupported(after)['value'], contains('obscured'));
    });

    testWidgets(
        'a FormField with no key that swaps its obscured input for a visible one on a new controller keeps the secret (remembered by the field itself)',
        (tester) async {
      var hide = true;
      late StateSetter set;
      await _show(tester, StatefulBuilder(builder: (context, s) {
        set = s;
        return SizedBox(
          key: const ValueKey('wrap'),
          child: FormField<String>(
            initialValue: _secret,
            builder: (state) => EditableText(
                controller: TextEditingController(text: state.value),
                focusNode: FocusNode(),
                obscureText: hide,
                style: const TextStyle(),
                cursorColor: Colors.black,
                backgroundCursorColor: Colors.grey),
          ),
        );
      }));
      expect((await _field(tester, 'wrap'))['obscured'], true);
      set(() => hide = false);
      await tester.pump();
      final shown = tester.widget<EditableText>(find.byType(EditableText));
      expect(shown.obscureText, false);
      expect(shown.controller.text, _secret); // in the clear, on a controller no read has seen obscured
      final after = await _field(tester, 'wrap');
      expect(jsonEncode(after), isNot(contains(_secret)));
      expect(after['obscured'], true);
      expect(_supports(after), isNot(contains('value')));
    });

    testWidgets(
        'a keyed FormField that is rebuilt as a new element under the same key keeps the secret (remembered by its key, not by its element)',
        (tester) async {
      // A FormField<int>: `ProbeFinder.isSecretEditable` takes the key only of a TextField, a FormField<String> or a CupertinoTextField, so the
      // only memory of this key is the one `isSecretField` writes. Replacing the whole tree gives the field a new element, so the memory by
      // element cannot answer either.
      Widget pad(Widget Function() input) => FormField<int>(
          key: const ValueKey('keyedPad'), initialValue: 1, builder: (_) => input());
      await _show(
          tester,
          pad(() => EditableText(
              controller: TextEditingController(text: _secret),
              focusNode: FocusNode(),
              obscureText: true,
              style: const TextStyle(),
              cursorColor: Colors.black,
              backgroundCursorColor: Colors.grey)));
      final before = await _field(tester, 'keyedPad');
      expect(before['obscured'], true);
      expect(before['value'], isNull);
      final firstElement = tester.element(find.byKey(const ValueKey('keyedPad')));

      await tester.pumpWidget(const SizedBox()); // the field is gone, its element with it
      await _show(tester, pad(() => const Text('********')));
      final secondElement = tester.element(find.byKey(const ValueKey('keyedPad')));
      expect(identical(firstElement, secondElement), false);

      final after = await _field(tester, 'keyedPad');
      expect(after['obscured'], true);
      expect(after['value'], isNull);
      expect(_supports(after), isNot(contains('value')));
      expect(_unsupported(after)['value'], contains('obscured'));
      expect(jsonEncode(after), isNot(contains(_secret)));
    });

    testWidgets(
        'a FormField under another key is not made secret by the key of a secret one (the key memory is not a blanket)',
        (tester) async {
      Widget pad(String key, Widget Function() input) => FormField<int>(
          key: ValueKey(key), initialValue: 1, builder: (_) => input());
      await _show(
          tester,
          pad(
              'secretPad',
              () => EditableText(
                  controller: TextEditingController(text: _secret),
                  focusNode: FocusNode(),
                  obscureText: true,
                  style: const TextStyle(),
                  cursorColor: Colors.black,
                  backgroundCursorColor: Colors.grey)));
      expect((await _field(tester, 'secretPad'))['obscured'], true);
      await tester.pumpWidget(const SizedBox());
      await _show(tester, pad('otherPad', () => const Text('plain')));
      final other = await _field(tester, 'otherPad');
      expect(other['obscured'], false);
    });

    testWidgets(
        'a generic FormField that never holds an EditableText (a PIN pad that draws dots) does not return its form state\'s value',
        (tester) async {
      await _show(
          tester,
          FormField<String>(
            key: const ValueKey('pin'),
            initialValue: _secret,
            builder: (state) => Text('•' * state.value!.length),
          ));
      final text = await _rpc(tester, ProbeMethods.readText, {
        'selector': {'kind': 'id', 'text': '#pin'}
      });
      expect(jsonEncode(text), isNot(contains(_secret)));
      final f = await _field(tester, 'pin');
      expect(jsonEncode(f), isNot(contains(_secret)));
      expect(f['value'], isNull);
      expect(f['obscured'], false); // nothing marks it secret; the value is simply not what is on screen
      expect(_supports(f), isNot(contains('value')));
      expect(_unsupported(f)['value'], contains('draws its value itself'));
    });

    testWidgets(
        'a generic FormField returns a value only when a visible EditableText below it shows that text',
        (tester) async {
      Widget editable(String text) => EditableText(
          controller: TextEditingController(text: text),
          focusNode: FocusNode(),
          style: const TextStyle(),
          cursorColor: Colors.black,
          backgroundCursorColor: Colors.grey);
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            FormField<String>(
                key: const ValueKey('same'),
                initialValue: 'shown text',
                builder: (s) => editable(s.value!)),
            FormField<String>(
                key: const ValueKey('other'),
                initialValue: 'state text',
                builder: (s) => editable('display text')),
            FormField<String>(
                key: const ValueKey('offstage'),
                initialValue: 'hidden text',
                builder: (s) => Column(mainAxisSize: MainAxisSize.min, children: [
                      const Text('summary'),
                      Offstage(child: editable(s.value!)),
                    ])),
          ]));
      final same = await _field(tester, 'same');
      expect(same['value'], 'shown text');
      expect(_supports(same), contains('value'));
      for (final id in ['other', 'offstage']) {
        final f = await _field(tester, id);
        expect(f['value'], isNull, reason: id);
        expect(_supports(f), isNot(contains('value')), reason: id);
        expect(_unsupported(f)['value'], contains('no visible EditableText'),
            reason: id);
        expect(jsonEncode(f), isNot(contains('state text')), reason: id);
        expect(jsonEncode(f), isNot(contains('hidden text')), reason: id);
      }
    });
  });

  group('whose error it is', () {
    testWidgets(
        'a control in the decoration of a field does not take that field\'s error',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
        tester,
        Form(
          key: form,
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            TextFormField(
              key: const ValueKey('secretField'),
              validator: (_) => 'Enter a password',
              decoration: InputDecoration(
                  suffixIcon: Checkbox(
                      key: const ValueKey('show'),
                      value: false,
                      onChanged: (_) {})),
            ),
            TextFormField(
              key: const ValueKey('other'),
              validator: (_) => 'Enter a name',
              decoration: InputDecoration(
                  suffixIcon: Switch(
                      key: const ValueKey('toggle'),
                      value: false,
                      onChanged: (_) {})),
            ),
          ]),
        ),
      );
      form.currentState!.validate();
      await tester.pump();
      final show = await _field(tester, 'show');
      expect(show['widget'], 'Checkbox');
      expect(show['error'], isNull);
      expect(show['hasError'], false);
      expect(show['key'], 'show');
      expect(jsonEncode(show), isNot(contains('Enter a password')));
      final toggle = await _field(tester, 'toggle');
      expect(toggle['error'], isNull);
      expect(_supports(toggle),
          isNot(contains('error'))); // a switch with no FormField of its own
      // The field itself still has its error.
      expect((await _field(tester, 'secretField'))['error'], 'Enter a password');
    });

    testWidgets(
        'an error widget that is not a Text: the form state\'s error is read and supported; with no form error it is unsupported',
        (tester) async {
      final state = GlobalKey<FormFieldState<String>>();
      await _show(
        tester,
        FormField<String>(
          key: state,
          validator: (_) => 'The form says no',
          builder: (s) => const TextField(
              key: ValueKey('iconError'),
              decoration: InputDecoration(error: Icon(Icons.error))),
        ),
      );
      final before = await _field(tester, 'iconError');
      expect(before['error'], isNull);
      expect(_supports(before), isNot(contains('error')));
      expect(_unsupported(before)['error'], contains('Icon'));
      state.currentState!.validate();
      await tester.pump();
      final after = await _field(tester, 'iconError');
      expect(after['error'], 'The form says no');
      expect(after['hasError'], true);
      expect(_supports(after), contains('error'));
      expect(_unsupported(after), isNot(contains('error')));
    });

    testWidgets(
        'a TextField with no decoration inside a FormField: hint, label, helper and counter are unsupported, the error is the form state\'s',
        (tester) async {
      final form = GlobalKey<FormState>();
      await _show(
          tester,
          Form(
              key: form,
              child: FormField<String>(
                  validator: (_) => 'Required',
                  builder: (s) => const TextField(
                      key: ValueKey('wrappedBare'),
                      decoration: null,
                      maxLength: 9))));
      final f = await _field(tester, 'wrappedBare');
      for (final p in ['hint', 'label', 'helper', 'counter']) {
        expect(_supports(f), isNot(contains(p)), reason: p);
        expect(_unsupported(f)[p], contains('no decoration'), reason: p);
        expect(f[p], isNull, reason: p);
      }
      expect(_supports(f), containsAll(['error', 'maxLength', 'value']));
      expect(f['error'], isNull);
      expect(f['maxLength'], 9);
      form.currentState!.validate();
      await tester.pump();
      expect((await _field(tester, 'wrappedBare'))['error'], 'Required');
    });

    testWidgets(
        'a TextFormField(decoration: null) is not a field with no decoration: the framework gives it an empty one, and it reads as a decorated field',
        (tester) async {
      await _show(
          tester,
          TextFormField(
              key: const ValueKey('formBare'),
              decoration: null,
              maxLength: 9,
              autovalidateMode: AutovalidateMode.always,
              validator: (_) => 'Required'));
      await tester.pump();
      expect(tester.widget<TextField>(find.byType(TextField)).decoration,
          isNotNull); // what the framework builds
      expect(find.text('Required'), findsOneWidget); // and it draws the error
      final f = await _field(tester, 'formBare');
      expect(_supports(f),
          containsAll(['error', 'hint', 'label', 'helper', 'counter']));
      expect(f['error'], 'Required');
      expect(f['hint'], isNull);
      expect(f['counter'], '0/9');
    });

    testWidgets(
        'a FormField that wraps a whole list keeps its error: a control in the list does not take it',
        (tester) async {
      await _show(
        tester,
        FormField<bool>(
          validator: (_) => 'List error',
          autovalidateMode: AutovalidateMode.always,
          builder: (s) => SizedBox(
              height: 120,
              child: ListView(children: [
                Checkbox(
                    key: const ValueKey('inList'),
                    value: false,
                    onChanged: (_) {}),
              ])),
        ),
      );
      await tester.pump();
      final f = await _field(tester, 'inList');
      expect(f['error'], isNull);
      expect(f['hasError'], false);
      expect(jsonEncode(f), isNot(contains('List error')));
    });

    testWidgets(
        'the search for a control\'s FormField is bounded: 30 levels above it is its FormField, 60 levels above is not',
        (tester) async {
      Widget group(String key, int levels, String error) => FormField<bool>(
            validator: (_) => error,
            autovalidateMode: AutovalidateMode.always,
            builder: (s) => _deep(
                levels,
                Checkbox(key: ValueKey(key), value: false, onChanged: (_) {})),
          );
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            group('nearBox', 30, 'Near error'),
            group('farBox', 60, 'Far error'),
          ]));
      await tester.pump();
      expect((await _field(tester, 'nearBox'))['error'], 'Near error');
      final far = await _field(tester, 'farBox');
      expect(far['error'], isNull);
      expect(far['hasError'], false);
    });
  });

  group('an answer keeps its word: what is not in supports is not returned',
      () {
    void expectKept(String name, Map<String, dynamic> f) {
      final unsupported = _unsupported(f).keys.toSet();
      expect(_supports(f).toSet().intersection(unsupported), isEmpty,
          reason: name);
      expect(_supports(f).toSet().union(unsupported),
          probeFieldProperties.toSet(),
          reason: name);
      for (final p in unsupported) {
        expect(f[p], isNull, reason: '$name.$p is unsupported and returned');
      }
      if (unsupported.contains('error')) {
        expect(f['hasError'], false,
            reason: '$name: an error that cannot be read is not reported');
      }
      if (f['error'] != null) expect(f['hasError'], true, reason: name);
    }

    testWidgets(
        'inputs of a group: a TextField\'s own decoration error and a Checkbox\'s own isError flag are theirs and supported; the group\'s error is nobody\'s',
        (tester) async {
      await _show(
        tester,
        FormField<bool>(
          validator: (_) => 'Group error',
          autovalidateMode: AutovalidateMode.always,
          builder: (s) => Column(mainAxisSize: MainAxisSize.min, children: [
            const TextField(
                key: ValueKey('own'),
                decoration: InputDecoration(errorText: 'Own error')),
            const TextField(key: ValueKey('none')),
            const TextField(
                key: ValueKey('icon'),
                decoration: InputDecoration(error: Icon(Icons.error))),
            const TextField(key: ValueKey('bare'), decoration: null),
            Checkbox(
                key: const ValueKey('flag'),
                value: false,
                isError: true,
                onChanged: (_) {}),
            Checkbox(
                key: const ValueKey('plain'), value: false, onChanged: (_) {}),
            Switch(key: const ValueKey('sw'), value: false, onChanged: (_) {}),
            Radio<int>(
                key: const ValueKey('radio'),
                value: 1,
                groupValue: 1,
                onChanged: (_) {}),
          ]),
        ),
      );
      await tester.pump();
      final got = <String, Map<String, dynamic>>{};
      for (final id in [
        'own',
        'none',
        'icon',
        'bare',
        'flag',
        'plain',
        'sw',
        'radio'
      ]) {
        got[id] = await _field(tester, id);
        expectKept(id, got[id]!);
        expect(jsonEncode(got[id]), isNot(contains('Group error')), reason: id);
      }
      expect(got['own']!['error'], 'Own error');
      expect(got['own']!['hasError'], true);
      expect(_supports(got['own']!), contains('error'));
      expect(_unsupported(got['own']!), isNot(contains('error')));
      expect(got['none']!['error'], isNull);
      expect(got['none']!['hasError'], false);
      expect(_supports(got['none']!), contains('error'));
      expect(_unsupported(got['icon']!)['error'], contains('Icon'));
      expect(got['flag']!['hasError'], true);
      expect(got['flag']!['error'], isNull); // a flag has no text
      expect(_supports(got['flag']!), contains('error'));
      expect(got['plain']!['hasError'], false);
      // not flagged, in a group that has an error: unsupported, never "no error" (the group draws it)
      expect(_supports(got['plain']!), isNot(contains('error')));
      expect(_unsupported(got['plain']!)['error'], contains('has an error'));
      for (final id in ['bare', 'sw', 'radio']) {
        expect(_supports(got[id]!), isNot(contains('error')), reason: id);
        expect(_unsupported(got[id]!)['error'], contains('several inputs'),
            reason: id);
      }
    });

    test(
        'the one place that enforces it: whatever a reader left behind for an unsupported property is dropped',
        () {
      final f = probeEnforceSupports({
        'supports': const <String>[],
        'unsupported': <String, String>{
          'error': 'r',
          'enabled': 'r',
          'value': 'r',
          'checked': 'r',
          'maxLength': 'r',
        },
        'error': 'left behind',
        'hasError': true,
        'hint': 'kept',
        'label': null,
        'helper': null,
        'counter': null,
        'maxLength': 3,
        'enabled': true,
        'checked': true,
        'value': 'left behind',
        'obscured': false,
      });
      expect(f['error'], isNull);
      expect(f['hasError'], false);
      expect(f['enabled'], isNull);
      expect(f['value'], isNull);
      expect(f['checked'], isNull);
      expect(f['maxLength'], isNull);
      expect(f['hint'], 'kept');
      expect(f['supports'], ['hint', 'label', 'helper', 'counter']);
      expectKept('made up', f);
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
            // An obscured field (no value to check), a TextFormField with no decoration, and an error widget that is not a Text under a
            // FormField that has an error of its own.
            TextField(
                key: const ValueKey('hidden'),
                obscureText: true,
                controller: TextEditingController(text: _secret)),
            FormField<String>(
                builder: (s) => const TextField(
                    key: ValueKey('wrappedBare'), decoration: null)),
            FormField<String>(
              validator: (_) => 'The form says no',
              autovalidateMode: AutovalidateMode.always,
              builder: (s) => const TextField(
                  key: ValueKey('iconUnderForm'),
                  decoration: InputDecoration(error: Icon(Icons.error))),
            ),
            const TextField(
                key: ValueKey('iconAlone'),
                decoration: InputDecoration(error: Icon(Icons.error))),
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
        'ff',
        'hidden',
        'wrappedBare',
        'iconUnderForm',
        'iconAlone'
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
      expect(kinds.keys.length, 14);
      for (final entry in kinds.entries) {
        final f = entry.value;
        final supported = _supports(f).toSet();
        final unsupported = _unsupported(f).keys.toSet();
        expect(supported.intersection(unsupported), isEmpty, reason: entry.key);
        expect(supported.union(unsupported), probeFieldProperties.toSet(),
            reason: '${entry.key}: every property is one or the other');
        for (final p in unsupported) {
          expect(f[p], isNull, reason: '${entry.key}.$p reads as nothing');
          expect(_unsupported(f)[p], isNotEmpty,
              reason: '${entry.key}.$p has a reason');
        }
      }
      expect(_unsupported(kinds['hidden']!).keys, contains('value'));
      expect(_unsupported(kinds['wrappedBare']!).keys,
          containsAll(['hint', 'label', 'helper', 'counter']));
      expect(kinds['iconUnderForm']!['error'], 'The form says no');
      expect(_supports(kinds['iconUnderForm']!), contains('error'));
      expect(_unsupported(kinds['iconAlone']!).keys, contains('error'));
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

  // FP-326 review: what backs the value of a generic FormField, and what a checkbox in a group may answer.
  group(
      'a generic FormField returns its value only when the screen shows it (hidden inputs)',
      () {
    // The hidden input of a PIN field: an EditableText that holds the digits, and other widgets that draw dots.
    Widget pin(Widget input) => FormField<String>(
          key: const ValueKey('pin'),
          initialValue: '4821',
          builder: (state) => Stack(children: [input, const Text('••••')]),
        );
    TextField field({TextStyle? style}) => TextField(
        style: style, controller: TextEditingController(text: '4821'));

    final hidden = <String, Widget Function()>{
      'an Opacity at 0': () => pin(Opacity(opacity: 0, child: field())),
      'an AnimatedOpacity at 0': () => pin(AnimatedOpacity(
          opacity: 0, duration: const Duration(seconds: 1), child: field())),
      'a FadeTransition at 0': () => pin(FadeTransition(
          opacity: const AlwaysStoppedAnimation<double>(0), child: field())),
      'a fully transparent text colour': () =>
          pin(field(style: const TextStyle(color: Colors.transparent))),
      'a fully transparent foreground paint': () => pin(field(
          style:
              TextStyle(foreground: Paint()..color = const Color(0x00123456)))),
      'an Opacity at 0 far above the field': () =>
          Opacity(opacity: 0, child: _deep(5, pin(field()))),
    };
    for (final e in hidden.entries) {
      testWidgets('${e.key}: the value is unsupported and not returned',
          (tester) async {
        await _show(tester, e.value());
        final f = await _field(tester, 'pin');
        expect(f['value'], isNull);
        expect(f['obscured'], false);
        expect(_supports(f), isNot(contains('value')));
        expect(_unsupported(f)['value'], contains('faded to nothing'));
        expect(jsonEncode(f), isNot(contains('4821')));
      });
    }

    final shown = <String, Widget Function()>{
      'an Opacity at 1': () => pin(Opacity(opacity: 1, child: field())),
      'an Opacity at 0.5': () => pin(Opacity(opacity: 0.5, child: field())),
      'an opaque text colour': () =>
          pin(field(style: const TextStyle(color: Colors.black))),
      'a nearly transparent text colour': () =>
          pin(field(style: const TextStyle(color: Color(0x01000000)))),
      'no text style': () => pin(field()),
    };
    for (final e in shown.entries) {
      testWidgets('${e.key}: the value is returned (the screen shows it)',
          (tester) async {
        await _show(tester, e.value());
        final f = await _field(tester, 'pin');
        expect(f['value'], '4821');
        expect(_supports(f), contains('value'));
      });
    }

    // The same shapes with a FormField that holds a bare EditableText (no TextField): the generic FormField itself is the field.
    EditableText raw({TextStyle? style}) => EditableText(
          controller: TextEditingController(text: '4821'),
          focusNode: FocusNode(),
          style: style ?? const TextStyle(color: Colors.black),
          cursorColor: Colors.black,
          backgroundCursorColor: Colors.grey,
        );
    final rawHidden = <String, Widget Function()>{
      'an Opacity at 0': () => pin(Opacity(opacity: 0, child: raw())),
      'a transparent text colour': () =>
          pin(raw(style: const TextStyle(color: Colors.transparent))),
    };
    for (final e in rawHidden.entries) {
      testWidgets('a bare EditableText under a generic FormField, ${e.key}: not returned',
          (tester) async {
        await _show(tester, e.value());
        final f = await _field(tester, 'pin');
        expect(f['kind'], 'form_field');
        expect(f['value'], isNull);
        expect(_supports(f), isNot(contains('value')));
        expect(_unsupported(f)['value'], contains('faded to nothing'));
        expect(jsonEncode(f), isNot(contains('4821')));
      });
    }
    testWidgets('a bare EditableText under a generic FormField, opaque: returned',
        (tester) async {
      await _show(tester, pin(raw()));
      final f = await _field(tester, 'pin');
      expect(f['kind'], 'form_field');
      expect(f['value'], '4821');
    });

    testWidgets(
        'an EditableText whose text is not the form state\'s value (a prefix or a longer text) does not back it',
        (tester) async {
      EditableText text(String t) => EditableText(
            controller: TextEditingController(text: t),
            focusNode: FocusNode(),
            style: const TextStyle(color: Colors.black),
            cursorColor: Colors.black,
            backgroundCursorColor: Colors.grey,
          );
      await _show(
          tester,
          Column(mainAxisSize: MainAxisSize.min, children: [
            FormField<String>(
              key: const ValueKey('short'),
              initialValue: '12',
              builder: (s) => text('1234'),
            ),
            FormField<String>(
              key: const ValueKey('long'),
              initialValue: '1234',
              builder: (s) => text('12'),
            ),
          ]));
      for (final id in ['short', 'long']) {
        final f = await _field(tester, id);
        expect(f['kind'], 'form_field', reason: id);
        expect(f['value'], isNull, reason: id);
        expect(_supports(f), isNot(contains('value')), reason: id);
        expect(_unsupported(f)['value'], contains('no visible EditableText'),
            reason: id);
      }
    });
  });

  testWidgets(
      'a FormField remembered by its key stays secret when its element is replaced and its builder shows a visible input on a new controller',
      (tester) async {
    final mount = ValueNotifier<int>(0);
    await _show(
        tester,
        ValueListenableBuilder<int>(
          valueListenable: mount,
          builder: (c, m, _) => KeyedSubtree(
            key: ValueKey('mount$m'),
            // FormField<int>, not <String>: the key memory of `isSecretEditable` only looks for a FormField<String>. (The write of the field's own key in
            // `isSecretField` is not shown necessary by this test: the memory by element answers first, and no shape I could build removed that one
            // and kept the other; it stays as defence in depth.)
            child: FormField<int>(
              key: const ValueKey('pw'),
              initialValue: 4821,
              builder: (s) => m == 0
                  ? TextField(
                      obscureText: true,
                      controller: TextEditingController(text: '4821'))
                  : TextField(controller: TextEditingController(text: '4821')),
            ),
          ),
        ));
    final seen = await _field(tester, 'pw');
    expect(seen['obscured'], true);
    mount.value = 1; // a new element for the FormField, the same ValueKey
    await tester.pump();
    final after = await _field(tester, 'pw');
    expect(after['obscured'], true);
    expect(after['value'], isNull);
    expect(jsonEncode(after), isNot(contains('4821')));
  });

  group('a checkbox in a group FormField', () {
    Widget group({required String? error, bool flagged = false}) =>
        FormField<bool>(
          validator: (_) => error,
          autovalidateMode: AutovalidateMode.always,
          builder: (s) => Column(mainAxisSize: MainAxisSize.min, children: [
            Checkbox(
                key: const ValueKey('a'),
                value: false,
                isError: flagged,
                onChanged: (_) {}),
            Checkbox(key: const ValueKey('b'), value: false, onChanged: (_) {}),
            if (s.hasError) Text(s.errorText!),
          ]),
        );

    testWidgets(
        'the group shows an error and the checkbox is not flagged: its error is unsupported, never "no error"',
        (tester) async {
      await _show(tester, group(error: 'Pick at least one'));
      for (final id in ['a', 'b']) {
        final f = await _field(tester, id);
        expect(f['hasError'], false, reason: id);
        expect(f['error'], isNull, reason: id);
        expect(_supports(f), isNot(contains('error')), reason: id);
        expect(_unsupported(f)['error'],
            contains('several inputs and has an error'),
            reason: id);
        expect(jsonEncode(f), isNot(contains('Pick at least one')), reason: id);
      }
    });

    testWidgets('the group has no error: "no error" is true and supported',
        (tester) async {
      await _show(tester, group(error: null));
      final f = await _field(tester, 'a');
      expect(f['hasError'], false);
      expect(_supports(f), contains('error'));
    });

    testWidgets(
        'a flagged checkbox (isError) in a group with an error really has one: supported, hasError true',
        (tester) async {
      await _show(tester, group(error: 'Pick at least one', flagged: true));
      final a = await _field(tester, 'a');
      expect(a['hasError'], true);
      expect(_supports(a), contains('error'));
      final b = await _field(tester, 'b'); // the other one is not flagged
      expect(_supports(b), isNot(contains('error')));
    });
  });
}
