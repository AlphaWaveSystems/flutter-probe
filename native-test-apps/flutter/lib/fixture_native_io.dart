import 'dart:ffi';
import 'dart:isolate';

import 'package:flutter_probe_agent/flutter_probe_agent.dart';

import 'fixture_load.dart';
import 'probe_advertiser.dart';

// abort is the C library's abort(), looked up in the process itself (no plugin): it ends the process with SIGABRT.
final _abort = DynamicLibrary.process().lookupFunction<Void Function(), void Function()>('abort');

/// Ends the process the way a crash in a plugin does (the crash screen).
void abortProcess() => _abort();

/// Starts the second isolate of the load screen in PROBE_FIXTURE_LOAD_MODE=isolate and returns it.
Future<Object?> startBurnerIsolate() => Isolate.spawn(burnForever, null);

/// Stops what startBurnerIsolate returned.
void stopBurnerIsolate(Object? worker) => (worker as Isolate?)?.kill(priority: Isolate.immediate);

/// The advertiser of the agent when the app is built with PROBE_WIFI=true: the `_flutterprobe._tcp` service of probe_advertiser.dart.
ProbeAdvertiser wifiAdvertiser() => BonsoirAdvertiser();
