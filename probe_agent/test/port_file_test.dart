import 'dart:io';

import 'package:flutter_probe_agent/src/server.dart';
import 'package:flutter_test/flutter_test.dart';

// FP-281: the agent writes the port it really listens on next to its token, so the CLI can reach the right iOS simulator when
// several share the Mac's loopback.
void main() {
  late Directory tmp;
  setUp(() => tmp = Directory.systemTemp.createTempSync('probe_port_file_'));
  tearDown(() => tmp.deleteSync(recursive: true));

  test('the port file holds the port the server bound, not the one it was asked for', () async {
    // Asked for port 0 the server binds some other port (a busy preferred port moves it the same way, see _bindWithFallback).
    final server = ProbeServer(port: 0, portRange: 1);
    addTearDown(server.stop);
    await server.start();
    expect(server.actualPort, isNot(server.port));

    await server.writeSimulatorFiles('${tmp.path}/probe');

    final written = File('${tmp.path}/probe/port').readAsStringSync();
    expect(written, '${server.actualPort}');
    expect(File('${tmp.path}/probe/token').readAsStringSync(), server.tokenForTest);
  });

  test('the port file follows a restart: a new write replaces the old port', () async {
    final server = ProbeServer(port: 0, portRange: 1);
    addTearDown(server.stop);
    await server.start();
    Directory('${tmp.path}/probe').createSync();
    File('${tmp.path}/probe/port').writeAsStringSync('1');
    await server.writeSimulatorFiles('${tmp.path}/probe');
    expect(File('${tmp.path}/probe/port').readAsStringSync(), '${server.actualPort}');
  });
}
