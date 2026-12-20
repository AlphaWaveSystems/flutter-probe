import 'dart:io';

import 'advertiser.dart';
import 'pairing.dart';
import 'http_capture.dart';
import 'relay_client.dart';
import 'server.dart';
import 'view_ready.dart';
import 'web_guard.dart';
import 'web_start.dart';

/// ProbeAgent is the top-level entry point for embedding in a Flutter app.
///
/// Add to your debug/profile main entrypoint:
///
/// ```dart
/// void main() async {
///   WidgetsFlutterBinding.ensureInitialized();
///
///   // Only run agent in debug mode or when explicitly enabled
///   const bool probeEnabled = bool.fromEnvironment('PROBE_AGENT', defaultValue: false);
///   if (probeEnabled) {
///     await ProbeAgent.start();
///   }
///
///   runApp(const MyApp());
/// }
/// ```
///
/// ## Relay mode
///
/// When built with `PROBE_RELAY_URL` and `PROBE_RELAY_TOKEN` dart-defines,
/// the agent connects OUT to a ProbeRelay server instead of listening locally.
/// This enables cloud device farm testing where inbound ports are unreachable.
class ProbeAgent {
  ProbeAgent._();

  static ProbeServer? _server;
  static ProbeRelayClient? _relayClient;

  /// Starts the ProbeAgent in the appropriate mode:
  /// - **Relay mode** if `PROBE_RELAY_URL` and `PROBE_RELAY_TOKEN` are set
  ///   via `--dart-define` (connects out to a relay server).
  /// - **Local mode** otherwise (listens on localhost for CLI connections).
  ///
  /// Build modes:
  /// - **Debug**: works out of the box with `--dart-define=PROBE_AGENT=true`
  /// - **Profile**: works out of the box (needed for physical iOS devices)
  /// - **Release**: blocked by default. Pass `allowReleaseBuild: true` to
  ///   override, and `--dart-define=PROBE_AGENT_FORCE=true` to skip the
  ///   console warning.
  ///
  /// Requires `--dart-define=PROBE_AGENT=true` at build time. Without it,
  /// this is always a no-op.
  static Future<void> start({
    int port = 48686,
    bool allowReleaseBuild = false,
    ProbeAdvertiser? advertiser,
  }) async {
    const enabled = bool.fromEnvironment('PROBE_AGENT', defaultValue: false);
    if (!enabled) return;

    // Detect build mode
    const isRelease = bool.fromEnvironment('dart.vm.product', defaultValue: false);
    const isProfile = bool.fromEnvironment('dart.vm.profile', defaultValue: false);

    // In a page the agent connects OUT to the CLI (web_start.dart) and never listens, so the phone's release texts (a server "on the device", the
    // `allowReleaseBuild: true` way out) do not apply: a page gets one line that says release builds are refused, and `allowReleaseBuild` does not
    // open the web path. Without `allowReleaseBuild` a release build stops here (start() prints the refusal line; no server or token code runs) and the page's address left alone (the CLI
    // serves only non-release builds it made with the define, so no token reaches such a page). With it, startWebAgent drops the address fragment
    // first and then refuses. This branch comes before the phone's checks, so none of their text prints in a page; the phone's text is unchanged.
    if (probeOnWeb) {
      if (isRelease && !allowReleaseBuild) {
        // ignore: avoid_print
        print(webRefusalLine(webReleaseRefusal));
        return;
      }
      await startWebAgent(defined: enabled, release: isRelease, allowRelease: allowReleaseBuild);
      return;
    }

    if (isRelease && !allowReleaseBuild) {
      // ignore: avoid_print
      print('⚠️  ProbeAgent: BLOCKED — running in release mode.');
      // ignore: avoid_print
      print('    The ProbeAgent opens a WebSocket server on the device.');
      // ignore: avoid_print
      print('    Do NOT ship this to production users.');
      // ignore: avoid_print
      print('');
      // ignore: avoid_print
      print('    To allow: ProbeAgent.start(allowReleaseBuild: true)');
      // ignore: avoid_print
      print('    To silence: add --dart-define=PROBE_AGENT_FORCE=true');
      return;
    }

    if (isRelease && allowReleaseBuild) {
      const force = bool.fromEnvironment('PROBE_AGENT_FORCE', defaultValue: false);
      if (!force) {
        // ignore: avoid_print
        print('⚠️  ProbeAgent: WARNING — starting in RELEASE mode.');
        // ignore: avoid_print
        print('    This build has a WebSocket debug server enabled.');
        // ignore: avoid_print
        print('    Do NOT distribute to end users.');
        // ignore: avoid_print
        print('    Add --dart-define=PROBE_AGENT_FORCE=true to suppress this warning.');
      }
    }

    if (isProfile) {
      // ignore: avoid_print
      print('ProbeAgent: starting in profile mode (physical device testing)');
    }

    await _startInternal(port, advertiser);
  }

