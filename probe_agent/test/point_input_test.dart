import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/device_view.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-169: pointer methods take `unit: "percent"`, a share of the view.

void main() {
  test('the agent reports the point_input capability', () {
    expect(probeAgentCapabilities, contains('point_input'));
  });

  test('percentPoint scales to the size and refuses values outside 0 to 100', () {
    expect(ProbePointerInput.percentPoint(50, 50, const Size(400, 800)), const Offset(200, 400));
    expect(ProbePointerInput.percentPoint(0, 100, const Size(400, 800)), const Offset(0, 800));
    expect(() => ProbePointerInput.percentPoint(101, 50, const Size(400, 800)), throwsA(isA<ProbeError>()));
    expect(() => ProbePointerInput.percentPoint(50, -1, const Size(400, 800)), throwsA(isA<ProbeError>()));
  });

  testWidgets('point reads pixels by default and a percent of the view with unit percent', (tester) async {
    tester.view.physicalSize = const Size(800, 1600);
    tester.view.devicePixelRatio = 2.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(const MaterialApp(home: SizedBox()));
    expect(ProbePointerInput.point({'x': 30, 'y': 40}, 'x', 'y'), const Offset(30, 40));
    expect(ProbePointerInput.point({'x': 25, 'y': 50, 'unit': 'percent'}, 'x', 'y'), const Offset(100, 400));
    expect(ProbePointerInput.point({'x': 30, 'y': 40, 'unit': 'px'}, 'x', 'y'), const Offset(30, 40));
  });
}
