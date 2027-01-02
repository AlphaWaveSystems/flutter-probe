import 'dart:async';
import 'dart:math' as math;
import 'dart:convert';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart' show defaultTargetPlatform;
import 'package:flutter/gestures.dart';
import 'package:flutter/cupertino.dart' show CupertinoButton, CupertinoCheckbox, CupertinoRadio, CupertinoSlider, CupertinoSwitch, CupertinoTextField;
import 'package:flutter/material.dart' show ActionChip, ButtonStyleButton, Checkbox, CheckboxListTile, ChoiceChip, DropdownButton, DropdownButtonFormField, FilterChip, FloatingActionButton, GestureDetector, IconButton, InkResponse, InputChip, ListTile, PopupMenuButton, Radio, RadioListTile, RangeSlider, Slider, Switch, SwitchListTile, TextField, Tooltip;
import 'package:flutter/rendering.dart';
import 'package:flutter/scheduler.dart' show timeDilation;
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import 'agent_version.dart';
import 'app_id.dart';
import 'build_info.dart';
import 'biometric.dart' as biometric;
import 'device_view.dart';
import 'field_read.dart';
import 'finder.dart';
import 'http_capture.dart';
import 'launch_args.dart';
import 'perf.dart';
import 'protocol.dart';
import 'recorder.dart';
import 'semantics_state.dart';
import 'signal.dart' as signal_lib;
import 'sync.dart';
import 'view_ready.dart';
import 'web_guard.dart';
import 'webview_js.dart';

typedef SendFn = void Function(String message);

/// The fraction of the element or the screen a swipe travels: [percent] when it is 1 to 100, and the default, 50 percent, when
/// it is 0 (the step left the distance out). Anything above 100 is clamped, since the parser already refuses it.
double swipeFraction(int percent) => (percent <= 0 ? 50 : percent.clamp(1, 100).toInt()) / 100;

/// Where a swipe with a start begins, for a target at [origin] with [size]: [startPercent] of the way in from the edge the
/// swipe starts at, along the swipe axis, and the centre of the other axis. The edge is the bottom for up, the top for down,
/// the right for left and the left for right. The parser allows a start only on a target, and refuses anything outside 1 to 100.
Offset swipeStart(String direction, Offset origin, Size size, int startPercent) {
  final fraction = startPercent.clamp(1, 100).toInt() / 100;
  final centre = size.center(origin);
  switch (direction) {
    case 'up':
      return Offset(centre.dx, origin.dy + _insideSpan(size.height - size.height * fraction, size.height));
    case 'down':
      return Offset(centre.dx, origin.dy + _insideSpan(size.height * fraction, size.height));
    case 'left':
      return Offset(origin.dx + _insideSpan(size.width - size.width * fraction, size.width), centre.dy);
    case 'right':
    default:
      return Offset(origin.dx + _insideSpan(size.width * fraction, size.width), centre.dy);
  }
}

/// [offset] from the start edge of a span of [span], kept inside it. Flutter's hit test does not reach a point on the far
/// edge, so a start on that edge would be a pointer-down that hits nothing; a span under a logical pixel starts at its middle.
double _insideSpan(double offset, double span) => span < 1 ? span / 2 : offset.clamp(0.5, span - 0.5).toDouble();

/// The pointer's total movement for a swipe in [direction] across [size] at [fraction] of it. Above 50 percent the finger
/// ends outside the element or the screen: the swipe starts at the centre, so 50 percent ends at the edge.
Offset swipeDelta(String direction, Size size, double fraction) {
  switch (direction) {
    case 'up':
      return Offset(0, -size.height * fraction);
    case 'down':
      return Offset(0, size.height * fraction);
    case 'left':
      return Offset(-size.width * fraction, 0);
    case 'right':
    default:
      return Offset(size.width * fraction, 0);
  }
}

/// ProbeExecutor handles all JSON-RPC method calls from the CLI.
class ProbeExecutor {
  SendFn _send;

  /// Applied to the text of an unexpected error before it is sent (the message and the stack). The web start sets it to mask the session token;
  /// null on a phone, where the text is sent as it is.
  String Function(String text)? errorMask;
  final ProbeFinder _finder = ProbeFinder.instance;
  late final WebViewJs _webView = WebViewJs(isShown: _finder.isShown);
  final ProbeSync _sync = ProbeSync.instance;
  final ProbeRecorder _recorder = ProbeRecorder();

  // Mock registry: method+path -> {status, body}
  final Map<String, Map<String, dynamic>> _mocks = {};

  // Tracks external URL launches (populated by url_launcher interceptor)
  final List<String> _externalUrlLaunches = [];

  // Output variables set by probe.set_output and drained by probe.drain_output
  final Map<String, String> _output = {};

  ProbeExecutor(this._send) {
    _finder.stateReason = (element, state) => _stateFilterReason(element, state);
    _interceptUrlLauncher();
  }

  /// Updates the send function. Used by HTTP mode to route responses
  /// to the current HTTP request's completer.
  set sendFn(SendFn fn) => _send = fn;

  /// Intercepts url_launcher platform channel to track external browser launches.
  void _interceptUrlLauncher() {
    const channel = MethodChannel('plugins.flutter.io/url_launcher');
    channel.setMethodCallHandler((MethodCall call) async {
      if (call.method == 'launch' || call.method == 'launchUrl') {
        final url = call.arguments is String
            ? call.arguments as String
            : (call.arguments is Map
                ? (call.arguments as Map)['url']?.toString() ?? ''
                : '');
        if (url.isNotEmpty) {
          _externalUrlLaunches.add(url);
        }
      }
      return true;
    });
  }

  /// Dispatch a JSON-RPC request and respond via [_send].
  Future<void> dispatch(ProbeRequest req) async {
    try {
      final result = await _handle(req);
      _send(ProbeResponse.ok(req.id, result).encode());
    } on ProbeError catch (e) {
      _send(ProbeResponse.err(req.id, e).encode());
    } catch (e, st) {
      final text = '$e\n$st';
      _send(ProbeResponse.err(
        req.id,
        ProbeError(ProbeError.internalError, errorMask?.call(text) ?? text),
      ).encode());
    }
  }

  Future<dynamic> _handle(ProbeRequest req) async {
    // Every request first waits, at most ViewReady.cap and only while the app's view has no size yet, for the view's real size, so a
    // step never runs on a screen laid out at 0×0 (issue #793). With a real size this is a synchronous check, no await. The wait is
    // before the request's own work starts, so a step's own waiting (a `wait until`, a scroll) is not shortened by it.
    var viewWaitMs = 0;
    // The agent may have started before the app made its binding: attach then, on the first request that finds one (a bool check after).
    if (!ViewReady.instance.attached) ViewReady.instance.attachToAppBinding();
    if (!ViewReady.instance.isReady) viewWaitMs = await ViewReady.instance.wait();
    switch (req.method) {
      // ---- Lifecycle ----
      case ProbeMethods.ping:
        // Doubles as the connect-time version handshake: an older CLI that
        // doesn't send client_version, or an older agent build a CLI talks
        // to that doesn't recognize agent_version, both degrade gracefully
        // (missing/extra JSON fields are simply ignored on either side).
        final clientVersion = req.params['client_version'] as String?;
        // Not in a page: it has no stdout, and the handshake answer below is the same fields as on a phone.
        if (!probeOnWeb && clientVersion != null && clientVersion.isNotEmpty) {
          stdout.writeln('ProbeAgent: CLI version $clientVersion connected (agent $probeAgentVersion)');
        }
        // flutter_version, flutter_channel, framework_revision and dart_version describe the app's own build; each is left out when unknown.
        // app_id is the application id of the app this agent runs in, so the CLI can tell which app answered; left out when unknown.
        final appId = reportedAppId();
        return {
          'ok': true,
          'agent_version': probeAgentVersion,
          'capabilities': probeAgentCapabilities,
          // How long this request waited for the view's real size (0: none); for diagnostics.
          'view_ready_ms': viewWaitMs,
          ...probeBuildInfo(),
          if (appId != null) 'app_id': appId,
        };

      case ProbeMethods.settled:
        final timeout = (req.params['timeout'] as num?)?.toDouble() ?? 10.0;
        await _sync.waitForSettled(
          timeout: Duration(milliseconds: (timeout * 1000).toInt()),
        );
        return {'ok': true};

      case ProbeMethods.setLaunchArgs:
        if (!ProbeLaunchArguments.report(req.params['args'])) {
          throw ProbeError(ProbeError.invalidParams, 'args must be a list of at most ${ProbeLaunchArguments.maxCount} non-empty strings');
        }
        return {'ok': true, 'count': ProbeLaunchArguments.current.length};

      case ProbeMethods.setNextToken:
        // It stores the token in a file on the device; a page has no such file.
        if (probeOnWeb) {
          throw ProbeError(ProbeError.invalidParams, 'probe.set_next_token is not available in a web page: a page keeps no files, so there is no token to store for a restart');
        }
        final token = req.params['token'] as String? ?? '';
        if (token.length < 16) {
          throw ProbeError(ProbeError.invalidParams, 'Token must be at least 16 characters');
        }
        // Access server via global to persist the token
        await _persistNextToken(token);
        return {'ok': true};

      // ---- Navigation ----
      case ProbeMethods.open:
        final screen = req.params['screen'] as String? ?? '';
        if (screen.isEmpty) {
          // Restart the app
          await _restartApp();
        }
        await _sync.waitForSettled();
        return {'ok': true};

      // ---- Touch actions ----
      case ProbeMethods.tap:
        _smooth = req.params['smooth'] == true;
        await _tap(req.params['selector'] as Map<String, dynamic>);
        await _sync.waitForSettled();
        final tapWarning = _tapWarning;
        _tapWarning = null;
        return tapWarning == null ? {'ok': true} : {'ok': true, 'warning': tapWarning};

      case ProbeMethods.doubleTap:
        _tapWarning = null;
        await _doubleTap(req.params['selector'] as Map<String, dynamic>);
        await _sync.waitForSettled();
        final doubleTapWarning = _tapWarning;
        _tapWarning = null;
        return doubleTapWarning == null ? {'ok': true} : {'ok': true, 'warning': doubleTapWarning};

      case ProbeMethods.longPress:
        _tapWarning = null;
        await _longPress(req.params['selector'] as Map<String, dynamic>);
        await _sync.waitForSettled();
        final longPressWarning = _tapWarning;
        _tapWarning = null;
        return longPressWarning == null ? {'ok': true} : {'ok': true, 'warning': longPressWarning};

      // ---- Text input ----
      case ProbeMethods.type_:
        _smooth = req.params['smooth'] == true;
        final sel = req.params['selector'] as Map<String, dynamic>;
        final text = req.params['text'] as String;
        await _typeText(sel, text);
        await _sync.waitForSettled();
        return {'ok': true};

      case ProbeMethods.clear:
        final sel = req.params['selector'] as Map<String, dynamic>;
        await _clearText(sel);
        await _sync.waitForSettled();
        return {'ok': true};

      // ---- Assertions ----
      case ProbeMethods.see:
        await _see(req.params);
        return {'ok': true};

      // ---- Wait ----
      case ProbeMethods.wait:
        await _wait(req.params);
        return {'ok': true};

      // ---- Gestures ----
      case ProbeMethods.swipe:
        final dir = req.params['direction'] as String;
        final sel = req.params['selector'] as Map<String, dynamic>?;
        final percent = (req.params['percent'] as num?)?.toInt() ?? 0;
        final startPercent = (req.params['start_percent'] as num?)?.toInt() ?? 0;
        await _swipe(dir, sel, percent: percent, startPercent: startPercent);
        await _sync.waitForSettled();
        _lastScrollAt = DateTime.now();
        return {'ok': true};

      case ProbeMethods.scroll:
        _smooth = req.params['smooth'] == true;
        final dir = req.params['direction'] as String;
        final sel = req.params['selector'] as Map<String, dynamic>?;
        final until = req.params['until'] as Map<String, dynamic>?;
        _settleLooksLeft = 40;
        if (until != null) {
          await _scrollUntil(dir, sel, until);
        } else {
          await _scroll(dir, sel);
        }
        await _sync.waitForSettled();
        _lastScrollAt = DateTime.now();
        return {'ok': true};

      case ProbeMethods.drag:
        await _drag(
          req.params['from'] as Map<String, dynamic>,
          req.params['to'] as Map<String, dynamic>,
        );
        await _sync.waitForSettled();
        _lastScrollAt = DateTime.now();
        return {'ok': true};

      // ---- Device actions ----
      case ProbeMethods.deviceAction:
        _tapWarning = null;
        await _deviceAction(
          req.params['action'] as String,
          req.params['value'] as String? ?? '',
        );
        await _sync.waitForSettled();
        final actionWarning = _tapWarning;
        _tapWarning = null;
        return actionWarning == null ? {'ok': true} : {'ok': true, 'warning': actionWarning};

      case ProbeMethods.close:
        await SystemNavigator.pop();
        return {'ok': true};

      // ---- Diagnostics ----
      case ProbeMethods.screenshot:
        // A page has no temporary directory to write the picture to. The CLI takes the page's screenshot itself over the browser's own
        // protocol, so the agent says so with the same error code the phone's unsupported device actions use.
        if (probeOnWeb) {
          throw ProbeError(ProbeError.invalidParams, 'probe.screenshot is not available in a web page: take the screenshot through the browser (the CLI does this for web runs)');
        }
        final name = req.params['name'] as String? ?? 'screenshot';
        // PT-16: every other verb calls this before acting/capturing —
        // screenshot didn't, so a capture taken right after navigation
        // could land mid-route-transition (the push/pop AnimationController
        // still ticking) instead of waiting for the new route to settle.
        await _sync.waitForSettled();
        final scale = ((req.params['scale'] as num?)?.toDouble() ?? 1.0).clamp(0.1, 1.0).toDouble();
        final path = await _screenshot(name, scale: scale);
        // Include base64-encoded PNG data so CLI can save locally (essential for cloud mode
        // where the file is on a remote device and can't be pulled via ADB).
        final fileBytes = await File(path).readAsBytes();
        // Device view: optional scale (png only, see probeScaledPng). The image always travels in `data`.
        // A capture made at a smaller pixel ratio is already the requested size and is much cheaper than capturing
        // full size and shrinking afterwards (decode, resize, encode); only the fallback capture path still shrinks here.
        final shot = await probeScaledPng(fileBytes, _lastShotScaled ? 1.0 : scale);
        final b64 = base64Encode(shot.bytes);
        // `inline: true` (Studio's live view asks for a frame several times a second): the image travels in the
        // answer only, so delete the temporary copy instead of letting thousands of PNGs pile up on the device.
        if (req.params['inline'] == true) {
          try {
            await File(path).delete();
          } catch (_) {
            // best effort: the system temp directory is cleaned by the OS anyway
          }
        }
        final metrics = probeViewMetrics();
        return {
          'path': path,
          'data': b64,
          'format': 'png',
          'width': shot.width,
          'height': shot.height,
          'logicalWidth': metrics.logicalWidth,
          'logicalHeight': metrics.logicalHeight,
          'dpr': metrics.dpr,
          // FP-278: the capture is the Flutter surface only; a keyboard that is up is not in it. Present only when one is up.
          if (probeKeyboardInset() > 0) 'keyboardInset': probeKeyboardInset(),
        };

      case ProbeMethods.dumpTree:
        if (req.params['bounds'] == true) {
          return {'nodes': [for (final n in collectProbeNodes()) n.toJson()]};
        }
        final tree = _dumpWidgetTree();
        return {'tree': tree};

      // ---- Device view: pointer input at logical coordinates, hit testing ----
      case ProbeMethods.tapAt:
        await ProbePointerInput.tap(ProbePointerInput.point(req.params, 'x', 'y'));
        await _settleBriefly();
        return {'ok': true};

      case ProbeMethods.longPressAt:
        final lpMs = ((req.params['durationMs'] as num?)?.toInt() ?? 600).clamp(1, 10000);
        await ProbePointerInput.longPress(ProbePointerInput.point(req.params, 'x', 'y'), durationMs: lpMs);
        await _settleBriefly();
        return {'ok': true};

      case ProbeMethods.swipeAt:
        final swMs = ((req.params['durationMs'] as num?)?.toInt() ?? 300).clamp(1, 10000);
        await ProbePointerInput.swipe(
          ProbePointerInput.point(req.params, 'x1', 'y1'),
          ProbePointerInput.point(req.params, 'x2', 'y2'),
          durationMs: swMs,
        );
        await _settleBriefly();
        _lastScrollAt = DateTime.now();
        return {'ok': true};

      case ProbeMethods.typeTextFocused:
        final typed = req.params['text'];
        if (typed is! String) {
          throw ProbeError(ProbeError.invalidParams, 'expected string "text"');
        }
        final target = _findFocusedEditableTarget();
        if (target == null) {
          throw ProbeError(ProbeError.widgetNotFound, 'type_text: no text field has focus');
        }
        _insertText(target, typed);
        await _settleBriefly();
        return {'ok': true};

      case ProbeMethods.hitTest:
        final hit = probeHitTest(ProbePointerInput.point(req.params, 'x', 'y'));
        return {'node': hit?.toJson()};

      case ProbeMethods.visibleSummary:
        return _finder.visibleSummaryFull();

      case ProbeMethods.selectorBounds:
        final sel = req.params['selector'] as Map<String, dynamic>;
        // FP-314: how many widgets the selector matches and the box of each, so a redaction can cover every match; x, y, width and height are the
        // first match, as they always were. "Widget not found" is only ever a selector that matches no widget: a host skips a redaction rule on it,
        // so a widget that is there but cannot be measured must never be answered that way.
        //
        // The count and the boxes are sent only to a caller that asks for them (`all: true`, which the CLI from 0.35.0 sends). A CLI before 0.35.0
        // covers the first box only and ignores every other field, so answering it with the first box when the selector matches several widgets would
        // let it send a picture with the others visible. To a caller that does not ask, a selector with more than one match is answered with an error
        // (assert_failed, never widget-not-found: the released CLI stops on any error here, and a newer host skips a rule only on widget-not-found).
        // One match, and a caller that does not ask, get the answer they always got.
        final asked = req.params['all'] == true;
        final all = _finder.boundsForAll(sel);
        if (all.count == 0) {
          throw ProbeError(
            ProbeError.widgetNotFound,
            'Widget not found: ${_selDesc(sel)}',
          );
        }
        final first = all.first;
        if (first == null) {
          throw ProbeError(
            ProbeError.assertFailed,
            '${_selDesc(sel)} matches ${all.count} widget(s), but the first has no box that can be measured',
          );
        }
        if (!asked) {
          if (all.count > 1) {
            throw ProbeError(
              ProbeError.assertFailed,
              '${_selDesc(sel)} matches ${all.count} widgets, and this caller measures the first one only: name a single widget '
              '(an #id, a more specific text, or "2nd ..."), or use probe 0.35.0 or later, which asks for every match',
            );
          }
          return first;
        }
        return {...first, 'count': all.count, 'matches': all.boxes};

      case ProbeMethods.readText:
        // FP-170: the text of the first widget the selector matches, read the way `see ... contains` reads it.
        final sel = req.params['selector'] as Map<String, dynamic>;
        final matches = _finder.findElements(sel);
        if (matches.isEmpty) {
          throw ProbeError(
            ProbeError.widgetNotFound,
            'Widget not found: ${_selDesc(sel)}',
          );
        }
        return {'text': _readTextOf(matches.first, _selDesc(sel))};

      case ProbeMethods.readField:
        // FP-326: what the field a selector names says about itself. The selector may name the field, the EditableText inside it or a Text of
        // its decoration; all three answer with the same field. Nothing of an obscured field's value is returned, and nothing is logged.
        final sel = req.params['selector'];
        if (sel is! Map<String, dynamic>) {
          throw ProbeError(ProbeError.invalidParams, 'expected object "selector"');
        }
        final matches = _finder.findElements(sel);
        if (matches.isEmpty) {
          throw ProbeError(
            ProbeError.widgetNotFound,
            'Widget not found: ${_selDesc(sel)}',
          );
        }
        final resolved = resolveField(matches.first);
        if (resolved.input == null) {
          throw ProbeError(
            ProbeError.assertFailed,
            resolved.count > 1
                ? '${_selDesc(sel)} holds ${resolved.count} fields, so it cannot say which one is meant; name one field by its #id'
                : '${_selDesc(sel)} is not a form field (a TextField, TextFormField, CupertinoTextField, Checkbox, Switch, Radio or DropdownButtonFormField), '
                    'and no field holds it',
          );
        }
        return {
          'field': readField(
            resolved.input!,
            checkedOf: _checkedState,
            secretOf: _finder.isSecretEditable,
            fieldSecretOf: _finder.isSecretField,
            shownOf: _finder.isShown,
          ),
        };

      case ProbeMethods.webview:
        // iOS WebView: the page of a webview_flutter WebView, through the fixed templates of webview_js.dart. No script from the caller is ever run.
        return _webView.handle(req.params);

      case ProbeMethods.saveLogs:
        return {'ok': true}; // device logs collected by CLI via adb logcat

      // ---- Dart execution ----
      case ProbeMethods.runDart:
        // Dart eval is handled by the host app via a registered callback.
        // The agent sends a notification for the app to handle.
        final code = req.params['code'] as String;
        _send(ProbeNotification(ProbeMethods.notifyExecDart, {'code': code}).encode());
        return {'ok': true, 'note': 'dart execution delegated to app'};

      // ---- Recording ----
      case ProbeMethods.startRecording:
        _recorder.start(_send);
        return {'ok': true};

      case ProbeMethods.stopRecording:
        _recorder.stop();
        return {'ok': true};

      // ---- HTTP mocking ----
      case ProbeMethods.mock:
        _registerMock(req.params);
        return {'ok': true};

      // ---- Performance measuring window ----
      case ProbeMethods.perfStart:
        final budget = req.params['frameBudgetMs'];
        ProbePerf.instance.start(frameBudgetMs: budget is num ? budget.toDouble() : null);
        return {'ok': true, 'frameBudgetMs': ProbePerf.instance.frameBudgetMs};

      case ProbeMethods.perfSnapshot:
        return ProbePerf.instance.snapshot();

      case ProbeMethods.perfStop:
        // The engine hands frame timings over in batches (about once a second): wait for the last one.
        await Future<void>.delayed(const Duration(milliseconds: 1100));
        final result = ProbePerf.instance.snapshot();
        ProbePerf.instance.stopWindow();
        return result;

      case ProbeMethods.httpLog:
        return _httpLog(req.params);

      case ProbeMethods.httpClear:
        ProbeHttpLog.instance.clear(mocks: req.params['mocks'] == true);
        return {'ok': true, 'epoch': ProbeHttpLog.instance.epoch};

      // ---- Clipboard ----
      case ProbeMethods.copyClipboard:
        final text = req.params['text'] as String? ?? '';
        await Clipboard.setData(ClipboardData(text: text));
        await _sync.waitForSettled();
        return {'ok': true};

      case ProbeMethods.pasteClipboard:
        final data = await Clipboard.getData(Clipboard.kTextPlain);
        return {'text': data?.text ?? ''};

      // ---- Browser verification ----
      case ProbeMethods.verifyBrowser:
        if (_externalUrlLaunches.isEmpty) {
          throw ProbeError(ProbeError.assertFailed, 'No external browser launch detected');
        }
        return {'ok': true, 'urls': _externalUrlLaunches};

      // ---- Open link ----
      case ProbeMethods.openLink:
        final url = req.params['url'] as String? ?? '';
        await _openLink(url);
        return {'ok': true};

      // ---- Animation control ----
      case ProbeMethods.setTimeDilation:
        final factor = (req.params['factor'] as num?)?.toDouble() ?? 1.0;
        // Flutter requires timeDilation > 0 (an assert in debug builds; in profile and
        // release a 0 divides frame times by zero and throws inside every frame, which
        // leaves the UI a tap behind). "No animations" is a tiny positive factor, so
        // time runs ~1000x faster and every animation ends within a frame.
        timeDilation = factor > 0 ? factor : 0.001;
        return {'ok': true};

      // ---- Output variables ----
      case ProbeMethods.setOutput:
        final key = req.params['key'] as String? ?? '';
        final value = req.params['value'] as String? ?? '';
        if (key.isNotEmpty) _output[key] = value;
        return {'ok': true};

      case ProbeMethods.drainOutput:
        final result = Map<String, String>.from(_output);
        _output.clear();
        return result;

      case ProbeMethods.biometricSignal:
        final result = (req.params['result'] as bool?) ?? false;
        biometric.completeBiometricResult(result);
        return {};

      case ProbeMethods.signal:
        final name = (req.params['name'] as String?) ?? '';
        final value = (req.params['value'] as String?) ?? 'true';
        signal_lib.deliverSignal(name, value);
        return {};

      default:
        throw ProbeError(ProbeError.methodNotFound, 'Unknown method: ${req.method}');
    }
  }

