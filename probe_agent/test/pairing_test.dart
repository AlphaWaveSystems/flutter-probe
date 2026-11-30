import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter_probe_agent/src/pairing.dart';
import 'package:flutter_probe_agent/src/server.dart';
import 'package:flutter_test/flutter_test.dart';

/// A random source that returns the given digits one after another, so a test knows the code.
class _Digits implements Random {
  _Digits(String digits) : _queue = digits.split('').map(int.parse).toList();
  final List<int> _queue;
  @override
  int nextInt(int max) => _queue.removeAt(0);
  @override
  bool nextBool() => false;
  @override
  double nextDouble() => 0;
}

void main() {
  group('ProbePairing', () {
    test('a session has an eight digit code shown in two groups, with leading zeros kept', () {
      final offer = ProbePairing(random: _Digits('00420007')).open();
      expect(offer.code, '00420007');
      expect(offer.display, '0042 0007');
    });

    test('the right code is accepted once, then the session is over', () {
      final p = ProbePairing(random: _Digits('12345678'));
      p.open();
      expect(p.isOpen, isTrue);
      expect(p.check('12345678'), isTrue);
      expect(p.isOpen, isFalse);
      expect(p.check('12345678'), isFalse);
    });

    test('a wrong code leaves the session open until the tries run out; the fifth wrong code ends it', () {
      final p = ProbePairing(random: _Digits('12345678'));
      p.open();
      for (var i = 0; i < 4; i++) {
        expect(p.takeAttempt(), isTrue);
        expect(p.check('00000000'), isFalse);
        expect(p.isOpen, isTrue, reason: 'try ${i + 1}');
      }
      expect(p.takeAttempt(), isTrue);
      expect(p.check('00000000'), isFalse);
      expect(p.isOpen, isFalse);
      expect(p.takeAttempt(), isFalse);
      expect(p.check('12345678'), isFalse, reason: 'the right code after the session ended');
    });

    test('a try beyond the limit is refused before it is read, and ends the session', () {
      final p = ProbePairing(random: _Digits('12345678'));
      p.open();
      for (var i = 0; i < 5; i++) {
        expect(p.takeAttempt(), isTrue);
      }
      expect(p.takeAttempt(), isFalse);
      expect(p.isOpen, isFalse);
    });

    test('with no session nothing is accepted and no try is taken', () {
      final p = ProbePairing();
      expect(p.isOpen, isFalse);
      expect(p.takeAttempt(), isFalse);
      expect(p.check('12345678'), isFalse);
    });

    test('a session expires after its time to live', () {
      var now = DateTime(2026, 1, 1);
      final p = ProbePairing(ttl: const Duration(seconds: 60), now: () => now, random: _Digits('12345678'));
      p.open();
      now = now.add(const Duration(seconds: 59));
      expect(p.isOpen, isTrue);
      now = now.add(const Duration(seconds: 1));
      expect(p.isOpen, isFalse);
      expect(p.check('12345678'), isFalse);
    });

    test('opening again replaces the code: the old one stops working', () {
      final p = ProbePairing(random: _Digits('1111111122222222'));
      p.open();
      final second = p.open();
      expect(second.code, '22222222');
      expect(p.check('11111111'), isFalse);
      expect(p.check('22222222'), isTrue);
    });

    test('a new session starts with all its tries', () {
      final p = ProbePairing(random: _Digits('1111111122222222'));
      p.open();
      for (var i = 0; i < 4; i++) {
        p.takeAttempt();
      }
      p.open();
      for (var i = 0; i < 5; i++) {
        expect(p.takeAttempt(), isTrue, reason: 'try ${i + 1}');
      }
    });

    test('real random codes are eight digits and differ from one session to the next', () {
      final p = ProbePairing();
      final codes = {for (var i = 0; i < 20; i++) p.open().code};
      for (final c in codes) {
        expect(RegExp(r'^[0-9]{8}$').hasMatch(c), isTrue, reason: c);
      }
      expect(codes.length, greaterThan(15));
    });
  });

  group('constantTimeEquals', () {
    test('equal strings, different strings of the same length, different lengths', () {
      expect(constantTimeEquals('12345678', '12345678'), isTrue);
      expect(constantTimeEquals('12345678', '12345679'), isFalse);
      expect(constantTimeEquals('12345678', '02345678'), isFalse);
      expect(constantTimeEquals('12345678', '1234567'), isFalse);
      expect(constantTimeEquals('1234567', '12345678'), isFalse);
      expect(constantTimeEquals('', ''), isTrue);
      expect(constantTimeEquals('', '1'), isFalse);
    });
  });

  group('the pairing route of the server', () {
    late ProbeServer server;
    late HttpClient client;
    var nextPort = 49300;

    Future<ProbeServer> start({bool remote = true, Duration ttl = const Duration(seconds: 60)}) async {
      final s = ProbeServer(port: nextPort, portRange: 5, allowRemoteConnections: remote, pairingTtl: ttl);
      nextPort += 5;
      await s.start();
      return s;
    }

    Uri url(String path) => Uri.parse('http://127.0.0.1:${server.actualPort}$path');

    Future<(int, String)> send(String method, String path, {String? body}) async {
      final req = await client.openUrl(method, url(path));
      if (body != null) {
        req.headers.contentType = ContentType.json;
        req.write(body);
      }
      final resp = await req.close();
      return (resp.statusCode, await resp.transform(utf8.decoder).join());
    }

    Future<(int, String)> pair(String code) => send('POST', '/probe/pair', body: jsonEncode({'code': code}));

    Future<bool> statusSaysPairing() async {
      final (_, body) = await send('GET', '/probe/status');
      return (jsonDecode(body) as Map)['pairing'] == true;
    }

    setUp(() => client = HttpClient());
    tearDown(() async {
      client.close(force: true);
      await server.stop();
    });

    test('a localhost-only agent has no pairing: no code is offered', () async {
      server = await start(remote: false);
      expect(server.startPairing(), isNull);
      final (status, _) = await pair('12345678');
      expect(status, 401);
    });

    test('the right code returns the token, and only then; the status shows pairing only while the code is open', () async {
      server = await start();
      expect(await statusSaysPairing(), isFalse);
      final offer = server.startPairing()!;
      expect(offer.code, matches(RegExp(r'^[0-9]{8}$')));
      expect(await statusSaysPairing(), isTrue);
      final (status, body) = await pair(offer.code);
      expect(status, 200);
      expect((jsonDecode(body) as Map)['token'], server.tokenForTest);
      expect(await statusSaysPairing(), isFalse);
    });

    test('a wrong code, or no session, answers 401 with an empty body, exactly like a request with no token', () async {
      server = await start();
      final (noToken, noTokenBody) = await send('GET', '/probe/rpc');
      final (noSession, noSessionBody) = await pair('12345678');
      expect(noSession, noToken);
      expect(noSessionBody, noTokenBody);
      server.startPairing();
      final (wrong, wrongBody) = await pair('00000000');
      expect(wrong, 401);
      expect(wrongBody, isEmpty);
      expect(wrongBody, noTokenBody);
    });

    test('a code works once: the second try with it is refused', () async {
      server = await start();
      final offer = server.startPairing()!;
      expect((await pair(offer.code)).$1, 200);
      expect((await pair(offer.code)).$1, 401);
    });

    test('five wrong codes end the session: the right one is refused after them', () async {
      server = await start();
      final offer = server.startPairing()!;
      final wrong = offer.code == '00000000' ? '11111111' : '00000000';
      for (var i = 0; i < 5; i++) {
        expect((await pair(wrong)).$1, 401);
      }
      expect((await pair(offer.code)).$1, 401);
      expect(await statusSaysPairing(), isFalse);
    });

    test('four wrong codes leave the right one working', () async {
      server = await start();
      final offer = server.startPairing()!;
      final wrong = offer.code == '00000000' ? '11111111' : '00000000';
      for (var i = 0; i < 4; i++) {
        await pair(wrong);
      }
      expect((await pair(offer.code)).$1, 200);
    });

    test('a request that cannot be read counts as a try like a wrong code', () async {
      server = await start();
      final offer = server.startPairing()!;
      for (var i = 0; i < 3; i++) {
        expect((await send('POST', '/probe/pair', body: 'not json')).$1, 401);
      }
      expect((await send('POST', '/probe/pair', body: jsonEncode({'code': 12345678}))).$1, 401);
      expect((await send('POST', '/probe/pair', body: jsonEncode(['x']))).$1, 401);
      expect((await pair(offer.code)).$1, 401, reason: 'five tries were used up by requests that were not codes');
    });

    test('a body over the limit is refused and counts as a try', () async {
      server = await start();
      final offer = server.startPairing()!;
      final (status, _) = await send('POST', '/probe/pair', body: jsonEncode({'code': offer.code, 'pad': 'x' * 5000}));
      expect(status, 401);
      for (var i = 0; i < 3; i++) {
        await pair('00000000');
      }
      expect((await pair(offer.code)).$1, 200, reason: 'only one try was used by the oversize body and three by the wrong codes');
    });

    test('other methods and paths never take a try', () async {
      server = await start();
      final offer = server.startPairing()!;
      for (var i = 0; i < 8; i++) {
        await send('GET', '/probe/pair');
        await send('PUT', '/probe/pair', body: jsonEncode({'code': '00000000'}));
        await send('POST', '/probe/pairs', body: jsonEncode({'code': '00000000'}));
      }
      expect((await pair(offer.code)).$1, 200);
    });

    test('a session ends at its time to live', () async {
      server = await start(ttl: const Duration(milliseconds: 300));
      final offer = server.startPairing()!;
      await Future<void>.delayed(const Duration(milliseconds: 450));
      expect(await statusSaysPairing(), isFalse);
      expect((await pair(offer.code)).$1, 401);
    });

    test('stopPairing ends the session, and a new session has a new code', () async {
      server = await start();
      final first = server.startPairing()!;
      server.stopPairing();
      expect((await pair(first.code)).$1, 401);
      final second = server.startPairing()!;
      expect((await pair(first.code == second.code ? '99999999' : first.code)).$1, 401);
      expect((await pair(second.code)).$1, 200);
    });

    test('the pairing code is never printed to the console (the token line at start is the existing behaviour)', () async {
      final lines = <String>[];
      await runZoned(() async {
        server = await start();
        final offer = server.startPairing()!;
        await pair(offer.code);
        expect(lines.where((l) => l.contains(offer.code)), isEmpty);
      }, zoneSpecification: ZoneSpecification(print: (self, parent, zone, line) => lines.add(line)));
    });
  });
}
