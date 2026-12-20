import 'package:flutter_probe_agent/flutter_probe_agent.dart';

/// The crash screen cannot crash a page: it aborts the process with native code (dart:ffi), which a browser does not have. It fails
/// with a message instead of doing nothing, so a crash test on the web does not pass or fail for the wrong reason.
void abortProcess() => throw UnsupportedError('the crash fixture aborts the process with native code (dart:ffi); a web page cannot be aborted this way');

/// The load screen's second isolate is not started on the web: the default mode (ui) needs none. It fails with a message.
Future<Object?> startBurnerIsolate() =>
    throw UnsupportedError('PROBE_FIXTURE_LOAD_MODE=isolate is not available on the web; the default mode (ui) works');

void stopBurnerIsolate(Object? worker) {}

/// Nothing is advertised on the web: a page opens no server socket and has no local network service to publish. The class does
/// not import bonsoir, so the web build holds none of its code.
class _NoAdvertiser extends ProbeAdvertiser {
  const _NoAdvertiser();

  @override
  Future<void> start({required String name, required int port, required String agentVersion}) async {}

  @override
  Future<void> stop() async {}
}

ProbeAdvertiser wifiAdvertiser() => const _NoAdvertiser();
