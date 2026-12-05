import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'agent_version.dart';
import 'app_id.dart';
import 'executor.dart';
import 'advertiser.dart';
import 'pairing.dart';
import 'device_info.dart';
import 'protocol.dart';

export 'agent_version.dart' show probeAgentVersion;

/// The name a phone is listed under in Studio's WiFi overlay.
///
/// The device hostname makes a stable, recognizable label when the OS exposes
/// one. iOS and Android usually report the literal `localhost` (or nothing),
/// which says nothing about the device, so then the label of the phone's model
/// and system version is used (`Samsung SM-G991U1 (Android 15)`), and the
/// platform name (`iOS device`, `Android device`) when even that is unknown.
/// The name the owner gave the phone is never read: it often holds a person's
/// name, and what is announced here is visible to everyone on the network.
String advertisedName({
  required String hostname,
  required bool isIOS,
  required bool isAndroid,
  DeviceInfo? info,
}) {
  final name = hostname.trim();
  final lower = name.toLowerCase();
  final generic = name.isEmpty || lower == 'localhost' || lower.startsWith('localhost.');
  if (!generic) return name;
  final label = info?.label;
  if (label != null) return label;
  if (isIOS) return 'iOS device';
  if (isAndroid) return 'Android device';
  return 'flutter-probe-agent';
}

/// ProbeServer is a WebSocket server that listens on localhost:48686.
///
/// The probe CLI connects to this server after the app starts.
/// Authentication is token-based: the server emits a one-time token
/// to stdout/logcat which the CLI reads before connecting.
///
/// Supports two transport modes:
/// - **WebSocket** (default): persistent connection at `ws://host:port/probe?token=<token>`
/// - **HTTP POST** (fallback for physical devices): stateless `POST /probe/rpc?token=<token>`
///
/// If the preferred port is in use, the server tries successive ports up to
/// [portRange] candidates. When a busy port is occupied by another probe agent
/// (detected via `GET /probe/status`), a `PROBE_PORT_BUSY` log line is emitted
/// so the CLI can surface a clear error instead of a silent connection refusal.
class ProbeServer {
  final int port;

  /// Maximum number of consecutive ports to try when the preferred port is busy.
  /// Range: [port, port + portRange). Default 10 tries (48686–48695).
  final int portRange;
  final bool allowRemoteConnections;
  HttpServer? _server;
  String? _token;
  ProbeExecutor? _executor;

  /// Shared executor for HTTP mode — persists state (mocks, URL tracking)
  /// across stateless HTTP requests within the same session.
  ProbeExecutor? _httpExecutor;

  /// Optional LAN advertiser (see [ProbeAdvertiser]); only used when
  /// [allowRemoteConnections] is true. Studio browses for these records to
  /// discover physical devices without manual IP entry.
  final ProbeAdvertiser? advertiser;

  /// Creates a ProbeServer.
  /// Set [allowRemoteConnections] to true for WiFi testing (binds to 0.0.0.0
  /// instead of localhost). Only use in debug/profile builds — never in release.
  ProbeServer({
    this.port = 48686,
    this.portRange = 10,
    this.allowRemoteConnections = false,
    this.advertiser,
    Duration pairingTtl = const Duration(seconds: 60),
  }) : _pairing = ProbePairing(ttl: pairingTtl);

  Timer? _tokenTimer;

  /// The pairing session (see [startPairing]): a short code that is traded for the token once.
  final ProbePairing _pairing;

  /// The token, for tests only: the agent never hands it out except by a right pairing code.
  String? get tokenForTest => _token;

  /// Opens a pairing session and returns the code for the app to show, or null when the agent does not listen on the network (a
  /// localhost-only agent has no one to pair with) or is not running. The code works for one minute, for five tries, once.
  PairingOffer? startPairing() {
    if (!allowRemoteConnections || _server == null || _token == null) return null;
    final offer = _pairing.open();
    // ignore: avoid_print
    print('ProbeAgent: pairing open until ${offer.expiresAt.toIso8601String()}');
    return offer;
  }

  /// Ends the pairing session, if one is open.
  void stopPairing() => _pairing.close();

  /// Starts the WebSocket server and prints the session token.
  /// The port the server is actually listening on after [start].
  /// May differ from [port] if the preferred port was busy.
  int get actualPort => _server?.port ?? port;

