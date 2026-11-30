import 'package:flutter_probe_agent/src/device_info.dart';
import 'package:flutter_probe_agent/src/server.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  group('deviceLabel', () {
    test('an Android phone: maker with a capital, model, system', () {
      expect(deviceLabel(platform: 'android', manufacturer: 'samsung', model: 'SM-G991U1', osVersion: '15'), 'Samsung SM-G991U1 (Android 15)');
    });

    test('an iPhone: the model identifier and the iOS version', () {
      expect(deviceLabel(platform: 'ios', model: 'iPhone15,4', osVersion: '27.0'), 'iPhone15,4 (iOS 27.0)');
    });

    test('a model that already says who made it is not prefixed again', () {
      expect(deviceLabel(platform: 'android', manufacturer: 'Google', model: 'Google Pixel 8', osVersion: '16'), 'Google Pixel 8 (Android 16)');
    });

    test('a missing version leaves out only the number, a missing model gives no label', () {
      expect(deviceLabel(platform: 'android', manufacturer: 'samsung', model: 'SM-A556E'), 'Samsung SM-A556E (Android)');
      expect(deviceLabel(platform: 'android', manufacturer: 'samsung', osVersion: '16'), isNull);
      expect(deviceLabel(platform: 'ios', model: '   ', osVersion: '27.0'), isNull);
    });

    test('another platform shows the model with no system name', () {
      expect(deviceLabel(platform: 'macos', model: 'Mac14,2'), 'Mac14,2');
    });

    test('a strange value cannot make a strange name: only printable ASCII, one space between words, bounded length', () {
      final label = deviceLabel(platform: 'android', manufacturer: 'a\u0000b', model: 'Pixel\n  \u202E9', osVersion: '1' * 200)!;
      expect(RegExp(r'^[\x20-\x7e]+$').hasMatch(label), isTrue, reason: label);
      expect(label.contains('  '), isFalse, reason: label);
      expect(label.length, lessThan(140));
    });
  });

  group('parseIosVersion', () {
    test('reads the number from the way dart:io words it', () {
      expect(parseIosVersion('Version 27.0 (Build 24A437)'), '27.0');
      expect(parseIosVersion('Version 17.4.1 (Build 21E236)'), '17.4.1');
    });
    test('gives null for anything else', () {
      expect(parseIosVersion('Linux 6.1'), isNull);
      expect(parseIosVersion(''), isNull);
    });
  });

  group('advertisedName with device info', () {
    const phone = DeviceInfo(platform: 'android', manufacturer: 'samsung', model: 'SM-G991U1', osVersion: '15');

    test('a hostname that names the device wins over the model label', () {
      expect(advertisedName(hostname: 'pixel-8', isIOS: false, isAndroid: true, info: phone), 'pixel-8');
    });

    test('localhost or an empty hostname gives the model label', () {
      expect(advertisedName(hostname: 'localhost', isIOS: false, isAndroid: true, info: phone), 'Samsung SM-G991U1 (Android 15)');
      expect(advertisedName(hostname: '', isIOS: false, isAndroid: true, info: phone), 'Samsung SM-G991U1 (Android 15)');
    });

    test('no info, or info with no model, falls back to the platform name', () {
      expect(advertisedName(hostname: 'localhost', isIOS: false, isAndroid: true), 'Android device');
      expect(advertisedName(hostname: 'localhost', isIOS: true, isAndroid: false, info: const DeviceInfo(platform: 'ios')), 'iOS device');
    });
  });

  test('readDeviceInfo never throws on the host running the tests', () async {
    await readDeviceInfo();
  });
}
