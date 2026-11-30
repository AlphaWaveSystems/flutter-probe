import 'device_info_stub.dart' if (dart.library.ffi) 'device_info_io.dart' as platform_reader;

/// What the app can say about the phone it runs on, read with no plugin and no permission: the model the maker gives it and the version
/// of the system. Never the name the owner gave the device: that often holds a person's name, and the agent announces what it reads here
/// to everyone on the network.
class DeviceInfo {
  const DeviceInfo({required this.platform, this.manufacturer, this.model, this.osVersion});

  /// `ios`, `android`, or the name `dart:io` gives another platform.
  final String platform;
  final String? manufacturer;

  /// The model identifier: `SM-G991U1` on Android, `iPhone15,4` on iOS.
  final String? model;

  /// `15` on Android, `27.0` on iOS.
  final String? osVersion;

  /// One line that tells two phones apart: `Samsung SM-G991U1 (Android 15)`, `iPhone15,4 (iOS 27.0)`. Null when nothing useful is known.
  String? get label => deviceLabel(platform: platform, manufacturer: manufacturer, model: model, osVersion: osVersion);
}

const int _maxPart = 48;

/// Keeps printable ASCII, collapses runs of spaces and bounds the length, so a strange value cannot make a strange name.
String? cleanPart(String? raw) {
  if (raw == null) return null;
  final kept = StringBuffer();
  for (final unit in raw.codeUnits) {
    kept.writeCharCode(unit >= 0x20 && unit <= 0x7e ? unit : 0x20);
  }
  final text = kept.toString().replaceAll(RegExp(r' +'), ' ').trim();
  if (text.isEmpty) return null;
  return text.length > _maxPart ? text.substring(0, _maxPart).trim() : text;
}

/// The label for a phone, or null when there is no model to show (the caller then falls back to the platform name).
String? deviceLabel({required String platform, String? manufacturer, String? model, String? osVersion}) {
  final m = cleanPart(model);
  if (m == null) return null;
  var maker = cleanPart(manufacturer);
  if (maker != null) {
    maker = maker[0].toUpperCase() + maker.substring(1);
    if (m.toLowerCase().startsWith(maker.toLowerCase())) maker = null; // a model that already says who made it
  }
  final os = cleanPart(osVersion);
  final osName = platform == 'ios' ? 'iOS' : (platform == 'android' ? 'Android' : null);
  final system = osName == null ? null : (os == null ? osName : '$osName $os');
  final name = maker == null ? m : '$maker $m';
  return system == null ? name : '$name ($system)';
}

/// `27.0` from `Version 27.0 (Build 24A437)`, which is how `dart:io` words an iOS version. Null when it does not look like that.
String? parseIosVersion(String operatingSystemVersion) {
  final match = RegExp(r'Version\s+([0-9][0-9A-Za-z.]*)').firstMatch(operatingSystemVersion);
  return match?.group(1);
}

/// Reads the device info on this platform. Never throws, never waits long, and returns null where nothing can be read (the web, a desktop
/// host running the agent's tests).
Future<DeviceInfo?> readDeviceInfo() => platform_reader.readPlatformDeviceInfo();