  /// Starts the WebSocket server and prints the session token.
  /// If a pre-shared token was persisted (via `set_next_token`), uses that
  /// instead of generating a random one. This enables reconnection after
  /// `restart the app` in WiFi mode where the CLI can't read device logs.
  Future<void> start() async {
    _token = await _readPersistedToken() ?? _generateToken();
    final bindAddress = allowRemoteConnections
        ? InternetAddress.anyIPv4
        : InternetAddress.loopbackIPv4;
    _server = await _bindWithFallback(bindAddress);

    // Emit token (and port when non-default) so the CLI can read them.
    // ignore: avoid_print
    print('PROBE_TOKEN=$_token');
    if (actualPort != port) {
      // ignore: avoid_print
      print('PROBE_PORT=$actualPort');
    }

    // Write token to a file so the CLI can read it directly
    await _writeTokenFile();

    // Re-print token periodically so late-connecting CLI can pick it up
    _tokenTimer = Timer.periodic(const Duration(seconds: 3), (_) {
      // ignore: avoid_print
      print('PROBE_TOKEN=$_token');
      // PT-27: the app-cache-dir copy _writeTokenFile() writes below is only
      // written once, at startup — but Android can clear an app's cache
      // directory at any time (confirmed: a real session's copy disappeared
      // permanently, reproducibly, right after visiting a screen that
      // touches ImagePicker). Re-writing it on every periodic tick means a
      // cleared cache dir gets a fresh copy back within ~3s instead of
      // leaving the CLI's reconnect path unrecoverable for the rest of the
      // session. Cheap and harmless to also redo on iOS/the durable
      // /data/local/tmp path — _writeTokenFile() no-ops safely either way.
      unawaited(_writeTokenFile());
    });

    // Advertise only when we're actually reachable from off-host and an
    // advertiser was supplied. Localhost-bound agents have no one to discover
    // them, and the core agent has no mDNS implementation of its own.
    if (allowRemoteConnections) {
      final adv = advertiser;
      if (adv == null) {
        // ignore: avoid_print
        print('PROBE_MDNS=off (implement ProbeAdvertiser and pass advertiser: to ProbeAgent.start for Studio auto-discovery — see flutterprobe.dev/tools/studio)');
      } else {
        final info = await readDeviceInfo();
        await adv.start(
          name: advertisedName(
            hostname: Platform.localHostname,
            isIOS: Platform.isIOS,
            isAndroid: Platform.isAndroid,
            info: info,
          ),
          port: actualPort,
          agentVersion: probeAgentVersion,
        );
      }
    }

    _serve();
  }

  /// Tries [port], then [port+1] … [port+portRange-1] until one binds.
  ///
  /// For each busy port, checks whether it is occupied by another probe agent
  /// (via GET /probe/status). Emits `PROBE_PORT_BUSY=<port> (probe agent)` or
  /// `PROBE_PORT_BUSY=<port>` so the CLI / developer can distinguish a port
  /// collision from two probe instances running simultaneously.
  Future<HttpServer> _bindWithFallback(InternetAddress bindAddress) async {
    for (var i = 0; i < portRange; i++) {
      final candidate = port + i;
      try {
        return await HttpServer.bind(bindAddress, candidate);
      } on SocketException catch (e) {
        final code = e.osError?.errorCode ?? 0;
        // EADDRINUSE = 48 on macOS/iOS, 98 on Linux/Android.
        if (code != 48 && code != 98) rethrow;
        final isAgent = await _probePing(candidate);
        // ignore: avoid_print
        print('PROBE_PORT_BUSY=$candidate${isAgent ? " (another probe agent is running)" : ""}');
        if (i + 1 < portRange) continue;
        rethrow;
      }
    }
    // Unreachable: the final iteration either returns or rethrows.
    throw StateError('port range exhausted');
  }

  /// Returns true when [p] responds to `GET /probe/status` with a probe-agent
  /// signature, identifying a concurrent agent on that port.
  Future<bool> _probePing(int p) async {
    try {
      final client = HttpClient()..connectionTimeout = const Duration(seconds: 1);
      final req = await client.get('127.0.0.1', p, '/probe/status');
      final res = await req.close().timeout(const Duration(seconds: 1));
      final body = await res.transform(utf8.decoder).join();
      client.close();
      return body.contains('"agent":"flutter_probe"');
    } catch (_) {
      return false;
    }
  }

