import 'device_info.dart';

/// A platform without `dart:ffi` (the web): nothing is read.
Future<DeviceInfo?> readPlatformDeviceInfo() async => null;
