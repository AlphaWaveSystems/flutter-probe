import 'dart:convert';
import 'dart:io';

import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_probe_agent/src/web_guard.dart';
import 'package:flutter_test/flutter_test.dart';

// The two calls that behave differently in a page: the ping handshake (no stdout there) and the screenshot (no temporary directory there).
// The web branches are switched on with the test override of web_guard.dart; the control runs use the phone's behaviour.

class _FakeStdout implements Stdout {
  final lines = <String>[];
  @override
  void writeln([Object? object = '']) => lines.add('$object');
  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

Future<Map<String, dynamic>> _call(String method, Map<String, dynamic> params) async {
  String? raw;
  final ex = ProbeExecutor((s) => raw = s);
  await ex.dispatch(ProbeRequest(jsonrpc: '2.0', id: 1, method: method, params: params));
  return jsonDecode(raw!) as Map<String, dynamic>;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  tearDown(() => debugProbeOnWebOverride = null);

  group('probe.ping on the web', () {
    test('answers the same fields as on a phone, with the same values', () async {
      final phone = (await _call(ProbeMethods.ping, {'client_version': '0.35.0'}))['result'] as Map<String, dynamic>;
      debugProbeOnWebOverride = true;
      final web = (await _call(ProbeMethods.ping, {'client_version': '0.35.0'}))['result'] as Map<String, dynamic>;
      // The one field a page cannot read at run time is the Dart version of the running VM (`Platform.version` throws there); the build's
      // own define still gives it (the real page answers it), so a missing define is the only reason it may be absent.
      const hasDartDefine = bool.hasEnvironment('FLUTTER_DART_VERSION');
      final mayDiffer = hasDartDefine ? <String>{} : {'dart_version'};
      expect(web.keys.toSet(), phone.keys.toSet().difference(mayDiffer));
      for (final key in web.keys) {
        expect(web[key], phone[key], reason: 'field $key');
      }
      expect(web['ok'], isTrue);
      expect(web['capabilities'], isNotEmpty);
    });

    test('writes nothing to stdout on the web, and does on a phone (the control)', () async {
      Future<List<String>> run() async {
        final out = _FakeStdout();
        await IOOverrides.runZoned(() => _call(ProbeMethods.ping, {'client_version': '0.35.0'}), stdout: () => out);
        return out.lines;
      }

      expect(await run(), hasLength(1), reason: 'the phone prints the CLI version');
      debugProbeOnWebOverride = true;
      expect(await run(), isEmpty);
    });
  });

  group('probe.screenshot on the web', () {
    test('is a typed error that names what to use, and writes no file', () async {
      debugProbeOnWebOverride = true;
      final dir = Directory('${Directory.systemTemp.path}/probe_screenshots');
      final before = dir.existsSync() ? dir.listSync().length : 0;
      final answer = await _call(ProbeMethods.screenshot, {'name': 'web_case'});
      expect(answer.containsKey('result'), isFalse);
      final error = answer['error'] as Map<String, dynamic>;
      expect(error['code'], ProbeError.invalidParams, reason: 'the code of an action this platform does not support');
      expect(error['message'], isA<String>());
      expect((error['message'] as String), isNotEmpty);
      expect(dir.existsSync() ? dir.listSync().length : 0, before);
    });
  });
}
