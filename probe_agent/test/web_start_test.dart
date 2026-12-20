import 'dart:async';
import 'dart:convert';

import 'package:flutter_probe_agent/flutter_probe_agent.dart' show ProbeAgent;
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_probe_agent/src/web_channel.dart';
import 'package:flutter_probe_agent/src/web_start.dart';
import 'package:flutter_test/flutter_test.dart';

// What the web start does with the rules of web_guard.dart: it opens one connection to a loopback target, or says one line and opens
// nothing, and never retries. The connection is a fake here, which is how a test sees that no connection was made.

const _token = 'tok3n-0123456789abcdef';

String _fragment(String ws, {String? token = _token}) =>
    'probe_ws=${Uri.encodeQueryComponent(ws)}${token == null ? '' : '&probe_token=${Uri.encodeQueryComponent(token)}'}';

class _FakeChannel implements ProbeWebChannel {
  final sent = <String>[];
  var closed = false;
  @override
  void send(String message) => sent.add(message);
  @override
  void close() => closed = true;
}

class _Harness {
  final lines = <String>[];
  final opened = <String>[];
  var fragmentDrops = 0;
  late void Function(String) onMessage;
  late void Function() onClose;
  final channel = _FakeChannel();
  Object? openError;

  WebChannelOpener get opener => (url, onMessage, onClose) {
        opened.add(url);
        if (openError != null) throw openError!;
        this.onMessage = onMessage;
        this.onClose = onClose;
        return channel;
      };

  Future<ProbeWebSession?> start({
    String? fragment,
    bool defined = true,
    bool release = false,
    bool allowRelease = false,
  }) =>
      startWebAgent(
        defined: defined,
        release: release,
        allowRelease: allowRelease,
        pageFragment: fragment,
        openChannel: opener,
        dropFragment: () => fragmentDrops++,
        log: lines.add,
      );
}

