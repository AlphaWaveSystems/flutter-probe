import 'dart:async';
import 'dart:convert';

import 'package:flutter/widgets.dart';

import 'protocol.dart';

/// iOS WebView: the page of a `webview_flutter` WebView, reached from inside the app.
///
/// The probe CLI reaches the page of an Android WebView through its DevTools socket. An iOS WKWebView has no such socket the CLI can use, so the agent, which runs in
/// the app, runs the page's JavaScript itself through the controller of the `WebViewWidget` on screen. What it runs is fixed here: three templates (a lookup, a
/// click at a point, an insertion of text) that take their arguments as JSON, never as code. A caller cannot make the agent run any other script, and every
/// argument is checked (type, size, allowed words) before it is put into a template.
///
/// Reaching the controller relies on the internals of `webview_flutter`, not on a public property: `WebViewWidget` has no `controller` getter; the controller is
/// at `widget.platform.params.controller` (read dynamically, so the agent does not depend on the package). Tested against [webViewTestedVersions]. A version
/// that moves it makes the call fail with an error that says so, not with a NoSuchMethodError.

/// What the path to the controller and the templates were read against.
const String webViewTestedVersions = 'webview_flutter 4.14.1 with webview_flutter_wkwebview 3.26.2';

/// The lookup of an element: the same function the CLI runs on an Android page (`findFunction` in internal/device/webview_ops.go; a test keeps the two equal), so a
/// selector means the same thing on both. kind is "text" or "css", mode is "find", "focus" or "read". The value of an `<input type=password>` is never read: its label is
/// empty, so a text does not match it and no text of it is returned (the element is still found by a css selector, and text can be inserted into it).
const String webViewFindTemplate = r'''function (kind, query, maxText, mode) {
  function label(e) {
    if (e.tagName === 'INPUT' && String(e.type || '').toLowerCase() === 'password') { return ''; }
    return String(e.innerText || e.value || '').replace(/\s+/g, ' ').trim();
  }
  function innermost(e) {
    var mine = label(e);
    return !Array.prototype.some.call(e.children, function (c) { return label(c) === mine; });
  }
  function visible(e) {
    var r = e.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) { return false; }
    var s = window.getComputedStyle(e);
    return s.visibility !== 'hidden' && s.display !== 'none';
  }
  var list;
  if (kind === 'css') {
    try { list = Array.prototype.slice.call(document.querySelectorAll(query)); }
    catch (err) { return { invalid: true }; }
  } else {
    var all = Array.prototype.slice.call(document.querySelectorAll('body *'));
    list = all.filter(function (e) { return label(e) === query && innermost(e); });
    if (list.length === 0) {
      list = all.filter(function (e) { var t = label(e); return t !== '' && t.indexOf(query) >= 0 && innermost(e); });
    }
  }
  var found = null;
  for (var i = 0; i < list.length; i++) { if (visible(list[i])) { found = list[i]; break; } }
  if (found === null) { return { count: list.length, visible: false }; }
  found.scrollIntoView({ block: 'center', inline: 'center' });
  var focused = false;
  if (mode === 'focus') {
    if (typeof found.focus === 'function') { found.focus(); }
    focused = document.activeElement === found;
  }
  var tag = String(found.tagName || '').toLowerCase();
  var disabled = false;
  try { disabled = found.matches(':disabled'); } catch (err) { disabled = false; }
  var r = found.getBoundingClientRect();
  return { count: list.length, visible: true, focused: focused,
    tag: tag.slice(0, 20), inputType: tag === 'input' ? String(found.type || '').toLowerCase().slice(0, 20) : '',
    readOnly: found.readOnly === true, disabled: disabled, editable: found.isContentEditable === true, x: r.left + r.width / 2, y: r.top + r.height / 2, w: r.width, h: r.height, vw: window.innerWidth, vh: window.innerHeight, text: label(found).slice(0, maxText), textLength: label(found).length };
}''';

