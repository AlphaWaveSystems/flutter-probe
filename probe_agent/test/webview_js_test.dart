import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/src/agent_version.dart';
import 'package:flutter_probe_agent/src/executor.dart';
import 'package:flutter_probe_agent/src/protocol.dart';
import 'package:flutter_probe_agent/src/webview_js.dart';
import 'package:flutter_test/flutter_test.dart';

import 'webview_js_variants.dart' as variant;

// probe.webview, the agent side of the iOS WebView support. The agent finds the WebViewWidget on screen by the name of its class, reads the controller at
// `widget.platform.params.controller` and runs one of three fixed templates on it. These tests use a fake widget with that shape and a fake controller that
// records the scripts it is given; no page is loaded, so what the page would answer is what the test says it answers. A real page is exercised on a simulator
// (docs/compat/MATRIX.md, "WebView content").

class _Params {
  _Params(this.controller);
  final Object? controller;
}

class _Platform {
  _Platform(this.params);
  final _Params params;
}

/// Has the shape of webview_flutter's `WebViewWidget`: its class name and `platform.params.controller`.
class WebViewWidget extends StatelessWidget {
  const WebViewWidget({super.key, required this.platform});
  final _Platform platform;

  @override
  Widget build(BuildContext context) => const SizedBox(width: 120, height: 80);
}

/// A controller that records the scripts it runs and answers from [answers] (a value is returned, an Exception is thrown), the last answer repeating.
class _Controller {
  _Controller(this.answers);
  final List<Object?> answers;
  final List<String> scripts = [];

  Future<Object?> runJavaScriptReturningResult(String script) async {
    scripts.add(script);
    final a = answers.length > 1 ? answers.removeAt(0) : answers.first;
    if (a is _Throws) throw a.thrown;
    if (a is Exception) throw a;
    return a;
  }
}

class _NoRunner {}

_Platform _on(Object? controller) => _Platform(_Params(controller));

Future<Map<String, dynamic>> _rpc(WidgetTester tester, Map<String, dynamic> params) async {
  late String raw;
  final ex = ProbeExecutor((s) => raw = s);
  var done = false;
  final call = ex.dispatch(ProbeRequest(jsonrpc: '2.0', id: 1, method: ProbeMethods.webview, params: params)).whenComplete(() => done = true);
  for (var i = 0; i < 100 && !done; i++) {
    await tester.pump(const Duration(milliseconds: 20));
  }
  await call;
  return jsonDecode(raw) as Map<String, dynamic>;
}

Future<void> _show(WidgetTester tester, List<Widget> views) =>
    tester.pumpWidget(MaterialApp(home: Scaffold(body: Column(children: views))));

Map<String, dynamic> _find({String kind = 'text', String query = 'Pay', int maxText = 80, String mode = 'find'}) =>
    {'op': 'call', 'fn': 'find', 'args': {'kind': kind, 'query': query, 'maxText': maxText, 'mode': mode}};

const _found = '{"count":1,"visible":true,"x":10,"y":20,"w":30,"h":40,"vw":402,"vh":592,"text":"Pay"}';

Map<String, dynamic> _error(Map<String, dynamic> res) => (res['error'] as Map).cast<String, dynamic>();
Map<String, dynamic> _value(Map<String, dynamic> res) {
  expect(res['error'], isNull, reason: '${res['error']}');
  return ((res['result'] as Map)['value'] as Map).cast<String, dynamic>();
}