  // ---- Touch helpers ----

  /// Set by [_tap] when it had to proceed with a tap that probably will not do
  /// what the test expects; returned to the CLI as a warning instead of the tap
  /// silently doing nothing (FP-19).
  String? _tapWarning;

  /// The `smooth` flag of the request being run (`probe test --smooth`): a tap holds its press long enough to be seen, a scroll is
  /// animated instead of jumping, and text appears a few characters at a time. Off unless the request asks for it.
  bool _smooth = false;

  /// One frame at 60 Hz: the pace of the moves of a swipe or a drag, and the time between their time stamps.
  static const _frame = Duration(milliseconds: 16);

  /// The moves of one swipe or drag travel: 18 frames, about 300 ms.
  static const _gestureSteps = 18;

  /// How long a swipe or a drag stays still before it lifts. A velocity tracker that has had no move for 40 ms reports no speed, so the
  /// gesture ends at rest and nothing flings on after the step (#644).
  static const _rest = Duration(milliseconds: 128);

  static const _smoothPress = Duration(milliseconds: 80);
  static const _smoothScroll = Duration(milliseconds: 250);
  static const _smoothKey = Duration(milliseconds: 60);

  /// The most times smooth typing updates a field, so a long text takes about three seconds at most and stays inside the step timeout.
  static const _smoothKeyUpdates = 50;

  /// When the last scroll/swipe/drag finished. A tap shortly after one waits for
  /// its target to become hit-testable (see [_waitUntilHittableAfterScroll]).
  DateTime _lastScrollAt = DateTime.fromMillisecondsSinceEpoch(0);

  /// FP-19 (reported from an Android gate): a tap issued right after
  /// `scroll ... until ... appears` was silently lost, although the target was
  /// fully visible afterwards and a 3-second wait avoided it. At the moment of
  /// the tap a hit test at the target's center did not reach it, so the
  /// synthetic pointer event went nowhere. Whatever transiently blocks hits
  /// after a scroll (overscroll/ballistic activity, an IgnorePointer, an
  /// animating overlay), waiting until the target is hit-testable again is the
  /// reliable fix, so this polls — but only within [window] of the last scroll,
  /// and only until the target is reachable. Costs nothing when no scroll just
  /// happened or the target is already reachable.
  Future<void> _waitUntilHittableAfterScroll(Element element,
      {Duration window = const Duration(seconds: 2)}) async {
    final deadline = _lastScrollAt.add(window);
    while (DateTime.now().isBefore(deadline)) {
      final box = element.renderObject;
      if (box is! RenderBox || !box.attached || !box.hasSize) return;
      if (_hitState(box, box.localToGlobal(box.size.center(Offset.zero))).strict) return;
      await Future.delayed(const Duration(milliseconds: 50));
    }
  }

  /// True while any scrollable that contains [element] is scrolling. Flutter's
  /// Scrollable ignores pointer events for the duration of a scroll activity, so
  /// a tap issued right after a scroll can be dropped without any error.
  bool _scrollingAround(Element element) {
    var scrolling = false;
    try {
      element.visitAncestorElements((a) {
        if (a is StatefulElement && a.state is ScrollableState) {
          final position = (a.state as ScrollableState).position;
          if (position.isScrollingNotifier.value) {
            scrolling = true;
            return false;
          }
        }
        return true;
      });
    } catch (_) {
      return false;
    }
    return scrolling;
  }

  /// Lets a scroll that is still in progress around [element] finish (bounded).
  /// Costs nothing — not even a frame — when nothing is scrolling.
  Future<void> _waitForScrollIdle(Element element, {Duration timeout = const Duration(milliseconds: 1500)}) async {
    if (!_scrollingAround(element)) return;
    final deadline = DateTime.now().add(timeout);
    while (DateTime.now().isBefore(deadline) && _scrollingAround(element)) {
      await Future.delayed(const Duration(milliseconds: 50));
    }
  }

  /// When several widgets match (an exiting SnackBar or route keeps its
  /// widgets in the tree for a moment), prefer the first one a pointer can
  /// actually reach, instead of whichever comes first in tree order.
  Element _preferReachable(Element first, Map<String, dynamic> sel) {
    try {
      final all = _finder.findElements(sel);
      if (all.length < 2) return first;
      Element? related;
      for (final e in all) {
        final b = e.renderObject;
        if (b is! RenderBox || !b.attached || !b.hasSize) continue;
        final state = _hitState(b, b.localToGlobal(b.size.center(Offset.zero)));
        if (state.strict) return e;
        // A text label is often wider than its glyphs, so the hit at its
        // center lands on the enclosing button instead of the paragraph:
        // that still means this copy is the reachable one.
        if (state.related && related == null) related = e;
      }
      if (related != null) return related;
    } catch (_) {}
    return first;
  }

  Future<void> _tap(Map<String, dynamic> sel) async {
    _tapWarning = null;
    // FP-13: a tap issued right after a dialog/bottom sheet closes lands on
    // its modal barrier while the exit animation is still running and is
    // swallowed. Let any in-flight route transition finish first (bounded —
    // never blocks a tap for more than a couple of seconds).
    await _waitForRouteTransitions();
    var element = _preferReachable(await _resolveActionTarget(sel), sel);
    // FP-19: same idea for a scroll that has not finished (e.g. right after
    // `scroll down until ... appears`).
    await _waitForScrollIdle(element);
    await _waitUntilHittableAfterScroll(element);
    // FP-277: a target under the on-screen keyboard fails the step (or the keyboard is closed first).
    if (await _keepClearOfKeyboard(element, 'tap', sel)) {
      element = _preferReachable(await _resolveActionTarget(sel), sel);
    }
    final box = element.renderObject as RenderBox;
    final center = box.localToGlobal(box.size.center(Offset.zero));

    // PT-04: a real pointer tap on (or inside) a text field requests focus
    // as part of EditableText's own internal tap handling. Neither the
    // direct-tap fallback below nor a synthetic pointer tap reliably
    // reaches that internal recognizer — a Semantics wrapper or a
    // surrounding GestureDetector/InkWell (invoked directly by
    // _tryDirectTap, or hit first by the synthetic gesture) can intercept
    // the tap before it gets there — so `tap #id` on a text field could
    // report success while leaving the field genuinely unfocused. Request
    // focus on the field's real FocusNode explicitly, the way a real tap
    // would, regardless of which path below actually resolves the tap.
    final editable = _findEditableTarget(element);
    if (editable != null && _editableOverlaps(editable, box)) editable.focusNode.requestFocus();

    // Check if the matched element is a Semantics wrapper — if so, the
    // synthetic gesture may not reach the GestureDetector child. In that
    // case, invoke onTap directly instead of using pointer events — but
    // only when the target is actually the topmost thing at its own
    // screen position (FP-10). Direct invocation has no relationship to
    // paint order (unlike a real pointer tap, which Flutter's own
    // hit-testing already resolves correctly — see _createGesture below),
    // so without this guard it could fire onTap on a button that's
    // actually hidden behind a modal barrier, loading overlay, or Stack
    // sibling a real user's tap would hit instead.
    if (element.widget is Semantics) {
      final target = _findDirectTapTarget(element);
      final targetBox = target?.renderObject;
      if (target != null && targetBox is RenderBox && _isTopmostAt(targetBox, center)) {
        _invokeOnTap(target);
        return;
      }
      // Not found, or occluded — fall through to a real hit-tested
      // pointer tap, which lands on whatever is actually on top instead.
    }

    // A real pointer tap lands on whatever is on top at the point. If that is
    // a widget unrelated to the target (neither inside it nor around it), say so:
    // otherwise the tap "succeeds" and nothing happens. A hit on a widget that
    // contains the target (a parent GestureDetector/InkWell) is normal and does
    // not warn — an earlier version warned there too (false positive on a
    // snackbar action).
    // An overlay that is still sliding in or out (a SnackBar action, a sheet)
    // can sit over the target for a few frames; give it a moment to settle
    // before calling the tap covered, so a transient state is not reported.
    var warnCenter = center;
    for (var i = 0; i < 12 && box.attached; i++) {
      warnCenter = box.localToGlobal(box.size.center(Offset.zero));
      if (_hitState(box, warnCenter).related) break;
      await Future.delayed(const Duration(milliseconds: 50));
    }
    final covered = !_hitState(box, warnCenter).related;
    final before = covered ? _screenFingerprint() : '';
    final gesture = await _createGesture(warnCenter);
    if (_smooth) await Future.delayed(_smoothPress);
    await gesture.up();
    if (covered) {
      // The hit test says something unrelated is on top, but it can be wrong
      // about overlays (a SnackBar action reported "covered" although tapping
      // it worked). So only report it when the tap also changed nothing on
      // screen — that is the case where a test would otherwise pass silently.
      for (var i = 0; i < 4; i++) {
        await Future.delayed(const Duration(milliseconds: 100));
        if (_screenFingerprint() != before) return;
      }
      _tapWarning = _ignoreCutsOwnHandler(box)
          ? 'tap target ${_selDesc(sel)} is inside an IgnorePointer, so it receives no taps; the tap at '
              '(${warnCenter.dx.round()}, ${warnCenter.dy.round()}) did nothing and the screen did not change'
              '${_visibleHint()}'
          : 'tap target ${_selDesc(sel)} is covered by another widget at '
          '(${warnCenter.dx.round()}, ${warnCenter.dy.round()}); the tap lands on whatever is on top '
          'and the screen did not change (topmost hit: ${_hitPathDesc(warnCenter)})'
          '${_keyboardHint()}'
          '${_visibleHint()}';
    }
  }