/// A click at a point of the page's viewport, in CSS pixels, on the element the page itself finds there: what a finger on that point would hit.
/// The event is dispatched by script, so it is not a trusted user event.
const String webViewClickTemplate = r'''function (x, y) {
  var e = document.elementFromPoint(x, y);
  if (!e) { return { clicked: false }; }
  if (typeof e.click === 'function') { e.click(); }
  else { e.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window })); }
  return { clicked: true, tag: String(e.tagName || '').toLowerCase().slice(0, 20) };
}''';

/// Insertion of text at the caret of the element that holds the focus (a text input, a text area or a content-editable element). It never returns the text.
const String webViewInsertTemplate = r'''function (text) {
  var e = document.activeElement;
  if (!e) { return { inserted: false }; }
  var tag = String(e.tagName || '').toLowerCase();
  if (e.isContentEditable) { return { inserted: document.execCommand('insertText', false, text) === true }; }
  if (tag !== 'input' && tag !== 'textarea') { return { inserted: false }; }
  var proto = tag === 'input' ? window.HTMLInputElement.prototype : window.HTMLTextAreaElement.prototype;
  var setter = Object.getOwnPropertyDescriptor(proto, 'value').set;
  var v = String(e.value || '');
  var a = typeof e.selectionStart === 'number' ? e.selectionStart : v.length;
  var b = typeof e.selectionEnd === 'number' ? e.selectionEnd : a;
  setter.call(e, v.slice(0, a) + text + v.slice(b));
  try { e.setSelectionRange(a + text.length, a + text.length); } catch (err) { /* an input type with no caret */ }
  e.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertText', data: text }));
  return { inserted: true };
}''';

/// The title and address of a page. The address has no user and password, no query and no fragment (a query can carry a token), and is cut at 500 characters.
const String webViewInfoTemplate = r'''function () {
  var u = String(location.href || '').split('#')[0].split('?')[0].replace(/^([A-Za-z][A-Za-z0-9+.-]*:\/\/)[^\/]*@/, '$1');
  return { title: String(document.title || '').slice(0, 200), url: u.slice(0, 500) };
}''';

/// Longest selector or text a lookup takes, and the longest text an insertion takes (the same limits as the CLI's, internal/device/webview_ops.go).
const int webViewMaxQueryChars = 2048;
const int webViewMaxTypedChars = 8192;
const int webViewMaxLookupText = 4000;

/// The longest answer the agent hands back for one call, and how long it waits for the page.
const int webViewMaxAnswerChars = 1 << 20;

/// How deeply an answer may nest. The templates answer one flat object (depth 1); a page that answers something deeper is refused, because a very deep answer
/// cannot be encoded for the reply.
const int webViewMaxAnswerDepth = 4;
const Duration webViewCallTimeout = Duration(seconds: 10);

/// Runs [script] on [controller] and returns what it answers. The default calls `runJavaScriptReturningResult`.
typedef WebViewScriptRunner = Future<Object?> Function(Object controller, String script);

Future<Object?> _runOnController(Object controller, String script) async {
  final dynamic c = controller;
  return await c.runJavaScriptReturningResult(script);
}

class WebViewJs {
  WebViewJs({required this.isShown, WebViewScriptRunner? run, this.timeout = webViewCallTimeout}) : _run = run ?? _runOnController;

  /// Whether a widget is on screen by the rule every selector uses.
  final bool Function(Element) isShown;
  final WebViewScriptRunner _run;
  final Duration timeout;

