import 'package:flutter_probe_agent/src/advertiser.dart';
import 'package:flutter_probe_agent/src/server.dart';
import 'package:flutter_test/flutter_test.dart';

class _FakeAdvertiser extends ProbeAdvertiser {
  _FakeAdvertiser();
  final calls = <String>[];
  int? port;
  String? name;
  @override
  Future<void> start({required String name, required int port, required String agentVersion}) async {
    calls.add('start');
    this.port = port;
    this.name = name;
  }

  @override
  Future<void> stop() async => calls.add('stop');
}

void main() {
  // FP-15: advertising is an optional hook — the core agent has no mDNS (and no
  // native plugin) of its own.
  test('a supplied advertiser is started in WiFi mode with the real bound port and stopped on stop()', () async {
    final adv = _FakeAdvertiser();
    final server = ProbeServer(port: 49100, portRange: 5, allowRemoteConnections: true, advertiser: adv);
    await server.start();
    expect(adv.calls, ['start']);
    expect(adv.port, server.actualPort);
    await server.stop();
    expect(adv.calls, ['start', 'stop']);
  });

  test('localhost-only agents never advertise', () async {
    final adv = _FakeAdvertiser();
    final server = ProbeServer(port: 49110, portRange: 5, advertiser: adv);
    await server.start();
    expect(adv.calls, isEmpty);
    await server.stop();
  });

  test('WiFi mode without an advertiser still starts (no mDNS, no crash)', () async {
    final server = ProbeServer(port: 49120, portRange: 5, allowRemoteConnections: true);
    await server.start();
    expect(server.actualPort, greaterThanOrEqualTo(49120));
    await server.stop();
  });

  group('advertisedName', () {
    String name(String host, {bool ios = false, bool android = false}) =>
        advertisedName(hostname: host, isIOS: ios, isAndroid: android);

    test('keeps a hostname that names the device', () {
      expect(name("Patrick's iPhone", ios: true), "Patrick's iPhone");
      expect(name('pixel-8', android: true), 'pixel-8');
    });

    test('replaces localhost, in any case or with a domain, by the platform', () {
      expect(name('localhost', ios: true), 'iOS device');
      expect(name('LocalHost', ios: true), 'iOS device');
      expect(name('localhost.localdomain', android: true), 'Android device');
      expect(name('localhost', android: true), 'Android device');
    });

    test('replaces an empty or blank hostname by the platform', () {
      expect(name('', ios: true), 'iOS device');
      expect(name('   ', android: true), 'Android device');
    });

    test('falls back to a generic name on another platform', () {
      expect(name('localhost'), 'flutter-probe-agent');
      expect(name(''), 'flutter-probe-agent');
    });

    test('a hostname that only starts with local is kept', () {
      expect(name('localhostel', ios: true), 'localhostel');
    });
  });

  test('the started advertiser gets a name, never an empty one', () async {
    final adv = _FakeAdvertiser();
    final server = ProbeServer(port: 49130, portRange: 5, allowRemoteConnections: true, advertiser: adv);
    await server.start();
    expect(adv.name, isNotNull);
    expect(adv.name!.trim(), isNotEmpty);
    await server.stop();
  });
}
