import 'executor.dart';
import 'protocol.dart';
import 'relay_client.dart' show maskToken;
import 'web_channel.dart';
import 'web_guard.dart';
import 'web_platform.dart' if (dart.library.js_interop) 'web_platform_web.dart' as platform;

// What ProbeAgent.start() does in a page, after its own define and release checks. The page connects OUT to a WebSocket the CLI opened on
// loopback and feeds the requests it gets to the same ProbeExecutor the phone's server feeds. There is no listener in a page, no
// reconnect (a loop against a loopback port is what a port scan looks like) and no retry: one connection, or one console line.

/// The one line [startWebAgent] writes when it does not connect; it never holds the address or the token.
String webRefusalLine(String reason) => 'ProbeAgent(web): not started: $reason';

/// Starts the agent in a page and returns its executor, or null when it did not connect (one line said why). The parameters after
/// [allowRelease] are for tests: the page's address fragment, the connection opener, the fragment drop and the log.
Future<ProbeExecutor?> startWebAgent({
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
  if (!webStartAllowed(defined: defined, release: release, allowRelease: allowRelease)) {
    if (defined) say(webRefusalLine('release builds are refused on the web'));
    return null;
  }

  final result = readWebTarget(pageFragment ?? Uri.base.fragment);
  // The target and the token were in the address bar: take them out whatever the result, so they are not left in the page's history.
  (dropFragment ?? platform.dropPageFragment)();
  final target = result.target;
  if (target == null) {
    say(webRefusalLine(result.problem!.message));
    return null;
  }

  ProbeWebChannel? channel;
  final executor = ProbeExecutor((message) => channel?.send(message));
  try {
    channel = (openChannel ?? platform.openProbeWebChannel)(
      target.url.toString(),
      (text) {
        final req = ProbeRequest.tryParse(text);
        if (req != null) executor.dispatch(req);
      },
      () => say('ProbeAgent(web): connection closed'),
    );
  } catch (e) {
    say('ProbeAgent(web): connection failed: ${maskToken('$e', target.token)}');
    return null;
  }
  say('ProbeAgent(web): connecting to the CLI');
  return executor;
}
