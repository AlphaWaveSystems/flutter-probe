import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';

Future<Map<String, dynamic>> _dispatch(WidgetTester tester, String method, Map<String, dynamic> params) async {
  String? raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex
      .dispatch(ProbeRequest(jsonrpc: '2.0', id: 1, method: method, params: params))
      .whenComplete(() => done = true);
  for (var i = 0; i < 400 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 16));
  }
  expect(done, isTrue, reason: '$method did not finish in 400 frames');
  await call;
  return jsonDecode(raw!) as Map<String, dynamic>;
}

Map<String, dynamic> _id(String id) => {'kind': 'id', 'text': '#$id'};

void main() {
  testWidgets('a swipe moves once per frame with rising time stamps and lifts at rest', (tester) async {
    final stamps = <Duration>[];
    Duration? lifted;
    double? velocity;
    await tester.pumpWidget(MaterialApp(
      home: Center(
        child: Listener(
          onPointerMove: (e) => stamps.add(e.timeStamp),
          onPointerUp: (e) => lifted = e.timeStamp,
          child: GestureDetector(
            key: const ValueKey('pad'),
            onVerticalDragEnd: (d) => velocity = d.velocity.pixelsPerSecond.dy,
            child: Container(width: 300, height: 400, color: Colors.blue),
          ),
        ),
      ),
    ));
    final res = await _dispatch(tester, ProbeMethods.swipe, {'direction': 'up', 'selector': _id('pad')});
    expect(res['error'], isNull);
    expect(stamps.length, 18);
    for (var i = 1; i < stamps.length; i++) {
      expect(stamps[i] - stamps[i - 1], const Duration(milliseconds: 16));
    }
    expect(lifted! - stamps.last, const Duration(milliseconds: 128));
    expect(velocity, 0, reason: 'no fling (#644)');
  });

  // iOS and macOS scroll physics shorten a small first move (see _travel): these fail with eighteen equal moves.
  testWidgets('a default swipe and a drag travel their whole distance on every platform', (tester) async {
    final list = ScrollController(initialScrollOffset: 600);
    addTearDown(list.dispose);
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: ListView.builder(
          key: const ValueKey('l'),
          controller: list,
          itemCount: 100,
          itemBuilder: (c, i) => SizedBox(key: ValueKey('r$i'), height: 50, child: Text('r$i')),
        ),
      ),
    ));
    var res = await _dispatch(tester, ProbeMethods.swipe, {'direction': 'up', 'selector': _id('l')});
    expect(res['error'], isNull);
    await tester.pumpAndSettle();
    expect(list.offset, closeTo(900, 0.5));

    list.jumpTo(600);
    await tester.pumpAndSettle();
    res = await _dispatch(tester, ProbeMethods.drag, {'from': _id('r20'), 'to': _id('r14')});
    expect(res['error'], isNull);
    await tester.pumpAndSettle();
    expect(list.offset, closeTo(900, 0.5));

    final page = PageController();
    addTearDown(page.dispose);
    await tester.pumpWidget(MaterialApp(
      home: PageView(key: const ValueKey('p'), controller: page, children: [Container(color: Colors.red), Container(color: Colors.blue)]),
    ));
    res = await _dispatch(tester, ProbeMethods.swipe, {'direction': 'left', 'selector': _id('p')});
    expect(res['error'], isNull);
    await tester.pumpAndSettle();
    expect(page.page, closeTo(1, 0.01));
  }, variant: const TargetPlatformVariant({TargetPlatform.android, TargetPlatform.iOS, TargetPlatform.macOS}));

  testWidgets('a swipe and a drag send their moves apart in time, not in one jump', (tester) async {
    for (final method in [ProbeMethods.swipe, ProbeMethods.drag]) {
      final times = <DateTime>[];
      await tester.pumpWidget(MaterialApp(
        home: Center(
          child: Listener(
            onPointerMove: (_) => times.add(tester.binding.clock.now()),
            child: Column(mainAxisSize: MainAxisSize.min, children: [
              Container(key: const ValueKey('a'), width: 300, height: 200, color: Colors.red),
              Container(key: const ValueKey('b'), width: 300, height: 200, color: Colors.blue),
            ]),
          ),
        ),
      ));
      final res = await _dispatch(tester, method,
          method == ProbeMethods.swipe ? {'direction': 'down', 'selector': _id('a')} : {'from': _id('a'), 'to': _id('b')});
      expect(res['error'], isNull);
      expect(times, hasLength(18), reason: method);
      expect(times.last.difference(times.first), greaterThanOrEqualTo(const Duration(milliseconds: 16 * 17)), reason: method);
    }
  });

  testWidgets('drag moves a Draggable onto a DragTarget', (tester) async {
    String? accepted;
    await tester.pumpWidget(MaterialApp(
      home: Column(children: [
        const Draggable<String>(
          key: ValueKey('from'),
          data: 'x',
          feedback: SizedBox(width: 50, height: 50),
          child: ColoredBox(color: Colors.red, child: SizedBox(width: 50, height: 50)),
        ),
        const SizedBox(height: 200),
        DragTarget<String>(
          key: const ValueKey('to'),
          onAcceptWithDetails: (d) => accepted = d.data,
          builder: (_, __, ___) => const ColoredBox(color: Colors.green, child: SizedBox(width: 50, height: 50)),
        ),
      ]),
    ));
    final res = await _dispatch(tester, ProbeMethods.drag, {'from': _id('from'), 'to': _id('to')});
    expect(res['error'], isNull);
    await tester.pumpAndSettle();
    expect(accepted, 'x');
  });

  testWidgets('drag scrolls a ListView from one row to another', (tester) async {
    final controller = ScrollController();
    addTearDown(controller.dispose);
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: ListView.builder(
          controller: controller,
          itemCount: 100,
          itemBuilder: (c, i) => SizedBox(key: ValueKey('row$i'), height: 50, child: Text('row $i')),
        ),
      ),
    ));
    final res = await _dispatch(tester, ProbeMethods.drag, {'from': _id('row8'), 'to': _id('row2')});
    expect(res['error'], isNull);
    await tester.pumpAndSettle();
    // The finger travels 300 up.
    expect(controller.offset, greaterThan(250));
  });

  testWidgets('a drag ends at rest: it does not fling past its target', (tester) async {
    final controller = ScrollController();
    addTearDown(controller.dispose);
    double? velocity;
    await tester.pumpWidget(MaterialApp(
      home: Center(
        child: GestureDetector(
          onVerticalDragEnd: (d) => velocity = d.velocity.pixelsPerSecond.dy,
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Container(key: const ValueKey('low'), width: 100, height: 100, color: Colors.red),
            Container(key: const ValueKey('high'), width: 100, height: 100, color: Colors.blue),
          ]),
        ),
      ),
    ));
    final res = await _dispatch(tester, ProbeMethods.drag, {'from': _id('high'), 'to': _id('low')});
    expect(res['error'], isNull);
    expect(velocity, 0);
  });

  testWidgets('a smooth tap holds the press; a plain one lifts at once', (tester) async {
    for (final smooth in [false, true]) {
      DateTime? down;
      Duration? held;
      await tester.pumpWidget(MaterialApp(
        home: Center(
          child: Listener(
            onPointerDown: (_) => down = tester.binding.clock.now(),
            onPointerUp: (_) => held = tester.binding.clock.now().difference(down!),
            child: Container(key: const ValueKey('pad'), width: 100, height: 100, color: Colors.blue),
          ),
        ),
      ));
      final res = await _dispatch(tester, ProbeMethods.tap, {'selector': _id('pad'), if (smooth) 'smooth': true});
      expect(res['error'], isNull);
      expect(held! >= const Duration(milliseconds: 80), smooth, reason: 'smooth=$smooth held $held');
    }
  });

  Future<(TextEditingController, List<String>)> typeField(WidgetTester tester, {List<TextInputFormatter>? formatters}) async {
    final controller = TextEditingController(text: 'old');
    addTearDown(controller.dispose);
    final changes = <String>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: TextField(key: const ValueKey('f'), controller: controller, inputFormatters: formatters, onChanged: changes.add),
      ),
    ));
    return (controller, changes);
  }

  testWidgets('smooth typing enters one character at a time and replaces the old text of a named field', (tester) async {
    final (controller, changes) = await typeField(tester);
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': 'a👍é', 'smooth': true});
    expect(res['error'], isNull);
    expect(changes, ['a', 'a👍', 'a👍é']);
    expect(controller.text, 'a👍é');
  });

  testWidgets('smooth typing of a long text updates the field at most 50 times and ends with the whole text', (tester) async {
    final (controller, changes) = await typeField(tester);
    final text = 'x' * 500;
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': text, 'smooth': true});
    expect(res['error'], isNull);
    expect(changes.length, lessThanOrEqualTo(50));
    expect(controller.text, text);
  });

  testWidgets('smooth typing of an empty text clears a named field, as plain typing does', (tester) async {
    final (controller, _) = await typeField(tester);
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': '', 'smooth': true});
    expect(res['error'], isNull);
    expect(controller.text, '');
  });

  testWidgets('smooth typing runs the input formatters on each piece', (tester) async {
    final (controller, _) = await typeField(tester, formatters: [FilteringTextInputFormatter.digitsOnly]);
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': '1a2b3', 'smooth': true});
    expect(res['error'], isNull);
    expect(controller.text, '123');
  });

  testWidgets('smooth typing ends like plain typing when a formatter refuses a piece', (tester) async {
    // Takes "", or a number of two digits and more that does not start with 0: a single first digit is refused.
    final formatter = TextInputFormatter.withFunction((old, next) => RegExp(r'^(|[1-9]\d+)$').hasMatch(next.text) ? next : old);
    for (final smooth in [false, true]) {
      final (controller, changes) = await typeField(tester, formatters: [formatter]);
      controller.text = '99';
      final res = await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': '42', if (smooth) 'smooth': true});
      expect(res['error'], isNull);
      expect(controller.text, '42', reason: 'smooth=$smooth');
      expect(changes.last, '42', reason: 'smooth=$smooth');
      await tester.pumpWidget(const SizedBox());
    }
  });

  testWidgets('smooth typing without a target inserts at the caret, and ends like plain typing', (tester) async {
    final (controller, _) = await typeField(tester, formatters: [FilteringTextInputFormatter.digitsOnly]);
    await tester.tap(find.byKey(const ValueKey('f')));
    await tester.pump();
    controller.value = const TextEditingValue(text: '19', selection: TextSelection.collapsed(offset: 1));
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': {'kind': 'text', 'text': ''}, 'text': '2x3', 'smooth': true});
    expect(res['error'], isNull);
    expect(controller.text, '1239');
  });

  testWidgets('a smooth scroll whose animation cannot run jumps after a second', (tester) async {
    final controller = ScrollController();
    addTearDown(controller.dispose);
    await tester.pumpWidget(MaterialApp(
      home: TickerMode(
        enabled: false,
        child: Scaffold(
          body: ListView.builder(
            key: const ValueKey('l'),
            controller: controller,
            itemCount: 100,
            itemBuilder: (c, i) => SizedBox(height: 50, child: Text('r$i')),
          ),
        ),
      ),
    ));
    final res = await _dispatch(tester, ProbeMethods.scroll, {'direction': 'down', 'selector': _id('l'), 'smooth': true});
    expect(res['error'], isNull);
    expect(controller.offset, greaterThan(200));
  });

  testWidgets('smooth typing does not submit twice when the app clears the field itself', (tester) async {
    final controller = TextEditingController();
    addTearDown(controller.dispose);
    final submitted = <String>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: TextField(
          key: const ValueKey('f'),
          controller: controller,
          onChanged: (v) {
            if (v.length == 4) {
              submitted.add(v);
              controller.clear();
            }
          },
        ),
      ),
    ));
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': '1234', 'smooth': true});
    expect(res['error'], isNull);
    expect(submitted, ['1234']);
    expect(controller.text, '');
  });

  testWidgets('smooth typing tells onChanged the same last value as plain typing under a length limit', (tester) async {
    for (final smooth in [false, true]) {
      final (controller, changes) = await typeField(tester, formatters: [LengthLimitingTextInputFormatter(1)]);
      controller.text = '7';
      await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': '42', if (smooth) 'smooth': true});
      expect(controller.text, '7', reason: 'smooth=$smooth');
      expect(changes, isEmpty, reason: 'smooth=$smooth');
      await tester.pumpWidget(const SizedBox());
    }
  });

  testWidgets('smooth typing never runs an app formatter outside real input: a stateful one gets the text once', (tester) async {
    for (final smooth in [false, true]) {
      final formatter = _Remembering();
      final (controller, _) = await typeField(tester, formatters: [formatter]);
      controller.text = '';
      await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': '1234', if (smooth) 'smooth': true});
      expect(controller.text, '1234', reason: 'smooth=$smooth');
      expect(formatter.calls, 1, reason: 'smooth=$smooth');
      await tester.pumpWidget(const SizedBox());
    }
  });

  testWidgets('a subclass of a built-in formatter counts as the app\'s own: it is not run ahead of typing', (tester) async {
    final formatter = _CountingFilter();
    final (controller, _) = await typeField(tester, formatters: [formatter]);
    controller.text = '';
    await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': '1234', 'smooth': true});
    expect(controller.text, '1234');
    expect(formatter.calls, 1);
  });

  testWidgets('a short drag over a list travels its whole distance, as one move did', (tester) async {
    for (final rows in [1, 2, 4]) {
      final list = ScrollController(initialScrollOffset: 600);
      await tester.pumpWidget(MaterialApp(
        key: UniqueKey(),
        home: Scaffold(
          body: ListView.builder(
            controller: list,
            itemCount: 100,
            itemBuilder: (c, i) => SizedBox(key: ValueKey('r$i'), height: 30, child: Text('r$i')),
          ),
        ),
      ));
      final res = await _dispatch(tester, ProbeMethods.drag, {'from': _id('r25'), 'to': _id('r${25 - rows}')});
      expect(res['error'], isNull);
      await tester.pumpAndSettle();
      expect(list.offset - 600, closeTo(30.0 * rows, 0.5), reason: '$rows rows');
      await tester.pumpWidget(const SizedBox());
      list.dispose();
    }
  }, variant: const TargetPlatformVariant({TargetPlatform.android, TargetPlatform.iOS, TargetPlatform.macOS}));

  testWidgets('smooth typing over a selection replaces it, piece by piece', (tester) async {
    final (controller, changes) = await typeField(tester);
    await tester.tap(find.byKey(const ValueKey('f')));
    await tester.pump();
    controller.value = const TextEditingValue(text: 'abcd', selection: TextSelection(baseOffset: 1, extentOffset: 3));
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': {'kind': 'text', 'text': ''}, 'text': 'XY', 'smooth': true});
    expect(res['error'], isNull);
    expect(changes, ['aXd', 'aXYd']);
  });

  // A row with onTap makes the drag recognizer compete with the tap: the first move wins the gesture and is not applied.
  testWidgets('a swipe over tappable rows travels as far as ten equal moves would', (tester) async {
    // What ten equal moves, the way swipe moved before, do to this 600 high list (measured on that code): percent to logical pixels.
    final cut = defaultTargetPlatform != TargetPlatform.android;
    for (final MapEntry(key: percent, value: travel) in {20: cut ? 85.2 : 96.0, 50: 270.0, 90: 486.0}.entries) {
      final list = ScrollController(initialScrollOffset: 600);
      await tester.pumpWidget(MaterialApp(
        key: UniqueKey(),
        home: Scaffold(
          body: ListView.builder(
            key: const ValueKey('l'),
            controller: list,
            itemCount: 100,
            itemBuilder: (c, i) => ListTile(title: Text('r$i'), onTap: () {}),
          ),
        ),
      ));
      final res = await _dispatch(tester, ProbeMethods.swipe, {'direction': 'up', 'percent': percent, 'selector': _id('l')});
      expect(res['error'], isNull);
      await tester.pumpAndSettle();
      expect(list.offset - 600, closeTo(travel, 0.5), reason: '$percent percent');
      await tester.pumpWidget(const SizedBox());
      list.dispose();
    }
  }, variant: const TargetPlatformVariant({TargetPlatform.android, TargetPlatform.iOS, TargetPlatform.macOS}));

  testWidgets('smooth typing says so when the field goes away half way', (tester) async {
    var shown = true;
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: StatefulBuilder(
          builder: (context, setState) => shown
              ? TextField(key: const ValueKey('f'), onChanged: (v) => setState(() => shown = v.length < 2))
              : const Text('gone'),
        ),
      ),
    ));
    final res = await _dispatch(tester, ProbeMethods.type_, {'selector': _id('f'), 'text': 'abcdef', 'smooth': true});
    expect(res['error']['message'], contains('went away after 2 of 6'));
  });

  testWidgets('a smooth scroll passes through the offsets in between; a plain one jumps', (tester) async {
    for (final smooth in [false, true]) {
      final controller = ScrollController();
      final seen = <double>{};
      controller.addListener(() => seen.add(controller.offset));
      await tester.pumpWidget(MaterialApp(
        home: Scaffold(
          body: SizedBox(
            height: 300,
            child: ListView.builder(
              key: ValueKey('list$smooth'),
              controller: controller,
              itemCount: 100,
              itemBuilder: (c, i) => SizedBox(height: 50, child: Text('row $i')),
            ),
          ),
        ),
      ));
      final res = await _dispatch(
          tester, ProbeMethods.scroll, {'direction': 'down', 'selector': _id('list$smooth'), if (smooth) 'smooth': true});
      expect(res['error'], isNull);
      expect(controller.offset, closeTo(150, 0.01));
      expect(seen.length, smooth ? greaterThan(3) : 1, reason: 'smooth=$smooth saw $seen');
      controller.dispose();
    }
  });
}

/// Keeps what it was given across calls, as mask formatters do: running it ahead of the real input would double the text.
class _Remembering extends TextInputFormatter {
  int calls = 0;
  String _buffer = '';

  @override
  TextEditingValue formatEditUpdate(TextEditingValue oldValue, TextEditingValue newValue) {
    calls++;
    _buffer += newValue.text.substring(oldValue.text.length);
    return TextEditingValue(text: _buffer, selection: TextSelection.collapsed(offset: _buffer.length));
  }
}

class _CountingFilter extends FilteringTextInputFormatter {
  _CountingFilter() : super.allow(RegExp('[0-9]'));
  int calls = 0;

  @override
  TextEditingValue formatEditUpdate(TextEditingValue oldValue, TextEditingValue newValue) {
    calls++;
    return super.formatEditUpdate(oldValue, newValue);
  }
}