  static Future<void> _startInternal(int port, ProbeAdvertiser? advertiser) async {
    if (_server != null || _relayClient != null) return; // already running

    // Record the app's dart:io HTTP traffic and make `mock` effective (HttpClients created from here on).
    ProbeHttpOverrides.install();

    // Record the size each frame is laid out at, so a request waits for a frame laid out at the view's real size (issue #793). The agent
    // never makes the binding: the app may install its own after start() (its own binding class, an error-reporting package's, an
    // integration test's). It attaches only under the app's binding (not a test binding); else the executor attaches on its first request.
    ViewReady.instance.attachToAppBinding();

    const relayUrl = String.fromEnvironment('PROBE_RELAY_URL', defaultValue: '');
    const relayToken = String.fromEnvironment('PROBE_RELAY_TOKEN', defaultValue: '');

    if (relayUrl.isNotEmpty && relayToken.isNotEmpty) {
      // Relay mode: connect OUT to the relay server
      _relayClient = ProbeRelayClient(
        relayUrl: relayUrl,
        agentToken: relayToken,
      );
      await _relayClient!.connect();
    } else {
      // Local mode: listen on port
      // PROBE_WIFI=true enables binding to 0.0.0.0 for WiFi testing
      const allowWifi = bool.fromEnvironment('PROBE_WIFI', defaultValue: false);
      // FP-13: --dart-define=PROBE_PORT=<n> moves the agent off 48686 without
      // a code change, pairing with `probe test --agent-port <n>` so two
      // simulators (or a stale process on the default port) can't collide.
      const portOverride = int.fromEnvironment('PROBE_PORT', defaultValue: 0);
      _server = ProbeServer(
        port: portOverride > 0 ? portOverride : port,
        allowRemoteConnections: allowWifi,
        advertiser: advertiser,
      );
      await _server!.start();
    }
  }

  /// Stops the ProbeAgent server or relay client.
  static Future<void> stop() async {
    await stopWebAgent();
    await _server?.stop();
    _server = null;
    await _relayClient?.stop();
    _relayClient = null;
  }

  /// Opens a pairing session and returns the code for the app to show, or null when the agent is not running, does not listen on the
  /// network (`PROBE_WIFI=true`) or runs in relay mode. Studio trades the code for the token: once, within one minute, in five tries.
  /// The agent has no screen of its own, so the app draws the code (for example `offer.display`, `4821 7305`) wherever suits it.
  static PairingOffer? startPairing() => _server?.startPairing();

  /// Ends the pairing session, if one is open.
  static void stopPairing() => _server?.stopPairing();

  /// Whether the agent is currently running.
  static bool get isRunning => _server != null || _relayClient != null || webAgentRunning;

  /// The port the agent is actually listening on (0 in relay mode).
  /// May differ from the [port] parameter passed to [start] if the preferred
  /// port was busy and the server fell back to the next available port.
  static int get port => _server?.actualPort ?? 0;

  /// Whether the agent is running in relay mode.
  static bool get isRelayMode => _relayClient != null;
}

/// Utility: true when running in a probe-enabled build.
bool get isProbeEnabled {
  const value = bool.fromEnvironment('PROBE_AGENT', defaultValue: false);
  return value || Platform.environment.containsKey('PROBE_AGENT');
}