  /// FP-277: whether [editable] is the field [box] is part of or sits on (a hint or label inside a TextField), not a field somewhere else
  /// in the same form. [_findEditableTarget] climbs the ancestors and takes the first text field below any of them, so a tap on a
  /// `Sign in` button used to put the focus back on the email field and open the keyboard the step had just been asked to get out
  /// of the way of. A field whose position cannot be read keeps the old behavior (focus it).
  bool _editableOverlaps(_EditableTarget editable, RenderBox box) {
    try {
      final render = editable.state?.context.findRenderObject();
      if (render is! RenderBox || !render.attached || !render.hasSize || !box.attached || !box.hasSize) return true;
      final a = render.localToGlobal(Offset.zero) & render.size;
      final b = box.localToGlobal(Offset.zero) & box.size;
      return a.overlaps(b);
    } catch (_) {
      return true;
    }
  }

  /// FP-277: where the on-screen keyboard starts, in logical pixels from the top of the view; null when no keyboard is up. The keyboard is a
  /// native overlay: Flutter's hit test does not see it, so a synthetic pointer event still reaches a widget a person could not touch.
  double? _keyboardTop() {
    try {
      final view = WidgetsBinding.instance.platformDispatcher.implicitView;
      if (view == null || view.devicePixelRatio <= 0 || view.viewInsets.bottom <= 0) return null;
      return (view.physicalSize.height - view.viewInsets.bottom) / view.devicePixelRatio;
    } catch (_) {
      return null;
    }
  }

  /// FP-279: waits until the on-screen keyboard has stopped sliding (its inset the same on three looks 50 ms apart; two seconds at most). A scroll sent
  /// while the keyboard is still coming up is undone by the focused field, which keeps its caret on screen as the view shrinks around it: on an iOS
  /// simulator every step of `scroll up until` was pushed back for the length of the animation and the 25 steps were spent before the keyboard stopped.
  /// Nothing is waited for when no keyboard is up or the view is not resized by one.
  Future<void> _waitForKeyboardToSettle() async {
    double inset() {
      try {
        return WidgetsBinding.instance.platformDispatcher.implicitView?.viewInsets.bottom ?? 0;
      } catch (_) {
        return 0;
      }
    }

    if (inset() <= 0) return;
    var last = inset();
    var stable = 0;
    for (var i = 0; i < 40 && stable < 3; i++) {
      await Future.delayed(const Duration(milliseconds: 50));
      final now = inset();
      stable = now == last ? stable + 1 : 0;
      last = now;
    }
  }

  Offset? _centerOf(Element element) {
    try {
      final box = element.renderObject;
      if (box is! RenderBox || !box.attached || !box.hasSize) return null;
      return box.localToGlobal(box.size.center(Offset.zero));
    } catch (_) {
      return null;
    }
  }

  bool _underKeyboard(Element element) {
    final top = _keyboardTop();
    final center = _centerOf(element);
    return top != null && center != null && center.dy >= top;
  }

  /// FP-277: an action on a target whose center lies in the area of the on-screen keyboard (the sign-in button a login form
  /// leaves under it) must not pass as done: a person cannot touch it, and the screen may not change. The step fails and says so,
  /// or, when the run asks for it (`--close-keyboard-before-action`, `defaults.close_keyboard_before_action`; the CLI sends
  /// `close_keyboard` in the selector), the keyboard is closed first. Returns true when it closed the keyboard, so the caller looks the
  /// target up again (the layout moved back). A keyboard that is still sliding in or out gets a moment to settle first.
  Future<bool> _keepClearOfKeyboard(Element element, String verb, Map<String, dynamic> sel) async {
    if (!_underKeyboard(element)) return false;
    for (var i = 0; i < 8; i++) {
      await Future.delayed(const Duration(milliseconds: 50));
      if (!_underKeyboard(element)) return false;
    }
    final center = _centerOf(element);
    final top = _keyboardTop();
    final where = center == null || top == null
        ? ''
        : ' at (${center.dx.round()}, ${center.dy.round()}); the keyboard starts at y=${top.round()}';
    if (sel['close_keyboard'] != true) {
      throw ProbeError(
        ProbeError.assertFailed,
        '$verb target ${_selDesc(sel)} is under the on-screen keyboard$where, so a person could not reach it and the step would not '
        'change the screen: add `close keyboard` before this step, or run with --close-keyboard-before-action '
        '(defaults.close_keyboard_before_action in probe.yaml) to close it first${_visibleHint()}',
      );
    }
    FocusManager.instance.primaryFocus?.unfocus();
    for (var i = 0; i < 40 && _keyboardTop() != null; i++) {
      await Future.delayed(const Duration(milliseconds: 50));
    }
    await _sync.waitForSettled(timeout: const Duration(seconds: 1));
    final refreshed = _finder.findElements(sel);
    if (refreshed.isNotEmpty && _underKeyboard(refreshed.first)) {
      throw ProbeError(
        ProbeError.assertFailed,
        '$verb target ${_selDesc(sel)} is still under the on-screen keyboard after it was asked to close$where${_visibleHint()}',
      );
    }
    return true;
  }

  /// A soft keyboard that is open can hide a button (a login form's submit
  /// button): say so, since the fix is a `close keyboard` step.
  String _keyboardHint() {
    try {
      final view = WidgetsBinding.instance.platformDispatcher.implicitView;
      if (view != null && view.viewInsets.bottom > 0) {
        return ' — the on-screen keyboard is open and may be covering it; add `close keyboard` before this step';
      }
    } catch (_) {}
    return '';
  }

  String _screenFingerprint() {
    try {
      final s = _finder.visibleSummary(max: 500);
      return '${s['texts']!.join('|')}#${s['keys']!.join('|')}';
    } catch (_) {
      return '';
    }
  }

  /// Walks down from [element] to find the nearest GestureDetector or
  /// InkResponse descendant with a non-null onTap — the same widget a
  /// direct tap would invoke. Returns the Element without invoking
  /// anything, so the caller can check occlusion (FP-10) before firing.
  ///
  /// PT-05: checks `InkResponse` rather than only `InkWell` — `InkWell` is
  /// just a subclass of `InkResponse` with a fixed splash shape, and modern
  /// Material buttons (IconButton, ElevatedButton, etc.) commonly build an
  /// `InkResponse` directly rather than an `InkWell`, so the old `is InkWell`
  /// check missed them, always falling through to the slower synthetic-tap
  /// path below even though it also works). Buttons with neither widget
  /// findable in the subtree (or any other case this direct-tap heuristic
  /// misses) already fall through to a real hit-tested pointer tap via
  /// _createGesture, which is unaffected by Semantics-tree structure —
  /// verified this already correctly handles PT-05's literal scenario (a
  /// Semantics-wrapped button with no onTap SemanticsAction, or shadowed by
  /// an overlapping Semantics node) since Semantics doesn't participate in
  /// hit-testing at all.
  Element? _findDirectTapTarget(Element element) {
    Element? found;
    void visit(Element e) {
      if (found != null) return;
      try {
        final widget = e.widget;
        if (widget is GestureDetector && widget.onTap != null) {
          found = e;
          return;
        }
        if (widget is InkResponse && widget.onTap != null) {
          found = e;
          return;
        }
        e.visitChildren(visit);
      } catch (_) {
        // Element may be disposed during tree walk — skip safely
      }
    }
    visit(element);
    return found;
  }

  /// Invokes the onTap callback on an Element located by
  /// [_findDirectTapTarget].
  void _invokeOnTap(Element element) {
    final widget = element.widget;
    if (widget is GestureDetector) {
      widget.onTap!();
    } else if (widget is InkResponse) {
      widget.onTap!();
    }
  }

  /// FP-10: returns true if [target] is the render object a real pointer
  /// tap at [position] would actually reach — i.e. nothing else (a
  /// ModalBarrier, a loading overlay, an unrelated Stack sibling) is
  /// painted on top of it at that exact point.
  ///
  /// Uses the same `hitTestInView` call Flutter's own pointer dispatch
  /// makes internally (see `GestureBinding.handlePointerEvent`), but as a
  /// read-only query — no event is actually dispatched, so this has no
  /// side effects on the widget tree.
  /// Hit-test result at [position], relative to [target].
  /// `strict`: the target (or something inside it) is in the hit path.
  /// `related`: the deepest hit render object is the target, inside it, or an
  /// ancestor of it — i.e. NOT an unrelated widget sitting on top of it.
  /// Short description of what a hit test at [position] reaches, deepest first
  /// (render object types), for diagnosing "covered" warnings.
  String _hitPathDesc(Offset position) {
    try {
      final view = WidgetsBinding.instance.platformDispatcher.implicitView;
      if (view == null) return 'no view';
      final result = HitTestResult();
      GestureBinding.instance.hitTestInView(result, position, view.viewId);
      final names = <String>[];
      for (final e in result.path) {
        final t = e.target;
        if (t is RenderObject) names.add('${t.runtimeType}');
        if (names.length >= 5) break;
      }
      return names.isEmpty ? 'nothing' : names.join(' < ');
    } catch (_) {
      return 'unknown';
    }
  }

  /// Whether [r] or anything inside it takes pointers (a button's own InkWell under the matched button).
  bool _subtreeHandlesPointer(RenderObject r) {
    if (_handlesPointer(r)) return true;
    var found = false;
    r.visitChildren((c) {
      if (!found && _subtreeHandlesPointer(c)) found = true;
    });
    return found;
  }

  /// Whether an [IgnorePointer] that ignores cut off a handler of [r]'s own: one inside [r], or between [r] and the IgnorePointer (a
  /// button's InkWell). Only then is "it receives no taps" true; a passive label inside an IgnorePointer under a tile that takes the tap
  /// does receive it (issue #842).
  bool _ignoreCutsOwnHandler(RenderObject r) {
    var handlerBelow = _subtreeHandlesPointer(r);
    for (RenderObject? c = r; c != null; c = c.parent) {
      if (_handlesPointer(c)) handlerBelow = true;
      if (c is RenderIgnorePointer && c.ignoring && handlerBelow) return true;
    }
    return false;
  }

  bool _handlesPointer(RenderObject r) =>
      r is RenderPointerListener || r is RenderMouseRegion || r is RenderSemanticsGestureHandler;

  ({bool strict, bool related}) _hitState(RenderObject target, Offset position) {
    final view = WidgetsBinding.instance.platformDispatcher.implicitView;
    if (view == null) return (strict: true, related: true);
    final result = HitTestResult();
    GestureBinding.instance.hitTestInView(result, position, view.viewId);
    RenderObject? deepest;
    var strict = false;
    for (final entry in result.path) {
      final t = entry.target;
      if (t is! RenderObject) continue;
      deepest ??= t;
      for (RenderObject? c = t; c != null; c = c.parent) {
        if (identical(c, target)) strict = true;
      }
    }
    var related = deepest == null || strict;
    // A hit that stops at an ancestor is normal only when that ancestor is
    // something that handles taps (a parent GestureDetector/InkWell). Stopping
    // at a passive container or the root view means nothing received the tap
    // at that point (clipped away, off screen, under the keyboard).
    // A widget inside an IgnorePointer is skipped by the hit test, which then stops at whatever takes pointers below it, often a
    // scrollable's own listener around it. That is not a parent handling the tap when the IgnorePointer cut off a handler of the target's
    // own (in the target, or between it and the IgnorePointer: a button's InkWell): then the hit is unrelated (issue #842). A passive
    // label inside an IgnorePointer, under a parent GestureDetector that takes the tap, stays related.
    if (!related && _handlesPointer(deepest)) {
      var handlerBelow = _subtreeHandlesPointer(target);
      var ignoredOnTheWay = false;
      for (RenderObject? c = target; c != null; c = c.parent) {
        if (identical(c, deepest)) {
          related = !ignoredOnTheWay;
          break;
        }
        if (_handlesPointer(c)) handlerBelow = true;
        if (c is RenderIgnorePointer && c.ignoring && handlerBelow) ignoredOnTheWay = true;
      }
    }
    return (strict: strict, related: related);
  }

  bool _isTopmostAt(RenderObject target, Offset position) {
    final view = WidgetsBinding.instance.platformDispatcher.implicitView;
    if (view == null) return true; // no view to hit-test against — don't block
    final result = HitTestResult();
    GestureBinding.instance.hitTestInView(result, position, view.viewId);
    for (final entry in result.path) {
      RenderObject? candidate = entry.target is RenderObject ? entry.target as RenderObject : null;
      while (candidate != null) {
        if (identical(candidate, target)) return true;
        candidate = candidate.parent;
      }
    }
    return false;
  }

  Future<void> _doubleTap(Map<String, dynamic> sel) async {
    var element = await _resolveActionTarget(sel);
    if (await _keepClearOfKeyboard(element, 'double tap', sel)) element = await _resolveActionTarget(sel);
    final box = element.renderObject as RenderBox;
    final cover = await _coverageBefore(box);
    final g1 = await _createGesture(cover.point);
    await g1.up();
    await Future.delayed(const Duration(milliseconds: 50));
    final g2 = await _createGesture(cover.point);
    await g2.up();
    await _warnIfCoveredAndUnchanged('double tap', sel, cover);
  }

  Future<void> _longPress(Map<String, dynamic> sel) async {
    var element = await _resolveActionTarget(sel);
    if (await _keepClearOfKeyboard(element, 'long press', sel)) element = await _resolveActionTarget(sel);
    final box = element.renderObject as RenderBox;
    final cover = await _coverageBefore(box);
    final gesture = await _createGesture(cover.point);
    await Future.delayed(const Duration(milliseconds: 500));
    await gesture.up();
    await _warnIfCoveredAndUnchanged('long press', sel, cover);
  }

  /// Where a pointer action on [box] will land, and whether something unrelated to the target is on
  /// top there. An overlay that is still sliding in or out gets a moment to settle first, so a
  /// transient state is not reported (same rule as `tap`).
  Future<({Offset point, bool covered, String before})> _coverageBefore(RenderBox box) async {
    var point = box.localToGlobal(box.size.center(Offset.zero));
    for (var i = 0; i < 12 && box.attached; i++) {
      point = box.localToGlobal(box.size.center(Offset.zero));
      if (_hitState(box, point).related) break;
      await Future.delayed(const Duration(milliseconds: 50));
    }
    final covered = box.attached && !_hitState(box, point).related;
    return (point: point, covered: covered, before: covered ? _screenFingerprint() : '');
  }

  /// `tap`'s covered-target warning for `double tap` and `long press`: reported only when the
  /// action also changed nothing on screen (the hit test can be wrong about overlays).
  Future<void> _warnIfCoveredAndUnchanged(
    String verb,
    Map<String, dynamic> sel,
    ({Offset point, bool covered, String before}) cover,
  ) async {
    if (!cover.covered) return;
    for (var i = 0; i < 4; i++) {
      await Future.delayed(const Duration(milliseconds: 100));
      if (_screenFingerprint() != cover.before) return;
    }
    _tapWarning = '$verb target ${_selDesc(sel)} is covered by another widget at '
        '(${cover.point.dx.round()}, ${cover.point.dy.round()}); the $verb lands on whatever is on top '
        'and the screen did not change (topmost hit: ${_hitPathDesc(cover.point)})'
        '${_keyboardHint()}'
        '${_visibleHint()}';
  }

  // ---- Text input helpers ----

  /// True for the empty selector a bare `type "x"` / `clear` sends: no target was
  /// named, so the field that has focus is meant (not "the first text field").
  bool _isFocusSelector(Map<String, dynamic> sel) {
    final text = '${sel['text'] ?? ''}';
    final kind = '${sel['kind'] ?? ''}';
    return text.isEmpty && (kind.isEmpty || kind == 'text');
  }

