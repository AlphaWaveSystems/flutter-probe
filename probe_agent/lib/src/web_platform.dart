import 'web_channel.dart';

// The part of the web start that is not on a phone: the stub the VM and the mobile builds compile. The page's real one is
// web_platform_web.dart (picked by `dart.library.js_interop` in web_start.dart). Nothing here runs on a phone.

/// Never reached outside a page; refuses with a fixed text.
ProbeWebChannel openProbeWebChannel(String url, void Function(String message) onMessage, void Function() onClose) =>
    throw UnsupportedError('the agent opens a connection from a page only');

/// Removes the fragment from the address bar. Nothing to do outside a page.
void dropPageFragment() {}
