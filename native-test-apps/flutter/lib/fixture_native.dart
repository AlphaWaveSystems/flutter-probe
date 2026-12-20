// The three things of this fixture that need the VM and so cannot compile for the web: aborting the process (dart:ffi), a second
// isolate for the load screen (dart:isolate) and the WiFi advertiser (bonsoir). Each has a mobile and desktop version in
// fixture_native_io.dart, the code the fixture always had, and a web version in fixture_native_web.dart that says what is not
// available. The first export is the web one, the second replaces it wherever dart:io exists.
export 'fixture_native_web.dart' if (dart.library.io) 'fixture_native_io.dart';
