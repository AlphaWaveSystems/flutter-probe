import 'dart:async';
import 'dart:ffi';
import 'dart:io';

import 'device_info.dart';

/// Android: `getprop` runs in the app's own process and answers the public build properties without a permission. iOS: `uname` through
/// `dart:ffi` gives the model identifier; the version comes from `dart:io`. Another platform: nothing (the label then falls back to the
/// platform name).
Future<DeviceInfo?> readPlatformDeviceInfo() async {
  try {
    if (Platform.isAndroid) return await _android().timeout(const Duration(seconds: 3));
    if (Platform.isIOS) return _ios();
  } catch (_) {
    // A phone that will not say is announced by its platform name; reading the info must never stop the agent.
  }
  return null;
}

Future<String?> _getprop(String key) async {
  try {
    final result = await Process.run('getprop', [key]);
    if (result.exitCode != 0) return null;
    final text = (result.stdout as String).trim();
    return text.isEmpty ? null : text;
  } catch (_) {
    return null;
  }
}

Future<DeviceInfo> _android() async {
  final values = await Future.wait([_getprop('ro.product.manufacturer'), _getprop('ro.product.model'), _getprop('ro.build.version.release')]);
  return DeviceInfo(platform: 'android', manufacturer: values[0], model: values[1], osVersion: values[2]);
}

DeviceInfo _ios() {
  String? machine;
  try {
    final lib = DynamicLibrary.process();
    final malloc = lib.lookupFunction<Pointer<Uint8> Function(IntPtr), Pointer<Uint8> Function(int)>('malloc');
    final free = lib.lookupFunction<Void Function(Pointer<Uint8>), void Function(Pointer<Uint8>)>('free');
    final uname = lib.lookupFunction<Int32 Function(Pointer<Uint8>), int Function(Pointer<Uint8>)>('uname');
    const fieldSize = 256; // struct utsname on Darwin: five fields of 256 bytes; the machine is the fifth
    final buffer = malloc(fieldSize * 5);
    try {
      if (uname(buffer) == 0) {
        final bytes = <int>[];
        for (var i = 0; i < fieldSize; i++) {
          final unit = buffer[fieldSize * 4 + i];
          if (unit == 0) break;
          bytes.add(unit);
        }
        machine = String.fromCharCodes(bytes);
      }
    } finally {
      free(buffer);
    }
  } catch (_) {
    machine = null;
  }
  return DeviceInfo(platform: 'ios', model: machine, osVersion: parseIosVersion(Platform.operatingSystemVersion));
}
