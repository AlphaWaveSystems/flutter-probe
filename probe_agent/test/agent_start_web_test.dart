import 'dart:io';

import 'package:flutter_probe_agent/flutter_probe_agent.dart';
import 'package:flutter_probe_agent/src/web_guard.dart';
import 'package:flutter_test/flutter_test.dart';

// ProbeAgent.start() in a page hands over to the web start (which connects out) and never opens the phone's listener. The agent only starts
// with --dart-define=PROBE_AGENT=true, so run this file that way:
//   flutter test --dart-define=PROBE_AGENT=true test/agent_start_web_test.dart
// Without the define start() returns at once and the tests are skipped. The release half of the rule (a release build never starts in a page,
// allowReleaseBuild or not) is webStartAllowed, tested in web_guard_test.dart and web_start_test.dart; start() reads `dart.vm.product`, a
// compile-time constant a VM test cannot set, so a release build is checked by tool/web_build_check.sh.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const enabled = bool.fromEnvironment('PROBE_AGENT', defaultValue: false);
  const port = 48803;
  tearDown(() async {
    debugProbeOnWebOverride = null;
    await ProbeAgent.stop();
  });

  Future<bool> listening() async {
    try {
      final s = await Socket.connect(InternetAddress.loopbackIPv4, port, timeout: const Duration(milliseconds: 500));
      s.destroy();
      return true;
    } on SocketException {
      return false;
    }
  }

  test('on a phone start() listens on its port (the control)', () async {
    await ProbeAgent.start(port: port);
    expect(await listening(), isTrue);
  }, skip: enabled ? false : 'needs --dart-define=PROBE_AGENT=true');

  test('in a page start() opens no listener, with or without allowReleaseBuild', () async {
    debugProbeOnWebOverride = true;
    await ProbeAgent.start(port: port);
    await ProbeAgent.start(port: port, allowReleaseBuild: true);
    expect(await listening(), isFalse);
  }, skip: enabled ? false : 'needs --dart-define=PROBE_AGENT=true');

  test('the phone release texts in agent.dart are as they were, and a page never reaches them', () {
    final source = File('lib/src/agent.dart').readAsStringSync();
    for (final line in const [
      "'⚠️  ProbeAgent: BLOCKED — running in release mode.'",
      "'    The ProbeAgent opens a WebSocket server on the device.'",
      "'    To allow: ProbeAgent.start(allowReleaseBuild: true)'",
      "'⚠️  ProbeAgent: WARNING — starting in RELEASE mode.'",
      "'    This build has a WebSocket debug server enabled.'",
    ]) {
      expect(source, contains(line));
    }
    // the web branch comes first: it ends in a return before the phone's release checks begin
    final web = source.indexOf('if (probeOnWeb) {');
    final phone = source.indexOf("print('⚠️  ProbeAgent: BLOCKED");
    final handOver = source.indexOf('await startWebAgent(');
    expect(web, greaterThan(0));
    expect(handOver, greaterThan(web));
    expect(handOver, lessThan(phone), reason: 'a page never gets the phone wording');
  });
}