  Future<void> _typeText(Map<String, dynamic> sel, String text) async {
    if (_isFocusSelector(sel)) {
      final focused = _findFocusedEditableTarget();
      if (focused == null) {
        throw ProbeError(ProbeError.widgetNotFound,
            'type: no text field has focus — tap the field first or use `type "..." into <field>`${_visibleHint()}');
      }
      // FP-279: inserted at the caret, as the keyboard and Maestro's inputText do, not written over the whole text: `erase 3 characters` and then
      // `type "XY"` leaves `abcdeXY`, not `XY`. A named field (`type "x" into #f`) still sets the whole text, as documented.
      await _typeInto(focused, text, replace: false);
      return;
    }
    // Find the nearest EditableText in the widget tree near the selector
    var element = await _resolveActionTarget(sel);
    if (await _keepClearOfKeyboard(element, 'type into', sel)) element = await _resolveActionTarget(sel);
    final editable = _findEditableTarget(element);
    if (editable != null) {
      // PT-04: focus the field the way a real tap would before typing into
      // it — matters when `type` is used without a preceding `tap`, and
      // keeps behaviour consistent with the same fix in _tap.
      editable.focusNode.requestFocus();
      await _typeInto(editable, text, replace: true);
    } else {
      // Fallback: tap to focus, then try to find any focused text field
      await _tap(sel);
      await Future.delayed(const Duration(milliseconds: 200));
      final focused = _findFocusedEditableTarget();
      if (focused != null) {
        await _typeInto(focused, text, replace: true);
      } else {
        throw ProbeError(ProbeError.widgetNotFound, 'No text field found for: ${_selDesc(sel)}');
      }
    }
  }

  /// FP-13: replace a field's text the way the platform keyboard does.
  ///
  /// `controller.text = ...` updates the controller (and its listeners) but
  /// never reaches the TextField's `onChanged`, `inputFormatters`, or a
  /// `Form`'s auto-validation — so a dialog that validates on `onChanged`
  /// (e.g. a "value above range" notice) never rebuilt after `type`.
  /// `EditableTextState.userUpdateTextEditingValue` is the entry point real
  /// text input uses, so the whole chain runs. Falls back to setting the
  /// controller value when the state isn't reachable (still notifies
  /// controller listeners, just not `onChanged`).
  void _enterText(_EditableTarget target, String text) {
    final value = TextEditingValue(
      text: text,
      selection: TextSelection.collapsed(offset: text.length),
    );
    final state = target.state;
    if (state != null && state.mounted) {
      state.userUpdateTextEditingValue(value, SelectionChangedCause.keyboard);
    } else {
      target.controller.value = value;
    }
  }

  /// `type`'s edit: all at once, or with `smooth` a few characters at a time at the caret, as a keyboard delivers them (so `onChanged` and
  /// the input formatters run once per piece). [replace] starts from an empty field, as a named `type "x" into #f` does.
  Future<void> _typeInto(_EditableTarget target, String text, {required bool replace}) async {
    if (!_smooth || text.isEmpty) {
      replace ? _enterText(target, text) : _insertText(target, text);
      return;
    }
    // Whole characters: an emoji or an accented letter is never cut in two.
    final chars = text.characters.toList();
    final size = (chars.length / _smoothKeyUpdates).ceil();
    final pieces = [for (var i = 0; i < chars.length; i += size) chars.skip(i).take(size).join()];
    if (!_sameInPieces(target, pieces, text, replace: replace)) {
      replace ? _enterText(target, text) : _insertText(target, text);
      return;
    }
    for (var i = 0; i < chars.length; i += size) {
      if (i > 0) {
        await Future.delayed(_smoothKey);
        if (target.state != null && !target.state!.mounted) {
          throw ProbeError(ProbeError.widgetNotFound,
              'type: the text field went away after $i of ${chars.length} characters (smooth typing enters them one by one)');
        }
      }
      final piece = chars.skip(i).take(size).join();
      replace && i == 0 ? _enterText(target, piece) : _insertText(target, piece);
    }
  }

  /// Whether [pieces] typed one after another end as [text] entered at once would. When they do not (a length limit that keeps the old
  /// value), smooth typing enters it at once. Asked before anything is typed: typing again afterwards would call `onChanged` twice.
  ///
  /// Only Flutter's own filtering and length limiting formatters are run here. Any other formatter may keep state between calls (mask
  /// formatters do), and running it outside real input would change what it types: its field gets the text at once.
  bool _sameInPieces(_EditableTarget target, List<String> pieces, String text, {required bool replace}) {
    final state = target.state;
    if (state == null || !state.mounted) return true;
    final formatters = state.widget.inputFormatters ?? const [];
    final builtIn = formatters.every(
        (f) => f.runtimeType == FilteringTextInputFormatter || f.runtimeType == LengthLimitingTextInputFormatter);
    if (!builtIn) return false;
    TextEditingValue format(TextEditingValue old, TextEditingValue next) =>
        old.text == next.text ? next : formatters.fold(next, (value, f) => f.formatEditUpdate(old, value));
    TextEditingValue whole(String t) => TextEditingValue(text: t, selection: TextSelection.collapsed(offset: t.length));

    final before = target.controller.value;
    var typed = before;
    for (var i = 0; i < pieces.length; i++) {
      typed = format(typed, replace && i == 0 ? whole(pieces[i]) : _inserted(typed, pieces[i]));
    }
    return typed.text == format(before, replace ? whole(text) : _inserted(before, text)).text;
  }

  /// [value] with [text] put in at its caret, over a selection; at the end when there is no caret.
  TextEditingValue _inserted(TextEditingValue value, String text) {
    final sel = value.selection;
    final start = sel.isValid ? sel.start : value.text.length;
    final end = sel.isValid ? sel.end : value.text.length;
    return TextEditingValue(
      text: value.text.replaceRange(start, end, text),
      selection: TextSelection.collapsed(offset: start + text.length),
    );
  }

  /// Inserts [text] at the cursor (replacing a selection) the way keyboard
  /// input does, unlike [_enterText] callers that replace the whole value.
  void _insertText(_EditableTarget target, String text) {
    final newValue = _inserted(target.controller.value, text);
    final state = target.state;
    if (state != null && state.mounted) {
      state.userUpdateTextEditingValue(newValue, SelectionChangedCause.keyboard);
    } else {
      target.controller.value = newValue;
    }
  }

  /// Presses one of the keys `press <key>` takes. Tab and the arrow keys move the focus the way the focus system does; escape
  /// leaves the focused field; backspace and space edit the focused text field. A key with nothing to act on warns, as press
  /// enter does, so a step is not silently ignored. A key the agent does not know is an error.
  void _pressKey(String key) {
    final focus = FocusManager.instance.primaryFocus;
    final target = _findFocusedEditableTarget();
    switch (key) {
      case 'tab':
        (focus ?? FocusManager.instance.rootScope).nextFocus();
        break;
      case 'escape':
        focus?.unfocus();
        break;
      case 'up':
      case 'down':
      case 'left':
      case 'right':
        const directions = {
          'up': TraversalDirection.up,
          'down': TraversalDirection.down,
          'left': TraversalDirection.left,
          'right': TraversalDirection.right,
        };
        if (!(focus?.focusInDirection(directions[key]!) ?? false)) {
          _tapWarning = 'press $key: nothing to move the focus to in that direction';
        }
        break;
      case 'backspace':
        if (target == null) {
          _tapWarning = 'press backspace: no text field has focus, nothing was deleted';
        } else {
          _deleteBeforeCaret(target);
        }
        break;
      case 'space':
        if (target == null) {
          _tapWarning = 'press space: no text field has focus, nothing was typed';
        } else {
          _insertText(target, ' ');
        }
        break;
      default:
        throw ProbeError(ProbeError.invalidParams,
            'press $key: not a key the agent presses (use tab, escape, backspace, space, up, down, left or right)');
    }
  }

  /// Deletes what Backspace deletes: the selection, or the character before the caret. At the start of the field it does
  /// nothing. The update goes through the field's own state, as [_insertText] does, so the change reaches onChanged.
  void _deleteBeforeCaret(_EditableTarget target) {
    final value = target.controller.value;
    final sel = value.selection;
    if (!sel.isValid) return;
    var start = sel.start;
    final end = sel.end;
    if (sel.isCollapsed) {
      if (start == 0) return;
      start -= 1;
      // A character outside the Basic Multilingual Plane is two code units: remove both, not half of one.
      if (start > 0 &&
          _isLowSurrogate(value.text.codeUnitAt(start)) &&
          _isHighSurrogate(value.text.codeUnitAt(start - 1))) {
        start -= 1;
      }
    }
    final newValue = TextEditingValue(
      text: value.text.replaceRange(start, end, ''),
      selection: TextSelection.collapsed(offset: start),
    );
    final state = target.state;
    if (state != null && state.mounted) {
      state.userUpdateTextEditingValue(newValue, SelectionChangedCause.keyboard);
    } else {
      target.controller.value = newValue;
    }
  }

  static bool _isHighSurrogate(int unit) => unit >= 0xD800 && unit <= 0xDBFF;

  static bool _isLowSurrogate(int unit) => unit >= 0xDC00 && unit <= 0xDFFF;

  /// Lets the frame an injected input caused run; a screen that animates
  /// forever must not stall a live-view interaction, so this never throws.
  Future<void> _settleBriefly() async {
    try {
      await _sync.waitForSettled(timeout: const Duration(seconds: 2));
    } on TimeoutException {
      // keep going: the input was delivered
    }
  }

  /// Walks up and down from an element to find the underlying EditableText's
  /// controller and FocusNode together. TextField/TextFormField don't expose
  /// their FocusNode directly (they create one internally if none is given),
  /// so unlike the old controller-only search, this always descends into the
  /// matched TextField/TextFormField to find its actual EditableText child —
  /// the one thing in the tree that genuinely owns the FocusNode a real tap
  /// would request focus on.
  _EditableTarget? _findEditableTarget(Element element) {
    _EditableTarget? result;
    void visit(Element e) {
      if (result != null) return;
      if (e.widget is EditableText) {
        result = _editableTargetOf(e);
        return;
      }
      e.visitChildren(visit);
    }

    Element? current = element;
    for (int i = 0; i < 20 && current != null; i++) {
      if (current.widget is EditableText) {
        return _editableTargetOf(current);
      }
      // TextField/TextFormField (and design-system wrappers around them)
      // always build an EditableText descendant — descend to find it.
      visit(current);
      if (result != null) return result;
      Element? parent;
      current.visitAncestorElements((ancestor) {
        parent = ancestor;
        return false;
      });
      current = parent;
    }
    return result;
  }

  _EditableTarget _editableTargetOf(Element e) {
    final w = e.widget as EditableText;
    final state = e is StatefulElement && e.state is EditableTextState ? e.state as EditableTextState : null;
    return _EditableTarget(
        w.controller, w.focusNode, state, _finder.isSecretEditable(e));
  }

  /// Finds any currently focused text field.
  _EditableTarget? _findFocusedEditableTarget() {
    _EditableTarget? result;
    _finder.walkTree((e) {
      if (result != null) return;
      if (e.widget is EditableText && (e.widget as EditableText).focusNode.hasFocus) {
        result = _editableTargetOf(e);
      }
    });
    return result;
  }

  Future<void> _clearText(Map<String, dynamic> sel) async {
    if (_isFocusSelector(sel)) {
      final focused = _findFocusedEditableTarget();
      if (focused == null) {
        throw ProbeError(ProbeError.widgetNotFound,
            'clear: no text field has focus — tap the field first or use `clear <field>`${_visibleHint()}');
      }
      _enterText(focused, '');
      return;
    }
    final element = await _resolveActionTarget(sel);
    final target = _findEditableTarget(element);
    if (target != null) {
      // Same path as `type` so onChanged fires for a cleared field too.
      _enterText(target, '');
    }
  }

  // ---- Assertions ----

  Future<void> _see(Map<String, dynamic> params) async {
    final negated = params['negated'] as bool? ?? false;
    final count = (params['count'] as num?)?.toInt() ?? 0;
    final check = params['check'] as String? ?? '';
    final checkVal = params['check_val'] as String? ?? '';
    final pattern = params['pattern'] as String? ?? '';

    // `see appearance dark|light`: the platform brightness, a fact about the device and not about a widget, so there is no selector.
    if (check == 'appearance') {
      _seeAppearance(checkVal, negated);
      return;
    }
    final sel = params['selector'] as Map<String, dynamic>;

    final elements = _finder.findElements(sel);

    final presenceCheck = check == 'filled' || check == 'empty';
    if (presenceCheck && pattern.isNotEmpty) {
      // The check says whether a field holds a character and never reads its text, so there is no text to match a pattern against.
      throw ProbeError(ProbeError.invalidParams,
          '"is $check" never reads the text of a field, so it cannot be combined with a pattern');
    }

    if (negated) {
      if (presenceCheck) {
        // A field that is not exactly one text field has no filled or empty state: letting "no reason" count as "not matching" would pass
        // `don't see #label is filled` silently, the way an obscured field would for a negated contains check.
        for (final e in elements) {
          final reason = _fieldStateProblem(e);
          if (reason != null) {
            throw ProbeError(ProbeError.assertFailed,
                '"${_selDesc(sel)}" $reason, so a negated "is $check" check cannot be evaluated');
          }
        }
      }
      // PT-04 (related fix): a state check suffix (e.g. "don't see #id is
      // focused") used to be silently ignored here — this branch returned
      // as soon as *any* element existed, regardless of whether it actually
      // satisfied the checked state. "don't see X in state Y" must fail
      // only when X exists *and* is in state Y; if X exists but isn't in
      // that state, the negation is correctly satisfied.
      // An obscured field's text is never read, so a negated contains check
      // cannot be evaluated on it. Fail here: letting "no reason" count as
      // "not matching" would pass the negation silently.
      if (check == 'contains' && elements.any((e) => _textOf(e) == null)) {
        throw ProbeError(
          ProbeError.assertFailed,
          '"${_selDesc(sel)}" is an obscured field, so a negated contains check cannot read its text',
        );
      }
      final matching = check.isEmpty
          ? elements
          : elements.where((e) => _stateCheckFailureReason(e, check, checkVal) == null).toList();
      if (matching.isNotEmpty) {
        final desc = check.isEmpty ? _selDesc(sel) : '${_selDesc(sel)} ($check)';
        throw ProbeError(
          ProbeError.assertFailed,
          'Expected NOT to see "$desc" but found ${matching.length} element(s)',
        );
      }
      return;
    }

    if (count > 0) {
      if (elements.length != count) {
        throw ProbeError(
          ProbeError.assertFailed,
          'Expected exactly $count "${_selDesc(sel)}" but found ${elements.length}',
        );
      }
      return;
    }

    if (elements.isEmpty) {
      if (pattern.isNotEmpty) {
        throw ProbeError(
          ProbeError.assertFailed,
          'No element matching pattern "$pattern"',
        );
      }
      throw ProbeError(
        ProbeError.assertFailed,
        'Expected to see "${_selDesc(sel)}" but it was not found${_secretNote()}',
      );
    }

    // State checks
    if (check.isNotEmpty && elements.isNotEmpty) {
      final reason = _stateCheckFailureReason(elements.first, check, checkVal);
      if (reason != null) {
        throw ProbeError(ProbeError.assertFailed, '"${_selDesc(sel)}" $reason');
      }
    }

    // `matching "<regex>"`: some matched widget's text must match. (The pattern
    // used to be received and never applied, so the assertion passed regardless.)
    if (pattern.isNotEmpty) {
      final RegExp re;
      try {
        re = RegExp(pattern);
      } on FormatException catch (e) {
        throw ProbeError(ProbeError.assertFailed, 'Invalid regular expression "$pattern": ${e.message}');
      }
      // An obscured field has no readable text (see _textOf): it cannot match,
      // and its text never reaches the message.
      final texts = elements.map(_textOf).whereType<String>().toList();
      if (!texts.any(re.hasMatch)) {
        if (texts.isEmpty) {
          throw ProbeError(
            ProbeError.assertFailed,
            '"${_selDesc(sel)}" found, but its text is hidden (obscured field), so it cannot match /$pattern/',
          );
        }
        final shown = texts.take(5).map((t) => '"$t"').join(', ');
        throw ProbeError(
          ProbeError.assertFailed,
          '"${_selDesc(sel)}" found, but none of its texts [$shown] matches /$pattern/',
        );
      }
    }
  }

  /// `see appearance dark|light`: whether the platform brightness (what the OS is set to, which `set appearance` changes) is [mode]. It is the
  /// platform's setting, not the theme the app draws with: an app that forces its own theme still answers with what the device is set to.
  void _seeAppearance(String mode, bool negated) {
    if (mode != 'dark' && mode != 'light') {
      throw ProbeError(ProbeError.invalidParams, 'see appearance takes dark or light, not "$mode"');
    }
    final actual =
        WidgetsBinding.instance.platformDispatcher.platformBrightness == Brightness.dark ? 'dark' : 'light';
    final matches = actual == mode;
    if (negated && matches) {
      throw ProbeError(ProbeError.assertFailed, 'Expected NOT to see appearance $mode but the device is in $actual mode');
    }
    if (!negated && !matches) {
      throw ProbeError(ProbeError.assertFailed, 'Expected appearance $mode but the device is in $actual mode');
    }
  }

