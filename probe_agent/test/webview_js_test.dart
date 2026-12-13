import 'dart:async';
import 'dart:convert';
import 'dart:io';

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
  final Object platform;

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

/// A platform whose `params` getter throws, as a package that changed could.
class _ThrowingPlatform {
  Object get params => throw Exception('zq-controller-secret-5521 and more text of the app');
}

/// Runs scripts, in order, on a small fake page in node (test/webview_fake_dom.js, the file the Go test of the CLI's lookup uses too) and returns what each answered
/// and the value each element holds at the end. Null when node is not installed.
Future<Map<String, dynamic>?> _inPage(List<String> scripts, List<Map<String, dynamic>> dom, {String location = 'about:blank'}) async {
  final ProcessResult r;
  try {
    final p = await Process.start('node', ['test/webview_fake_dom.js']);
    p.stdin.write(jsonEncode({'scripts': scripts, 'dom': dom, 'location': location}));
    await p.stdin.close();
    final out = await utf8.decodeStream(p.stdout);
    final err = await utf8.decodeStream(p.stderr);
    final code = await p.exitCode;
    r = ProcessResult(p.pid, code, out, err);
  } on ProcessException {
    return null;
  }
  if (r.exitCode != 0) fail('node failed: ${r.stderr}');
  return jsonDecode(r.stdout as String) as Map<String, dynamic>;
}

