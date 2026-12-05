import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-279: a scroll sent while the on-screen keyboard is still sliding in is undone on a device (the focused field keeps its caret on screen as the view
// shrinks), so `scroll up until ...` spent its 25 steps before the keyboard stopped. The agent waits for the keyboard inset to stop changing first.
// The test view is 800x600 logical pixels at a device pixel ratio of 3.

void main() {
  late ProbeExecutor executor;
  late String? raw;

  setUp(() {
    raw = null;
    executor = ProbeExecutor((s) => raw = s);
  });

  /// A long list with a field at the bottom (not focused, so the device's own caret reveal, which also calls `jumpTo`, does not blur what is measured). The controller records the keyboard inset at every `jumpTo`, which only the agent's scroll calls
  /// (the view changing size moves the position by other means).
  Future<(ScrollController, List<double>)> screen(WidgetTester tester) async {
    addTearDown(tester.view.resetViewInsets);
    final insetAtJump = <double>[];
    final controller =
        _JumpRecorder(() => insetAtJump.add(tester.view.viewInsets.bottom));
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: ListView(controller: controller, children: [
          const Text('Top of the list', key: ValueKey('top')),
          const SizedBox(height: 3000),
          const TextField(key: ValueKey('bottom')),
        ]),
      ),
    ));
    controller.jumpTo(controller.position.maxScrollExtent);
    await tester.pump();
    insetAtJump.clear();
    return (controller, insetAtJump);
  }

  Future<Map<String, dynamic>> scrollUp(WidgetTester tester,
      {void Function(int pump)? onPump}) async {
    var done = false;
    final call = executor
        .dispatch(ProbeRequest(
            jsonrpc: '2.0',
            id: 1,
            method: ProbeMethods.scroll,
            params: {
              'direction': 'up',
              'until': {'kind': 'text', 'text': 'Top of the list'},
            }))
        .whenComplete(() => done = true);
    for (var i = 0; i < 400 && !done; i++) {
      onPump?.call(i);
      await tester.pump(const Duration(milliseconds: 50));
    }
    await call;
    return jsonDecode(raw!) as Map<String, dynamic>;
  }

  testWidgets(
      'scroll up until waits for a keyboard that is still sliding in, then scrolls',
      (tester) async {
    final (controller, insetAtJump) = await screen(tester);
    tester.view.viewInsets = const FakeViewPadding(
        bottom: 300); // the keyboard has started to come up
    final res = await scrollUp(tester, onPump: (i) {
      // 300 -> 900 physical px over the first pumps, then it stays
      tester.view.viewInsets = FakeViewPadding(
          bottom: (300 + 150 * (i + 1)).clamp(300, 900).toDouble());
    });
    expect(res['error'], isNull, reason: '$res');
    expect(controller.offset, 0);
    expect(insetAtJump, isNotEmpty);
    expect(insetAtJump.every((v) => v == 900), isTrue,
        reason:
            'no scroll may run while the keyboard is still moving: $insetAtJump');
  });

  testWidgets(
      'a keyboard that only starts to slide in after the scroll arrived: the steps it undoes are redone once the view has settled',
      (tester) async {
    final (controller, _) = await screen(tester);
    // The inset reads 0 when the step arrives (as on a simulator, where the animation starts after the typing step returned). From then on the
    // view shrinks a little every frame for 30 frames and the focused field pushes the content back down each time, stronger than a step goes up.
    final res = await scrollUp(tester, onPump: (i) {
      if (i >= 30) return;
      tester.view.viewInsets = FakeViewPadding(bottom: 20.0 * (i + 1));
      (controller.position as _RecordingPosition).revealCaret(400);
    });
    expect(res['error'], isNull,
        reason:
            'the 25 steps must not be spent while the view is still changing: $res');
    expect(controller.offset, 0);
  });

  testWidgets(
      'a view of constant size: a step that cannot move (already at the top) is not waited out',
      (tester) async {
    final (controller, _) = await screen(tester);
    controller.jumpTo(0);
    var pumps = 0;
    final res = await scrollUp(tester, onPump: (_) => pumps++);
    expect(res['error'], isNull, reason: '$res');
    expect(pumps, lessThan(10),
        reason: 'the target is on screen at once; nothing waits');
  });

  testWidgets('no keyboard: scroll up until runs at once (no waiting is added)',
      (tester) async {
    final (controller, insetAtJump) = await screen(tester);
    var pumps = 0;
    final res = await scrollUp(tester, onPump: (_) => pumps++);
    expect(res['error'], isNull, reason: '$res');
    expect(controller.offset, 0);
    expect(insetAtJump.every((v) => v == 0), isTrue);
    expect(pumps, lessThan(20),
        reason: 'a screen without a keyboard must not wait');
  });

  testWidgets('a keyboard that is already still is waited for only a moment',
      (tester) async {
    final (controller, _) = await screen(tester);
    tester.view.viewInsets = const FakeViewPadding(bottom: 900);
    var pumps = 0;
    final res = await scrollUp(tester, onPump: (_) => pumps++);
    expect(res['error'], isNull, reason: '$res');
    expect(controller.offset, 0);
    expect(pumps, lessThan(40),
        reason:
            'three quiet looks of 50 ms, not the two-second cap, and one wait for the whole loop');
  });

  testWidgets(
      'a keyboard that never stops moving does not hang the step (two seconds at most)',
      (tester) async {
    await screen(tester);
    tester.view.viewInsets = const FakeViewPadding(bottom: 300);
    var pumps = 0;
    await scrollUp(tester, onPump: (i) {
      pumps++;
      tester.view.viewInsets = FakeViewPadding(
          bottom: i.isEven ? 300 : 600); // keeps changing for ever
    });
    expect(raw, isNotNull, reason: 'the step answered');
    expect(pumps, lessThan(150),
        reason:
            'the wait is capped at 40 looks of 50 ms, then the scroll runs');
  });
}

class _JumpRecorder extends ScrollController {
  _JumpRecorder(this.onJump);
  final void Function() onJump;

  @override
  ScrollPosition createScrollPosition(ScrollPhysics physics,
      ScrollContext context, ScrollPosition? oldPosition) {
    return _RecordingPosition(
        physics: physics,
        context: context,
        oldPosition: oldPosition,
        onJump: onJump);
  }
}

class _RecordingPosition extends ScrollPositionWithSingleContext {
  _RecordingPosition(
      {required super.physics,
      required super.context,
      super.oldPosition,
      required this.onJump});
  final void Function() onJump;

  @override
  void jumpTo(double value) {
    onJump();
    super.jumpTo(value);
  }

  /// What a focused field does as the view shrinks around it: moves the content so the caret stays on screen (not through jumpTo, so it is not counted).
  void revealCaret(double by) =>
      forcePixels((pixels + by).clamp(minScrollExtent, maxScrollExtent));
}
