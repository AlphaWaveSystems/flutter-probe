import 'package:flutter/foundation.dart' show kIsWeb, visibleForTesting;

// The rules a web build of the agent keeps (docs/proposals/flutter-web-support.md, step P2). Plain Dart with no browser import, so the
// tests run on the VM. The browser side is in web_platform_web.dart; the steps that use these rules are in web_start.dart.

bool? _webOverride;

/// Whether the agent runs in a web page: `kIsWeb`, unless a test has overridden it. It is a getter read at run time, not a compile-time constant;
/// on a phone it is false. What keeps the phone's server code out of a web build is checked by `tool/web_build_check.sh`, which counts it in the output.
bool get probeOnWeb => _webOverride ?? kIsWeb;

/// A test sets this to run the web branches on the VM; null puts `kIsWeb` back.
@visibleForTesting
set debugProbeOnWebOverride(bool? value) => _webOverride = value;

/// Whether the agent may start in a page. It needs the `PROBE_AGENT` define, and it never starts in a release build:
/// [allowRelease] (the app's `allowReleaseBuild`) is read here on purpose and never changes the answer, so on the web no argument opens the
/// release path. The mobile start keeps its own, older rules.
bool webStartAllowed({required bool defined, required bool release, required bool allowRelease}) => defined && !release;

/// Whether [target] is an address the page may connect to: the scheme `ws`, the literal host `127.0.0.1` or `[::1]` (no name: a name can
/// be resolved elsewhere), a port that is written out, no user name, no query and no fragment. The agent adds its own query.
bool isLoopbackTarget(Uri target) {
  if (target.scheme != 'ws') return false;
  if (target.host != '127.0.0.1' && target.host != '::1') return false;
  if (!target.hasPort || target.port < 1 || target.port > 65535) return false;
  if (target.userInfo.isNotEmpty || target.hasQuery || target.hasFragment) return false;
  return true;
}

/// Why a page gave no usable target. The agent says it in one line and does nothing else.
enum WebTargetProblem {
  /// The address carries no `probe_ws` value.
  noTarget('the page address carries no probe_ws value'),

  /// The `probe_ws` value is not an address the agent may connect to.
  notLoopback('probe_ws is not a ws:// address on 127.0.0.1 or [::1] with a port'),

  /// The address carries no `probe_token` value.
  noToken('the page address carries no probe_token value');

  const WebTargetProblem(this.message);

  /// A fixed text: never the address and never the token.
  final String message;
}

/// What the agent connects to: where, and the token that opens the session.
class WebTarget {
  const WebTarget(this.url, this.token);

  /// The address to connect to: [target] with the token as its `token` query value (the name the phone's agent reads).
  final Uri url;

  final String token;
}

/// The answer of [readWebTarget]: a [target], or the [problem] that stopped it.
class WebTargetResult {
  const WebTargetResult.ok(WebTarget this.target) : problem = null;
  const WebTargetResult.refused(WebTargetProblem this.problem) : target = null;

  final WebTarget? target;
  final WebTargetProblem? problem;
}

/// Reads the target from a page address's fragment (what follows `#`, without it): `probe_ws=<address>&probe_token=<token>`, each value
/// percent-encoded. The fragment is not sent to a server and not in a Referer; the caller drops it from the address after this read. This is
/// the one place that decides where a page gets its target from, so the source can change without touching the transport.
WebTargetResult readWebTarget(String fragment) {
  Map<String, String> values;
  try {
    values = fragment.isEmpty ? const {} : Uri.splitQueryString(fragment);
  } catch (_) {
    // a bad percent escape throws a FormatException or an ArgumentError, by the escape
    return const WebTargetResult.refused(WebTargetProblem.noTarget);
  }
  final ws = values['probe_ws'];
  if (ws == null || ws.isEmpty) return const WebTargetResult.refused(WebTargetProblem.noTarget);
  Uri target;
  try {
    target = Uri.parse(ws);
  } on FormatException {
    return const WebTargetResult.refused(WebTargetProblem.notLoopback);
  }
  if (!isLoopbackTarget(target)) return const WebTargetResult.refused(WebTargetProblem.notLoopback);
  final token = values['probe_token'];
  if (token == null || token.isEmpty) return const WebTargetResult.refused(WebTargetProblem.noToken);
  return WebTargetResult.ok(WebTarget(target.replace(queryParameters: {'token': token}), token));
}