Future<void> _later() => Future<void>.delayed(const Duration(milliseconds: 50));

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  tearDown(stopWebAgent);

  group('refused starts open nothing', () {
    test('without the define: no connection, no line, and the address is left alone, because no server or token code is meant to run in such a build', () async {
      final h = _Harness();
      expect(await h.start(fragment: _fragment('ws://127.0.0.1:5000/p'), defined: false), isNull);
      await _later();
      expect(h.opened, isEmpty);
      expect(h.lines, isEmpty);
      expect(h.fragmentDrops, 0);
    });

    test('a release build, even with allowReleaseBuild: the fragment is dropped first, no connection, one line that says release is refused', () async {
      final h = _Harness();
      expect(await h.start(fragment: _fragment('ws://127.0.0.1:5000/p'), release: true, allowRelease: true), isNull);
      await _later();
      expect(h.fragmentDrops, 1, reason: 'the token must not stay in the address bar on the allowReleaseBuild path');
      expect(h.opened, isEmpty);
      expect(h.lines, [webRefusalLine(webReleaseRefusal)]);
      expect(h.lines.single, isNot(contains(_token)));
      expect(h.lines.single, isNot(contains('WebSocket server')));
      expect(h.lines.single, isNot(contains('allowReleaseBuild')));
    });

    test('the refusal line of a release build is the web wording, not the phone wording', () {
      expect(webReleaseRefusal, 'release builds are refused on the web');
      expect(webRefusalLine(webReleaseRefusal), 'ProbeAgent(web): not started: release builds are refused on the web');
    });

    final targets = {
      'a name': 'ws://localhost:5000/p',
      'another host': 'ws://example.test:5000/p',
      'a LAN address': 'ws://192.168.1.5:5000/p',
      'wss': 'wss://127.0.0.1:5000/p',
      'no port': 'ws://127.0.0.1/p',
    };
    targets.forEach((why, ws) {
      test('a rejected target ($why): no socket, one line without the token, no retry', () async {
        final h = _Harness();
        expect(await h.start(fragment: _fragment(ws)), isNull);
        await _later();
        await _later();
        expect(h.opened, isEmpty, reason: 'the opener is never called, now or later');
        expect(h.lines, hasLength(1));
        expect(h.lines.single, startsWith('ProbeAgent(web): not started: '));
        expect(h.lines.single, isNot(contains(_token)));
        expect(h.lines.single, isNot(contains(Uri.encodeQueryComponent(ws))));
        expect(h.fragmentDrops, 1, reason: 'the token must not stay in the address bar');
      });
    });

    test('a missing token: no socket, one line, no retry', () async {
      final h = _Harness();
      expect(await h.start(fragment: _fragment('ws://127.0.0.1:5000/p', token: null)), isNull);
      await _later();
      expect(h.opened, isEmpty);
      expect(h.lines, hasLength(1));
      expect(h.fragmentDrops, 1);
    });

    test('no target in the address: no socket, one line', () async {
      final h = _Harness();
      expect(await h.start(fragment: ''), isNull);
      await _later();
      expect(h.opened, isEmpty);
      expect(h.lines, hasLength(1));
    });
  });

  group('a valid target', () {
    test('opens exactly one connection to the loopback address with the token, and drops the fragment', () async {
      final h = _Harness();
      final executor = await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web'));
      expect(executor, isNotNull);
      expect(h.opened, ['ws://127.0.0.1:5000/probe-web?token=$_token']);
      expect(h.fragmentDrops, 1);
      expect(h.lines.join('\n'), isNot(contains(_token)));
    });

    test('a request that arrives is answered over the same connection', () async {
      final h = _Harness();
      await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web'));
      h.onMessage(jsonEncode({'jsonrpc': '2.0', 'id': 7, 'method': ProbeMethods.ping, 'params': <String, dynamic>{}}));
      for (var i = 0; i < 50 && h.channel.sent.isEmpty; i++) {
        await _later();
      }
      final answer = jsonDecode(h.channel.sent.single) as Map<String, dynamic>;
      expect(answer['id'], 7);
      expect((answer['result'] as Map)['ok'], isTrue);
    });

    test('text that is not a request is ignored', () async {
      final h = _Harness();
      await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web'));
      h.onMessage('not json');
      await _later();
      expect(h.channel.sent, isEmpty);
    });

    test('a closed connection is said once and never reopened', () async {
      final h = _Harness();
      await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web'));
      h.onClose();
      await _later();
      await _later();
      expect(h.opened, hasLength(1), reason: 'no reconnect in P2');
      expect(h.lines.where((l) => l.contains('closed')), hasLength(1));
    });

    test('a second start is a no-op: one line, no second connection, and isRunning says so', () async {
      final h = _Harness();
      expect(ProbeAgent.isRunning, isFalse);
      final first = await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web'));
      expect(first, isNotNull);
      expect(webAgentRunning, isTrue);
      expect(ProbeAgent.isRunning, isTrue);
      h.lines.clear();
      expect(await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web')), isNull);
      await _later();
      expect(h.opened, hasLength(1), reason: 'no second connection');
      expect(h.lines, hasLength(1));
      expect(h.lines.single, contains('already started'));
      expect(ProbeAgent.isRunning, isTrue);
    });

    test('isRunning follows the connection: closed by the CLI, or stopped', () async {
      final h = _Harness();
      await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web'));
      h.onClose();
      expect(webAgentRunning, isFalse);
      expect(ProbeAgent.isRunning, isFalse);

      final h2 = _Harness();
      await h2.start(fragment: _fragment('ws://127.0.0.1:5001/probe-web'));
      expect(ProbeAgent.isRunning, isTrue);
      await ProbeAgent.stop();
      expect(h2.channel.closed, isTrue);
      expect(ProbeAgent.isRunning, isFalse);
    });

    test('the executor masks the token in an unexpected error it sends', () async {
      final h = _Harness();
      final session = await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web'));
      final mask = session!.executor.errorMask!;
      expect(mask('failed at ws://127.0.0.1:5000/probe-web?token=$_token'), isNot(contains(_token)));
      expect(mask('plain text'), 'plain text');
    });

    test('an opener that fails: one line, the token masked, no retry', () async {
      final h = _Harness()..openError = StateError('cannot reach ws://127.0.0.1:5000/probe-web?token=$_token');
      expect(await h.start(fragment: _fragment('ws://127.0.0.1:5000/probe-web')), isNull);
      await _later();
      expect(h.opened, hasLength(1));
      final failure = h.lines.where((l) => l.contains('failed'));
      expect(failure, hasLength(1));
      expect(failure.single, isNot(contains(_token)));
      expect(failure.single, contains('***'));
    });
  });
}