  /// `probe.webview`: `{op: "pages"}` lists the WebViews on screen, `{op: "call", fn, args, page?}` runs one fixed template on one of them.
  Future<Map<String, dynamic>> handle(Map<String, dynamic> params) async {
    final op = params['op'];
    if (op == 'pages') return {'pages': await _pages()};
    if (op != 'call') {
      throw const ProbeError(ProbeError.invalidParams, 'expected "op" to be "pages" or "call"');
    }
    final script = _script(params['fn'], params['args']);
    final shown = _webViews();
    if (shown.isEmpty) {
      throw const ProbeError(ProbeError.widgetNotFound, 'No WebView (a webview_flutter WebViewWidget) is on screen');
    }
    final page = params['page'];
    final int index;
    if (page == null) {
      if (shown.length > 1) {
        throw ProbeError(ProbeError.invalidParams, '${shown.length} WebViews are on screen; name one by its "page" index');
      }
      index = 0;
    } else if (page is int && page >= 0 && page < shown.length) {
      index = page;
    } else {
      throw ProbeError(ProbeError.invalidParams, '"page" must be a whole number from 0 to ${shown.length - 1}');
    }
    return {'value': await _answer(shown[index], script)};
  }

  /// The `WebViewWidget`s on screen, in tree order. Matched by the name of the class: the agent does not import `webview_flutter`.
  List<Element> _webViews() {
    final found = <Element>[];
    void visit(Element e) {
      if (e.widget.runtimeType.toString() == 'WebViewWidget') {
        if (isShown(e)) found.add(e);
        return;
      }
      e.visitChildren(visit);
    }

    WidgetsBinding.instance.rootElement?.visitChildren(visit);
    return found;
  }

  Future<List<Map<String, dynamic>>> _pages() async {
    final out = <Map<String, dynamic>>[];
    final views = _webViews();
    for (var i = 0; i < views.length; i++) {
      final info = await _answer(views[i], _template(webViewInfoTemplate, const []));
      out.add({'index': i, 'title': info['title'] is String ? info['title'] : '', 'url': info['url'] is String ? _addressOf(info['url'] as String) : ''});
    }
    return out;
  }

  /// An address of a page without the user and password, the query and the fragment (the template does it in the page; this is the same again, for a page that answers
  /// something else), at most 500 characters.
  static String _addressOf(String url) {
    var u = url;
    for (final cut in const ['#', '?']) {
      final i = u.indexOf(cut);
      if (i >= 0) u = u.substring(0, i);
    }
    u = u.replaceFirstMapped(RegExp(r'^([A-Za-z][A-Za-z0-9+.\-]*://)[^/]*@'), (m) => m[1]!);
    return u.runes.length > 500 ? String.fromCharCodes(u.runes.take(500)) : u;
  }

  /// The script for one allowed call: the fixed template with the checked arguments as a JSON array. Nothing else is accepted.
  String _script(Object? fn, Object? args) {
    if (args is! Map) throw const ProbeError(ProbeError.invalidParams, 'expected object "args"');
    switch (fn) {
      case 'find':
        final kind = args['kind'];
        final query = args['query'];
        final maxText = args['maxText'];
        final mode = args['mode'];
        if (kind != 'text' && kind != 'css') throw const ProbeError(ProbeError.invalidParams, '"kind" must be "text" or "css"');
        if (query is! String || query.isEmpty) throw const ProbeError(ProbeError.invalidParams, 'expected a non-empty string "query"');
        if (query.runes.length > webViewMaxQueryChars) {
          throw const ProbeError(ProbeError.invalidParams, 'the "query" is longer than $webViewMaxQueryChars characters');
        }
        if (maxText is! int || maxText < 1 || maxText > webViewMaxLookupText) {
          throw const ProbeError(ProbeError.invalidParams, '"maxText" must be a whole number from 1 to $webViewMaxLookupText');
        }
        if (mode != 'find' && mode != 'focus' && mode != 'read') {
          throw const ProbeError(ProbeError.invalidParams, '"mode" must be "find", "focus" or "read"');
        }
        return _template(webViewFindTemplate, [kind, query, maxText, mode]);
      case 'click':
        final x = args['x'];
        final y = args['y'];
        if (!_point(x) || !_point(y)) throw const ProbeError(ProbeError.invalidParams, '"x" and "y" must be finite numbers from 0 to 1000000');
        return _template(webViewClickTemplate, [x, y]);
      case 'insert':
        final text = args['text'];
        if (text is! String) throw const ProbeError(ProbeError.invalidParams, 'expected a string "text"');
        if (text.runes.length > webViewMaxTypedChars) {
          throw const ProbeError(ProbeError.invalidParams, 'the "text" is longer than $webViewMaxTypedChars characters');
        }
        return _template(webViewInsertTemplate, [text]);
    }
    throw const ProbeError(ProbeError.invalidParams, '"fn" must be "find", "click" or "insert"');
  }