  /// The text fields that [e] is or builds: [e] itself when it is an EditableText, else the EditableTexts below it. Only [e] and what is
  /// below it are looked at, never an ancestor or a sibling, so a label that sits next to a field is not mistaken for it.
  List<EditableText> _editablesAtOrBelow(Element e) {
    final found = <EditableText>[];
    void visit(Element x) {
      final w = x.widget;
      if (w is EditableText) {
        found.add(w);
        return;
      }
      x.visitChildren(visit);
    }

    visit(e);
    return found;
  }

  /// Why [e] has no filled or empty state, or null when it is exactly one text field. Used by `is filled` and `is empty`.
  String? _fieldStateProblem(Element e) {
    final n = _editablesAtOrBelow(e).length;
    if (n == 0) {
      return 'is not a text field (a TextField, TextFormField, CupertinoTextField or EditableText), so it is neither filled nor empty; name the field by its #id';
    }
    if (n > 1) {
      return 'holds $n text fields, so it cannot say which one is filled or empty; name one field by its #id';
    }
    return null;
  }

  /// Whether the one text field of [e] holds at least one character. Only the length is asked: the text is never returned, put in a
  /// message or sent, and an obscured (password) field is answered the same way, because nothing of its value leaves the device. Call it
  /// only when [_fieldStateProblem] is null.
  bool _fieldFilled(Element e) => _editablesAtOrBelow(e).single.controller.text.isNotEmpty;

  /// FP-279: why [element] is not in the state [state] a selector's state word asks for, or null when it is. It is `see ... is <state>` with one
  /// difference for `enabled` and `disabled`: a widget that is not a control the agent reads, by its class or its Semantics, and that sits in none, is in neither. `see "Plain" is
  /// enabled` passes for such a widget, since nothing disables it; a filter must not, or `tap "Save" enabled` would act on a plain label named Save,
  /// and `tap "Tapped: none" enabled` would pass on a Text.
  String? _stateFilterReason(Element element, String state) {
    if (state == 'enabled' || state == 'disabled') {
      final disabled = _isDisabled(element, controlOnly: true);
      if (disabled == null) return 'is not a control whose enabled state can be read';
      if (state == 'enabled') return disabled ? 'is disabled' : null;
      return disabled ? null : 'is enabled';
    }
    return _stateCheckFailureReason(element, state, '');
  }

  /// Evaluates a `see`/`don't see` state check ("enabled", "disabled",
  /// "contains", "focused", "filled", "empty") against [element]. Returns null if the state is
  /// satisfied, or a human-readable reason (for the error message, without
  /// the selector prefix) if it isn't. Shared by the positive and negated
  /// paths in [_see] so a negated state check ("don't see X is focused")
  /// evaluates the same state, instead of degrading to a bare existence
  /// check.
  String? _stateCheckFailureReason(Element element, String check, String checkVal) {
    switch (check) {
      case 'enabled':
      case 'disabled':
        final disabled = _isDisabled(element);
        if (disabled == null) _refuseUnreadControl(element, _enabledReadNames, check);
        if (check == 'enabled') return disabled! ? 'is disabled' : null;
        return disabled! ? null : 'is enabled';
      case 'contains':
        final text = _textOf(element);
        // An obscured field's text is never read, so nothing can be checked on it.
        if (text == null)
          return 'is an obscured field, so its text cannot be checked';
        if (!text.contains(checkVal)) return 'contains "$text", not "$checkVal"';
        return null;
      case 'filled':
      case 'empty':
        final problem = _fieldStateProblem(element);
        if (problem != null) return problem;
        final filled = _fieldFilled(element);
        if (check == 'filled') return filled ? null : 'is empty';
        return filled ? 'is filled' : null;
      case 'checked':
        // This case was missing: `is checked` fell through to the default and
        // passed for every widget, whatever its value.
        final checked = _checkedState(element);
        if (checked == null) {
          _refuseUnreadControl(element, _checkedReadNames, check);
          return 'is not a checkable control (Switch, Checkbox, Radio, their ListTile variants, FilterChip or ChoiceChip)';
        }
        return checked ? null : 'is not checked';
      case 'selected':
        final selected = _selectedState(element);
        if (selected == null) {
          return 'is not a selectable control (a tab, a navigation destination or rail item, a bottom navigation item, a choice, filter or input chip, '
              'or a list tile with a selected state)';
        }
        return selected ? null : 'is not selected';
      case 'focused':
        final focused = WidgetsBinding.instance.focusManager.primaryFocus;
        if (focused == null || !element.renderObject!.attached) {
          return 'does not have focus';
        }
        final focusedRenderObject = focused.context?.findRenderObject();
        // A selector almost always matches a composite widget like
        // TextField/TextFormField, not the EditableText it builds
        // internally — the actually-focused widget is a *descendant* of
        // the matched element, not an ancestor, so this only needs a direct
        // match plus a subtree walk.
        //
        // PT-12: this used to also walk *ancestors* looking for a match,
        // but that produces false positives for essentially any on-screen
        // element: once nothing more specific is focused (e.g. right after
        // FocusNode.unfocus()), Flutter falls back to the enclosing
        // ModalRoute's own FocusScopeNode holding primary focus — and that
        // scope is an ancestor of *every* widget on the current screen, so
        // the ancestor walk would report every one of them as "focused".
        // Found while verifying that `close keyboard` (PT-12) actually
        // removes focus: `don't see #field is focused` kept failing right
        // after a real unfocus() because of this ancestor false-positive.
        bool hasFocus = element.renderObject == focusedRenderObject;
        if (!hasFocus) {
          // Full subtree walk — covers widgets that nest EditableText
          // several levels deep (e.g. TextField -> InputDecorator -> ...
          // -> EditableText).
          void visit(Element e) {
            if (hasFocus) return;
            if (e.renderObject == focusedRenderObject) {
              hasFocus = true;
              return;
            }
            e.visitChildren(visit);
          }
          element.visitChildren(visit);
        }
        return hasFocus ? null : 'does not have focus';
      default:
        return null;
    }
  }

  // ---- Wait helpers ----

  Future<void> _wait(Map<String, dynamic> params) async {
    final kind = params['kind'] as String? ?? 'settled';
    final target = params['target'] as String? ?? '';
    final duration = (params['duration'] as num?)?.toDouble() ?? 0;
    final timeout = (params['timeout'] as num?)?.toDouble() ?? 30.0;
    final timeoutDur = Duration(milliseconds: (timeout * 1000).toInt());

    switch (kind) {
      case 'duration':
        await Future.delayed(Duration(milliseconds: (duration * 1000).toInt()));

      case 'appears':
        await _waitUntilVisible(target, timeoutDur,
            expect: true, pattern: params['pattern'] as String? ?? '', loose: params['loose'] == true);

      case 'disappears':
        await _waitUntilVisible(target, timeoutDur, expect: false, loose: params['loose'] == true);

      case 'animations':
        await _waitForAnimations(timeoutDur);

      case 'idle':
        // FP-13: `wait for idle` — route transitions finished AND the
        // triple-signal sync (frames, animations, HTTP) settled.
        await _waitForRouteTransitions(timeout: timeoutDur);
        await _sync.waitForSettled(timeout: timeoutDur);

      case 'page_load':
      case 'network_idle':
      case 'settled':
        await _sync.waitForSettled(timeout: timeoutDur);
    }
  }

  /// True while any mounted route is mid push/pop transition. A popped
  /// dialog or sheet stays in the tree (inactive, animation reversing) until
  /// its exit animation completes, and its modal barrier keeps absorbing
  /// pointer events for that whole time.
  ///
  /// Navigator keeps its route list private, so the routes are read from the
  /// scope each [ModalRoute] builds around its page (issue #852). A page need
  /// not be a `Scaffold` or a `Dialog` of `package:flutter/material.dart`.
  bool _routeTransitionInFlight() {
    var inFlight = false;
    _finder.walkTree((e) {
      if (inFlight) return;
      final status = probeScopeRoute(e.widget)?.animation?.status;
      if (status == AnimationStatus.forward || status == AnimationStatus.reverse) {
        inFlight = true;
      }
    });
    return inFlight;
  }

  Future<void> _waitForRouteTransitions({Duration timeout = const Duration(seconds: 2)}) async {
    if (!_routeTransitionInFlight()) return;
    final deadline = DateTime.now().add(timeout);
    while (DateTime.now().isBefore(deadline) && _routeTransitionInFlight()) {
      await Future.delayed(const Duration(milliseconds: 50));
    }
  }

  Future<void> _waitForAnimations(Duration timeout) async {
    final deadline = DateTime.now().add(timeout);
    while (DateTime.now().isBefore(deadline)) {
      final hasFrame = WidgetsBinding.instance.hasScheduledFrame;
      if (!hasFrame) return;
      await Future.delayed(const Duration(milliseconds: 50));
    }
    throw ProbeError(ProbeError.timeout, 'Timed out waiting for animations to finish');
  }

  Future<void> _waitUntilVisible(String text, Duration timeout,
      {required bool expect, String pattern = '', bool loose = false}) async {
    // PT-06: WaitStep carries only a raw target string, not a selector kind
    // (unlike Selector/SelectorParam used by tap/type), so an id target must
    // be detected from its '#' prefix here — this previously always built a
    // *text* selector regardless, meaning `wait until #my_button appears`
    // searched for a widget whose visible text literally read "#my_button"
    // and could never match, timing out on indisputably-mounted, visible
    // widgets (icon buttons and other non-text elements) every time. Mirrors
    // the same '#'-prefix check runConditional already uses for `if` steps.
    final sel = text.startsWith('#')
        ? {'kind': 'id', 'text': text}
        : {'kind': 'text', 'text': text, if (loose) 'loose': true};
    RegExp? re;
    if (pattern.isNotEmpty) {
      try {
        re = RegExp(pattern);
      } on FormatException catch (e) {
        throw ProbeError(ProbeError.assertFailed, 'Invalid regular expression "$pattern": ${e.message}');
      }
    }
    final deadline = DateTime.now().add(timeout);
    while (DateTime.now().isBefore(deadline)) {
      final elements = _finder.findElements(sel);
      // `appears matching "<re>"`: the text must also match the expression
      // (substring selectors alone cannot say "exactly 0 ml").
      // An obscured field has no readable text, so it cannot satisfy a pattern.
      final found = re == null
          ? elements.isNotEmpty
          : elements.any((e) {
              final text = _textOf(e);
              return text != null && re!.hasMatch(text);
            });
      if (found == expect) return;
      await Future.delayed(const Duration(milliseconds: 100));
      await _sync.waitForSettled(timeout: const Duration(seconds: 1));
    }
    final desc = expect ? 'appear' : 'disappear';
    throw ProbeError(
      ProbeError.timeout,
      'Timed out waiting for "$text" to $desc${pattern.isEmpty ? '' : ' matching /$pattern/'}${_visibleHint()}',
    );
  }

  // ---- Gesture helpers ----

  /// [percent] is how far the swipe travels, as a percent of the element or the screen. 0 is the default, 50. The parser
  /// refuses anything outside 1 to 100; the agent clamps it again rather than trust the wire.
  /// [startPercent] is where it starts, see [swipeStart]. 0 is the centre, the default.
  Future<void> _swipe(String direction, Map<String, dynamic>? sel, {int percent = 0, int startPercent = 0}) async {
    final fraction = swipeFraction(percent);
    Offset center;
    Offset origin = Offset.zero;
    Size size;

    if (sel != null) {
      final element = _requireElement(sel);
      final box = element.renderObject as RenderBox;
      center = box.localToGlobal(box.size.center(Offset.zero));
      origin = box.localToGlobal(Offset.zero);
      size = box.size;
    } else {
      final view = WidgetsBinding.instance.platformDispatcher.implicitView;
      final viewSize = view != null
          ? Size(view.physicalSize.width / view.devicePixelRatio,
                 view.physicalSize.height / view.devicePixelRatio)
          : const Size(390, 844); // fallback
      center = Offset(viewSize.width / 2, viewSize.height / 2);
      size = viewSize;
    }

    final delta = swipeDelta(direction, size, fraction);
    // A swipe with a start begins that far in from its edge; without one it begins at the centre, as it always has.
    final start = startPercent > 0 ? swipeStart(direction, origin, size, startPercent) : center;

    // PT-03: a single giant PointerMoveEvent covering the whole delta in one
    // jump can fail to register as a scroll at all — reproduced against a
    // real iOS simulator (Settings screen: 8 single-jump `scroll down` calls
    // produced zero movement; the same gesture split into incremental steps,
    // matching how a real touch/drag is delivered, scrolled correctly).
    // Likely cause: gesture-arena resolution (and scroll physics, which
    // apply delta per pointer-move event) expect a sequence of small moves
    // building up displacement, not one large jump.
    final gesture = await _createGesture(start);
    // The opening moves are a tenth of the travel each, as many as it takes to be recognized (up to 36 logical pixels of slop) and one
    // more. A tappable row takes the first move to win the gesture from its tap, and iOS and macOS scroll physics then cut a first
    // applied move shorter than 24 logical pixels down to a few, so eighteen equal moves fell short.
    final tenth = delta / 10;
    final opening = tenth.distance > 0 ? math.min(10, (36 / tenth.distance).ceil() + 1) : 10;
    await _travel(gesture, delta, step: tenth, opening: opening);
    await gesture.up();
  }

  /// Moves [gesture] by [delta] in [_gestureSteps] moves, one every [_frame], then holds it still; the lift is the caller's. Each move is
  /// stamped with its time, so what reads the events sees a finger's pace and not a move that took no time at all.
  ///
  /// The first [opening] moves are [step] each; the others share what is left of [delta].
  Future<void> _travel(_ProbeGesture gesture, Offset delta, {required Offset step, required int opening}) async {
    final rest = (delta - step * opening.toDouble()) / (_gestureSteps - opening).toDouble();
    for (var i = 1; i <= _gestureSteps; i++) {
      await Future.delayed(_frame);
      await gesture.moveBy(i <= opening ? step : rest, timeStamp: _frame * i);
    }
    await Future.delayed(_rest);
    gesture.rested(_rest);
  }

  Future<void> _scroll(String direction, Map<String, dynamic>? sel, {ScrollableState? resolved, bool settleKeyboard = true}) async {
    if (settleKeyboard) await _waitForKeyboardToSettle();
    // PT-15: `scroll`'s job is "reveal more content," unlike `swipe`, which
    // tests a real gesture interaction (swipe-to-dismiss, swipe-to-refresh,
    // etc.) — it doesn't need to go through the gesture arena at all.
    // Simulating scroll as a pointer drag (like swipe does) meant it had to
    // *win* the arena against any competing recognizer along the way, and a
    // `Dismissible`-wrapped row's horizontal drag recognizer could still
    // intercept it even with an axis-pure delta — reproduced against a real
    // iOS simulator (a 50-item list with `Dismissible` rows never scrolled
    // past the first screen, while the same verb worked fine on a plain
    // list). Driving the nearest Scrollable's own ScrollPosition directly
    // sidesteps gesture-arena competition entirely.
    final scrollable = (resolved != null && resolved.mounted) ? resolved : _findScrollable(sel);
    if (scrollable == null) {
      // No Scrollable found (e.g. a custom scroll implementation that
      // doesn't use the standard widget) — fall back to the old
      // gesture-based approach.
      await _swipe(direction, sel);
      return;
    }

    final position = scrollable.position;
    // Matches _swipe's verb semantics: 'down'/'right' increase the scroll
    // offset (reveal later content); 'up'/'left' decrease it.
    final towardsStart = direction == 'up' || direction == 'left';

    // One half-viewport step from where the position is now; returns the offset it started from.
    Future<double> step() async {
      final extent = position.viewportDimension * 0.5;
      final from = position.pixels;
      final target = (from + (towardsStart ? -extent : extent)).clamp(position.minScrollExtent, position.maxScrollExtent);
      // jumpTo (not animateTo) — there's no user-facing transition to make
      // smooth here, and animateTo's Future only resolves once its animation
      // ticks to completion, which needs real frame scheduling that a test
      // harness driving this through dispatch() won't naturally provide.
      //
      // jumpTo schedules a frame but returns before it runs — the RPC
      // dispatcher's own _sync.waitForSettled() call right after this returns
      // isn't enough on its own to guarantee that frame has actually happened
      // yet (schedulerPhase can still read idle in the gap between
      // "requested" and "started"), so a rapid sequence of scroll calls could
      // race ahead of the ListView actually rebuilding to reveal newly
      // visible rows. Wait for the frame explicitly here instead.
      if (_smooth) {
        // An app whose tickers are muted never finishes an animation: jump there after a second instead of hanging the step.
        await position
            .animateTo(target, duration: _smoothScroll, curve: Curves.easeInOut)
            .timeout(const Duration(seconds: 1), onTimeout: () => position.jumpTo(target));
      } else {
        position.jumpTo(target);
      }
      await WidgetsBinding.instance.endOfFrame;
      return from;
    }

    final viewportBefore = position.viewportDimension;
    final from = await step();
    // FP-279: the viewport changed size under the step (the on-screen keyboard coming up shrinks it) and the position moved the wrong way: the focused
    // field keeps its caret on screen as the view shrinks around it, which undoes the step. The keyboard's animation starts after the step that opened
    // it has returned, so the inset can still read 0 when the scroll arrives and no wait up front sees it. Wait for the viewport to stop changing and
    // step again from where it is. A step that moved the right way, or in a view of constant size, is left as it is.
    final movedWrongWay = towardsStart ? position.pixels > from + 0.5 : position.pixels < from - 0.5;
    if (movedWrongWay || position.viewportDimension != viewportBefore) {
      await _waitForViewportToSettle(position);
      await step();
    }
  }

