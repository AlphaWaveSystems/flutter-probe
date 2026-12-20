import 'executor.dart';
import 'protocol.dart';
import 'relay_client.dart' show maskToken;
import 'web_channel.dart';
import 'web_guard.dart';
import 'web_platform.dart' if (dart.library.js_interop) 'web_platform_web.dart' as platform;

// What ProbeAgent.start() does in a page. The page connects OUT to a WebSocket the CLI opened on loopback and feeds the requests it gets to the
// same ProbeExecutor the phone's server feeds. There is no listener in a page, no reconnect (a loop against a loopback port is what a port scan
// looks like) and no retry: one connection, or one console line.

/// Why a release build is refused in a page (the text of the one line; a page gets none of the phone's release wording).
const String webReleaseRefusal = 'release builds are refused on the web';

/// The one line [startWebAgent] writes when it does not connect; it never holds the address or the token.
String webRefusalLine(String reason) => 'ProbeAgent(web): not started: $reason';

/// An open session of a page with the CLI.
class ProbeWebSession {
  ProbeWebSession._(this.executor, this._channel);

  final ProbeExecutor executor;
  final ProbeWebChannel _channel;
  bool _ended = false;

  /// Whether the connection has closed or [stopWebAgent] ended it.
  bool get ended => _ended;
}

ProbeWebSession? _current;

/// Whether a page has an open session with the CLI.
bool get webAgentRunning => _current != null && !_current!.ended;

/// Ends the page's session, if one is open. A phone never has one.
Future<void> stopWebAgent() async {
  final s = _current;
  _current = null;
  if (s == null || s._ended) return;
  s._ended = true;
  s._channel.close();
}

/// Starts the agent in a page and returns its session, or null when it did not connect (one line said why). The parameters after
/// [allowRelease] are for tests: the page's address fragment, the connection opener, the fragment drop and the log.
Future<ProbeWebSession?> startWebAgent({
  required bool defined,
  required bool release,
  required bool allowRelease,
  String? pageFragment,
  WebChannelOpener? openChannel,
  void Function()? dropFragment,
  void Function(String line)? log,
}) async {
  final say = log ??
      (String line) {
        // ignore: avoid_print
        print(line);
      };
  // Without the define no server or token code is meant to run in this page, so the address is left alone (the CLI never sends a token to such a page).
  if (!defined) return null;
  // The target and the token are in the address bar: take them out first, whatever follows (a refusal, a second start, a bad target), so they
  // are not left in the page's history. Only the fragment is read once; a later start sees an address with none.
  final fragment = pageFragment ?? Uri.base.fragment;
  (dropFragment ?? platform.dropPageFragment)();
  if (!webStartAllowed(defined: defined, release: release, allowRelease: allowRelease)) {
    say(webRefusalLine(webReleaseRefusal));
    return null;
  }
  if (webAgentRunning) {
    say('ProbeAgent(web): already started, nothing to do');
    return null;
  }

  final result = readWebTarget(fragment);
  final target = result.target;
  if (target == null) {
    say(webRefusalLine(result.problem!.message));
    return null;
  }

  ProbeWebChannel? channel;
  ProbeWebSession? session;
  final executor = ProbeExecutor((message) => channel?.send(message))..errorMask = (text) => maskToken(text, target.token);
  try {
    channel = (openChannel ?? platform.openProbeWebChannel)(
      target.url.toString(),
      (text) {
        final req = ProbeRequest.tryParse(text);
        if (req != null) executor.dispatch(req);
      },
      () {
        session?._ended = true;
        say('ProbeAgent(web): connection closed');
      },
    );
  } catch (e) {
    say('ProbeAgent(web): connection failed: ${maskToken('$e', target.token)}');
    return null;
  }
  session = ProbeWebSession._(executor, channel);
  _current = session;
  say('ProbeAgent(web): connecting to the CLI');
  return session;
}
