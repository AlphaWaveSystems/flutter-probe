import 'package:flutter_probe_agent/src/web_guard.dart';
import 'package:flutter_test/flutter_test.dart';

// The rules a web build of the agent keeps (step P2 of docs/proposals/flutter-web-support.md): when it may start, where it may connect,
// and how a page names its target. Plain Dart: these run on the VM.

void main() {
  group('webStartAllowed', () {
    test('needs the PROBE_AGENT define', () {
      expect(webStartAllowed(defined: false, release: false, allowRelease: false), isFalse);
      expect(webStartAllowed(defined: false, release: false, allowRelease: true), isFalse);
    });

    test('a debug or profile build with the define may start', () {
      expect(webStartAllowed(defined: true, release: false, allowRelease: false), isTrue);
      expect(webStartAllowed(defined: true, release: false, allowRelease: true), isTrue);
    });

    test('a release build never starts, and allowReleaseBuild does not open it on the web', () {
      expect(webStartAllowed(defined: true, release: true, allowRelease: false), isFalse);
      expect(webStartAllowed(defined: true, release: true, allowRelease: true), isFalse);
    });
  });

  group('isLoopbackTarget', () {
    const accepted = [
      'ws://127.0.0.1:5000/probe-web',
      'ws://127.0.0.1:1/',
      'ws://127.0.0.1:65535/a/b',
      'ws://[::1]:5000/probe-web',
    ];
    for (final url in accepted) {
      test('accepts $url', () => expect(isLoopbackTarget(Uri.parse(url)), isTrue));
    }

    const refused = {
      'ws://localhost:5000/p': 'a name can be resolved elsewhere',
      'ws://127.0.0.1/p': 'no port written out',
      'ws://127.0.0.1:0/p': 'port 0',
      'wss://127.0.0.1:5000/p': 'wss is not ws',
      'http://127.0.0.1:5000/p': 'not a WebSocket scheme',
      'ws://127.0.0.1.example.test:5000/p': 'a longer name that starts like the literal',
      'ws://127.0.0.1.:5000/p': 'trailing dot',
      'ws://0.0.0.0:5000/p': 'not the loopback literal',
      'ws://127.0.0.2:5000/p': 'another loopback address',
      'ws://[::ffff:127.0.0.1]:5000/p': 'a mapped address',
      'ws://example.test:5000/p': 'another host',
      'ws://192.168.1.5:5000/p': 'a LAN address',
      'ws://127.0.0.1@example.test:5000/p': 'the literal is the user name, the host is another',
      'ws://user@127.0.0.1:5000/p': 'a user name',
      'ws://127.0.0.1:5000/p?token=x': 'a query of its own',
      'ws://127.0.0.1:5000/p#frag': 'a fragment',
      '/probe-web': 'relative',
      '': 'empty',
    };
    refused.forEach((url, why) {
      test('refuses $url ($why)', () => expect(isLoopbackTarget(Uri.parse(url)), isFalse));
    });
  });

  group('readWebTarget', () {
    String fragment(String ws, String? token) =>
        'probe_ws=${Uri.encodeQueryComponent(ws)}${token == null ? '' : '&probe_token=${Uri.encodeQueryComponent(token)}'}';

    test('reads the target and puts the token in its query', () {
      final r = readWebTarget(fragment('ws://127.0.0.1:5000/probe-web', 'abc123'));
      expect(r.problem, isNull);
      expect(r.target!.url.toString(), 'ws://127.0.0.1:5000/probe-web?token=abc123');
      expect(r.target!.token, 'abc123');
    });

    test('reads an IPv6 literal', () {
      final r = readWebTarget(fragment('ws://[::1]:5000/probe-web', 'abc123'));
      expect(r.target!.url.host, '::1');
    });

    test('a token with reserved characters survives the round trip', () {
      final r = readWebTarget(fragment('ws://127.0.0.1:5000/p', 'a b&c=d/e'));
      expect(r.target!.token, 'a b&c=d/e');
      expect(r.target!.url.queryParameters['token'], 'a b&c=d/e');
    });

    test('no fragment, or no probe_ws: no target', () {
      expect(readWebTarget('').problem, WebTargetProblem.noTarget);
      expect(readWebTarget('probe_token=abc').problem, WebTargetProblem.noTarget);
      expect(readWebTarget('probe_ws=').problem, WebTargetProblem.noTarget);
      expect(readWebTarget('probe_ws=%ZZ&probe_token=abc').problem, WebTargetProblem.noTarget);
    });

    test('a target that is not loopback is refused, with or without a token', () {
      expect(readWebTarget(fragment('ws://example.test:5000/p', 'abc')).problem, WebTargetProblem.notLoopback);
      expect(readWebTarget(fragment('ws://localhost:5000/p', 'abc')).problem, WebTargetProblem.notLoopback);
      expect(readWebTarget(fragment('ws://example.test:5000/p', null)).problem, WebTargetProblem.notLoopback);
    });

    test('a loopback target without a token is refused', () {
      expect(readWebTarget(fragment('ws://127.0.0.1:5000/p', null)).problem, WebTargetProblem.noToken);
      expect(readWebTarget('probe_ws=ws%3A%2F%2F127.0.0.1%3A5000%2Fp&probe_token=').problem, WebTargetProblem.noToken);
    });

    test('the fixed texts of a refusal hold neither an address nor a token', () {
      for (final p in WebTargetProblem.values) {
        expect(p.message, isNot(contains('127.0.0.1:')));
        expect(p.message, isNot(contains('abc')));
      }
    });
  });
}
