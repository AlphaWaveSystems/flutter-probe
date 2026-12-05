import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';

// FP-277: an action on a target under the on-screen keyboard must fail (or the keyboard must close first), never pass.
// The test view is 800x600 logical pixels at a device pixel ratio of 3; a keyboard of 900 physical px (300 logical) starts at y=300.

Future<Map<String, dynamic>> _rpc(WidgetTester tester, String method, Map<String, dynamic> params) async {
  String? raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex
      .dispatch(ProbeRequest(jsonrpc: '2.0', id: 1, method: method, params: params))
      .whenComplete(() => done = true);
  for (var i = 0; i < 300 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 50));
  }
  await call;
  return jsonDecode(raw!) as Map<String, dynamic>;
}

void _keyboard(WidgetTester tester, {required bool up}) {
  tester.view.viewInsets = FakeViewPadding(bottom: up ? 900 : 0);
}

Map<String, dynamic> _sel(String id, {bool close = false}) => {
  'kind': 'id',
  'text': '#$id',
  if (close) 'close_keyboard': true,
};

class _Counts {
  int tap = 0, hold = 0, dbl = 0;
  String typed = '';
}

/// A form that does not resize for the keyboard: `top` is a field at the top, `low` a field, a button, a long-press and a double-tap target near
/// the bottom (y 450-590, under a keyboard that starts at 300) and `high` a button at y 120 (above it).
Widget _form(_Counts c, FocusNode focus, {bool resize = false}) {
  return MaterialApp(
    home: Scaffold(
      resizeToAvoidBottomInset: resize,
      body: Stack(children: [
        Positioned(left: 16, right: 16, top: 16, child: TextField(key: const ValueKey('top'), focusNode: focus)),
        Positioned(
          left: 16,
          top: 100,
          child: ElevatedButton(key: const ValueKey('high'), onPressed: () => c.tap++, child: const Text('High')),
        ),
        Positioned(
          left: 16,
          top: 450,
          child: ElevatedButton(key: const ValueKey('low'), onPressed: () => c.tap++, child: const Text('Low')),
        ),
        Positioned(
          left: 16,
          top: 500,
          width: 200,
          height: 40,
          child: GestureDetector(
            key: const ValueKey('hold'),
            behavior: HitTestBehavior.opaque,
            onLongPress: () => c.hold++,
            onDoubleTap: () => c.dbl++,
            child: const Text('Hold'),
          ),
        ),
        Positioned(
          left: 16,
          right: 16,
          top: 540,
          child: TextField(key: const ValueKey('lowfield'), onChanged: (v) => c.typed = v),
        ),
      ]),
    ),
  );
}

Future<void> _open(WidgetTester tester, _Counts c, FocusNode focus, {bool keyboard = true, bool closesWithFocus = true}) async {
  tester.view.physicalSize = const Size(2400, 1800);
  tester.view.devicePixelRatio = 3.0;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(_form(c, focus));
  if (keyboard) {
    focus.requestFocus();
    _keyboard(tester, up: true);
    if (closesWithFocus) {
      // what a real keyboard does when the field loses focus
      focus.addListener(() {
        if (!focus.hasFocus) _keyboard(tester, up: false);
      });
    }
    await tester.pump();
  }
}