  Future<void> _serve() async {
    await for (final req in _server!) {
      // Pairing: no token required, because it is how a token is obtained. With no session open, or on a try beyond the limit, it
      // answers exactly like any request without a token, so a scanner cannot tell that pairing exists.
      if (req.method == 'POST' && req.uri.path == '/probe/pair' && _pairing.takeAttempt()) {
        await _handlePair(req);
        continue;
      }

      // Status endpoint — no token required; used for port-collision detection.
      if (req.method == 'GET' && req.uri.path == '/probe/status') {
        req.response
          ..statusCode = HttpStatus.ok
          ..headers.contentType = ContentType.json
          ..write(jsonEncode({
            'agent': 'flutter_probe',
            'version': probeAgentVersion,
            // which app this agent is in (see app_id.dart); left out when unknown. Like the version, it needs no token.
            if (reportedAppId() != null) 'app_id': reportedAppId(),
            // true only while the phone shows a pairing code (see startPairing); no secret in it
            if (_pairing.isOpen) 'pairing': true,
          }));
        await req.response.close();
        continue;
      }

      // Validate token (shared by both WebSocket and HTTP paths)
      final queryToken = req.uri.queryParameters['token'] ??
          req.headers.value('x-probe-token');
      if (queryToken != _token) {
        req.response
          ..statusCode = HttpStatus.unauthorized
          ..close();
        continue;
      }

      // HTTP POST fallback: stateless JSON-RPC over HTTP
      if (req.method == 'POST' && req.uri.path == '/probe/rpc') {
        await _handleHttpRpc(req);
        continue;
      }

      // WebSocket upgrade
      if (!WebSocketTransformer.isUpgradeRequest(req)) {
        req.response
          ..statusCode = HttpStatus.badRequest
          ..close();
        continue;
      }

      final ws = await WebSocketTransformer.upgrade(req);
      _handleConnection(ws);
    }
  }

  /// Handles one try at a pairing code: a right code gets the token, anything else gets the same empty 401 as a request with no token.
  Future<void> _handlePair(HttpRequest req) async {
    String? token;
    try {
      final body = await _readBounded(req, 1024);
      final parsed = body == null ? null : jsonDecode(body);
      final code = parsed is Map ? parsed['code'] : null;
      if (code is String && _pairing.check(code)) token = _token;
    } catch (_) {
      // not JSON, not a map, or a failed read: a wrong try like any other
    }
    if (token == null) {
      req.response
        ..statusCode = HttpStatus.unauthorized
        ..close();
      return;
    }
    req.response
      ..statusCode = HttpStatus.ok
      ..headers.contentType = ContentType.json
      ..write(jsonEncode({'token': token}));
    await req.response.close();
  }

  /// The body as text, or null when it is longer than [limit] bytes.
  Future<String?> _readBounded(HttpRequest req, int limit) async {
    final bytes = <int>[];
    await for (final chunk in req) {
      bytes.addAll(chunk);
      if (bytes.length > limit) return null;
    }
    return utf8.decode(bytes);
  }

  /// Handles a stateless HTTP POST JSON-RPC request.
  Future<void> _handleHttpRpc(HttpRequest req) async {
    try {
      final body = await utf8.decoder.bind(req).join();
      final probeReq = ProbeRequest.tryParse(body);
      if (probeReq == null) {
        req.response
          ..statusCode = HttpStatus.badRequest
          ..headers.contentType = ContentType.json
          ..write('{"jsonrpc":"2.0","error":{"code":-32700,"message":"Parse error"}}')
          ..close();
        return;
      }

      // Use a shared executor so mocks and state persist across HTTP calls.
      // Swap the send function per request to route the response back.
      final completer = Completer<String>();
      _httpExecutor ??= ProbeExecutor((msg) {
        if (!completer.isCompleted) completer.complete(msg);
      });
      _httpExecutor!.sendFn = (msg) {
        if (!completer.isCompleted) completer.complete(msg);
      };

      await _httpExecutor!.dispatch(probeReq);

      final response = await completer.future.timeout(
        const Duration(seconds: 120),
        onTimeout: () => '{"jsonrpc":"2.0","id":${probeReq.id},"error":{"code":-32000,"message":"Timeout"}}',
      );

      req.response
        ..statusCode = HttpStatus.ok
        ..headers.contentType = ContentType.json
        ..write(response)
        ..close();
    } catch (e) {
      req.response
        ..statusCode = HttpStatus.internalServerError
        ..headers.contentType = ContentType.json
        ..write('{"jsonrpc":"2.0","error":{"code":-32603,"message":"${e.toString().replaceAll('"', '\\"')}"}}')
        ..close();
    }
  }