  /// FP-279: the looks of 50 ms the viewport waits of one scroll step may still spend (a `scroll until` shares them across its steps, so a view that never
  /// stops changing costs two seconds in all, not two seconds a step). Filled at the start of each scroll request.
  int _settleLooksLeft = 40;

  /// FP-279: waits until the viewport of [position] has had the same size on three looks 50 ms apart (two seconds in all, see [_settleLooksLeft]).
  Future<void> _waitForViewportToSettle(ScrollPosition position) async {
    var last = position.viewportDimension;
    var stable = 0;
    while (_settleLooksLeft > 0 && stable < 3) {
      _settleLooksLeft--;
      await Future.delayed(const Duration(milliseconds: 50));
      final now = position.viewportDimension;
      stable = now == last ? stable + 1 : 0;
      last = now;
    }
  }

  /// FP-13: `scroll <dir> until "X" appears` — scrollIntoView for lazily
  /// built lists. Scrolls half a viewport at a time (rows outside the viewport
  /// aren't built, so the target only exists once enough has been scrolled),
  /// and once found brings it fully on screen: the finder also matches rows
  /// in the list's cache extent, which are mounted but still off-screen.
  /// Stops early when the list can't move any further.
  Future<void> _scrollUntil(
    String direction,
    Map<String, dynamic>? sel,
    Map<String, dynamic> until,
  ) async {
    const maxScrolls = 25;
    var atEnd = false;
    // Resolve the scrollable once, from the anchor while it is on screen: the
    // anchor ("Last 30 Days" heading) scrolls away with the content, and
    // re-resolving it every step then fails with "widget not found".
    var scrollable = _findScrollable(sel);
    // FP-279: a keyboard that is still sliding in pushes every scroll step back (see _waitForKeyboardToSettle); once is enough for the loop.
    await _waitForKeyboardToSettle();
    for (var i = 0; ; i++) {
      final found = _finder.findElements(until);
      if (found.isNotEmpty) {
        await Scrollable.ensureVisible(
          found.first,
          alignment: 0.5,
          duration: Duration.zero,
        );
        await WidgetsBinding.instance.endOfFrame;
        return;
      }
      if (atEnd || i >= maxScrolls) break;
      if (scrollable != null && !scrollable.mounted) scrollable = null;
      scrollable ??= _findScrollable(sel);
      final before = scrollable?.position.pixels;
      await _scroll(direction, sel, resolved: scrollable, settleKeyboard: false);
      final after = (scrollable != null && scrollable.mounted ? scrollable : _findScrollable(sel))?.position.pixels;
      // Can't move: check once more (the last scroll may have built rows)
      // and then give up instead of burning the remaining attempts.
      if (before != null && before == after) atEnd = true;
    }
    throw ProbeError(
      ProbeError.widgetNotFound,
      'scroll $direction until ${_selDesc(until)}: not found after scrolling'
      ' (`scroll down` reveals later content, `scroll up` earlier content)'
      '${_visibleHint()}',
    );
  }

  /// Finds the Scrollable most relevant to a scroll verb: if [sel] resolves
  /// to an element, the nearest enclosing Scrollable (walking up), or —
  /// since a selector commonly targets the list widget itself rather than a
  /// descendant inside it — the nearest one in its own subtree. With no
  /// selector, the first Scrollable belonging to the current (topmost)
  /// route, matching the route-awareness the rest of the finder already
  /// applies (see ProbeFinder._isVisible).
  ScrollableState? _findScrollable(Map<String, dynamic>? sel) {
    if (sel != null) {
      final element = _requireElement(sel);
      final ancestor = Scrollable.maybeOf(element);
      if (ancestor != null) return ancestor;
      ScrollableState? descendant;
      void visit(Element e) {
        if (descendant != null) return;
        if (e is StatefulElement && e.state is ScrollableState) {
          descendant = e.state as ScrollableState;
          return;
        }
        e.visitChildren(visit);
      }
      element.visitChildren(visit);
      return descendant;
    }

    // No selector: several Scrollables can exist on one screen (e.g. a
    // TextField's own internal cursor-scrolling Scrollable, alongside the
    // actual content list) — the first one found in tree order isn't
    // necessarily the one a bare `scroll down` should mean. Pick the one
    // with the largest viewport area instead, since that's virtually always
    // the main scrolling content, not an incidental one inside some other
    // widget.
    //
    // FP-16: "largest" alone can pick a scrollable the user cannot see — an
    // IndexedStack (tabs kept alive) lays out every child but only paints and
    // hit-tests the selected one, so a hidden tab's list can be first in tree
    // order and the same size as the visible one, and `scroll down` then moves
    // nothing on screen. Prefer a scrollable that actually receives touches at
    // its own center; fall back to the largest of all if none does.
    // Rank: a scrollable that can actually be scrolled by the user (extent > 0 and physics that
    // accepts user input) beats one that cannot — a PageView with NeverScrollableScrollPhysics is
    // the biggest scrollable on its screen but never moves, while the page inside it does — then
    // one that receives touches at its center, then the largest.
    ScrollableState? best;
    var bestRank = -1;
    var bestArea = 0.0;
    void visit(Element e) {
      if (probeRouteOf(e)?.isCurrent == false) return;
      if (e is StatefulElement && e.state is ScrollableState) {
        final state = e.state as ScrollableState;
        final box = state.context.findRenderObject();
        if (box is RenderBox && box.hasSize) {
          final area = box.size.width * box.size.height;
          var rank = 0;
          try {
            final pos = state.position;
            final extent = pos.maxScrollExtent - pos.minScrollExtent;
            if (extent > 1.0 && pos.physics.shouldAcceptUserOffset(pos)) rank += 2;
          } catch (_) {
            // position not ready: treat as scrollable-unknown (rank unchanged)
          }
          if (box.attached && _isTopmostAt(box, box.localToGlobal(box.size.center(Offset.zero)))) rank += 1;
          if (rank > bestRank || (rank == bestRank && area > bestArea)) {
            bestRank = rank;
            bestArea = area;
            best = state;
          }
        }
      }
      // An IndexedStack lays out every page but shows one: a list on another page is not on screen (a short list on the shown page
      // ranks below a long one on a page that is not shown, so the rank alone does not skip it).
      final shown = probeIndexedStackShown(e);
      var position = 0;
      e.visitChildren((c) {
        if (shown == null || position == shown) visit(c);
        position++;
      });
    }
    WidgetsBinding.instance.rootElement?.visitChildren(visit);
    return best;
  }

  Future<void> _drag(
    Map<String, dynamic> fromSel,
    Map<String, dynamic> toSel,
  ) async {
    final fromEl = _requireElement(fromSel);
    final toEl = _requireElement(toSel);
    final fromBox = fromEl.renderObject as RenderBox;
    final toBox = toEl.renderObject as RenderBox;
    final from = fromBox.localToGlobal(fromBox.size.center(Offset.zero));
    final to = toBox.localToGlobal(toBox.size.center(Offset.zero));

    final gesture = await _createGesture(from);
    // `drag` used to be one move: its first move stays long enough (25 logical pixels, or the whole of a shorter drag) that iOS and
    // macOS scroll physics do not cut it.
    final delta = to - from;
    final first = delta.distance > 0 ? delta * (math.min(delta.distance, math.max(delta.distance / 10, 25)) / delta.distance) : delta;
    await _travel(gesture, delta, step: first, opening: 1);
    await gesture.up();
  }

  // ---- Device actions ----

  Future<void> _deviceAction(String action, String value) async {
    switch (action) {
      case 'press_key':
        _pressKey(value);
        break;
      case 'go_back':
        final nav = _navigator;
        if (nav != null && nav.canPop()) {
          nav.pop();
        } else {
          // At the root route the system Back would leave the app (Android),
          // killing the agent mid-test: every later step then fails with a
          // lost connection. A test saying "go back" never means that — use
          // "close the app" for it — so report it instead of exiting.
          _tapWarning = 'go back: already at the root route, nothing to go back to; '
              'the app was not closed (use "close the app" to leave it)';
        }
      case 'press_enter':
        // The keyboard's action key (done / go / search / send / next) on the
        // focused text field — what Maestro's `pressKey: Enter` does.
        final focus = FocusManager.instance.primaryFocus?.context;
        EditableTextState? editable;
        if (focus != null) {
          if (focus is StatefulElement && focus.state is EditableTextState) {
            editable = focus.state as EditableTextState;
          } else {
            editable = focus.findAncestorStateOfType<EditableTextState>();
          }
        }
        if (editable == null) {
          _tapWarning = 'press enter: no text field has focus, nothing was submitted';
        } else {
          final w = editable.widget;
          editable.performAction(w.textInputAction ??
              (w.maxLines == 1 ? TextInputAction.done : TextInputAction.newline));
        }
      case 'close':
        // PT-12: `close keyboard`/`close the app` (parser.VerbClose) both
        // dispatch here with action='close' — this case never existed, so
        // both were a silent no-op regardless of `value`. For keyboard
        // dismissal specifically, unfocus the current FocusNode directly in
        // the Flutter widget tree rather than an OS-level gesture — the
        // suggested fix in PT-12 to avoid colliding with iOS's Back-swipe
        // gesture recognition, and it also never depends on hit-testing a
        // particular screen location the way a gesture would.
        if (value == 'keyboard') {
          FocusManager.instance.primaryFocus?.unfocus();
        } else {
          await SystemNavigator.pop();
        }
      case 'rotate':
      case 'shake':
      case 'toggle':
        // FP-248: these three used to be `break` and answered ok, so a step that rotated, shook or toggled nothing
        // passed. The agent runs inside the app and cannot turn or shake the device, and `toggle` is a tap the CLI
        // sends itself. The CLI performs rotate and shake from the host (adb, the Simulator app); an action that
        // still reaches the agent has no host to do it, so it fails and says why.
        throw ProbeError(ProbeError.invalidParams, unsupportedDeviceActionMessage(action, defaultTargetPlatform.name));
      default:
        // An action this agent does not know is an error, not a pass: the CLI would otherwise report the step done
        // without anything having happened. The CLI only sends actions listed above, so this is not reached by one.
        throw ProbeError(ProbeError.invalidParams,
            'unknown device action "$action": this probe_agent does not support it; update probe_agent');
    }
  }

  /// The error text for a device action the agent cannot perform from inside the app (FP-248): it names the action and the
  /// platform, and says who can do it instead. Public so a test can check the wording without a device.
  static String unsupportedDeviceActionMessage(String action, String platform) {
    final how = switch (action) {
      'rotate' => 'turning the screen is done by the probe CLI from the host (adb on Android, the Simulator app on an iOS simulator)',
      'shake' => 'shaking is done by the probe CLI from the host (the emulator sensor on an Android emulator, the Simulator app on an iOS simulator)',
      _ => 'a toggle is a tap, which the probe CLI sends itself',
    };
    return '$action is not supported on $platform by the agent: $how. It reaches the agent only when the CLI runs '
        'without a device (cloud mode) or on a physical device it cannot reach; run the step on an emulator or simulator.';
  }

  // ---- Screenshot ----

  /// True when the last [_screenshot] captured at the requested scale itself (see [_captureViaRepaintBoundary]).
  bool _lastShotScaled = false;

  Future<String> _screenshot(String name, {double scale = 1.0}) async {
    _lastShotScaled = false;
    // Wait for the latest frame to be fully rendered before capturing.
    await WidgetsBinding.instance.endOfFrame;

    // Primary path: RenderRepaintBoundary.toImage() — works on both Skia and
    // Impeller. OffsetLayer.toImage() returns a GPU-backed texture on Impeller
    // where toByteData(png) returns null, so we can't rely on it for iOS.
    // Right after a route push or a rebuild a RenderRepaintBoundary can still need paint, and
    // toImage asserts `!debugNeedsPaint` in debug builds. Let the pending frame paint and try
    // again (bounded) instead of failing the step.
    Uint8List? pngBytes;
    for (var attempt = 0;; attempt++) {
      try {
        pngBytes = await _captureViaRepaintBoundary(scale) ?? await _captureViaLayer();
        break;
      } on AssertionError {
        // FlutterError is an AssertionError subtype too
        if (attempt >= 12) rethrow;
      }
      await Future<void>.delayed(const Duration(milliseconds: 100));
      WidgetsBinding.instance.scheduleFrame();
      await WidgetsBinding.instance.endOfFrame;
    }
    if (pngBytes == null) {
      throw ProbeError(ProbeError.internalError, 'Screenshot capture failed: no renderable surface');
    }

    final dir = '${Directory.systemTemp.path}/probe_screenshots';
    final path = '$dir/${name}_${DateTime.now().millisecondsSinceEpoch}.png';
    final file = File(path);
    await file.parent.create(recursive: true);
    await file.writeAsBytes(pngBytes);
    return path;
  }

  /// Finds the largest [RenderRepaintBoundary] in the widget tree and captures
  /// it. Impeller explicitly supports this path, unlike [OffsetLayer.toImage].
  Future<Uint8List?> _captureViaRepaintBoundary([double scale = 1.0]) async {
    RenderRepaintBoundary? best;
    double bestArea = 0;

    void visit(Element element) {
      // PT-16: Navigator keeps previous routes mounted underneath the
      // current one, and both a pushed route and the one beneath it
      // typically produce a same-size, screen-sized RepaintBoundary — the
      // strict `area > bestArea` comparison below then keeps whichever one
      // is visited first (the previous route, in Overlay insertion order),
      // silently capturing stale content instead of the current screen.
      // Skip anything belonging to a route that isn't current, mirroring
      // ProbeFinder's own route-awareness fix (PT-03).
      if (probeRouteOf(element)?.isCurrent == false) return;
      final ro = element.renderObject;
      if (ro is RenderRepaintBoundary) {
        final area = ro.size.width * ro.size.height;
        if (area > bestArea && ro.size.width > 50) {
          bestArea = area;
          best = ro;
        }
      }
      element.visitChildren(visit);
    }

    WidgetsBinding.instance.rootElement?.visitChildren(visit);
    if (best == null) return null;

    final views = RendererBinding.instance.renderViews;
    final pixelRatio = views.isNotEmpty
        ? views.first.flutterView.devicePixelRatio
        : ui.PlatformDispatcher.instance.views.first.devicePixelRatio;
    final image = await best!.toImage(pixelRatio: pixelRatio * scale);
    final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
    final out = bytes?.buffer.asUint8List();
    if (out != null) _lastShotScaled = true;
    return out;
  }

  /// Fallback capture using the root [OffsetLayer]. Works on Skia; may return
  /// null on Impeller if the GPU texture can't be read back to CPU memory.
  Future<Uint8List?> _captureViaLayer() async {
    // ignore: deprecated_member_use
    final renderView = WidgetsBinding.instance.renderView;
    // ignore: invalid_use_of_protected_member
    final layer = renderView.layer;
    if (layer == null || layer is! OffsetLayer) return null;
    final image = await layer.toImage(renderView.paintBounds, pixelRatio: 2.0);
    final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
    return bytes?.buffer.asUint8List();
  }

  // ---- Open link ----

  Future<void> _openLink(String url) async {
    const channel = MethodChannel('plugins.flutter.io/url_launcher');
    try {
      await channel.invokeMethod<bool>('launch', {
        'url': url,
        'useSafariVC': false,
        'useWebView': false,
        'enableJavaScript': false,
        'enableDomStorage': false,
        'universalLinksOnly': false,
        'headers': <String, String>{},
      });
    } catch (_) {
      // Fallback: record the launch intent so verify_browser can confirm it
      _externalUrlLaunches.add(url);
    }
  }

  // ---- Widget tree dump ----

  String _dumpWidgetTree() {
    final buffer = StringBuffer();
    WidgetsBinding.instance.rootElement?.visitChildren((e) {
      _dumpElement(e, buffer, 0);
    });
    return buffer.toString();
  }