List<Map<String, dynamic>> _loginPage() => [
      {'tag': 'label', 'text': 'Password'},
      {'tag': 'input', 'type': 'password', 'id': 'pw', 'value': 'hunter2', 'attrs': {'placeholder': 'Secret'}},
      {'tag': 'input', 'type': 'text', 'id': 'user', 'value': 'ana@example.test', 'attrs': {'placeholder': 'Email'}},
    ];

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
        // The outer bound makes a missing timeout a failure, not a hang: without the agent's own timeout the call below never returns.
        await expectLater(
          () => js.handle(_find()).timeout(const Duration(seconds: 5), onTimeout: () => throw StateError('the call did not return within 5 seconds: the agent has no timeout of its own')),
          throwsA(isA<ProbeError>().having((e) => e.code, 'code', ProbeError.timeout)),
        );
      });
    });
  });

  group('the answer is bounded in depth', () {
    Future<Map<String, dynamic>> answerOf(WidgetTester tester, Object? answer) async {
      final c = _Controller([answer]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      return _rpc(tester, _find());
    }

    String nested(int levels) => '{"a":${'[' * levels}${']' * levels}}';

    testWidgets('an answer nested about 250000 levels deep is refused with a fixed message, not a stack overflow', (tester) async {
      final deep = nested(250000);
      expect(deep.length, lessThan(webViewMaxAnswerChars));
      final res = await answerOf(tester, deep);
      final e = _error(res);
      expect(e['code'], ProbeError.assertFailed);
      expect(e['message'], 'The WebView page gave an answer that is nested too deeply');
      expect(jsonEncode(res), isNot(contains('Stack Overflow')));
    });

    testWidgets('the limit itself is accepted and one more level is not', (tester) async {
      // the answer is one object (level 1); the list in it is level 2, and so on
      expect(_value(await answerOf(tester, nested(webViewMaxAnswerDepth - 1))), isNotNull);
      expect(_error(await answerOf(tester, nested(webViewMaxAnswerDepth)))['message'], 'The WebView page gave an answer that is nested too deeply');
    });

    testWidgets('the depth is counted on any branch, in a list of objects too', (tester) async {
      final tooDeep = '{"a":${'{"b":' * webViewMaxAnswerDepth}1${'}' * webViewMaxAnswerDepth}}';
      expect(_error(await answerOf(tester, tooDeep))['message'], 'The WebView page gave an answer that is nested too deeply');
      expect(_error(await answerOf(tester, '{"ok":1,"x":[[[[2]]]]}'))['code'], ProbeError.assertFailed);
      expect(_value(await answerOf(tester, '{"ok":1,"x":[[[2]]]}'))['ok'], 1);
    });
  });

  group('the address of a page carries no query, fragment or user', () {
    testWidgets('a page answer with a query, a fragment and a login is listed without them', (tester) async {
      final c = _Controller([
        '{"title":"Pay","url":"https://ana:pw@example.test/pay?token=zq-token-9\u0023frag"}',
      ]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      final pages = ((await _rpc(tester, {'op': 'pages'}))['result'] as Map)['pages'] as List;
      expect((pages.single as Map)['url'], 'https://example.test/pay');
    });

    testWidgets('a fragment alone, a fragment before a query and a query alone are each removed', (tester) async {
      final cases = {
        'https://example.test/pay#section': 'https://example.test/pay',
        'https://example.test/pay#section?token=zq-9': 'https://example.test/pay',
        'https://example.test/pay?token=zq-9': 'https://example.test/pay',
        'https://example.test/pay': 'https://example.test/pay',
        'http://host:8080/a/b.html#top': 'http://host:8080/a/b.html',
      };
      for (final e in cases.entries) {
        final c = _Controller([jsonEncode({'title': 't', 'url': e.key})]);
        await _show(tester, [WebViewWidget(platform: _on(c))]);
        final url = (((await _rpc(tester, {'op': 'pages'}))['result'] as Map)['pages'] as List).single['url'];
        expect(url, e.value, reason: e.key);
      }
    });

    testWidgets('the address is cut at 500 characters and a plain address is kept as it is', (tester) async {
      final long = 'https://example.test/${'a' * 600}';
      final c = _Controller([jsonEncode({'title': 't', 'url': long})]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      final url = (((await _rpc(tester, {'op': 'pages'}))['result'] as Map)['pages'] as List).single['url'] as String;
      expect(url.length, 500);
      expect(url, startsWith('https://example.test/aaa'));
    });

    testWidgets('the info template, run on a page, answers the address without query, fragment or login', (tester) async {
      final c = _Controller(['{"title":"x","url":"y"}']);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      await _rpc(tester, {'op': 'pages'});
      final script = c.scripts.single;
      await tester.runAsync(() async {
        final r = await _inPage([script], const [], location: 'https://ana:pw@example.test/pay?token=zq-token-9&x=1#frag');
        if (r == null) return markTestSkipped('node is not installed');
        final answer = jsonDecode(r['result'] as String) as Map;
        expect(answer['url'], 'https://example.test/pay');
        expect(jsonEncode(answer), isNot(contains('zq-token-9')));
        final plain = await _inPage([script], const [], location: 'about:blank');
        expect(jsonDecode(plain!['result'] as String)['url'], 'about:blank');
        final long = await _inPage([script], const [], location: 'https://example.test/${'a' * 600}?q=1');
        expect((jsonDecode(long!['result'] as String)['url'] as String).length, 500);
      });
    });
  });

  group('the value of a password field is never returned', () {
    Future<String> scriptOf(WidgetTester tester, Map<String, dynamic> params) async {
      final c = _Controller([_found]);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      await _rpc(tester, params);
      return c.scripts.single;
    }

    testWidgets('a css lookup of a password field finds it and reads no text', (tester) async {
      for (final mode in ['find', 'focus', 'read']) {
        final script = await scriptOf(tester, _find(kind: 'css', query: 'input[type=password]', mode: mode));
        await tester.runAsync(() async {
          final r = await _inPage([script], _loginPage());
          if (r == null) return markTestSkipped('node is not installed');
          final answer = jsonDecode(r['result'] as String) as Map;
          expect(answer['visible'], true, reason: mode);
          expect(answer['inputType'], 'password', reason: mode);
          expect(answer['text'], '', reason: mode);
          expect(answer['textLength'], 0, reason: mode);
          expect(r['result'], isNot(contains('hunter2')), reason: mode);
        });
      }
    });

    testWidgets('a text lookup does not match the value of a password field', (tester) async {
      for (final query in ['hunter2', 'hunter', 'unter2']) {
        final script = await scriptOf(tester, _find(query: query));
        await tester.runAsync(() async {
          final r = await _inPage([script], _loginPage());
          if (r == null) return markTestSkipped('node is not installed');
          final answer = jsonDecode(r['result'] as String) as Map;
          expect(answer['visible'], false, reason: query);
          expect(answer['count'], 0, reason: query);
        });
      }
    });

    testWidgets('a password field found by its attributes takes the focus and text is inserted into it', (tester) async {
      final focus = await scriptOf(tester, _find(kind: 'css', query: 'input[placeholder=Secret]', mode: 'focus'));
      final c = _Controller(['{"inserted":true}']);
      await _show(tester, [WebViewWidget(platform: _on(c))]);
      await _rpc(tester, {'op': 'call', 'fn': 'insert', 'args': {'text': 'abc'}});
      final insert = c.scripts.single;
      await tester.runAsync(() async {
        final r = await _inPage([focus, insert], _loginPage());
        if (r == null) return markTestSkipped('node is not installed');
        final results = (r['results'] as List).map((e) => jsonDecode(e as String) as Map).toList();
        expect(results[0]['focused'], true);
        expect(results[1]['inserted'], true);
        expect((r['values'] as Map)['pw'], 'hunter2abc', reason: 'the text was inserted at the end of the field');
        expect(r['results'].toString(), isNot(contains('abc')), reason: 'the insertion answers no text');
      });
    });

    testWidgets('the type is read in any letter case: a field of type PassWord is a password field', (tester) async {
      final read = await scriptOf(tester, _find(kind: 'css', query: '#pw', mode: 'read'));
      final byText = await scriptOf(tester, _find(query: 'hunter2'));
      final dom = [
        {'tag': 'input', 'type': 'PassWord', 'id': 'pw', 'value': 'hunter2'},
      ];
      await tester.runAsync(() async {
        final r = await _inPage([read, byText], dom);
        if (r == null) return markTestSkipped('node is not installed');
        final results = (r['results'] as List).map((e) => jsonDecode(e as String) as Map).toList();
        expect(results[0]['visible'], true);
        expect(results[0]['text'], '');
        expect(r['results'].toString(), isNot(contains('hunter2')));
        expect(results[1]['visible'], false);
      });
    });

    testWidgets('a text field is unchanged: its value is read and it is found by its value', (tester) async {
      final read = await scriptOf(tester, _find(kind: 'css', query: '#user', mode: 'read'));
      final byText = await scriptOf(tester, _find(query: 'ana@example.test'));
      await tester.runAsync(() async {
        final r = await _inPage([read, byText], _loginPage());
        if (r == null) return markTestSkipped('node is not installed');
        final results = (r['results'] as List).map((e) => jsonDecode(e as String) as Map).toList();
        expect(results[0]['text'], 'ana@example.test');
        expect(results[1]['visible'], true);
        expect(results[1]['inputType'], 'text');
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

    testWidgets('a platform that throws while the controller is read is reported without the exception text or a stack', (tester) async {
      await _show(tester, [WebViewWidget(platform: _ThrowingPlatform())]);
      for (final params in <Map<String, dynamic>>[_find(), {'op': 'pages'}]) {
        final res = await _rpc(tester, params);
        await expectUnreachable(tester, res, 'reading platform.params.controller failed');
        final raw = jsonEncode(res);
        expect(raw, isNot(contains('zq-controller-secret-5521')));
        expect(raw, isNot(contains('Exception')));
        expect(raw, isNot(contains('#0')), reason: 'no stack trace');
        expect(_error(res)['data'], isNull);
      }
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