  void _handleConnection(WebSocket ws) {
    // ignore: avoid_print
    print('ProbeAgent: CLI connected');

    // Enable WebSocket-level ping/pong keepalive to prevent idle connections
    // from being dropped by iproxy or iOS network stack on physical devices.
    ws.pingInterval = const Duration(seconds: 5);

    final executor = ProbeExecutor((msg) => ws.add(msg));
    _executor = executor;

    ws.listen(
      (data) async {
        if (data is! String) return;
        final req = ProbeRequest.tryParse(data);
        if (req == null) return;
        await executor.dispatch(req);
      },
      onDone: () {
        // ignore: avoid_print
        print('ProbeAgent: CLI disconnected');
        _executor = null;
      },
      onError: (e) {
        // ignore: avoid_print
        print('ProbeAgent: WebSocket error: $e');
      },
      cancelOnError: false,
    );
  }

  /// Stops the server.
  Future<void> stop() async {
    _tokenTimer?.cancel();
    _tokenTimer = null;
    await advertiser?.stop();
    await _server?.close(force: true);
    _server = null;
  }

  /// Number of times [_writeTokenFile] has been invoked. Test-only:
  /// `_writeTokenFile` itself is a no-op on the host test platform (neither
  /// Platform.isIOS nor Platform.isAndroid), so this is the only way a test
  /// can observe that the periodic re-print tick (PT-27) is actually
  /// re-attempting the write, not just re-printing to the log.
  int tokenFileWriteAttempts = 0;

  /// Writes the files the CLI reads from an iOS simulator's own temp folder: the port the agent really listens on (FP-281: every iOS simulator
  /// shares the Mac's loopback, so the agent of a second simulator moves to the next free port, see [_bindWithFallback]) and the token. The
  /// port is written first, so a fresh token never sits beside a stale port, and the CLI dials the port of ITS simulator. An older agent
  /// writes no port file and the CLI keeps the configured port. Public for tests only.
  Future<void> writeSimulatorFiles(String dir) async {
    await Directory(dir).create(recursive: true);
    await File('$dir/port').writeAsString('$actualPort');
    await File('$dir/token').writeAsString(_token!);
  }

  Future<void> _writeTokenFile() async {
    tokenFileWriteAttempts++;
    try {
      if (Platform.isIOS) {
        await writeSimulatorFiles('${Directory.systemTemp.path}/probe');
      } else if (Platform.isAndroid) {
        // Write to app's cache directory (readable via adb shell run-as)
        final cacheDir = Directory('/data/data/${_resolvePackageName()}/cache/probe');
        await cacheDir.create(recursive: true);
        await File('${cacheDir.path}/token').writeAsString(_token!);
        // Also try the world-readable tmp (may work on some devices/emulators)
        try {
          final tmpDir = Directory('/data/local/tmp/probe');
          await tmpDir.create(recursive: true);
          await File('${tmpDir.path}/token').writeAsString(_token!);
        } catch (_) {}
      }
    } catch (_) {
      // Non-fatal: CLI can still read from log stream
    }
  }

  static String _resolvePackageName() {
    // Extract package name from the app's data directory path
    try {
      // Read from /proc/self/cmdline
      final cmdline = File('/proc/self/cmdline').readAsStringSync();
      final pkg = cmdline.split('\x00').first;
      if (pkg.contains('.')) return pkg;
    } catch (_) {}
    return 'com.unknown.app';
  }

  ProbeExecutor? get executor => _executor;

  /// Persists a token to disk so the agent uses it after restart.
  /// Called by the CLI via `probe.set_next_token` before `restart the app`.
  Future<void> setNextToken(String token) async {
    try {
      final file = File(_nextTokenPath());
      await file.parent.create(recursive: true);
      await file.writeAsString(token);
      // ignore: avoid_print
      print('ProbeAgent: next token persisted for restart');
    } catch (e) {
      // ignore: avoid_print
      print('ProbeAgent: failed to persist next token: $e');
    }
  }

  /// Reads a persisted next-token from disk (set before restart).
  /// Deletes the file after reading so it's only used once.
  Future<String?> _readPersistedToken() async {
    try {
      final file = File(_nextTokenPath());
      if (await file.exists()) {
        final token = (await file.readAsString()).trim();
        await file.delete();
        if (token.length >= 16) {
          // ignore: avoid_print
          print('ProbeAgent: using pre-shared token from restart');
          return token;
        }
      }
    } catch (_) {}
    return null;
  }

  String _nextTokenPath() {
    if (Platform.isIOS) {
      return '${Directory.systemTemp.path}/probe/next_token';
    } else if (Platform.isAndroid) {
      return '/data/data/${_resolvePackageName()}/cache/probe/next_token';
    }
    return '${Directory.systemTemp.path}/probe/next_token';
  }

  static String _generateToken() {
    const chars = 'abcdefghijklmnopqrstuvwxyz0123456789';
    final rng = Random.secure();
    return List.generate(32, (_) => chars[rng.nextInt(chars.length)]).join();
  }
}