  void _dumpElement(Element e, StringBuffer buf, int depth) {
    buf.writeln('${'  ' * depth}${e.widget.runtimeType}(key=${e.widget.key})');
    e.visitChildren((child) => _dumpElement(child, buf, depth + 1));
  }

  // ---- Mock registration ----

  void _registerMock(Map<String, dynamic> params) {
    final method = (params['method'] as String? ?? '').toUpperCase();
    final path = params['path'] as String;
    final status = (params['status'] as num?)?.toInt() ?? 200;
    final body = params['body'] as String? ?? '';
    _mocks['$method:$path'] = {'status': status, 'body': body};
    ProbeHttpLog.instance.addMock(ProbeMock(
      method: method,
      pattern: path,
      status: status,
      body: body,
      headers: (params['headers'] as Map?)?.map((k, v) => MapEntry('$k', '$v')) ?? const {},
      delayMs: (params['delay_ms'] as num?)?.toInt() ?? 0,
      fail: params['fail'] == true,
    ));
  }

  /// `probe.http_log`: finished exchanges matching {method, pattern} with seq > since.
  /// {last: true} returns only the newest match, {count_only: true} no entries.
  Map<String, dynamic> _httpLog(Map<String, dynamic> params) {
    final log = ProbeHttpLog.instance;
    var found = log.query(
      method: params['method'] as String? ?? '',
      pattern: params['pattern'] as String? ?? '',
      since: (params['since'] as num?)?.toInt() ?? 0,
    );
    final count = found.length;
    if (params['last'] == true && found.isNotEmpty) found = [found.last];
    if (params['count_only'] == true) found = const [];
    return {
      'epoch': log.epoch,
      'latest': log.latest,
      'count': count,
      'entries': [for (final e in found) e.toJson(bodies: params['no_bodies'] != true)],
    };
  }

  /// Returns a mock response if one is registered, else null.
  Map<String, dynamic>? mockFor(String method, String path) =>
      _mocks['${method.toUpperCase()}:$path'];

  // ---- Internal helpers ----

  /// The target of an action (tap, long press, type, ...). A widget that is built but outside
  /// the screen (a chip at the far end of a horizontal list, a row below the fold in a lazily
  /// built list) is scrolled into view first, as a user would: assertions do not see such a
  /// widget, but the action should not fail on it.
  Future<Element> _resolveActionTarget(Map<String, dynamic> sel) async {
    if (_finder.findElements(sel).isEmpty) {
      final off = _finder.findElementsIncludingOffScreen(sel);
      if (off.isNotEmpty) {
        try {
          await Scrollable.ensureVisible(off.first, duration: Duration.zero, alignment: 0.5);
          WidgetsBinding.instance.scheduleFrame();
          await WidgetsBinding.instance.endOfFrame;
          await _sync.waitForSettled(timeout: const Duration(seconds: 1));
        } catch (_) {
          // no scrollable ancestor: fall through to the not-found error
        }
      }
    }
    return _requireElement(sel);
  }

  Element _requireElement(Map<String, dynamic> sel) {
    final elements = _finder.findElements(sel);
    if (elements.isEmpty) {
      throw ProbeError(
        ProbeError.widgetNotFound,
        'Widget not found: ${_selDesc(sel)}${_stateHint(sel)}${_visibleHint()}',
      );
    }
    return elements.first;
  }

  /// " — an obscured field's value is never searched" when an obscured field is on screen, whatever was asked: a failure message must not tell whether the
  /// asked text would have matched the value. Empty otherwise, and when the screen cannot be read.
  String _secretNote() {
    try {
      return _finder.hasSecretField() ? " — an obscured field's value is never searched" : '';
    } catch (_) {
      return '';
    }
  }

  /// FP-13: " — visible: texts [...] keys [...]" suffix for failure messages,
  /// so a failed step says what the screen actually showed instead of only
  /// what was missing. Empty if the summary itself can't be built.
  String _visibleHint() {
    try {
      final s = _finder.visibleSummary(max: 15);
      final texts = s['texts']!;
      final keys = s['keys']!;
      final secret = _secretNote();
      if (texts.isEmpty && keys.isEmpty) return secret;
      // Not cut: the CLI masks resolved values before it prints, and a cut could print the start of one.
      String fmt(List<String> l) => l.map((v) => '"$v"').join(', ');
      return ' — visible texts: [${fmt(texts)}], keys: [${fmt(keys)}]$secret';
    } catch (_) {
      return '';
    }
  }

  String _selDesc(Map<String, dynamic> sel) {
    final kind = sel['kind'] ?? 'text';
    final text = '${sel['text'] ?? ''}';
    final state = sel['state_filter'] as String? ?? '';
    final suffix = state.isEmpty ? '' : ' $state';
    // An id selector's text already carries its leading '#' ("#settings_screen"):
    // show it once, as written in the test, not as id("#settings_screen").
    if (kind == 'id') return '${text.startsWith('#') ? text : '#$text'}$suffix';
    final mode = sel['match'] as String? ?? '';
    return '$kind(${mode.isEmpty ? '' : '$mode '}"$text")$suffix';
  }

  /// FP-259: for a selector with a state filter that found nothing, how many widgets the selector names without the state, so a failed
  /// `tap "Save" enabled` says that "Save" is on screen but is not enabled. Empty for a selector without a state, and when nothing matches anyway.
  String _stateHint(Map<String, dynamic> sel) {
    final state = sel['state_filter'] as String? ?? '';
    if (state.isEmpty) return '';
    try {
      final without = Map<String, dynamic>.of(sel)..remove('state_filter');
      final n = _finder.findElements(without).length;
      if (n == 0) return '';
      return ' — $n widget${n == 1 ? '' : 's'} match${n == 1 ? 'es' : ''} the selector, none of them is $state';
    } catch (_) {
      return '';
    }
  }

  /// The on/off value of the checkable control a selector matched: the element
  /// itself, a control nested inside it (a SwitchListTile builds a Switch), or the
  /// control that encloses it (the Text label of a tile). null = not checkable.
  ///
  /// What it holds follows the rule of [_isDisabled] (issue #865): the first checkable on each branch counts. When they agree, that is the
  /// answer; when they disagree (a checked and an unchecked box in a `Row`), the step refuses rather than pick by tree order. It refuses too when one
  /// of them cannot be read: a lookalike of another library whose Semantics do not say (null here, [_refuseUnreadControl] gives the error), or a
  /// radio whose group is not found.
  ///
  /// A control of another library is read from the Semantics it builds ([controlSaysChecked], issue #852), and a widget with no control the agent
  /// knows by class or by name from the Semantics on it, below it or above it ([_semanticFallback]).
  bool? _checkedState(Element e) {
    bool? own(Element el) {
      final w = el.widget;
      if (w is Switch) return w.value;
      if (w is SwitchListTile) return w.value;
      if (w is CupertinoSwitch) return w.value;
      if (w is Checkbox) return w.value ?? false;
      if (w is CheckboxListTile) return w.value ?? false;
      if (w is CupertinoCheckbox) return w.value ?? false; // FP-326: it had no checked state
      if (w is FilterChip) return w.selected;
      if (w is ChoiceChip) return w.selected;
      if (w is Radio || w is RadioListTile || w is CupertinoRadio) return _radioChecked(el);
      if (_isLookalike(w, _checkedReadNames)) return controlSaysChecked(el, _typeName(w));
      return null;
    }

    bool isRadio(Widget w) => w is Radio || w is RadioListTile || w is CupertinoRadio;

    final self = own(e);
    if (self != null) return self;
    if (_isLookalike(e.widget, _checkedReadNames)) return null;
    final held = <({String name, bool checked})>[];
    var lookalikeHeld = false;
    String? unread;
    String? overruled;
    void visit(Element c, bool? over) {
      final w = c.widget;
      final v = own(c);
      if (v != null) {
        held.add((name: _typeName(w), checked: v));
        if (over != null && over != v) overruled ??= '${_typeName(w)} (${v ? 'checked' : 'not checked'})';
        return;
      }
      if (_isLookalike(w, _checkedReadNames)) {
        lookalikeHeld = true;
        return;
      }
      final before = held.length;
      _visitChildrenUnder(c, over, semanticChecked, visit);
      if (held.length == before && isRadio(w)) unread ??= _typeName(w);
    }
    _visitChildrenUnder(e, null, semanticChecked, visit);
    if (lookalikeHeld) return null;
    if (held.isNotEmpty) {
      if (overruled != null) _refuseOverruled('"is checked"', overruled!);
      if (unread != null) {
        throw ProbeError(ProbeError.assertFailed,
            '"is checked" cannot be evaluated: the target also holds a $unread whose group the agent cannot read, so its state is not one '
            'answer; put the id on the control to check');
      }
      final first = held.first.checked;
      if (held.every((h) => h.checked == first)) return first;
      final names = held.map((h) => '${h.name} (${h.checked ? 'checked' : 'not checked'})').join(', ');
      throw ProbeError(ProbeError.assertFailed,
          '"is checked" cannot be evaluated: the target holds ${held.length} controls that disagree ($names), so its '
          'state is not one answer; put the id on the control to check');
    }
    bool? above;
    var stopped = isRadio(e.widget) || unread != null;
    e.visitAncestorElements((a) {
      above = own(a);
      if (above != null) return false;
      // A control whose state its class does not tell is not answered from the Semantics around it.
      if (isRadio(a.widget)) stopped = true;
      if (!_isLookalike(a.widget, _checkedReadNames)) return true;
      stopped = true;
      return false;
    });
    if (above != null || stopped) return above;
    return _semanticFallback(e, semanticChecked, '"is checked"');
  }

  /// Visits the children of [e] with what the app's own [Semantics] say over them: [over], or the value [read] gives for [e] when it is a
  /// [Semantics] that says it. Only as long as each widget holds just one: a tile with a title and a button does not speak for the button.
  static void _visitChildrenUnder(
      Element e, bool? over, bool? Function(SemanticsProperties) read, void Function(Element child, bool? over) visit) {
    final w = e.widget;
    final said = (w is Semantics ? read(w.properties) : null) ?? over;
    final children = <Element>[];
    e.visitChildren(children.add);
    for (final c in children) {
      visit(c, children.length == 1 ? said : null);
    }
  }

  /// Issue #852: a [Semantics] the app put over a control says one thing and the control another, so one of them is not what the app shows.
  static Never _refuseOverruled(String checks, String control) => throw ProbeError(
      ProbeError.assertFailed,
      '$checks cannot be evaluated: the target holds a $control under a Semantics that says the opposite, so its state is not one answer; '
      'put the id on the control to check');

  /// Issue #852: what the [Semantics] say for a widget with no control the agent knows by class or by name: on it or below it, else the nearest
  /// above it. null when none says it. Several below that disagree are no answer, as with the controls.
  static bool? _semanticFallback(Element e, bool? Function(SemanticsProperties) read, String checks) {
    final said = semanticStates(e, read)!;
    if (said.toSet().length > 1) {
      throw ProbeError(ProbeError.assertFailed,
          '$checks cannot be evaluated: the target holds ${said.length} widgets whose Semantics disagree, so its state is not one answer; '
          'put the id on the widget to check');
    }
    return said.isNotEmpty ? said.first : semanticStateAbove(e, read);
  }

  /// Whether the selectable control a selector matched is selected: tabs, navigation destinations and bottom navigation items (which the framework
  /// wraps in a [Semantics] that says whether they are the selected one), choice, filter and input chips, and list tiles. null = not a selectable control.
  ///
  /// The order is the checked reader's: the target, then what it holds, then what holds it.
  bool? _selectedState(Element e) {
    bool? own(Element el) {
      final w = el.widget;
      if (w is ChoiceChip) return w.selected;
      if (w is FilterChip) return w.selected;
      if (w is InputChip) return w.selected;
      if (w is ListTile) return w.selected;
      if (w is Semantics) return w.properties.selected;
      return null;
    }

    final self = own(e);
    if (self != null) return self;
    bool? below;
    void visit(Element c) {
      if (below != null) return;
      final v = own(c);
      if (v != null) {
        below = v;
        return;
      }
      c.visitChildren(visit);
    }

    e.visitChildren(visit);
    if (below != null) return below;

    // What holds it. A navigation destination sits deep inside the Semantics that says it is selected (40 levels is not enough for a Material 3
    // NavigationBar), so the climb is longer than that. A Tab does not sit inside it: the framework puts the selected Semantics next
    // to the tab, in the same wrapper. So the first sixteen ancestors are also searched below, and used only when the Semantics they hold is the one.
    bool? above;
    var depth = 0;
    var siblingSearch = true;
    e.visitAncestorElements((a) {
      final v = own(a);
      if (v != null) {
        above = v;
        return false;
      }
      if (siblingSearch && depth < 16) {
        final found = <bool>[];
        void scan(Element c) {
          if (found.length > 1) return;
          final w = c.widget;
          if (w is Semantics && w.properties.selected != null) {
            found.add(w.properties.selected!);
            return;
          }
          c.visitChildren(scan);
        }

        a.visitChildren(scan);
        if (found.length == 1) {
          above = found.single;
          return false;
        }
        // Two or more at this level: the climb has reached the bar that holds all the tabs, which cannot say which one is this.
        if (found.length > 1) siblingSearch = false;
      }
      return ++depth < 60;
    });
    return above;
  }

  /// Whether a radio (a [Radio], a [RadioListTile] or a [CupertinoRadio]) is the selected one of its group; null when that cannot be told.
  ///
  /// Two APIs keep the group value in two places. Before the `RadioGroup` API each radio carried its own `groupValue` (and `onChanged`); with it the
  /// group value is kept by the nearest `RadioGroup` above the radio and the radio's own `groupValue` is deprecated and null. So:
  ///  - the radio has its own group value: the old API applies, the radio is checked when its value equals it (this wins over any group above);
  ///  - it has none and a `RadioGroup` is above it: checked when the group has a selection and the radio's value equals it (a group with none selects nothing);
  ///  - it has none and no `RadioGroup` is found: null, "not a checkable control". The agent cannot tell an old-API radio with nothing selected from a
  ///    group it did not recognise, and a wrong "not checked" for a radio that is on is worse than saying it cannot tell.
  ///
  /// `RadioGroup` does not exist before Flutter 3.32, so it is found by its class name and read dynamically, which compiles on every Flutter this package
  /// supports. The limits that follow: a build that renames classes (an obfuscated profile or release build) does not find it, which gives null; a widget
  /// of an app that is itself called `RadioGroup` and has a `groupValue` is read as a group; one without a `groupValue` makes the reading fail, which gives
  /// null. A reading that fails never turns into a yes or a no.
  bool? _radioChecked(Element el) {
    try {
      final w = el.widget as dynamic;
      final Object? value = w.value;
      Object? own;
      try {
        own = w.groupValue; // deprecated since the RadioGroup API; null under it
      } catch (_) {
        own = null;
      }
      if (own != null) return value == own;
      var grouped = false;
      Object? group;
      el.visitAncestorElements((a) {
        final name = a.widget.runtimeType.toString();
        if (name == 'RadioGroup' || name.startsWith('RadioGroup<')) {
          grouped = true;
          group = (a.widget as dynamic).groupValue;
          return false;
        }
        return true;
      });
      if (!grouped) return null;
      return group != null && value == group;
    } catch (_) {
      return null;
    }
  }