void main() {
  test('the method and the capability are named', () {
    expect(ProbeMethods.webview, 'probe.webview');
    expect(probeAgentCapabilities, contains('webview_js'));
  });

  group('pages', () {
    testWidgets('lists the WebViews on screen with their title and address, in tree order', (tester) async {
      final a = _Controller(['{"title":"Checkout","url":"https://example.test/pay"}']);
      final b = _Controller(['"{\\"title\\":\\"Help\\",\\"url\\":\\"https://example.test/help\\"}"']); // quoted once more, as another platform answers
      await _show(tester, [WebViewWidget(platform: _on(a)), WebViewWidget(platform: _on(b))]);
      final res = await _rpc(tester, {'op': 'pages'});
      final pages = ((res['result'] as Map)['pages'] as List).cast<Map>();
      expect(pages.map((p) => [p['index'], p['title'], p['url']]).toList(), [
        [0, 'Checkout', 'https://example.test/pay'],
        [1, 'Help', 'https://example.test/help'],
      ]);
      expect(a.scripts, hasLength(1));
      expect(a.scripts.single, contains('document.title'));
    });

    testWidgets('a WebView that is not shown is not listed', (tester) async {
      final hidden = _Controller(['{"title":"Hidden","url":"x"}']);
      final shown = _Controller(['{"title":"Shown","url":"y"}']);
      await _show(tester, [Offstage(child: WebViewWidget(platform: _on(hidden))), WebViewWidget(platform: _on(shown))]);
      final res = await _rpc(tester, {'op': 'pages'});
      expect(((res['result'] as Map)['pages'] as List).map((p) => (p as Map)['title']), ['Shown']);
      expect(hidden.scripts, isEmpty);
    });

    testWidgets('no WebView on screen is an empty list; an op that is neither pages nor call is refused', (tester) async {
      await _show(tester, [const Text('no web here')]);
      expect(((await _rpc(tester, {'op': 'pages'}))['result'] as Map)['pages'], isEmpty);
      expect(_error(await _rpc(tester, {'op': 'eval'}))['code'], ProbeError.invalidParams);
      expect(_error(await _rpc(tester, {}))['code'], ProbeError.invalidParams);
    });
  });

  group('call', () {
    testWidgets('a lookup runs the find template with the arguments as JSON and answers what the page answered', (tester) async {
      final c = _Controller([_found]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      final v = _value(await _rpc(tester, _find(query: 'Pay', maxText: 80, mode: 'focus')));
      expect(v['visible'], true);
      expect(v['x'], 10);
      expect(c.scripts, hasLength(1));
      expect(c.scripts.single, 'JSON.stringify((${webViewFindTemplate}).apply(null, ["text","Pay",80,"focus"]))');
    });

    testWidgets('click and insert run their own templates', (tester) async {
      final c = _Controller(['{"clicked":true,"tag":"button"}', '{"inserted":true}']);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      expect(_value(await _rpc(tester, {'op': 'call', 'fn': 'click', 'args': {'x': 66.5, 'y': 402}}))['clicked'], true);
      expect(_value(await _rpc(tester, {'op': 'call', 'fn': 'insert', 'args': {'text': 'hello'}}))['inserted'], true);
      expect(c.scripts[0], 'JSON.stringify((${webViewClickTemplate}).apply(null, [66.5,402]))');
      expect(c.scripts[1], 'JSON.stringify((${webViewInsertTemplate}).apply(null, ["hello"]))');
    });

    testWidgets('every script ends in JSON.stringify, so a template that returns nothing still answers a string', (tester) async {
      final c = _Controller([_found]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      await _rpc(tester, _find());
      await _rpc(tester, {'op': 'call', 'fn': 'click', 'args': {'x': 1, 'y': 2}});
      await _rpc(tester, {'op': 'call', 'fn': 'insert', 'args': {'text': 'x'}});
      await _rpc(tester, {'op': 'pages'});
      expect(c.scripts, hasLength(4));
      for (final s in c.scripts) {
        expect(s, startsWith('JSON.stringify((function'));
        expect(s, endsWith('))'));
      }
    });

    testWidgets('with several WebViews a call must name one; the index picks that controller', (tester) async {
      final a = _Controller([_found]);
      final b = _Controller(['{"count":0,"visible":false}']);
      await _show(tester, [WebViewWidget(platform: _on(a)), WebViewWidget(platform: _on(b))]);
      final noPage = _error(await _rpc(tester, _find()));
      expect(noPage['code'], ProbeError.invalidParams);
      expect(noPage['message'], contains('2 WebViews'));
      expect(a.scripts, isEmpty);
      expect(b.scripts, isEmpty);
      expect(_value(await _rpc(tester, {..._find(), 'page': 1}))['count'], 0);
      expect(a.scripts, isEmpty);
      expect(b.scripts, hasLength(1));
      for (final bad in <Object?>[2, -1, 'one', 0.5, true]) {
        expect(_error(await _rpc(tester, {..._find(), 'page': bad}))['code'], ProbeError.invalidParams, reason: '$bad');
      }
      expect(b.scripts, hasLength(1));
    });

    testWidgets('no WebView on screen is a widget-not-found error that says what was looked for', (tester) async {
      await _show(tester, [const Text('none')]);
      final e = _error(await _rpc(tester, _find()));
      expect(e['code'], ProbeError.widgetNotFound);
      expect(e['message'], contains('WebViewWidget'));
    });
  });

  group('the answer', () {
    Future<Map<String, dynamic>> answerOf(WidgetTester tester, Object? answer) async {
      final c = _Controller([answer]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      return _rpc(tester, _find());
    }

    testWidgets('JSON text, JSON text quoted once more, and an object are all read', (tester) async {
      expect(_value(await answerOf(tester, '{"count":2}'))['count'], 2);
      expect(_value(await answerOf(tester, jsonEncode('{"count":3}')))['count'], 3);
      expect(_value(await answerOf(tester, <String, Object?>{'count': 4}))['count'], 4);
    });

    testWidgets('an answer that is not an object is refused with a plain message', (tester) async {
      for (final bad in <Object?>['not json', '[1,2]', '7', 'null', '"just a string"', jsonEncode(jsonEncode('{"a":1}')), 42, null, '{"a":']) {
        final e = _error(await answerOf(tester, bad));
        expect(e['code'], ProbeError.assertFailed, reason: '$bad');
        expect(e['message'], 'The WebView page gave an answer the agent cannot read', reason: '$bad');
      }
    });

    testWidgets('an answer longer than a megabyte is refused', (tester) async {
      final e = _error(await answerOf(tester, '{"text":"${'a' * webViewMaxAnswerChars}"}'));
      expect(e['code'], ProbeError.assertFailed);
    });

    testWidgets('a page error is reported without the text the exception carries', (tester) async {
      final res = await answerOf(tester, Exception('secret page text zq-7731'));
      final e = _error(res);
      expect(e['code'], ProbeError.assertFailed);
      expect(e['message'], 'The WebView page could not run the lookup');
      expect(jsonEncode(res), isNot(contains('zq-7731')));
    });

    testWidgets('an insertion that fails never answers with the inserted text, whatever the controller throws', (tester) async {
      for (final thrown in <Object>[
        Exception('could not insert zq-typed-text-77'),
        StateError('could not insert zq-typed-text-77'),
        'could not insert zq-typed-text-77',
        const FormatException('bad input', 'zq-typed-text-77', 3),
      ]) {
        final c = _Controller([thrown is Exception ? thrown : _Throws(thrown)]);
        await _show(tester, [WebViewWidget(platform: _on(c))]);
        final res = await _rpc(tester, {'op': 'call', 'fn': 'insert', 'args': {'text': 'zq-typed-text-77'}});
        final e = _error(res);
        expect(e['code'], ProbeError.assertFailed, reason: '$thrown');
        expect(e['message'], 'The WebView page could not run the lookup', reason: '$thrown');
        expect(jsonEncode(res), isNot(contains('zq-typed-text-77')), reason: '$thrown');
      }
    });

    testWidgets('a controller that does not answer in time is a timeout', (tester) async {
      final view = WebViewWidget(platform: _on(_NeverAnswers()));
      await _show(tester, [view]);
      final js = WebViewJs(isShown: (_) => true, timeout: const Duration(milliseconds: 50));
      // the timer is a real one: testWidgets runs on fake time, which only moves when the test pumps
      await tester.runAsync(() async {
        await expectLater(
          () => js.handle(_find()),
          throwsA(isA<ProbeError>().having((e) => e.code, 'code', ProbeError.timeout)),
        );
      });
    });
  });

  group('the controller is reached at platform.params.controller, or the error says so', () {
    Future<void> expectUnreachable(WidgetTester tester, Map<String, dynamic> res, String why) async {
      final e = _error(res);
      expect(e['code'], ProbeError.internalError);
      final m = e['message'] as String;
      expect(m, contains('cannot be reached'));
      expect(m, contains(why));
      expect(m, contains(webViewTestedVersions));
      expect(m, isNot(contains('NoSuchMethodError')));
    }

    testWidgets('a WebViewWidget with no platform', (tester) async {
      await _show(tester, [const variant.WebViewWidget()]);
      await expectUnreachable(tester, await _rpc(tester, _find()), 'no platform.params.controller');
      await expectUnreachable(tester, await _rpc(tester, {'op': 'pages'}), 'no platform.params.controller');
    });

    testWidgets('a platform whose controller is null', (tester) async {
      await _show(tester, [WebViewWidget(platform: _on(null))]);
      await expectUnreachable(tester, await _rpc(tester, _find()), 'no platform.params.controller');
    });

    testWidgets('a controller that cannot run JavaScript', (tester) async {
      await _show(tester, [WebViewWidget(platform: _on(_NoRunner()))]);
      await expectUnreachable(tester, await _rpc(tester, _find()), 'no runJavaScriptReturningResult');
    });
  });

  group('arguments are checked before anything runs', () {
    final bad = <String, Map<String, dynamic>>{
      'no fn': {'op': 'call', 'args': {}},
      'an unknown fn': {'op': 'call', 'fn': 'eval', 'args': {'script': 'alert(1)'}},
      'no args': {'op': 'call', 'fn': 'find'},
      'args that are a list': {'op': 'call', 'fn': 'find', 'args': []},
      'find: a kind that is neither': _find(kind: 'xpath'),
      'find: an empty query': _find(query: ''),
      'find: a query of 2049 characters': _find(query: 'a' * 2049),
      'find: a maxText of 0': _find(maxText: 0),
      'find: a maxText of 4001': _find(maxText: 4001),
      'find: a maxText that is a string': {'op': 'call', 'fn': 'find', 'args': {'kind': 'css', 'query': 'a', 'maxText': '5', 'mode': 'find'}},
      'find: a mode that is not allowed': _find(mode: 'click'),
      'find: a query that is a number': {'op': 'call', 'fn': 'find', 'args': {'kind': 'css', 'query': 7, 'maxText': 5, 'mode': 'find'}},
      'click: a negative x': {'op': 'call', 'fn': 'click', 'args': {'x': -1, 'y': 2}},
      'click: y above a million': {'op': 'call', 'fn': 'click', 'args': {'x': 1, 'y': 1000001}},
      'click: x a string': {'op': 'call', 'fn': 'click', 'args': {'x': '1', 'y': 2}},
      'click: no y': {'op': 'call', 'fn': 'click', 'args': {'x': 1}},
      'insert: a number': {'op': 'call', 'fn': 'insert', 'args': {'text': 5}},
      'insert: 8193 characters': {'op': 'call', 'fn': 'insert', 'args': {'text': 'a' * 8193}},
    };
    for (final e in bad.entries) {
      testWidgets('refused: ${e.key}', (tester) async {
        final c = _Controller([_found]);
        await _show(tester, [WebViewWidget(platform: _on(c))]);
        final err = _error(await _rpc(tester, e.value));
        expect(err['code'], ProbeError.invalidParams);
        expect(c.scripts, isEmpty, reason: 'a refused call must not reach the page');
      });
    }

    testWidgets('a call without an args object says so', (tester) async {
      final c = _Controller([_found]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      for (final params in <Map<String, dynamic>>[
        {'op': 'call', 'fn': 'find'},
        {'op': 'call', 'fn': 'insert', 'args': []},
        {'op': 'call', 'fn': 'click', 'args': 'x'},
      ]) {
        final err = _error(await _rpc(tester, params));
        expect(err['code'], ProbeError.invalidParams);
        expect(err['message'], 'expected object "args"');
      }
      expect(c.scripts, isEmpty);
    });

    testWidgets('a key the call does not know (a script of the caller) is ignored and never run', (tester) async {
      final c = _Controller([_found]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      final params = {..._find(query: 'a', kind: 'css'), 'script': 'alert(1)', 'expression': 'alert(2)', 'args2': 'alert(3)'};
      (params['args'] as Map)['script'] = 'alert(4)';
      _value(await _rpc(tester, params));
      expect(c.scripts, hasLength(1));
      expect(c.scripts.single, isNot(contains('alert')));
    });

    testWidgets('the limits themselves are accepted: 2048 characters of query, a maxText of 4000, 8192 characters typed, the point 0,0', (tester) async {
      final c = _Controller(['{"ok":true}']);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      _value(await _rpc(tester, _find(query: 'a' * 2048, maxText: 4000)));
      _value(await _rpc(tester, {'op': 'call', 'fn': 'insert', 'args': {'text': 'a' * 8192}}));
      _value(await _rpc(tester, {'op': 'call', 'fn': 'click', 'args': {'x': 0, 'y': 0}}));
      expect(c.scripts, hasLength(3));
    });
  });

  group('what the caller sends is data in the script, never code', () {
    final nasty = <String>[
      "'); alert(1); ('",
      '"); alert(1); ("',
      r'back\slash and a hex escape \x27 and \u0027 as plain text',
      '</script><script>alert(1)</script>',
      'line one\nline two\r\nand a tab\t',
      'two separators:    ',
      '\${alert(1)} `tick` \$',
      'emoji 😀 and ünïcode and a NUL \u0000',
    ];
    for (final text in nasty) {
      testWidgets('a query of ${jsonEncode(text)} comes back out of the script exactly as sent', (tester) async {
        final c = _Controller([_found]);
        await _show(tester, [WebViewWidget(platform: _on(c))]);
        _value(await _rpc(tester, _find(kind: 'css', query: text)));
        _value(await _rpc(tester, {'op': 'call', 'fn': 'insert', 'args': {'text': text}}));
        final marker = '.apply(null, ';
        for (final s in c.scripts) {
          final tail = s.substring(s.lastIndexOf(marker) + marker.length, s.length - 2); // the argument array: what follows `.apply(null, ` up to the closing `))`
          final args = jsonDecode(tail) as List;
          expect(args.contains(text), isTrue, reason: 'the text must be an element of the JSON argument array');
          // after the template, the script holds nothing but that array: there is no second statement
          expect(s.substring(0, s.lastIndexOf(marker)), anyOf(startsWith('JSON.stringify((${webViewFindTemplate})'), startsWith('JSON.stringify((${webViewInsertTemplate})')));
        }
      });
    }
  });

  group('nothing is printed', () {
    testWidgets('a call with a secret in the query and in the answer prints nothing', (tester) async {
      final printed = <String>[];
      final oldDebugPrint = debugPrint;
      debugPrint = (String? m, {int? wrapWidth}) => printed.add(m ?? '');
      final c = _Controller(['{"count":1,"visible":true,"text":"zq-secret-4412"}']);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      try {
        await runZoned(() async {
          _value(await _rpc(tester, _find(query: 'zq-secret-4412')));
          _value(await _rpc(tester, {'op': 'call', 'fn': 'insert', 'args': {'text': 'zq-secret-4412'}}));
        }, zoneSpecification: ZoneSpecification(print: (self, parent, zone, line) => printed.add(line)));
      } finally {
        debugPrint = oldDebugPrint; // restored inside the test: the framework checks the debug variables before the tear-downs run
      }
      expect(printed, isEmpty);
    });
  });
}

/// Stands for a controller that throws something that is not an Exception (an Error or a plain object): the fake controller rethrows [thrown].
class _Throws implements Exception {
  _Throws(this.thrown);
  final Object thrown;
}

class _NeverAnswers {
  Future<Object?> runJavaScriptReturningResult(String script) => Completer<Object?>().future;
}
