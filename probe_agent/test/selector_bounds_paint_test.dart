import 'dart:convert';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/finder.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-314, review: what probe.selector_bounds answers decides what a redaction covers.
//  - "Widget not found" is only a selector that matches no widget: a match with no box of its own (a sliver) is measured through what it draws,
//    and one that cannot be measured is counted without a box, so the host fails closed instead of sending the picture.
//  - A box is where the widget is drawn: its paint transforms (scale, rotation, translation) are applied.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<Map<String, dynamic>> answer(String id) async {
    String? sent;
    final executor = ProbeExecutor((msg) => sent = msg);
    await executor.dispatch(ProbeRequest(
      jsonrpc: '2.0',
      id: 1,
      method: ProbeMethods.selectorBounds,
      params: {
        'selector': {'kind': 'id', 'text': '#$id'},
        'all': true, // what the CLI from 0.35.0 sends: the count and the box of every match
      },
    ));
    return jsonDecode(sent!) as Map<String, dynamic>;
  }

  Rect rectOf(Map<String, dynamic> box) => Rect.fromLTWH(
      (box['x'] as num).toDouble(), (box['y'] as num).toDouble(), (box['width'] as num).toDouble(), (box['height'] as num).toDouble());

  bool covers(Rect outer, Rect inner) =>
      outer.left <= inner.left + 1e-6 && outer.top <= inner.top + 1e-6 && outer.right >= inner.right - 1e-6 && outer.bottom >= inner.bottom - 1e-6;

  void expectRect(Rect got, Rect want) {
    expect(got.left, moreOrLessEquals(want.left, epsilon: 1e-6));
    expect(got.top, moreOrLessEquals(want.top, epsilon: 1e-6));
    expect(got.width, moreOrLessEquals(want.width, epsilon: 1e-6));
    expect(got.height, moreOrLessEquals(want.height, epsilon: 1e-6));
  }

  group('a match with no box of its own', () {
    testWidgets('a keyed SliverPadding is found, counted, and its box covers every text it draws', (tester) async {
      await tester.pumpWidget(const MaterialApp(
        home: Scaffold(
          body: CustomScrollView(slivers: [
            SliverToBoxAdapter(child: SizedBox(height: 40, child: Text('Header'))),
            SliverPadding(
              key: ValueKey('card_list'),
              padding: EdgeInsets.all(12),
              sliver: SliverToBoxAdapter(
                child: Column(children: [
                  SizedBox(height: 30, child: Text('4111 1111 1111 1111')),
                  SizedBox(height: 30, child: Text('5500 0000 0000 0004')),
                ]),
              ),
            ),
          ]),
        ),
      ));
      final a = await answer('card_list');
      expect(a['error'], isNull, reason: 'a widget that is on the screen was answered as not found');
      final r = a['result'] as Map<String, dynamic>;
      expect(r['count'], 1);
      final matches = (r['matches'] as List).cast<Map<String, dynamic>>();
      expect(matches, hasLength(1));
      final box = rectOf(matches.single);
      expect(covers(box, tester.getRect(find.text('4111 1111 1111 1111'))), isTrue);
      expect(covers(box, tester.getRect(find.text('5500 0000 0000 0004'))), isTrue);
      // the sliver's own painted region: the padding is inside too, and the header above is not
      expectRect(box, const Rect.fromLTWH(0, 40, 800, 84));
      expectRect(rectOf(r), box);
    });

    testWidgets('a first match that is a sliver and a second that is a box: both counted, both boxes', (tester) async {
      await tester.pumpWidget(MaterialApp(
        home: Scaffold(
          body: CustomScrollView(slivers: [
            const SliverToBoxAdapter(key: ValueKey('card'), child: SizedBox(height: 50, child: Text('first'))),
            SliverToBoxAdapter(
              child: Align(
                alignment: Alignment.topLeft,
                child: Container(key: const ValueKey('card'), width: 120, height: 40, child: const Text('second')),
              ),
            ),
          ]),
        ),
      ));
      final a = await answer('card');
      expect(a['error'], isNull, reason: 'a widget that is on the screen was answered as not found');
      final r = a['result'] as Map<String, dynamic>;
      expect(r['count'], 2);
      final matches = (r['matches'] as List).cast<Map<String, dynamic>>();
      expect(matches, hasLength(2));
      expectRect(rectOf(matches[0]), const Rect.fromLTWH(0, 0, 800, 50));
      expectRect(rectOf(matches[1]), const Rect.fromLTWH(0, 50, 120, 40));
      expectRect(rectOf(r), rectOf(matches[0]));
    });

    testWidgets('a sliver that scrolled away is measured off the screen, and still not "not found"', (tester) async {
      final controller = ScrollController(initialScrollOffset: 300);
      addTearDown(controller.dispose);
      await tester.pumpWidget(MaterialApp(
        home: Scaffold(
          body: CustomScrollView(controller: controller, slivers: const [
            SliverPadding(key: ValueKey('gone'), padding: EdgeInsets.all(8), sliver: SliverToBoxAdapter(child: SizedBox(height: 20))),
            SliverToBoxAdapter(child: SizedBox(height: 3000)),
          ]),
        ),
      ));
      final rect = ProbeFinder.paintedRect(tester.renderObject(find.byKey(const ValueKey('gone'), skipOffstage: false)));
      expect(rect, isNotNull);
      expect(rect!.bottom, lessThanOrEqualTo(0), reason: 'where its child was laid out, above the top edge of the view: nothing of it is in a picture');
    });

    test('a render object that is not in a tree has no box', () {
      expect(ProbeFinder.paintedRect(RenderSliverToBoxAdapter()), isNull);
      expect(ProbeFinder.paintedRect(RenderConstrainedBox(additionalConstraints: const BoxConstraints.tightFor(width: 10, height: 10))), isNull);
    });

    // A transform that gives no finite rectangle (the bottom-right entry of the matrix is 0): the widget is in the tree and cannot be measured.
    Widget unmeasurable(Widget child) => Transform(transform: Matrix4.identity()..setEntry(3, 3, 0), child: child);
    Widget keyedBox(double top) => Positioned(left: 10, top: top, width: 100, height: 20, child: Container(key: const ValueKey('secret')));

    testWidgets('a later match that cannot be measured is counted and has no box', (tester) async {
      await tester.pumpWidget(MaterialApp(
        home: Stack(children: [
          keyedBox(10),
          Positioned(left: 10, top: 100, width: 100, height: 20, child: unmeasurable(Container(key: const ValueKey('secret')))),
        ]),
      ));
      final r = (await answer('secret'))['result'] as Map<String, dynamic>;
      expect(r['count'], 2);
      expect(r['matches'] as List, hasLength(1), reason: 'the host sees more matches than boxes and sends nothing');
    });

    testWidgets('a first match that cannot be measured is an error that is not "not found"', (tester) async {
      await tester.pumpWidget(MaterialApp(
        home: Stack(children: [
          Positioned(left: 10, top: 10, width: 100, height: 20, child: unmeasurable(Container(key: const ValueKey('secret')))),
          keyedBox(100),
        ]),
      ));
      final a = await answer('secret');
      final error = a['error'] as Map<String, dynamic>?;
      expect(error, isNotNull);
      expect(error!['code'], isNot(ProbeError.widgetNotFound));
      expect(error['message'], contains('matches 2 widget'));
    });

    testWidgets('a selector that matches no widget is still "not found"', (tester) async {
      await tester.pumpWidget(const MaterialApp(home: Scaffold(body: Text('Something else'))));
      final a = await answer('nothing_here');
      expect((a['error'] as Map)['code'], ProbeError.widgetNotFound);
    });
  });

  group('a box is where the widget is drawn', () {
    Widget at(Widget child) => MaterialApp(
          home: Stack(children: [Positioned(left: 200, top: 100, width: 100, height: 20, child: child)]),
        );
    Widget target() => Container(key: const ValueKey('card'), color: const Color(0xFF00FF00));

    Future<Rect> boxOf(WidgetTester tester) async {
      final r = (await answer('card'))['result'] as Map<String, dynamic>;
      expectRect(rectOf((r['matches'] as List).single as Map<String, dynamic>), rectOf(r));
      return rectOf(r);
    }

    testWidgets('a widget under no transform is unchanged: localToGlobal and its size', (tester) async {
      await tester.pumpWidget(at(target()));
      final box = tester.renderObject<RenderBox>(find.byKey(const ValueKey('card')));
      expectRect(await boxOf(tester), box.localToGlobal(Offset.zero) & box.size);
      expectRect(await boxOf(tester), const Rect.fromLTWH(200, 100, 100, 20));
    });

    testWidgets('Transform.scale(2) around the centre: twice the size, the same centre', (tester) async {
      await tester.pumpWidget(at(Transform.scale(scale: 2, child: target())));
      expectRect(await boxOf(tester), const Rect.fromLTWH(150, 90, 200, 40));
    });

    testWidgets('a rotation by 90 degrees swaps width and height around the centre', (tester) async {
      await tester.pumpWidget(at(Transform.rotate(angle: math.pi / 2, child: target())));
      expectRect(await boxOf(tester), const Rect.fromLTWH(240, 60, 20, 100));
    });

    testWidgets('a translation moves the box', (tester) async {
      await tester.pumpWidget(at(Transform.translate(offset: const Offset(30, -15), child: target())));
      expectRect(await boxOf(tester), const Rect.fromLTWH(230, 85, 100, 20));
    });

    testWidgets('nested transforms: a translation inside a scale inside a rotation', (tester) async {
      await tester.pumpWidget(at(Transform.rotate(
        angle: math.pi / 2,
        child: Transform.scale(scale: 2, child: Transform.translate(offset: const Offset(10, 0), child: target())),
      )));
      // translate: (210,100) 100x20; scale 2 about (250,110): (170,90) 200x40; rotate 90 degrees about (250,110): 40 wide, 200 tall
      expectRect(await boxOf(tester), const Rect.fromLTWH(230, 30, 40, 200));
    });

    testWidgets('the centre of the box is the point a tap on the widget lands on', (tester) async {
      await tester.pumpWidget(at(Transform.scale(scale: 2, alignment: Alignment.topLeft, child: target())));
      final box = tester.renderObject<RenderBox>(find.byKey(const ValueKey('card')));
      final got = await boxOf(tester);
      expectRect(got, const Rect.fromLTWH(200, 100, 200, 40));
      final tap = box.localToGlobal(box.size.center(Offset.zero));
      expect(got.center.dx, moreOrLessEquals(tap.dx, epsilon: 1e-6));
      expect(got.center.dy, moreOrLessEquals(tap.dy, epsilon: 1e-6));
    });

    testWidgets('the boxes are logical pixels at any device pixel ratio', (tester) async {
      tester.view.devicePixelRatio = 3;
      tester.view.physicalSize = const Size(1200, 2400);
      addTearDown(tester.view.reset);
      await tester.pumpWidget(at(Transform.scale(scale: 2, child: target())));
      expectRect(await boxOf(tester), const Rect.fromLTWH(150, 90, 200, 40));
    });
  });
}