  static bool _point(Object? n) => n is num && n.isFinite && n >= 0 && n <= 1000000;

  /// A call of [template] with [args], answering as JSON text, so the answer is always a string and never a null (which `runJavaScriptReturningResult` refuses).
  String _template(String template, List<Object?> args) => 'JSON.stringify((' + template + ').apply(null, ' + jsonEncode(args) + '))';

  Future<Map<String, dynamic>> _answer(Element view, String script) async {
    final controller = _controllerOf(view);
    Object? raw;
    try {
      raw = await _run(controller, script).timeout(timeout);
    } on TimeoutException {
      throw const ProbeError(ProbeError.timeout, 'The WebView page did not answer in time');
    } on NoSuchMethodError {
      throw _unreachable(view, 'its controller has no runJavaScriptReturningResult');
    } catch (_) {
      // The exception can quote the page, so it is not repeated.
      throw const ProbeError(ProbeError.assertFailed, 'The WebView page could not run the lookup');
    }
    return _parse(raw);
  }

  /// The controller of a `WebViewWidget`, at `widget.platform.params.controller`.
  Object _controllerOf(Element view) {
    try {
      final dynamic w = view.widget;
      final Object? c = w.platform.params.controller;
      if (c != null) return c;
    } on NoSuchMethodError {
      // falls through to the error below
    } catch (_) {
      // Any other failure of a getter on the way: the exception is not repeated (it carries text of the app, and a stack).
      throw _unreachable(view, 'reading platform.params.controller failed');
    }
    throw _unreachable(view, 'it has no platform.params.controller');
  }

  ProbeError _unreachable(Element view, String why) => ProbeError(
        ProbeError.internalError,
        'The WebView of this app cannot be reached: the ${view.widget.runtimeType} is not built the way the agent reads it ($why). The agent was read against $webViewTestedVersions; '
        'an app that uses another version of webview_flutter may need a newer probe_agent',
      );

  /// What a controller answered, as a map. The answer is JSON text; some platforms hand it back JSON-encoded once more, so a string is decoded until it is not one (at most twice).
  static Map<String, dynamic> _parse(Object? raw) {
    Object? v = raw;
    try {
      if (v is String && v.length > webViewMaxAnswerChars) throw const FormatException('too long');
      for (var i = 0; i < 2 && v is String; i++) {
        v = jsonDecode(v);
      }
    } on FormatException {
      throw const ProbeError(ProbeError.assertFailed, 'The WebView page gave an answer the agent cannot read');
    }
    if (v is! Map) throw const ProbeError(ProbeError.assertFailed, 'The WebView page gave an answer the agent cannot read');
    if (_nestsDeeperThan(v, webViewMaxAnswerDepth)) {
      throw const ProbeError(ProbeError.assertFailed, 'The WebView page gave an answer that is nested too deeply');
    }
    return v.cast<String, dynamic>();
  }

  /// Whether [root] holds maps or lists nested more than [limit] levels deep. It walks with its own stack, so a very deep answer cannot overflow the one of the agent.
  static bool _nestsDeeperThan(Object root, int limit) {
    final todo = <(Object, int)>[(root, 1)];
    while (todo.isNotEmpty) {
      final (node, depth) = todo.removeLast();
      final Iterable<Object?> children = node is Map ? node.values : (node is List ? node : const []);
      if (children.isEmpty) continue;
      if (depth >= limit && children.any((c) => c is Map || c is List)) return true;
      for (final c in children) {
        if (c is Map || c is List) todo.add((c as Object, depth + 1));
      }
    }
    return false;
  }
}