void main() {
  const actions = <(String, String, Map<String, dynamic> Function(String, bool))>[
    (ProbeMethods.tap, 'tap', _plain),
    (ProbeMethods.longPress, 'long press', _plain),
    (ProbeMethods.doubleTap, 'double tap', _plain),
    (ProbeMethods.type_, 'type into', _typed),
  ];

  for (final a in actions) {
    final method = a.$1, verb = a.$2, params = a.$3;
    final id = method == ProbeMethods.tap
        ? 'low'
        : method == ProbeMethods.type_
        ? 'lowfield'
        : 'hold';

    testWidgets('$verb on a target under the keyboard fails and says so', (tester) async {
      final c = _Counts();
      final focus = FocusNode();
      addTearDown(focus.dispose);
      await _open(tester, c, focus);
      final res = await _rpc(tester, method, params(id, false));
      final err = res['error'] as Map<String, dynamic>?;
      expect(err, isNotNull, reason: 'the step must fail, not pass');
      final msg = err!['message'] as String;
      expect(msg, contains(verb));
      expect(msg, contains('under the on-screen keyboard'));
      expect(msg, contains('close keyboard'));
      expect(msg, contains('--close-keyboard-before-action'));
      expect(c.tap + c.hold + c.dbl, 0, reason: 'nothing was pressed');
      expect(c.typed, '');
    });

    testWidgets('$verb on a target under the keyboard closes the keyboard first when asked to', (tester) async {
      final c = _Counts();
      final focus = FocusNode();
      addTearDown(focus.dispose);
      await _open(tester, c, focus);
      final res = await _rpc(tester, method, params(id, true));
      expect(res['error'], isNull, reason: '${res['error']}');
      expect(focus.hasFocus, isFalse, reason: 'the keyboard was closed');
      switch (method) {
        case ProbeMethods.tap:
          expect(c.tap, 1);
        case ProbeMethods.longPress:
          expect(c.hold, 1);
        case ProbeMethods.doubleTap:
          expect(c.dbl, 1);
        default:
          expect(c.typed, 'hello');
      }
      await tester.pump(const Duration(seconds: 1));
    });

    testWidgets('$verb on a target that is still under the keyboard after closing it fails', (tester) async {
      final c = _Counts();
      final focus = FocusNode();
      addTearDown(focus.dispose);
      // the keyboard stays up (an app that keeps it open, or a native field the agent cannot unfocus)
      await _open(tester, c, focus, closesWithFocus: false);
      final res = await _rpc(tester, method, params(id, true));
      final err = res['error'] as Map<String, dynamic>?;
      expect(err, isNotNull);
      expect(err!['message'], contains('still under the on-screen keyboard'));
      expect(c.tap + c.hold + c.dbl, 0);
    });

    testWidgets('$verb passes with no keyboard up', (tester) async {
      final c = _Counts();
      final focus = FocusNode();
      addTearDown(focus.dispose);
      await _open(tester, c, focus, keyboard: false);
      final res = await _rpc(tester, method, params(id, false));
      expect(res['error'], isNull, reason: '${res['error']}');
      await tester.pump(const Duration(seconds: 1));
    });

    testWidgets('$verb passes when the keyboard slides out while the step starts', (tester) async {
      final c = _Counts();
      final focus = FocusNode();
      addTearDown(focus.dispose);
      await _open(tester, c, focus, closesWithFocus: false);
      Future.delayed(const Duration(milliseconds: 120), () => _keyboard(tester, up: false));
      final res = await _rpc(tester, method, params(id, false));
      expect(res['error'], isNull, reason: 'a keyboard on its way out is not a cover: ${res['error']}');
      await tester.pump(const Duration(seconds: 1));
    });
  }

  testWidgets('a tap on a target above the keyboard passes while the keyboard is up', (tester) async {
    final c = _Counts();
    final focus = FocusNode();
    addTearDown(focus.dispose);
    await _open(tester, c, focus);
    final res = await _rpc(tester, ProbeMethods.tap, {'selector': _sel('high')});
    expect(res['error'], isNull, reason: '${res['error']}');
    expect(c.tap, 1);
    expect(focus.hasFocus, isTrue, reason: 'the keyboard is left alone when nothing is under it');
  });

  // Boundary: the center of the target is on the keyboard's top edge (covered) or half a pixel above it (not covered).
  for (final c in [(0.0, true), (0.5, false), (-0.5, true)]) {
    testWidgets('a target whose center is ${c.$1} px ${c.$1 >= 0 ? 'above' : 'below'} the keyboard edge ${c.$2 ? 'fails' : 'passes'}', (tester) async {
      final counts = _Counts();
      final focus = FocusNode();
      addTearDown(focus.dispose);
      await _open(tester, counts, focus, keyboard: false);
      final centerY = tester.getCenter(find.byKey(const ValueKey('low'))).dy;
      // keyboard top (logical) = centerY + offset; physical inset = 1800 - top * 3
      tester.view.viewInsets = FakeViewPadding(bottom: 1800 - (centerY + c.$1) * 3);
      await tester.pump();
      final res = await _rpc(tester, ProbeMethods.tap, {'selector': _sel('low')});
      if (c.$2) {
        expect(res['error'], isNotNull, reason: 'center at or under the edge is covered');
        expect(counts.tap, 0);
      } else {
        expect(res['error'], isNull, reason: '${res['error']}');
        expect(counts.tap, 1);
      }
    });
  }

  testWidgets('a bare `type` into the focused field has no target and is not held back by the keyboard', (tester) async {
    final counts = _Counts();
    final focus = FocusNode();
    addTearDown(focus.dispose);
    await _open(tester, counts, focus);
    final res = await _rpc(tester, ProbeMethods.type_, {
      'selector': {'kind': 'text', 'text': ''},
      'text': 'a@b.c',
    });
    expect(res['error'], isNull, reason: '${res['error']}');
  });

  testWidgets('a tap on the top field while the keyboard is up still passes and keeps the focus', (tester) async {
    final counts = _Counts();
    final focus = FocusNode();
    addTearDown(focus.dispose);
    await _open(tester, counts, focus);
    final res = await _rpc(tester, ProbeMethods.tap, {'selector': _sel('top', close: true)});
    expect(res['error'], isNull, reason: '${res['error']}');
    expect(focus.hasFocus, isTrue, reason: 'a field above the keyboard is not a reason to close it');
  });

  testWidgets('a tap on a button does not move the focus to a text field elsewhere in the form', (tester) async {
    final counts = _Counts();
    final focus = FocusNode();
    addTearDown(focus.dispose);
    await _open(tester, counts, focus, keyboard: false);
    expect(focus.hasFocus, isFalse);
    final res = await _rpc(tester, ProbeMethods.tap, {'selector': _sel('high')});
    expect(res['error'], isNull, reason: '${res['error']}');
    expect(counts.tap, 1);
    expect(focus.hasFocus, isFalse, reason: 'a real tap on a button does not open the keyboard');
  });

  testWidgets('a screen that resizes for the keyboard: a button below the visible edge of a scroll view fails, and passes after the keyboard closes', (tester) async {
    tester.view.physicalSize = const Size(2400, 1800);
    tester.view.devicePixelRatio = 3.0;
    addTearDown(tester.view.reset);
    var signedIn = 0;
    final focus = FocusNode();
    addTearDown(focus.dispose);
    // The login page of the report: a form in a scroll view that shrinks with the keyboard; the button is past the new bottom edge.
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: SingleChildScrollView(
          child: Column(children: [
            TextField(key: const ValueKey('top'), focusNode: focus),
            const SizedBox(height: 380),
            ElevatedButton(key: const ValueKey('signin'), onPressed: () => signedIn++, child: const Text('Sign in')),
            const SizedBox(height: 20),
          ]),
        ),
      ),
    ));
    focus.requestFocus();
    _keyboard(tester, up: true);
    focus.addListener(() {
      if (!focus.hasFocus) _keyboard(tester, up: false);
    });
    await tester.pump();

    final failed = await _rpc(tester, ProbeMethods.tap, {'selector': _sel('signin')});
    expect(failed['error'], isNotNull);
    expect(signedIn, 0);

    final ok = await _rpc(tester, ProbeMethods.tap, {'selector': _sel('signin', close: true)});
    expect(ok['error'], isNull, reason: '${ok['error']}');
    expect(signedIn, 1);
  });
}

Map<String, dynamic> _plain(String id, bool close) => {'selector': _sel(id, close: close)};

Map<String, dynamic> _typed(String id, bool close) => {'selector': _sel(id, close: close), 'text': 'hello'};
