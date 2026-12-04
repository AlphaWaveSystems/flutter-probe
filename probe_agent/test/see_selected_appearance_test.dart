import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-175: `see X is selected` (tabs, navigation destinations, chips, list tiles) and `see appearance dark|light` (the platform brightness).
void main() {
  late List<String> sent;
  late ProbeExecutor executor;

  setUp(() {
    sent = [];
    executor = ProbeExecutor((msg) => sent.add(msg));
  });

  var nextId = 1;

  Future<Map<String, dynamic>> seeParams(Map<String, dynamic> params) async {
    await executor.dispatch(ProbeRequest(
      jsonrpc: '2.0',
      id: nextId++,
      method: ProbeMethods.see,
      params: params,
    ));
    return jsonDecode(sent.last) as Map<String, dynamic>;
  }

  Future<Map<String, dynamic>> see(String id, {bool negated = false}) =>
      seeParams({
        'selector': {'kind': 'id', 'text': id},
        'negated': negated,
        'check': 'selected',
      });

  Future<Map<String, dynamic>> seeText(String text, {bool negated = false}) =>
      seeParams({
        'selector': {'kind': 'text', 'text': text},
        'negated': negated,
        'check': 'selected',
      });

  Future<Map<String, dynamic>> appearance(String mode,
          {bool negated = false}) =>
      seeParams({
        'selector': {'kind': 'text', 'text': ''},
        'negated': negated,
        'check': 'appearance',
        'check_val': mode,
      });

  bool failed(Map<String, dynamic> a) => a.containsKey('error');
  String errorOf(Map<String, dynamic> a) =>
      (a['error'] as Map<String, dynamic>)['message'] as String;

  Widget app(Widget body, {Widget? bottom}) => MaterialApp(
        home: Scaffold(body: body, bottomNavigationBar: bottom),
      );

  testWidgets('chips: a selected chip is selected, an unselected one is not',
      (tester) async {
    await tester.pumpWidget(app(Column(children: [
      ChoiceChip(
          key: const ValueKey('on'),
          label: const Text('On'),
          selected: true,
          onSelected: (_) {}),
      FilterChip(
          key: const ValueKey('off'),
          label: const Text('Off'),
          selected: false,
          onSelected: (_) {}),
      InputChip(
          key: const ValueKey('input'),
          label: const Text('Input'),
          selected: true,
          onSelected: (_) {}),
    ])));
    expect(failed(await see('#on')), isFalse);
    expect(errorOf(await see('#off')), '"#off" is not selected');
    expect(failed(await see('#input')), isFalse);
    expect(failed(await see('#off', negated: true)), isFalse);
    expect(errorOf(await see('#on', negated: true)),
        contains('Expected NOT to see'));
    // A text selector finds the label inside the chip, and the chip decides.
    expect(failed(await seeText('On')), isFalse);
    expect(failed(await seeText('Off')), isTrue);
  });

  testWidgets('a TabBar: the current tab is selected, the other is not',
      (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: DefaultTabController(
        length: 2,
        child: Scaffold(
          appBar: AppBar(
              bottom: const TabBar(tabs: [
            Tab(key: ValueKey('t1'), text: 'First'),
            Tab(key: ValueKey('t2'), text: 'Second'),
          ])),
          body: const TabBarView(children: [Text('a'), Text('b')]),
        ),
      ),
    ));
    final r1 = await see('#t1');
    expect(failed(r1), isFalse, reason: '$r1');
    expect(failed(await see('#t2')), isTrue);
    expect(failed(await seeText('First')), isFalse);
    expect(failed(await seeText('Second')), isTrue);
    await tester.tap(find.text('Second'));
    await tester.pumpAndSettle();
    expect(failed(await seeText('Second')), isFalse);
    expect(failed(await seeText('First')), isTrue);
  });

  testWidgets('a NavigationBar: the current destination is selected',
      (tester) async {
    await tester.pumpWidget(app(const SizedBox(),
        bottom: NavigationBar(selectedIndex: 1, destinations: const [
          NavigationDestination(
              icon: Icon(Icons.home), label: 'Home', key: ValueKey('d0')),
          NavigationDestination(
              icon: Icon(Icons.search), label: 'Search', key: ValueKey('d1')),
        ])));
    final r = await seeText('Search');
    expect(failed(r), isFalse, reason: '$r');
    expect(failed(await seeText('Home')), isTrue);
  });

  testWidgets('a BottomNavigationBar: the current item is selected',
      (tester) async {
    await tester.pumpWidget(app(const SizedBox(),
        bottom: BottomNavigationBar(currentIndex: 0, items: const [
          BottomNavigationBarItem(icon: Icon(Icons.home), label: 'Home'),
          BottomNavigationBarItem(icon: Icon(Icons.search), label: 'Search'),
        ])));
    expect(failed(await seeText('Home')), isFalse);
    expect(failed(await seeText('Search')), isTrue);
  });

  testWidgets('a ListTile reads its selected flag', (tester) async {
    await tester.pumpWidget(app(Column(children: const [
      ListTile(key: ValueKey('a'), title: Text('A'), selected: true),
      ListTile(key: ValueKey('b'), title: Text('B')),
    ])));
    expect(failed(await see('#a')), isFalse);
    expect(errorOf(await see('#b')), '"#b" is not selected');
  });

  testWidgets('a control with no selected state is refused, also negated',
      (tester) async {
    await tester.pumpWidget(app(const Text('plain', key: ValueKey('p'))));
    expect(errorOf(await see('#p')), contains('is not a selectable control'));
    expect(failed(await see('#p', negated: true)), isFalse);
  });

  group('see appearance', () {
    testWidgets('light and dark follow the platform brightness',
        (tester) async {
      await tester.pumpWidget(const MaterialApp(home: SizedBox()));
      tester.platformDispatcher.platformBrightnessTestValue = Brightness.light;
      expect(failed(await appearance('light')), isFalse);
      expect(errorOf(await appearance('dark')),
          'Expected appearance dark but the device is in light mode');
      expect(failed(await appearance('dark', negated: true)), isFalse);
      expect(errorOf(await appearance('light', negated: true)),
          'Expected NOT to see appearance light but the device is in light mode');

      tester.platformDispatcher.platformBrightnessTestValue = Brightness.dark;
      expect(failed(await appearance('dark')), isFalse);
      expect(failed(await appearance('light')), isTrue);
      addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
    });

    testWidgets('an app that forces its own theme still reports the device',
        (tester) async {
      await tester.pumpWidget(MaterialApp(
          theme: ThemeData.dark(),
          themeMode: ThemeMode.dark,
          home: const SizedBox()));
      tester.platformDispatcher.platformBrightnessTestValue = Brightness.light;
      addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
      expect(failed(await appearance('light')), isFalse);
    });

    testWidgets('a value other than dark or light is refused', (tester) async {
      await tester.pumpWidget(const MaterialApp(home: SizedBox()));
      expect(errorOf(await appearance('auto')), contains('dark or light'));
    });
  });

  test(
      'the agent reports the see_selected capability, so the CLI sends the checks to it',
      () {
    expect(probeAgentCapabilities, contains('see_selected'));
  });
}
