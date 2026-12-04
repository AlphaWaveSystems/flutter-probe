import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';

// FP-248: `rotate`, `shake` and `toggle` were `break` in the agent's device action switch and answered ok, so a step that
// turned, shook or toggled nothing passed. They are now errors that name the action and the platform.

Future<Map<String, dynamic>> _deviceAction(WidgetTester tester, String action, [String value = '']) async {
  String? raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex
      .dispatch(ProbeRequest(
          jsonrpc: '2.0', id: 1, method: ProbeMethods.deviceAction, params: {'action': action, 'value': value}))
      .whenComplete(() => done = true);
  for (var i = 0; i < 100 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 50));
  }
  await call;
  return jsonDecode(raw!) as Map<String, dynamic>;
}

void main() {
  for (final platform in [TargetPlatform.android, TargetPlatform.iOS]) {
    for (final action in ['rotate', 'shake', 'toggle']) {
      testWidgets('$action on ${platform.name} is an error, never an ok', (tester) async {
        debugDefaultTargetPlatformOverride = platform;
        await tester.pumpWidget(const MaterialApp(home: Scaffold(body: Text('Home'))));
        final Map<String, dynamic> res;
        try {
          res = await _deviceAction(tester, action, action == 'rotate' ? 'landscape' : '');
        } finally {
          debugDefaultTargetPlatformOverride = null; // the binding checks it is unset before the test ends
        }
        expect(res['result'], isNull, reason: 'a step that did nothing must not report ok');
        final err = res['error'] as Map<String, dynamic>;
        expect(err['code'], ProbeError.invalidParams);
        expect(err['message'], contains('$action is not supported on ${platform.name}'));
      });
    }
  }

  test('the message says who performs the action instead', () {
    expect(ProbeExecutor.unsupportedDeviceActionMessage('rotate', 'android'), contains('adb on Android'));
    expect(ProbeExecutor.unsupportedDeviceActionMessage('shake', 'iOS'), contains('emulator sensor'));
    expect(ProbeExecutor.unsupportedDeviceActionMessage('toggle', 'android'), contains('a toggle is a tap'));
  });

  testWidgets('an action the agent still performs stays ok (go_back guard against over-blocking)', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: Scaffold(body: Text('Home'))));
    final res = await _deviceAction(tester, 'press_enter');
    expect(res['error'], isNull);
  });
}