  /// The disabled state of a widget, or of the control it labels: the element a text
  /// selector matches is usually the `Text` inside a button, so the nearest enclosing
  /// control (a button, a text field, a switch, a slider, a chip: see [_controlDisabled]) decides — a
  /// grey `ElevatedButton(onPressed: null, child: Text("Submit"))` is disabled.
  ///
  /// The order is the checked reader's: the target, then what it holds, then what holds it, however far up: a limit of 40 ancestors
  /// answered "enabled" for a text deeper than that in a disabled control (a `ListTile` in a `PopupMenuButton`).
  ///  - What it holds (issue #860): an id on a wrapper (`SizedBox(key: ...)`, `KeyedSubtree`, `Semantics(identifier: ...)`) around a
  ///    disabled button used to read as enabled. The first control on each branch counts. When the controls held agree (all enabled, or all
  ///    disabled), that is the answer; when they disagree (an enabled and a disabled button in a `Row`), there is no one answer, so the
  ///    step refuses rather than pick by tree order.
  ///  - a widget named like a control it reads (an `ElevatedButton`) that is not that class, as with `package:material_ui`, is read from the
  ///    Semantics it builds ([controlSaysEnabled], issue #852). null when they do not say: reading it as enabled was a false pass.
  ///  - an app's own Semantics over a control that says the opposite is refused; the control itself, as the target, is its own answer.
  ///  - with no control on any of those reads, the Semantics on, below or above the target say it ([_semanticFallback]), as for a `ListTile`.
  ///  - [controlOnly] (FP-279, the state filter): a widget with nothing on any of those reads is null, where `see` takes it as enabled. Semantics
  ///    that do not say that they are a control's ([semanticControlEnabled]) count as nothing there.
  bool? _isDisabled(Element e, {bool controlOnly = false}) {
    final own = _controlDisabledAt(e);
    if (own != null) return own;
    if (_isLookalike(e.widget, _enabledReadNames)) return null;

    final held = <({String name, bool disabled})>[];
    var lookalikeHeld = false;
    String? overruled;
    String describe(({String name, bool disabled}) h) => '${h.name} (${h.disabled ? 'disabled' : 'enabled'})';
    void visit(Element c, bool? over) {
      final d = _controlDisabledAt(c);
      if (d != null) {
        held.add((name: _typeName(c.widget), disabled: d));
        if (over != null && over == d) overruled ??= describe(held.last); // [over] is enabled, d is disabled
        return;
      }
      if (_isLookalike(c.widget, _enabledReadNames)) {
        lookalikeHeld = true;
        return;
      }
      _visitChildrenUnder(c, over, semanticEnabled, visit);
    }

    _visitChildrenUnder(e, null, semanticEnabled, visit);
    if (lookalikeHeld) return null;
    if (overruled != null) _refuseOverruled('"is enabled" and "is disabled"', overruled!);
    final states = held.map((h) => h.disabled).toSet();
    if (states.length > 1) {
      final names = held.map(describe).join(', ');
      throw ProbeError(ProbeError.assertFailed,
          '"is enabled" and "is disabled" cannot be evaluated: the target holds ${held.length} controls that disagree ($names), so its '
          'state is not one answer; put the id on the control to check');
    }
    if (states.isNotEmpty) return states.single;

    bool? found;
    var unread = false;
    e.visitAncestorElements((a) {
      final d = _controlDisabledAt(a);
      if (d != null) {
        found = d;
        return false;
      }
      if (_isLookalike(a.widget, _enabledReadNames)) {
        unread = true;
        return false;
      }
      return true;
    });
    if (found != null) return found;
    if (unread) return null;
    if (e.widget is GestureDetector) return (e.widget as GestureDetector).onTap == null;
    final enabled = _semanticFallback(e, controlOnly ? semanticControlEnabled : semanticEnabled, '"is enabled" and "is disabled"');
    if (enabled != null) return !enabled;
    return controlOnly ? null : false;
  }

  /// The type name of the first lookalike of [names] below [e] (in its subtree) whose state is not read, or null. A control that is read and
  /// comes first on a branch ends that branch: the lookalike must be what the target holds, not something deeper inside a control that is read.
  String? _unreadLookalikeBelow(Element e, Map<String, bool Function(Widget)> names) {
    String? found;
    void visit(Element c) {
      if (found != null) return;
      if (names[_typeName(c.widget)] != null) {
        if (_isUnreadLookalike(c, names)) found = _typeName(c.widget);
        return;
      }
      c.visitChildren(visit);
    }
    e.visitChildren(visit);
    return found;
  }

  /// The type name of [w] without its type arguments (`Radio<int>` is `Radio`).
  static String _typeName(Widget w) => w.runtimeType.toString().split('<').first;

  /// The controls whose enabled state the agent reads from their class (`_controlDisabled`), and whose checked state it reads
  /// (`_checkedState`), each with the test for the framework's own class. A widget with one of these names that is not the framework's
  /// class is another library's (issue #852: `package:material_ui`, `package:cupertino_ui`): a lookalike. Its state is read from its Semantics.
  static final Map<String, bool Function(Widget)> _enabledReadNames = {
    'ElevatedButton': (w) => w is ButtonStyleButton,
    'FilledButton': (w) => w is ButtonStyleButton,
    'OutlinedButton': (w) => w is ButtonStyleButton,
    'TextButton': (w) => w is ButtonStyleButton,
    'IconButton': (w) => w is IconButton,
    'FloatingActionButton': (w) => w is FloatingActionButton,
    'TextField': (w) => w is TextField,
    'CupertinoTextField': (w) => w is CupertinoTextField,
    'Switch': (w) => w is Switch,
    'CupertinoSwitch': (w) => w is CupertinoSwitch,
    'Checkbox': (w) => w is Checkbox,
    'CupertinoCheckbox': (w) => w is CupertinoCheckbox,
    'Radio': (w) => w is Radio,
    'CupertinoRadio': (w) => w is CupertinoRadio,
    'RadioListTile': (w) => w is RadioListTile,
    'DropdownButtonFormField': (w) => w is DropdownButtonFormField,
    'SwitchListTile': (w) => w is SwitchListTile,
    'CheckboxListTile': (w) => w is CheckboxListTile,
    'DropdownButton': (w) => w is DropdownButton,
    'PopupMenuButton': (w) => w is PopupMenuButton,
    'CupertinoButton': (w) => w is CupertinoButton,
    'Slider': (w) => w is Slider,
    'RangeSlider': (w) => w is RangeSlider,
    'CupertinoSlider': (w) => w is CupertinoSlider,
    'FilterChip': (w) => w is FilterChip,
    'ChoiceChip': (w) => w is ChoiceChip,
    'ActionChip': (w) => w is ActionChip,
    'InputChip': (w) => w is InputChip,
  };
  static final Map<String, bool Function(Widget)> _checkedReadNames = {
    'Checkbox': (w) => w is Checkbox,
    'Switch': (w) => w is Switch,
    'Radio': (w) => w is Radio,
    'CheckboxListTile': (w) => w is CheckboxListTile,
    'SwitchListTile': (w) => w is SwitchListTile,
    'RadioListTile': (w) => w is RadioListTile,
    'FilterChip': (w) => w is FilterChip,
    'ChoiceChip': (w) => w is ChoiceChip,
    'CupertinoSwitch': (w) => w is CupertinoSwitch,
    'CupertinoCheckbox': (w) => w is CupertinoCheckbox,
    'CupertinoRadio': (w) => w is CupertinoRadio,
  };

  /// Whether [w] has the name of a control in [names] but is not that framework class.
  static bool _isLookalike(Widget w, Map<String, bool Function(Widget)> names) {
    final isFramework = names[_typeName(w)];
    return isFramework != null && !isFramework(w);
  }

  /// Whether [e] is a lookalike of a control in [names] whose Semantics do not say the state that [names] is for.
  static bool _isUnreadLookalike(Element e, Map<String, bool Function(Widget)> names) {
    if (!_isLookalike(e.widget, names)) return false;
    final name = _typeName(e.widget);
    return (identical(names, _checkedReadNames) ? controlSaysChecked(e, name) : controlSaysEnabled(e, name)) == null;
  }

  /// Throws when [e], what it holds, or one of its ancestors, is a lookalike of a control in [names] (its name, not its class) whose state
  /// is not read: the state check refuses instead of guessing (a negated check too: "cannot tell" is not "not in that state").
  void _refuseUnreadControl(Element e, Map<String, bool Function(Widget)> names, String check) {
    // The same places the readers look: the target, then what it holds, then what holds it.
    String? where;
    String? name = _isUnreadLookalike(e, names) ? _typeName(e.widget) : null;
    if (name != null) where = 'is';
    if (name == null) {
      name = _unreadLookalikeBelow(e, names);
      if (name != null) where = 'holds';
    }
    if (name == null) {
      e.visitAncestorElements((a) {
        if (_isUnreadLookalike(a, names)) {
          name = _typeName(a.widget);
          return false;
        }
        return true;
      });
      if (name != null) where = 'is inside';
    }
    if (name == null) return;
    final says = check == 'checked' ? 'is checked' : 'is enabled';
    final article = RegExp(r'^[AEIOU]').hasMatch(name!) ? 'an' : 'a';
    throw ProbeError(ProbeError.assertFailed,
        '"is $check" cannot be evaluated: the target $where $article $name that is not the class of package:flutter/material.dart or '
        'cupertino.dart the agent reads, and its Semantics do not say whether it $says (issue #852: a control of package:material_ui or '
        'cupertino_ui is read from its Semantics). '
        'Assert on its text or content instead, or see "Apps on material_ui or cupertino_ui" at https://flutterprobe.dev/tools/agent/');
  }

  /// null when [w] is not a control this knows how to read.
  bool? _controlDisabled(Widget w) {
    if (w is ButtonStyleButton) return !w.enabled;
    if (w is IconButton) return w.onPressed == null;
    if (w is FloatingActionButton) return w.onPressed == null;
    // The framework's own rule: the field's `enabled`, else the decoration's, else enabled.
    if (w is TextField) return !(w.enabled ?? w.decoration?.enabled ?? true);
    if (w is CupertinoTextField) return !w.enabled;
    if (w is Switch) return w.onChanged == null;
    if (w is Checkbox) return w.onChanged == null;
    if (w is CupertinoSwitch) return w.onChanged == null;
    if (w is CupertinoCheckbox) return w.onChanged == null;
    // Issue #864: these read as enabled, whatever their state. Each line is the rule the widget's own build uses.
    if (w is PopupMenuButton) return !w.enabled;
    if (w is CupertinoButton) return !w.enabled;
    if (w is Slider) return w.onChanged == null;
    if (w is RangeSlider) return w.onChanged == null;
    if (w is CupertinoSlider) return w.onChanged == null;
    if (w is FilterChip) return !w.isEnabled;
    if (w is ChoiceChip) return !w.isEnabled;
    if (w is ActionChip) return !w.isEnabled;
    // An input chip with nothing to do is drawn disabled, whatever its `isEnabled` says.
    if (w is InputChip) return !(w.isEnabled && (w.onSelected != null || w.onDeleted != null || w.onPressed != null));
    return null;
  }

  /// [_controlDisabled] for the controls that need their element: a radio, the list tiles of a radio, a switch and a checkbox, and a dropdown are read by the reader
  /// `probe.read_field` uses (`probeEnabledOf`), which asks the `RawRadio` or the `DropdownButton` they build. null when the control cannot be
  /// told, as for a widget that is not a control. A control of another library is read from its Semantics (issue #852).
  bool? _controlDisabledAt(Element e) {
    final own = _controlDisabled(e.widget);
    if (own != null) return own;
    final w = e.widget;
    if (_isLookalike(w, _enabledReadNames)) {
      final enabled = controlSaysEnabled(e, _typeName(w));
      return enabled == null ? null : !enabled;
    }
    if (w is Radio ||
        w is CupertinoRadio ||
        w is RadioListTile ||
        w is SwitchListTile ||
        w is CheckboxListTile ||
        w is DropdownButton ||
        w is DropdownButtonFormField) {
      final enabled = probeEnabledOf(e);
      return enabled == null ? null : !enabled;
    }
    return null;
  }

  /// The text a matched element shows, or null when there is none to show. An
  /// obscured [EditableText] (a password field) gives null, so neither its
  /// value nor any stand-in text reaches a `see` or `wait` message. Every
  /// caller handles null.
  String? _textOf(Element e) {
    final widget = e.widget;
    if (widget is Text) return widget.data ?? '';
    if (widget is RichText) return widget.text.toPlainText();
    if (widget is EditableText)
      return _finder.isSecretEditable(e) ? null : widget.controller.text;
    // TextField/TextFormField (and design-system wrappers around them) are
    // neither Text nor EditableText themselves — they build an EditableText
    // several layers down. Reuse the same up/down search _findEditableTarget
    // already does for tap-to-focus and clear(), instead of returning '' for
    // every text field (see #field contains "..." always failed silently).
    final editable = _findEditableTarget(e);
    if (editable != null)
      return editable.obscured ? null : editable.controller.text;
    // A widget with no text of its own is found by its Semantics label (an Icon or an Image with a semanticLabel) or its Tooltip message
    // (an icon button): the match is that Semantics or Tooltip element, so it reads as that label (issue #818). This comes after the text
    // field lookup, so a labelled wrapper around a field still reads as the field's text (or as nothing, for an obscured one).
    if (widget is Semantics && widget.properties.label != null) return widget.properties.label!;
    if (widget is Semantics && widget.properties.tooltip != null) return widget.properties.tooltip!; // another library's tooltip (issue #852)
    if (widget is Tooltip && widget.message != null) return widget.message!;
    return '';
  }

  /// FP-170: the text [e] shows. A matched widget with no text of its own (a keyed Container or Card) reads as the text of the Text, RichText and
  /// text fields below it, in tree order, joined by a space. An obscured field is refused: its value must never reach a variable or a log.
  String _readTextOf(Element e, String what) {
    String hidden() => throw ProbeError(
        ProbeError.widgetNotFound, 'The text of $what is hidden (an obscured field) and cannot be read');
    bool isText(Widget w) => w is Text || w is RichText || w is EditableText;
    if (isText(e.widget)) return _textOf(e) ?? hidden();
    final parts = <String>[];
    void visit(Element c) {
      if (isText(c.widget)) {
        final t = _textOf(c);
        if (t == null) hidden();
        if (t!.isNotEmpty) parts.add(t);
        if (c.widget is! EditableText) return;
      }
      c.visitChildren(visit);
    }
    e.visitChildren(visit);
    if (parts.isNotEmpty) return parts.join(' ');
    // No text below it: a Semantics label or Tooltip message, as `see` reads it.
    return _textOf(e) ?? hidden();
  }

  NavigatorState? get _navigator {
    NavigatorState? nav;
    void visit(Element e) {
      if (e.widget is Navigator) {
        nav = (e as StatefulElement).state as NavigatorState;
        return;
      }
      e.visitChildren(visit);
    }
    WidgetsBinding.instance.rootElement?.visitChildren(visit);
    return nav;
  }

  int _nextPointer = 900; // Start high to avoid collisions with real touches

  Future<_ProbeGesture> _createGesture(Offset position) async {
    final binding = GestureBinding.instance;
    final pointerId = _nextPointer++;
    final pointer = PointerDownEvent(
      pointer: pointerId,
      position: position,
    );
    binding.handlePointerEvent(pointer);
    return _ProbeGesture(position, binding, pointerId);
  }

  Future<void> _restartApp() async {
    // Signal the app to restart
    _send(ProbeNotification(ProbeMethods.notifyRestartApp, {}).encode());
    await Future.delayed(const Duration(milliseconds: 500));
  }

  /// Persists a token to disk so the agent uses it after restart.
  Future<void> _persistNextToken(String token) async {
    try {
      String path;
      if (Platform.isIOS) {
        path = '${Directory.systemTemp.path}/probe/next_token';
      } else if (Platform.isAndroid) {
        final cmdline = File('/proc/self/cmdline').readAsStringSync();
        final pkg = cmdline.split('\x00').first;
        path = '/data/data/$pkg/cache/probe/next_token';
      } else {
        path = '${Directory.systemTemp.path}/probe/next_token';
      }
      final file = File(path);
      await file.parent.create(recursive: true);
      await file.writeAsString(token);
    } catch (e) {
      throw ProbeError(ProbeError.internalError, 'Failed to persist token: $e');
    }
  }
}

// ---- Editable text resolution (PT-04) ----

/// The controller and real FocusNode of an EditableText resolved near a
/// selector — see [ProbeExecutor._findEditableTarget].
class _EditableTarget {
  const _EditableTarget(this.controller, this.focusNode,
      [this.state, this.obscured = false]);
  final TextEditingController controller;
  final FocusNode focusNode;

  /// The EditableText's state, when reachable — the entry point for
  /// keyboard-equivalent edits (see [ProbeExecutor._enterText]).
  final EditableTextState? state;

  /// True for an obscured field (a password): its text is never read out.
  final bool obscured;
}

// ---- Minimal gesture wrapper ----

class _ProbeGesture {
  Offset _position;
  final GestureBinding _binding;
  final int _pointer;

  _ProbeGesture(this._position, this._binding, this._pointer);

  /// The time stamp of the last move: the lift carries it too.
  Duration _timeStamp = Duration.zero;

  /// Time passed with the pointer still: the lift is stamped that much later.
  void rested(Duration d) => _timeStamp += d;

  Future<void> up() async {
    _binding.handlePointerEvent(PointerUpEvent(
      pointer: _pointer,
      position: _position,
      timeStamp: _timeStamp,
    ));
  }

  Future<void> moveTo(Offset location, {Duration? timeStamp}) async {
    // The movement goes with the position: Flutter's drag recognizers read the event's delta, not the difference between
    // positions, so a move without it is recognized as a drag that moves nothing.
    _binding.handlePointerEvent(PointerMoveEvent(
      pointer: _pointer,
      position: location,
      delta: location - _position,
      timeStamp: timeStamp ?? _timeStamp,
    ));
    _timeStamp = timeStamp ?? _timeStamp;
    _position = location;
  }

  Future<void> moveBy(Offset delta, {Duration? timeStamp}) async {
    await moveTo(_position + delta, timeStamp: timeStamp);
  }
}
