import 'package:flutter/widgets.dart';
import 'package:flutter_probe_agent/flutter_probe_agent.dart';
import 'package:flutter_test/flutter_test.dart';

/// The app under the overlay: one tappable box that counts its taps, so a test can see whether a touch reached it.
class _App extends StatefulWidget {
  const _App();
  @override
  State<_App> createState() => _AppState();
}

class _AppState extends State<_App> {
  int taps = 0;
  @override
  Widget build(BuildContext context) => Directionality(
        textDirection: TextDirection.ltr,
        child: Center(child: GestureDetector(key: const ValueKey('app_box'), onTap: () => setState(() => taps++), child: Container(width: 100, height: 100, color: const Color(0xFF00AA00), child: Text('taps $taps')))),
      );
}

PairingOffer _offer({int seconds = 60, String code = '48217305'}) => PairingOffer(code: code, expiresAt: DateTime.now().add(Duration(seconds: seconds)));

Future<void> _holdTwoFingers(WidgetTester tester, {Duration holdFor = const Duration(milliseconds: 900)}) async {
  final a = await tester.startGesture(const Offset(50, 300), pointer: 1);
  final b = await tester.startGesture(const Offset(200, 300), pointer: 2);
  await tester.pump(holdFor);
  await a.up();
  await b.up();
  await tester.pump();
}

void main() {
  late int started;
  late int stopped;
  late PairingOffer? offer;

  Widget overlay({bool enabled = true, Duration holdFor = const Duration(milliseconds: 800)}) => ProbePairingOverlay(
        enabled: enabled,
        holdFor: holdFor,
        startPairing: () {
          started++;
          return offer;
        },
        stopPairing: () => stopped++,
        child: const _App(),
      );

  setUp(() {
    started = 0;
    stopped = 0;
    offer = _offer();
  });

  testWidgets('a build without the agent shows the app and nothing else, and holding two fingers does nothing', (tester) async {
    await tester.pumpWidget(overlay(enabled: false));
    expect(find.descendant(of: find.byType(ProbePairingOverlay), matching: find.byType(Stack)), findsNothing); // it adds nothing around the app
    await _holdTwoFingers(tester);
    expect(started, 0);
    expect(find.byKey(const ValueKey('probe_pair_title')), findsNothing);
    expect(find.text('taps 0'), findsOneWidget);
  });

  testWidgets('by default the overlay is enabled only in a build with the agent (this test run has none)', (tester) async {
    await tester.pumpWidget(ProbePairingOverlay(startPairing: () { started++; return offer; }, stopPairing: () => stopped++, child: const _App()));
    await _holdTwoFingers(tester);
    expect(started, 0);
    expect(find.byKey(const ValueKey('probe_pair_title')), findsNothing);
  });

  testWidgets('two fingers held long enough show the code in two groups and the time left', (tester) async {
    await tester.pumpWidget(overlay());
    final a = await tester.startGesture(const Offset(50, 300), pointer: 1);
    final b = await tester.startGesture(const Offset(200, 300), pointer: 2);
    await tester.pump(const Duration(milliseconds: 900));
    expect(started, 1);
    expect(find.byKey(const ValueKey('probe_pair_title')), findsOneWidget);
    expect(find.text('4821 7305'), findsOneWidget);
    expect(find.textContaining('Valid for '), findsOneWidget);
    await a.up();
    await b.up();
  });

  testWidgets('one finger, or two fingers released too early, do not show it', (tester) async {
    await tester.pumpWidget(overlay());
    final one = await tester.startGesture(const Offset(50, 300), pointer: 1);
    await tester.pump(const Duration(seconds: 2));
    await one.up();
    await tester.pump();
    expect(started, 0);

    final a = await tester.startGesture(const Offset(50, 300), pointer: 2);
    final b = await tester.startGesture(const Offset(200, 300), pointer: 3);
    await tester.pump(const Duration(milliseconds: 300));
    await a.up();
    await tester.pump(const Duration(seconds: 2));
    await b.up();
    await tester.pump();
    expect(started, 0);
    expect(find.byKey(const ValueKey('probe_pair_title')), findsNothing);
  });

  testWidgets('a short tap on the app still reaches the app, and the overlay does not get in the way', (tester) async {
    await tester.pumpWidget(overlay());
    await tester.tap(find.byKey(const ValueKey('app_box')));
    await tester.pump();
    expect(find.text('taps 1'), findsOneWidget);
    expect(started, 0);
  });

  testWidgets('while the card is shown the app under it is not tapped; Close ends the session and gives the app back', (tester) async {
    await tester.pumpWidget(overlay());
    await _holdTwoFingers(tester);
    expect(find.text('4821 7305'), findsOneWidget);
    await tester.tapAt(tester.getCenter(find.byKey(const ValueKey('app_box')))); // where the app's own box is, under the card
    await tester.pump();
    expect(find.text('taps 0'), findsOneWidget);
    expect(find.text('4821 7305'), findsOneWidget);
    expect(stopped, 0);
    await tester.tap(find.byKey(const ValueKey('probe_pair_close')));
    await tester.pump();
    expect(stopped, 1);
    expect(find.byKey(const ValueKey('probe_pair_title')), findsNothing);
    await tester.tap(find.byKey(const ValueKey('app_box')));
    await tester.pump();
    expect(find.text('taps 1'), findsOneWidget);
  });

  testWidgets('holding again, or calling show again, while the card is shown does not start a second session', (tester) async {
    await tester.pumpWidget(overlay());
    await _holdTwoFingers(tester);
    await _holdTwoFingers(tester);
    ProbePairingOverlay.show();
    await tester.pump();
    expect(started, 1);
  });

  testWidgets('after Close, holding two fingers again opens a new session', (tester) async {
    await tester.pumpWidget(overlay());
    await _holdTwoFingers(tester);
    await tester.tap(find.byKey(const ValueKey('probe_pair_close')));
    await tester.pump();
    await _holdTwoFingers(tester);
    expect(started, 2);
    expect(find.text('4821 7305'), findsOneWidget);
  });

  testWidgets('with no agent on the network the card says what to do, and Close still works', (tester) async {
    offer = null;
    await tester.pumpWidget(overlay());
    await _holdTwoFingers(tester);
    expect(find.byKey(const ValueKey('probe_pair_unavailable')), findsOneWidget);
    expect(find.textContaining('PROBE_WIFI=true'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('probe_pair_close')));
    await tester.pump();
    expect(find.byKey(const ValueKey('probe_pair_unavailable')), findsNothing);
  });

  testWidgets('the card counts down and says expired when the session is over', (tester) async {
    offer = _offer(seconds: 2);
    await tester.pumpWidget(overlay());
    await _holdTwoFingers(tester);
    expect(find.text('4821 7305'), findsOneWidget);
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 2300)));
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('expired'), findsOneWidget);
    expect(find.text('4821 7305'), findsNothing);
    expect(find.textContaining('again for a new code'), findsOneWidget);
  });

  testWidgets('ProbePairingOverlay.show shows the card without a gesture, and does nothing without an enabled overlay', (tester) async {
    ProbePairingOverlay.show();
    expect(started, 0);
    await tester.pumpWidget(overlay());
    ProbePairingOverlay.show();
    await tester.pump();
    expect(started, 1);
    expect(find.text('4821 7305'), findsOneWidget);
  });

  testWidgets('removing the overlay while the card is shown ends the session', (tester) async {
    await tester.pumpWidget(overlay());
    await _holdTwoFingers(tester);
    expect(stopped, 0);
    await tester.pumpWidget(const SizedBox());
    expect(stopped, 1);
  });

  testWidgets('a disabled overlay is not reachable through show', (tester) async {
    await tester.pumpWidget(overlay(enabled: false));
    ProbePairingOverlay.show();
    await tester.pump();
    expect(started, 0);
  });
}
